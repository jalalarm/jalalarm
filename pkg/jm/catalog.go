package jm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	pageSize  = 100 // the most GitLab and GitHub return at once
	pageWave  = 6   // pages asked for at the same time
	maxPages  = 200
	pageLimit = time.Minute // for one page
)

// Offered lists every repo a context offers with its full path: local ones,
// then its servers'. Servers whose list could not be read are returned with
// the reason; the other repos are still there. Lists may be up to maxAge old.
func (m *Manager) Offered(ctx context.Context, c *Context, maxAge time.Duration) ([]CatalogRepo, []ServerStatus) {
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

func (m *Manager) catalogPath(s Server) string {
	name := s.Type + "_" + strings.ReplaceAll(s.String(), "/", "_")
	if s.Archived {
		name += "+archived"
	}
	return m.Home.Path("cache", "catalog", name+".json")
}

// cachedCatalog is the saved list of a server, if it is at most maxAge old.
func (m *Manager) cachedCatalog(s Server, maxAge time.Duration) (catalogFile, bool) {
	var cf catalogFile
	b, err := os.ReadFile(m.catalogPath(s))
	if err != nil || json.Unmarshal(b, &cf) != nil || time.Since(cf.Fetched) >= maxAge {
		return catalogFile{}, false
	}
	return cf, true
}

// SearchOffered finds repos a context offers: its local ones, then up to
// pageSize of each server, and whether there are more. Without a query these
// are the ones changed last. Servers that could not be asked are returned
// with the reason. from limits where to look: local, remote or one server.
func (m *Manager) SearchOffered(ctx context.Context, c *Context, query, from string) (out []CatalogRepo, more bool, failed []ServerStatus) {
	var servers []Server
	for _, s := range c.Servers {
		if from == "" || from == "remote" || from == s.String() {
			servers = append(servers, s)
		}
	}
	lists := make([][]CatalogRepo, len(servers))
	full := make([]bool, len(servers))
	errs := make([]error, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() { lists[i], full[i], errs[i] = m.SearchServer(ctx, s, query) })
	}
	wg.Wait()
	if from == "" || from == "local" {
		out = SearchCatalog(c.LocalRepos(), query)
	}
	for i, s := range servers {
		if errs[i] != nil {
			failed = append(failed, m.catalogProblem(ctx, s, errs[i]))
			continue
		}
		out = append(out, lists[i]...)
		more = more || full[i]
	}
	return out, more, failed
}

// SearchServer finds up to pageSize repos a server offers, and whether there
// may be more. GitLab does the searching itself. GitHub can't search only the
// user's repos, so there the list is loaded once an hour and searched here.
func (m *Manager) SearchServer(ctx context.Context, s Server, query string) ([]CatalogRepo, bool, error) {
	q := strings.TrimPrefix(strings.TrimSpace(query), "https://")
	q = strings.Trim(strings.TrimPrefix(q, s.Host), "/")
	if s.Type == "github" {
		all, err := m.Catalog(ctx, s, catalogTTL)
		found := SearchCatalog(all, q)
		if err == nil && len(found) == 0 && q != "" {
			if all, err = m.Catalog(ctx, s, catalogMiss); err == nil { // maybe a new repo
				found = SearchCatalog(all, q)
			}
		}
		if len(found) > pageSize {
			return found[:pageSize], true, err
		}
		return found, false, err
	}
	// GitLab compares shorter words as a whole, so those are matched here.
	search := "order_by=last_activity_at&"
	if len(q) >= 3 {
		search += "search_namespaces=true&search=" + url.QueryEscape(q) + "&"
	}
	repos, err := m.gitlabRepos(ctx, s, search, false)
	if err != nil {
		return nil, false, err
	}
	old := 0
	for _, r := range repos {
		if r.Archived {
			old++
		}
	}
	more := old >= pageSize || len(repos)-old >= pageSize // they are separate lists
	repos = s.offers(repos)
	if len(q) < 3 {
		repos = SearchCatalog(repos, q)
	}
	return repos, more, nil
}

