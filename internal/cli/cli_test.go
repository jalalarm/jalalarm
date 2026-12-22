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

	out, code := runJM(t, "context", "add", "org", "--docs", docs, "--remote", "github:acme",
		"--auto-approve", "acme/lib-*", "--auto-approve-read", "acme/*")
	if code != 0 {
		t.Fatalf("add: %s", out)
	}
	out, _ = runJM(t, "context", "show", "org")
	for _, s := range []string{"remote: github:acme", "acme/lib-*", "mode: read", "docs: " + docs} {
		if !strings.Contains(out, s) {
			t.Errorf("show missing %q:\n%s", s, out)
		}
	}
	// Updating one field keeps the others.
	runJM(t, "context", "add", "org", "--notify", "https://ntfy.sh/x")
	out, _ = runJM(t, "context", "show", "org")
	if !strings.Contains(out, "remote: github:acme") || !strings.Contains(out, "notify: https://ntfy.sh/x") {
		t.Errorf("update lost fields:\n%s", out)
	}
	if out, code := runJM(t, "context", "add", "bad", "--remote", "bitbucket:x"); code == 0 {
		t.Errorf("invalid remote accepted: %s", out)
	}
	if out, code := runJM(t, "context", "use", "nope"); code == 0 {
		t.Errorf("use of missing context: %s", out)
	}
	runJM(t, "context", "use", "org")
	out, _ = runJM(t, "context", "ls")
	if !strings.Contains(out, "* org") {
		t.Errorf("ls: %s", out)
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
	if out, code := runJM(t, "run", "ws", "sess", "claude"); code == 0 || !strings.Contains(out, "-- <cmd") {
		t.Errorf("run without --: %d %s", code, out)
	}
	if out, code := runJM(t, "status", "ghost"); code == 0 || !strings.Contains(out, "not found") {
		t.Errorf("status of missing ws: %s", out)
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
	if out, code := runJM(t, "context", "add", "org", "--local", repo); code != 0 {
		t.Fatal(out)
	}
	runJM(t, "context", "add", "org", "--local-root", root, "--local", repo) // appends, no duplicates
	out, _ := runJM(t, "context", "show", "org")
	if strings.Count(out, repo) != 1 || !strings.Contains(out, "local_roots:") {
		t.Errorf("show:\n%s", out)
	}
	if out, code := runJM(t, "context", "add", "org", "--local", t.TempDir()); code == 0 {
		t.Errorf("non-git local accepted: %s", out)
	}
	out, _ = runJM(t, "repo", "ls", "-c", "org")
	if !strings.Contains(out, "api") || !strings.Contains(out, "local: ") {
		t.Errorf("repo ls:\n%s", out)
	}
	runJM(t, "context", "add", "org", "--clear-local")
	if out, _ := runJM(t, "context", "show", "org"); strings.Contains(out, "local") {
		t.Errorf("clear-local:\n%s", out)
	}
}
