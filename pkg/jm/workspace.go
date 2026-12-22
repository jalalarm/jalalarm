package jm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Workspace is workspaces/<name>.yaml: a set of repos and the settings
// shared by its features. Every feature of a workspace gets its own clone
// of each repo; the workspace itself has no folder or sandbox.
type Workspace struct {
	Name        string           `yaml:"name"`
	Contexts    []string         `yaml:"contexts,omitempty"`
	Repos       []*WorkspaceRepo `yaml:"repos,omitempty"`
	AutoApprove []RuleSpec       `yaml:"auto_approve,omitempty"`
	Memory      string           `yaml:"memory,omitempty"` // for new features
	CPUs        int              `yaml:"cpus,omitempty"`
	Created     time.Time        `yaml:"created"`
}

// WorkspaceRepo is one repo of a workspace. Its Source (a full path or
// host/owner/name) identifies it; Folder is where features clone it.
type WorkspaceRepo struct {
	Folder string     `yaml:"folder"`
	Mode   string     `yaml:"mode"` // write | read
	Source RepoSource `yaml:"source"`
}

// Repo finds a repo of the workspace by its full path.
func (ws *Workspace) Repo(source string) *WorkspaceRepo {
	for _, r := range ws.Repos {
		if r.Source.String() == source {
			return r
		}
	}
	return nil
}

func (m *Manager) workspacePath(name string) string {
	return m.Home.Path("workspaces", name+".yaml")
}

func (m *Manager) saveWorkspace(ws *Workspace) error {
	return writeYAML(m.workspacePath(ws.Name), ws)
}

func (m *Manager) LoadWorkspace(name string) (*Workspace, error) {
	if err := validName("workspace", name); err != nil {
		return nil, err
	}
	var ws Workspace
	if err := readYAML(m.workspacePath(name), &ws); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("workspace %q not found (list them: jm get ws)", name)
		}
		return nil, err
	}
	ws.Name = name
	return &ws, nil
}

