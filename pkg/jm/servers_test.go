package jm

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

func TestParseServer(t *testing.T) {
	for in, want := range map[string]Server{
		"gl.company.com":                    {Host: "gl.company.com"},
		" https://GL.company.com/team/ops/": {Host: "gl.company.com", Group: "team/ops"},
		"github.com/acme":                   {Host: "github.com", Type: "github", Group: "acme"},
		"acme.ghe.com":                      {Host: "acme.ghe.com", Type: "github"},
	} {
		if got, err := ParseServer(in); err != nil || got != want {
			t.Errorf("%q: %+v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "gl", "-x.com", "github:acme", "a b.com", "gl.company.com:8443", "gl.company.com/../x", "gl.company.com/-x", "me@gl.company.com", "ssh://gl.company.com"} {
		if got, err := ParseServer(in); err == nil {
			t.Errorf("%q accepted: %+v", in, got)
		}
	}
	m, _ := newTestManager(t)
	for _, s := range []Server{{Host: "gl.company.com"}, {Host: "gl.company.com", Type: "svn"}, {Host: "gh.company.com", Type: "github", Group: "a/b"}} {
		if err := m.Home.SaveContext(&Context{Name: "x", Servers: []Server{s}}); err == nil {
			t.Errorf("saved %+v", s)
		}
	}
	// An address typed with its group is split; the same server counts once.
	c := &Context{Name: "x", Servers: []Server{{Host: "https://gl.company.com/team", Type: "gitlab"}, {Host: "gl.company.com", Type: "gitlab", Group: "team"}}}
	if err := m.Home.SaveContext(c); err != nil || len(c.Servers) != 1 || c.Servers[0].String() != "gl.company.com/team" {
		t.Errorf("%+v %v", c.Servers, err)
	}
	// The remote of older versions.
	testutil.WriteFile(t, m.Home.contextPath("old"), "remote: gitlab:acme/platform\n")
	if c, err := m.Home.LoadContext("old"); err != nil || len(c.Servers) != 1 || c.Servers[0] != (Server{"gitlab.com", "gitlab", "acme/platform"}) {
		t.Errorf("old remote: %+v %v", c, err)
	}
}

const companyRepos = `[{"path_with_namespace":"team/api","description":"API"},{"path_with_namespace":"mobile/api"}]
[{"path_with_namespace":"team/web","description":"Site"},{"path_with_namespace":"team/old","archived":true}]`

// TestCompanyGitLab: with only an address and glab's login, jm lists, clones,
// syncs, pushes and opens merge requests on a private server.
func TestCompanyGitLab(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	cs := testutil.NewCompanyServer(t, "gl.company.test", "glab", companyRepos)
	work := cs.AddRepo(t, "team/api")
	cs.AddRepo(t, "team/web")

	if st := m.ServerLogin(ctx, cs.Host, "", false); st.State != LoginOK || st.Type != "gitlab" || st.User != "me" {
		t.Fatalf("login: %+v", st)
	}
	c := &Context{Name: "company", Servers: []Server{{Host: cs.Host, Type: "gitlab"}}}
	if err := m.Home.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	repos, failed := m.Offered(ctx, c, false)
	var got []string
	for _, r := range repos {
		got = append(got, r.Source)
	}
	if strings.Join(got, " ") != "gl.company.test/team/api gl.company.test/mobile/api gl.company.test/team/web" || len(failed) != 0 {
		t.Errorf("offered: %v %+v", got, failed)
	}

	ft, err := newFeature(ctx, m, featureOpts{Name: "f/1", Contexts: []string{"company"}, Repos: []string{"gl.company.test/team/api"}})
	if err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(m.FeatureDir(ft.Slug), "api")
	conf := testutil.Git(t, clone, "config", "--list", "--local")
	if !strings.Contains(conf, "git@gl.company.test:team/api.git") || strings.Contains(conf, "credential") || strings.Contains(conf, "s3cret") {
		t.Errorf("clone config: %s", conf)
	}

	// Agents: only repos in the list, and never an ambiguous name.
	for ref, want := range map[string]string{
		"api":                              "gl.company.test/mobile/api or gl.company.test/team/api",
		"team/secret":                      "not offered",
		"gl.company.test/team/secret":      "not offered",
		"evil.test/team/api":               "not offered",
		"https://gl.company.test/team/web": "URLs are not allowed",
	} {
		if r, err := m.SubmitRequest(ctx, ft, ref, "write", "x", "mcp"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %+v %v", ref, r, err)
		}
	}
	r, err := m.SubmitRequest(ctx, ft, "web", "write", "x", "mcp")
	if err != nil || r.Status != ReqPending || r.Repo != "gl.company.test/team/web" {
		t.Fatalf("request: %+v %v", r, err)
	}
	if err := m.Decide(ctx, r, "write"); err != nil || r.Status != ReqApproved {
		t.Fatalf("approve: %+v %v", r, err)
	}

	testutil.WriteFile(t, filepath.Join(work, "new.txt"), "x")
	testutil.Git(t, work, "add", ".")
	testutil.Git(t, work, "commit", "-q", "-m", "upstream")
	testutil.Git(t, work, "push", "-q", "origin", "main")
	if _, err := m.EnsureMirror(ctx, ft.Repos["api"].Source, true); err != nil {
		t.Errorf("fetch: %v", err)
	}

	testutil.WriteFile(t, filepath.Join(clone, "f.txt"), "x")
	testutil.Git(t, clone, "add", ".")
	testutil.Git(t, clone, "commit", "-q", "-m", "change")
	ft, _ = m.LoadFeature("f/1")
	res, err := m.Push(ctx, ft, PushOpts{PR: true, Only: []string{"api"}})
	if err != nil || len(res) != 1 || res[0].Err != nil || res[0].PR != "https://gl.company.test/-/merge_requests/7" {
		t.Fatalf("push: %+v %v", res, err)
	}
	if cs.Branch(t, "team/api", "f/1") == "" {
		t.Error("branch not on the server")
	}
	log := strings.Join(testutil.ReadLog(t, cs.Log), "\n")
	for _, want := range []string{"--paginate projects?membership=true", "mr create -R https://gl.company.test/team/api --source-branch f/1", "auth git-credential get"} {
		if !strings.Contains(log, want) {
			t.Errorf("glab calls lack %q:\n%s", want, log)
		}
	}

	// A list with a problem says what to do.
	cs.LogOut(t, true)
	_, failed = m.Offered(ctx, c, true)
	if len(failed) != 1 || failed[0].State != LoginNeeded || failed[0].Command != "glab auth login --hostname gl.company.test" {
		t.Errorf("logged out: %+v", failed)
	}
	cs.LogOut(t, false)
	cs.Break(t, true)
	_, failed = m.Offered(ctx, c, true)
	if len(failed) != 1 || failed[0].State != LoginError || !strings.Contains(failed[0].Problem(), "no such host") {
		t.Errorf("unreachable: %+v", failed)
	}
}

func TestCompanyGitHub(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	cs := testutil.NewCompanyServer(t, "github.company.test", "gh", `[{"nameWithOwner":"team/api"}]`)
	cs.AddRepo(t, "team/api")
	c := &Context{Name: "company", Servers: []Server{{Host: cs.Host, Type: "github", Group: "team"}}}
	if err := m.Home.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"company"}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := m.SubmitRequest(ctx, ft, "api", "write", "x", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Decide(ctx, r, "write"); err != nil || r.Status != ReqApproved {
		t.Fatalf("approve: %+v %v", r, err)
	}
	clone := filepath.Join(m.FeatureDir(ft.Slug), "api")
	testutil.WriteFile(t, filepath.Join(clone, "f.txt"), "x")
	testutil.Git(t, clone, "add", ".")
	testutil.Git(t, clone, "commit", "-q", "-m", "change")
	ft, _ = m.LoadFeature("f")
	if res, _ := m.Push(ctx, ft, PushOpts{PR: true}); len(res) != 1 || res[0].PR != "https://github.company.test/pull/7" {
		t.Errorf("push: %+v", res)
	}
	log := strings.Join(testutil.ReadLog(t, cs.Log), "\n")
	for _, want := range []string{"repo list team --limit 5000", "GH_HOST=github.company.test", "pr create --repo github.company.test/team/api"} {
		if !strings.Contains(log, want) {
			t.Errorf("gh calls lack %q:\n%s", want, log)
		}
	}
	if _, err := m.SubmitRequest(ctx, ft, "gone", "write", "x", "mcp"); err == nil {
		t.Error("request for a repo that does not exist")
	}
	// Without a gh list the group alone decides, as with ssh-only setups.
	cs.LogOut(t, true)
	m.ServerLogin(ctx, cs.Host, "github", true)
	if err := removeTree(m.Home.Path("cache", "catalog")); err != nil {
		t.Fatal(err)
	}
	if r, err := m.SubmitRequest(ctx, ft, "web", "write", "x", "mcp"); err != nil || r.Repo != "github.company.test/team/web" {
		t.Errorf("no list: %+v %v", r, err)
	}
	if _, err := m.SubmitRequest(ctx, ft, "other/web", "write", "x", "mcp"); err == nil {
		t.Error("outside the group")
	}
}

func TestServerCommand(t *testing.T) {
	testutil.NoLogins(t)
	argv, err := ServerCommand("gl.company.com", "gitlab", "login")
	if err != nil || !strings.HasSuffix(strings.Join(argv, " "), "/glab auth login --hostname gl.company.com") {
		t.Errorf("%v %v", argv, err)
	}
	for _, a := range [][3]string{{"gl.company.com", "", "login"}, {"--help", "gitlab", "login"}, {"gl.company.com", "gitlab", "rm"}, {"x;y.com", "gitlab", "login"}} {
		if argv, err := ServerCommand(a[0], a[1], a[2]); err == nil {
			t.Errorf("%v: %v", a, argv)
		}
	}
}
