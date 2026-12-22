package jm

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

// rpcPair connects an RPCClient to a Service over in-memory pipes, as
// `jm api` over ssh does.
func rpcPair(t *testing.T, svc *Service) *RPCClient {
	t.Helper()
	cr, sw := io.Pipe() // server -> client
	sr, cw := io.Pipe() // client -> server
	ctx, cancel := context.WithCancel(context.Background())
	go ServeRPC(ctx, svc, sr, sw)
	t.Cleanup(func() { cancel(); cw.Close(); sw.Close() })
	return NewRPCClient(cr, cw)
}

func TestServiceOverRPC(t *testing.T) {
	ctx := context.Background()
	m, _, _ := remoteSetup(t)
	svc := NewService(m)
	c := rpcPair(t, svc)
	call := func(method string, params, result any) {
		t.Helper()
		if err := c.Call(ctx, method, params, result); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}

	var v string
	call("Version", Empty{}, &v)
	if v != Version {
		t.Errorf("version %q", v)
	}

	// Context: create, refuse a second create, update.
	local := testutil.NewRepo(t, filepath.Join(t.TempDir(), "web"), false)
	call("SaveContext", SaveContextParams{Create: true, Context: &Context{Name: "loc", Local: []string{local}}}, nil)
	if err := c.Call(ctx, "SaveContext", SaveContextParams{Create: true, Context: &Context{Name: "loc"}}, nil); err == nil {
		t.Error("second create accepted")
	}

	var name string
	call("CreateWorkspace", CreateWorkspaceParams{Name: "gui", Contexts: []string{"org"}}, &name)
	if err := c.Call(ctx, "CreateFeature", CreateFeatureParams{WS: "gui", Name: "gui/1", Repos: []string{"api"}}, nil); err == nil ||
		!strings.Contains(err.Error(), "did you mean github.com/acme/api?") {
		t.Errorf("short repo name: %v", err)
	}
	call("CreateFeature", CreateFeatureParams{WS: "gui", Name: "gui/1", Repos: []string{"github.com/acme/api"}}, &name)
	call("Link", LinkParams{WS: "gui", Context: "loc"}, nil)
	call("AddRepo", AddRepoParams{Feature: "gui/1", Ref: local}, &name)
	if name != "web" {
		t.Errorf("added %q", name)
	}

	var snap Snapshot
	call("Snapshot", Empty{}, &snap)
	if len(snap.Workspaces) != 1 || len(snap.Workspaces[0].Features) != 1 || len(snap.Contexts) != 2 {
		t.Fatalf("snapshot: %+v", snap)
	}
	ws := snap.Workspaces[0]
	if ws.Name != "gui" || strings.Join(ws.Contexts, ",") != "org,loc" {
		t.Errorf("workspace view: %+v", ws)
	}
	ft := ws.Features[0]
	if ft.Name != "gui/1" || ft.Workspace != "gui" || ft.State != StateRunning || len(ft.Repos) != 2 || ft.Repos[1].Source != local {
		t.Errorf("feature view: %+v", ft)
	}
	var fetched []string
	call("Fetch", FetchParams{Feature: "gui/1"}, &fetched)
	if strings.Join(fetched, ",") != "github.com/acme/api,"+local {
		t.Errorf("fetch: %+v", fetched)
	}
	if snap.Contexts[0].Name != "loc" || snap.Contexts[0].Items[0] != (ContextItem{"local", snap.Contexts[0].Settings.Local[0]}) {
		t.Errorf("context view: %+v", snap.Contexts[0])
	}
	// Only warnings are kept, one that repeats once.
	before := len(snap.Warnings)
	m.logf("fetching x ...")
	m.logf("warning: remove sandbox: busy")
	m.logf("warning: remove sandbox: busy")
	call("Snapshot", Empty{}, &snap)
	if n := len(snap.Warnings); n != before+1 || snap.Warnings[n-1].Text != "remove sandbox: busy" {
		t.Errorf("warnings: %+v", snap.Warnings)
	}

	// Git work inside the "sandbox" (the fake engine runs on the host).
	clone := filepath.Join(m.FeatureDir(Slug("gui/1")), "api")
	testutil.WriteFile(t, filepath.Join(clone, "new.txt"), "hello\n")
	var sts []RepoStatusView
	call("RepoStatus", FeatureParams{Feature: "gui/1"}, &sts)
	if len(sts) != 2 || sts[0].Name != "api" || sts[0].Uncommitted != 1 || sts[0].Branch != "gui/1" {
		t.Errorf("status: %+v", sts)
	}
	var diff string
	call("Diff", FeatureParams{Feature: "gui/1"}, &diff)
	if !strings.Contains(diff, "b/api/new.txt") || !strings.Contains(diff, "+hello") || strings.Contains(diff, "\x1b[") {
		t.Errorf("diff:\n%s", diff)
	}
	var pushed []PushResultView
	if err := c.Call(ctx, "Push", PushParams{Feature: "gui/1"}, &pushed); err != nil {
		t.Fatal(err)
	}
	if len(pushed) != 2 || pushed[0].Error != "" || pushed[0].Note != "no new commits" {
		t.Errorf("push of a dirty repo: %+v", pushed)
	}

	// A pending request answered through Decide.
	w, _ := m.LoadFeature("gui/1")
	r, err := m.SubmitRequest(ctx, w, "billing", "write", "needs it")
	if err != nil || r.Status != ReqPending {
		t.Fatalf("submit: %+v %v", r, err)
	}
	call("Snapshot", Empty{}, &snap)
	if len(snap.Requests) != 1 || snap.Workspaces[0].Features[0].Pending != 1 {
		t.Fatalf("pending: %+v", snap.Requests)
	}
	var decided Request
	call("Decide", DecideParams{Slug: r.Slug, ID: r.ID, Mode: "read"}, &decided)
	if decided.Status != ReqApproved || decided.Mode != "read" {
		t.Errorf("decided: %+v", decided)
	}
	if err := c.Call(ctx, "Decide", DecideParams{Slug: r.Slug, ID: r.ID, Mode: "write"}, nil); err == nil {
		t.Error("decided twice")
	}

	// Errors come back as errors.
	for method, params := range map[string]any{
		"NoSuchCall":    Empty{},
		"RepoStatus":    FeatureParams{},
		"DeleteFeature": DeleteFeatureParams{Name: "gui/1"}, // unsaved work
		"DeleteContext": NameParams{Name: "org"},            // linked
		"AttachCommand": SessionParams{Feature: "gui/1", Session: "bad name"},
	} {
		if err := c.Call(ctx, method, params, nil); err == nil {
			t.Errorf("%s: no error", method)
		}
	}
	var raw json.RawMessage
	call("Snapshot", Empty{}, &raw)
	if !strings.Contains(string(raw), `"claude_token":false`) {
		t.Errorf("raw snapshot: %.200s", raw)
	}
	call("DeleteFeature", DeleteFeatureParams{Name: "gui/1", Force: true}, nil)
	call("DeleteWorkspace", NameParams{Name: "gui"}, nil)
	call("DeleteContext", NameParams{Name: "loc"}, nil)
}

