package jm

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

// fakeEngine runs "sandbox" commands directly on the host. Mounts keep the
// same path, so only the feed mount needs rewriting.
type fakeEngine struct {
	mu      sync.Mutex
	feed    map[string]string // sandbox -> host feed dir
	created []SandboxSpec
	removed []string
	loaded  []string
}

func (f *fakeEngine) Name() string { return "fake" }
func (f *fakeEngine) Create(_ context.Context, s SandboxSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, s)
	for _, m := range s.Mounts {
		if m.Target == FeedMount {
			if f.feed == nil {
				f.feed = map[string]string{}
			}
			f.feed[s.Name] = m.Host
		}
	}
	return nil
}
func (f *fakeEngine) Remove(_ context.Context, n string) error {
	f.removed = append(f.removed, n)
	return nil
}
func (f *fakeEngine) Stop(context.Context, string) error { return nil }
func (f *fakeEngine) List(context.Context) (map[string]string, error) {
	res := map[string]string{}
	for _, s := range f.created {
		res[s.Name] = StateRunning
	}
	return res, nil
}
func (f *fakeEngine) rewrite(name string, argv []string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		out[i] = strings.ReplaceAll(a, FeedMount, f.feed[name])
	}
	return out
}
func (f *fakeEngine) Output(ctx context.Context, name string, o ExecOpts, argv ...string) (string, error) {
	if argv[0] == "tmux" || strings.Contains(strings.Join(argv, " "), "tmux") {
		return "", nil
	}
	argv = f.rewrite(name, argv)
	return ExecRunner{}.Output(ctx, Cmd{Name: argv[0], Args: argv[1:], Dir: o.Dir})
}
func (f *fakeEngine) Exec(ctx context.Context, name string, o ExecOpts, argv ...string) error {
	_, err := f.Output(ctx, name, o, argv...)
	return err
}
func (f *fakeEngine) RegisterMCP(context.Context, string, string, string) error { return nil }
func (f *fakeEngine) LoadMCP(_ context.Context, server, sb string) error {
	f.loaded = append(f.loaded, server+"@"+sb)
	return nil
}
func (f *fakeEngine) SetSecret(context.Context, string, string) error { return nil }
func (f *fakeEngine) CheckIsolation(context.Context) error            { return nil }
func (f *fakeEngine) CommandLine(name string, o ExecOpts, argv ...string) []string {
	return f.rewrite(name, argv) // the fake "sandbox" is the host
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newTestManager(t *testing.T) (*Manager, *fakeEngine) {
	t.Helper()
	t.Setenv("JALALARM_HOME", "")
	testutil.NoLogins(t)
	h, err := ResolveHome(filepath.Join(t.TempDir(), "home"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeTree(h.Dir) }) // read-only _ref clones block t.TempDir cleanup
	fe := &fakeEngine{}
	return &Manager{Home: h, Engine: fe, R: ExecRunner{}}, fe
}

// featureOpts make a workspace and a feature in it.
type featureOpts struct {
	Name     string
	Contexts []string
	Repos    []string
	Ports    []int
}

// newFeature creates a workspace named after the feature, then the feature.
func newFeature(ctx context.Context, m *Manager, o featureOpts) (*Feature, error) {
	ws := badNameChars.ReplaceAllString(o.Name, "-")
	if _, err := m.LoadWorkspace(ws); err != nil {
		if _, err := m.NewWorkspace(ws, o.Contexts); err != nil {
			return nil, err
		}
	}
	return m.NewFeature(ctx, NewOpts{Name: o.Name, Workspace: ws, Repos: o.Repos, Ports: o.Ports})
}

func makeSourceRepo(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	os.MkdirAll(dir, 0o755)
	run(t, dir, "git", "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644)
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-q", "-m", "init")
	return dir
}

func TestResolveRef(t *testing.T) {
	ctxs := []*Context{{Name: "org", Servers: []Server{{Host: "github.com", Type: "github", Group: "acme"}}}}
	src := makeSourceRepo(t, "api")
	cases := []struct {
		ref, wantURL, wantName string
		opt                    RefOptions
		wantErr                bool
	}{
		{ref: "github:acme/api", wantURL: "git@github.com:acme/api.git", wantName: "api", opt: CLIRefs},
		{ref: "gitlab:acme/platform/web", wantURL: "git@gitlab.com:acme/platform/web.git", wantName: "web", opt: CLIRefs},
		{ref: "https://github.com/acme/api.git", wantURL: "https://github.com/acme/api.git", wantName: "api", opt: CLIRefs},
		{ref: "git@gitlab.com:acme/platform/web.git", wantURL: "git@gitlab.com:acme/platform/web.git", wantName: "web", opt: CLIRefs},
		{ref: "billing", wantURL: "git@github.com:acme/billing.git", wantName: "billing", opt: CLIRefs},
		{ref: "acme/billing", wantURL: "git@github.com:acme/billing.git", wantName: "billing", opt: AgentRefs},
		{ref: "billing", wantURL: "git@github.com:acme/billing.git", wantName: "billing", opt: AgentRefs},
		{ref: src, wantName: "api", opt: CLIRefs},
		{ref: src, opt: AgentRefs, wantErr: true},
		{ref: "https://evil.example/x.git", opt: AgentRefs, wantErr: true},
		{ref: "ext::sh -c touch% /tmp/pwned", opt: CLIRefs, wantErr: true},
		{ref: "other/billing", opt: AgentRefs, wantErr: true},
		{ref: "acme/../secret", opt: AgentRefs, wantErr: true},
		{ref: "file:///etc", opt: CLIRefs, wantErr: true},
		{ref: "-upload-pack=x", opt: CLIRefs, wantErr: true},
	}
	for _, c := range cases {
		s, err := ResolveRef(c.ref, ctxs, c.opt)
		if c.wantErr {
			if err == nil {
				t.Errorf("%q: want error, got %+v", c.ref, s)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.ref, err)
			continue
		}
		if c.wantURL != "" && s.URL != c.wantURL {
			t.Errorf("%q: url %q, want %q", c.ref, s.URL, c.wantURL)
		}
		if s.DefaultName() != c.wantName {
			t.Errorf("%q: name %q, want %q", c.ref, s.DefaultName(), c.wantName)
		}
	}
}

func TestRuleSpecYAML(t *testing.T) {
	var c Context
	err := yaml.Unmarshal([]byte(`
auto_approve:
  - acme/lib-*
  - mode: read
    repos: ["acme/*"]
`), &c)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.AutoApprove) != 2 {
		t.Fatalf("rules: %+v", c.AutoApprove)
	}
	w, r := c.AutoApprove[0], c.AutoApprove[1]
	if !w.Allows("acme/lib-auth", "write") || !w.Allows("acme/lib-auth", "read") || w.Allows("acme/api", "write") {
		t.Error("write rule")
	}
	if !r.Allows("acme/api", "read") || r.Allows("acme/api", "write") || r.Allows("other/x", "read") {
		t.Error("read rule")
	}
	if r.Allows("acme/a/b", "read") {
		t.Error("glob * must not cross /")
	}
}

func TestResolveHome(t *testing.T) {
	t.Setenv("JALALARM_HOME", "")
	proj := t.TempDir()
	h := &Home{Dir: filepath.Join(proj, HomeDirName)}
	if err := h.Init(); err != nil {
		t.Fatal(err)
	}
	// A feature's own .jalalarm/ (no home.yaml) must be skipped.
	wsDir := filepath.Join(h.Dir, "ws", "f", "api")
	os.MkdirAll(filepath.Join(h.Dir, "ws", "f", HomeDirName, "requests"), 0o755)
	os.MkdirAll(wsDir, 0o755)
	got, err := ResolveHome("", wsDir)
	if err != nil || got.Dir != h.Dir {
		t.Fatalf("walk up: %v %v", got, err)
	}
	t.Setenv("JALALARM_HOME", filepath.Join(proj, "env"))
	got, _ = ResolveHome("", wsDir)
	if got.Dir != filepath.Join(proj, "env") {
		t.Errorf("env: %s", got.Dir)
	}
	got, _ = ResolveHome(filepath.Join(proj, "flag"), wsDir)
	if got.Dir != filepath.Join(proj, "flag") {
		t.Errorf("flag: %s", got.Dir)
	}
}

func TestFeatureLifecycle(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	src := makeSourceRepo(t, "api")

	w, err := newFeature(ctx, m, featureOpts{Name: "feature/123", Repos: []string{src}, Ports: []int{3000}})
	if err != nil {
		t.Fatal(err)
	}
	if w.Slug != "feature-123" || !strings.HasPrefix(w.Sandbox, "jm-"+m.Home.Hash()+"-feature-123") {
		t.Errorf("names: %+v", w)
	}
	if len(w.Ports) != 1 || w.Ports[0].Host == 0 {
		t.Errorf("ports: %+v", w.Ports)
	}
	spec := fe.created[0]
	if spec.Mounts[0].Host != m.FeatureDir("feature-123") || spec.Mounts[0].ReadOnly || !spec.Mounts[1].ReadOnly {
		t.Errorf("mounts: %+v", spec.Mounts)
	}
	if _, err := newFeature(ctx, m, featureOpts{Name: "feature/123"}); err == nil {
		t.Error("duplicate feature accepted")
	}
	if _, err := newFeature(ctx, m, featureOpts{Name: "feature-123"}); err == nil {
		t.Error("slug clash accepted")
	}
	if _, err := newFeature(ctx, m, featureOpts{Name: "bad..name"}); err == nil {
		t.Error("invalid branch accepted")
	}

	clone := filepath.Join(m.FeatureDir(w.Slug), "api")
	if b := run(t, clone, "git", "rev-parse", "--abbrev-ref", "HEAD"); b != "feature/123" {
		t.Fatalf("branch %q", b)
	}
	docs, _ := os.ReadFile(filepath.Join(m.FeatureDir(w.Slug), "CLAUDE.md"))
	if !bytes.Contains(docs, []byte("`api/`")) {
		t.Errorf("CLAUDE.md:\n%s", docs)
	}

	// Agent works: uncommitted change blocks rm and push.
	os.WriteFile(filepath.Join(clone, "new.txt"), []byte("x"), 0o644)
	if err := m.RemoveFeature(ctx, "feature/123", false); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("rm with dirty repo: %v", err)
	}
	res, _ := m.Push(ctx, w, PushOpts{})
	if len(res) != 1 || res[0].Err == nil {
		t.Fatalf("push dirty: %+v", res)
	}

	run(t, clone, "git", "add", ".")
	run(t, clone, "git", "commit", "-q", "-m", "agent work")
	sts, _ := m.Status(ctx, w)
	if sts[0].Ahead != 1 || sts[0].Dirty != 0 || !sts[0].Unpushed {
		t.Fatalf("status: %+v", sts[0])
	}
	if err := m.RemoveFeature(ctx, "feature/123", false); err == nil || !strings.Contains(err.Error(), "not pushed") {
		t.Fatalf("rm with unpushed work: %v", err)
	}

	// Plant a hook that would run on the host if jm ran git inside the clone.
	marker := filepath.Join(t.TempDir(), "pwned")
	hook := filepath.Join(clone, ".git", "hooks", "pre-push")
	os.WriteFile(hook, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755)
	os.WriteFile(filepath.Join(clone, ".git", "hooks", "reference-transaction"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755)

	res, err = m.Push(ctx, w, PushOpts{})
	if err != nil || res[0].Err != nil {
		t.Fatalf("push: %v %+v", err, res)
	}
	if fileExists(marker) {
		t.Fatal("a hook from the feature clone ran on the host")
	}
	if got := run(t, src, "git", "log", "-1", "--format=%s", "feature/123"); got != "agent work" {
		t.Fatalf("source branch: %q", got)
	}
	res, _ = m.Push(ctx, w, PushOpts{})
	if res[0].Note != "already pushed" {
		t.Errorf("second push: %+v", res[0])
	}

	// Sync: new upstream commit shows up in origin/main inside the clone.
	os.WriteFile(filepath.Join(src, "up.txt"), []byte("u"), 0o644)
	run(t, src, "git", "checkout", "-q", "main")
	run(t, src, "git", "add", ".")
	run(t, src, "git", "commit", "-q", "-m", "upstream")
	if err := m.SyncRepo(ctx, w, "api"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, clone, "git", "log", "-1", "--format=%s", "origin/main"); got != "upstream" {
		t.Errorf("origin/main after sync: %q", got)
	}

	// Read-only reference.
	src2 := makeSourceRepo(t, "schemas")
	e, err := m.AddRepo(ctx, w, src2, AddOpts{Mode: "read", Refs: CLIRefs})
	if err != nil {
		t.Fatal(err)
	}
	refDir := filepath.Join(m.FeatureDir(w.Slug), e.Rel())
	if err := os.WriteFile(filepath.Join(refDir, "README.md"), []byte("x"), 0o644); err == nil {
		t.Error("reference clone is writable")
	}
	if err := m.RemoveRepo(ctx, w, "schemas", false); err != nil {
		t.Fatal(err)
	}
	if fileExists(refDir) {
		t.Error("reference not removed")
	}

	if err := m.RemoveFeature(ctx, "feature/123", false); err != nil {
		t.Fatalf("rm after push: %v", err)
	}
	if fileExists(m.FeatureDir(w.Slug)) || len(fe.removed) != 1 {
		t.Error("feature not removed")
	}
}

func TestRequests(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	if err := m.Home.SaveContext(&Context{Name: "org", Servers: []Server{{Host: "github.com", Type: "github", Group: "acme"}}, AutoApprove: []RuleSpec{{Mode: "read", Repos: []string{"acme/docs-*"}}}}); err != nil {
		t.Fatal(err)
	}
	w, err := newFeature(ctx, m, featureOpts{Name: "f1", Contexts: []string{"org"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SubmitRequest(ctx, w, "https://evil.example/x.git", "write", "x", "mcp"); err == nil {
		t.Error("URL accepted from agent")
	}
	r, err := m.SubmitRequest(ctx, w, "billing", "write", "need\x1b[31m schema\n", "mcp")
	if err != nil || r.Status != ReqPending || r.Repo != "github.com/acme/billing" {
		t.Fatalf("submit: %+v %v", r, err)
	}
	if strings.ContainsAny(r.Reason, "\x1b\n") {
		t.Errorf("reason not sanitized: %q", r.Reason)
	}
	r2, _ := m.SubmitRequest(ctx, w, "acme/billing", "write", "again", "mcp")
	if r2.ID != r.ID {
		t.Error("duplicate pending request")
	}
	ws, _ := m.LoadWorkspace(w.Workspace)
	ctxs, _ := m.Contexts(w)
	src, _ := ResolveRef("docs-api", ctxs, AgentRefs)
	if !m.autoApproved(ws, ctxs, src, "read") || m.autoApproved(ws, ctxs, src, "write") {
		t.Error("auto-approve rules")
	}
	if err := m.Decide(ctx, r, ""); err != nil || r.Status != ReqDenied {
		t.Fatalf("deny: %v %+v", err, r)
	}
	if got, _ := m.GetRequest(w.Slug, r.ID); got.Status != ReqDenied {
		t.Error("deny not saved")
	}

	// File-based request, plus a symlink that must be ignored.
	reqDir := filepath.Join(m.FeatureDir(w.Slug), HomeDirName, "requests")
	os.WriteFile(filepath.Join(reqDir, "payments.yaml"), []byte("repo: payments\nmode: read\nreason: look at API\n"), 0o644)
	secret := filepath.Join(t.TempDir(), "secret.yaml")
	os.WriteFile(secret, []byte("repo: leaked\n"), 0o600)
	os.Symlink(secret, filepath.Join(reqDir, "evil.yaml"))
	got := m.ImportFileRequests(ctx, w)
	if len(got) != 1 || got[0].Repo != "github.com/acme/payments" || got[0].Via != "file" {
		t.Fatalf("import: %+v", got)
	}
	if !fileExists(secret) {
		t.Error("symlink target touched")
	}
}

type headerRT struct {
	h  http.Header
	rt http.RoundTripper
}

func (h headerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.h {
		r.Header[k] = v
	}
	return h.rt.RoundTrip(r)
}

func TestMCPServer(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	m.Home.SaveContext(&Context{Name: "org", Servers: []Server{{Host: "github.com", Type: "github", Group: "acme"}}})
	w, err := newFeature(ctx, m, featureOpts{Name: "f1", Contexts: []string{"org"}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(m.mcpHandler("secret-token"))
	defer ts.Close()

	resp, _ := http.Post(ts.URL, "application/json", strings.NewReader("{}"))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("POST", ts.URL, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer secret-token")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("no sandbox header: %d", resp.StatusCode)
	}

	hc := &http.Client{Transport: headerRT{h: http.Header{
		"Authorization":      {"Bearer secret-token"},
		"X-Sbx-Sandbox-Name": {w.Sandbox},
	}, rt: http.DefaultTransport}}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL, HTTPClient: hc}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	if strings.Join(names, ",") != "feature_info,list_repos,request_repo,request_status,sync_repo" {
		t.Errorf("tools: %v", names)
	}
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "feature_info", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("feature_info: %v %+v", err, res)
	}
	if txt := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(txt, `"workspace":"f1"`) || !strings.Contains(txt, `"feature":"f1"`) {
		t.Errorf("feature_info: %s", txt)
	}
	res, err = sess.CallTool(ctx, &mcp.CallToolParams{Name: "request_repo", Arguments: map[string]any{"repo": "/etc", "reason": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if txt := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(txt, `"status":"failed"`) {
		t.Errorf("path request: %s", txt)
	}
}
