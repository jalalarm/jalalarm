package jm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

// remoteSetup: a git server posing as github.com/acme with api and billing,
// and a context "org" with the server github.com/acme.
func remoteSetup(t *testing.T) (*Manager, *fakeEngine, *testutil.GitServer) {
	t.Helper()
	m, fe := newTestManager(t)
	gs := testutil.NewGitServer(t)
	gs.SetEnv(t)
	gs.AddRepo(t, "acme/api")
	gs.AddRepo(t, "acme/billing")
	gs.AddRepo(t, "acme/lib-auth")
	if err := m.Home.SaveContext(&Context{Name: "org", Servers: []Server{{Host: "github.com", Type: "github", Group: "acme"}}}); err != nil {
		t.Fatal(err)
	}
	return m, fe, gs
}

func TestRemoteChain(t *testing.T) {
	ctx := context.Background()
	m, _, gs := remoteSetup(t)

	w, err := newFeature(ctx, m, featureOpts{Name: "feature/9", Contexts: []string{"org"}, Repos: []string{"github.com/acme/api"}})
	if err != nil {
		t.Fatal(err)
	}
	e := w.Repos["api"]
	if e == nil || e.Source.Kind != "remote" || e.Source.Context != "org" || e.DefaultBranch != "main" || e.Base == "" {
		t.Fatalf("repo entry: %+v", e)
	}
	mirror := m.Home.Path("mirrors", "github.com", "acme", "api.git")
	if !fileExists(filepath.Join(mirror, "jm-fetched")) {
		t.Fatal("mirror not created")
	}
	clone := filepath.Join(m.FeatureDir(w.Slug), "api")
	if got := testutil.Git(t, clone, "config", "remote.origin.url"); got != "git@github.com:acme/api.git" {
		t.Errorf("origin: %s", got)
	}

	// Agent commits; push goes to the server on branch feature/9.
	testutil.WriteFile(t, filepath.Join(clone, "feature.txt"), "x\n")
	testutil.Git(t, clone, "add", ".")
	testutil.Git(t, clone, "commit", "-q", "-m", "feature")
	head := testutil.Git(t, clone, "rev-parse", "HEAD")
	res, err := m.Push(ctx, w, PushOpts{})
	if err != nil || res[0].Err != nil {
		t.Fatalf("push: %v %+v", err, res)
	}
	if got := gs.Branch(t, "acme/api", "feature/9"); got != head {
		t.Fatalf("server branch %q, want %q", got, head)
	}

	// A second feature reuses the fresh mirror (no refetch inside the TTL).
	stamp, _ := os.Stat(filepath.Join(mirror, "jm-fetched"))
	w2, err := newFeature(ctx, m, featureOpts{Name: "feature/10", Contexts: []string{"org"}, Repos: []string{"github:acme/api"}})
	if err != nil {
		t.Fatal(err)
	}
	stamp2, _ := os.Stat(filepath.Join(mirror, "jm-fetched"))
	if !stamp2.ModTime().Equal(stamp.ModTime()) {
		t.Error("mirror refetched within TTL")
	}
	// An existing remote branch is checked out instead of a new one.
	gs2 := filepath.Join(m.FeatureDir(w2.Slug), "api")
	testutil.Git(t, gs2, "rev-parse", "HEAD")

	// Upstream moves; fetch refreshes the mirror and origin/main in the clone.
	work := gs.AddRepo(t, "acme/other") // unrelated, just to have a work dir helper
	_ = work
	up := filepath.Join(t.TempDir(), "up")
	testutil.Git(t, filepath.Dir(up), "clone", "-q", gs.URL+"acme/api.git", up)
	testutil.WriteFile(t, filepath.Join(up, "up.txt"), "u\n")
	testutil.Git(t, up, "add", ".")
	testutil.Git(t, up, "commit", "-q", "-m", "upstream")
	testutil.Git(t, up, "push", "-q", "origin", "main")
	if err := m.FetchRepo(ctx, w, "api"); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, clone, "log", "-1", "--format=%s", "origin/main"); got != "upstream" {
		t.Errorf("origin/main after fetch: %q", got)
	}
}