func TestServiceSessions(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	se := &sessEngine{fakeEngine: fe}
	m.Engine = se
	svc := NewService(m)
	if _, err := newFeature(ctx, m, featureOpts{Name: "s"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Run(ctx, RunParams{Feature: "s", Session: "main", Argv: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Run(ctx, RunParams{Feature: "s", Session: "main", Argv: []string{"bash"}}); err != nil {
		t.Fatal(err)
	}
	snap, err := svc.Snapshot(ctx, Empty{})
	if err != nil {
		t.Fatal(err)
	}
	ss := snap.Workspaces[0].Features[0].Sessions
	if len(ss) != 1 || ss[0].Name != "main" || len(ss[0].Wins) != 2 || ss[0].Wins[0].Name != "bash" {
		t.Fatalf("sessions: %+v", ss)
	}
	argv, err := svc.AttachCommand(ctx, SessionParams{Feature: "s", Session: "main", Window: "2"})
	if err != nil || strings.Join(argv, " ") != "tmux attach-session -t =main" {
		t.Errorf("attach command: %v %v", argv, err)
	}
	if !strings.Contains(strings.Join(se.calls, "\n"), "tmux select-window -t =main:2") {
		t.Error("window not selected")
	}
	se.exit("main", "claude")
	se.exit("main", "bash")
	if _, err := svc.AttachCommand(ctx, SessionParams{Feature: "s", Session: "main"}); err == nil {
		t.Error("attach to an exited session")
	}
	if _, err := svc.Resume(ctx, SessionParams{Feature: "s", Session: "main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteSession(ctx, SessionParams{Feature: "s", Session: "main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SelectWindow(ctx, SessionParams{Feature: "s", Session: "main", Window: "x"}); err == nil {
		t.Error("bad window accepted")
	}
}

func TestServiceCloseWindow(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	se := &sessEngine{fakeEngine: fe}
	m.Engine = se
	svc := NewService(m)
	if _, err := newFeature(ctx, m, featureOpts{Name: "s"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"bash", "claude", "codex"} {
		if _, err := svc.Run(ctx, RunParams{Feature: "s", Session: "main", Argv: []string{c}}); err != nil {
			t.Fatal(err)
		}
	}
	closeWin := func(name string, index int) error {
		_, err := svc.CloseWindow(ctx, CloseWindowParams{Feature: "s", Session: "main", Name: name, Index: index})
		return err
	}
	windows := func() string {
		snap, err := svc.Snapshot(ctx, Empty{})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, s := range snap.Workspaces[0].Features[0].Sessions {
			for _, w := range s.Wins {
				out = append(out, w.Name)
			}
		}
		return strings.Join(out, " ")
	}
	if err := closeWin("nope", 1); err == nil {
		t.Error("closed a window that does not exist")
	}
	// A running window is stopped and does not come back as exited.
	if err := closeWin("bash", 1); err != nil || windows() != "claude codex" {
		t.Fatalf("close bash: %v, left %q", err, windows())
	}
	// A stale number still closes the window with that name.
	if err := closeWin("codex", 3); err != nil || windows() != "claude" {
		t.Fatalf("close codex: %v, left %q", err, windows())
	}
	// An exited window is forgotten; it was the last, so the session goes too.
	se.exit("main", "claude")
	if err := closeWin("claude", 0); err != nil {
		t.Fatal(err)
	}
	if snap, _ := svc.Snapshot(ctx, Empty{}); len(snap.Workspaces[0].Features[0].Sessions) != 0 {
		t.Errorf("session left: %+v", snap.Workspaces[0].Features[0].Sessions)
	}
}

func TestServiceMCP(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	svc := NewService(m)
	st, err := svc.StartMCP(ctx, MCPParams{Port: 0})
	if err != nil || !st.Running || st.Owner != "this app" || st.Port == 0 {
		t.Fatalf("start: %+v %v", st, err)
	}
	// A second app on the same home sees who serves it.
	other := NewService(&Manager{Home: m.Home, Engine: m.Engine, R: m.R})
	if st := other.mcpStatus(); !st.Running || !strings.HasPrefix(st.Owner, "jm mcp (pid ") {
		t.Errorf("other: %+v", st)
	}
	st2, _ := other.StartMCP(ctx, MCPParams{})
	if st2.Owner == "this app" || st2.Error == "" {
		t.Errorf("second server started: %+v", st2)
	}
	svc.Close()
	time.Sleep(100 * time.Millisecond)
	if st := svc.mcpStatus(); st.Running {
		t.Errorf("after stop: %+v", st)
	}
}

func TestHosts(t *testing.T) {
	m, _ := newTestManager(t)
	h := m.Home
	if hs, err := h.Hosts(); err != nil || len(hs) != 0 {
		t.Fatalf("empty: %v %v", hs, err)
	}
	if err := h.SaveHost(&Host{Name: "box", SSH: "me@box.example", Home: "/srv/jm home"}); err != nil {
		t.Fatal(err)
	}
	if err := h.SaveHost(&Host{Name: "a", SSH: "alias"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*Host{{Name: "x", SSH: "-oProxyCommand=evil"}, {Name: "x", SSH: "a b"}, {Name: "x y", SSH: "a"}, {Name: "x", SSH: "a;b"}} {
		if err := h.SaveHost(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	hs, _ := h.Hosts()
	if len(hs) != 2 || hs[0].Name != "a" || hs[1].SSH != "me@box.example" {
		t.Errorf("hosts: %+v", hs)
	}
	box, err := h.LookupHost("box")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JM_SSH", "")
	argv := box.SSHCommand([]string{"get", "ws", "it's"}, false)
	if argv[1] != "-o" || argv[2] != "BatchMode=yes" || argv[3] != "--" || argv[4] != "me@box.example" {
		t.Errorf("ssh argv: %q", argv)
	}
	want := `exec "${SHELL:-sh}" -lc 'jm --home '\''/srv/jm home'\'' get ws '\''it'\''\'\'''\''s'\'''`
	if argv[5] != want {
		t.Errorf("remote command:\n got %s\nwant %s", argv[5], want)
	}
	if tty := box.SSHCommand([]string{"attach"}, true); tty[1] != "-t" {
		t.Errorf("tty argv: %q", tty)
	}
	if err := h.RemoveHost("box"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.LookupHost("box"); err == nil {
		t.Error("removed host found")
	}
	if err := h.RemoveHost("box"); err == nil {
		t.Error("removed twice")
	}
	if fi, _ := os.Stat(h.Path("hosts.yaml")); fi.Mode().Perm() != 0o600 {
		t.Errorf("hosts.yaml mode %v", fi.Mode().Perm())
	}
}
