package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("JALALARM_HOME", filepath.Join(dir, "h"))
	md := filepath.Join(dir, "sso.md")
	os.WriteFile(md, []byte("# Goal\n\nUse OIDC.\n"), 0o644)
	ok := func(want string, args ...string) {
		t.Helper()
		out, code := runJM(t, args...)
		if code != 0 || !strings.Contains(strings.Join(strings.Fields(out), " "), want) {
			t.Errorf("jm %v: missing %q in\n%s", args, want, out)
		}
	}
	ok("No projects", "get", "project")
	ok("", "create", "ws", "shop")
	ok("project board created", "create", "project", "board", "-w", "shop")
	ok("swimlane 1 created", "create", "swimlane", "Login with SSO", "--project", "board", "--description-file", md)
	ok("task 1 created", "create", "task", "Endpoint", "--swimlane", "1", "--description", "POST /login")
	ok("task 1 saved", "set", "task", "1", "--status", "implement")
	ok("board shop 1 1 0", "get", "projects")
	ok("1 board implement - <none> <none> Endpoint", "get", "task")
	ok("Swimlane 1: Login with SSO # Goal Use OIDC.", "describe", "project", "board")
	ok("Description: POST /login", "describe", "task", "1")
	ok("No tasks", "get", "task", "--waiting")
	ok("saved", "set", "swimlane", "1", "--finished")
	ok("(finished)", "describe", "project", "board")
	ok("No tasks", "get", "task", "--project", "board")
	for _, bad := range [][]string{
		{"create", "project", "x"}, {"create", "swimlane", "x"}, {"create", "task", "x"}, {"create", "task", "x", "--swimlane", "9"},
		{"set", "task", "1"}, {"set", "task", "x", "--status", "test"}, {"set", "task", "1", "--status", "later"}, {"set", "task", "1", "-f", "ghost"},
		{"set", "swimlane", "1", "--description", "a", "--description-file", md}, {"set", "swimlane", "1", "--description-file", md + ".no"},
		{"delete", "ws", "shop"}, {"delete", "task", "9"}, {"get", "task", "--project", "ghost"},
	} {
		if out, code := runJM(t, bad...); code == 0 {
			t.Errorf("accepted %v: %s", bad, out)
		}
	}
	ok("task 1 deleted", "delete", "task", "1")
	ok("swimlane 1 deleted", "delete", "swimlane", "1")
	ok("project board deleted", "delete", "project", "board")
	ok("", "delete", "ws", "shop")
}
