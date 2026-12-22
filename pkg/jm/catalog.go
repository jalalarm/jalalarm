package jm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// CatalogRepo is one repo a context offers.
type CatalogRepo struct {
	FullName    string `json:"full_name"`
	Description string `json:"description,omitempty"`
	Archived    bool   `json:"archived,omitempty"`
	Source      string `json:"source,omitempty"` // full path: a folder, or host/owner/name
}

type catalogFile struct {
	Fetched time.Time     `json:"fetched"`
	Repos   []CatalogRepo `json:"repos"`
}

const (
	catalogTTL = time.Hour
	// catalogMiss is how old a list may be when a repo is not in it.
	catalogMiss = time.Minute
)

// Offered lists every repo a context offers with its full path: local ones,
// then its servers'. Servers whose list could not be read are returned with
// the reason; the other repos are still there.
func (m *Manager) Offered(ctx context.Context, c *Context, refresh bool) ([]CatalogRepo, []ServerStatus) {
	maxAge := catalogTTL
	if refresh {
		maxAge = 0
	}
	lists := make([][]CatalogRepo, len(c.Servers))
	errs := make([]error, len(c.Servers))
	var wg sync.WaitGroup
	for i, s := range c.Servers {
		wg.Go(func() { lists[i], errs[i] = m.Catalog(ctx, s, maxAge) })
	}
	wg.Wait()
	out := c.LocalRepos()
	var failed []ServerStatus
	for i, s := range c.Servers {
		if errs[i] != nil {
			failed = append(failed, m.catalogProblem(ctx, s, errs[i]))
			continue
		}
		out = append(out, SearchCatalog(lists[i], "")...)
	}
	return out, failed
}

// catalogProblem says why a server's repo list could not be read: usually a
// missing login, else the error.
func (m *Manager) catalogProblem(ctx context.Context, s Server, err error) ServerStatus {
	st := m.ServerLogin(ctx, s.Host, s.Type, true)
	if st.State == LoginOK {
		st.State, st.Detail = LoginError, "repo list of "+s.String()+": "+errDetail(err)
	}
	return st
}

// Catalog lists the repos a server offers, from a list at most maxAge old.
func (m *Manager) Catalog(ctx context.Context, s Server, maxAge time.Duration) ([]CatalogRepo, error) {
	path := m.Home.Path("cache", "catalog", s.Type+"_"+strings.ReplaceAll(s.String(), "/", "_")+".json")
	if maxAge > 0 {
		var cf catalogFile
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &cf) == nil && time.Since(cf.Fetched) < maxAge {
			return cf.Repos, nil
		}
	}
	list := m.gitlabRepos
	if s.Type == "github" {
		list = m.githubRepos
	}
	all, err := list(ctx, s)
	if err != nil {
		return nil, err
	}
	var repos []CatalogRepo
	for _, r := range all {
		// Names that jm could not clone are left out.
		if src, err := remoteSource(s.Type, s.Host, r.FullName, ""); err == nil && s.has(r.FullName) {
			r.Source = src.String()
			repos = append(repos, r)
		}
	}
	b, _ := json.MarshalIndent(catalogFile{Fetched: time.Now().UTC(), Repos: repos}, "", " ")
	_ = writeFileAtomic(path, b, 0o600)
	return repos, nil
}

func (m *Manager) githubRepos(ctx context.Context, s Server) ([]CatalogRepo, error) {
	if s.Group != "" {
		out, err := m.tool(ctx, "gh", []string{"GH_HOST=" + s.Host}, "repo", "list", s.Group, "--limit", "5000", "--json", "nameWithOwner,description,isArchived")
		if err != nil {
			return nil, err
		}
		var raw []struct {
			NameWithOwner string `json:"nameWithOwner"`
			Description   string `json:"description"`
			IsArchived    bool   `json:"isArchived"`
		}
		if err := json.Unmarshal([]byte(out), &raw); err != nil {
			return nil, fmt.Errorf("gh repo list: %w", err)
		}
		var repos []CatalogRepo
		for _, r := range raw {
			repos = append(repos, CatalogRepo{FullName: r.NameWithOwner, Description: r.Description, Archived: r.IsArchived})
		}
		return repos, nil
	}
	out, err := m.tool(ctx, "gh", nil, "api", "--hostname", s.Host, "--paginate", "user/repos?per_page=100")
	if err != nil {
		return nil, err
	}
	return apiRepos(out)
}

