package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestImageCommands(t *testing.T) {
	t.Setenv("JALALARM_HOME", filepath.Join(t.TempDir(), "h"))
	for _, s := range []struct {
		args string
		code int
		want string
	}{
		{"create image go", 1, "missing container image"},
		{"create image go --template acme/go", 1, "must start with its registry"},
		{"create image go --template docker.io/acme/go:1", 0, "created"},
		{"create image go --template docker.io/acme/go:1", 1, "jm set image"},
		{"set image go", 1, "nothing to change"},
		{"set image go --agent codex", 0, "keep their sandbox"},
		{"set image claude --template docker.io/acme/go:1", 1, "stock image"},
		{"get images", 0, "docker.io/acme/go:1"},
		{"get image go", 0, "codex"},
		{"get image shell", 0, "<stock>"},
		{"get image nope", 1, "no image"},
		{"delete image go", 0, "deleted"},
		{"delete image claude", 1, "cannot be deleted"},
		{"set image go --agent codex", 1, "no image"},
	} {
		out, code := runJM(t, strings.Fields(s.args)...)
		if code != s.code || !strings.Contains(out, s.want) {
			t.Errorf("jm %s: exit %d, want %q in:\n%s", s.args, code, s.want, out)
		}
	}
}