func TestPushPRs(t *testing.T) {
	ctx := context.Background()
	m, _, gs := remoteSetup(t)
	bin, log := testutil.FakeGH(t, "[]")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	w, err := newFeature(ctx, m, featureOpts{Name: "feat/x", Contexts: []string{"org"}, Repos: []string{"github.com/acme/api", "github.com/acme/billing"}})
	if err != nil {
		t.Fatal(err)
	}
	// Only commits are pushed: a repo with just uncommitted files is skipped.
	billing := filepath.Join(m.FeatureDir(w.Slug), "billing")
	testutil.WriteFile(t, filepath.Join(billing, "b.txt"), "b")
	testutil.Git(t, billing, "add", ".")
	testutil.Git(t, billing, "commit", "-q", "-m", "billing first")
	testutil.WriteFile(t, filepath.Join(m.FeatureDir(w.Slug), "api", "wip.txt"), "wip")
	res, _ := m.Push(ctx, w, PushOpts{})
	if len(res) != 2 || res[0].Err != nil || res[0].Note != "no new commits" || gs.Branch(t, "acme/api", "feat/x") != "" || res[1].Err != nil || gs.Branch(t, "acme/billing", "feat/x") != res[1].Commit {
		t.Fatalf("push with uncommitted files: %+v", res)
	}
	os.Remove(filepath.Join(m.FeatureDir(w.Slug), "api", "wip.txt"))

	for _, n := range []string{"api", "billing"} {
		dir := filepath.Join(m.FeatureDir(w.Slug), n)
		testutil.WriteFile(t, filepath.Join(dir, "f.txt"), n)
		testutil.Git(t, dir, "add", ".")
		testutil.Git(t, dir, "commit", "-q", "-m", "change "+n)
	}
	res, err = m.Push(ctx, w, PushOpts{PR: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Err != nil || r.PR != "https://github.com/acme/"+r.Repo+"/pull/7" {
			t.Errorf("result: %+v", r)
		}
	}
	calls := strings.Join(testutil.ReadLog(t, log), "\n")
	for _, want := range []string{
		"pr create --repo acme/api --head feat/x --base main --title feat/x",
		"pr create --repo acme/billing --head feat/x --base main",
		"pr edit https://github.com/acme/api/pull/7 --body",
		"https://github.com/acme/billing/pull/7", // api's body links billing
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("gh calls missing %q:\n%s", want, calls)
		}
	}
	w, _ = m.LoadFeature("feat/x")
	if w.Repos["api"].PR == "" || w.Repos["api"].Pushed == "" {
		t.Error("PR/pushed not saved")
	}
	// Pushing again does not create new PRs.
	before := len(testutil.ReadLog(t, log))
	m.Push(ctx, w, PushOpts{PR: true})
	for _, l := range testutil.ReadLog(t, log)[before:] {
		if strings.HasPrefix(l, "pr create") {
			t.Errorf("second push created a PR: %s", l)
		}
	}
}

func TestCatalogCache(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	bin, log := testutil.FakeGH(t, `[{"nameWithOwner":"acme/api","description":"API server"},
{"nameWithOwner":"acme/billing","description":"Invoices"},
{"nameWithOwner":"acme/old","isArchived":true}]`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := Server{Host: "github.com", Type: "github", Group: "acme"}

	repos, err := m.Catalog(ctx, s, catalogTTL)
	if err != nil || len(repos) != 2 {
		t.Fatalf("catalog: %v %+v", err, repos)
	}
	if _, err := m.Catalog(ctx, s, catalogTTL); err != nil {
		t.Fatal(err)
	}
	if n := len(testutil.ReadLog(t, log)); n != 1 {
		t.Errorf("gh called %d times, want 1 (cached)", n)
	}
	m.Catalog(ctx, s, 0)
	if n := len(testutil.ReadLog(t, log)); n != 2 {
		t.Errorf("refresh did not call gh")
	}
	if got := SearchCatalog(repos, "invoice"); len(got) != 1 || got[0].FullName != "acme/billing" {
		t.Errorf("search: %+v", got)
	}
	s.Archived = true // must not use the list without them
	if repos, err := m.Catalog(ctx, s, catalogTTL); err != nil || len(repos) != 3 || !repos[2].Archived {
		t.Errorf("with archived: %+v %v", repos, err)
	}
}

func TestAutoApproveClones(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	c, _ := m.Home.LoadContext("org")
	c.AutoApprove = []RuleSpec{{Mode: "write", Repos: []string{"acme/lib-*"}}, {Mode: "read", Repos: []string{"acme/*"}}}
	m.Home.SaveContext(c)
	w, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"org"}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := m.SubmitRequest(ctx, w, "lib-auth", "write", "shared auth")
	if err != nil || r.Status != ReqApproved || !r.Auto || !fileExists(filepath.Join(r.Path, "src.txt")) {
		t.Fatalf("write auto-approve: %+v %v", r, err)
	}
	r, _ = m.SubmitRequest(ctx, w, "billing", "read", "look")
	if r.Status != ReqApproved || !strings.HasSuffix(r.Path, "_ref/billing") {
		t.Fatalf("read auto-approve: %+v", r)
	}
	r, _ = m.SubmitRequest(ctx, w, "api", "write", "change")
	if r.Status != ReqPending {
		t.Fatalf("write on acme/* must wait for the user: %+v", r)
	}
	// Asking again for a repo that is already there answers immediately.
	r, _ = m.SubmitRequest(ctx, w, "lib-auth", "read", "again")
	if r.Status != ReqApproved {
		t.Errorf("existing repo: %+v", r)
	}
}

