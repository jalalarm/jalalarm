package cli

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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

func TestExtractHost(t *testing.T) {
	cases := []struct {
		in   []string
		host string
		rest []string
		ok   bool
	}{
		{[]string{"--host", "me@srv", "ls"}, "me@srv", []string{"ls"}, true},
		{[]string{"new", "f/1", "--host=me@srv", "-c", "org"}, "me@srv", []string{"new", "f/1", "-c", "org"}, true},
		{[]string{"run", "f", "s", "--", "tool", "--host", "x"}, "", nil, false},
		{[]string{"ls"}, "", nil, false},
	}
	for _, c := range cases {
		h, rest, ok := extractHost(c.in)
		if ok != c.ok || h != c.host || ok && !reflect.DeepEqual(rest, c.rest) {
			t.Errorf("%v: got %q %v %v", c.in, h, rest, ok)
		}
	}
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
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestContextCommands(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	docs := t.TempDir()
	t.Setenv("JALALARM_HOME", home)

	out, code := runJM(t, "create", "ctx", "org", "--docs", docs, "--remote", "github:acme",
		"--auto-approve", "acme/lib-*", "--auto-approve-read", "acme/*")
	if code != 0 {
		t.Fatalf("create ctx: %s", out)
	}
	out, _ = runJM(t, "describe", "ctx", "org")
	for _, s := range []string{"remote: github:acme", "acme/lib-*", "mode: read", "docs: " + docs} {
		if !strings.Contains(out, s) {
			t.Errorf("get ctx missing %q:\n%s", s, out)
		}
	}
	if out, code := runJM(t, "create", "ctx", "org"); code == 0 || !strings.Contains(out, "jm set ctx") {
		t.Errorf("create of existing context: %s", out)
	}
	// set changes only what is given; replacing write rules keeps read rules.
	runJM(t, "set", "context", "org", "--notify", "https://ntfy.sh/x", "--auto-approve", "acme/x")
	out, _ = runJM(t, "describe", "contexts", "org")
	for _, s := range []string{"remote: github:acme", "notify: https://ntfy.sh/x", "acme/x", "mode: read"} {
		if !strings.Contains(out, s) {
			t.Errorf("set lost %q:\n%s", s, out)
		}
	}
	if strings.Contains(out, "acme/lib-*") {
		t.Errorf("old write rule kept:\n%s", out)
	}
	if out, code := runJM(t, "set", "ctx", "org"); code == 0 || !strings.Contains(out, "nothing to change") {
		t.Errorf("set without flags: %s", out)
	}
	if out, code := runJM(t, "set", "ctx", "nope", "--remote", "github:a"); code == 0 || !strings.Contains(out, "not found") {
		t.Errorf("set of missing context: %s", out)
	}
	if out, code := runJM(t, "create", "ctx", "bad", "--remote", "bitbucket:x"); code == 0 {
		t.Errorf("invalid remote accepted: %s", out)
	}
	out, _ = runJM(t, "get", "ctx")
	for _, want := range [][]string{
		{"CONTEXT", "TYPE", "ADDRESS"},
		{"org", "remote", "github:acme"},
		{"org", "docs", docs},
		{"org", "auto-approve", "acme/x"},
		{"org", "auto-approve-read", "acme/*"},
		{"org", "notify", "https://ntfy.sh/x"},
	} {
		if !strings.Contains(out, strings.Join(want, "  ")) && !hasRow(out, want) {
			t.Errorf("get ctx: no row %v in\n%s", want, out)
		}
	}
	if out, code := runJM(t, "delete", "ctx", "org"); code != 0 {
		t.Errorf("delete ctx: %s", out)
	}
	if out, _ := runJM(t, "get", "ctx"); !strings.Contains(out, "no contexts") {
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
		{[]string{"run", "main", "-w", "ws", "claude"}, "usage: jm run <session>"},
		{[]string{"run", "-w", "ws", "--", "claude"}, "usage: jm run <session>"},
		{[]string{"run", "main", "--", "claude"}, "which workspace? pass -w"},
		{[]string{"get", "session", "-w", "ghost"}, "not found"},
		{[]string{"get", "repo", "-w", "ghost"}, "not found"},
		{[]string{"diff"}, "which workspace? pass -w"},
		{[]string{"attach", "main"}, "which workspace? pass -w"},
		{[]string{"link", "ctx", "org"}, "which workspace? pass -w"},
		{[]string{"add", "repo", "api", "-w", "ghost"}, "not found"},
		{[]string{"get", "ws", "-w", "x"}, "does not take -w"},
		{[]string{"create", "ws", "x", "-w", "y"}, "does not take -w"},
		{[]string{"delete", "ws", "ghost"}, "not found"},
		{[]string{"get", "pods"}, "unknown command"},
	} {
		if out, code := runJM(t, tc.args...); code == 0 || !strings.Contains(out, tc.want) {
			t.Errorf("jm %v: %d %s", tc.args, code, out)
		}
	}
	for args, want := range map[string]string{
		"get ws": "no workspaces", "get workspaces": "no workspaces",
		"get session": "no sessions", "get repo": "no repos", "get ctx": "no contexts",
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
	if !strings.Contains(out, "api") || !strings.Contains(out, "local: ") {
		t.Errorf("get ctx repos:\n%s", out)
	}
	if out, code := runJM(t, "set", "ctx", "org", "--local", t.TempDir()); code == 0 {
		t.Errorf("non-git local accepted: %s", out)
	}
	runJM(t, "set", "ctx", "org", "--clear-local")
	if out, _ := runJM(t, "describe", "ctx", "org"); strings.Contains(out, "local") {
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
