// Package testutil has helpers shared by unit and e2e tests: a local git
// server that stands in for GitHub/GitLab, and a fake gh CLI.
package testutil

import (
	"net"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Git runs git in dir with a fixed identity and fails the test on error.
func Git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// NewRepo creates a non-bare repo with one commit on main (or none when empty).
func NewRepo(t testing.TB, dir string, empty bool) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	Git(t, dir, "init", "-q", "-b", "main")
	if !empty {
		WriteFile(t, filepath.Join(dir, "README.md"), "hello\n")
		Git(t, dir, "add", ".")
		Git(t, dir, "commit", "-q", "-m", "init")
	}
	return dir
}

// WriteFile writes a file, creating its folder.
func WriteFile(t testing.TB, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// GitServer serves bare repos over smart HTTP (git http-backend), with push enabled.
type GitServer struct {
	Root string // folder with <owner>/<repo>.git
	URL  string // http://127.0.0.1:port/
	srv  *httptest.Server
}

// NewGitServer starts a server; it stops when the test ends.
func NewGitServer(t testing.TB) *GitServer {
	t.Helper()
	root := t.TempDir()
	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	h := &cgi.Handler{
		Path: filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return &GitServer{Root: root, URL: srv.URL + "/", srv: srv}
}

// AddRepo creates <full>.git on the server with one commit on main and
// returns a working clone the test can use to push "upstream" changes.
func (g *GitServer) AddRepo(t testing.TB, full string) string {
	t.Helper()
	bare := filepath.Join(g.Root, full+".git")
	if err := os.MkdirAll(filepath.Dir(bare), 0o755); err != nil {
		t.Fatal(err)
	}
	Git(t, g.Root, "init", "-q", "--bare", "-b", "main", bare)
	Git(t, bare, "config", "http.receivepack", "true")
	work := filepath.Join(t.TempDir(), filepath.Base(full))
	NewRepo(t, work, false)
	WriteFile(t, filepath.Join(work, "src.txt"), full+"\n")
	Git(t, work, "add", ".")
	Git(t, work, "commit", "-q", "-m", "add "+full)
	Git(t, work, "remote", "add", "origin", g.URL+full+".git")
	Git(t, work, "push", "-q", "origin", "main")
	return work
}

// Branch returns the commit of a branch in a server repo, or "" if missing.
func (g *GitServer) Branch(t testing.TB, full, branch string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(g.Root, full+".git"), "rev-parse", "-q", "--verify", "refs/heads/"+branch).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Env makes host git treat git@github.com:<path> as this server and allows
// plain http for jm. Pass it to jm (os env or a subprocess env).
func (g *GitServer) Env() []string {
	return []string{
		"JM_GIT_PROTOCOLS=ssh:https:http",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=url." + g.URL + ".insteadOf",
		"GIT_CONFIG_VALUE_0=git@github.com:",
	}
}

// SetEnv applies Env to the current process for the test.
func (g *GitServer) SetEnv(t *testing.T) {
	for _, kv := range g.Env() {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
}

// FakeGH installs a fake gh on PATH that logs its args to the returned file
// and answers repo list, pr view (no PR), pr create and pr edit.
func FakeGH(t testing.TB, repoListJSON string) (binDir, logFile string) {
	t.Helper()
	binDir = t.TempDir()
	logFile = filepath.Join(binDir, "gh.log")
	WriteFile(t, filepath.Join(binDir, "repos.json"), repoListJSON)
	script := `#!/bin/sh
printf '%s\n' "$*" >> "` + logFile + `"
case "$1 $2" in
  "repo list") cat "` + filepath.Join(binDir, "repos.json") + `" ;;
  "pr view") exit 1 ;;
  "pr create")
    repo=""; while [ $# -gt 0 ]; do [ "$1" = --repo ] && repo=$2; shift; done
    echo "https://github.com/$repo/pull/7" ;;
  "pr edit") ;;
  *) echo "fake gh: unsupported $*" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return binDir, logFile
}

// ReadLog returns the lines of a fake tool's log.
func ReadLog(t testing.TB, path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}
