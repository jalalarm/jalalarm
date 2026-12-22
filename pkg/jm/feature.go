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

// Feature is one branch across the repos of a workspace: a sandbox plus a
// folder with a clone of each repo. ws-meta/<slug>.yaml holds everything jm
// knows about it (the ws in folder names is from when features were called
// workspaces; sandboxes mount those paths, so they stay).
// It lives outside the mounted folder, so the agent cannot change it.
type Feature struct {
	Name      string                `yaml:"name"` // also the git branch
	Slug      string                `yaml:"slug"`
	Workspace string                `yaml:"workspace"`
	Sandbox   string                `yaml:"sandbox"`
	Engine    string                `yaml:"engine"`
	Agent     string                `yaml:"agent"`
	Image     string                `yaml:"image,omitempty"` // name of the Image it was made from
	Ports     []PortMap             `yaml:"ports,omitempty"`
	Memory    string                `yaml:"memory,omitempty"`
	CPUs      int                   `yaml:"cpus,omitempty"`
	Repos     map[string]*RepoEntry `yaml:"repos,omitempty"`
	// Packages are the servers the user lets its agents download packages from.
	Packages []string `yaml:"packages,omitempty"`
	// Docs are the docs folders the sandbox mounts, fixed at its creation.
	// Features of older versions have none recorded (nil), see docsMounts.
	Docs    []DocsMount `yaml:"docs"`
	Created time.Time   `yaml:"created"`
}

// bySource finds a feature's clone of a repo by the repo's full path.
func (ft *Feature) bySource(source string) *RepoEntry {
	for _, n := range sortedRepoNames(ft) {
		if e := ft.Repos[n]; e.Source.String() == source {
			return e
		}
	}
	return nil
}

// RepoEntry is one clone of a feature.
type RepoEntry struct {
	Name          string     `yaml:"name"`
	Mode          string     `yaml:"mode"` // write | read
	Source        RepoSource `yaml:"source"`
	Base          string     `yaml:"base,omitempty"`          // commit the branch started from
	Pushed        string     `yaml:"pushed,omitempty"`        // last commit jm pushed to the source
	PushedOrigin  string     `yaml:"pushed_origin,omitempty"` // and to the origin of a local source
	DefaultBranch string     `yaml:"default_branch,omitempty"`
	PR            string     `yaml:"pr,omitempty"`
}

// Rel is the repo's folder relative to the feature dir.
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

	logins    statusCache
	downloads downloads
	roots     groupRoots
	board     boardDB
}

func (m *Manager) logf(format string, a ...any) {
	if m.Out != nil {
		fmt.Fprintf(m.Out, format+"\n", a...)
	}
}

// Slug turns a feature name (a git branch name) into a folder name.
func Slug(name string) string { return strings.ReplaceAll(name, "/", "-") }

var badSandboxChars = regexp.MustCompile(`[^A-Za-z0-9-]+`)

func (m *Manager) sandboxName(slug string) string {
	n := "jm-" + m.Home.Hash() + "-" + badSandboxChars.ReplaceAllString(slug, "-")
	if len(n) > 63 {
		n = n[:63]
	}
	return strings.TrimRight(n, "-")
}

func (m *Manager) FeatureDir(slug string) string { return m.Home.Path("ws", slug) }
func (m *Manager) metaPath(slug string) string   { return m.Home.Path("ws-meta", slug+".yaml") }

// metaDir holds per-feature host-only data: push repos (out/) and fetch bundles (feed/).
func (m *Manager) metaDir(slug string) string { return m.Home.Path("ws-meta", slug) }
func (m *Manager) feedDir(slug string) string { return filepath.Join(m.metaDir(slug), "feed") }

// FeedMount is where fetch bundles appear inside the sandbox.
const FeedMount = "/jm/feed"

func (m *Manager) validateFeatureName(ctx context.Context, name string) error {
	if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t\n:") {
		return fmt.Errorf("invalid feature name %q", name)
	}
	if _, err := m.R.Output(ctx, Cmd{Name: "git", Args: []string{"check-ref-format", "--branch", name}}); err != nil {
		return fmt.Errorf("feature name %q is not a valid git branch name", name)
	}
	return nil
}

func (m *Manager) LoadFeature(name string) (*Feature, error) {
	var ft Feature
	if err := readYAML(m.metaPath(Slug(name)), &ft); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("feature %q not found (list them: jm get feature)", name)
		}
		return nil, err
	}
	if ft.Name != name {
		return nil, fmt.Errorf("feature %q not found (folder %s belongs to %q)", name, ft.Slug, ft.Name)
	}
	if ft.Repos == nil {
		ft.Repos = map[string]*RepoEntry{}
	}
	return &ft, nil
}

