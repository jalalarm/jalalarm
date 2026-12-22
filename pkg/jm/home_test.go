package jm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

// TestSplitRunDir opens a home that has run/ instead of secret/ and runtime/.
func TestSplitRunDir(t *testing.T) {
	t.Setenv("JALALARM_HOME", "")
	dir := filepath.Join(t.TempDir(), "home")
	testutil.WriteFile(t, filepath.Join(dir, "home.yaml"), "{}\n")
	for _, n := range []string{"claude-oauth-token", "mcp.token", "mcp.port", "mcp.lock", "mcp.registered", "locks/a.lock"} {
		testutil.WriteFile(t, filepath.Join(dir, "run", n), n)
	}
	old := &Home{Dir: dir}
	held, err := old.TryLock(filepath.Join(dir, "run", "mcp.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	list := func(d string) string {
		es, _ := os.ReadDir(filepath.Join(dir, d))
		var names []string
		for _, e := range es {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	check := func() {
		t.Helper()
		h, err := ResolveHome(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		if s, r := list("secret"), list("runtime"); s != "claude-oauth-token mcp.token" || r != "locks mcp.lock mcp.port mcp.registered" {
			t.Fatalf("secret: %s, runtime: %s", s, r)
		}
		if fileExists(h.Path("run")) {
			t.Error("run is still there")
		}
		if b, _ := os.ReadFile(h.Path("secret", "claude-oauth-token")); string(b) != "claude-oauth-token" {
			t.Errorf("token: %q", b)
		}
		if f, err := h.TryLock(h.Path("runtime", "mcp.lock")); err == nil {
			f.Close()
			t.Error("a held lock was lost")
		}
	}
	check()
	check()

	// An older jm makes the folder again.
	if err := os.MkdirAll(filepath.Join(dir, "run", "locks"), 0o700); err != nil {
		t.Fatal(err)
	}
	check()
}