// syncBuffer is an io.Writer safe for concurrent use.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestApprovalLoop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m, _, _ := remoteSetup(t)
	w, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"org"}})
	if err != nil {
		t.Fatal(err)
	}
	r1, _ := m.SubmitRequest(ctx, w, "api", "write", "first")
	r2, _ := m.SubmitRequest(ctx, w, "billing", "write", "second")

	in, inW := io.Pipe()
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- m.approvalLoop(ctx, ServeOpts{In: in, Out: out}) }()

	waitFor(t, "first prompt", func() bool { return strings.Contains(out.String(), `"first"`) })
	fmt.Fprintln(inW, "s") // skip api
	waitFor(t, "second prompt", func() bool { return strings.Contains(out.String(), `"second"`) })
	fmt.Fprintln(inW, "r") // billing read-only
	waitFor(t, "billing approved", func() bool { return strings.Contains(out.String(), "_ref/billing") })
	waitFor(t, "skipped one shown again", func() bool { return strings.Count(out.String(), `"first"`) >= 2 })
	fmt.Fprintln(inW, "n")
	waitFor(t, "denied", func() bool {
		r, _ := m.GetRequest(w.Slug, r1.ID)
		return r.Status == ReqDenied
	})
	got2, _ := m.GetRequest(w.Slug, r2.ID)
	if got2.Status != ReqApproved || got2.Mode != "read" || !fileExists(got2.Path) {
		t.Errorf("billing: %+v", got2)
	}
	cancel()
	inW.Close()
	<-done
}

func TestEmptyRepo(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	src := testutil.NewRepo(t, filepath.Join(t.TempDir(), "empty"), true)
	w, err := newFeature(ctx, m, featureOpts{Name: "start", Repos: []string{src}})
	if err != nil {
		t.Fatal(err)
	}
	e := w.Repos["empty"]
	if e.Base != "" || e.DefaultBranch != "main" {
		t.Errorf("entry: %+v", e)
	}
	sts, _ := m.Status(ctx, w)
	if sts[0].Err != nil || sts[0].Branch != "start" || sts[0].Ahead != 0 {
		t.Fatalf("status of empty repo: %+v", sts[0])
	}
	if err := m.FetchRepo(ctx, w, "empty"); err != nil {
		t.Errorf("fetch of empty source: %v", err)
	}
	clone := filepath.Join(m.FeatureDir(w.Slug), "empty")
	testutil.WriteFile(t, filepath.Join(clone, "main.go"), "package main\n")
	testutil.Git(t, clone, "add", ".")
	testutil.Git(t, clone, "commit", "-q", "-m", "first commit")
	sts, _ = m.Status(ctx, w)
	if sts[0].Ahead != 1 || !sts[0].Unpushed {
		t.Fatalf("status after first commit: %+v", sts[0])
	}
	if err := m.Diff(ctx, w); err != nil {
		t.Errorf("diff: %v", err)
	}
	res, err := m.Push(ctx, w, PushOpts{})
	if err != nil || res[0].Err != nil {
		t.Fatalf("push: %v %+v", err, res)
	}
	if got := testutil.Git(t, src, "log", "-1", "--format=%s", "start"); got != "first commit" {
		t.Errorf("source branch: %q", got)
	}
}

// recRunner records commands and answers by command prefix.
type recRunner struct {
	mu    sync.Mutex
	calls []string
	out   map[string]string
	fail  map[string]bool
}

func (r *recRunner) Output(_ context.Context, c Cmd) (string, error) {
	line := strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " "))
	if c.Stdin != nil {
		b, _ := io.ReadAll(c.Stdin)
		line += " <stdin:" + strings.TrimSpace(string(b)) + ">"
	}
	r.mu.Lock()
	r.calls = append(r.calls, line)
	r.mu.Unlock()
	for p, fail := range r.fail {
		if fail && strings.HasPrefix(line, p) {
			return "", errors.New("exit status 1")
		}
	}
	for p, o := range r.out {
		if strings.HasPrefix(line, p) {
			return o, nil
		}
	}
	return "", nil
}
func (r *recRunner) Run(ctx context.Context, c Cmd) error { _, err := r.Output(ctx, c); return err }

