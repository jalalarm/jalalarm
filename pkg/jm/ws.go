package jm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Workspace is ws-meta/<slug>.yaml: everything jm knows about a workspace.
// It lives outside the mounted folder, so the agent cannot change it.
type Workspace struct {
	Name        string                `yaml:"name"` // also the git branch
	Slug        string                `yaml:"slug"`
	Sandbox     string                `yaml:"sandbox"`
	Engine      string                `yaml:"engine"`
	Agent       string                `yaml:"agent"`
	Contexts    []string              `yaml:"contexts,omitempty"`
	AutoApprove []RuleSpec            `yaml:"auto_approve,omitempty"`
	Ports       []PortMap             `yaml:"ports,omitempty"`
	Memory      string                `yaml:"memory,omitempty"`
	CPUs        int                   `yaml:"cpus,omitempty"`
	Repos       map[string]*RepoEntry `yaml:"repos,omitempty"`
	Created     time.Time             `yaml:"created"`
}

// RepoEntry is one repo folder of a workspace.
type RepoEntry struct {
	Name          string     `yaml:"name"`
	Mode          string     `yaml:"mode"` // write | read
	Source        RepoSource `yaml:"source"`
	Base          string     `yaml:"base,omitempty"`   // commit the branch started from
	Pushed        string     `yaml:"pushed,omitempty"` // last commit jm pushed
	DefaultBranch string     `yaml:"default_branch,omitempty"`
	PR            string     `yaml:"pr,omitempty"`
}

// Rel is the repo's folder relative to the workspace dir.
func (r *RepoEntry) Rel() string {
	if r.Mode == "read" {
		return filepath.Join("_ref", r.Name)
	}
	return r.Name
}

// Manager implements every jm operation on one home.
type Manager struct {
	Home   *Home
	Engine Engine
	R      Runner
	Out    io.Writer
}

func (m *Manager) logf(format string, a ...any) {
	if m.Out != nil {
		fmt.Fprintf(m.Out, format+"\n", a...)
	}
}

// Slug turns a workspace name (a git branch name) into a folder name.
func Slug(name string) string { return strings.ReplaceAll(name, "/", "-") }

var badSandboxChars = regexp.MustCompile(`[^A-Za-z0-9-]+`)

func (m *Manager) sandboxName(slug string) string {
	n := "jm-" + m.Home.Hash() + "-" + badSandboxChars.ReplaceAllString(slug, "-")
	if len(n) > 63 {
		n = n[:63]
	}
	return strings.TrimRight(n, "-")
}

func (m *Manager) WSDir(slug string) string    { return m.Home.Path("ws", slug) }
func (m *Manager) metaPath(slug string) string { return m.Home.Path("ws-meta", slug+".yaml") }

// metaDir holds per-ws host-only data: push repos (out/) and sync bundles (feed/).
func (m *Manager) metaDir(slug string) string { return m.Home.Path("ws-meta", slug) }
func (m *Manager) feedDir(slug string) string { return filepath.Join(m.metaDir(slug), "feed") }

// FeedMount is where sync bundles appear inside the sandbox.
const FeedMount = "/jm/feed"

func (m *Manager) validateWSName(ctx context.Context, name string) error {
	if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t\n:") {
		return fmt.Errorf("invalid workspace name %q", name)
	}
	if _, err := m.R.Output(ctx, Cmd{Name: "git", Args: []string{"check-ref-format", "--branch", name}}); err != nil {
		return fmt.Errorf("workspace name %q is not a valid git branch name", name)
	}
	return nil
}

func (m *Manager) Load(name string) (*Workspace, error) {
	var w Workspace
	if err := readYAML(m.metaPath(Slug(name)), &w); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("workspace %q not found (jm ls)", name)
		}
		return nil, err
	}
	if w.Name != name {
		return nil, fmt.Errorf("workspace %q not found (folder %s belongs to %q)", name, w.Slug, w.Name)
	}
	if w.Repos == nil {
		w.Repos = map[string]*RepoEntry{}
	}
	return &w, nil
}

func (m *Manager) save(w *Workspace) error { return writeYAML(m.metaPath(w.Slug), w) }

