package jm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxSearchNames = 20 // names in one search
	maxFound       = 10 // packages for one name
	maxWithFiles   = 3  // of these, the newest ones listed with their files
	maxRoots       = 30 // groups searched on a server without a group
	searchTime     = 45 * time.Second
	rootsTTL       = 10 * time.Minute
)

// PackageQuery names a package an agent looks for.
type PackageQuery struct {
	Name    string `json:"name" jsonschema:"package name, or a part of it"`
	Version string `json:"version,omitempty" jsonschema:"exact version, e.g. from a lock file; without it the newest are listed"`
}

// FoundPackage is a version of a package in a registry.
type FoundPackage struct {
	Name    string      `json:"name"`
	Version string      `json:"version"`
	Type    string      `json:"type"`
	Project string      `json:"project"` // full path of the repo it belongs to
	Files   []FoundFile `json:"files,omitempty"`
	Note    string      `json:"note,omitempty"`
}

// FoundFile is a file of a package; URL is what Download takes.
type FoundFile struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// PackageMatch is what was found for one query. Repos are those with that
// name, because a dependency may come from a repo instead of a registry.
type PackageMatch struct {
	Name     string         `json:"name"`
	Packages []FoundPackage `json:"packages"`
	Repos    []catRepo      `json:"repos,omitempty"`
	Note     string         `json:"note,omitempty"`
}

// PackageSearchResult answers an agent's search.
type PackageSearchResult struct {
	Results []PackageMatch `json:"results"`
	Note    string         `json:"note,omitempty"`
}

// apiPackage is a package as GitLab lists it.
type apiPackage struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Type        string `json:"package_type"`
	ProjectID   int64  `json:"project_id"`
	ProjectPath string `json:"project_path"`
	host        string
}

// groupRoots remembers which groups to search on a server.
type groupRoots struct {
	mu sync.Mutex
	m  map[string]cachedRoots
}

type cachedRoots struct {
	roots []string
	at    time.Time
}

