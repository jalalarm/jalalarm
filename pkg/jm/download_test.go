package jm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

func TestParsePackageFile(t *testing.T) {
	const h = "https://gl.company.test"
	for _, u := range []string{
		"/api/v4/projects/12/packages/rubygems/gems/billing-2.1.0.gem",
		"/api/v4/projects/team%2Fapi/packages/npm/@team%2fui/-/@team/ui-1.0.0.tgz",
		"/api/v4/projects/12/packages/npm/@team/ui",
		"/api/v4/groups/team/-/packages/pypi/simple/lib",
		"/api/v4/packages/npm/@team/ui",
		"/api/v4/projects/12/packages/maven/com/acme/lib/1.0/lib-1.0.jar",
		"/api/v4/projects/12/packages/generic/tool/1.0/tool.bin?x=:id",
	} {
		f, err := parsePackageFile(h + u)
		if err != nil || f.Host != "gl.company.test" || strings.Contains(f.Endpoint, ":") || !strings.HasPrefix(f.Rel, "downloads/") || strings.HasPrefix(f.Endpoint, "/") {
			t.Errorf("%s: %+v %v", u, f, err)
		}
	}
	for _, u := range []string{
		"",
		"--help",
		"http://gl.company.test/api/v4/projects/1/packages/npm/x",
		"https://me:pw@gl.company.test/api/v4/projects/1/packages/npm/x",
		"https://gl.company.test:8443/api/v4/projects/1/packages/npm/x",
		"file:///api/v4/projects/1/packages/npm/x",
		h + "/team/api/-/raw/main/secrets.yml",
		h + "/api/v4/user",
		h + "/api/v4/projects/1/variables",
		h + "/api/v4/projects/1/packages",
		h + "/api/v4/projects/1/repository/archive.tar.gz",
		h + "/api/v4/projects/1/repository/files/packages%2Fnpm%2Fx/raw",
		h + "/api/v4/projects/1/repository/packages/npm/x",
		h + "/api/v4/projects/1/packages/../repository/archive.zip",
		h + "/api/v4/projects/1/packages/npm/../../repository/archive.zip",
		h + "/api/v4/projects/1/packages/npm/%2e%2e/%2e%2e/repository/archive.zip",
		h + "/api/v4/projects/1/packages/npm/..%2f..%2frepository/archive.zip",
		h + "/api/v4/projects/1/packages/npm/%252e%252e/%252e%252e/repository",
		h + "/api/v4/projects/1/packages/npm//x",
		h + "/api/v4/projects/1/packages/npm/x%0ay",
		h + "/api/v4/projects/1/packages/go/gl.company.test/team/api/@v/v1.0.0.zip",
		h + "/api/v4/projects/1/packages/GO/x/@v/v1.0.0.zip",
		h + "/api/v4/projects/1/packages/%67o/x/@v/v1.0.0.zip",
		h + "/api/v4/projects/1/packages/composer/archives/x.zip?sha=1",
		h + "/api/v4/group/1/-/packages/composer/p2/x.json",
	} {
		if f, err := parsePackageFile(u); err == nil {
			t.Errorf("accepted %q: %+v", u, f)
		}
	}
	// Files of one folder stay together; the same name elsewhere is another file.
	rel := func(u string) string { f, _ := parsePackageFile(h + "/api/v4/projects/" + u); return f.Rel }
	a, b, c := rel("1/packages/rubygems/gems/a.gem"), rel("1/packages/rubygems/gems/b.gem"), rel("2/packages/rubygems/gems/a.gem")
	if filepath.Dir(a) != filepath.Dir(b) || a == c {
		t.Errorf("places: %s %s %s", a, b, c)
	}
}