func TestSbxEngine(t *testing.T) {
	ctx := context.Background()
	r := &recRunner{out: map[string]string{
		"sbx ls": `[{"name":"jm-a","status":"running"},{"name":"jm-b","status":"stopped"}]`,
		"sbx settings get ssh.agentForwardingEnabled": "true",
	}}
	e := Sbx{R: r}
	err := e.Create(ctx, SandboxSpec{Name: "jm-a", Memory: "4g", CPUs: 2,
		Mounts: []Mount{{Host: "/ws"}, {Host: "/docs", Target: "/ctx/org", ReadOnly: true}},
		Ports:  []PortMap{{Host: 41000, Sandbox: 3000}}})
	if err != nil {
		t.Fatal(err)
	}
	want := "sbx --no-input create --no-progress --name jm-a --skills off --memory 4g --cpus 2 -p 127.0.0.1:41000:3000 claude /ws /docs:/ctx/org:ro"
	if r.calls[0] != want {
		t.Errorf("create:\n got %s\nwant %s", r.calls[0], want)
	}
	if err := e.Create(ctx, SandboxSpec{Name: "x", Mounts: []Mount{{Host: "/a:b"}}}); err == nil {
		t.Error("mount with ':' accepted")
	}
	states, _ := e.List(ctx)
	if states["jm-a"] != StateRunning || states["jm-b"] != StateStopped {
		t.Errorf("list: %v", states)
	}
	if err := e.CheckIsolation(ctx); err == nil {
		t.Error("ssh agent forwarding not detected")
	}
	r.out["sbx settings get ssh.agentForwardingEnabled"] = "false"
	if err := e.CheckIsolation(ctx); err != nil {
		t.Error(err)
	}
	e.RegisterMCP(ctx, "jm-h", "http://127.0.0.1:7777/mcp", "tok")
	calls := strings.Join(r.calls, "\n")
	for _, s := range []string{
		"sbx --no-input mcp rm --force jm-h",
		"sbx secret set mcp:jm-h:token --force <stdin:tok>",
		"sbx --no-input mcp add jm-h --url http://127.0.0.1:7777/mcp --header Authorization: Bearer ${token} --sandbox-identity-headers",
	} {
		if !strings.Contains(calls, s) {
			t.Errorf("missing %q in\n%s", s, calls)
		}
	}
	if strings.Contains(calls, " tok ") || strings.HasSuffix(calls, " tok") {
		t.Error("token passed on the command line")
	}
	e.Exec(ctx, "jm-a", ExecOpts{Interactive: true, Dir: "/ws"}, "tmux", "attach")
	if last := r.calls[len(r.calls)-1]; last != "sbx exec -it -w /ws jm-a tmux attach" {
		t.Errorf("exec: %s", last)
	}
}

// sessEngine records sandbox commands and simulates tmux sessions and
// windows. A command named "false" exits at once.
type sessEngine struct {
	*fakeEngine
	mu    sync.Mutex
	calls []string
	tmux  map[string]map[string]bool // session -> live windows
}

func (s *sessEngine) Output(_ context.Context, _ string, o ExecOpts, argv ...string) (string, error) {
	line := strings.Join(argv, " ")
	if o.Stdin != nil {
		b, _ := io.ReadAll(o.Stdin)
		line += " <stdin:" + strings.TrimSpace(string(b)) + ">"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, line)
	if s.tmux == nil {
		s.tmux = map[string]map[string]bool{}
	}
	flag := func(f string) string {
		for i, a := range argv {
			if a == "--" {
				break
			}
			if a == f && i+1 < len(argv) {
				return strings.TrimSuffix(strings.TrimPrefix(argv[i+1], "="), ":")
			}
		}
		return ""
	}
	cmd := ""
	for i, a := range argv {
		if a == "--" && i+1 < len(argv) {
			cmd = argv[i+1]
			break
		}
	}
	switch {
	case strings.Contains(line, "command -v"):
		if argv[len(argv)-1] == "nope" {
			return "", errors.New("not found")
		}
	case strings.Contains(line, "has-session"):
		if s.tmux[flag("-t")] == nil {
			return "", errors.New("no session")
		}
	case strings.Contains(line, "list-windows"):
		var out []string
		for sess, wins := range s.tmux {
			names := make([]string, 0, len(wins))
			for w := range wins {
				names = append(names, w)
			}
			sort.Strings(names)
			for i, w := range names {
				att := "0"
				if sess == "main" {
					att = "1"
				}
				active := "0"
				if i == 0 {
					active = "1"
				}
				out = append(out, fmt.Sprintf("%s %d %s %s %s", sess, i+1, w, active, att))
			}
		}
		return strings.Join(out, "\n"), nil
	case strings.Contains(line, "new-session") || strings.Contains(line, "new-window"):
		sess := flag("-s")
		if sess == "" {
			sess = flag("-t")
		}
		if cmd != "false" {
			if s.tmux[sess] == nil {
				s.tmux[sess] = map[string]bool{}
			}
			s.tmux[sess][flag("-n")] = true
		}
	case strings.Contains(line, "kill-window"):
		sess, idx, _ := strings.Cut(flag("-t"), ":")
		names := make([]string, 0, len(s.tmux[sess]))
		for w := range s.tmux[sess] {
			names = append(names, w)
		}
		sort.Strings(names) // numbered from 1, as list-windows above
		for i, w := range names {
			if fmt.Sprint(i+1) == idx {
				delete(s.tmux[sess], w)
			}
		}
		if len(s.tmux[sess]) == 0 {
			delete(s.tmux, sess)
		}
	case strings.Contains(line, "kill-session"):
		delete(s.tmux, flag("-t"))
	}
	return "/usr/bin/tmux", nil
}
func (s *sessEngine) Exec(ctx context.Context, n string, o ExecOpts, argv ...string) error {
	_, err := s.Output(ctx, n, o, argv...)
	return err
}

