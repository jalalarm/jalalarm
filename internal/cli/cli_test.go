package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

// runJM runs Main with captured stdout/stderr.
func runJM(t *testing.T, args ...string) (string, int) {
	t.Helper()
	r, w, _ := os.Pipe()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	code := Main(args)
	w.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	b, _ := io.ReadAll(r)
	return string(b), code
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"feature/123":    "feature/123",
		"a b":            "'a b'",
		"it's":           `'it'\''s'`,
		"$(rm -rf ~)":    "'$(rm -rf ~)'",
		"":               "''",
		"git@github.com": "git@github.com",
	}
	for in, want := range cases {
		if got := jm.ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestContextCommands(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	docs, docs2 := t.TempDir(), t.TempDir()
	t.Setenv("JALALARM_HOME", home)

	out, code := runJM(t, "create", "ctx", "org", "--docs", docs, "--docs", docs2, "--server", "github.com/acme")
	// Rules can only be written in the file for now; they are kept and shown.
	fh, _ := os.OpenFile(filepath.Join(home, "contexts", "org.yaml"), os.O_APPEND|os.O_WRONLY, 0)
	fh.WriteString("auto_approve:\n  - acme/x\n  - mode: read\n    repos: [acme/*]\n")
	fh.Close()
	if code != 0 {
		t.Fatalf("create ctx: %s", out)
	}
	out, _ = runJM(t, "describe", "ctx", "org")
	for _, s := range []string{"host: github.com", "group: acme", "acme/x", "mode: read", "- " + docs, "- " + docs2} {
		if !strings.Contains(out, s) {
			t.Errorf("get ctx missing %q:\n%s", s, out)
		}
	}
	if out, code := runJM(t, "create", "ctx", "org"); code == 0 || !strings.Contains(out, "jm set ctx") {
		t.Errorf("create of existing context: %s", out)
	}
	// set changes only what is given; the rules stay.
	runJM(t, "set", "context", "org", "--policy", "be nice", "--prompt", "Write tests.\nUse tabs.")
	out, _ = runJM(t, "describe", "contexts", "org")
	for _, s := range []string{"host: github.com", "group: acme", "policy: be nice", "- " + docs2, "acme/x", "mode: read"} {
		if !strings.Contains(out, s) {
			t.Errorf("set lost %q:\n%s", s, out)
		}
	}
	if out, code := runJM(t, "set", "ctx", "org"); code == 0 || !strings.Contains(out, "nothing to change") {
		t.Errorf("set without flags: %s", out)
	}
	if out, code := runJM(t, "set", "ctx", "nope", "--server", "github.com/a"); code == 0 || !strings.Contains(out, "not found") {
		t.Errorf("set of missing context: %s", out)
	}
	if out, code := runJM(t, "create", "ctx", "bad", "--server", "not a host"); code == 0 {
		t.Errorf("invalid remote accepted: %s", out)
	}
	out, _ = runJM(t, "get", "ctx")
	for _, want := range [][]string{
		{"CONTEXT", "TYPE", "ADDRESS"},
		{"org", "server", "github.com/acme"},
		{"org", "docs", docs},
		{"org", "auto-approve", "acme/x"},
		{"org", "auto-approve-read", "acme/*"},
		{"org", "docs", docs2},
		{"org", "policy", "be nice"},
		{"org", "prompt", "Write tests. Use tabs."},
	} {
		if !strings.Contains(out, strings.Join(want, "  ")) && !hasRow(out, want) {
			t.Errorf("get ctx: no row %v in\n%s", want, out)
		}
	}
	if out, code := runJM(t, "delete", "ctx", "org"); code != 0 {
		t.Errorf("delete ctx: %s", out)
	}
	if out, _ := runJM(t, "get", "ctx"); !strings.Contains(out, "No contexts found.") {
		t.Errorf("after delete: %s", out)
	}
}

func TestInitAndArgs(t *testing.T) {
	proj := t.TempDir()
	t.Setenv("JALALARM_HOME", "")
	out, code := runJM(t, "init", proj)
	if code != 0 || !strings.Contains(out, filepath.Join(proj, ".jalalarm")) {
		t.Fatalf("init: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(proj, ".jalalarm", "home.yaml")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JALALARM_HOME", filepath.Join(proj, ".jalalarm"))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "main", "-f", "x", "claude"}, "error: missing command: put it after --"},
		{[]string{"run", "-f", "x", "--", "claude"}, "error: missing session name"},
		{[]string{"run", "main", "--", "claude"}, "error: missing feature: pass -f"},
		{[]string{"run", "main", "-w", "ws", "--", "claude"}, "does not take -w; name the feature with -f"},
		{[]string{"attach"}, "error: missing session name"},
		{[]string{"attach", "main"}, "error: missing feature: pass -f"},
		{[]string{"diff"}, "error: missing feature: pass -f"},
		{[]string{"link", "ctx", "org"}, "error: missing workspace: pass -w"},
		{[]string{"link", "ctx", "org", "-f", "x"}, "does not take -f; name the workspace with -w"},
		{[]string{"delete", "session"}, "error: missing session name"},
		{[]string{"delete", "repo", "/x"}, "error: missing feature: pass -f"},
		{[]string{"create", "ws"}, "error: missing workspace name"},
		{[]string{"create", "ws", "a", "b"}, `error: unexpected argument "b"`},
		{[]string{"create", "feature"}, "error: missing feature name"},
		{[]string{"create", "feature", "x"}, "error: missing workspace: pass -w"},
		{[]string{"create", "feature", "x", "-w", "ghost"}, "not found"},
		{[]string{"get"}, "error: missing type: use one of ws, feature, ctx, session, repo"},
		{[]string{"get", "pods"}, `error: unknown type "pods"`},
		{[]string{"get", "host"}, `error: unknown type "host"`},
		{[]string{"--host", "box", "get", "ws"}, "unknown flag: --host"},
		{[]string{"auth"}, "error: missing command"},
		{[]string{"get", "ws", "--bogus"}, "unknown flag: --bogus"},
		{[]string{"get", "session", "-f", "ghost"}, "not found"},
		{[]string{"get", "session", "-w", "ghost"}, "not found"},
		{[]string{"get", "repo", "-w", "ghost"}, "not found"},
		{[]string{"get", "repo", "-f", "ghost"}, "not found"},
		{[]string{"add", "repo", "/x", "-f", "ghost"}, "not found"},
		{[]string{"add", "repo", "/x", "-w", "x"}, "does not take -w; name the feature with -f"},
		{[]string{"create", "ws", "x", "-r", "/x"}, "unknown shorthand flag: 'r'"},
		{[]string{"create", "ws", "x", "--memory", "8g"}, "unknown flag: --memory"},
		{[]string{"create", "feature", "x", "-w", "x", "--cpus", "2"}, "unknown flag: --cpus"},
		{[]string{"create", "ctx", "x", "--auto-approve", "y"}, "unknown flag: --auto-approve"},
		{[]string{"create", "ctx", "x", "--notify", "https://x"}, "unknown flag: --notify"},
		{[]string{"create", "ctx", "x", "--remote", "github:a"}, "unknown flag: --remote"},
		{[]string{"create", "ctx", "x", "--server", "gl.example.com"}, "GitLab or GitHub? Add --type"},
		{[]string{"create", "ctx", "x", "--server", "gl.example.com", "--type", "svn"}, "--type must be"},
		{[]string{"create", "ctx", "x", "--type", "gitlab"}, "--type goes with --server"},
		{[]string{"create", "ctx", "x", "--default-repo", "/x"}, "unknown flag: --default-repo"},
		{[]string{"create", "ctx", "x", "--docs", "/nonexistent"}, "is not a folder"},
		{[]string{"get", "ws", "-w", "x"}, "does not take -w"},
		{[]string{"create", "ws", "x", "-w", "y"}, "does not take -w"},
		{[]string{"delete", "ws", "ghost"}, "not found"},
		{[]string{"delete", "feature", "ghost"}, "not found"},
	} {
		out, code := runJM(t, tc.args...)
		if code == 0 || !strings.Contains(out, tc.want) {
			t.Errorf("jm %v: %d %s", tc.args, code, out)
		}
		// Wrong calls show the usage line and examples, like kubectl.
		if strings.HasPrefix(tc.want, "error: ") && (!strings.Contains(out, "Usage:\n  jm ") || !strings.Contains(out, "See 'jm ")) {
			t.Errorf("jm %v: no usage in\n%s", tc.args, out)
		}
	}
	for args, want := range map[string]string{
		"get ws": "No workspaces found.", "get workspaces": "No workspaces found.",
		"get feature": "No features found.", "get features": "No features found.",
		"get session": "No sessions found.", "get repo": "No repos found.", "get ctx": "No contexts found.",
	} {
		if out, code := runJM(t, strings.Fields(args)...); code != 0 || !strings.Contains(out, want) {
			t.Errorf("jm %s: %d %s", args, code, out)
		}
	}
	if out, code := runJM(t, "describe", "ws", "ghost"); code == 0 || !strings.Contains(out, "not found") {
		t.Errorf("describe ws ghost: %s", out)
	}
}

