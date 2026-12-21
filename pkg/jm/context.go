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
	Docs         string     `yaml:"docs,omitempty"`   // host folder, mounted read-only at /ctx/<name>
	Remote       string     `yaml:"remote,omitempty"` // e.g. github:acme or gitlab:acme/platform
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
	return writeYAML(h.contextPath(c.Name), c)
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
