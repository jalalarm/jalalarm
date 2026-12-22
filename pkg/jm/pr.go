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
	switch e.Source.Provider {
	case "github":
		if url, err := m.R.Output(ctx, Cmd{Name: "gh", Dir: m.Home.Dir, Args: []string{"pr", "view", ft.Name, "--repo", e.Source.FullName, "--json", "url", "--jq", ".url"}}); err == nil && url != "" {
			return url, nil
		}
		return m.R.Output(ctx, Cmd{Name: "gh", Dir: m.Home.Dir, Args: []string{"pr", "create", "--repo", e.Source.FullName,
			"--head", ft.Name, "--base", base, "--title", ft.Name, "--body", body}})
	case "gitlab":
		out, err := m.R.Output(ctx, Cmd{Name: "glab", Dir: m.Home.Dir, Args: []string{"mr", "create", "-R", e.Source.FullName,
			"--source-branch", ft.Name, "--target-branch", base, "--title", ft.Name, "--description", body, "--yes"}})
		if err != nil {
			return "", err
		}
		return lastURL(out), nil
	}
	return "", fmt.Errorf("unknown provider for %s: open the PR by hand", e.Source)
}

func (m *Manager) editPR(ctx context.Context, e *RepoEntry, body string) error {
	switch e.Source.Provider {
	case "github":
		_, err := m.R.Output(ctx, Cmd{Name: "gh", Dir: m.Home.Dir, Args: []string{"pr", "edit", e.PR, "--body", body}})
		return err
	case "gitlab":
		id := pathBase(strings.TrimRight(e.PR, "/"))
		_, err := m.R.Output(ctx, Cmd{Name: "glab", Dir: m.Home.Dir, Args: []string{"mr", "update", id, "-R", e.Source.FullName, "--description", body}})
		return err
	}
	return nil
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
