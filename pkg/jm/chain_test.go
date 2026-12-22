package jm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

// remoteSetup: a git server posing as github.com/acme with api and billing,
// and a context "org" whose remote is github:acme.
func remoteSetup(t *testing.T) (*Manager, *fakeEngine, *testutil.GitServer) {
	t.Helper()
	m, fe := newTestManager(t)
	gs := testutil.NewGitServer(t)
	gs.SetEnv(t)
	gs.AddRepo(t, "acme/api")
	gs.AddRepo(t, "acme/billing")
	gs.AddRepo(t, "acme/lib-auth")
	if err := m.Home.SaveContext(&Context{Name: "org", Remote: "github:acme"}); err != nil {
		t.Fatal(err)
	}
	return m, fe, gs
}

func TestRemoteChain(t *testing.T) {
	ctx := context.Background()
	m, _, gs := remoteSetup(t)

	w, err := m.New(ctx, NewOpts{Name: "feature/9", Contexts: []string{"org"}, Repos: []string{"api"}})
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
	clone := filepath.Join(m.WSDir(w.Slug), "api")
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

	// A second workspace reuses the fresh mirror (no refetch inside the TTL).
	stamp, _ := os.Stat(filepath.Join(mirror, "jm-fetched"))
	w2, err := m.New(ctx, NewOpts{Name: "feature/10", Contexts: []string{"org"}, Repos: []string{"github:acme/api"}})
	if err != nil {
		t.Fatal(err)
	}
	stamp2, _ := os.Stat(filepath.Join(mirror, "jm-fetched"))
	if !stamp2.ModTime().Equal(stamp.ModTime()) {
		t.Error("mirror refetched within TTL")
	}
	// An existing remote branch is checked out instead of a new one.
	gs2 := filepath.Join(m.WSDir(w2.Slug), "api")
	testutil.Git(t, gs2, "rev-parse", "HEAD")

	// Upstream moves; sync refreshes the mirror and origin/main in the clone.
	work := gs.AddRepo(t, "acme/other") // unrelated, just to have a work dir helper
	_ = work
	up := filepath.Join(t.TempDir(), "up")
	testutil.Git(t, filepath.Dir(up), "clone", "-q", gs.URL+"acme/api.git", up)
	testutil.WriteFile(t, filepath.Join(up, "up.txt"), "u\n")
	testutil.Git(t, up, "add", ".")
	testutil.Git(t, up, "commit", "-q", "-m", "upstream")
	testutil.Git(t, up, "push", "-q", "origin", "main")
	if err := m.SyncRepo(ctx, w, "api"); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, clone, "log", "-1", "--format=%s", "origin/main"); got != "upstream" {
		t.Errorf("origin/main after sync: %q", got)
	}
}

