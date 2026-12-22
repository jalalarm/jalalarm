package jm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

func TestResolveFull(t *testing.T) {
	root := t.TempDir()
	api := testutil.NewRepo(t, filepath.Join(root, "api"), false)
	ctxs := []*Context{{Name: "org", Remote: "github:acme", LocalRoots: []string{root}}}
	for ref, want := range map[string][2]string{ // source, context
		api:                                 {api, "org"},
		"github.com/acme/web":               {"github.com/acme/web", "org"},
		"github.com/other/web":              {"github.com/other/web", ""},
		"gitlab.com/acme/platform/web":      {"gitlab.com/acme/platform/web", ""},
		"github:acme/web":                   {"github.com/acme/web", "org"},
		"https://github.com/acme/web.git":   {"github.com/acme/web", "org"},
		"git@git.example.com:team/tool.git": {"git.example.com/team/tool", ""},
	} {
		src, err := ResolveFull(ref, ctxs)
		if err != nil || src.String() != want[0] || src.Context != want[1] {
			t.Errorf("%s: %s (context %q) %v", ref, src, src.Context, err)
		}
	}
	if src, _ := ResolveFull("github.com/acme/web", nil); src.URL != "git@github.com:acme/web.git" || src.Provider != "github" {
		t.Errorf("url: %+v", src)
	}
	for ref, want := range map[string]string{
		"api":                   "did you mean " + api + "?",
		"web":                   "did you mean github.com/acme/web?",
		"acme/web":              "did you mean github.com/acme/web?",
		"./api":                 "not a full repo path",
		"":                      "invalid repo",
		"-x":                    "invalid repo",
		"file:///etc":           "",
		"ext::sh -c id":         "",
		"github.com/../x/y":     "",
		filepath.Join(root, ""): "not a git repository",
	} {
		if src, err := ResolveFull(ref, ctxs); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %+v %v", ref, src, err)
		}
	}
}