// SearchPackages looks for packages on the GitLab servers of a feature's
// contexts, and for repos of the same name on all of them.
func (m *Manager) SearchPackages(ctx context.Context, ft *Feature, queries []PackageQuery) (PackageSearchResult, error) {
	if len(queries) == 0 || len(queries) > maxSearchNames {
		return PackageSearchResult{Note: fmt.Sprintf("give 1 to %d packages", maxSearchNames)}, nil
	}
	ctxs, err := m.Contexts(ft)
	if err != nil {
		return PackageSearchResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	var notes noteSet
	slots := make(chan struct{}, 8)
	get := func(s Server, endpoint string, to any) error {
		slots <- struct{}{}
		defer func() { <-slots }()
		out, err := m.tool(ctx, "glab", nil, "api", "--hostname", s.Host, "--method", "GET", endpoint)
		if err != nil {
			return err
		}
		return json.Unmarshal([]byte(out), to)
	}

	// Where to look: the group of each server, or all groups of the user.
	type place struct {
		s     Server
		group string
	}
	var places []place
	for _, s := range gitlabServers(ctxs) {
		if s.Group != "" {
			places = append(places, place{s, s.Group})
			continue
		}
		roots, err := m.packageRoots(s, get)
		if err != nil {
			notes.add(firstLine(m.catalogProblem(ctx, s, err).Problem()))
			continue
		}
		if len(roots) > maxRoots {
			notes.add(fmt.Sprintf("%s: searched only %d of your user's %d groups; the user can limit the server to a group", s.Host, maxRoots, len(roots)))
			roots = roots[:maxRoots]
		}
		for _, g := range roots {
			places = append(places, place{s, g})
		}
	}

	res := PackageSearchResult{Results: make([]PackageMatch, len(queries))}
	var wg sync.WaitGroup
	for i, q := range queries {
		q.Name, q.Version = strings.TrimSpace(q.Name), strings.TrimSpace(q.Version)
		out := &res.Results[i]
		*out = PackageMatch{Name: q.Name, Packages: []FoundPackage{}}
		if len(q.Name) < 2 || len(q.Name) > 200 {
			out.Note = "give at least two letters of the name"
			continue
		}
		wg.Go(func() {
			lists := make([][]apiPackage, len(places))
			var in sync.WaitGroup
			for j, p := range places {
				in.Go(func() {
					end := fmt.Sprintf("groups/%s/packages?order_by=created_at&sort=desc&per_page=100&package_name=%s", url.PathEscape(p.group), url.QueryEscape(q.Name))
					if q.Version != "" {
						end += "&package_version=" + url.QueryEscape(q.Version)
					}
					if err := get(p.s, end, &lists[j]); err != nil {
						// Groups can have packages switched off.
						if d := errDetail(err); !strings.Contains(d, "404") && !strings.Contains(d, "403") {
							notes.add(p.s.Host + "/" + p.group + ": " + firstLine(d))
						}
						return
					}
					for k := range lists[j] {
						lists[j][k].host = p.s.Host
					}
				})
			}
			var repos []catRepo
			in.Go(func() {
				found, note := m.offeredRepos(ctx, ft, ctxs, repoName(q.Name))
				notes.add(note)
				repos = nearest(found, repoName(q.Name))
			})
			in.Wait()
			found, all := bestPackages(slices.Concat(lists...), q.Name)
			out.Repos = repos
			out.Packages = make([]FoundPackage, len(found))
			for k, p := range found {
				out.Packages[k] = FoundPackage{Name: p.Name, Version: p.Version, Type: p.Type, Project: p.host + "/" + p.ProjectPath}
				if k >= maxWithFiles {
					continue
				}
				in.Go(func() {
					f := &out.Packages[k]
					if codePackage(p.Type) {
						f.Note = "this is the code of the project: use request_repo"
						return
					}
					var files []packageFileInfo
					if err := get(Server{Host: p.host}, fmt.Sprintf("projects/%d/packages/%d/package_files?per_page=100", p.ProjectID, p.ID), &files); err != nil {
						f.Note = "its files could not be listed: " + firstLine(errDetail(err))
						return
					}
					if f.Files = packageFiles(p, files); len(f.Files) == 0 {
						f.Note = "no download addresses known for this type"
					}
				})
			}
			in.Wait()
			switch {
			case len(found) == 0 && len(repos) > 0:
				out.Note = "No such package. It may come from one of these repos: use request_repo with mode read."
			case len(found) == 0:
				out.Note = "Nothing found. Try a part of the name, or no version."
			case all > len(found) || len(found) > maxWithFiles:
				out.Note = fmt.Sprintf("%d found, the newest shown; files only for the first %d. Give the exact name and version for others.", all, maxWithFiles)
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		notes.add("the search took too long and is not complete; ask for fewer names")
	}
	res.Note = notes.String()
	return res, nil
}

// packageRoots are the groups the user is in, without those inside another:
// a group's packages include those of its subgroups.
func (m *Manager) packageRoots(s Server, get func(Server, string, any) error) ([]string, error) {
	m.roots.mu.Lock()
	defer m.roots.mu.Unlock()
	if c := m.roots.m[s.Host]; time.Since(c.at) < rootsTTL {
		return c.roots, nil
	}
	var all []string
	for page := 1; page <= 20; page++ {
		var list []struct {
			Path string `json:"full_path"`
		}
		if err := get(s, fmt.Sprintf("groups?min_access_level=10&order_by=path&per_page=100&page=%d", page), &list); err != nil {
			return nil, err
		}
		for _, g := range list {
			all = append(all, g.Path)
		}
		if len(list) < 100 {
			break
		}
	}
	slices.Sort(all)
	var roots []string
	for _, g := range all {
		if !slices.ContainsFunc(roots, func(r string) bool { return strings.HasPrefix(g, r+"/") }) {
			roots = append(roots, g)
		}
	}
	if m.roots.m == nil {
		m.roots.m = map[string]cachedRoots{}
	}
	m.roots.m[s.Host] = cachedRoots{roots, time.Now()}
	return roots, nil
}

// gitlabServers are the GitLab servers of contexts, without those that
// another entry covers.
func gitlabServers(ctxs []*Context) []Server {
	var out []Server
	for _, c := range ctxs {
		for _, s := range c.Servers {
			s.Archived = false // no difference here
			if s.Type == "gitlab" && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(out), func(s Server) bool {
		return s.Group != "" && slices.ContainsFunc(out, func(o Server) bool { return o.Host == s.Host && o.Group == "" })
	})
}

// bestPackages are the packages called name, or else those that contain it,
// at most maxFound, and how many there are.
func bestPackages(list []apiPackage, name string) ([]apiPackage, int) {
	seen := map[string]bool{}
	var exact, other []apiPackage
	for _, p := range list {
		key := fmt.Sprint(p.host, " ", p.ID)
		if seen[key] {
			continue
		}
		seen[key] = true
		if sameName(p.Name, name) || sameName(path.Base(p.Name), name) {
			exact = append(exact, p)
		} else {
			other = append(other, p)
		}
	}
	if len(exact) == 0 {
		exact = other
	}
	return exact[:min(len(exact), maxFound)], len(exact)
}

// sameName ignores case and, like pip, the difference between - _ and dots.
func sameName(a, b string) bool {
	norm := strings.NewReplacer("_", "-", ".", "-")
	return strings.EqualFold(norm.Replace(a), norm.Replace(b))
}

// repoName is what the repo of a package may be called: ui for @team/ui.
func repoName(pkg string) string { return path.Base(pkg) }

// nearest are the repos called name, or else a few that contain it.
func nearest(repos []catRepo, name string) []catRepo {
	var exact []catRepo
	for _, r := range repos {
		if sameName(path.Base(r.Name), name) {
			exact = append(exact, r)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return repos[:min(len(repos), 5)]
}

type packageFileInfo struct {
	Name   string `json:"file_name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"file_sha256"`
}

// packageFiles gives the files of a package with their addresses, which
// differ by type. A file uploaded several times is listed once.
func packageFiles(p apiPackage, files []packageFileInfo) []FoundFile {
	seg := func(s string) string { // escapes all but slashes
		parts := strings.Split(s, "/")
		for i := range parts {
			parts[i] = url.PathEscape(parts[i])
		}
		return strings.Join(parts, "/")
	}
	name, version := seg(p.Name), url.PathEscape(p.Version)
	out := []FoundFile{}
	for _, f := range files {
		file := seg(f.Name)
		var at string
		switch p.Type {
		case "generic":
			at = "generic/" + name + "/" + version + "/" + file
		case "rubygems":
			at = "rubygems/gems/" + file
		case "npm":
			at = "npm/" + name + "/-/" + file
		case "pypi":
			at = "pypi/files/" + f.SHA256 + "/" + file
			if f.SHA256 == "" {
				continue
			}
		case "maven":
			at = "maven/" + name + "/" + version + "/" + file
			if p.Version == "" {
				at = "maven/" + name + "/" + file
			}
		case "nuget":
			at = "nuget/download/" + name + "/" + version + "/" + file
		case "helm":
			at = "helm/stable/charts/" + file
		default:
			continue
		}
		ff := FoundFile{Name: f.Name, Size: f.Size, URL: fmt.Sprintf("https://%s/api/v4/projects/%d/packages/%s", p.host, p.ProjectID, at)}
		if i := slices.IndexFunc(out, func(o FoundFile) bool { return o.URL == ff.URL }); i >= 0 {
			out[i] = ff
			continue
		}
		out = append(out, ff)
	}
	return out
}

// codePackage reports whether a type of package hands out the code of repos.
func codePackage(typ string) bool {
	return strings.EqualFold(typ, "go") || strings.EqualFold(typ, "golang") || strings.EqualFold(typ, "composer")
}

// offeredRepos finds repos a feature's agent can request, and says what kept
// servers from being searched or that there are more.
func (m *Manager) offeredRepos(ctx context.Context, ft *Feature, ctxs []*Context, query string) (repos []catRepo, note string) {
	have := map[string]bool{}
	for _, e := range ft.Repos {
		have[e.Source.String()] = true
	}
	servers := 0
	local := map[string]bool{}
	for _, c := range ctxs {
		servers += len(c.Servers)
		for _, r := range SearchCatalog(c.LocalRepos(), query) {
			local[r.FullName] = true
			repos = append(repos, catRepo{Name: r.FullName, Description: r.Description, InFeature: have[r.Source]})
		}
	}
	var notes noteSet
	for _, c := range ctxs {
		for _, sv := range c.Servers {
			found, more, err := m.SearchServer(ctx, sv, query)
			if err != nil {
				notes.add(firstLine(m.catalogProblem(ctx, sv, err).Problem()))
				continue
			}
			for _, r := range found {
				name := r.FullName
				if servers > 1 || local[name] {
					name = r.Source // the same name can be elsewhere too
				}
				repos = append(repos, catRepo{Name: name, Description: r.Description, Archived: r.Archived, InFeature: have[r.Source]})
			}
			if more {
				notes.add(fmt.Sprintf("%s has more matching repos; refine the query", sv))
			}
		}
	}
	return repos, notes.String()
}

// noteSet collects notes for an agent, each once.
type noteSet struct {
	mu   sync.Mutex
	list []string
}

func (n *noteSet) add(s string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if s != "" && !slices.Contains(n.list, s) {
		n.list = append(n.list, s)
	}
}

func (n *noteSet) String() string { return strings.Join(n.list, ". ") }