func (m *Manager) gitlabRepos(ctx context.Context, s Server) ([]CatalogRepo, error) {
	get := func(path string) (string, error) {
		return m.tool(ctx, "glab", nil, "api", "--hostname", s.Host, "--paginate", path)
	}
	if s.Group == "" {
		out, err := get("projects?membership=true&per_page=100")
		if err != nil {
			return nil, err
		}
		return apiRepos(out)
	}
	name := url.PathEscape(s.Group)
	out, err := get("groups/" + name + "/projects?include_subgroups=true&with_shared=false&per_page=100")
	if err != nil && strings.Contains(errDetail(err), "404") && !strings.Contains(s.Group, "/") {
		// Not a group; maybe a user's own repos.
		if o, uerr := get("users/" + name + "/projects?per_page=100"); uerr == nil {
			out, err = o, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return apiRepos(out)
}

// apiRepos reads the pages of a GitHub or GitLab API repo list: one JSON
// array, or one after another.
func apiRepos(out string) ([]CatalogRepo, error) {
	var repos []CatalogRepo
	dec := json.NewDecoder(strings.NewReader(out))
	for {
		var page []struct {
			GitLab      string `json:"path_with_namespace"`
			GitHub      string `json:"full_name"`
			Description string `json:"description"`
			Archived    bool   `json:"archived"`
		}
		if err := dec.Decode(&page); err == io.EOF {
			return repos, nil
		} else if err != nil {
			return nil, fmt.Errorf("unexpected repo list: %w", err)
		}
		for _, r := range page {
			repos = append(repos, CatalogRepo{FullName: r.GitLab + r.GitHub, Description: r.Description, Archived: r.Archived})
		}
	}
}

// ResolveRequest resolves a repo an agent asks for by name: "api", "team/api"
// or "gl.company.com/team/api". It must be a local repo of a context, or in
// the list of one of their servers. For a server limited to a group the name
// is enough when its list can't be read.
func (m *Manager) ResolveRequest(ctx context.Context, ref string, ctxs []*Context) (RepoSource, error) {
	direct, err := ResolveRef(ref, ctxs, AgentRefs)
	if err != nil && !errors.Is(err, errNotOffered) {
		return RepoSource{}, err
	}
	if err == nil && direct.Kind == "local" {
		return direct, nil
	}
	name := strings.TrimSuffix(strings.Trim(strings.TrimSpace(ref), "/"), ".git")
	for _, p := range []string{"github:", "gitlab:"} {
		name = strings.TrimPrefix(name, p)
	}
	for _, maxAge := range []time.Duration{catalogTTL, catalogMiss} {
		found := map[string]RepoSource{}
		var exact []RepoSource
		var problems []string
		unread := false // the server that direct is on
		for _, c := range ctxs {
			for _, s := range c.Servers {
				repos, err := m.Catalog(ctx, s, maxAge)
				if err != nil {
					problems = append(problems, firstLine(m.catalogProblem(ctx, s, err).Problem()))
					unread = unread || s.Group != "" && s.Host == direct.Host && s.has(direct.FullName)
					continue
				}
				for _, r := range repos {
					full, src := strings.ToLower(r.FullName), strings.ToLower(r.Source)
					want := strings.ToLower(name)
					if full != want && src != want && (strings.Contains(want, "/") || pathBase(full) != want) {
						continue
					}
					rs, err := remoteSource(s.Type, s.Host, r.FullName, c.Name)
					if err != nil || found[rs.String()].Kind != "" {
						continue
					}
					found[rs.String()] = rs
					if full == strings.ToLower(s.Group)+"/"+want {
						exact = append(exact, rs)
					}
				}
			}
		}
		if len(found) > 1 && len(exact) == 1 {
			return exact[0], nil // group/api, not group/sub/api
		}
		if len(found) > 1 {
			return RepoSource{}, fmt.Errorf("%q could be %s: ask for one of them by its full name", ref, strings.Join(slices.Sorted(maps.Keys(found)), " or "))
		}
		for _, rs := range found {
			return rs, nil
		}
		if unread {
			return direct, nil
		}
		if len(problems) > 0 {
			return RepoSource{}, fmt.Errorf("repo %q not found; some servers could not be read: %s", ref, strings.Join(problems, "; "))
		}
	}
	return RepoSource{}, notOffered(ref)
}

// SearchCatalog filters repos by a case-insensitive substring of name or description.
func SearchCatalog(repos []CatalogRepo, q string) []CatalogRepo {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []CatalogRepo
	for _, r := range repos {
		if r.Archived {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(r.FullName), q) || strings.Contains(strings.ToLower(r.Description), q) {
			out = append(out, r)
		}
	}
	return out
}
