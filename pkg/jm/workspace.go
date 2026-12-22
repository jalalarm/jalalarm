package jm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Workspace is workspaces/<name>.yaml: a group of features with the contexts
// they share. It has no repos, folder or sandbox: those belong to features.
type Workspace struct {
	Name        string     `yaml:"name"`
	Contexts    []string   `yaml:"contexts,omitempty"`
	AutoApprove []RuleSpec `yaml:"auto_approve,omitempty"` // see SetRules
	AutoDeny    []string   `yaml:"auto_deny,omitempty"`
	// Not offered by the CLI or the app for now, but still honored in the file.
	Memory  string    `yaml:"memory,omitempty"` // for new features
	CPUs    int       `yaml:"cpus,omitempty"`
	Created time.Time `yaml:"created"`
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

// NewWorkspace creates a workspace linked to the given contexts.
func (m *Manager) NewWorkspace(name string, contexts []string) (*Workspace, error) {
	if err := validName("workspace", name); err != nil {
		return nil, err
	}
	unlock, err := m.lockWorkspace(name)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if fileExists(m.workspacePath(name)) {
		return nil, fmt.Errorf("workspace %q already exists", name)
	}
	ctxs, err := m.Home.SelectContexts(contexts)
	if err != nil {
		return nil, err
	}
	ws := &Workspace{Name: name, Created: time.Now().UTC()}
	for _, c := range ctxs {
		ws.Contexts = append(ws.Contexts, c.Name)
	}
	return ws, m.saveWorkspace(ws)
}

func (m *Manager) lockWorkspace(name string) (func(), error) {
	return m.Home.Lock("workspace:" + name)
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
	projects, err := m.workspaceProjects(name)
	if err != nil {
		return err
	}
	if len(projects) > 0 {
		return fmt.Errorf("workspace %s is the default of project %s; give it another one first (jm set project <name> -w <ws>)", name, strings.Join(projects, ", "))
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
	return added && len(c.Docs) > 0 && n > 0, err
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

// SaveContext saves a context and updates the instructions of the features
// that use it.
func (m *Manager) SaveContext(c *Context) error {
	if err := m.Home.SaveContext(c); err != nil {
		return err
	}
	wss, err := m.Workspaces()
	if err != nil {
		return err
	}
	for _, ws := range wss {
		if slices.Contains(ws.Contexts, c.Name) {
			if _, err := m.rewriteDocs(ws.Name); err != nil {
				return err
			}
		}
	}
	return nil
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
// after it, with its contexts and rules. Folders and sandboxes stay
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
		if err := writeYAML(h.Path("workspaces", name+".yaml"), ws); err != nil {
			return err
		}
	}
	o.Workspace = name
	return writeYAML(p, &o.Feature)
}
