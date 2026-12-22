package jm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
)

// CatalogRepo is one repo of a context's org/group.
type CatalogRepo struct {
	FullName    string `json:"full_name"`
	Description string `json:"description,omitempty"`
	Archived    bool   `json:"archived,omitempty"`
	Source      string `json:"source,omitempty"` // full path: a folder, or host/owner/name
}

type catalogFile struct {
	Fetched time.Time     `json:"fetched"`
	Remote  string        `json:"remote"`
	Repos   []CatalogRepo `json:"repos"`
}

const catalogTTL = time.Hour

// Offered lists every repo a context offers with its full path: local ones,
// then its remote's. With an error it still returns the local ones.
func (m *Manager) Offered(ctx context.Context, c *Context, refresh bool) ([]CatalogRepo, error) {
	out := c.LocalRepos()
	if c.Remote == "" {
		return out, nil
	}
	rs, _, err := parseRemote(c.Remote)
	if err != nil {
		return out, err
	}
	repos, err := m.Catalog(ctx, c, refresh)
	if err != nil {
		return out, fmt.Errorf("repo list of %s: %w", c.Remote, err)
	}
	for _, r := range SearchCatalog(repos, "") {
		r.Source = rs.host + "/" + r.FullName
		out = append(out, r)
	}
	return out, nil
}

// Catalog lists the repos under a context remote, cached for an hour.
func (m *Manager) Catalog(ctx context.Context, c *Context, refresh bool) ([]CatalogRepo, error) {
	if c.Remote == "" {
		return nil, fmt.Errorf("context %s has no remote", c.Name)
	}
	rs, _, err := parseRemote(c.Remote)
	if err != nil {
		return nil, err
	}
	path := m.Home.Path("cache", "catalog", c.Name+".json")
	var cf catalogFile
	if b, err := os.ReadFile(path); err == nil && !refresh {
		if json.Unmarshal(b, &cf) == nil && cf.Remote == c.Remote && time.Since(cf.Fetched) < catalogTTL {
			return cf.Repos, nil
		}
	}
	var repos []CatalogRepo
	switch rs.provider {
	case "github":
		out, err := m.R.Output(ctx, Cmd{Name: "gh", Dir: m.Home.Dir, Args: []string{"repo", "list", rs.prefix, "--limit", "5000", "--json", "nameWithOwner,description,isArchived"}})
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
		for _, r := range raw {
			repos = append(repos, CatalogRepo{FullName: r.NameWithOwner, Description: r.Description, Archived: r.IsArchived})
		}
	case "gitlab":
		out, err := m.R.Output(ctx, Cmd{Name: "glab", Dir: m.Home.Dir, Args: []string{"api", "--paginate",
			"groups/" + url.PathEscape(rs.prefix) + "/projects?include_subgroups=true&per_page=100"}})
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(strings.NewReader(out))
		for {
			var page []struct {
				Path        string `json:"path_with_namespace"`
				Description string `json:"description"`
				Archived    bool   `json:"archived"`
			}
			if err := dec.Decode(&page); err == io.EOF {
				break
			} else if err != nil {
				return nil, fmt.Errorf("glab api: %w", err)
			}
			for _, r := range page {
				repos = append(repos, CatalogRepo{FullName: r.Path, Description: r.Description, Archived: r.Archived})
			}
		}
	}
	b, _ := json.MarshalIndent(catalogFile{Fetched: time.Now().UTC(), Remote: c.Remote, Repos: repos}, "", " ")
	_ = writeFileAtomic(path, b, 0o600)
	return repos, nil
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