// named lists repos of a server that could be the one called name.
func (m *Manager) named(ctx context.Context, s Server, name string, maxAge time.Duration) ([]CatalogRepo, error) {
	if s.Type == "github" {
		return m.Catalog(ctx, s, maxAge)
	}
	name = strings.TrimPrefix(name, s.Host+"/")
	search := "search=" + url.QueryEscape(name) + "&"
	if strings.Contains(name, "/") {
		search = "search_namespaces=true&" + search
	}
	repos, err := m.gitlabRepos(ctx, s, search, true)
	return s.offers(repos), err
}

// offers completes the repos of a server's answer with their full path.
// Names that jm could not clone or that are outside the group are left out,
// and archived repos unless the server is set to offer them.
func (s Server) offers(all []CatalogRepo) []CatalogRepo {
	var repos []CatalogRepo
	for _, r := range all {
		if src, err := remoteSource(s.Type, s.Host, r.FullName, ""); err == nil && s.has(r.FullName) && (s.Archived || !r.Archived) {
			r.Source = src.String()
			repos = append(repos, r)
		}
	}
	return repos
}

// Catalog lists the repos a server offers, from a list at most maxAge old.
func (m *Manager) Catalog(ctx context.Context, s Server, maxAge time.Duration) ([]CatalogRepo, error) {
	if cf, ok := m.cachedCatalog(s, maxAge); ok {
		return cf.Repos, nil
	}
	// Whoever waits here for the same list uses the one just loaded.
	asked := time.Now()
	unlock, err := m.Home.Lock("catalog:" + m.catalogPath(s))
	if err != nil {
		return nil, err
	}
	defer unlock()
	if cf, ok := m.cachedCatalog(s, catalogTTL); ok && cf.Fetched.After(asked) {
		return cf.Repos, nil
	}
	var all []CatalogRepo
	if s.Type == "github" {
		all, err = m.githubRepos(ctx, s)
	} else {
		all, err = m.gitlabRepos(ctx, s, "", true)
	}
	if err != nil {
		return nil, err
	}
	repos := s.offers(all)
	b, _ := json.MarshalIndent(catalogFile{Fetched: time.Now().UTC(), Repos: repos}, "", " ")
	_ = writeFileAtomic(m.catalogPath(s), b, 0o600)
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
	return m.pages(ctx, "gh", s.Host, "user/repos?sort=pushed&", true)
}

// gitlabRepos reads a server's repos that fit the search parameters: all, or
// only the first page. Archived ones come last, if the server offers them.
func (m *Manager) gitlabRepos(ctx context.Context, s Server, search string, all bool) ([]CatalogRepo, error) {
	if !s.Archived {
		return m.gitlabList(ctx, s, search, false, all)
	}
	var old []CatalogRepo
	var oldErr error
	var wg sync.WaitGroup
	wg.Go(func() { old, oldErr = m.gitlabList(ctx, s, search, true, all) })
	repos, err := m.gitlabList(ctx, s, search, false, all)
	wg.Wait()
	if err = errors.Join(err, oldErr); err != nil {
		return nil, err
	}
	for i := range old {
		old[i].Archived = true // short records do not say
	}
	return append(repos, old...), nil
}

// gitlabList reads either the archived repos or the others.
func (m *Manager) gitlabList(ctx context.Context, s Server, search string, archived, all bool) ([]CatalogRepo, error) {
	// Short records: full ones take GitLab several times as long.
	params := fmt.Sprintf("simple=true&archived=%t&%s", archived, search)
	if s.Group == "" {
		return m.pages(ctx, "glab", s.Host, "projects?membership=true&"+params, all)
	}
	name := url.PathEscape(s.Group)
	repos, err := m.pages(ctx, "glab", s.Host, "groups/"+name+"/projects?include_subgroups=true&with_shared=false&"+params, all)
	if err != nil && strings.Contains(errDetail(err), "404") && !strings.Contains(s.Group, "/") {
		// Not a group; maybe a user's own repos.
		if own, uerr := m.pages(ctx, "glab", s.Host, "users/"+name+"/projects?"+params, all); uerr == nil {
			return own, nil
		}
	}
	return repos, err
}

