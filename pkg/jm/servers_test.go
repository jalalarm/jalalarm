package jm

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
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
	if c, err := m.Home.LoadContext("old"); err != nil || len(c.Servers) != 1 || c.Servers[0] != (Server{Host: "gitlab.com", Type: "gitlab", Group: "acme/platform"}) {
		t.Errorf("old remote: %+v %v", c, err)
	}
}

const companyRepos = `[{"path_with_namespace":"team/api","description":"API"},{"path_with_namespace":"mobile/api"},{"path_with_namespace":"team/web","description":"Site"},{"path_with_namespace":"team/old","archived":true}]`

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
	repos, failed := m.Offered(ctx, c, catalogTTL)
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
		if r, err := m.SubmitRequest(ctx, ft, ref, "write", "x"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %+v %v", ref, r, err)
		}
	}
	r, err := m.SubmitRequest(ctx, ft, "web", "write", "x")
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
	for _, want := range []string{"projects?membership=true&simple=true&archived=false&per_page=100&page=1", "mr create -R https://gl.company.test/team/api --source-branch f/1", "auth git-credential get"} {
		if !strings.Contains(log, want) {
			t.Errorf("glab calls lack %q:\n%s", want, log)
		}
	}

	// A list with a problem says what to do.
	cs.LogOut(t, true)
	_, failed = m.Offered(ctx, c, 0)
	if len(failed) != 1 || failed[0].State != LoginNeeded || failed[0].Command != "glab auth login --hostname gl.company.test" {
		t.Errorf("logged out: %+v", failed)
	}
	cs.LogOut(t, false)
	cs.Break(t, true)
	_, _, failed = m.SearchOffered(ctx, c, "", "")
	if len(failed) != 1 || failed[0].State != LoginError || !strings.Contains(failed[0].Problem(), "no such host") {
		t.Errorf("unreachable: %+v", failed)
	}
}

// TestManyRepos: pages show the first repos of a long list and let the server
// search; a whole list is read several pages at a time.
func TestManyRepos(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	cs := testutil.NewCompanyServer(t, "gl.company.test", "glab", "[]")
	page := func(p, n int) {
		var rows []string
		for i := range n {
			rows = append(rows, fmt.Sprintf(`{"path_with_namespace":"team/r%d-%d"}`, p, i))
		}
		cs.SetPage(t, p, "["+strings.Join(rows, ",")+"]")
	}
	for p := 1; p <= 8; p++ {
		page(p, pageSize)
	}
	page(9, 5)
	s := Server{Host: cs.Host, Type: "gitlab"}
	c := &Context{Name: "company", Servers: []Server{s}}
	if err := m.Home.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	calls := func() []string { return testutil.ReadLog(t, cs.Log) }
	last := func() string { return calls()[len(calls())-1] }
	svc := NewService(m)
	search := func(q string) ContextReposResult {
		t.Helper()
		before := len(calls())
		res, err := svc.ContextRepos(ctx, ContextReposParams{Name: "company", Query: q})
		if err != nil || len(res.Failed) != 0 || len(calls()) != before+1 {
			t.Fatalf("%q: %+v %v, %d calls", q, res.Failed, err, len(calls())-before)
		}
		return res
	}
	if res := search(""); len(res.Repos) != 100 || !res.More || strings.Contains(last(), "search=") || !strings.Contains(last(), "order_by=last_activity_at") {
		t.Errorf("first repos: %d, more %v: %s", len(res.Repos), res.More, last())
	}
	for q, want := range map[string]string{
		"api":                              "search=api&",
		" team/a&membership=false ":        "search=team%2Fa%26membership%3Dfalse&",
		"https://gl.company.test/team/api": "search=team%2Fapi&",
	} {
		if search(q); !strings.Contains(last(), "membership=true&") || !strings.Contains(last(), want) {
			t.Errorf("%q: %s", q, last())
		}
	}
	if res := search("99"); len(res.Repos) != 1 || strings.Contains(last(), "search=") {
		t.Errorf("short query: %+v", res.Repos)
	}

	all, failed := m.Offered(ctx, c, 0)
	if len(all) != 805 || all[804].FullName != "team/r9-4" || len(failed) != 0 {
		t.Fatalf("whole list: %d repos, %+v", len(all), failed)
	}
	// Callers that wait for the same list share a load.
	before := len(calls())
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { m.Catalog(ctx, s, 0) })
	}
	wg.Wait()
	if n := len(calls()) - before; n >= 4*13 {
		t.Errorf("%d calls for one list", n)
	}
}