// exit simulates a window's process ending.
func (s *sessEngine) exit(sess, win string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tmux[sess], win)
	if len(s.tmux[sess]) == 0 {
		delete(s.tmux, sess)
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	se := &sessEngine{fakeEngine: fe}
	m.Engine = se
	w, err := newFeature(ctx, m, featureOpts{Name: "s"})
	if err != nil {
		t.Fatal(err)
	}
	dir := m.FeatureDir(w.Slug)
	se.calls = nil
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(m.Run(ctx, w, "main", []string{"claude"}, RunOpts{Detach: true}))
	must(m.Run(ctx, w, "main", []string{"claude", "--resume", "abc"}, RunOpts{Detach: true}))
	must(m.Run(ctx, w, "new", []string{"codex"}, RunOpts{Detach: true, Dir: "api"}))
	must(m.Attach(ctx, w, "main", "2"))
	rec, _ := m.loadSession(w, "main")
	if len(rec.Windows) != 2 || rec.Windows[0].Name != "claude" || rec.Windows[1].Name != "claude-2" {
		t.Fatalf("record: %+v", rec)
	}
	id := rec.Windows[0].ClaudeID
	if len(id) != 36 || rec.Windows[1].ClaudeID != "abc" {
		t.Fatalf("claude ids: %q %q", id, rec.Windows[1].ClaudeID)
	}
	calls := strings.Join(se.calls, "\n")
	for _, s := range []string{
		"tmux new-session -d -s main -n claude -c " + dir + " -- claude --session-id " + id + " --dangerously-skip-permissions",
		"tmux new-window -t =main: -n claude-2 -c " + dir + " -- claude --dangerously-skip-permissions --resume abc",
		"tmux new-session -d -s new -n codex -c " + dir + "/api -- codex",
		"tmux select-window -t =main:2",
		"tmux attach-session -t =main",
	} {
		if !strings.Contains(calls, s) {
			t.Errorf("missing %q in\n%s", s, calls)
		}
	}

	// Both claude windows exit: main stays listed as exited.
	se.exit("main", "claude")
	ss, _ := m.Sessions(ctx, w, true)
	if len(ss) != 2 || ss[0].Name != "main" || ss[0].Status() != "running" || ss[0].Ready() != "1/2" {
		t.Errorf("sessions: %+v", ss)
	}
	if wins := ss[0].Wins; len(wins) != 2 || wins[0].Name != "claude-2" || !wins[0].Running || wins[0].Index != 1 ||
		wins[1].Name != "claude" || wins[1].Running || wins[1].Argv[0] != "claude" {
		t.Errorf("windows: %+v", wins)
	}
	se.exit("main", "claude-2")
	ss, _ = m.Sessions(ctx, w, true)
	if ss[0].Status() != "exited" || ss[0].Ready() != "0/2" {
		t.Errorf("exited: %+v", ss[0])
	}
	if err := m.Attach(ctx, w, "main", ""); err == nil || !strings.Contains(err.Error(), "jm resume main") {
		t.Errorf("attach exited: %v", err)
	}
	// A stopped sandbox is not touched; its sessions are exited.
	n := len(se.calls)
	if ss, _ := m.Sessions(ctx, w, false); len(ss) != 2 || ss[1].Status() != "exited" || len(se.calls) != n {
		t.Errorf("offline: %+v", ss)
	}

	// Resume reopens each conversation by id, with the token on stdin.
	const tok = "sk-ant-oat01-TESTTOKEN"
	must(m.SetClaudeToken(tok))
	se.calls = nil
	must(m.Resume(ctx, w, "main", true))
	calls = strings.Join(se.calls, "\n")
	for _, s := range []string{
		"-n claude -c " + dir + " -- claude --resume " + id + " --dangerously-skip-permissions <stdin:" + tok + ">",
		"new-window -t =main: -n claude-2 -c " + dir + " -- claude --resume abc --dangerously-skip-permissions <stdin:" + tok + ">",
	} {
		if !strings.Contains(calls, s) {
			t.Errorf("resume: missing %q in\n%s", s, calls)
		}
	}
	if ss, _ := m.Sessions(ctx, w, true); ss[0].Status() != "running" {
		t.Errorf("after resume: %+v", ss[0])
	}
	se.calls = nil
	err = m.Resume(ctx, w, "main", true) // running: nothing to restart
	if err == nil || !strings.Contains(err.Error(), "jm attach main") {
		t.Errorf("resume of a running session: %v", err)
	}
	if strings.Contains(strings.Join(se.calls, "\n"), "new-") {
		t.Errorf("resume restarted a running window: %v", se.calls)
	}

	// Errors.
	if err := m.Run(ctx, w, "x", []string{"nope"}, RunOpts{Detach: true}); err == nil || !strings.Contains(err.Error(), "command not found") {
		t.Errorf("missing command: %v", err)
	}
	if err := m.Run(ctx, w, "quick", []string{"false"}, RunOpts{Detach: true}); err == nil || !strings.Contains(err.Error(), "exited right away") {
		t.Errorf("quick exit: %v", err)
	}
	if r, _ := m.loadSession(w, "quick"); r != nil {
		t.Error("a window that never ran was recorded")
	}
	if err := m.Run(ctx, w, "x", []string{"sh"}, RunOpts{Dir: "../../etc"}); err == nil {
		t.Error("--dir escaping the feature accepted")
	}
	if err := m.Run(ctx, w, "bad name", []string{"sh"}, RunOpts{}); err == nil {
		t.Error("bad session name accepted")
	}
	if err := m.Resume(ctx, w, "ghost", true); err == nil {
		t.Error("resume of missing session")
	}

	// delete session forgets it, running or exited.
	must(m.Terminate(ctx, w, "main"))
	se.exit("new", "codex")
	must(m.Terminate(ctx, w, "new"))
	if ss, _ := m.Sessions(ctx, w, true); len(ss) != 0 {
		t.Errorf("after delete: %+v", ss)
	}
	if err := m.Terminate(ctx, w, "ghost"); err == nil {
		t.Error("terminate of missing session")
	}
	m.RemoveClaudeToken()
}