func TestContextLocalFlags(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	t.Setenv("JALALARM_HOME", home)
	repo := filepath.Join(t.TempDir(), "api")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	root := t.TempDir()
	if out, code := runJM(t, "create", "ctx", "org", "--local", repo); code != 0 {
		t.Fatal(out)
	}
	runJM(t, "set", "ctx", "org", "--local-root", root, "--local", repo) // appends, no duplicates
	out, _ := runJM(t, "describe", "ctx", "org")
	repo, _ = filepath.EvalSymlinks(repo)
	if strings.Count(out, "- "+repo) != 1 || !strings.Contains(out, "local_roots:") {
		t.Errorf("get ctx:\n%s", out)
	}
	if !hasRow(out, []string{"api", repo}) {
		t.Errorf("get ctx repos:\n%s", out)
	}
	if out, code := runJM(t, "set", "ctx", "org", "--local", t.TempDir()); code == 0 {
		t.Errorf("non-git local accepted: %s", out)
	}
	deep := filepath.Join(root, "platform", "web")
	os.MkdirAll(filepath.Join(deep, ".git"), 0o755)
	if out, _ := runJM(t, "get", "ctx", "org"); !hasRow(out, []string{"org", "local-depth", "4"}) {
		t.Errorf("get ctx: no default depth:\n%s", out)
	}
	archived := func() bool {
		out, _ := runJM(t, "get", "ctx", "org")
		return hasRow(out, []string{"org", "archived", "included"})
	}
	runJM(t, "set", "ctx", "org", "--archived")
	if !archived() {
		t.Error("--archived is not set")
	}
	runJM(t, "set", "ctx", "org", "--local-depth", "1")
	if !archived() {
		t.Error("another flag changed --archived")
	}
	runJM(t, "set", "ctx", "org", "--archived=false")
	if archived() {
		t.Error("--archived=false did not turn it off")
	}
	if out, _ := runJM(t, "describe", "ctx", "org"); strings.Contains(out, "platform") {
		t.Errorf("nested repo offered at depth 1:\n%s", out)
	}
	if out, code := runJM(t, "set", "ctx", "org", "--local-depth", "2"); code != 0 {
		t.Fatal(out)
	}
	deep, _ = filepath.EvalSymlinks(deep)
	if out, _ := runJM(t, "describe", "ctx", "org"); !strings.Contains(out, deep) {
		t.Errorf("nested repo not offered:\n%s", out)
	}
	if out, _ := runJM(t, "get", "ctx", "org"); !hasRow(out, []string{"org", "local-depth", "2"}) {
		t.Errorf("get ctx: no depth:\n%s", out)
	}
	for _, n := range []string{"0", "11", "-1"} {
		if out, code := runJM(t, "set", "ctx", "org", "--local-depth", n); code == 0 || !strings.Contains(out, "1 to 10") {
			t.Errorf("depth %s: %s", n, out)
		}
	}
	runJM(t, "set", "ctx", "org", "--local-depth", "1")
	runJM(t, "set", "ctx", "org", "--clear-local")
	if out, _ := runJM(t, "describe", "ctx", "org"); strings.Contains(out, "local:") || strings.Contains(out, "local_roots") {
		t.Errorf("clear-local:\n%s", out)
	}
}