func TestDownload(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	cs := testutil.NewCompanyServer(t, "gl.company.test", "glab", "[]")
	gem := "\x00\x01binary\r\n\xff \n\n" // must arrive unchanged
	cs.SetPackage(t, "projects/7/packages/rubygems/gems/billing-2.1.0.gem", gem)
	cs.SetPackage(t, "projects/7/packages/rubygems/gems/money-1.0.gem", "money")
	c := &Context{Name: "co", Servers: []Server{{Host: cs.Host, Type: "gitlab"}, {Host: "gh.company.test", Type: "github"}}}
	if err := m.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"co"}})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(m.FeatureDir(ft.Slug), "CLAUDE.md")); !strings.Contains(string(b), "no login for gl.company.test. Use") {
		t.Errorf("agents are not told:\n%s", b)
	}
	const base = "https://gl.company.test/api/v4/projects/7/"
	billing, money := base+"packages/rubygems/gems/billing-2.1.0.gem", base+"packages/rubygems/gems/money-1.0.gem"
	get := func(wait time.Duration, urls ...string) DownloadResult {
		t.Helper()
		res, err := m.Download(ctx, ft, urls, "run the tests", wait)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	fetched := func() int {
		n := 0
		for _, l := range testutil.ReadLog(t, cs.Log) {
			if strings.Contains(l, "--method GET") {
				n++
			}
		}
		return n
	}
	pending := func() []*Request { p, _ := m.Requests(ft.Slug, ReqPending); return p }

	// Refused without asking the user or the server.
	for _, u := range []string{base + "repository/archive.zip", "https://gl.other.test/api/v4/projects/7/packages/npm/x", "https://gh.company.test/api/v4/projects/7/packages/npm/x"} {
		if res := get(0, u); res.Status != ReqFailed || res.Files[0].Error == "" {
			t.Errorf("%s: %+v", u, res)
		}
	}
	if len(pending()) != 0 || fetched() != 0 {
		t.Fatalf("asked for refused files: %+v", pending())
	}

	// The user is asked once, and nothing is fetched before the answer.
	if res := get(0, billing, money); res.Status != ReqPending || len(res.Files) != 0 {
		t.Fatalf("first call: %+v", res)
	}
	get(0, billing)
	p := pending()
	if len(p) != 1 || p[0].Kind != KindPackages || p[0].Repo != cs.Host || len(p[0].Files) != 2 || p[0].Reason != "run the tests" || fetched() != 0 {
		t.Fatalf("requests: %+v, %d fetched", p, fetched())
	}
	m.Decide(ctx, p[0], "")
	if res := get(0, billing); res.Status != ReqPending || fetched() != 0 {
		t.Fatalf("after a no: %+v", res)
	}
	p = pending()
	go func() {
		time.Sleep(300 * time.Millisecond)
		m.Decide(ctx, p[0], "read")
	}()
	res := get(20*time.Second, billing, money, base+"packages/generic/none/1/x.bin", base+"variables")
	if res.Status != "done" || res.Files[0].Status != "downloaded" || res.Files[1].Status != "downloaded" ||
		!strings.Contains(res.Files[2].Error, "404 Not found") || !strings.Contains(res.Files[3].Error, "not a package") {
		t.Fatalf("after a yes: %+v", res)
	}
	onHost := func(p string) string { return filepath.Join(m.feedDir(ft.Slug), strings.TrimPrefix(p, FeedMount)) }
	if b, _ := os.ReadFile(onHost(res.Files[0].Path)); string(b) != gem {
		t.Errorf("content: %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(m.feedDir(ft.Slug), "downloads", "*", ".tmp-*")); len(left) != 0 {
		t.Errorf("left over: %v", left)
	}

	// Allowed from now on, and not fetched twice in a row.
	n := fetched()
	if res := get(20*time.Second, billing); res.Status != "done" || fetched() != n || len(pending()) != 0 {
		t.Errorf("again: %+v", res)
	}
	log, _ := m.RequestLog()
	var got []string
	for _, r := range log {
		got = append(got, r.Kind+" "+r.Status+" "+fileNames(r.Files))
	}
	s := strings.Join(got, " | ")
	for _, want := range []string{"download approved billing-2.1.0.gem, money-1.0.gem", "download failed x.bin", "packages approved billing-2.1.0.gem", "packages denied billing-2.1.0.gem, money-1.0.gem"} {
		if !strings.Contains(s, want) {
			t.Errorf("log: no %q in %s", want, s)
		}
	}

	// A slow file goes on after the call and is picked up by the next one.
	cs.SetPackage(t, "projects/7/packages/generic/big/1/big.bin", "big")
	cs.Slow(t, true)
	big := base + "packages/generic/big/1/big.bin"
	if res := get(100*time.Millisecond, big); res.Status != "running" || res.Files[0].Status != "running" {
		t.Errorf("slow: %+v", res)
	}
	if res := get(20*time.Second, big); res.Status != "done" || res.Files[0].Status != "downloaded" {
		t.Errorf("slow, second call: %+v", res)
	}
	cs.Slow(t, false)

	// Without a login, or once the server is gone from the context.
	cs.LogOut(t, true)
	if res := get(20*time.Second, base+"packages/generic/a/1/a"); !strings.Contains(res.Files[0].Error, "not logged in") {
		t.Errorf("logged out: %+v", res)
	}
	c.Servers = nil
	if err := m.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	if res := get(0, billing); res.Status != ReqFailed {
		t.Errorf("server removed: %+v", res)
	}
}

func TestSearchPackages(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	cs := testutil.NewCompanyServer(t, "gl.company.test", "glab", `[{"path_with_namespace":"team/ruby-kit"},{"path_with_namespace":"team/other"}]`)
	cs.SetPackage(t, "groups?min_access_level=10&order_by=path&per_page=100&page=1", `[{"full_path":"team/apps"},{"full_path":"mobile"},{"full_path":"team"},{"full_path":"teams"}]`)
	list := func(group, query, out string) {
		cs.SetPackage(t, "groups/"+group+"/packages?order_by=created_at&sort=desc&per_page=100&package_name="+query, out)
	}
	pkg := func(id int, name, version, typ string) string {
		return fmt.Sprintf(`{"id":%d,"name":%q,"version":%q,"package_type":%q,"project_id":7,"project_path":"team/lib"}`, id, name, version, typ)
	}
	files := func(id int, out string) {
		cs.SetPackage(t, fmt.Sprintf("projects/7/packages/%d/package_files?per_page=100", id), out)
	}
	for _, g := range []string{"mobile", "teams"} {
		for _, q := range []string{"billing_client", "ruby-kit", "nothing", "money&package_version=1.0"} {
			list(g, q, "[]")
		}
	}
	list("team", "billing_client", "["+pkg(3, "billing-client", "2.1.0", "rubygems")+","+pkg(2, "billing-client", "2.0.0", "rubygems")+","+pkg(9, "billing-client-extra", "1.0", "npm")+"]")
	files(3, `[{"file_name":"billing-client-2.1.0.gem","size":10},{"file_name":"billing-client-2.1.0.gem","size":12}]`)
	files(2, `[{"file_name":"billing-client-2.0.0.gem","size":9}]`)
	list("team", "ruby-kit", "[]")
	list("team", "nothing", "[]")
	list("team", "money&package_version=1.0", "["+pkg(5, "money", "1.0", "golang")+"]")

	c := &Context{Name: "co", Servers: []Server{{Host: cs.Host, Type: "gitlab"}, {Host: cs.Host, Type: "gitlab", Group: "team"}}}
	if err := m.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"co"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := m.SearchPackages(ctx, ft, []PackageQuery{{Name: "billing_client"}, {Name: "ruby-kit"}, {Name: "nothing"}, {Name: "money", Version: "1.0"}, {Name: "x"}})
	if err != nil || len(res.Results) != 5 {
		t.Fatalf("%+v %v", res, err)
	}
	r := res.Results
	if p := r[0].Packages; len(p) != 2 || p[0].Version != "2.1.0" || p[0].Project != "gl.company.test/team/lib" || len(p[0].Files) != 1 || p[0].Files[0].Size != 12 ||
		p[0].Files[0].URL != "https://gl.company.test/api/v4/projects/7/packages/rubygems/gems/billing-client-2.1.0.gem" {
		t.Errorf("exact name: %+v", r[0])
	}
	if len(r[1].Packages) != 0 || len(r[1].Repos) == 0 || !strings.HasSuffix(r[1].Repos[0].Name, "team/ruby-kit") || !strings.Contains(r[1].Note, "request_repo") {
		t.Errorf("a repo, not a package: %+v", r[1])
	}
	if p := r[3].Packages; len(p) != 1 || len(p[0].Files) != 0 || !strings.Contains(p[0].Note, "request_repo") {
		t.Errorf("package of code: %+v", r[3])
	}
	if r[4].Note == "" {
		t.Errorf("one letter: %+v", r[4])
	}
	log := strings.Join(testutil.ReadLog(t, cs.Log), "\n")
	if strings.Contains(log, "groups/team%2Fapps/packages") || !strings.Contains(log, "groups/teams/packages") {
		t.Errorf("groups searched:\n%s", log)
	}
	if pend, _ := m.Requests("", ReqPending); len(pend) != 0 {
		t.Errorf("a search asked the user: %+v", pend)
	}
	cs.LogOut(t, true)
	c.Servers = c.Servers[:1]
	m.SaveContext(c)
	m.roots.m = nil
	if res, err := m.SearchPackages(ctx, ft, []PackageQuery{{Name: "money"}}); err != nil || !strings.Contains(res.Note, "not logged in") {
		t.Errorf("logged out: %+v %v", res, err)
	}
}

// TestPackageFiles: what a search returns, Download accepts.
func TestPackageFiles(t *testing.T) {
	for _, c := range []struct{ typ, name, version, file, want string }{
		{"generic", "tool", "1.0", "a b.bin", "generic/tool/1.0/a%20b.bin"},
		{"rubygems", "kit", "1.0", "kit-1.0.gem", "rubygems/gems/kit-1.0.gem"},
		{"npm", "@team/ui", "1.0.0", "@team/ui-1.0.0.tgz", "npm/@team/ui/-/@team/ui-1.0.0.tgz"},
		{"pypi", "lib", "1.0", "lib-1.0.whl", "pypi/files/abc/lib-1.0.whl"},
		{"maven", "com/acme/lib", "1.0", "lib-1.0.jar", "maven/com/acme/lib/1.0/lib-1.0.jar"},
		{"nuget", "Lib", "1.0.0", "lib.1.0.0.nupkg", "nuget/download/Lib/1.0.0/lib.1.0.0.nupkg"},
		{"helm", "web", "0.1.0", "web-0.1.0.tgz", "helm/stable/charts/web-0.1.0.tgz"},
		{"conan", "x", "1", "conanfile.py", ""},
	} {
		got := packageFiles(apiPackage{Type: c.typ, Name: c.name, Version: c.version, ProjectID: 7, host: "gl.company.test"}, []packageFileInfo{{Name: c.file, SHA256: "abc"}})
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%s: %+v", c.typ, got)
			}
			continue
		}
		if len(got) != 1 || got[0].URL != "https://gl.company.test/api/v4/projects/7/packages/"+c.want {
			t.Errorf("%s: %+v", c.typ, got)
			continue
		}
		if _, err := parsePackageFile(got[0].URL); err != nil {
			t.Errorf("%s: %v", got[0].URL, err)
		}
	}
}
