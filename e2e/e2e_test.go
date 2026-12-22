//go:build e2e

// Package e2e runs the whole jm chain against real Docker Sandboxes:
// context → workspace → feature → sessions → agent requests over MCP (approved in jm mcp)
// → file requests (auto-approved) → commits in the sandbox → status/diff
// → push with PRs → fetch → terminate → rm.
//
// A local git server stands in for github.com/acme and a fake gh records
// PR calls, so nothing leaves the machine. Requires `sbx login` and
// `sbx settings set ssh.agentForwardingEnabled false`.
//
//	go test -tags e2e -v -timeout 20m ./e2e
package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jalalarm/jalalarm/internal/testutil"
	"github.com/jalalarm/jalalarm/pkg/jm"
	"gopkg.in/yaml.v3"
)

var jmBin string

func TestMain(m *testing.M) {
	if out, err := exec.Command("sbx", "ls").CombinedOutput(); err != nil {
		fmt.Printf("SKIP e2e: sbx is not usable (%v): %s\n", err, out)
		os.Exit(0)
	}
	dir, err := os.MkdirTemp("", "jm-e2e-bin-")
	if err != nil {
		panic(err)
	}
	jmBin = filepath.Join(dir, "jm")
	if out, err := exec.Command("go", "build", "-o", jmBin, "../cmd/jm").CombinedOutput(); err != nil {
		fmt.Printf("build jm: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type env struct {
	t     *testing.T
	home  string
	vars  []string
	gs    *testutil.GitServer
	ghLog string
}

func (e *env) cmd(args ...string) *exec.Cmd {
	c := exec.Command(jmBin, args...)
	c.Env = append(os.Environ(), e.vars...)
	return c
}

// jm runs a jm command and fails the test on error.
func (e *env) jm(args ...string) string {
	e.t.Helper()
	out, err := e.cmd(args...).CombinedOutput()
	if err != nil {
		e.t.Fatalf("jm %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// jmFail runs a jm command that must fail.
func (e *env) jmFail(args ...string) string {
	e.t.Helper()
	out, err := e.cmd(args...).CombinedOutput()
	if err == nil {
		e.t.Fatalf("jm %s: want failure, got:\n%s", strings.Join(args, " "), out)
	}
	return string(out)
}

// inside runs a shell script in the sandbox.
func inside(t *testing.T, sandbox, script string, args ...string) string {
	t.Helper()
	out, err := exec.Command("sbx", append([]string{"exec", sandbox, "sh", "-c", script, "sh"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("in sandbox: %v\nscript: %s\n%s", err, script, out)
	}
	return strings.TrimSpace(string(out))
}

func mustContain(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Fatalf("%s: missing %q in:\n%s", what, w, got)
		}
	}
}

// mustRow checks that a table has a row starting with these cells.
func mustRow(t *testing.T, table string, cells ...string) {
	t.Helper()
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) >= len(cells) && strings.Join(f[:len(cells)], " ") == strings.Join(cells, " ") {
			return
		}
	}
	t.Fatalf("no row %v in:\n%s", cells, table)
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// mcpClient calls one jm tool from inside the sandbox through sbx's MCP
// gateway, exactly like an agent would.
const mcpClient = `set -e
U="$MCP_GATEWAY_URL"
AUTH="Authorization: Bearer $(printenv "$MCP_SENTINEL_TOKEN_NAME" || true)"
post() { curl -sS -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H "$AUTH" "$@"; }
SID=$(post -D - -o /dev/null "$U" -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"e2e","version":"1"}}}' | tr -d '\r' | awk -F': ' 'tolower($1)=="mcp-session-id"{print $2}')
call() { post -H "Mcp-Session-Id: $SID" -H "MCP-Protocol-Version: 2025-06-18" "$U" -d "$1"; }
call '{"jsonrpc":"2.0","method":"notifications/initialized"}' >/dev/null
call "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/call\",\"params\":{\"name\":\"$1\",\"arguments\":$2}}"
`

//go:embed fake_api.py
var fakeAPI string

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestFullChain(t *testing.T) {
	base := os.Getenv("JM_E2E_TMP") // a folder sbx can mount; default the OS temp dir
	root, err := os.MkdirTemp(base, "jm-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	root, _ = filepath.EvalSymlinks(root)
	t.Cleanup(func() { exec.Command("chmod", "-R", "u+w", root).Run(); os.RemoveAll(root) })

	gs := testutil.NewGitServer(t)
	apiWork := gs.AddRepo(t, "acme/api")
	gs.AddRepo(t, "acme/billing")
	gs.AddRepo(t, "acme/docs-site")
	ghBin, ghLog := testutil.FakeGH(t, `[{"nameWithOwner":"acme/api","description":"API"},{"nameWithOwner":"acme/billing","description":"Invoices and billing"},{"nameWithOwner":"acme/docs-site"}]`)

	home := filepath.Join(root, "home")
	e := &env{t: t, home: home, gs: gs, ghLog: ghLog,
		vars: append(gs.Env(), "JALALARM_HOME="+home, "PATH="+ghBin+string(os.PathListSeparator)+os.Getenv("PATH"))}
	docs := filepath.Join(root, "docs")
	testutil.WriteFile(t, filepath.Join(docs, "STYLE.md"), "Use tabs.\n")
	handbook := filepath.Join(root, "handbook")
	testutil.WriteFile(t, filepath.Join(handbook, "TEAM.md"), "Ask in #dev.\n")

	// --- context, workspace and feature
	e.jm("create", "ctx", "org", "--docs", docs, "--docs", handbook, "--server", "github.com/acme")
	// The rule is written by hand: the CLI has no flag for it for now.
	ctxFile, err := os.OpenFile(filepath.Join(home, "contexts", "org.yaml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctxFile.WriteString("auto_approve:\n  - mode: read\n    repos: [acme/docs-*]\n")
	ctxFile.Close()
	buf := make([]byte, 3)
	rand.Read(buf)
	ft := "e2e/" + hex.EncodeToString(buf)
	slug := jm.Slug(ft)
	e.jm("create", "ws", "shop", "-c", "org")
	mustContain(t, "short repo name", e.jmFail("create", "feature", ft, "-w", "shop", "-r", "api"), "did you mean github.com/acme/api?")
	out := e.jm("create", "feature", ft, "-w", "shop", "-r", "github.com/acme/api")
	mustContain(t, "create feature", out, "created")

	var meta jm.Feature
	b, err := os.ReadFile(filepath.Join(home, "ws-meta", slug+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	yaml.Unmarshal(b, &meta)
	sb := meta.Sandbox
	wsDir := filepath.Join(home, "ws", slug)
	mcpName := "jm-" + (&jm.Home{Dir: home}).Hash()

	var mcpCmd *exec.Cmd
	t.Cleanup(func() {
		if mcpCmd != nil && mcpCmd.Process != nil {
			mcpCmd.Process.Kill()
			mcpCmd.Wait()
		}
		e.cmd("delete", "feature", ft, "--force").Run()
		// If jm could not delete it (e.g. the test broke the feature), the
		// sandbox must still go.
		exec.Command("sbx", "--no-input", "rm", "--force", sb).Run()
		exec.Command("sbx", "--no-input", "mcp", "rm", "--force", mcpName).Run()
		exec.Command("sbx", "--no-input", "secret", "rm", "--force", "mcp:"+mcpName+":token:endpoint").Run()
		exec.Command("sbx", "--no-input", "secret", "rm", "--force", "mcp:"+mcpName+":token").Run()
	})

	// --- the sandbox sees exactly what it should
	got := inside(t, sb, `cd "$1" && cat CLAUDE.md | grep -c api/ && git -C api symbolic-ref --short HEAD && cat /ctx/org/docs/STYLE.md /ctx/org/handbook/TEAM.md &&
(touch /ctx/org/docs/x 2>/dev/null && echo docs-writable || echo docs-ro) &&
(touch /jm/feed/x 2>/dev/null && echo feed-writable || echo feed-ro) &&
(ssh-add -l >/dev/null 2>&1 && echo ssh-agent-available || echo no-ssh-agent)`, wsDir)
	mustContain(t, "sandbox view", got, ft, "Use tabs.", "Ask in #dev.", "docs-ro", "feed-ro", "no-ssh-agent")

	// --- sessions: two processes in one session
	e.jm("run", "agent", "-f", ft, "-d", "--", "sleep", "600")
	e.jm("run", "agent", "-f", ft, "-d", "--", "sleep", "601")
	mustRow(t, e.jm("get", "ws"), "shop", "org", "1")
	mustRow(t, e.jm("get", "feature"), ft, "shop", "running", "1", "1/1")
	mustContain(t, "typo", e.jmFail("run", "typo", "-f", ft, "--", "caude"), "caude: command not found in the sandbox")
	mustContain(t, "quick exit", e.jmFail("run", "quick", "-f", ft, "--", "false"), "false exited right away")
	mustRow(t, e.jm("get", "session"), ft, "agent", "2/2", "running", "no") // no -f: all features
	desc := e.jm("describe", "feature", ft)
	mustContain(t, "describe feature", desc, "Folder:", "Repos:", "Sessions:")
	mustRow(t, desc, "agent", "2/2", "running")
	mustRow(t, desc, "github.com/acme/api", "write", "api")

	// --- jm mcp with answers from a pipe
	mcpOut := &syncBuf{}
	mcpCmd = e.cmd("mcp", "--port", fmt.Sprint(freePort(t)), "--answers-from-stdin")
	mcpCmd.Stdout, mcpCmd.Stderr = mcpOut, mcpOut
	answers, _ := mcpCmd.StdinPipe()
	if err := mcpCmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 60*time.Second, "jm mcp to serve", func() bool { return strings.Contains(mcpOut.String(), "serving") })

	exec.Command("sbx", "cp", writeTemp(t, mcpClient), sb+":/tmp/mcp.sh").Run()

	// list_repos through the gateway (catalog from the fake gh)
	got = inside(t, sb, `sh /tmp/mcp.sh list_repos '{"query":"bill"}'`)
	mustContain(t, "list_repos", got, "acme/billing")

	// jm-task, the shell command for the tasks of a feature, through the gateway
	e.jm("create", "project", "board", "-w", "shop")
	e.jm("create", "swimlane", "Login", "--project", "board", "--description", "Use OIDC.")
	e.jm("create", "task", "Endpoint", "--swimlane", "1")
	e.jm("run", "tasked", "-f", ft, "-d", "--task", "1", "--", "claude")
	mustContain(t, "jm-task show", inside(t, sb, jm.TaskCLI+" show"), "Task 1 of project board: Endpoint", "Use OIDC.")
	inside(t, sb, jm.TaskCLI+" move 1 implement")
	inside(t, sb, jm.TaskCLI+` ask 1 'Which "key"?'`)
	mustContain(t, "waiting task", e.jm("describe", "task", "1"), "implement", `Which "key"?`, "jm attach tasked")
	inside(t, sb, jm.TaskCLI+" resume 1")
	mustContain(t, "answered task", e.jm("get", "task", "--waiting"), "No tasks")
	e.jm("delete", "session", "tasked", "-f", ft)

	// claude's own hooks mark the task when it stops; a fake API answers it
	if out, err := exec.Command("sbx", "cp", writeTemp(t, fakeAPI), sb+":/tmp/fake_api.py").CombinedOutput(); err != nil {
		t.Fatalf("copy the fake API: %v\n%s", err, out)
	}
	inside(t, sb, "tmux new-session -d -s api python3 /tmp/fake_api.py; sleep 1; curl -sS --noproxy '*' http://127.0.0.1:8099/")
	e.jm("run", "hooked", "-f", ft, "-d", "--task", "1", "--", "claude", "-p")
	waitFor(t, 40*time.Second, "claude's stop hook to mark the task", func() bool { return strings.Contains(e.jm("get", "task", "--waiting"), "hooked") })
	waitFor(t, 20*time.Second, "claude to end", func() bool {
		return !strings.Contains(inside(t, sb, "tmux list-sessions -F '#{session_name}'"), "hooked")
	})
	inside(t, sb, "tmux kill-session -t api")
	e.jm("delete", "session", "hooked", "-f", ft)
	e.jm("delete", "project", "board")

	// request_repo blocks until the user answers in jm mcp
	type result struct {
		out string
		err error
	}
	resc := make(chan result, 1)
	go func() {
		o, err := exec.Command("sbx", "exec", sb, "sh", "/tmp/mcp.sh", "request_repo",
			`{"repo":"billing","reason":"need invoice schema","mode":"write"}`).CombinedOutput()
		resc <- result{string(o), err}
	}()
	waitFor(t, 40*time.Second, "approval prompt", func() bool {
		s := mcpOut.String()
		return strings.Contains(s, "need invoice schema") && strings.Contains(s, "[y]es")
	})
	io.WriteString(answers, "y\n")
	r := <-resc
	if r.err != nil {
		t.Fatalf("request_repo: %v\n%s", r.err, r.out)
	}
	mustContain(t, "request_repo", r.out, `"status":"approved"`, filepath.Join(wsDir, "billing"))
	inside(t, sb, `test -f "$1/billing/src.txt"`, wsDir)

	// agents cannot request URLs or paths
	got = inside(t, sb, `sh /tmp/mcp.sh request_repo '{"repo":"https://evil.example/x.git","reason":"x"}'`)
	mustContain(t, "URL request", got, `"status":"failed"`)

	// --- private packages: downloaded on the host once the user allows it
	glab := "#!/bin/sh\ncase \"$*\" in\n*'--method GET groups?'*) echo '[{\"full_path\":\"team\"}]' ;;\n*'groups/team/packages?'*'package_name=tool'*) echo '[{\"id\":3,\"name\":\"tool\",\"version\":\"1\",\"package_type\":\"generic\",\"project_id\":7,\"project_path\":\"team/tool\"}]' ;;\n*'projects/7/packages/3/package_files'*) echo '[{\"file_name\":\"tool.bin\",\"size\":13}]' ;;\n*'api --hostname gl.company.test projects?'*) echo '[]' ;;\n*'--method GET projects/7/packages/generic/tool/1/tool.bin') printf 'private-tool\\001' ;;\n*) echo 'glab: 404 Not found' >&2; exit 1 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(ghBin, "glab"), []byte(glab), 0o755); err != nil {
		t.Fatal(err)
	}
	e.jm("set", "ctx", "org", "--server", "gl.company.test", "--type", "gitlab")
	got = inside(t, sb, `sh /tmp/mcp.sh search_packages '{"packages":[{"name":"tool"}]}'`)
	mustContain(t, "search_packages", got, "https://gl.company.test/api/v4/projects/7/packages/generic/tool/1/tool.bin")
	go func() {
		o, err := exec.Command("sbx", "exec", sb, "sh", "/tmp/mcp.sh", "download",
			`{"urls":["https://gl.company.test/api/v4/projects/7/packages/generic/tool/1/tool.bin","https://gl.company.test/api/v4/user"],"reason":"tests need the tool"}`).CombinedOutput()
		resc <- result{string(o), err}
	}()
	waitFor(t, 40*time.Second, "packages prompt", func() bool {
		return strings.Contains(mcpOut.String(), "download packages from gl.company.test (tool.bin)")
	})
	io.WriteString(answers, "y\n")
	r = <-resc
	mustContain(t, "download", r.out, `"status":"downloaded"`, "/jm/feed/downloads/", "not a package download")
	got = inside(t, sb, `f=$(ls /jm/feed/downloads/*/tool.bin); od -c "$f" | head -1; (echo x > "$f") 2>/dev/null && echo writable || echo read-only; grep -c "no login for gl.company.test" "$1/CLAUDE.md"`, wsDir)
	mustContain(t, "downloaded file", got, "p   r   i   v   a   t   e", "001", "read-only", "1")

	// --- a request the context rule approves, read-only
	got = inside(t, sb, `sh /tmp/mcp.sh request_repo '{"repo":"docs-site","mode":"read","reason":"style guide"}'`)
	mustContain(t, "auto-approved request", got, `"status":"approved"`, "_ref/docs-site")
	got = inside(t, sb, `(touch "$1/_ref/docs-site/x" 2>/dev/null && echo ref-writable || echo ref-ro); test -f "$1/_ref/docs-site/src.txt" && echo there`, wsDir)
	mustContain(t, "read-only reference", got, "ref-ro", "there")

	// --- the agent works in two repos
	inside(t, sb, `set -e; cd "$1"
for r in api billing; do (cd $r && echo "change for $r" > feature.txt && git add . && git commit -qm "feature in $r"); done
echo wip > api/wip.txt`, wsDir)
	repos := e.jm("get", "repo", "-f", ft)
	mustRow(t, repos, "github.com/acme/api", "write", ft, "1", "1", "no")
	mustRow(t, repos, "github.com/acme/billing", "write", ft, "1", "0", "no")
	mustContain(t, "rm refused", e.jmFail("delete", "feature", ft), "unsaved work")
	mustContain(t, "delete ws refused", e.jmFail("delete", "ws", "shop"), "still has features")
	mustContain(t, "diff", e.jm("diff", "-f", ft), "b/api/feature.txt", "b/billing/feature.txt", "change for billing")

	// --- push with linked PRs; the uncommitted file does not matter
	out = e.jm("push", "-f", ft, "--pr")
	mustContain(t, "push", out, "✓ github.com/acme/api", "✓ github.com/acme/billing", "https://github.com/acme/api/pull/7")
	inside(t, sb, `rm "$1/api/wip.txt"`, wsDir)
	for _, repo := range []string{"acme/api", "acme/billing"} {
		if gs.Branch(t, repo, ft) == "" {
			t.Fatalf("branch %s missing on server repo %s", ft, repo)
		}
	}
	calls := strings.Join(testutil.ReadLog(t, ghLog), "\n")
	mustContain(t, "gh calls", calls, "pr create --repo acme/api --head "+ft, "pr create --repo acme/billing", "pr edit")
	mustRow(t, e.jm("get", "repo", "-f", ft), "github.com/acme/api", "write", ft, "1", "0", "yes")

	// --- upstream moves; fetch brings it into origin/main inside the sandbox
	testutil.WriteFile(t, filepath.Join(apiWork, "upstream.txt"), "u\n")
	testutil.Git(t, apiWork, "add", ".")
	testutil.Git(t, apiWork, "commit", "-q", "-m", "upstream change")
	testutil.Git(t, apiWork, "push", "-q", "origin", "main")
	e.jm("fetch", "-f", ft, "github.com/acme/api")
	got = inside(t, sb, `git -C "$1/api" log -1 --format=%s origin/main`, wsDir)
	mustContain(t, "fetch", got, "upstream change")

	// --- Claude token: jm run passes the setup-token to a command named claude.
	// A stand-in "claude" script keeps the window open so its env can be read.
	const tok = "sk-ant-oat01-E2E-DUMMY"
	if err := os.WriteFile(filepath.Join(home, "secret", "claude-oauth-token"), []byte(tok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inside(t, sb, `mkdir -p /tmp/fake && printf '#!/bin/sh\necho "$*" >> /tmp/fake/args\nsleep 600\n' > /tmp/fake/claude && chmod +x /tmp/fake/claude`)
	e.jm("run", "cl", "-f", ft, "-d", "--", "/tmp/fake/claude")
	got = inside(t, sb, `pid=$(tmux list-panes -t =cl -F '#{pane_pid}'); tr '\0' '\n' < /proc/$pid/environ | grep '^CLAUDE_CODE_OAUTH_TOKEN=' || echo missing`)
	mustContain(t, "claude token env", got, "CLAUDE_CODE_OAUTH_TOKEN="+tok)
	got = inside(t, sb, `pid=$(tmux list-panes -t =agent -F '#{pane_pid}' | head -1); tr '\0' '\n' < /proc/$pid/environ | grep -c '^CLAUDE_CODE_OAUTH_TOKEN=' || true`)
	if strings.TrimSpace(got) != "0" {
		t.Fatalf("token leaked into a non-claude window: %s", got)
	}

	// --- resume: claude started with a known conversation id; after it
	// exits the session stays listed, and resume reopens that conversation.
	args := strings.Fields(inside(t, sb, `cat /tmp/fake/args`))
	if len(args) != 3 || args[0] != "--session-id" || len(args[1]) != 36 || args[2] != "--dangerously-skip-permissions" {
		t.Fatalf("claude args: %v", args)
	}
	id := args[1]
	// Nothing was said yet: claude has no conversation to resume.
	inside(t, sb, `tmux kill-window -t =cl:claude`)
	e.jm("resume", "cl", "-f", ft, "-d")
	mustContain(t, "resumed without a conversation", inside(t, sb, `tail -1 /tmp/fake/args`), "--session-id "+id+" --dangerously-skip-permissions")
	inside(t, sb, `mkdir -p ~/.claude/projects/p && touch ~/.claude/projects/p/"$1".jsonl; tmux kill-window -t =cl:claude`, id)
	mustRow(t, e.jm("get", "session", "-f", ft), "cl", "0/1", "exited", "no")
	mustContain(t, "attach exited", e.jmFail("attach", "cl", "-f", ft), "jm resume cl -f "+ft)
	e.jm("resume", "cl", "-f", ft, "-d")
	mustContain(t, "resumed args", inside(t, sb, `tail -1 /tmp/fake/args`), "--resume "+id+" --dangerously-skip-permissions")
	mustRow(t, e.jm("get", "session", "-f", ft), "cl", "1/1", "running", "no")
	mustContain(t, "resume running", e.jmFail("resume", "cl", "-f", ft), "nothing to resume", "jm attach cl -f "+ft)
	got = inside(t, sb, `pid=$(tmux list-panes -t =cl -F '#{pane_pid}'); tr '\0' '\n' < /proc/$pid/environ | grep '^CLAUDE_CODE_OAUTH_TOKEN=' || echo missing`)
	mustContain(t, "token after resume", got, "CLAUDE_CODE_OAUTH_TOKEN="+tok)
	e.jm("delete", "session", "cl", "-f", ft)
	if strings.Contains(e.jm("get", "session", "-f", ft), " cl ") {
		t.Fatal("deleted session still listed")
	}

	// --- stop and start the sandbox: files and the session list stay
	mustRow(t, e.jm("get", "sandbox", "-f", ft), sb, ft, "shop", "running", "claude")
	mustContain(t, "describe sandbox", e.jm("describe", "sandbox", "-f", ft), wsDir, "/ctx/org/docs", "read")
	mustContain(t, "delete a feature's sandbox", e.jmFail("delete", "sandbox", sb), "delete the feature instead")
	e.jm("stop", "-f", ft)
	mustRow(t, e.jm("get", "sandbox", "-f", ft), sb, ft, "shop", "stopped", "claude")
	mustRow(t, e.jm("get", "session", "-f", ft), "agent", "0/2", "exited")
	mustRow(t, e.jm("get", "sandbox", "-f", ft), sb, ft, "shop", "stopped", "claude") // looking did not start it
	e.jm("start", "-f", ft)
	mustRow(t, e.jm("get", "sandbox", "-f", ft), sb, ft, "shop", "running", "claude")
	inside(t, sb, `test -f "$1/api/feature.txt"`, wsDir)
	e.jm("resume", "agent", "-f", ft, "-d")
	mustRow(t, e.jm("get", "session", "-f", ft), "agent", "2/2", "running")
	got = inside(t, sb, `sh /tmp/mcp.sh list_repos '{"query":"bill"}'`)
	mustContain(t, "list_repos after a restart", got, "acme/billing")

	// --- an image of our own: this sandbox, saved, with a marker in it
	inside(t, sb, `echo from-image > "$HOME/marker"`)
	e.jm("stop", "-f", ft)
	template := "docker.io/jm-e2e/claude:" + hex.EncodeToString(buf)
	t.Cleanup(func() { exec.Command("sbx", "--no-input", "template", "rm", "--force", template).Run() })
	if out, err := exec.Command("sbx", "--no-input", "template", "save", sb, template).CombinedOutput(); err != nil {
		t.Fatalf("template save: %v\n%s", err, out)
	}
	e.jm("create", "image", "mine", "--template", template)
	ft2 := ft + "-image"
	sb2 := sb + "-image"
	t.Cleanup(func() {
		e.cmd("delete", "feature", ft2, "--force").Run()
		exec.Command("sbx", "--no-input", "rm", "--force", sb2).Run()
	})
	e.jm("create", "feature", ft2, "-w", "shop", "--image", "mine")
	mustRow(t, e.jm("get", "sandbox", "-f", ft2), sb2, ft2, "shop", "running", "claude", "mine")
	mustContain(t, "marker of the image", inside(t, sb2, `cat "$HOME/marker"; command -v claude`), "from-image", "claude")
	e.jm("delete", "feature", ft2)

	// --- resume restarts only the exited windows, each once
	for _, n := range []string{"700", "701", "702"} {
		e.jm("run", "multi", "-f", ft, "-d", "--", "sleep", n)
	}
	inside(t, sb, `tmux kill-window -t =multi:sleep-2; tmux kill-window -t =multi:sleep-3`)
	e.jm("resume", "multi", "-f", ft, "-d")
	got = inside(t, sb, `tmux list-windows -t =multi -F '#{window_name}' | sort | tr '\n' ' '`)
	if strings.TrimSpace(got) != "sleep sleep-2 sleep-3" {
		t.Fatalf("windows after resume: %s", got)
	}
	e.jm("delete", "session", "multi", "-f", ft)

	// --- sessions end, feature and workspace go away
	e.jm("delete", "session", "agent", "-f", ft)
	if s := e.jm("get", "session", "-f", ft); !strings.Contains(s, "No sessions found in feature "+ft) {
		t.Fatalf("session still listed:\n%s", s)
	}
	e.jm("delete", "feature", ft)
	e.jm("delete", "ws", "shop")
	if out, _ := exec.Command("sbx", "ls", "-q").Output(); strings.Contains(string(out), sb) {
		t.Fatalf("sandbox %s still exists", sb)
	}
	if _, err := os.Stat(wsDir); !os.IsNotExist(err) {
		t.Fatalf("feature folder still exists")
	}
}

func writeTemp(t *testing.T, content string) string {
	p := filepath.Join(t.TempDir(), "mcp.sh")
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

var _ = context.Background
