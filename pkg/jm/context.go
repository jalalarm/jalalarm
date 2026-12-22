package jm

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Context bundles docs, where repos come from and approval rules, e.g. "org".
type Context struct {
	Name        string     `yaml:"-" json:"name"`
	Prompt      string     `yaml:"prompt,omitempty" json:"prompt"`           // instructions for the agents of linked workspaces
	Docs        PathList   `yaml:"docs,omitempty" json:"docs"`               // host folders, mounted read-only under /ctx/<name>
	Servers     []Server   `yaml:"servers,omitempty" json:"servers"`         // Git servers it offers repos from
	Archived    bool       `yaml:"archived,omitempty" json:"archived"`       // offer archived repos of all servers too
	Local       []string   `yaml:"local,omitempty" json:"local"`             // local git repos, requested by folder name
	LocalRoots  []string   `yaml:"local_roots,omitempty" json:"local_roots"` // folders whose git subfolders can be requested
	LocalDepth  int        `yaml:"local_depth,omitempty" json:"local_depth"` // how deep to look in LocalRoots, see localDepth; 1: directly inside
	AutoApprove []RuleSpec `yaml:"auto_approve,omitempty" json:"auto_approve"`
	Policy      string     `yaml:"policy,omitempty" json:"policy"`
	SSHKey      string     `yaml:"ssh_key,omitempty" json:"ssh_key"` // used for git on the host for repos of this context
	Memory      string     `yaml:"memory,omitempty" json:"memory"`
	CPUs        int        `yaml:"cpus,omitempty" json:"cpus"`
}

// PathList is a list of paths. In YAML a single path may stand alone, as
// jm wrote it when a context had one docs folder.
type PathList []string

func (l *PathList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*l = nil
		if n.Value != "" {
			*l = PathList{n.Value}
		}
		return nil
	}
	return n.Decode((*[]string)(l))
}

// RuleSpec is one auto-approve rule. In YAML it is either a glob string
// (write access) or {mode: read|write, repos: [globs]}.
type RuleSpec struct {
	Mode  string   `yaml:"mode,omitempty" json:"mode"`
	Repos []string `yaml:"repos" json:"repos"`
}

func (r *RuleSpec) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		r.Mode = "write"
		r.Repos = []string{n.Value}
		return nil
	}
	type plain RuleSpec
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	*r = RuleSpec(p)
	if r.Mode == "" {
		r.Mode = "write"
	}
	if r.Mode != "write" && r.Mode != "read" {
		return fmt.Errorf("auto_approve: mode must be read or write, got %q", r.Mode)
	}
	return nil
}

func (r RuleSpec) MarshalYAML() (any, error) {
	if r.Mode == "write" && len(r.Repos) == 1 {
		return r.Repos[0], nil
	}
	type plain RuleSpec
	return plain(r), nil
}

// Allows reports whether the rule approves repo (owner/name) in mode.
// A write rule also approves read requests.
func (r RuleSpec) Allows(repo, mode string) bool {
	if r.Mode == "read" && mode != "read" {
		return false
	}
	for _, g := range r.Repos {
		if maskMatches(g, repo) {
			return true
		}
	}
	return false
}

// onServer is the part of a rule whose masks start with a server.
func (r RuleSpec) onServer(host string) RuleSpec {
	var masks []string
	for _, g := range r.Repos {
		if strings.HasPrefix(g, host+"/") {
			masks = append(masks, g)
		}
	}
	return RuleSpec{Mode: r.Mode, Repos: masks}
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

func validName(kind, n string) error {
	if !nameRe.MatchString(n) {
		return fmt.Errorf("invalid %s name %q (letters, digits, . _ -)", kind, n)
	}
	return nil
}

func (h *Home) contextPath(name string) string { return h.Path("contexts", name+".yaml") }

func (h *Home) LoadContext(name string) (*Context, error) {
	if err := validName("context", name); err != nil {
		return nil, err
	}
	var c Context
	if err := readYAML(h.contextPath(name), &c); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("context %q not found (jm create ctx %s ...)", name, name)
		}
		return nil, err
	}
	c.Name = name
	// Older versions had one remote on a public server.
	var old struct {
		Remote string `yaml:"remote"`
	}
	if err := readYAML(h.contextPath(name), &old); err == nil && old.Remote != "" && len(c.Servers) == 0 {
		prov, group, _ := strings.Cut(old.Remote, ":")
		s, err := Server{Host: providers[prov], Type: prov, Group: group}.check()
		if err != nil {
			return nil, fmt.Errorf("context %s: remote %q: %w", name, old.Remote, err)
		}
		c.Servers = []Server{s}
	}
	for i := range c.Servers {
		c.Servers[i].Archived = c.Archived
	}
	for i := range c.Docs {
		c.Docs[i] = expandTilde(c.Docs[i])
	}
	c.SSHKey = expandTilde(c.SSHKey)
	for i := range c.Local {
		c.Local[i] = expandTilde(c.Local[i])
	}
	for i := range c.LocalRoots {
		c.LocalRoots[i] = expandTilde(c.LocalRoots[i])
	}
	return &c, nil
}

