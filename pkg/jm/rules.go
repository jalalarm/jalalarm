package jm

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// Masks name repos by their path, like team/api, and can start with the
// server. A * stands for a part of a name, a ** for any groups and names
// below. A mask without a slash means repos of that name anywhere, so * is
// every repo. Case does not matter. All lists read masks the same way; only
// approving is stricter for local repos deep in a folder, see approveNames.

// maskMatches compares a mask with a repo's path. A full path on this
// computer needs a mask that is one too: masks for other repos must not
// cover it.
func maskMatches(mask, repo string) bool {
	if strings.HasPrefix(repo, "/") != strings.HasPrefix(mask, "/") {
		return false
	}
	return partsMatch(strings.Split(mask, "/"), strings.Split(repo, "/"))
}

func partsMatch(mask, repo []string) bool {
	if len(mask) == 0 || len(repo) == 0 {
		return len(mask) == len(repo)
	}
	if mask[0] == "**" {
		return partsMatch(mask[1:], repo[1:]) || partsMatch(mask, repo[1:])
	}
	ok, _ := path.Match(mask[0], repo[0])
	return ok && partsMatch(mask[1:], repo[1:])
}

// repoNames is what masks are compared with: the paths of a repo, and its
// names for masks without a slash.
type repoNames struct{ paths, names []string }

func (r repoNames) in(mask string) bool {
	mask = strings.ToLower(mask)
	fits := func(n string) bool { return maskMatches(mask, strings.ToLower(n)) }
	return slices.ContainsFunc(r.paths, fits) || !strings.Contains(mask, "/") && slices.ContainsFunc(r.names, fits)
}

func remoteNames(src RepoSource) repoNames {
	return repoNames{[]string{src.FullName, src.String()}, []string{path.Base(src.FullName)}}
}

// denyNames are all names a repo has.
func denyNames(ctxs []*Context, src RepoSource) repoNames {
	if src.Kind != "local" {
		return remoteNames(src)
	}
	r := repoNames{[]string{src.Path}, []string{path.Base(src.Path)}}
	for _, c := range ctxs {
		for _, o := range c.LocalRepos() {
			if o.Source == src.Path {
				r.paths, r.names = append(r.paths, o.FullName), append(r.names, path.Base(o.FullName))
			}
		}
	}
	return r
}

// approveNames are the same for a remote repo. A local one has its path and,
// unless it is deeper in a local folder, its name: a mask for other repos
// must not approve one the user may not know is offered.
func approveNames(ctxs []*Context, src RepoSource) repoNames {
	if src.Kind != "local" {
		return remoteNames(src)
	}
	r := repoNames{paths: []string{src.Path}}
	for _, c := range ctxs {
		if c.Name != src.Context {
			continue
		}
		for _, o := range c.LocalRepos() {
			if o.Source == src.Path && !strings.Contains(o.FullName, "/") {
				r.names = append(r.names, o.FullName)
			}
		}
	}
	return r
}

// autoDenied checks the deny masks of the workspace and its contexts.
func autoDenied(ws *Workspace, ctxs []*Context, src RepoSource) bool {
	names := denyNames(ctxs, src)
	return slices.ContainsFunc(ws.AutoDeny, names.in) ||
		slices.ContainsFunc(ctxs, func(c *Context) bool { return slices.ContainsFunc(c.AutoDeny, names.in) })
}

// RequestRules are the masks of repos whose requests are answered without
// asking the user. A workspace and each context have their own; those of a
// context hold in every workspace that links it. Deny wins over the others,
// wherever it is set.
type RequestRules struct {
	Write []string `json:"write"`
	Read  []string `json:"read"`
	Deny  []string `json:"deny"`
}

func requestRules(approve []RuleSpec, deny []string) RequestRules {
	r := RequestRules{Write: []string{}, Read: []string{}, Deny: append([]string{}, deny...)}
	for _, a := range approve {
		if a.Mode == "read" {
			r.Read = append(r.Read, a.Repos...)
		} else {
			r.Write = append(r.Write, a.Repos...)
		}
	}
	return r
}

// Rules lists the masks of a workspace.
func (ws *Workspace) Rules() RequestRules { return requestRules(ws.AutoApprove, ws.AutoDeny) }

// Rules lists the masks of a context.
func (c *Context) Rules() RequestRules { return requestRules(c.AutoApprove, c.AutoDeny) }

// specs checks the masks and returns them as they are saved.
func (r RequestRules) specs() (approve []RuleSpec, deny []string, err error) {
	for _, list := range []*[]string{&r.Write, &r.Read, &r.Deny} {
		var out []string
		for _, mask := range *list {
			mask, err := checkMask(mask)
			if err != nil {
				return nil, nil, err
			}
			if mask != "" && !slices.Contains(out, mask) {
				out = append(out, mask)
			}
		}
		*list = out
	}
	for _, a := range []RuleSpec{{Mode: "write", Repos: r.Write}, {Mode: "read", Repos: r.Read}} {
		if len(a.Repos) > 0 {
			approve = append(approve, a)
		}
	}
	return approve, r.Deny, nil
}

// SetRules replaces the masks of a workspace. They hold for new requests.
func (m *Manager) SetRules(name string, r RequestRules) error {
	approve, deny, err := r.specs()
	if err != nil {
		return err
	}
	_, err = m.updateWorkspace(name, func(ws *Workspace) error {
		ws.AutoApprove, ws.AutoDeny = approve, deny
		return nil
	})
	return err
}

// SetContextRules is SetRules for a context.
func (m *Manager) SetContextRules(name string, r RequestRules) error {
	approve, deny, err := r.specs()
	if err != nil {
		return err
	}
	c, err := m.Home.LoadContext(name)
	if err != nil {
		return err
	}
	c.AutoApprove, c.AutoDeny = approve, deny
	return m.SaveContext(c)
}

func checkMask(mask string) (string, error) {
	s := strings.TrimPrefix(strings.TrimSpace(mask), "https://")
	s = strings.TrimSuffix(strings.TrimRight(expandTilde(s), "/"), ".git")
	if s == "" {
		if strings.TrimSpace(mask) != "" {
			return "", fmt.Errorf("invalid mask %q", mask)
		}
		return "", nil
	}
	for i, part := range strings.Split(s, "/") {
		_, err := path.Match(part, "")
		if err != nil || part == "" && i > 0 || part != "**" && strings.Contains(part, "**") || strings.ContainsFunc(part, func(r rune) bool { return r < ' ' }) {
			return "", fmt.Errorf("invalid mask %q: want e.g. team/api, team/lib-* or team/**", mask)
		}
	}
	return s, nil
}