// TestWorkspaceFeatures: features clone the workspace's repos, each on its
// own branch; later changes to the list reach a feature only by sync.
func TestWorkspaceFeatures(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	base := t.TempDir()
	api := testutil.NewRepo(t, filepath.Join(base, "one", "api"), false)
	api2 := testutil.NewRepo(t, filepath.Join(base, "two", "api"), false)
	web := testutil.NewRepo(t, filepath.Join(base, "web"), false)

	if _, err := m.NewFeature(ctx, NewOpts{Name: "f/1", Workspace: "shop"}); err == nil {
		t.Error("feature in a missing workspace")
	}
	ws, err := m.NewWorkspace(WorkspaceOpts{Name: "shop", Contexts: []string{"org"}, Repos: []string{api, api2, api}, Memory: "2g"})
	if err != nil {
		t.Fatal(err)
	}
	// Repos with the same folder name both fit; the same repo twice is one.
	if len(ws.Repos) != 2 || ws.Repos[0].Folder != "api" || ws.Repos[1].Folder != "api-2" {
		t.Fatalf("repos: %+v %+v", ws.Repos[0], ws.Repos[1])
	}
	if _, err := m.NewWorkspace(WorkspaceOpts{Name: "shop"}); err == nil {
		t.Error("duplicate workspace accepted")
	}
	f1, err := m.NewFeature(ctx, NewOpts{Name: "f/1", Workspace: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	if f1.Memory != "2g" || len(f1.Repos) != 2 || f1.Repos["api-2"].Source.Path != api2 {
		t.Errorf("feature: %+v", f1)
	}
	if b := testutil.Git(t, filepath.Join(m.FeatureDir(f1.Slug), "api"), "symbolic-ref", "--short", "HEAD"); b != "f/1" {
		t.Errorf("branch %s", b)
	}

	// A repo added later: new features get it, f/1 only when synced.
	if _, err := m.AddWorkspaceRepo("shop", web, AddOpts{Mode: "read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddWorkspaceRepo("shop", "github.com/acme/billing", AddOpts{As: "api"}); err == nil {
		t.Error("taken folder accepted")
	}
	f2, err := m.NewFeature(ctx, NewOpts{Name: "f/2", Workspace: "shop"})
	if err != nil || len(f2.Repos) != 3 || f2.Repos["web"].Mode != "read" {
		t.Fatalf("f/2: %+v %v", f2, err)
	}
	f1, _ = m.LoadFeature("f/1")
	if ws, _ := m.LoadWorkspace("shop"); len(f1.Repos) != 2 || len(ws.MissingRepos(f1)) != 1 {
		t.Errorf("f/1 got the repo without a sync: %+v", f1.Repos)
	}
	res, err := m.Sync(ctx, f1, nil)
	if err != nil || strings.Join(res.Cloned, ",") != web || len(res.Synced) != 2 || f1.Repos["web"] == nil {
		t.Errorf("sync: %+v %v", res, err)
	}

	// Removing it from the workspace leaves the clones.
	if err := m.RemoveWorkspaceRepo("shop", "web"); err == nil {
		t.Error("removed a repo by its short name")
	}
	if err := m.RemoveWorkspaceRepo("shop", web); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(m.FeatureDir(f2.Slug), "_ref", "web")) {
		t.Error("clone deleted with the workspace repo")
	}

	// An approved request goes to its feature only, unless asked otherwise.
	r, err := m.SubmitRequest(ctx, f1, "billing", "write", "x", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Decide(ctx, r, "write"); err != nil || r.Status != ReqApproved {
		t.Fatalf("decide: %+v %v", r, err)
	}
	if ws, _ := m.LoadWorkspace("shop"); ws.Repo("github.com/acme/billing") != nil {
		t.Error("request changed the workspace")
	}
	r, _ = m.SubmitRequest(ctx, f2, "lib-auth", "write", "x", "mcp")
	if err := m.DecideForWorkspace(ctx, r, "write"); err != nil || r.Status != ReqApproved {
		t.Fatalf("decide for workspace: %+v %v", r, err)
	}
	if ws, _ := m.LoadWorkspace("shop"); ws.Repo("github.com/acme/lib-auth") == nil {
		t.Error("repo not added to the workspace")
	}

	if err := m.RemoveWorkspace("shop"); err == nil || !strings.Contains(err.Error(), "f/1, f/2") {
		t.Errorf("workspace with features removed: %v", err)
	}
	for _, n := range []string{"f/1", "f/2"} {
		if err := m.RemoveFeature(ctx, n, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.RemoveWorkspace("shop"); err != nil {
		t.Fatal(err)
	}

	// A local repo that is gone is reported before anything is created.
	os.MkdirAll(filepath.Join(base, "x"), 0o755)
	gone := testutil.NewRepo(t, filepath.Join(base, "gone"), false)
	m.NewWorkspace(WorkspaceOpts{Name: "g", Repos: []string{gone}})
	os.RemoveAll(gone)
	if _, err := m.NewFeature(ctx, NewOpts{Name: "g1", Workspace: "g"}); err == nil || fileExists(m.FeatureDir("g1")) {
		t.Errorf("feature with a missing repo: %v", err)
	}
}

// TestMigrate opens a home written when features were called workspaces.
func TestMigrate(t *testing.T) {
	t.Setenv("JALALARM_HOME", "")
	dir := filepath.Join(t.TempDir(), "home")
	write := func(p, s string) { testutil.WriteFile(t, filepath.Join(dir, p), s) }
	write("home.yaml", "{}\n")
	write("contexts/org.yaml", "remote: github:acme\n")
	write("ws-meta/feature-login.yaml", `name: feature/login
slug: feature-login
sandbox: jm-1-feature-login
engine: sbx
agent: claude
contexts: [org]
auto_approve: ["acme/lib-*"]
memory: 8g
cpus: 2
repos:
  api:
    name: api
    mode: write
    source: {kind: local, path: /src/api}
    base: abc
    pushed: def
created: 2026-12-21T23:37:14Z
`)
	write("ws-meta/plain.yaml", "name: plain\nslug: plain\nsandbox: jm-1-plain\n")
	write("ws-meta/feature-login/sessions/main.yaml", "name: main\n")
	write("requests/feature-login/1.yaml", "id: \"1\"\nws: feature/login\nslug: feature-login\nrepo: github.com/acme/x\nstatus: pending\n")

	h, err := ResolveHome(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Home: h}
	check := func() {
		t.Helper()
		all, _ := m.Workspaces()
		if len(all) != 2 || all[0].Name != "feature-login" || all[1].Name != "plain" {
			t.Fatalf("workspaces: %+v", all)
		}
		ws := all[0]
		if strings.Join(ws.Contexts, ",") != "org" || len(ws.AutoApprove) != 1 || ws.Memory != "8g" || ws.CPUs != 2 ||
			len(ws.Repos) != 1 || ws.Repo("/src/api") == nil || ws.Repos[0].Folder != "api" {
			t.Errorf("workspace: %+v", ws)
		}
		ft, err := m.LoadFeature("feature/login")
		if err != nil || ft.Workspace != "feature-login" || ft.Sandbox != "jm-1-feature-login" || ft.Repos["api"].Pushed != "def" || ft.Repos["api"].Base != "abc" {
			t.Errorf("feature: %+v %v", ft, err)
		}
		if len(ws.MissingRepos(ft)) != 0 {
			t.Error("migrated feature misses repos")
		}
	}
	check()
	if r, err := m.Requests("", ReqPending); err != nil || len(r) != 1 || r[0].Feature != "feature/login" {
		t.Errorf("old request: %+v %v", r, err)
	}
	if s, _ := m.sessionRecords(&Feature{Slug: "feature-login"}); len(s) != 1 {
		t.Error("sessions lost")
	}
	// Opening it again changes nothing.
	before, _ := os.ReadFile(h.Path("ws-meta", "feature-login.yaml"))
	if err := h.Init(); err != nil {
		t.Fatal(err)
	}
	check()
	if after, _ := os.ReadFile(h.Path("ws-meta", "feature-login.yaml")); string(after) != string(before) {
		t.Error("second open rewrote the feature")
	}
}
