package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/pkg/jm"
)

func TestRulesCommands(t *testing.T) {
	t.Setenv("JALALARM_HOME", filepath.Join(t.TempDir(), "h"))
	runJM(t, "create", "ctx", "org")
	runJM(t, "create", "ws", "shop", "-c", "org")
	for _, target := range []string{"ws/shop", "ctx/org"} {
		if out, code := runJM(t, "set", "rules", target, "--approve", "team/lib-*", "--approve", "team/api", "--deny", "*-secrets"); code != 0 {
			t.Fatal(out)
		}
		runJM(t, "set", "rules", target, "--approve", "team/api", "--approve-read", "team/**")
		out, _ := runJM(t, "get", "rules", target)
		if strings.Contains(out, "lib-*") || strings.Join(strings.Fields(out), " ") !=
			"OF RULE MASK "+target+" approve team/api "+target+" approve-read team/** "+target+" deny *-secrets" {
			t.Errorf("rules of %s:\n%s", target, out)
		}
	}
	runJM(t, "set", "rules", "ws/shop", "--approve", "", "--approve-read", "", "--deny", "")
	if out, _ := runJM(t, "get", "rules"); strings.Contains(out, "ws/shop") || !strings.Contains(out, "ctx/org") {
		t.Errorf("not emptied, or the context changed too:\n%s", out)
	}
	for _, bad := range [][]string{{"ws/shop"}, {"shop", "--deny", "x"}, {"ws/", "--deny", "x"}, {"ws/ghost", "--deny", "x"}, {"ws/shop", "--deny", "a//b"}} {
		if out, code := runJM(t, append([]string{"set", "rules"}, bad...)...); code == 0 {
			t.Errorf("accepted %v: %s", bad, out)
		}
	}
}

func TestManageCommand(t *testing.T) {
	home, bin := filepath.Join(t.TempDir(), "h"), t.TempDir()
	t.Setenv("JALALARM_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\npwd; echo \"$JALALARM_HOME $*\"\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "jm"), []byte("#!/bin/sh\necho jm version old\n"), 0o755)
	out, code := runJM(t, "manage")
	for _, s := range []string{filepath.Join("h", "manager", "main"), home + " --setting-sources project,local --permission-mode manual", "which is version old"} {
		if code != 0 || !strings.Contains(out, s) {
			t.Errorf("missing %q: %s", s, out)
		}
	}
	if out, _ := runJM(t, "get", "manager"); !strings.Contains(out, "main") || !strings.Contains(out, "claude") {
		t.Error(out)
	}
	for _, bad := range [][]string{{"main", "--agent", "codex"}, {"x", "--agent", "bash"}, {"../x"}} {
		if out, code := runJM(t, append([]string{"manage"}, bad...)...); code == 0 {
			t.Errorf("accepted %v: %s", bad, out)
		}
	}
	if out, code := runJM(t, "delete", "manager", "main"); code != 0 {
		t.Error(out)
	}
	if out, _ := runJM(t, "get", "manager"); !strings.Contains(out, "No manager") {
		t.Error(out)
	}
}

// Manager agents read the help of these commands without asking.
func TestManagerHelp(t *testing.T) {
	root := newRoot(&app{})
	for _, path := range jm.ManagerHelp {
		c, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) > 0 || c == root {
			t.Errorf("no command jm %s", path)
		}
	}
}