func (h *Home) SaveContext(c *Context) error {
	if err := validName("context", c.Name); err != nil {
		return err
	}
	var servers []Server
	for _, s := range c.Servers {
		s, err := s.check()
		if err != nil {
			return err
		}
		same := func(o Server) bool { return o.Type == s.Type && o.String() == s.String() }
		if !slices.ContainsFunc(servers, same) {
			s.Archived = c.Archived
			servers = append(servers, s)
		}
	}
	c.Servers = servers
	c.Prompt = strings.TrimSpace(c.Prompt)
	if c.LocalDepth < 0 || c.LocalDepth > maxLocalDepth {
		return fmt.Errorf("the depth of local folders must be 1 to %d, not %d", maxLocalDepth, c.LocalDepth)
	}
	names := map[string]string{}
	for i, p := range c.Local {
		abs, err := h.checkLocalPath(p)
		if err != nil {
			return err
		}
		if !isGitDir(abs) {
			return fmt.Errorf("local repo %s is not a git repository", abs)
		}
		n := filepath.Base(abs)
		if other, dup := names[n]; dup && other != abs {
			return fmt.Errorf("local repos %s and %s have the same name %q", other, abs, n)
		}
		names[n] = abs
		c.Local[i] = abs
	}
	for i, p := range c.LocalRoots {
		abs, err := h.checkLocalPath(p)
		if err != nil {
			return err
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			return fmt.Errorf("local root %s is not a folder", abs)
		}
		c.LocalRoots[i] = abs
	}
	for i, p := range c.Docs {
		abs, err := filepath.Abs(expandTilde(p))
		if err != nil {
			return err
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			return fmt.Errorf("docs folder %s is not a folder", abs)
		}
		c.Docs[i] = abs
	}
	c.Local, c.LocalRoots, c.Docs = dedupe(c.Local), dedupe(c.LocalRoots), dedupe(c.Docs)
	return writeYAML(h.contextPath(c.Name), c)
}

func dedupe(list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// checkLocalPath makes a path absolute and refuses anything inside the jm
// home: feature folders there are written by agents.
func (h *Home) checkLocalPath(p string) (string, error) {
	abs, err := filepath.Abs(expandTilde(p))
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	home := h.Dir
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	if abs == home || strings.HasPrefix(abs, home+string(filepath.Separator)) || strings.HasPrefix(home, abs+string(filepath.Separator)) {
		return "", fmt.Errorf("%s overlaps the jm home %s", abs, h.Dir)
	}
	return abs, nil
}

// How deep to look for repos in local folders: unless set, and at most.
const (
	DefaultLocalDepth = 4
	maxLocalDepth     = 10
)

func (c *Context) localDepth() int {
	if c.LocalDepth == 0 {
		return DefaultLocalDepth
	}
	return c.LocalDepth
}

// LocalRepos lists the local repos a context offers: its explicit repos,
// then the git folders in its roots, down to localDepth. A repo is called by
// its folder name; one deeper in a root by its path from there, such as
// work/platform/api for ~/work/platform/api.
func (c *Context) LocalRepos() []CatalogRepo {
	var out []CatalogRepo
	seen := map[string]bool{} // names and paths
	add := func(n, p string) {
		if seen[n] || seen[p] || validName("repo", filepath.Base(p)) != nil {
			return
		}
		seen[n], seen[p] = true, true
		out = append(out, CatalogRepo{FullName: n, Source: p, Description: "local: " + p})
	}
	for _, p := range c.Local {
		add(filepath.Base(p), p)
	}
	// Symlinks are not followed, and nothing inside a repo, a hidden folder
	// or node_modules is offered.
	var walk func(dir, name string, depth int)
	walk = func(dir, name string, depth int) {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(dir, e.Name())
			sub := name + "/" + strings.TrimLeft(badNameChars.ReplaceAllString(e.Name(), "-"), "-")
			switch {
			case isGitDir(p) && depth == 1:
				add(e.Name(), p)
			case isGitDir(p):
				add(sub, p)
			case depth < c.localDepth() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "node_modules":
				walk(p, sub, depth+1)
			}
		}
	}
	for _, r := range c.LocalRoots {
		walk(r, strings.TrimLeft(badNameChars.ReplaceAllString(filepath.Base(r), "-"), "-"), 1)
	}
	return out
}