// TestArchivedRepos: a server set to offer them lists archived repos, marked,
// and agents can find and request them.
func TestArchivedRepos(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	gl := testutil.NewCompanyServer(t, "gl.company.test", "glab", `[{"path_with_namespace":"team/api"}]`)
	gl.SetArchived(t, `[{"path_with_namespace":"team/old-api"}]`)
	gh := testutil.NewCompanyServer(t, "gh.company.test", "gh", `[{"nameWithOwner":"acme/web"},{"nameWithOwner":"acme/old-site","isArchived":true}]`)
	c := &Context{Name: "co", Servers: []Server{{Host: gl.Host, Type: "gitlab"}, {Host: gh.Host, Type: "github", Group: "acme"}}}
	if err := m.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"co"}})
	if err != nil {
		t.Fatal(err)
	}
	list := func(q string) string {
		t.Helper()
		c, _ := m.Home.LoadContext("co")
		repos, _, failed := m.SearchOffered(ctx, c, q, "")
		if len(failed) != 0 {
			t.Fatalf("%+v", failed)
		}
		var got []string
		for _, r := range repos {
			s := r.Source
			if r.Archived {
				s += "(archived)"
			}
			got = append(got, s)
		}
		return strings.Join(got, " ")
	}
	request := func(name string) error {
		c, _ := m.Home.LoadContext("co")
		_, err := m.ResolveRequest(ctx, name, []*Context{c})
		return err
	}
	if got := list(""); got != "gl.company.test/team/api gh.company.test/acme/web" {
		t.Errorf("off: %s", got)
	}
	for _, n := range []string{"team/old-api", "acme/old-site"} {
		if request(n) == nil {
			t.Errorf("off: %s can be requested", n)
		}
	}

	// Adding a server again with the setting changes it.
	c.Servers = append(c.Servers, Server{Host: gl.Host, Type: "gitlab", Archived: true}, Server{Host: gh.Host, Type: "github", Group: "acme", Archived: true})
	if err := m.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	if c, _ := m.Home.LoadContext("co"); len(c.Servers) != 2 || !c.Servers[0].Archived || !c.Servers[1].Archived {
		t.Fatalf("saved: %+v", c.Servers)
	}
	if got := list(""); got != "gl.company.test/team/api gl.company.test/team/old-api(archived) gh.company.test/acme/web gh.company.test/acme/old-site(archived)" {
		t.Errorf("on: %s", got)
	}
	if got := list("si"); !strings.Contains(got, "acme/old-site(archived)") || strings.Contains(got, "acme/web") {
		t.Errorf("search: %s", got)
	}
	for _, n := range []string{"old-api", "team/old-api", "gh.company.test/acme/old-site"} {
		if err := request(n); err != nil {
			t.Errorf("on: %s: %v", n, err)
		}
	}
	ctxs, _ := m.Contexts(ft)
	repos, note := m.offeredRepos(ctx, ft, ctxs, "old")
	n := 0
	for _, r := range repos {
		if r.Archived {
			n++
		}
	}
	if n != 2 || note != "" {
		t.Errorf("agents see %+v %s", repos, note)
	}
}

func TestServerGroups(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	svc := NewService(m)
	gl := testutil.NewCompanyServer(t, "gl.company.test", "glab", "[]")
	gh := testutil.NewCompanyServer(t, "gh.company.test", "gh", "[]")
	for _, c := range []struct{ host, typ, query, want string }{
		{gl.Host, "gitlab", "", "mobile team team/apps"},
		{gl.Host, "gitlab", "Team/A", "team/apps"},
		{gh.Host, "github", "", "acme tools"},
		{gh.Host, "github", "ac", "acme"},
	} {
		res, err := svc.ServerGroups(ctx, ServerGroupsParams{Host: c.host, Type: c.typ, Query: c.query})
		if err != nil || strings.Join(res.Groups, " ") != c.want || res.More {
			t.Errorf("%s %q: %+v %v", c.host, c.query, res, err)
		}
	}
	if log := strings.Join(testutil.ReadLog(t, gl.Log), "\n"); !strings.Contains(log, "min_access_level=10") || !strings.Contains(log, "search=team%2Fa") {
		t.Errorf("calls:\n%s", log)
	}
	for _, p := range []ServerGroupsParams{{Host: gl.Host}, {Host: "--help", Type: "gitlab"}, {Type: "gitlab"}} {
		if _, err := svc.ServerGroups(ctx, p); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	gl.LogOut(t, true)
	if _, err := svc.ServerGroups(ctx, ServerGroupsParams{Host: gl.Host, Type: "gitlab"}); err == nil {
		t.Error("no error without a login")
	}
}

func TestSearchFrom(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	cs := testutil.NewCompanyServer(t, "gl.company.test", "glab", `[{"path_with_namespace":"team/api"}]`)
	web := testutil.NewRepo(t, filepath.Join(t.TempDir(), "web"), false)
	c := &Context{Name: "company", Local: []string{web}, Servers: []Server{{Host: cs.Host, Type: "gitlab"}, {Host: cs.Host, Type: "gitlab", Group: "other"}}}
	if err := m.Home.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	web = c.Local[0] // with symlinks resolved
	for from, want := range map[string]struct {
		repos string
		calls int
	}{
		"":                      {web + " gl.company.test/team/api", 2},
		"local":                 {web, 0},
		"remote":                {"gl.company.test/team/api", 2},
		"gl.company.test":       {"gl.company.test/team/api", 1},
		"gl.company.test/other": {"", 1},
		"elsewhere.test":        {"", 0},
	} {
		before := len(testutil.ReadLog(t, cs.Log))
		repos, _, failed := m.SearchOffered(ctx, c, "", from)
		var got []string
		for _, r := range repos {
			got = append(got, r.Source)
		}
		if n := len(testutil.ReadLog(t, cs.Log)) - before; strings.Join(got, " ") != want.repos || n != want.calls || len(failed) != 0 {
			t.Errorf("from %q: %v, %d calls, %+v", from, got, n, failed)
		}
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
	r, err := m.SubmitRequest(ctx, ft, "api", "write", "x")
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
	if _, err := m.SubmitRequest(ctx, ft, "gone", "write", "x"); err == nil {
		t.Error("request for a repo that does not exist")
	}
	// Without a gh list the group alone decides, as with ssh-only setups.
	cs.LogOut(t, true)
	m.ServerLogin(ctx, cs.Host, "github", true)
	if err := removeTree(m.Home.Path("cache", "catalog")); err != nil {
		t.Fatal(err)
	}
	if r, err := m.SubmitRequest(ctx, ft, "web", "write", "x"); err != nil || r.Repo != "github.company.test/team/web" {
		t.Errorf("no list: %+v %v", r, err)
	}
	if _, err := m.SubmitRequest(ctx, ft, "other/web", "write", "x"); err == nil {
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