func TestClaudeToken(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	se := &sessEngine{fakeEngine: fe}
	m.Engine = se
	w, err := newFeature(ctx, m, featureOpts{Name: "s"})
	if err != nil {
		t.Fatal(err)
	}
	dir := m.FeatureDir(w.Slug)
	// Claude gets the setup-token through stdin, never in an argument.
	if err := m.SetClaudeToken("sk-ant-api03-not-a-setup-token"); err == nil {
		t.Error("API key accepted as setup-token")
	}
	const tok = "sk-ant-oat01-TESTTOKEN"
	if err := m.SetClaudeToken(tok); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(m.claudeTokenPath()); st.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v", st.Mode().Perm())
	}
	se.calls = nil
	m.Run(ctx, w, "main", []string{"bash"}, RunOpts{Detach: true})
	m.Run(ctx, w, "main", []string{"claude", "--resume"}, RunOpts{Detach: true})
	var claudeCall, bashCall string
	for _, c := range se.calls {
		if strings.Contains(c, "-- claude") {
			claudeCall = c
		}
		if strings.Contains(c, "-- bash") {
			bashCall = c
		}
	}
	want := `sh -c IFS= read -r t; sub=$1; shift; exec tmux "$sub" -e "CLAUDE_CODE_OAUTH_TOKEN=$t" "$@" sh new-window -t =main: -n claude -c ` + dir + " -- claude --dangerously-skip-permissions --resume <stdin:" + tok + ">"
	if claudeCall != want {
		t.Errorf("claude run:\n got %s\nwant %s", claudeCall, want)
	}
	if strings.Contains(bashCall, tok) || strings.Contains(bashCall, "<stdin") {
		t.Errorf("token given to a non-claude command: %s", bashCall)
	}
	m.RemoveClaudeToken()
	if tok, _ := m.ClaudeToken(); tok != "" {
		t.Error("token not removed")
	}
}