func hasRow(table string, cells []string) bool {
	for _, line := range strings.Split(table, "\n") {
		if strings.Join(strings.Fields(line), " ") == strings.Join(cells, " ") {
			return true
		}
	}
	return false
}

// TestWorkspaceCommands: a workspace has contexts; repos are a feature's.
func TestWorkspaceCommands(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	t.Setenv("JALALARM_HOME", home)
	base, _ := filepath.EvalSymlinks(t.TempDir())
	api := filepath.Join(base, "api")
	os.MkdirAll(filepath.Join(api, ".git"), 0o755)
	ok := func(args ...string) string {
		t.Helper()
		out, code := runJM(t, args...)
		if code != 0 {
			t.Fatalf("jm %v: %s", args, out)
		}
		return out
	}
	fails := func(want string, args ...string) {
		t.Helper()
		if out, code := runJM(t, args...); code == 0 || !strings.Contains(out, want) {
			t.Errorf("jm %v: %d %s", args, code, out)
		}
	}
	ok("create", "ctx", "org", "--server", "github.com/acme", "--local-root", base)
	ok("create", "ws", "shop", "-c", "org")
	if out := ok("get", "ws"); !hasRow(out, []string{"NAME", "CONTEXTS", "FEATURES", "AGE"}) || !strings.Contains(strings.Join(strings.Fields(out), " "), "shop org 0") {
		t.Errorf("get ws:\n%s", out)
	}
	if out := ok("describe", "ws", "shop"); !strings.Contains(out, "Features:") || strings.Contains(out, "Repos:") {
		t.Errorf("describe ws:\n%s", out)
	}
	if out := ok("get", "ctx", "org"); !hasRow(out, []string{"org", "workspace", "shop"}) {
		t.Errorf("get ctx:\n%s", out)
	}
	fails("did you mean "+api+"?", "create", "feature", "f/1", "-w", "shop", "-r", "api")
	fails("did you mean "+api+"?", "create", "feature", "f/1", "-w", "shop", "--read", "api")

	os.WriteFile(filepath.Join(home, "ws-meta", "f-1.yaml"), []byte("name: f/1\nslug: f-1\nworkspace: shop\nsandbox: jm-test-none\nrepos:\n  ui: {name: ui, mode: read, source: {kind: local, path: "+api+"}}\n"), 0o600)
	if out := ok("get", "repo", "-w", "shop"); !hasRow(out, []string{"FEATURE", "REPO", "MODE", "FOLDER"}) || !hasRow(out, []string{"f/1", api, "read", "_ref/ui"}) {
		t.Errorf("get repo:\n%s", out)
	}
	fails("not a full repo path", "add", "repo", "api", "-f", "f/1")
	fails("did you mean "+api+"?", "delete", "repo", "ui", "-f", "f/1")
	ok("delete", "repo", api, "-f", "f/1")
	if out := ok("get", "repo"); !strings.Contains(out, "No repos found.") {
		t.Errorf("after delete:\n%s", out)
	}
	fails("still has features", "delete", "ws", "shop")
	os.Remove(filepath.Join(home, "ws-meta", "f-1.yaml"))
	fails("used by shop", "delete", "ctx", "org")
	ok("unlink", "ctx", "org", "-w", "shop")
	ok("delete", "ws", "shop")
	ok("delete", "ctx", "org")
}

