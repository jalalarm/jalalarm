package jm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

func TestResolveFull(t *testing.T) {
	root := t.TempDir()
	api := testutil.NewRepo(t, filepath.Join(root, "api"), false)
	ctxs := []*Context{{Name: "org", Servers: []Server{{Host: "github.com", Type: "github", Group: "acme"}}, LocalRoots: []string{root}}}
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

// TestFeatureRepos: repos belong to features, each cloned on its own branch.
func TestFeatureRepos(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	base := t.TempDir()
	api := testutil.NewRepo(t, filepath.Join(base, "one", "api"), false)
	api2 := testutil.NewRepo(t, filepath.Join(base, "two", "api"), false)
	web := testutil.NewRepo(t, filepath.Join(base, "web"), false)
	// Older versions had default repos; what a file still says is ignored.
	testutil.WriteFile(t, m.Home.contextPath("org"), "remote: github:acme\ndefault_repos: [billing]\n")

	if _, err := m.NewFeature(ctx, NewOpts{Name: "f/1", Workspace: "shop"}); err == nil {
		t.Error("feature in a missing workspace")
	}
	if _, err := m.NewWorkspace("shop", []string{"org"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.NewWorkspace("shop", nil); err == nil {
		t.Error("duplicate workspace accepted")
	}
	// Repos with the same folder name both fit; a repo given twice is one, for
	// writing if either asks for it.
	f1, err := m.NewFeature(ctx, NewOpts{Name: "f/1", Workspace: "shop", Repos: []string{api, api2, api}, ReadRepos: []string{web, api}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f1.Repos) != 3 || f1.Repos["api"].Mode != "write" || f1.Repos["api-2"].Source.Path != api2 ||
		f1.Repos["web"].Mode != "read" {
		t.Errorf("repos: %+v", f1.Repos)
	}
	if b := testutil.Git(t, filepath.Join(m.FeatureDir(f1.Slug), "api"), "symbolic-ref", "--short", "HEAD"); b != "f/1" {
		t.Errorf("branch %s", b)
	}

	// More repos later, only in the feature named.
	f2, err := m.NewFeature(ctx, NewOpts{Name: "f/2", Workspace: "shop"})
	if err != nil || len(f2.Repos) != 0 {
		t.Fatalf("f/2: %+v %v", f2, err)
	}
	if _, err := m.AddFullRepo(ctx, f2, "web", AddOpts{}); err == nil {
		t.Error("short name accepted")
	}
	if _, err := m.AddFullRepo(ctx, f2, api, AddOpts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddFullRepo(ctx, f2, web, AddOpts{As: "api"}); err == nil {
		t.Error("taken folder accepted")
	}
	for range 2 { // adding it again changes nothing
		if e, err := m.AddFullRepo(ctx, f2, web, AddOpts{}); err != nil || e.Name != "web" || len(f2.Repos) != 2 {
			t.Errorf("add: %+v %v", e, err)
		}
	}

	if err := m.RemoveWorkspace("shop"); err == nil || !strings.Contains(err.Error(), "f/1, f/2") {
		t.Errorf("workspace with features removed: %v", err)
	}
	for _, n := range []string{"f/1", "f/2"} {
		if err := m.RemoveFeature(ctx, n, true); err != nil {
			t.Fatal(err)
		}
	}
	// A repo that does not exist is reported before anything is created.
	for _, bad := range []string{filepath.Join(base, "gone"), "github.com/acme/nope"} {
		if _, err := m.NewFeature(ctx, NewOpts{Name: "g1", Workspace: "shop", Repos: []string{bad}}); err == nil || fileExists(m.FeatureDir("g1")) || fileExists(m.metaPath("g1")) {
			t.Errorf("feature with missing repo %s: %v", bad, err)
		}
	}
	if err := m.RemoveWorkspace("shop"); err != nil {
		t.Fatal(err)
	}
}

// TestNestedLocalRepos: repos deeper in a local folder are offered down to
// the chosen depth, and rules for other repos don't approve them.
func TestNestedLocalRepos(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	root := filepath.Join(tmp, "work")
	repo := func(p string) string { return testutil.NewRepo(t, filepath.Join(root, p), false) }
	web, api, tool := repo("web"), repo("platform/api"), repo("My Code/deep/tool")
	repo("mobile/api")
	repo("a/b/c/four")
	repo("a/b/c/d/five")
	repo("web/vendored")     // inside a repo
	repo(".cache/hidden")    // in a hidden folder
	repo("node_modules/dep") // a package
	outside := testutil.NewRepo(t, filepath.Join(tmp, "elsewhere/secret"), false)
	os.Symlink(filepath.Dir(outside), filepath.Join(root, "link"))

	c := &Context{Name: "nest", LocalRoots: []string{root}, AutoApprove: []RuleSpec{{Mode: "write", Repos: []string{"*", "*/*", "*/*/*", "tool"}}}}
	names := func(depth int, q string) string {
		t.Helper()
		c.LocalDepth = depth
		if err := m.SaveContext(c); err != nil {
			t.Fatal(err)
		}
		found, _, _ := m.SearchOffered(ctx, c, q, "")
		var out []string
		for _, r := range found {
			out = append(out, r.FullName)
		}
		return strings.Join(out, " ")
	}
	for depth, want := range map[int]string{
		0: "work/My-Code/deep/tool work/a/b/c/four work/mobile/api work/platform/api web", // 4
		1: "web",
		2: "work/mobile/api work/platform/api web",
		3: "work/My-Code/deep/tool work/mobile/api work/platform/api web",
	} {
		if got := names(depth, ""); got != want {
			t.Errorf("depth %d: %s", depth, got)
		}
	}
	if got := names(3, "platform"); got != "work/platform/api" {
		t.Errorf("search by folder: %s", got)
	}
	for _, d := range []int{-1, 11} {
		bad := *c
		if bad.LocalDepth = d; m.SaveContext(&bad) == nil {
			t.Errorf("depth %d accepted", d)
		}
	}

	ctxs := []*Context{c}
	for ref, want := range map[string]string{"web": web, "tool": tool, "work/platform/api": api} {
		if src, err := ResolveRef(ref, ctxs, AgentRefs); err != nil || src.Path != want {
			t.Errorf("%s: %+v %v", ref, src, err)
		}
	}
	if _, err := ResolveRef("api", ctxs, AgentRefs); err == nil || !strings.Contains(err.Error(), "work/mobile/api or work/platform/api") {
		t.Errorf("two repos called api: %v", err)
	}
	for _, ref := range []string{"hidden", "vendored", "dep", "secret", "work/link/secret", "work/../elsewhere/secret"} {
		if src, err := ResolveRef(ref, ctxs, AgentRefs); err == nil {
			t.Errorf("agent got %q: %+v", ref, src)
		}
	}
	if src, err := ResolveFull(api, ctxs); err != nil || src.Context != "nest" {
		t.Errorf("full path: %+v %v", src, err)
	}

	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"nest"}})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := m.SubmitRequest(ctx, ft, "web", "read", "", "mcp"); err != nil || r.Status != ReqApproved {
		t.Errorf("web: %+v %v", r, err)
	}
	r, err := m.SubmitRequest(ctx, ft, "tool", "write", "", "mcp")
	if err != nil || r.Status != ReqPending || r.Repo != tool {
		t.Fatalf("nested repo not left to the user: %+v %v", r, err)
	}
	// Another repo takes the name before the user answers.
	other := repo("tool")
	if m.Decide(ctx, r, "write"); r.Status != ReqFailed || !strings.Contains(r.Error, other) {
		t.Errorf("approved another repo than shown: %+v", r)
	}
	r, _ = m.SubmitRequest(ctx, ft, "work/platform/api", "write", "", "mcp")
	if m.Decide(ctx, r, "write"); r.Status != ReqApproved || filepath.Base(r.Path) != "api" {
		t.Errorf("nested repo: %+v", r)
	}
}

// TestRequestLog: every answer is kept, the last first, also when its feature
// is deleted.
func TestRequestLog(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	root := t.TempDir()
	for _, n := range []string{"one", "two", "three", "four"} {
		testutil.NewRepo(t, filepath.Join(root, n), false)
	}
	c := &Context{Name: "loc", LocalRoots: []string{root}, AutoApprove: []RuleSpec{{Mode: "read", Repos: []string{"three"}}}}
	if err := m.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f/x", Contexts: []string{"loc"}})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(ref string) *Request {
		t.Helper()
		r, err := m.SubmitRequest(ctx, ft, ref, "read", "need "+ref, "mcp")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	one, two := ask("one"), ask("two")
	ask("four") // never answered
	m.Decide(ctx, two, "write")
	m.Decide(ctx, one, "")
	ask("three")
	check := func(when string) {
		t.Helper()
		log, err := NewService(m).RequestLog(ctx, Empty{})
		var got []string
		for _, r := range log {
			got = append(got, fmt.Sprintf("%s %s %s %s %v", r.Feature, r.Ref, r.Status, r.Mode, r.Auto))
		}
		if s := strings.Join(got, ", "); err != nil || s != "f/x three approved read true, f/x one denied read false, f/x two approved write false" {
			t.Errorf("%s: %s %v", when, s, err)
		}
	}
	check("log")
	if err := m.RemoveFeature(ctx, "f/x", true); err != nil {
		t.Fatal(err)
	}
	check("after deleting the feature")
	if pend, _ := m.Requests("", ReqPending); len(pend) != 0 {
		t.Errorf("still pending: %+v", pend)
	}
	// A new feature of the same name does not inherit them.
	if old, _ := m.Requests(Slug("f/x"), ""); len(old) != 0 {
		t.Errorf("old requests: %+v", old)
	}
}

// TestContextPrompt: the prompts of a workspace's contexts reach its agents,
// also when they change later.
func TestContextPrompt(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	org, _ := m.Home.LoadContext("org")
	org.Prompt = "  Write tests first.\nUse tabs.\n"
	for _, c := range []*Context{org, {Name: "team", Prompt: "Ask in #dev."}, {Name: "other", Prompt: "Not for you."}} {
		if err := m.SaveContext(c); err != nil {
			t.Fatal(err)
		}
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"org", "team"}})
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(m.FeatureDir(ft.Slug), name))
		return string(b)
	}
	for _, f := range []string{"CLAUDE.md", "AGENTS.md"} {
		if s := read(f); !strings.Contains(s, "\n## Instructions from the user\n\nWrite tests first.\nUse tabs.\n\nAsk in #dev.\n") || strings.Contains(s, "Not for you") {
			t.Errorf("%s:\n%s", f, s)
		}
	}
	org.Prompt = "Changed."
	if err := m.SaveContext(org); err != nil {
		t.Fatal(err)
	}
	if s := read("CLAUDE.md"); !strings.Contains(s, "Changed.") || strings.Contains(s, "Use tabs") {
		t.Errorf("after a change:\n%s", s)
	}
	if err := m.UnlinkContext("f", "team"); err != nil {
		t.Fatal(err)
	}
	if s := read("CLAUDE.md"); strings.Contains(s, "Ask in #dev") {
		t.Errorf("after unlinking:\n%s", s)
	}
}

