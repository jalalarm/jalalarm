package cli

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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
		if got := jm.ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %q, want %q", in, got, want)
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
		{[]string{"run", "main", "-w", "ws", "claude"}, "error: missing command: put it after --"},
		{[]string{"run", "-w", "ws", "--", "claude"}, "error: missing session name"},
		{[]string{"run", "main", "--", "claude"}, "error: missing workspace: pass -w"},
		{[]string{"attach"}, "error: missing session name"},
		{[]string{"attach", "main"}, "error: missing workspace: pass -w"},
		{[]string{"diff"}, "error: missing workspace: pass -w"},
		{[]string{"link", "ctx", "org"}, "error: missing workspace: pass -w"},
		{[]string{"delete", "session"}, "error: missing session name"},
		{[]string{"create", "ws"}, "error: missing workspace name"},
		{[]string{"create", "ws", "a", "b"}, `error: unexpected argument "b"`},
		{[]string{"get"}, "error: missing type: use one of ws, ctx, session, repo"},
		{[]string{"get", "pods"}, `error: unknown type "pods"`},
		{[]string{"auth"}, "error: missing command"},
		{[]string{"get", "ws", "--bogus"}, "unknown flag: --bogus"},
		{[]string{"get", "session", "-w", "ghost"}, "not found"},
		{[]string{"get", "repo", "-w", "ghost"}, "not found"},
		{[]string{"add", "repo", "api", "-w", "ghost"}, "not found"},
		{[]string{"get", "ws", "-w", "x"}, "does not take -w"},
		{[]string{"create", "ws", "x", "-w", "y"}, "does not take -w"},
		{[]string{"delete", "ws", "ghost"}, "not found"},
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

// TestHelp: every command has a description and examples, and the root help
// lists every command once, grouped by object type.
func TestHelp(t *testing.T) {
	out, code := runJM(t, "--help")
	if code != 0 {
		t.Fatal(out)
	}
	for _, sec := range []string{"Workspaces", "Sessions", "Repos", "Contexts", "Setup"} {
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

func TestHostCommands(t *testing.T) {
	t.Setenv("JALALARM_HOME", filepath.Join(t.TempDir(), "h"))
	if out, code := runJM(t, "create", "host", "box", "--ssh", "me@box", "--home-dir", "/srv/jm"); code != 0 {
		t.Fatal(out)
	}
	for args, want := range map[string]string{
		"create host box --ssh x":    "exists",
		"create host other":          "error: missing --ssh",
		"create host bad --ssh -oX":  "invalid ssh destination",
		"set host box":               "nothing to change",
		"set host ghost --ssh x":     "not found",
		"delete host ghost":          "not found",
		"create host":                "error: missing host name",
		"get host box -w ws":         "does not take -w",
		"create host z --ssh a;b":    "invalid ssh destination",
		"get host ghost":             "not found",
		"delete host":                "error: missing host name",
		"create host y --ssh a --jm": "flag needs an argument",
	} {
		if out, code := runJM(t, strings.Fields(args)...); code == 0 || !strings.Contains(out, want) {
			t.Errorf("jm %s: %d %s", args, code, out)
		}
	}
	runJM(t, "set", "host", "box", "--jm", "/opt/jm")
	// The ssh stand-in fails, so the host shows as unreachable with the reason.
	t.Setenv("JM_SSH", "false")
	out, _ := runJM(t, "get", "host")
	if !hasRow(out, []string{"NAME", "SSH", "JM", "HOME", "VERSION"}) || !hasRow(out, []string{"box", "me@box", "/opt/jm", "/srv/jm", "<unreachable>"}) {
		t.Errorf("get host:\n%s", out)
	}
	if out, code := runJM(t, "delete", "host", "box"); code != 0 {
		t.Fatal(out)
	}
	if out, _ := runJM(t, "get", "host"); !strings.Contains(out, "No hosts found.") {
		t.Errorf("after delete: %s", out)
	}
}

// TestRemoteHost runs jm "on a remote host" through a stand-in ssh that
// executes the remote command locally with a freshly built jm, so the whole
// path is real: saved host, ssh command line, login shell, jm api.
func TestRemoteHost(t *testing.T) {
	if testing.Short() {
		t.Skip("builds jm")
	}
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "jm"), "github.com/jalalarm/jalalarm/cmd/jm")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	// ssh [-t|-o BatchMode=yes] -- dest 'remote command': run the command with sh.
	fake := filepath.Join(bin, "fake-ssh")
	os.WriteFile(fake, []byte("#!/bin/sh\nfor a; do last=$a; done\nexec sh -c \"$last\"\n"), 0o755)
	t.Setenv("JM_SSH", fake)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SHELL", "/bin/sh")

	local := filepath.Join(t.TempDir(), "local")
	remote := filepath.Join(t.TempDir(), "remote")
	t.Setenv("JALALARM_HOME", local)
	if out, code := runJM(t, "create", "host", "box", "--ssh", "me@box", "--home-dir", remote); code != 0 {
		t.Fatal(out)
	}
	// CLI over the host: the context is created in the remote home only.
	if out, code := runJM(t, "--host", "box", "create", "ctx", "org", "--remote", "github:acme"); code != 0 {
		t.Fatalf("remote create: %s", out)
	}
	if _, err := os.Stat(filepath.Join(remote, "contexts", "org.yaml")); err != nil {
		t.Errorf("context not created on the remote home: %v", err)
	}
	if out, _ := runJM(t, "get", "ctx"); !strings.Contains(out, "No contexts found.") {
		t.Errorf("context leaked into the local home: %s", out)
	}
	if out, _ := runJM(t, "get", "host"); !hasRow(out, []string{"box", "me@box", "<none>", remote, jm.Version}) {
		t.Errorf("get host:\n%s", out)
	}

	// The GUI's path: jm api over ssh.
	h, _ := (&jm.Home{Dir: local}).LookupHost("box")
	ctx := context.Background()
	rh, err := jm.Connect(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	defer rh.Close()
	var snap jm.Snapshot
	if err := rh.Call(ctx, "Snapshot", jm.Empty{}, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Home != remote || len(snap.Contexts) != 1 || snap.Contexts[0].Name != "org" {
		t.Errorf("remote snapshot: %+v", snap)
	}
	if err := rh.Call(ctx, "DeleteContext", jm.NameParams{Name: "org"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := rh.Call(ctx, "DeleteContext", jm.NameParams{Name: "org"}, nil); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("second delete: %v", err)
	}
	rh.Close()
	if err := rh.Call(ctx, "Version", jm.Empty{}, nil); err == nil {
		t.Error("call after close")
	}

	// A host whose jm is missing fails with the reason.
	bad := &jm.Host{Name: "bad", SSH: "me@bad", JM: "/nonexistent/jm"}
	if _, err := jm.Connect(ctx, bad); err == nil || !strings.Contains(err.Error(), "bad:") {
		t.Errorf("connect to a broken host: %v", err)
	}
}
