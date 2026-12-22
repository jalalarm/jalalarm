package jm

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// Masks name repos by their full path without the server, like team/api. A *
// stands for a part of a name, a ** for any groups and names below. A mask
// can start with the server. Local repos go by folder name, those deeper in
// a local folder only by their full path.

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

// autoDenied checks the workspace's deny masks. They are read generously: in
// any case, and a mask without a slash means repos of that name anywhere.
func autoDenied(ws *Workspace, ctxs []*Context, src RepoSource) bool {
	names := []string{src.FullName, src.String()}
	if src.Kind == "local" {
		names = []string{src.Path}
		for _, c := range ctxs {
			for _, r := range c.LocalRepos() {
				if r.Source == src.Path {
					names = append(names, r.FullName)
				}
			}
		}
	}
	for _, mask := range ws.AutoDeny {
		mask = strings.ToLower(mask)
		for _, n := range names {
			n = strings.ToLower(n)
			if maskMatches(mask, n) || !strings.Contains(mask, "/") && maskMatches(mask, path.Base(n)) {
				return true
			}
		}
	}
	return false
}

// WorkspaceRules are the masks of repos whose requests are answered without
// asking the user. Deny wins over the others, and over rules of contexts.
type WorkspaceRules struct {
	Write []string `json:"write"`
	Read  []string `json:"read"`
	Deny  []string `json:"deny"`
}

// Rules lists the masks of a workspace.
func (ws *Workspace) Rules() WorkspaceRules {
	r := WorkspaceRules{Write: []string{}, Read: []string{}, Deny: append([]string{}, ws.AutoDeny...)}
	for _, a := range ws.AutoApprove {
		if a.Mode == "read" {
			r.Read = append(r.Read, a.Repos...)
		} else {
			r.Write = append(r.Write, a.Repos...)
		}
	}
	return r
}

// SetRules replaces the masks of a workspace. They hold for new requests.
func (m *Manager) SetRules(name string, r WorkspaceRules) error {
	for _, list := range []*[]string{&r.Write, &r.Read, &r.Deny} {
		var out []string
		for _, mask := range *list {
			mask, err := checkMask(mask)
			if err != nil {
				return err
			}
			if mask != "" && !slices.Contains(out, mask) {
				out = append(out, mask)
			}
		}
		*list = out
	}
	_, err := m.updateWorkspace(name, func(ws *Workspace) error {
		ws.AutoApprove, ws.AutoDeny = nil, r.Deny
		for _, a := range []RuleSpec{{Mode: "write", Repos: r.Write}, {Mode: "read", Repos: r.Read}} {
			if len(a.Repos) > 0 {
				ws.AutoApprove = append(ws.AutoApprove, a)
			}
		}
		return nil
	})
	return err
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
