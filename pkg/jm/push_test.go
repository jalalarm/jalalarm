package jm

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

// TestPushLocalThenOrigin: a local repo gets the branch first, then its
// origin, and each only what it does not have yet.
func TestPushLocalThenOrigin(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	g := testutil.NewGitServer(t)
	local := g.AddRepo(t, "acme/tool")
	alone := testutil.NewRepo(t, filepath.Join(t.TempDir(), "alone"), false)
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Repos: []string{local}})
	if err != nil {
		t.Fatal(err)
	}
	name := sortedRepoNames(ft)[0]
	commit := func(msg string) {
		t.Helper()
		clone := filepath.Join(m.FeatureDir(ft.Slug), name)
		testutil.WriteFile(t, filepath.Join(clone, "f.txt"), msg)
		testutil.Git(t, clone, "add", ".")
		testutil.Git(t, clone, "commit", "-q", "-m", msg)
	}
	push := func(o PushOpts) PushResult {
		t.Helper()
		res, err := m.Push(ctx, ft, o)
		if err != nil || len(res) != 1 {
			t.Fatalf("push: %+v %v", res, err)
		}
		return res[0]
	}
	onOrigin := func() string { return testutil.Git(t, local, "ls-remote", "origin", "refs/heads/f") }
	origin := testutil.Git(t, local, "remote", "get-url", "origin")

	commit("one")
	if r := push(PushOpts{}); r.Err != nil || !strings.HasSuffix(r.Target, "tool") || strings.Contains(r.Target, " and ") || onOrigin() != "" {
		t.Fatalf("local only: %+v, origin %q", r, onOrigin())
	}
	// The local repo has it already; the origin does not.
	if r := push(PushOpts{Upstream: true}); r.Err != nil || r.Note != "" || r.Target != origin || !strings.HasPrefix(onOrigin(), r.Commit) {
		t.Fatalf("then origin: %+v, origin %q", r, onOrigin())
	}
	if r := push(PushOpts{Upstream: true}); r.Note != "already pushed" {
		t.Errorf("again: %+v", r)
	}
	commit("two")
	if r := push(PushOpts{Upstream: true}); r.Err != nil || !strings.HasSuffix(r.Target, " and "+origin) ||
		testutil.Git(t, local, "rev-parse", "f") != r.Commit || !strings.HasPrefix(onOrigin(), r.Commit) {
		t.Errorf("both: %+v", r)
	}

	// An origin that refuses: the local repo has the branch, and only the origin is tried again.
	testutil.Git(t, local, "remote", "set-url", "origin", g.URL+"acme/none.git")
	commit("three")
	if r := push(PushOpts{Upstream: true}); r.Err == nil || !strings.Contains(r.Err.Error(), "the local repo has the branch") || testutil.Git(t, local, "log", "-1", "--format=%s", "f") != "three" {
		t.Errorf("origin fails: %+v", r)
	}
	testutil.Git(t, local, "remote", "set-url", "origin", origin)
	if r := push(PushOpts{Upstream: true}); r.Err != nil || r.Target != origin {
		t.Errorf("origin again: %+v", r)
	}

	// Uncommitted files do not matter.
	commit("four")
	testutil.WriteFile(t, filepath.Join(m.FeatureDir(ft.Slug), name, "wip.txt"), "wip")
	if r := push(PushOpts{}); r.Err != nil || strings.Contains(testutil.Git(t, local, "ls-tree", "--name-only", "f"), "wip.txt") || testutil.Git(t, local, "log", "-1", "--format=%s", "f") != "four" {
		t.Errorf("with uncommitted files: %+v", r)
	}

	// Without an origin nothing is pushed.
	ft, err = newFeature(ctx, m, featureOpts{Name: "g", Repos: []string{alone}})
	if err != nil {
		t.Fatal(err)
	}
	name = sortedRepoNames(ft)[0]
	commit("one")
	if r := push(PushOpts{Upstream: true}); r.Err == nil || !strings.Contains(r.Err.Error(), "has no origin") || testutil.Git(t, alone, "branch", "--list", "g") != "" {
		t.Errorf("no origin: %+v", r)
	}
}