// findLocal finds the local repo contexts offer under a name, or by its
// folder name if only one has it. It returns no path if there is none.
func findLocal(name string, contexts []*Context) (RepoSource, error) {
	var byFolder []RepoSource
	var names []string
	for _, c := range contexts {
		for _, r := range c.LocalRepos() {
			src := RepoSource{Kind: "local", Path: r.Source, Context: c.Name}
			if r.FullName == name {
				return src, nil
			}
			if filepath.Base(r.Source) == name && !slices.ContainsFunc(byFolder, func(o RepoSource) bool { return o.Path == r.Source }) {
				byFolder, names = append(byFolder, src), append(names, r.FullName)
			}
		}
	}
	if len(byFolder) > 1 {
		return RepoSource{}, fmt.Errorf("%q could be %s: ask for one of them by its full name", name, strings.Join(names, " or "))
	}
	if len(byFolder) == 1 {
		return byFolder[0], nil
	}
	return RepoSource{}, nil
}

func (h *Home) ListContexts() ([]string, error) {
	ents, err := os.ReadDir(h.Path("contexts"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if n, ok := strings.CutSuffix(e.Name(), ".yaml"); ok && !e.IsDir() {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, nil
}

// SelectContexts loads the named contexts. There is no default context:
// with no names it returns none.
func (h *Home) SelectContexts(names []string) ([]*Context, error) {
	var out []*Context
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		c, err := h.LoadContext(n)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// DocsMount is a docs folder of a context and where a sandbox sees it.
type DocsMount struct {
	Context string `yaml:"context"`
	Host    string `yaml:"host"`
	Path    string `yaml:"path"`
}

// DocsMounts are where a new sandbox mounts the context's docs: one folder at
// /ctx/<name>, several at /ctx/<name>/<folder>, numbered when names repeat.
func (c *Context) DocsMounts() []DocsMount {
	root := path.Join("/ctx", c.Name)
	if len(c.Docs) == 1 {
		return []DocsMount{{c.Name, c.Docs[0], root}}
	}
	var out []DocsMount
	taken := map[string]bool{}
	for _, d := range c.Docs {
		base := strings.Trim(badNameChars.ReplaceAllString(filepath.Base(d), "-"), ".-")
		if base == "" {
			base = "docs"
		}
		name := base
		for i := 2; taken[name]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		taken[name] = true
		out = append(out, DocsMount{c.Name, d, path.Join(root, name)})
	}
	return out
}

// ContextItem is one thing a context holds, as jm get ctx lists it.
type ContextItem struct {
	Type    string `json:"type"`
	Address string `json:"address"`
}

// Items lists what a context holds: prompt, servers, local repos and roots, docs,
// auto-approve rules, settings, then the given workspaces
// that link it.
func (c *Context) Items(workspaces []string) []ContextItem {
	var out []ContextItem
	add := func(typ string, vals ...string) {
		for _, v := range vals {
			if v != "" {
				out = append(out, ContextItem{typ, v})
			}
		}
	}
	add("prompt", oneLine(c.Prompt))
	for _, s := range c.Servers {
		add("server", s.String())
	}
	if c.Archived {
		add("archived", "included")
	}
	add("local", c.Local...)
	add("local-root", c.LocalRoots...)
	if len(c.LocalRoots) > 0 {
		add("local-depth", fmt.Sprint(c.localDepth()))
	}
	add("docs", c.Docs...)
	for _, r := range c.AutoApprove {
		typ := "auto-approve"
		if r.Mode == "read" {
			typ = "auto-approve-read"
		}
		add(typ, r.Repos...)
	}
	add("ssh-key", c.SSHKey)
	add("policy", c.Policy)
	add("memory", c.Memory)
	if c.CPUs > 0 {
		add("cpus", strconv.Itoa(c.CPUs))
	}
	add("workspace", workspaces...)
	return out
}
