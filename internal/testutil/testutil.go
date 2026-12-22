// Package testutil has helpers shared by unit and e2e tests: a local git
// server that stands in for GitHub/GitLab, and fake gh and glab CLIs.
package testutil

import (
	"fmt"
	"io"
	"net"
	"net/http"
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

// NoLogins puts a gh and a glab on PATH that are not logged in anywhere, so
// tests never use the developer's own logins.
func NoLogins(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	for _, n := range []string{"gh", "glab"} {
		script(t, bin, n, "echo 'You are not logged into any hosts' >&2; exit 1")
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func script(t testing.TB, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// CompanyServer is a private Git server at a made-up host. It accepts only
// https with the login that a fake gh or glab on PATH hands to git.
type CompanyServer struct {
	*GitServer
	Host, Log string // Log has the tool's arguments, a line per call
	dir       string
}

// NewCompanyServer starts one; tool is gh or glab, repos the JSON it answers
// to every list. LogOut and Break change what the tool says.
func NewCompanyServer(t *testing.T, host, tool, repos string) *CompanyServer {
	t.Helper()
	g := NewGitServer(t)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me" || p != "s3cret" {
			w.Header().Set("WWW-Authenticate", "Basic realm=git")
			http.Error(w, "login needed", http.StatusUnauthorized)
			return
		}
		g.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(secure.Close)
	// A proxy leads git from the made-up host to the server above.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != host+":443" {
			http.Error(w, "unexpected "+r.Method+" "+r.Host, http.StatusBadGateway)
			return
		}
		to, err := net.Dial("tcp", secure.Listener.Addr().String())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		from, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			to.Close()
			return
		}
		io.WriteString(from, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { io.Copy(to, from); to.Close() }()
		go func() { io.Copy(from, to); from.Close() }()
	}))
	t.Cleanup(proxy.Close)
	c := &CompanyServer{GitServer: g, Host: host, dir: t.TempDir()}
	c.Log = filepath.Join(c.dir, "log")
	WriteFile(t, filepath.Join(c.dir, "repos.json"), repos)
	script(t, c.dir, tool, `cd "`+c.dir+`"
echo "$*" >> log
[ -n "$GH_HOST" ] && echo "GH_HOST=$GH_HOST" >> log
if [ -f broken ]; then echo "dial tcp: lookup `+host+`: no such host" >&2; exit 1; fi
if [ -f loggedout ]; then echo "`+host+` has not been authenticated" >&2; exit 1; fi
case "$*" in
  "auth status --hostname `+host+`") ;;
  "auth status"*) echo "not logged in there" >&2; exit 1 ;;
  "auth git-credential get") echo username=me; echo password=s3cret ;;
  "auth git-credential"*) ;;
  "api --hostname `+host+` --method GET "*) for a; do :; done
    [ -f slow ] && sleep 2
    f="files/$(echo "$a" | tr "/?" "__")"
    if [ -f "$f" ]; then cat "$f"; else echo '{"message":"404 Not found"}'; echo "glab: 404 Not found (HTTP 404)" >&2; exit 1; fi ;;
  "api --hostname `+host+` user") echo '{"login":"me"}' ;;
  "api --hostname `+host+` groups?"*) echo '[{"full_path":"team/apps"},{"full_path":"mobile"},{"full_path":"team"}]' ;;
  "api --hostname `+host+` user/orgs?"*) echo '[{"login":"tools"},{"login":"acme"}]' ;;
  "api --hostname `+host+` "*"archived=true"*"&page=1") cat archived.json 2>/dev/null || echo '[]' ;;
  "api --hostname `+host+` "*"&page=1"|"repo list "*) cat repos.json ;;
  "api --hostname `+host+` "*"&page="*) all="$*"; cat "repos-${all##*&page=}.json" 2>/dev/null || echo '[]' ;;
  "pr view"*) exit 1 ;;
  "pr create"*) echo "https://`+host+`/pull/7" ;;
  "mr create"*) echo "https://`+host+`/-/merge_requests/7" ;;
  *) echo "fake `+tool+`: unsupported $*" >&2; exit 2 ;;
esac`)
	t.Setenv("PATH", c.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for k, v := range map[string]string{
		"GIT_CONFIG_COUNT": "2",
		"GIT_CONFIG_KEY_0": "http.https://" + host + ".proxy", "GIT_CONFIG_VALUE_0": proxy.URL,
		"GIT_CONFIG_KEY_1": "http.https://" + host + ".sslVerify", "GIT_CONFIG_VALUE_1": "false",
		"GIT_SSH_COMMAND": "false", // ssh must not be used
	} {
		t.Setenv(k, v)
	}
	return c
}

func (c *CompanyServer) flag(t testing.TB, name string, on bool) {
	t.Helper()
	p := filepath.Join(c.dir, name)
	if on {
		WriteFile(t, p, "")
	} else if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
}

// LogOut makes the tool say it has no login; Break, that the server is
// unreachable.
func (c *CompanyServer) LogOut(t testing.TB, on bool) { t.Helper(); c.flag(t, "loggedout", on) }
func (c *CompanyServer) Break(t testing.TB, on bool)  { t.Helper(); c.flag(t, "broken", on) }

// Slow makes package downloads take two seconds.
func (c *CompanyServer) Slow(t testing.TB, on bool) { t.Helper(); c.flag(t, "slow", on) }

// SetArchived sets the archived repos a GitLab server lists.
func (c *CompanyServer) SetArchived(t testing.TB, repos string) {
	t.Helper()
	WriteFile(t, filepath.Join(c.dir, "archived.json"), repos)
}

// SetPackage adds a file to the package registry, by its API path.
func (c *CompanyServer) SetPackage(t testing.TB, path, content string) {
	t.Helper()
	WriteFile(t, filepath.Join(c.dir, "files", strings.NewReplacer("/", "_", "?", "_").Replace(path)), content)
}

// SetPage changes a page of the list.
func (c *CompanyServer) SetPage(t testing.TB, page int, repos string) {
	t.Helper()
	name := "repos.json"
	if page > 1 {
		name = fmt.Sprintf("repos-%d.json", page)
	}
	WriteFile(t, filepath.Join(c.dir, name), repos)
}