func (m *Manager) save(ft *Feature) error { return writeYAML(m.metaPath(ft.Slug), ft) }

// Features returns all features of this home, sorted by name.
func (m *Manager) Features() ([]*Feature, error) {
	ents, err := os.ReadDir(m.Home.Path("ws-meta"))
	if err != nil {
		return nil, err
	}
	var out []*Feature
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		var ft Feature
		if err := readYAML(filepath.Join(m.Home.Path("ws-meta"), e.Name()), &ft); err != nil {
			continue
		}
		if ft.Repos == nil {
			ft.Repos = map[string]*RepoEntry{}
		}
		out = append(out, &ft)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// BySandbox finds the feature that owns a sandbox name.
func (m *Manager) BySandbox(sandbox string) (*Feature, error) {
	all, err := m.Features()
	if err != nil {
		return nil, err
	}
	for _, ft := range all {
		if ft.Sandbox == sandbox {
			return ft, nil
		}
	}
	return nil, fmt.Errorf("no feature for sandbox %q", sandbox)
}

// NewOpts are the options of jm create feature.
type NewOpts struct {
	Name      string
	Workspace string
	Repos     []string // to work on, by full path (see ResolveFull)
	ReadRepos []string // read-only references, by full path
	Ports     []int
	Memory    string // default: the workspace's, else its contexts'
	CPUs      int
	Agent     string // its stock image; not together with Image
	Image     string // name of an image, see Home.FindImage
	// AllowSSHAgent skips the check that sbx does not forward the host ssh-agent.
	AllowSSHAgent bool
}

// Contexts loads the contexts of the feature's workspace.
func (m *Manager) Contexts(ft *Feature) ([]*Context, error) {
	ws, err := m.LoadWorkspace(ft.Workspace)
	if err != nil {
		return nil, err
	}
	return m.workspaceContexts(ws)
}

// newClone is a repo a new feature clones.
type newClone struct {
	src  RepoSource
	mode string // write | read
}

// featureClones are the repos a new feature clones, each once: those given by
// full path for writing, then the read-only references. Write wins when a repo
// is in both lists.
func featureClones(write, read []string, ctxs []*Context) ([]newClone, error) {
	var out []newClone
	seen := map[string]bool{}
	add := func(src RepoSource, mode string) {
		if !seen[src.String()] {
			seen[src.String()] = true
			out = append(out, newClone{src, mode})
		}
	}
	for _, l := range []struct {
		refs []string
		mode string
	}{{write, "write"}, {read, "read"}} {
		for _, r := range l.refs {
			src, err := ResolveFull(r, ctxs)
			if err != nil {
				return nil, err
			}
			add(src, l.mode)
		}
	}
	return out, nil
}

// NewFeature creates a feature: folder, sandbox, a clone of each repo of its
// workspace, CLAUDE.md, MCP.
func (m *Manager) NewFeature(ctx context.Context, o NewOpts) (*Feature, error) {
	if err := m.validateFeatureName(ctx, o.Name); err != nil {
		return nil, err
	}
	slug := Slug(o.Name)
	if fileExists(m.metaPath(slug)) {
		var other Feature
		_ = readYAML(m.metaPath(slug), &other)
		if other.Name == o.Name {
			return nil, fmt.Errorf("feature %q already exists", o.Name)
		}
		return nil, fmt.Errorf("feature %q clashes with %q (same folder %s)", o.Name, other.Name, slug)
	}
	image := Image{Agent: o.Agent}
	if o.Image != "" {
		if o.Agent != "" {
			return nil, errors.New("give an image or an agent, not both: an image has its agent")
		}
		var err error
		if image, err = m.Home.FindImage(o.Image); err != nil {
			return nil, err
		}
	}
	ws, err := m.LoadWorkspace(o.Workspace)
	if err != nil {
		return nil, err
	}
	ctxs, err := m.workspaceContexts(ws)
	if err != nil {
		return nil, err
	}
	clones, err := featureClones(o.Repos, o.ReadRepos, ctxs)
	if err != nil {
		return nil, err
	}
	if !o.AllowSSHAgent {
		if err := m.Engine.CheckIsolation(ctx); err != nil {
			return nil, err
		}
	}
	// Reach every remote before creating anything, so a wrong repo fails fast.
	for _, c := range clones {
		if c.src.Kind == "remote" {
			if _, err := m.EnsureMirror(ctx, c.src, false); err != nil {
				return nil, fmt.Errorf("%s: %w", c.src, err)
			}
		}
	}
	ft := &Feature{
		Name: o.Name, Slug: slug, Workspace: ws.Name, Sandbox: m.sandboxName(slug), Engine: m.Engine.Name(),
		Agent: image.Agent, Image: image.Name, Memory: o.Memory, CPUs: o.CPUs, Repos: map[string]*RepoEntry{}, Created: time.Now().UTC(),
	}
	if ft.Agent == "" {
		ft.Agent = "claude"
	}
	if ft.Memory == "" {
		ft.Memory = ws.Memory
	}
	if ft.CPUs == 0 {
		ft.CPUs = ws.CPUs
	}
	for _, c := range ctxs {
		if ft.Memory == "" {
			ft.Memory = c.Memory
		}
		if ft.CPUs == 0 {
			ft.CPUs = c.CPUs
		}
	}
	if ft.Memory == "" {
		ft.Memory = "4g"
	}
	if ft.CPUs == 0 {
		ft.CPUs = 4
	}
	ft.Docs = []DocsMount{}
	for _, c := range ctxs {
		for _, d := range c.DocsMounts() {
			if !fileExists(d.Host) {
				return nil, fmt.Errorf("context %s: docs folder %s does not exist", c.Name, d.Host)
			}
			ft.Docs = append(ft.Docs, d)
		}
	}
	for _, p := range o.Ports {
		hp, err := freePort()
		if err != nil {
			return nil, err
		}
		ft.Ports = append(ft.Ports, PortMap{Host: hp, Sandbox: p})
	}

	// Held until the feature is saved, so its workspace is not deleted meanwhile.
	unlock, err := m.lockWorkspace(ws.Name)
	if err != nil {
		return nil, err
	}
	locked := true
	release := func() {
		if locked {
			locked = false
			unlock()
		}
	}
	defer release()
	if _, err := m.LoadWorkspace(ws.Name); err != nil {
		return nil, err
	}
	dir := m.FeatureDir(slug)
	for _, d := range []string{dir, filepath.Join(dir, "_ref"), m.feedDir(slug)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if err := m.save(ft); err != nil {
		return nil, err
	}
	release()
	cleanup := func() {
		_ = m.Engine.Remove(context.Background(), ft.Sandbox)
		_ = removeTree(dir)
		_ = os.RemoveAll(m.metaDir(slug))
		_ = os.Remove(m.metaPath(slug))
	}

	m.logf("creating sandbox %s ...", ft.Sandbox)
	if err := m.Engine.Create(ctx, SandboxSpec{Name: ft.Sandbox, Agent: ft.Agent, Template: image.Template, Mounts: m.Mounts(ft), Memory: ft.Memory, CPUs: ft.CPUs, Ports: ft.Ports}); err != nil {
		cleanup()
		return nil, err
	}
	for _, c := range clones {
		if _, err := m.addClone(ctx, ft, c.src, "", c.mode); err != nil {
			cleanup()
			return nil, fmt.Errorf("%s: %w", c.src, err)
		}
	}
	if err := m.WriteAgentDocs(ft); err != nil {
		m.logf("warning: CLAUDE.md: %v", err)
	}
	if err := m.ensureTmux(ctx, ft); err != nil {
		m.logf("warning: %v", err)
	}
	if err := m.LoadMCPInto(ctx, ft); err != nil {
		m.logf("warning: %s is not connected to the agent tool server, so its agent cannot ask for repos (%v)", ft.Name, err)
	}
	return ft, nil
}

// RemoveFeature deletes a feature. Without force it refuses when any write repo
// has uncommitted or unpushed work.
func (m *Manager) RemoveFeature(ctx context.Context, name string, force bool) error {
	ft, err := m.LoadFeature(name)
	if err != nil {
		return err
	}
	if !force {
		sts, err := m.Status(ctx, ft)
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
	if err := m.Engine.Remove(ctx, ft.Sandbox); err != nil {
		m.logf("warning: remove sandbox: %v", err)
	}
	if err := removeTree(m.FeatureDir(ft.Slug)); err != nil {
		return err
	}
	_ = os.RemoveAll(m.metaDir(ft.Slug))
	if err := m.dropRequests(ft.Slug); err != nil {
		m.logf("warning: request log: %v", err)
	}
	if err := os.Remove(m.metaPath(ft.Slug)); err != nil {
		return err
	}
	m.featureGone(ft.Name)
	return nil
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