// Workspaces returns all workspaces of this home, sorted by name.
func (m *Manager) Workspaces() ([]*Workspace, error) {
	ents, err := os.ReadDir(m.Home.Path("workspaces"))
	if err != nil {
		return nil, err
	}
	var out []*Workspace
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), ".yaml")
		if !ok || e.IsDir() {
			continue
		}
		if ws, err := m.LoadWorkspace(n); err == nil {
			out = append(out, ws)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// WorkspaceFeatures returns the features of one workspace, sorted by name.
func (m *Manager) WorkspaceFeatures(name string) ([]*Feature, error) {
	all, err := m.Features()
	if err != nil {
		return nil, err
	}
	var out []*Feature
	for _, ft := range all {
		if ft.Workspace == name {
			out = append(out, ft)
		}
	}
	return out, nil
}

// WorkspaceOpts are the options of jm create ws.
type WorkspaceOpts struct {
	Name        string
	Contexts    []string
	Repos       []string // full paths, see ResolveFull
	AutoApprove []string
	Memory      string
	CPUs        int
}

// NewWorkspace creates a workspace with the given repos plus its contexts'
// default repos. Nothing is cloned until a feature is created.
func (m *Manager) NewWorkspace(o WorkspaceOpts) (*Workspace, error) {
	if err := validName("workspace", o.Name); err != nil {
		return nil, err
	}
	unlock, err := m.lockWorkspace(o.Name)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if fileExists(m.workspacePath(o.Name)) {
		return nil, fmt.Errorf("workspace %q already exists", o.Name)
	}
	ctxs, err := m.Home.SelectContexts(o.Contexts)
	if err != nil {
		return nil, err
	}
	ws := &Workspace{Name: o.Name, Memory: o.Memory, CPUs: o.CPUs, Created: time.Now().UTC()}
	if len(o.AutoApprove) > 0 {
		ws.AutoApprove = []RuleSpec{{Mode: "write", Repos: o.AutoApprove}}
	}
	for _, c := range ctxs {
		ws.Contexts = append(ws.Contexts, c.Name)
		for _, r := range c.DefaultRepos {
			src, err := ResolveRef(r, ctxs, CLIRefs)
			if err != nil {
				return nil, fmt.Errorf("default repo of context %s: %w", c.Name, err)
			}
			if err := ws.add(src, "", "write"); err != nil {
				return nil, err
			}
		}
	}
	for _, r := range o.Repos {
		src, err := ResolveFull(r, ctxs)
		if err != nil {
			return nil, err
		}
		if err := ws.add(src, "", "write"); err != nil {
			return nil, err
		}
	}
	return ws, m.saveWorkspace(ws)
}

func (m *Manager) lockWorkspace(name string) (func(), error) {
	return m.Home.Lock("workspace:" + name)
}

// add puts a repo in the list; one already there is left as it is, except
// that asking for write upgrades a read-only one. Without a folder name it
// takes the repo's own, numbered when another repo has it.
func (ws *Workspace) add(src RepoSource, folder, mode string) error {
	if r := ws.Repo(src.String()); r != nil {
		if folder != "" && folder != r.Folder {
			return fmt.Errorf("%s is already in %s as folder %s", src, ws.Name, r.Folder)
		}
		if mode == "write" {
			r.Mode = mode
		}
		return nil
	}
	taken := func(n string) *WorkspaceRepo {
		for _, r := range ws.Repos {
			if r.Folder == n {
				return r
			}
		}
		return nil
	}
	if folder != "" {
		if r := taken(folder); r != nil {
			return fmt.Errorf("folder %s is taken by %s; pick another with --as", folder, r.Source)
		}
	} else {
		base := src.DefaultName()
		folder = base
		for i := 2; taken(folder) != nil; i++ {
			folder = fmt.Sprintf("%s-%d", base, i)
		}
	}
	if err := validRepoFolder(folder); err != nil {
		return err
	}
	ws.Repos = append(ws.Repos, &WorkspaceRepo{Folder: folder, Mode: mode, Source: src})
	return nil
}

func validRepoFolder(name string) error {
	if err := validName("repo", name); err != nil || name == "_ref" || name == HomeDirName {
		return fmt.Errorf("invalid repo folder name %q (use --as)", name)
	}
	return nil
}

// update changes a workspace under its lock.
func (m *Manager) updateWorkspace(name string, change func(*Workspace) error) (*Workspace, error) {
	unlock, err := m.lockWorkspace(name)
	if err != nil {
		return nil, err
	}
	defer unlock()
	ws, err := m.LoadWorkspace(name)
	if err != nil {
		return nil, err
	}
	if err := change(ws); err != nil {
		return nil, err
	}
	return ws, m.saveWorkspace(ws)
}

// AddWorkspaceRepo adds a repo by its full path. New features clone it;
// existing ones get it when they are synced, so no running agent is surprised.
func (m *Manager) AddWorkspaceRepo(name, ref string, o AddOpts) (*WorkspaceRepo, error) {
	mode := o.Mode
	if mode == "" {
		mode = "write"
	}
	if mode != "write" && mode != "read" {
		return nil, fmt.Errorf("mode must be write or read")
	}
	var src RepoSource
	ws, err := m.updateWorkspace(name, func(ws *Workspace) error {
		ctxs, err := m.workspaceContexts(ws)
		if err != nil {
			return err
		}
		if src, err = ResolveFull(ref, ctxs); err != nil {
			return err
		}
		return ws.add(src, o.As, mode)
	})
	if err != nil {
		return nil, err
	}
	return ws.Repo(src.String()), nil
}

// RemoveWorkspaceRepo takes a repo off the list. Clones that features
// already have stay, with their work.
func (m *Manager) RemoveWorkspaceRepo(name, source string) error {
	_, err := m.updateWorkspace(name, func(ws *Workspace) error {
		for i, r := range ws.Repos {
			if r.Source.String() == source {
				ws.Repos = append(ws.Repos[:i], ws.Repos[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("workspace %s has no repo %s", name, source)
	})
	return err
}

// RemoveWorkspace deletes a workspace. It refuses while it has features:
// each of them may hold unpushed work.
func (m *Manager) RemoveWorkspace(name string) error {
	unlock, err := m.lockWorkspace(name)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := m.LoadWorkspace(name); err != nil {
		return err
	}
	fts, err := m.WorkspaceFeatures(name)
	if err != nil {
		return err
	}
	if len(fts) > 0 {
		var names []string
		for _, ft := range fts {
			names = append(names, ft.Name)
		}
		return fmt.Errorf("workspace %s still has features: %s; delete them first (jm delete feature <name>)", name, strings.Join(names, ", "))
	}
	return os.Remove(m.workspacePath(name))
}

func (m *Manager) workspaceContexts(ws *Workspace) ([]*Context, error) {
	var out []*Context
	for _, n := range ws.Contexts {
		c, err := m.Home.LoadContext(n)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// LinkContext adds a context to a workspace: its remote and auto-approve
// rules apply at once to every feature (jm mcp reads them on every call).
// Its docs folder is only mounted in features created later, because sbx
// fixes mounts at creation; docsSkipped says a feature misses it.
func (m *Manager) LinkContext(name, ctxName string) (docsSkipped bool, err error) {
	c, err := m.Home.LoadContext(ctxName)
	if err != nil {
		return false, err
	}
	added := false
	if _, err := m.updateWorkspace(name, func(ws *Workspace) error {
		for _, n := range ws.Contexts {
			if n == ctxName {
				return nil
			}
		}
		ws.Contexts, added = append(ws.Contexts, ctxName), true
		return nil
	}); err != nil {
		return false, err
	}
	n, err := m.rewriteDocs(name)
	return added && c.Docs != "" && n > 0, err
}

// UnlinkContext removes a context from a workspace. Repos already added stay.
func (m *Manager) UnlinkContext(name, ctxName string) error {
	if _, err := m.updateWorkspace(name, func(ws *Workspace) error {
		for i, n := range ws.Contexts {
			if n == ctxName {
				ws.Contexts = append(ws.Contexts[:i], ws.Contexts[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("workspace %s does not use context %q", name, ctxName)
	}); err != nil {
		return err
	}
	_, err := m.rewriteDocs(name)
	return err
}

// rewriteDocs refreshes CLAUDE.md in every feature of a workspace.
func (m *Manager) rewriteDocs(workspace string) (features int, err error) {
	fts, err := m.WorkspaceFeatures(workspace)
	if err != nil {
		return 0, err
	}
	for _, ft := range fts {
		if err := m.WriteAgentDocs(ft); err != nil {
			return len(fts), err
		}
	}
	return len(fts), nil
}

// RemoveContext deletes a context file; it refuses while a workspace uses it.
func (m *Manager) RemoveContext(name string) error {
	if _, err := m.Home.LoadContext(name); err != nil {
		return err
	}
	all, err := m.Workspaces()
	if err != nil {
		return err
	}
	var users []string
	for _, ws := range all {
		for _, c := range ws.Contexts {
			if c == name {
				users = append(users, ws.Name)
			}
		}
	}
	if len(users) > 0 {
		return fmt.Errorf("context %s is used by %s; unlink it first (jm unlink ctx %s -w <ws>)", name, strings.Join(users, ", "), name)
	}
	return os.Remove(m.Home.contextPath(name))
}

// MissingRepos are the workspace repos a feature has no clone of: added to
// the workspace after the feature was created, or removed from the feature.
func (ws *Workspace) MissingRepos(ft *Feature) []*WorkspaceRepo {
	var out []*WorkspaceRepo
	for _, r := range ws.Repos {
		if ft.bySource(r.Source.String()) == nil {
			out = append(out, r)
		}
	}
	return out
}

// CloneMissing clones the workspace repos a feature does not have yet. It
// tries them all and returns the ones it added.
func (m *Manager) CloneMissing(ctx context.Context, ft *Feature) ([]*RepoEntry, error) {
	ws, err := m.LoadWorkspace(ft.Workspace)
	if err != nil {
		return nil, err
	}
	var added []*RepoEntry
	var errs []error
	for _, r := range ws.MissingRepos(ft) {
		e, err := m.addClone(ctx, ft, r.Source, r.Folder, r.Mode)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Source, err))
			continue
		}
		added = append(added, e)
	}
	return added, errors.Join(errs...)
}

// ---- homes written before features existed

// oldFeature is a feature file of a jm where it was called a workspace and
// had contexts and rules of its own.
type oldFeature struct {
	Feature     `yaml:",inline"`
	Contexts    []string   `yaml:"contexts"`
	AutoApprove []RuleSpec `yaml:"auto_approve"`
}

var badNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// migrate gives every feature without a workspace one of its own, named
// after it, with its contexts, rules and repos. Folders and sandboxes stay
// where they are: sandboxes mount those paths.
func (h *Home) migrate() error {
	files, err := filepath.Glob(h.Path("ws-meta", "*.yaml"))
	if err != nil || len(files) == 0 {
		return err
	}
	orphan := func(o *oldFeature) bool {
		return o.Workspace == "" || !fileExists(h.Path("workspaces", o.Workspace+".yaml"))
	}
	todo := false
	used := map[string]bool{} // workspaces that have a feature
	for _, p := range files {
		var o oldFeature
		if readYAML(p, &o) != nil {
			continue
		}
		if orphan(&o) {
			todo = true
		} else {
			used[o.Workspace] = true
		}
	}
	if !todo {
		return nil
	}
	unlock, err := h.Lock("migrate")
	if err != nil {
		return err
	}
	defer unlock()
	for _, p := range files {
		slug := strings.TrimSuffix(filepath.Base(p), ".yaml")
		if err := h.migrateFeature(p, slug, orphan, used); err != nil {
			return fmt.Errorf("give feature %s a workspace: %w", slug, err)
		}
	}
	return nil
}

func (h *Home) migrateFeature(p, slug string, orphan func(*oldFeature) bool, used map[string]bool) error {
	unlock, err := h.Lock("feature:" + slug)
	if err != nil {
		return err
	}
	defer unlock()
	var o oldFeature
	if readYAML(p, &o) != nil || !orphan(&o) {
		return nil // unreadable, or another jm just did it
	}
	base := o.Workspace
	if base == "" {
		base = strings.TrimLeft(badNameChars.ReplaceAllString(slug, "-"), "._-")
		if base == "" {
			base = "workspace"
		}
		if len(base) > 50 {
			base = base[:50]
		}
	}
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	used[name] = true
	if !fileExists(h.Path("workspaces", name+".yaml")) {
		ws := &Workspace{Name: name, Contexts: o.Contexts, AutoApprove: o.AutoApprove, Memory: o.Memory, CPUs: o.CPUs, Created: o.Created}
		for _, n := range sortedRepoNames(&o.Feature) {
			e := o.Repos[n]
			ws.Repos = append(ws.Repos, &WorkspaceRepo{Folder: e.Name, Mode: e.Mode, Source: e.Source})
		}
		if err := writeYAML(h.Path("workspaces", name+".yaml"), ws); err != nil {
			return err
		}
	}
	o.Workspace = name
	return writeYAML(p, &o.Feature)
}