func TestPushPRs(t *testing.T) {
	ctx := context.Background()
	m, _, gs := remoteSetup(t)
	bin, log := testutil.FakeGH(t, "[]")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	w, err := m.New(ctx, NewOpts{Name: "feat/x", Contexts: []string{"org"}, Repos: []string{"api", "billing"}})
	if err != nil {
		t.Fatal(err)
	}
	// All or nothing: a dirty repo blocks pushing the clean one too.
	billing := filepath.Join(m.WSDir(w.Slug), "billing")
	testutil.WriteFile(t, filepath.Join(billing, "b.txt"), "b")
	testutil.Git(t, billing, "add", ".")
	testutil.Git(t, billing, "commit", "-q", "-m", "billing first")
	testutil.WriteFile(t, filepath.Join(m.WSDir(w.Slug), "api", "wip.txt"), "wip")
	res, _ := m.Push(ctx, w, PushOpts{})
	if len(res) != 2 || res[0].Err == nil || res[1].Note != "not pushed: other repos are not ready" || gs.Branch(t, "acme/billing", "feat/x") != "" {
		t.Fatalf("partial push: %+v", res)
	}
	os.Remove(filepath.Join(m.WSDir(w.Slug), "api", "wip.txt"))

	for _, n := range []string{"api", "billing"} {
		dir := filepath.Join(m.WSDir(w.Slug), n)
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
	w, _ = m.Load("feat/x")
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
	c := &Context{Name: "org", Remote: "github:acme"}

	repos, err := m.Catalog(ctx, c, false)
	if err != nil || len(repos) != 3 {
		t.Fatalf("catalog: %v %+v", err, repos)
	}
	if _, err := m.Catalog(ctx, c, false); err != nil {
		t.Fatal(err)
	}
	if n := len(testutil.ReadLog(t, log)); n != 1 {
		t.Errorf("gh called %d times, want 1 (cached)", n)
	}
	m.Catalog(ctx, c, true)
	if n := len(testutil.ReadLog(t, log)); n != 2 {
		t.Errorf("refresh did not call gh")
	}
	if got := SearchCatalog(repos, "invoice"); len(got) != 1 || got[0].FullName != "acme/billing" {
		t.Errorf("search: %+v", got)
	}
	if got := SearchCatalog(repos, ""); len(got) != 2 {
		t.Errorf("archived not hidden: %+v", got)
	}
}

func TestAutoApproveClones(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	c, _ := m.Home.LoadContext("org")
	c.AutoApprove = []RuleSpec{{Mode: "write", Repos: []string{"acme/lib-*"}}, {Mode: "read", Repos: []string{"acme/*"}}}
	m.Home.SaveContext(c)
	w, err := m.New(ctx, NewOpts{Name: "f", Contexts: []string{"org"}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := m.SubmitRequest(ctx, w, "lib-auth", "write", "shared auth", "mcp")
	if err != nil || r.Status != ReqApproved || !r.Auto || !fileExists(filepath.Join(r.Path, "src.txt")) {
		t.Fatalf("write auto-approve: %+v %v", r, err)
	}
	r, _ = m.SubmitRequest(ctx, w, "billing", "read", "look", "mcp")
	if r.Status != ReqApproved || !strings.HasSuffix(r.Path, "_ref/billing") {
		t.Fatalf("read auto-approve: %+v", r)
	}
	r, _ = m.SubmitRequest(ctx, w, "api", "write", "change", "mcp")
	if r.Status != ReqPending {
		t.Fatalf("write on acme/* must wait for the user: %+v", r)
	}
	// Asking again for a repo that is already there answers immediately.
	r, _ = m.SubmitRequest(ctx, w, "lib-auth", "read", "again", "mcp")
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
	w, err := m.New(ctx, NewOpts{Name: "f", Contexts: []string{"org"}})
	if err != nil {
		t.Fatal(err)
	}
	r1, _ := m.SubmitRequest(ctx, w, "api", "write", "first", "mcp")
	r2, _ := m.SubmitRequest(ctx, w, "billing", "write", "second", "mcp")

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
	w, err := m.New(ctx, NewOpts{Name: "start", Repos: []string{src}})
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
	if err := m.SyncRepo(ctx, w, "empty"); err != nil {
		t.Errorf("sync of empty source: %v", err)
	}
	clone := filepath.Join(m.WSDir(w.Slug), "empty")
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

// sessEngine records sandbox commands and pretends session "main" exists.
type sessEngine struct {
	*fakeEngine
	mu    sync.Mutex
	calls []string
}

func (s *sessEngine) Output(_ context.Context, _ string, o ExecOpts, argv ...string) (string, error) {
	line := strings.Join(argv, " ")
	if o.Stdin != nil {
		b, _ := io.ReadAll(o.Stdin)
		line += " <stdin:" + strings.TrimSpace(string(b)) + ">"
	}
	s.mu.Lock()
	s.calls = append(s.calls, line)
	s.mu.Unlock()
	if strings.HasPrefix(line, "tmux has-session") && !strings.Contains(line, "=main") {
		return "", errors.New("no session")
	}
	if strings.Contains(line, "list-sessions") {
		return "main 2 1\nreview 1 0", nil
	}
	return "/usr/bin/tmux", nil
}
func (s *sessEngine) Exec(ctx context.Context, n string, o ExecOpts, argv ...string) error {
	_, err := s.Output(ctx, n, o, argv...)
	return err
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	se := &sessEngine{fakeEngine: fe}
	m.Engine = se
	w, err := m.New(ctx, NewOpts{Name: "s"})
	if err != nil {
		t.Fatal(err)
	}
	dir := m.WSDir(w.Slug)
	se.calls = nil
	m.Run(ctx, w, "main", []string{"claude", "--resume"}, RunOpts{Detach: true})
	m.Run(ctx, w, "new", []string{"codex"}, RunOpts{Detach: true, Dir: "api"})
	m.Attach(ctx, w, "main", "2")
	m.Terminate(ctx, w, "main")
	calls := strings.Join(se.calls, "\n")
	for _, s := range []string{
		"tmux new-window -t =main: -c " + dir + " -- claude --resume",
		"tmux new-session -d -s new -c " + dir + "/api -- codex",
		"tmux select-window -t =main:2",
		"tmux attach-session -t =main",
		"tmux kill-session -t =main",
	} {
		if !strings.Contains(calls, s) {
			t.Errorf("missing %q in\n%s", s, calls)
		}
	}
	if err := m.Run(ctx, w, "x", []string{"sh"}, RunOpts{Dir: "../../etc"}); err == nil {
		t.Error("--dir escaping the workspace accepted")
	}
	if err := m.Run(ctx, w, "bad name", []string{"sh"}, RunOpts{}); err == nil {
		t.Error("bad session name accepted")
	}
	if err := m.Terminate(ctx, w, "ghost"); err == nil {
		t.Error("terminate of missing session")
	}
	ss, _ := m.Sessions(ctx, w)
	if len(ss) != 2 || ss[0].Windows != 2 || !ss[0].Attached {
		t.Errorf("sessions: %+v", ss)
	}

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
	m.Run(ctx, w, "main", []string{"claude", "--resume"}, RunOpts{Detach: true})
	m.Run(ctx, w, "main", []string{"bash"}, RunOpts{Detach: true})
	var claudeCall, bashCall string
	for _, c := range se.calls {
		if strings.Contains(c, "-- claude") {
			claudeCall = c
		}
		if strings.Contains(c, "-- bash") {
			bashCall = c
		}
	}
	want := `sh -c IFS= read -r t; sub=$1; shift; exec tmux "$sub" -e "CLAUDE_CODE_OAUTH_TOKEN=$t" "$@" sh new-window -t =main: -c ` + dir + " -- claude --resume <stdin:" + tok + ">"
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
	w, _ := m.New(ctx, NewOpts{Name: "f", Contexts: []string{"org"}, Repos: []string{"api", "billing"}})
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

func TestAttachContext(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	w, err := m.New(ctx, NewOpts{Name: "late"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SubmitRequest(ctx, w, "billing", "write", "x", "mcp"); err == nil {
		t.Fatal("request resolved without a context")
	}
	if _, err := m.AttachContext(w, "nope"); err == nil {
		t.Error("missing context attached")
	}
	if _, err := m.AttachContext(w, "org"); err != nil {
		t.Fatal(err)
	}
	m.AttachContext(w, "org") // idempotent
	w, _ = m.Load("late")
	if len(w.Contexts) != 1 {
		t.Errorf("contexts: %v", w.Contexts)
	}
	r, err := m.SubmitRequest(ctx, w, "billing", "write", "x", "mcp")
	if err != nil || r.Status != ReqPending || r.Repo != "github.com/acme/billing" {
		t.Fatalf("after attach: %+v %v", r, err)
	}
	if err := m.DetachContext(w, "org"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SubmitRequest(ctx, w, "api", "write", "x", "mcp"); err == nil {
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

	w, err := m.New(ctx, NewOpts{Name: "loc", Contexts: []string{"org"}})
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
	r, err := m.SubmitRequest(ctx, w, "web", "write", "ui", "mcp")
	if err != nil || r.Status != ReqApproved || !fileExists(filepath.Join(r.Path, "README.md")) {
		t.Fatalf("web: %+v %v", r, err)
	}
	r, _ = m.SubmitRequest(ctx, w, "api", "write", "server", "mcp")
	if r.Status != ReqPending || r.Repo != explicit {
		t.Fatalf("api: %+v", r)
	}
	if err := m.Decide(ctx, r, "write"); err != nil || r.Status != ReqApproved {
		t.Fatalf("approve api: %+v %v", r, err)
	}

	// The agent's commit goes back into the user's local checkout.
	clone := filepath.Join(m.WSDir(w.Slug), "api")
	testutil.WriteFile(t, filepath.Join(clone, "x.go"), "package x\n")
	testutil.Git(t, clone, "add", ".")
	testutil.Git(t, clone, "commit", "-q", "-m", "local change")
	w, _ = m.Load("loc") // the approval added api; reload like the CLI does
	if res, err := m.Push(ctx, w, PushOpts{Only: []string{"api"}}); err != nil || len(res) != 1 || res[0].Err != nil {
		t.Fatalf("push: %v %+v", err, res)
	}
	if got := testutil.Git(t, explicit, "log", "-1", "--format=%s", "loc"); got != "local change" {
		t.Errorf("local repo branch: %q", got)
	}
}
