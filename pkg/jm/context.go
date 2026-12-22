package jm

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Context bundles docs, a repo source and approval rules, e.g. "org".
type Context struct {
	Name         string     `yaml:"-"`
	Docs         string     `yaml:"docs,omitempty"`        // host folder, mounted read-only at /ctx/<name>
	Remote       string     `yaml:"remote,omitempty"`      // e.g. github:acme or gitlab:acme/platform
	Local        []string   `yaml:"local,omitempty"`       // local git repos, requested by folder name
	LocalRoots   []string   `yaml:"local_roots,omitempty"` // folders whose direct git subfolders can be requested
	DefaultRepos []string   `yaml:"default_repos,omitempty"`
	AutoApprove  []RuleSpec `yaml:"auto_approve,omitempty"`
	Policy       string     `yaml:"policy,omitempty"`
	SSHKey       string     `yaml:"ssh_key,omitempty"` // used for git on the host for repos of this context
	Notify       string     `yaml:"notify,omitempty"`  // optional webhook URL (ntfy, Slack) for requests
	Memory       string     `yaml:"memory,omitempty"`
	CPUs         int        `yaml:"cpus,omitempty"`
}

// RuleSpec is one auto-approve rule. In YAML it is either a glob string
// (write access) or {mode: read|write, repos: [globs]}.
type RuleSpec struct {
	Mode  string   `yaml:"mode,omitempty"`
	Repos []string `yaml:"repos"`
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
		if ok, _ := path.Match(g, repo); ok {
			return true
		}
	}
	return false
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
			return nil, fmt.Errorf("context %q not found (jm context add %s ...)", name, name)
		}
		return nil, err
	}
	c.Name = name
	c.Docs = expandTilde(c.Docs)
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
	if c.Remote != "" {
		if _, _, err := parseRemote(c.Remote); err != nil {
			return err
		}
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
	c.Local, c.LocalRoots = dedupe(c.Local), dedupe(c.LocalRoots)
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
// home: workspace folders there are written by agents.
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

// LocalRepos lists the local repos a context offers: its explicit repos,
// then the git folders directly inside its roots. Names are folder names.
func (c *Context) LocalRepos() []CatalogRepo {
	var out []CatalogRepo
	seen := map[string]bool{}
	add := func(p string) {
		n := filepath.Base(p)
		if seen[n] || validName("repo", n) != nil {
			return
		}
		seen[n] = true
		out = append(out, CatalogRepo{FullName: n, Description: "local: " + p})
	}
	for _, p := range c.Local {
		add(p)
	}
	for _, r := range c.LocalRoots {
		ents, _ := os.ReadDir(r)
		for _, e := range ents {
			if e.IsDir() && isGitDir(filepath.Join(r, e.Name())) {
				add(filepath.Join(r, e.Name()))
			}
		}
	}
	return out
}

// localPath finds a local repo by folder name, or "".
func (c *Context) localPath(name string) string {
	if validName("repo", name) != nil {
		return ""
	}
	for _, p := range c.Local {
		if filepath.Base(p) == name {
			return p
		}
	}
	for _, r := range c.LocalRoots {
		cand := filepath.Join(r, name)
		if st, err := os.Lstat(cand); err == nil && st.IsDir() && isGitDir(cand) {
			return cand
		}
	}
	return ""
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

// SelectContexts returns the contexts named by flags, else JM_CONTEXT,
// else the home default. It may return none.
func (h *Home) SelectContexts(names []string) ([]*Context, error) {
	if len(names) == 0 {
		if env := os.Getenv("JM_CONTEXT"); env != "" {
			names = strings.Split(env, ",")
		} else if cfg, err := h.Config(); err == nil && cfg.DefaultContext != "" {
			names = []string{cfg.DefaultContext}
		}
	}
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

// DocsMountPath is where a context's docs appear inside the sandbox.
func (c *Context) DocsMountPath() string { return filepath.Join("/ctx", c.Name) }