// TestHelp: every command has a description and examples, and the root help
// lists every command once, grouped by object type.
func TestHelp(t *testing.T) {
	out, code := runJM(t, "--help")
	if code != 0 {
		t.Fatal(out)
	}
	for _, sec := range []string{"Workspaces", "Features", "Sessions", "Repos", "Contexts", "Setup"} {
		if !strings.Contains(out, "\n"+sec) {
			t.Errorf("root help has no section %s", sec)
		}
	}
	listed := 0
	for _, sec := range helpSections {
		for _, path := range sec.cmds {
			listed++
			use := strings.Fields(path)
			if !strings.Contains(out, "  "+path) {
				t.Errorf("root help misses %q", path)
			}
			hout, _ := runJM(t, append(use, "--help")...)
			if !strings.Contains(hout, "Examples:") {
				t.Errorf("jm %s --help has no examples", path)
			}
		}
	}
	// Every runnable leaf command appears in the root help.
	var leaves int
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, s := range c.Commands() {
			if s.Hidden || s.Name() == "completion" || s.Name() == "help" {
				continue
			}
			if s.HasSubCommands() {
				walk(s)
			} else {
				leaves++
				if s.Long == "" || s.Example == "" {
					t.Errorf("jm %s: missing Long or Example", s.CommandPath())
				}
			}
		}
	}
	walk(newRoot(&app{}))
	if leaves != listed {
		t.Errorf("root help lists %d commands, jm has %d", listed, leaves)
	}
}