// pages reads a repo list of a server's API: the first page and, if all is
// set, the others, several at a time until one is not full.
func (m *Manager) pages(ctx context.Context, tool, host, query string, all bool) ([]CatalogRepo, error) {
	get := func(page int) ([]CatalogRepo, error) {
		ctx, cancel := context.WithTimeout(ctx, pageLimit)
		defer cancel()
		out, err := m.tool(ctx, tool, nil, "api", "--hostname", host, fmt.Sprintf("%sper_page=%d&page=%d", query, pageSize, page))
		if ctx.Err() != nil {
			return nil, fmt.Errorf("no answer within %s", pageLimit)
		}
		if err != nil {
			return nil, err
		}
		return apiRepos(out)
	}
	repos, err := get(1)
	if err != nil || !all || len(repos) < pageSize {
		return repos, err
	}
	for first := 2; first <= maxPages; first += pageWave {
		pages, errs := make([][]CatalogRepo, pageWave), make([]error, pageWave)
		var wg sync.WaitGroup
		for i := range pageWave {
			wg.Go(func() { pages[i], errs[i] = get(first + i) })
		}
		wg.Wait()
		for i := range pageWave {
			if errs[i] != nil {
				return nil, errs[i]
			}
			repos = append(repos, pages[i]...)
			if len(pages[i]) < pageSize {
				return repos, nil
			}
		}
	}
	return repos, nil
}

// apiRepos reads a page of a GitHub or GitLab API repo list.
func apiRepos(out string) ([]CatalogRepo, error) {
	var page []struct {
		GitLab      string `json:"path_with_namespace"`
		GitHub      string `json:"full_name"`
		Description string `json:"description"`
		Archived    bool   `json:"archived"`
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		return nil, fmt.Errorf("unexpected repo list: %w", err)
	}
	repos := make([]CatalogRepo, 0, len(page))
	for _, r := range page {
		repos = append(repos, CatalogRepo{FullName: r.GitLab + r.GitHub, Description: r.Description, Archived: r.Archived})
	}
	return repos, nil
}

// ServerGroups finds up to pageSize groups of a GitLab server, or
// organizations of a GitHub one, that the user is a member of, and whether
// there may be more.
func (m *Manager) ServerGroups(ctx context.Context, s Server, query string) ([]string, bool, error) {
	q := strings.ToLower(strings.Trim(strings.TrimSpace(query), "/"))
	path := fmt.Sprintf("user/orgs?per_page=%d", pageSize)
	if s.Type == "gitlab" {
		path = fmt.Sprintf("groups?min_access_level=10&order_by=path&per_page=%d", pageSize)
		if len(q) >= 3 { // shorter words match only as a whole
			path += "&search=" + url.QueryEscape(q)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, pageLimit)
	defer cancel()
	out, err := m.tool(ctx, serverTool(s.Type), nil, "api", "--hostname", s.Host, path)
	if ctx.Err() != nil {
		return nil, false, fmt.Errorf("no answer within %s", pageLimit)
	}
	if err != nil {
		return nil, false, errors.New(errDetail(err))
	}
	var list []struct {
		GitLab string `json:"full_path"`
		GitHub string `json:"login"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, false, fmt.Errorf("unexpected group list: %w", err)
	}
	groups := []string{}
	for _, g := range list {
		if n := g.GitLab + g.GitHub; strings.Contains(strings.ToLower(n), q) {
			groups = append(groups, n)
		}
	}
	slices.Sort(groups)
	return groups, len(list) >= pageSize, nil
}

// ResolveRequest resolves a repo an agent asks for by name: "api", "team/api"
// or "gl.company.com/team/api". It must be a local repo of a context, or among the
// repos of one of their servers. For a server limited to a group the name
// is enough when the server can't be asked.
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
				repos, err := m.named(ctx, s, name, maxAge)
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
		if q == "" || strings.Contains(strings.ToLower(r.FullName), q) || strings.Contains(strings.ToLower(r.Description), q) {
			out = append(out, r)
		}
	}
	return out
}
