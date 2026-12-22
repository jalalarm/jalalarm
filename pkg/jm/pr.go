package jm

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// openPRs opens one PR/MR per pushed remote repo and links them to each other.
func (m *Manager) openPRs(ctx context.Context, ft *Feature, results []PushResult) {
	var pushed []*PushResult
	for i := range results {
		r := &results[i]
		e := ft.Repos[r.Repo]
		if r.Err != nil || e == nil || e.Source.Kind != "remote" {
			continue
		}
		if r.Note == "no new commits" {
			continue
		}
		pushed = append(pushed, r)
	}
	others := func(self string) string {
		var lines []string
		for _, r := range pushed {
			e := ft.Repos[r.Repo]
			if r.Repo == self {
				continue
			}
			link := e.PR
			if link == "" {
				link = e.Source.FullName + " (branch " + ft.Name + ")"
			}
			lines = append(lines, "- "+link)
		}
		if len(lines) == 0 {
			return ""
		}
		sort.Strings(lines)
		return "\n\nPart of feature `" + ft.Name + "`, together with:\n" + strings.Join(lines, "\n")
	}
	// First pass creates PRs, second pass updates bodies so all links are present.
	for _, r := range pushed {
		e := ft.Repos[r.Repo]
		if e.PR != "" {
			r.PR = e.PR
			continue
		}
		url, err := m.createPR(ctx, ft, e, "Changes for "+ft.Name+"."+others(r.Repo))
		if err != nil {
			r.Err = fmt.Errorf("pushed, but PR failed: %w", err)
			continue
		}
		e.PR, r.PR = url, url
	}
	if len(pushed) > 1 {
		for _, r := range pushed {
			e := ft.Repos[r.Repo]
			if e.PR != "" {
				_ = m.editPR(ctx, e, "Changes for "+ft.Name+"."+others(r.Repo))
			}
		}
	}
}

func (m *Manager) createPR(ctx context.Context, ft *Feature, e *RepoEntry, body string) (string, error) {
	base := e.DefaultBranch
	if base == "" {
		base = "main"
	}
	repo := prRepo(e.Source)
	switch m.provider(ctx, e.Source) {
	case "github":
		if url, err := m.R.Output(ctx, Cmd{Name: "gh", Dir: m.Home.Dir, Args: []string{"pr", "view", ft.Name, "--repo", repo, "--json", "url", "--jq", ".url"}}); err == nil && url != "" {
			return url, nil
		}
		return m.R.Output(ctx, Cmd{Name: "gh", Dir: m.Home.Dir, Args: []string{"pr", "create", "--repo", repo,
			"--head", ft.Name, "--base", base, "--title", ft.Name, "--body", body}})
	case "gitlab":
		out, err := m.R.Output(ctx, Cmd{Name: "glab", Dir: m.Home.Dir, Args: []string{"mr", "create", "-R", repo,
			"--source-branch", ft.Name, "--target-branch", base, "--title", ft.Name, "--description", body, "--yes"}})
		if err != nil {
			return "", err
		}
		return lastURL(out), nil
	}
	return "", fmt.Errorf("unknown provider for %s: open the PR by hand", e.Source)
}

func (m *Manager) editPR(ctx context.Context, e *RepoEntry, body string) error {
	switch m.provider(ctx, e.Source) {
	case "github":
		_, err := m.R.Output(ctx, Cmd{Name: "gh", Dir: m.Home.Dir, Args: []string{"pr", "edit", e.PR, "--body", body}})
		return err
	case "gitlab":
		id := pathBase(strings.TrimRight(e.PR, "/"))
		_, err := m.R.Output(ctx, Cmd{Name: "glab", Dir: m.Home.Dir, Args: []string{"mr", "update", id, "-R", prRepo(e.Source), "--description", body}})
		return err
	}
	return nil
}

// provider is the type of a source's server; for one no context names, it is
// the tool that is logged in there.
func (m *Manager) provider(ctx context.Context, s RepoSource) string {
	if s.Provider != "" {
		return s.Provider
	}
	return m.ServerLogin(ctx, s.Host, "", false).Type
}

// prRepo names a repo for gh and glab, with its server unless that is their
// default.
func prRepo(s RepoSource) string {
	switch {
	case s.Host == "github.com" || s.Host == "gitlab.com":
		return s.FullName
	case s.Provider == "github":
		return s.Host + "/" + s.FullName
	}
	return "https://" + s.Host + "/" + s.FullName // both tools take this
}

func lastURL(s string) string {
	f := strings.Fields(s)
	for i := len(f) - 1; i >= 0; i-- {
		if strings.HasPrefix(f[i], "https://") {
			return f[i]
		}
	}
	return strings.TrimSpace(s)
}

func sortStrings(s []string) { sort.Strings(s) }