// List returns all workspaces of this home, sorted by name.
func (m *Manager) List() ([]*Workspace, error) {
	ents, err := os.ReadDir(m.Home.Path("ws-meta"))
	if err != nil {
		return nil, err
	}
	var out []*Workspace
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		var w Workspace
		if err := readYAML(filepath.Join(m.Home.Path("ws-meta"), e.Name()), &w); err != nil {
			continue
		}
		if w.Repos == nil {
			w.Repos = map[string]*RepoEntry{}
		}
		out = append(out, &w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// BySandbox finds the workspace that owns a sandbox name.
func (m *Manager) BySandbox(sandbox string) (*Workspace, error) {
	all, err := m.List()
	if err != nil {
		return nil, err
	}
	for _, w := range all {
		if w.Sandbox == sandbox {
			return w, nil
		}
	}
	return nil, fmt.Errorf("no workspace for sandbox %q", sandbox)
}

// NewOpts are the options of jm new.
type NewOpts struct {
	Name        string
	Contexts    []string
	Repos       []string
	AutoApprove []string
	Ports       []int
	Memory      string
	CPUs        int
	Agent       string
	// AllowSSHAgent skips the check that sbx does not forward the host ssh-agent.
	AllowSSHAgent bool
}

// Contexts loads the workspace's contexts.
func (m *Manager) Contexts(w *Workspace) ([]*Context, error) {
	var out []*Context
	for _, n := range w.Contexts {
		c, err := m.Home.LoadContext(n)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// New creates a workspace: folder, sandbox, repos, CLAUDE.md, MCP.
func (m *Manager) New(ctx context.Context, o NewOpts) (*Workspace, error) {
	if err := m.validateWSName(ctx, o.Name); err != nil {
		return nil, err
	}
	slug := Slug(o.Name)
	if fileExists(m.metaPath(slug)) {
		var other Workspace
		_ = readYAML(m.metaPath(slug), &other)
		if other.Name == o.Name {
			return nil, fmt.Errorf("workspace %q already exists", o.Name)
		}
		return nil, fmt.Errorf("workspace %q clashes with %q (same folder %s)", o.Name, other.Name, slug)
	}
	ctxs, err := m.Home.SelectContexts(o.Contexts)
	if err != nil {
		return nil, err
	}
	if !o.AllowSSHAgent {
		if err := m.Engine.CheckIsolation(ctx); err != nil {
			return nil, err
		}
	}
	w := &Workspace{
		Name: o.Name, Slug: slug, Sandbox: m.sandboxName(slug), Engine: m.Engine.Name(),
		Agent: o.Agent, Memory: o.Memory, CPUs: o.CPUs, Repos: map[string]*RepoEntry{}, Created: time.Now().UTC(),
	}
	if w.Agent == "" {
		w.Agent = "claude"
	}
	for _, c := range ctxs {
		w.Contexts = append(w.Contexts, c.Name)
		if w.Memory == "" {
			w.Memory = c.Memory
		}
		if w.CPUs == 0 {
			w.CPUs = c.CPUs
		}
	}
	if w.Memory == "" {
		w.Memory = "4g"
	}
	if w.CPUs == 0 {
		w.CPUs = 4
	}
	if len(o.AutoApprove) > 0 {
		w.AutoApprove = []RuleSpec{{Mode: "write", Repos: o.AutoApprove}}
	}
	for _, p := range o.Ports {
		hp, err := freePort()
		if err != nil {
			return nil, err
		}
		w.Ports = append(w.Ports, PortMap{Host: hp, Sandbox: p})
	}

	// Resolve every repo before creating anything, so typos fail fast.
	refs := []string{}
	for _, c := range ctxs {
		refs = append(refs, c.DefaultRepos...)
	}
	refs = append(refs, o.Repos...)
	for _, r := range refs {
		if _, err := ResolveRef(r, ctxs, CLIRefs); err != nil {
			return nil, err
		}
	}

	dir := m.WSDir(slug)
	for _, d := range []string{dir, filepath.Join(dir, "_ref"), filepath.Join(dir, HomeDirName, "requests"), m.feedDir(slug)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if err := m.save(w); err != nil {
		return nil, err
	}
	cleanup := func() {
		_ = m.Engine.Remove(context.Background(), w.Sandbox)
		_ = removeTree(dir)
		_ = os.RemoveAll(m.metaDir(slug))
		_ = os.Remove(m.metaPath(slug))
	}

	mounts := []Mount{{Host: dir}, {Host: m.feedDir(slug), Target: FeedMount, ReadOnly: true}}
	for _, c := range ctxs {
		if c.Docs != "" {
			if !fileExists(c.Docs) {
				cleanup()
				return nil, fmt.Errorf("context %s: docs folder %s does not exist", c.Name, c.Docs)
			}
			mounts = append(mounts, Mount{Host: c.Docs, Target: c.DocsMountPath(), ReadOnly: true})
		}
	}
	m.logf("creating sandbox %s ...", w.Sandbox)
	if err := m.Engine.Create(ctx, SandboxSpec{Name: w.Sandbox, Agent: w.Agent, Mounts: mounts, Memory: w.Memory, CPUs: w.CPUs, Ports: w.Ports}); err != nil {
		cleanup()
		return nil, err
	}
	for _, r := range refs {
		if _, err := m.AddRepo(ctx, w, r, AddOpts{Refs: CLIRefs}); err != nil {
			m.logf("warning: %v", err)
		}
	}
	if err := m.WriteAgentDocs(w); err != nil {
		m.logf("warning: CLAUDE.md: %v", err)
	}
	if err := m.ensureTmux(ctx, w); err != nil {
		m.logf("warning: %v", err)
	}
	if err := m.LoadMCPInto(ctx, w); err != nil {
		m.logf("note: jm mcp not connected (%v); start `jm mcp` to approve repo requests", err)
	}
	return w, nil
}

// Remove deletes a workspace. Without force it refuses when any write repo
// has uncommitted or unpushed work.
func (m *Manager) Remove(ctx context.Context, name string, force bool) error {
	w, err := m.Load(name)
	if err != nil {
		return err
	}
	if !force {
		sts, err := m.Status(ctx, w)
		if err != nil {
			return fmt.Errorf("cannot check for unsaved work (%v); use --force to delete anyway", err)
		}
		var bad []string
		for _, s := range sts {
			if s.Unsaved() {
				bad = append(bad, s.Summary())
			}
		}
		if len(bad) > 0 {
			return fmt.Errorf("unsaved work, use --force to delete anyway:\n  %s", strings.Join(bad, "\n  "))
		}
	}
	if err := m.Engine.Remove(ctx, w.Sandbox); err != nil {
		m.logf("warning: remove sandbox: %v", err)
	}
	if err := removeTree(m.WSDir(w.Slug)); err != nil {
		return err
	}
	_ = os.RemoveAll(m.metaDir(w.Slug))
	_ = os.RemoveAll(m.Home.Path("requests", w.Slug))
	return os.Remove(m.metaPath(w.Slug))
}

// removeTree deletes a folder, first making read-only reference clones writable.
func removeTree(dir string) error {
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode()&os.ModeSymlink == 0 {
			_ = os.Chmod(p, info.Mode().Perm()|0o200)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// AttachContext adds a context to an existing workspace: its remote and
// auto-approve rules apply at once (jm mcp reads them on every call). Its
// docs folder cannot be mounted later, because sbx fixes mounts at creation.
func (m *Manager) AttachContext(w *Workspace, name string) (docsSkipped bool, err error) {
	c, err := m.Home.LoadContext(name)
	if err != nil {
		return false, err
	}
	unlock, err := m.Home.Lock("ws:" + w.Slug)
	if err != nil {
		return false, err
	}
	defer unlock()
	if fresh, err := m.Load(w.Name); err == nil {
		*w = *fresh
	}
	for _, n := range w.Contexts {
		if n == name {
			return false, nil
		}
	}
	w.Contexts = append(w.Contexts, name)
	if err := m.save(w); err != nil {
		return false, err
	}
	return c.Docs != "", m.WriteAgentDocs(w)
}

// DetachContext removes a context from a workspace. Repos already added stay.
func (m *Manager) DetachContext(w *Workspace, name string) error {
	unlock, err := m.Home.Lock("ws:" + w.Slug)
	if err != nil {
		return err
	}
	defer unlock()
	if fresh, err := m.Load(w.Name); err == nil {
		*w = *fresh
	}
	var keep []string
	for _, n := range w.Contexts {
		if n != name {
			keep = append(keep, n)
		}
	}
	if len(keep) == len(w.Contexts) {
		return fmt.Errorf("%s does not use context %q", w.Name, name)
	}
	w.Contexts = keep
	if err := m.save(w); err != nil {
		return err
	}
	return m.WriteAgentDocs(w)
}

// RemoveContext deletes a context file; it refuses while a workspace uses it.
func (m *Manager) RemoveContext(name string) error {
	if _, err := m.Home.LoadContext(name); err != nil {
		return err
	}
	all, err := m.List()
	if err != nil {
		return err
	}
	var users []string
	for _, w := range all {
		for _, c := range w.Contexts {
			if c == name {
				users = append(users, w.Name)
			}
		}
	}
	if len(users) > 0 {
		return fmt.Errorf("context %s is used by %s; detach it first (jm detach -w <ws> -c %s)", name, strings.Join(users, ", "), name)
	}
	if cfg, err := m.Home.Config(); err == nil && cfg.DefaultContext == name {
		cfg.DefaultContext = ""
		_ = m.Home.SaveConfig(cfg)
	}
	return os.Remove(m.Home.contextPath(name))
}
