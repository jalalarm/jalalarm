package jm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// jm stores no logins for Git servers. It uses the ones of gh (GitHub) and
// glab (GitLab) on this computer: to list repos, to open pull and merge
// requests, and, as git's credential helper, to clone, fetch and push.

// Server is a Git server a context offers repos from.
type Server struct {
	Host  string `yaml:"host" json:"host"`
	Type  string `yaml:"type" json:"type"`             // gitlab | github
	Group string `yaml:"group,omitempty" json:"group"` // GitLab group or GitHub owner; empty: every repo the user is a member of
	// Archived offers archived repos too. It is Context.Archived, set when the
	// context is loaded or saved.
	Archived bool `yaml:"-" json:"-"`
}

func (s Server) String() string {
	if s.Group == "" {
		return s.Host
	}
	return s.Host + "/" + s.Group
}

// has reports whether a repo path is in the server's group.
func (s Server) has(full string) bool {
	return s.Group == "" || strings.HasPrefix(strings.ToLower(full), strings.ToLower(s.Group)+"/")
}

var hostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$`)

// ParseServer reads a server address as a user gives it: gl.company.com,
// gl.company.com/team or https://gl.company.com/team. The type is empty
// unless the host tells it.
func ParseServer(addr string) (Server, error) {
	a := strings.TrimSpace(addr)
	a = strings.TrimPrefix(strings.TrimPrefix(a, "https://"), "http://")
	host, group, _ := strings.Cut(a, "/")
	s := Server{Host: strings.ToLower(host), Group: strings.Trim(group, "/")}
	if !hostRe.MatchString(s.Host) {
		return Server{}, fmt.Errorf("invalid server %q: give an address like gl.company.com or gl.company.com/team", addr)
	}
	if s.Group != "" && (!repoPath.MatchString(s.Group) || hasDotDot(s.Group) || strings.HasPrefix(s.Group, "-")) {
		return Server{}, fmt.Errorf("invalid group %q of server %s", s.Group, s.Host)
	}
	s.Type = publicType(s.Host)
	return s, nil
}

// publicType is the type of a host whose name tells it, or "".
func publicType(host string) string {
	switch {
	case host == "github.com" || strings.HasSuffix(host, ".ghe.com"):
		return "github"
	case host == "gitlab.com":
		return "gitlab"
	}
	return ""
}

// check normalizes a server and refuses one jm could not use.
func (s Server) check() (Server, error) {
	addr := s.Host
	if g := strings.Trim(strings.TrimSpace(s.Group), "/"); g != "" {
		addr = strings.TrimRight(strings.TrimSpace(addr), "/") + "/" + g
	}
	out, err := ParseServer(addr)
	if err != nil {
		return Server{}, err
	}
	if out.Type == "" {
		out.Type = s.Type
	}
	if serverTool(out.Type) == "" {
		return Server{}, fmt.Errorf("server %s: say whether it is GitLab or GitHub (type gitlab or github)", out.Host)
	}
	if out.Type == "github" && strings.Contains(out.Group, "/") {
		return Server{}, fmt.Errorf("server %s: a GitHub owner has no subgroups: %q", out.Host, out.Group)
	}
	return out, nil
}

// serverTool is the command-line tool for a server type, or "".
func serverTool(typ string) string {
	switch typ {
	case "github":
		return "gh"
	case "gitlab":
		return "glab"
	}
	return ""
}

func toolInstalled(name string) bool { return strings.ContainsRune(ToolPath(name), os.PathSeparator) }

// toolEnv keeps gh and glab from asking questions or adding noise.
var toolEnv = []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GLAB_NO_PROMPT=1", "GLAB_CHECK_UPDATE=false", "NO_COLOR=1"}

func (m *Manager) tool(ctx context.Context, name string, env []string, args ...string) (string, error) {
	return m.R.Output(ctx, Cmd{Name: name, Dir: m.Home.Dir, Env: append(append([]string{}, toolEnv...), env...), Args: args})
}

// States of a server's login.
const (
	LoginOK      = "ok"
	LoginNeeded  = "login"   // not logged in, or the login expired
	LoginNoTool  = "missing" // gh or glab is not installed
	LoginError   = "error"   // logged in, but the server did not answer
	LoginUnknown = "unknown" // GitLab or GitHub? no tool is logged in to it
)

// ServerStatus says whether this computer is logged in to a server.
type ServerStatus struct {
	Host    string `json:"host"`
	Type    string `json:"type"`
	Tool    string `json:"tool"`
	State   string `json:"state"`
	User    string `json:"user"`
	Detail  string `json:"detail"`  // what went wrong
	Command string `json:"command"` // what to run in a terminal to fix it
}

const statusTTL = time.Minute

type statusCache struct {
	mu sync.Mutex
	m  map[string]cachedStatus
}

type cachedStatus struct {
	st ServerStatus
	at time.Time
}

// ServerLogin reports the login of a server, remembered for a minute. With an
// empty type it finds out which tool is logged in to the host.
func (m *Manager) ServerLogin(ctx context.Context, host, typ string, refresh bool) ServerStatus {
	if t := publicType(host); t != "" {
		typ = t
	}
	if !hostRe.MatchString(host) {
		return ServerStatus{Host: host, Type: typ, State: LoginError, Detail: "invalid server address"}
	}
	if typ == "" {
		for _, t := range []string{"gitlab", "github"} {
			// Only a tool that knows the host counts, even if it can't reach it now.
			if st := m.ServerLogin(ctx, host, t, refresh); st.State == LoginOK || st.State == LoginError {
				return st
			}
		}
		return ServerStatus{Host: host, State: LoginUnknown}
	}
	key := typ + " " + host
	m.logins.mu.Lock()
	c, ok := m.logins.m[key]
	m.logins.mu.Unlock()
	if ok && !refresh && time.Since(c.at) < statusTTL {
		return c.st
	}
	st := m.checkLogin(ctx, host, typ)
	m.logins.mu.Lock()
	if m.logins.m == nil {
		m.logins.m = map[string]cachedStatus{}
	}
	m.logins.m[key] = cachedStatus{st, time.Now()}
	m.logins.mu.Unlock()
	return st
}

var netErrRe = regexp.MustCompile(`(?i)timeout|timed out|deadline|dial |no such host|could not resolve|connection|network|unreachable|certificate|x509|tls:|error connecting|status code 5\d\d|HTTP 5\d\d|keyring|keychain`)

func (m *Manager) checkLogin(ctx context.Context, host, typ string) ServerStatus {
	st := ServerStatus{Host: host, Type: typ, Tool: serverTool(typ)}
	if st.Tool == "" {
		st.State = LoginUnknown
		return st
	}
	if !toolInstalled(st.Tool) {
		st.State, st.Command = LoginNoTool, "brew install "+st.Tool
		return st
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	fail := func(out string, err error) ServerStatus {
		msg := strings.TrimSpace(errDetail(err) + " " + out)
		if ctx.Err() != nil || netErrRe.MatchString(msg) {
			st.State, st.Detail = LoginError, msg
		} else {
			st.State, st.Command = LoginNeeded, st.Tool+" auth login --hostname "+host
		}
		return st
	}
	// auth status comes first: it refuses a host the tool has no login for
	// without contacting it, so no token from the environment goes there.
	if out, err := m.tool(ctx, st.Tool, nil, "auth", "status", "--hostname", host); err != nil {
		return fail(out, err)
	}
	out, err := m.tool(ctx, st.Tool, nil, "api", "--hostname", host, "user")
	if err != nil {
		return fail("", err)
	}
	var u struct{ Login, Username string }
	if err := json.Unmarshal([]byte(out), &u); err != nil || u.Login+u.Username == "" {
		st.State, st.Detail = LoginError, "the server's answer is not that of a "+typeLabel(typ)+" server"
		return st
	}
	st.State, st.User = LoginOK, u.Login+u.Username
	return st
}

func typeLabel(typ string) string {
	if typ == "gitlab" {
		return "GitLab"
	}
	return "GitHub"
}

// errDetail is what a failed tool printed, on one line, else the error
// itself. glab pads its errors into a box headed ERROR.
func errDetail(err error) string {
	var ce *CmdError
	if !errors.As(err, &ce) || ce.Stderr == "" {
		return err.Error()
	}
	words := strings.Fields(ce.Stderr)
	if len(words) > 1 && words[0] == "ERROR" {
		words = words[1:]
	}
	return strings.Join(words, " ")
}

// Problem says in one line what keeps a server from working, or "".
func (st ServerStatus) Problem() string {
	switch st.State {
	case LoginNeeded:
		return fmt.Sprintf("%s: not logged in; run `%s`", st.Host, st.Command)
	case LoginNoTool:
		return fmt.Sprintf("%s: %s is not installed; run `%s`", st.Host, st.Tool, st.Command)
	case LoginUnknown:
		return st.Host + ": GitLab or GitHub? No tool is logged in to it"
	case LoginError:
		return st.Host + ": " + st.Detail
	}
	return ""
}

// ServerCommand is what to run in a terminal to install a server's tool or
// to log in with it. The tool asks its own questions there.
func ServerCommand(host, typ, action string) ([]string, error) {
	if !hostRe.MatchString(host) {
		return nil, fmt.Errorf("invalid server %q", host)
	}
	if t := publicType(host); t != "" {
		typ = t
	}
	tool := serverTool(typ)
	if tool == "" {
		return nil, fmt.Errorf("server %s: say whether it is GitLab or GitHub", host)
	}
	switch action {
	case "install":
		if !toolInstalled("brew") {
			return nil, fmt.Errorf("Homebrew is not installed; install %s yourself: %s", tool,
				map[string]string{"gh": "https://cli.github.com", "glab": "https://gitlab.com/gitlab-org/cli"}[tool])
		}
		return []string{ToolPath("brew"), "install", tool}, nil
	case "login":
		if !toolInstalled(tool) {
			return nil, fmt.Errorf("%s is not installed", tool)
		}
		args := []string{ToolPath(tool), "auth", "login", "--hostname", host}
		if tool == "gh" {
			args = append(args, "--git-protocol", "https")
		}
		return args, nil
	}
	return nil, fmt.Errorf("unknown action %q", action)
}

// loginEnv makes host git use the gh or glab login of a source's server: ssh
// addresses of the host become https, with the tool as credential helper. It
// is empty when no tool is logged in there; git then works as it is set up.
func (m *Manager) loginEnv(ctx context.Context, s RepoSource) []string {
	if s.Kind != "remote" {
		return nil
	}
	st := m.ServerLogin(ctx, s.Host, s.Provider, false)
	if st.State != LoginOK && st.State != LoginError {
		return nil
	}
	base := "https://" + s.Host
	helper := "!'" + strings.ReplaceAll(ToolPath(st.Tool), "'", `'\''`) + "' auth git-credential"
	return gitConfigEnv(
		"url."+base+"/.insteadOf", "git@"+s.Host+":",
		"url."+base+"/.insteadOf", "ssh://git@"+s.Host+"/",
		"credential."+base+".helper", "", // only the helper below, not the user's others
		"credential."+base+".helper", helper,
	)
}

// gitConfigEnv passes git settings (key, value, ...) through the environment,
// after those already there.
func gitConfigEnv(kv ...string) []string {
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	env := []string{"GIT_CONFIG_COUNT=" + strconv.Itoa(n+len(kv)/2)}
	for i := 0; i+1 < len(kv); i += 2 {
		k := strconv.Itoa(n + i/2)
		env = append(env, "GIT_CONFIG_KEY_"+k+"="+kv[i], "GIT_CONFIG_VALUE_"+k+"="+kv[i+1])
	}
	return env
}