// TestDocsFolders: a context mounts all its docs folders; a feature keeps
// showing the ones its own sandbox has.
func TestDocsFolders(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	base := t.TempDir()
	one, two, alsoOne := filepath.Join(base, "a", "guide"), filepath.Join(base, "my docs"), filepath.Join(base, "b", "guide")
	for _, d := range []string{one, two, alsoOne} {
		os.MkdirAll(d, 0o755)
	}
	// Written by an older version: one folder as plain text.
	testutil.WriteFile(t, m.Home.contextPath("d"), "docs: "+one+"\nnotify: https://ntfy.sh/x\n")
	c, err := m.Home.LoadContext("d")
	if err != nil || len(c.Docs) != 1 || c.Docs[0] != one {
		t.Fatalf("old context: %+v %v", c, err)
	}
	f1, err := newFeature(ctx, m, featureOpts{Name: "f1", Contexts: []string{"d"}})
	if err != nil {
		t.Fatal(err)
	}
	c.Docs = PathList{one, two, alsoOne, two}
	if err := m.Home.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	f2, err := newFeature(ctx, m, featureOpts{Name: "f2", Contexts: []string{"d"}})
	if err != nil {
		t.Fatal(err)
	}
	paths := func(ft *Feature) string {
		ft, _ = m.LoadFeature(ft.Name)
		var out []string
		for _, d := range m.docsMounts(ft) {
			out = append(out, d.Path)
		}
		md, _ := os.ReadFile(filepath.Join(m.FeatureDir(ft.Slug), "CLAUDE.md"))
		for _, p := range out {
			if !strings.Contains(string(md), "`"+p+"/`") {
				t.Errorf("CLAUDE.md of %s lacks %s", ft.Name, p)
			}
		}
		return strings.Join(out, " ")
	}
	if p := paths(f2); p != "/ctx/d/guide /ctx/d/my-docs /ctx/d/guide-2" {
		t.Errorf("f2: %s", p)
	}
	if p := paths(f1); p != "/ctx/d" {
		t.Errorf("f1: %s", p)
	}
	// Features of older versions have no record of their mounts.
	if p := m.docsMounts(&Feature{Workspace: "f1"}); len(p) != 0 {
		t.Errorf("guessed several folders: %v", p)
	}
	c.Docs = PathList{one}
	m.Home.SaveContext(c)
	if p := m.docsMounts(&Feature{Workspace: "f1"}); len(p) != 1 || p[0].Path != "/ctx/d" {
		t.Errorf("old feature: %v", p)
	}
	c.Docs = PathList{filepath.Join(base, "gone")}
	if err := m.Home.SaveContext(c); err == nil {
		t.Error("missing docs folder accepted")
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
		if strings.Join(ws.Contexts, ",") != "org" || len(ws.AutoApprove) != 1 || ws.Memory != "8g" || ws.CPUs != 2 {
			t.Errorf("workspace: %+v", ws)
		}
		ft, err := m.LoadFeature("feature/login")
		if err != nil || ft.Workspace != "feature-login" || ft.Sandbox != "jm-1-feature-login" || ft.Repos["api"].Pushed != "def" || ft.Repos["api"].Base != "abc" {
			t.Errorf("feature: %+v %v", ft, err)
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