func TestPruneCache(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	w, _ := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"org"}, Repos: []string{"github.com/acme/api", "github.com/acme/billing"}})
	if err := m.RemoveRepo(ctx, w, "billing", true); err != nil {
		t.Fatal(err)
	}
	removed, err := m.PruneCache(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || !strings.HasSuffix(removed[0], "acme/billing.git") {
		t.Errorf("removed: %v", removed)
	}
	if !fileExists(m.Home.Path("mirrors", "github.com", "acme", "api.git")) {
		t.Error("mirror in use was removed")
	}
}

func TestServeSingleInstance(t *testing.T) {
	m, _ := newTestManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	port, _ := freePort()
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- m.Serve(ctx, ServeOpts{Port: port, Out: out}) }()
	waitFor(t, "server start", func() bool { return strings.Contains(out.String(), "serving") })
	if !fileExists(m.registeredPath()) {
		t.Error("not registered")
	}
	err := m.Serve(context.Background(), ServeOpts{Port: port, Out: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("second instance: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
	// After a restart on another port it registers again.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	out2 := &syncBuffer{}
	go m.Serve(ctx2, ServeOpts{Port: port + 1, Out: out2})
	waitFor(t, "re-register", func() bool { return strings.Contains(out2.String(), "registering") })
}

func TestLinkContext(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	w, err := newFeature(ctx, m, featureOpts{Name: "late"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SubmitRequest(ctx, w, "billing", "write", "x"); err == nil {
		t.Fatal("request resolved without a context")
	}
	if _, err := m.LinkContext("late", "nope"); err == nil {
		t.Error("missing context linked")
	}
	if _, err := m.LinkContext("late", "org"); err != nil {
		t.Fatal(err)
	}
	m.LinkContext("late", "org") // idempotent
	if ws, _ := m.LoadWorkspace("late"); len(ws.Contexts) != 1 {
		t.Errorf("contexts: %v", ws.Contexts)
	}
	r, err := m.SubmitRequest(ctx, w, "billing", "write", "x")
	if err != nil || r.Status != ReqPending || r.Repo != "github.com/acme/billing" {
		t.Fatalf("after attach: %+v %v", r, err)
	}
	if err := m.UnlinkContext("late", "org"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SubmitRequest(ctx, w, "api", "write", "x"); err == nil {
		t.Error("request resolved after detach")
	}
}

func TestLocalContextRepos(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	real := func(p string) string { r, _ := filepath.EvalSymlinks(p); return r }
	explicit := real(testutil.NewRepo(t, filepath.Join(t.TempDir(), "api"), false)) // shadows remote acme/api
	root := real(t.TempDir())
	web := testutil.NewRepo(t, filepath.Join(root, "web"), false)
	os.MkdirAll(filepath.Join(root, "notes"), 0o755) // not a git repo
	outside := testutil.NewRepo(t, filepath.Join(t.TempDir(), "secret"), false)
	os.Symlink(outside, filepath.Join(root, "linked")) // symlinked repo is not offered

	c, _ := m.Home.LoadContext("org")
	c.Local = []string{explicit}
	c.LocalRoots = []string{root}
	c.AutoApprove = []RuleSpec{{Mode: "write", Repos: []string{"web"}}}
	if err := m.Home.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	// Paths inside the jm home are refused (agents write there).
	bad := *c
	bad.LocalRoots = []string{m.Home.Path("ws")}
	if err := m.Home.SaveContext(&bad); err == nil {
		t.Error("local root inside the home accepted")
	}
	c, _ = m.Home.LoadContext("org")
	names := map[string]bool{}
	for _, r := range c.LocalRepos() {
		names[r.FullName] = true
	}
	if !names["api"] || !names["web"] || names["notes"] || names["linked"] || len(names) != 2 {
		t.Errorf("local repos: %v", names)
	}

	w, err := newFeature(ctx, m, featureOpts{Name: "loc", Contexts: []string{"org"}})
	if err != nil {
		t.Fatal(err)
	}
	ctxs, _ := m.Contexts(w)
	for ref, want := range map[string]string{"api": explicit, "web": web} {
		src, err := ResolveRef(ref, ctxs, AgentRefs)
		if err != nil || src.Kind != "local" || src.Path != want {
			t.Errorf("%s: %+v %v", ref, src, err)
		}
	}
	if src, _ := ResolveRef("billing", ctxs, AgentRefs); src.Kind != "remote" {
		t.Errorf("billing should fall through to the remote: %+v", src)
	}
	for _, ref := range []string{"notes", "linked", "../secret", "secret", root + "/web"} {
		if src, err := ResolveRef(ref, ctxs, AgentRefs); err == nil && src.Kind == "local" {
			t.Errorf("agent got local repo via %q: %+v", ref, src)
		}
	}

	// web is auto-approved by folder name; api waits for the user.
	r, err := m.SubmitRequest(ctx, w, "web", "write", "ui")
	if err != nil || r.Status != ReqApproved || !fileExists(filepath.Join(r.Path, "README.md")) {
		t.Fatalf("web: %+v %v", r, err)
	}
	r, _ = m.SubmitRequest(ctx, w, "api", "write", "server")
	if r.Status != ReqPending || r.Repo != explicit {
		t.Fatalf("api: %+v", r)
	}
	if err := m.Decide(ctx, r, "write"); err != nil || r.Status != ReqApproved {
		t.Fatalf("approve api: %+v %v", r, err)
	}

	// The agent's commit goes back into the user's local checkout.
	clone := filepath.Join(m.FeatureDir(w.Slug), "api")
	testutil.WriteFile(t, filepath.Join(clone, "x.go"), "package x\n")
	testutil.Git(t, clone, "add", ".")
	testutil.Git(t, clone, "commit", "-q", "-m", "local change")
	w, _ = m.LoadFeature("loc") // the approval added api; reload like the CLI does
	if res, err := m.Push(ctx, w, PushOpts{Only: []string{"api"}}); err != nil || len(res) != 1 || res[0].Err != nil {
		t.Fatalf("push: %v %+v", err, res)
	}
	if got := testutil.Git(t, explicit, "log", "-1", "--format=%s", "loc"); got != "local change" {
		t.Errorf("local repo branch: %q", got)
	}
}

// TestClaudePermissions: claude acts without asking unless the command says
// otherwise, at the first start and when resumed.
func TestClaudePermissions(t *testing.T) {
	const skip = "--dangerously-skip-permissions"
	for _, c := range []struct{ argv, start, resume string }{
		{"claude", "claude --session-id ID " + skip, "claude --resume ID " + skip},
		{"claude --model opus", "claude --session-id ID " + skip + " --model opus", "claude --resume ID " + skip + " --model opus"},
		{"claude " + skip, "claude --session-id ID " + skip, "claude --resume ID " + skip},
		{"claude --permission-mode manual", "claude --session-id ID --permission-mode manual", "claude --resume ID --permission-mode manual"},
		{"claude --permission-mode=plan", "claude --session-id ID --permission-mode=plan", "claude --resume ID --permission-mode=plan"},
		{"codex", "codex", "codex"},
		{"bash", "bash", "bash"},
	} {
		win := WindowRecord{Argv: strings.Fields(c.argv), ClaudeID: "ID"}
		if got := strings.Join(launchArgv(win, false, []string{skip}), " "); got != c.start {
			t.Errorf("%s: start %s", c.argv, got)
		}
		if got := strings.Join(launchArgv(win, true, []string{skip}), " "); got != c.resume {
			t.Errorf("%s: resume %s", c.argv, got)
		}
	}
}

// TestAgents: the settings decide what a plain claude asks, and a command from
// the app runs as it was shown, also when resumed.
func TestAgents(t *testing.T) {
	m, _ := newTestManager(t)
	h := m.Home
	perms := func() string { p, _ := h.claudePermissions(); return strings.Join(p, " ") }
	if a, err := h.Agents(); err != nil || len(a) != 2 || a[0].Command != "claude --dangerously-skip-permissions" || perms() != "--dangerously-skip-permissions" {
		t.Fatalf("defaults: %+v %v", a, err)
	}
	for _, bad := range [][]Agent{{{"", "claude"}}, {{"A", " "}}, {{"A", "x"}, {"a", "y"}}} {
		if h.SaveAgents(bad) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	for cmd, want := range map[string]string{
		"claude --model opus --permission-mode plan": "--permission-mode plan",
		"claude --permission-mode=plan":              "--permission-mode=plan",
		"claude":                                     "",
		"codex":                                      "--dangerously-skip-permissions", // no claude set
	} {
		if err := h.SaveAgents([]Agent{{"A", cmd}, {}}); err != nil {
			t.Fatal(err)
		}
		if got := perms(); got != want {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if err := h.SaveAgents(nil); err != nil {
		t.Fatal(err)
	}
	if a, _ := h.Agents(); len(a) != 2 {
		t.Errorf("not the defaults again: %+v", a)
	}
	win := WindowRecord{Argv: []string{"claude"}, ClaudeID: "ID", Exact: true}
	if got := strings.Join(launchArgv(win, true, []string{"--x"}), " "); got != "claude --resume ID" {
		t.Errorf("exact: %s", got)
	}
	for p, want := range map[string]string{"claude": "claude", "/usr/bin/codex": "codex", "bash": "claude", "": "claude"} {
		if got := sandboxAgent(p); got != want {
			t.Errorf("sandbox for %q: %s", p, got)
		}
	}
}
