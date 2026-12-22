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
	t.Setenv("JM_CONTEXT", "")
	t.Setenv("JM_WS", "")

	out, code := runJM(t, "new", "-c", "org", "--docs", docs, "--remote", "github:acme",
		"--auto-approve", "acme/lib-*", "--auto-approve-read", "acme/*")
	if code != 0 {
		t.Fatalf("new -c: %s", out)
	}
	out, _ = runJM(t, "ls", "-c", "org")
	for _, s := range []string{"remote: github:acme", "acme/lib-*", "mode: read", "docs: " + docs} {
		if !strings.Contains(out, s) {
			t.Errorf("ls -c missing %q:\n%s", s, out)
		}
	}
	// Updating one field keeps the others.
	runJM(t, "new", "-c", "org", "--notify", "https://ntfy.sh/x")
	out, _ = runJM(t, "ls", "-c", "org")
	if !strings.Contains(out, "remote: github:acme") || !strings.Contains(out, "notify: https://ntfy.sh/x") {
		t.Errorf("update lost fields:\n%s", out)
	}
	if out, code := runJM(t, "new", "-c", "bad", "--remote", "bitbucket:x"); code == 0 {
		t.Errorf("invalid remote accepted: %s", out)
	}
	// Options of the other kind are refused.
	if out, code := runJM(t, "new", "-c", "org", "-p", "3000"); code == 0 || !strings.Contains(out, "workspace option") {
		t.Errorf("new -c -p: %s", out)
	}
	if out, code := runJM(t, "new", "-w", "x", "--remote", "github:a"); code == 0 || !strings.Contains(out, "context option") {
		t.Errorf("new -w --remote: %s", out)
	}
	if out, code := runJM(t, "use", "-c", "nope"); code == 0 {
		t.Errorf("use of missing context: %s", out)
	}
	runJM(t, "use", "-c", "org")
	out, _ = runJM(t, "ls")
	if !strings.Contains(out, "org *") {
		t.Errorf("ls: %s", out)
	}
	if out, code := runJM(t, "rm", "-c", "org"); code != 0 {
		t.Errorf("rm -c: %s", out)
	}
	if out, _ := runJM(t, "ls"); !strings.Contains(out, "no contexts") {
		t.Errorf("after rm -c: %s", out)
	}
}

func TestInitAndArgs(t *testing.T) {
	proj := t.TempDir()
	t.Setenv("JALALARM_HOME", "")
	t.Setenv("JM_WS", "")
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
		{[]string{"run", "-w", "ws", "claude"}, "-- <cmd"},
		{[]string{"status", "-w", "ghost"}, "not found"},
		{[]string{"status"}, "no workspace: pass -w"},
		{[]string{"run", "--", "claude"}, "no workspace: pass -w"},
		{[]string{"status", "-w", "ghost", "-s", "x"}, "does not take --session"},
		{[]string{"diff", "-w", "ghost", "-r", "api"}, "does not take --repo"},
		{[]string{"add", "-w", "ghost"}, "nothing to add"},
		{[]string{"rm"}, "nothing to remove"},
		{[]string{"new"}, "give -w"},
		{[]string{"use", "-w", "ghost"}, "not found"},
	} {
		if out, code := runJM(t, tc.args...); code == 0 || !strings.Contains(out, tc.want) {
			t.Errorf("jm %v: %d %s", tc.args, code, out)
		}
	}
	out, code = runJM(t, "ls")
	if code != 0 || !strings.Contains(out, "no workspaces") {
		t.Errorf("ls: %s", out)
	}
}

func TestContextLocalFlags(t *testing.T) {
	home := filepath.Join(t.TempDir(), "h")
	t.Setenv("JALALARM_HOME", home)
	repo := filepath.Join(t.TempDir(), "api")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	root := t.TempDir()
	if out, code := runJM(t, "new", "-c", "org", "--local", repo); code != 0 {
		t.Fatal(out)
	}
	runJM(t, "new", "-c", "org", "--local-root", root, "--local", repo) // appends, no duplicates
	out, _ := runJM(t, "ls", "-c", "org")
	repo, _ = filepath.EvalSymlinks(repo)
	if strings.Count(out, "- "+repo) != 1 || !strings.Contains(out, "local_roots:") {
		t.Errorf("ls -c:\n%s", out)
	}
	if !strings.Contains(out, "api") || !strings.Contains(out, "local: ") {
		t.Errorf("ls -c repos:\n%s", out)
	}
	if out, code := runJM(t, "new", "-c", "org", "--local", t.TempDir()); code == 0 {
		t.Errorf("non-git local accepted: %s", out)
	}
	runJM(t, "new", "-c", "org", "--clear-local")
	if out, _ := runJM(t, "ls", "-c", "org"); strings.Contains(out, "local") {
		t.Errorf("clear-local:\n%s", out)
	}
}
