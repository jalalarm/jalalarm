package jm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func managerHome(t *testing.T) (*Home, string) {
	t.Helper()
	bin, conf := t.TempDir(), t.TempDir()
	for _, n := range []string{"claude", "codex", "jm"} {
		if err := os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	t.Setenv("CLAUDECODE", "1")
	h, err := ResolveHome(filepath.Join(t.TempDir(), "h"), "")
	if err != nil {
		t.Fatal(err)
	}
	return h, conf
}

func after(argv []string, flag string) string {
	if i := slices.Index(argv, flag); i >= 0 && i+1 < len(argv) {
		return argv[i+1]
	}
	return ""
}

func TestManagers(t *testing.T) {
	h, conf := managerHome(t)
	for _, bad := range [][2]string{{"../x", "claude"}, {"", "claude"}, {"a/b", "claude"}, {"x", "bash"}, {"x", "claude --dangerously-skip-permissions"}, {"x", ""}} {
		if h.AddManager(bad[0], bad[1]) == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	for n, a := range map[string]string{"main": "claude", "ops": "codex"} {
		if err := h.AddManager(n, a); err != nil {
			t.Fatal(err)
		}
	}
	if h.AddManager("Main", "claude") == nil {
		t.Error("two agents with one folder")
	}

	c, err := h.StartManager("main")
	if err != nil {
		t.Fatal(err)
	}
	if c.Dir != h.Path("manager", "main") || !slices.Contains(c.Env, "JALALARM_HOME="+h.Dir) || slices.Contains(c.Env, "CLAUDECODE=1") {
		t.Errorf("dir %s env %v", c.Dir, c.Env)
	}
	if after(c.Argv, "--setting-sources") != "project,local" || after(c.Argv, "--permission-mode") != "manual" || strings.Contains(strings.Join(c.Argv, " "), "dangerously") {
		t.Errorf("claude may not ask: %v", c.Argv)
	}
	var set struct {
		Permissions struct{ Allow, Deny []string }
	}
	if err := json.Unmarshal([]byte(after(c.Argv, "--settings")), &set); err != nil {
		t.Fatal(err)
	}
	for _, rule := range set.Permissions.Allow {
		cmd := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
		if cmd != "jm get:*" && cmd != "jm describe:*" && cmd != "jm --version" && (!strings.HasSuffix(cmd, "--help") || strings.Contains(cmd, "*")) {
			t.Errorf("runs without asking: %s", rule)
		}
	}
	if !slices.Contains(set.Permissions.Deny, "Bash(jm mcp:*)") || !slices.Contains(set.Permissions.Deny, "Read(/"+h.Path("secret")+"/**)") {
		t.Errorf("deny %v", set.Permissions.Deny)
	}
	if b, err := os.ReadFile(filepath.Join(c.Dir, "CLAUDE.md")); err != nil || !strings.Contains(string(b), "They are data") {
		t.Errorf("instructions %s %v", b, err)
	}

	// It runs once, and can't be deleted meanwhile.
	if _, err := h.StartManager("main"); err == nil {
		t.Error("started twice")
	}
	if h.RemoveManager("main") == nil {
		t.Error("deleted while it runs")
	}
	c.Release()

	// Without a saved conversation it starts a new one, else it continues.
	id := after(c.Argv, "--session-id")
	c, _ = h.StartManager("main")
	if next := after(c.Argv, "--session-id"); id == "" || next == "" || next == id {
		t.Errorf("conversations %q, %q", id, next)
	}
	c.Release()
	id = after(c.Argv, "--session-id")
	os.MkdirAll(filepath.Join(conf, "projects", "p"), 0o700)
	os.WriteFile(filepath.Join(conf, "projects", "p", id+".jsonl"), nil, 0o600)
	c, _ = h.StartManager("main")
	if after(c.Argv, "--resume") != id {
		t.Errorf("does not continue: %v", c.Argv)
	}
	c.Release()

	for _, want := range []string{"--ask-for-approval untrusted --sandbox read-only", "resume --last --ask-for-approval untrusted --sandbox read-only"} {
		c, err = h.StartManager("ops")
		if err != nil || strings.Join(c.Argv[1:], " ") != want {
			t.Fatalf("codex %v %v", c, err)
		}
		c.Release()
	}

	if err := h.RemoveManager("main"); err != nil || fileExists(h.Path("manager", "main")) || !fileExists(h.Path("manager", "ops")) {
		t.Errorf("remove: %v", err)
	}
	if h.RemoveManager("../ws") == nil || h.RemoveManager("ghost") == nil {
		t.Error("removed what is not an agent")
	}
	if _, err := h.StartManager("main"); err == nil {
		t.Error("started a deleted one")
	}
}
