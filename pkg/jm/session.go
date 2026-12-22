package jm

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Sessions are tmux sessions inside the sandbox; each process is a window.
// The sandbox keeps them alive after jm exits or the terminal closes.
//
// jm also keeps a record of every window it started, on the host (outside
// the sandbox): a session whose processes have exited, or whose sandbox was
// stopped, stays listed as exited and can be resumed. Claude windows start
// with a known --session-id, so resume reopens that exact conversation.

// SessionInfo describes one session.
type SessionInfo struct {
	Name     string       `json:"name"`
	Windows  int          `json:"windows"` // windows jm knows about, running or not
	Running  int          `json:"running"` // windows whose process is running
	Attached bool         `json:"attached"`
	Created  time.Time    `json:"created"` // zero for a tmux session jm did not start
	Wins     []WindowInfo `json:"wins"`
}

// WindowInfo is one window of a session. Index is tmux's window number
// while it runs (0 when exited); Argv is the command jm started.
type WindowInfo struct {
	Index   int      `json:"index"`
	Name    string   `json:"name"`
	Running bool     `json:"running"`
	Active  bool     `json:"active"`
	Argv    []string `json:"argv,omitempty"`
}

// Status is running while any window runs, else exited.
func (s SessionInfo) Status() string {
	if s.Running == 0 {
		return "exited"
	}
	return "running"
}

// Ready is running/total windows, like kubectl's READY column.
func (s SessionInfo) Ready() string { return fmt.Sprintf("%d/%d", s.Running, s.Windows) }

// SessionRecord is what jm remembers about a session.
type SessionRecord struct {
	Name    string         `yaml:"name"`
	Created time.Time      `yaml:"created"`
	Windows []WindowRecord `yaml:"windows"`
}

// WindowRecord is one process of a session.
type WindowRecord struct {
	Name     string   `yaml:"name"` // tmux window name, unique in the session
	Argv     []string `yaml:"argv"`
	Dir      string   `yaml:"dir"`
	ClaudeID string   `yaml:"claude_id,omitempty"` // conversation to resume
	Exact    bool     `yaml:"exact,omitempty"`     // see RunOpts
	Task     int64    `yaml:"task,omitempty"`      // it works on this task
}

func (m *Manager) sessionPath(ft *Feature, name string) string {
	return filepath.Join(m.metaDir(ft.Slug), "sessions", name+".yaml")
}

func (m *Manager) loadSession(ft *Feature, name string) (*SessionRecord, error) {
	var r SessionRecord
	if err := readYAML(m.sessionPath(ft, name), &r); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

func (m *Manager) sessionRecords(ft *Feature) ([]*SessionRecord, error) {
	ents, err := os.ReadDir(filepath.Join(m.metaDir(ft.Slug), "sessions"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var out []*SessionRecord
	for _, e := range ents {
		if n, ok := strings.CutSuffix(e.Name(), ".yaml"); ok && validName("session", n) == nil {
			if r, err := m.loadSession(ft, n); err == nil && r != nil {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// liveState is what tmux has right now: session -> window names, their
// windows in tmux order, and which sessions have a client attached.
type liveState struct {
	windows  map[string]map[string]bool
	order    map[string][]WindowInfo
	attached map[string]bool
}

func (m *Manager) live(ctx context.Context, ft *Feature) (liveState, error) {
	st := liveState{windows: map[string]map[string]bool{}, order: map[string][]WindowInfo{}, attached: map[string]bool{}}
	out, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "sh", "-c",
		`tmux list-windows -a -F '#{session_name} #{window_index} #{window_name} #{window_active} #{session_attached}' 2>/dev/null || true`)
	if err != nil {
		return st, err
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 5 {
			continue
		}
		sess := f[0]
		if st.windows[sess] == nil {
			st.windows[sess] = map[string]bool{}
		}
		st.windows[sess][f[2]] = true
		idx, _ := strconv.Atoi(f[1])
		st.order[sess] = append(st.order[sess], WindowInfo{Index: idx, Name: f[2], Running: true, Active: f[3] == "1"})
		if n, _ := strconv.Atoi(f[4]); n > 0 {
			st.attached[sess] = true
		}
	}
	return st, nil
}

func (m *Manager) ensureTmux(ctx context.Context, ft *Feature) error {
	if _, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "sh", "-c", "command -v tmux"); err == nil {
		return nil
	}
	m.logf("installing tmux in the sandbox ...")
	install := "if command -v apt-get >/dev/null; then (apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tmux); " +
		"elif command -v apk >/dev/null; then apk add --no-cache tmux; " +
		"elif command -v dnf >/dev/null; then dnf install -y tmux; else exit 1; fi"
	if _, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{User: "root"}, "sh", "-c", install); err != nil {
		return fmt.Errorf("tmux is not in the sandbox image and could not be installed: %v", err)
	}
	return nil
}

func (m *Manager) hasSession(ctx context.Context, ft *Feature, s string) bool {
	_, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "tmux", "has-session", "-t", "="+s)
	return err == nil
}

// RunOpts are the options of jm run.
type RunOpts struct {
	Detach bool
	Dir    string // relative to the feature folder
	Exact  bool   // do not add the permission options of the settings
	Task   int64  // task to give to the agent, see withTask
}

// Run starts argv as a new window of session (creating it), then attaches.
func (m *Manager) Run(ctx context.Context, ft *Feature, session string, argv []string, o RunOpts) error {
	if err := validName("session", session); err != nil {
		return err
	}
	if len(argv) == 0 {
		return fmt.Errorf("no command: jm run %s -f %s -- claude", session, ft.Name)
	}
	if o.Task != 0 {
		if !takesTask(argv) {
			return fmt.Errorf("%s can't be started on a task, only claude and codex", argv[0])
		}
		if _, _, err := m.LoadTask(o.Task); err != nil {
			return err
		}
	}
	dir := m.FeatureDir(ft.Slug)
	if o.Dir != "" {
		if strings.Contains(o.Dir, "..") || strings.HasPrefix(o.Dir, "/") {
			return fmt.Errorf("--dir must be a folder inside the feature")
		}
		dir += "/" + o.Dir
	}
	if err := m.ensureTmux(ctx, ft); err != nil {
		return err
	}
	perms, err := m.Home.claudePermissions()
	if err != nil {
		return err
	}
	// A missing command would end its window at once; say so up front.
	if !strings.Contains(argv[0], "/") || strings.HasPrefix(argv[0], "/") {
		if _, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "sh", "-c", `command -v -- "$1"`, "sh", argv[0]); err != nil {
			return fmt.Errorf("%s: command not found in the sandbox; it has only the agent its feature was created with (%s) and what was installed there", argv[0], ft.Agent)
		}
	}
	unlock, err := m.Home.Lock("feature:" + ft.Slug)
	if err != nil {
		return err
	}
	rec, err := m.loadSession(ft, session)
	if err != nil {
		unlock()
		return err
	}
	if rec == nil {
		rec = &SessionRecord{Name: session, Created: time.Now().UTC()}
	}
	st, err := m.live(ctx, ft)
	if err != nil {
		unlock()
		return err
	}
	win := WindowRecord{Name: windowName(rec, st.windows[session], argv[0]), Argv: argv, Dir: dir, Exact: o.Exact, Task: o.Task}
	if isClaude(argv) {
		win.ClaudeID = claudeSessionID(argv)
	}
	launch, err := m.withTask(ft, win, launchArgv(win, false, perms), false)
	if err == nil && o.Task != 0 {
		err = m.linkTask(o.Task, ft, session) // first: its agent may use it at once
	}
	if err == nil {
		err = m.startWindow(ctx, ft, session, win, launch)
	}
	if err != nil {
		unlock()
		if o.Task != 0 && rec.Windows == nil {
			m.sessionGone(ft.Name, session)
		}
		return err
	}
	rec.Windows = append(rec.Windows, win)
	err = writeYAML(m.sessionPath(ft, session), rec)
	unlock()
	if err != nil {
		return err
	}
	if o.Detach {
		return nil
	}
	return m.Attach(ctx, ft, session, "")
}

// Resume is for closed sessions: it restarts the windows whose processes
// have exited (or whose sandbox was stopped), then attaches. Claude
// windows reopen their conversation with --resume, or start a new one if
// nothing was said yet. A session with nothing
// to restart is an error: attach to it instead.
func (m *Manager) Resume(ctx context.Context, ft *Feature, session string, detach bool) error {
	if err := validName("session", session); err != nil {
		return err
	}
	if err := m.ensureTmux(ctx, ft); err != nil {
		return err
	}
	perms, err := m.Home.claudePermissions()
	if err != nil {
		return err
	}
	unlock, err := m.Home.Lock("feature:" + ft.Slug)
	if err != nil {
		return err
	}
	rec, err := m.loadSession(ft, session)
	if err != nil {
		unlock()
		return err
	}
	st, err := m.live(ctx, ft)
	if err != nil {
		unlock()
		return err
	}
	if rec == nil && st.windows[session] == nil {
		unlock()
		return fmt.Errorf("no session %q in %s (list them: jm get session -f %s)", session, ft.Name, ft.Name)
	}
	n := 0
	if rec != nil {
		for _, win := range rec.Windows {
			if st.windows[session][win.Name] {
				continue
			}
			goesOn := m.hasConversation(ctx, ft, win)
			launch, err := m.withTask(ft, win, launchArgv(win, goesOn, perms), goesOn)
			if err == nil {
				err = m.startWindow(ctx, ft, session, win, launch)
			}
			if err != nil {
				unlock()
				return fmt.Errorf("resume %s: %w", win.Name, err)
			}
			if st.windows[session] == nil {
				st.windows[session] = map[string]bool{}
			}
			st.windows[session][win.Name] = true
			n++
		}
	}
	unlock()
	if n == 0 {
		return fmt.Errorf("session %q is running, nothing to resume; attach with jm attach %s -f %s", session, session, ft.Name)
	}
	m.logf("restarted %d exited window(s) of session %s", n, session)
	if detach {
		return nil
	}
	return m.Attach(ctx, ft, session, "")
}

// hasConversation tells whether claude saved the conversation of a window. It
// saves none before the first message, and then exits when asked to resume it.
func (m *Manager) hasConversation(ctx context.Context, ft *Feature, win WindowRecord) bool {
	if win.ClaudeID == "" {
		return true
	}
	out, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "sh", "-c",
		`ls "${CLAUDE_CONFIG_DIR:-$HOME/.claude}"/projects/*/"$1".jsonl >/dev/null 2>&1 || echo none`, "sh", win.ClaudeID)
	return err != nil || strings.TrimSpace(out) != "none"
}

// startWindow opens one window running argv: a new session if there is
// none, else a new window in it. Claude gets the setup-token over stdin.
func (m *Manager) startWindow(ctx context.Context, ft *Feature, session string, win WindowRecord, argv []string) error {
	var tmux []string
	if m.hasSession(ctx, ft, session) {
		tmux = []string{"tmux", "new-window", "-t", "=" + session + ":", "-n", win.Name, "-c", win.Dir}
	} else {
		tmux = []string{"tmux", "new-session", "-d", "-s", session, "-n", win.Name, "-c", win.Dir}
	}
	opts := ExecOpts{}
	args := append(append(tmux, "--"), argv...)
	if isClaude(argv) {
		tok, err := m.ClaudeToken()
		if err != nil {
			return err
		}
		if tok == "" {
			m.logf("note: no Claude token for this home; run `jm auth claude`, or use /login inside claude")
		} else {
			// The token goes over stdin, never into a host command line (ps
			// shows every user's arguments). Inside the sandbox the agent can
			// read it anyway: that is the accepted cost of a subscription token.
			args = claudeArgs(tmux, argv)
			opts.Stdin = strings.NewReader(tok + "\n")
		}
	}
	if _, err := m.Engine.Output(ctx, ft.Sandbox, opts, args...); err != nil {
		return err
	}
	st, err := m.live(ctx, ft)
	if err != nil {
		return err
	}
	if !st.windows[session][win.Name] {
		return fmt.Errorf("%s exited right away (try it in a shell first: jm run sh -f %s -- bash)", argv[0], ft.Name)
	}
	return nil
}

func isClaude(argv []string) bool { return len(argv) > 0 && filepath.Base(argv[0]) == "claude" }

// claudeSessionID picks the conversation id of a claude window: the one
// given with --session-id or --resume <id>, else a new one. With
// --continue or a bare --resume (picker) the id is not known: "".
func claudeSessionID(argv []string) string {
	for i, a := range argv[1:] {
		next := ""
		if i+2 < len(argv) {
			next = argv[i+2]
		}
		switch {
		case a == "--session-id" && next != "":
			return next
		case strings.HasPrefix(a, "--session-id="):
			return strings.TrimPrefix(a, "--session-id=")
		case (a == "--resume" || a == "-r") && next != "" && !strings.HasPrefix(next, "-"):
			return next
		case strings.HasPrefix(a, "--resume="):
			return strings.TrimPrefix(a, "--resume=")
		case a == "--resume" || a == "-r" || a == "--continue" || a == "-c":
			return ""
		}
	}
	return newUUID()
}

// launchArgv is the command for a window: at first start a claude window
// gets --session-id (unless the user picked a conversation); on resume it
// gets --resume <id> instead of whatever selected the conversation before.
// perms are the permission options for a command that has none itself.
func launchArgv(win WindowRecord, resume bool, perms []string) []string {
	if !isClaude(win.Argv) {
		return win.Argv
	}
	args := win.Argv[1:]
	out := []string{win.Argv[0]}
	if win.ClaudeID != "" {
		rest := stripConversationFlags(args)
		if resume {
			out, args = append(out, "--resume", win.ClaudeID), rest
		} else if len(rest) == len(args) { // else the user chose the conversation
			out = append(out, "--session-id", win.ClaudeID)
		}
	}
	if !win.Exact && len(permissionArgs(args)) == 0 {
		out = append(out, perms...)
	}
	return append(out, args...)
}

func stripConversationFlags(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--session-id", (a == "--resume" || a == "-r") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			i++
		case strings.HasPrefix(a, "--session-id="), strings.HasPrefix(a, "--resume="),
			a == "--resume", a == "-r", a == "--continue", a == "-c":
		default:
			out = append(out, a)
		}
	}
	return out
}

// windowName is a tmux window name from the command, unique in the session.
func windowName(rec *SessionRecord, live map[string]bool, cmd string) string {
	base := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, filepath.Base(cmd))
	if base == "" {
		base = "w"
	}
	taken := map[string]bool{}
	for _, win := range rec.Windows {
		taken[win.Name] = true
	}
	for n := range live {
		taken[n] = true
	}
	name := base
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Attach connects the terminal to a session (optionally to one window).
func (m *Manager) Attach(ctx context.Context, ft *Feature, session, window string) error {
	if !m.hasSession(ctx, ft, session) {
		if rec, _ := m.loadSession(ft, session); rec != nil {
			return fmt.Errorf("session %q has exited; resume it: jm resume %s -f %s", session, session, ft.Name)
		}
		return fmt.Errorf("no session %q in %s (list them: jm get session -f %s)", session, ft.Name, ft.Name)
	}
	if window != "" {
		if _, err := strconv.Atoi(window); err != nil {
			return fmt.Errorf("window must be a number")
		}
		if _, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "tmux", "select-window", "-t", "="+session+":"+window); err != nil {
			return err
		}
	}
	return m.Engine.Exec(ctx, ft.Sandbox, ExecOpts{Interactive: true}, "tmux", "attach-session", "-t", "="+session)
}

// Terminate stops a session's processes and forgets it.
func (m *Manager) Terminate(ctx context.Context, ft *Feature, session string) error {
	if err := validName("session", session); err != nil {
		return err
	}
	rec, _ := m.loadSession(ft, session)
	running := m.hasSession(ctx, ft, session)
	if rec == nil && !running {
		return fmt.Errorf("no session %q in %s (list them: jm get session -f %s)", session, ft.Name, ft.Name)
	}
	if running {
		if _, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "tmux", "kill-session", "-t", "="+session); err != nil {
			return err
		}
	}
	if err := os.Remove(m.sessionPath(ft, session)); err != nil && !os.IsNotExist(err) {
		return err
	}
	m.sessionGone(ft.Name, session)
	return nil
}

// CloseWindow stops one window of a session and forgets it, so resume does
// not bring it back; an exited window is only forgotten. index tells apart
// running windows with the same name (ones opened inside tmux). Closing the
// last window removes the session.
func (m *Manager) CloseWindow(ctx context.Context, ft *Feature, session, name string, index int) error {
	if err := validName("session", session); err != nil {
		return err
	}
	unlock, err := m.Home.Lock("feature:" + ft.Slug)
	if err != nil {
		return err
	}
	defer unlock()
	rec, err := m.loadSession(ft, session)
	if err != nil {
		return err
	}
	st, err := m.live(ctx, ft)
	if err != nil {
		return err
	}
	var same []WindowInfo
	target := -1
	for _, win := range st.order[session] {
		if win.Name == name {
			same = append(same, win)
			if win.Index == index {
				target = index
			}
		}
	}
	if target < 0 && len(same) == 1 {
		target = same[0].Index // tmux renumbered it
	}
	if target < 0 && len(same) > 1 {
		return fmt.Errorf("session %q has %d windows named %q and none is number %d", session, len(same), name, index)
	}
	recorded := -1
	if rec != nil {
		for i, win := range rec.Windows {
			if win.Name == name {
				recorded = i
			}
		}
	}
	if target < 0 && recorded < 0 {
		return fmt.Errorf("no window %q in session %q", name, session)
	}
	if target >= 0 {
		if _, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "tmux", "kill-window", "-t", fmt.Sprintf("=%s:%d", session, target)); err != nil {
			return err
		}
	}
	if recorded < 0 || len(same) > 1 {
		return nil
	}
	rec.Windows = append(rec.Windows[:recorded], rec.Windows[recorded+1:]...)
	if len(rec.Windows) == 0 {
		m.sessionGone(ft.Name, session)
		// Windows opened inside tmux may still run; they stay listed without a record.
		return os.Remove(m.sessionPath(ft, session))
	}
	return writeYAML(m.sessionPath(ft, session), rec)
}

// Sessions lists sessions: the recorded ones (running or exited) plus any
// other tmux session. With sandboxRunning false it does not touch the
// sandbox (exec would start it) and every session counts as exited.
func (m *Manager) Sessions(ctx context.Context, ft *Feature, sandboxRunning bool) ([]SessionInfo, error) {
	recs, err := m.sessionRecords(ft)
	if err != nil {
		return nil, err
	}
	st := liveState{}
	if sandboxRunning {
		if st, err = m.live(ctx, ft); err != nil {
			return nil, err
		}
	}
	var res []SessionInfo
	seen := map[string]bool{}
	for _, r := range recs {
		seen[r.Name] = true
		info := SessionInfo{Name: r.Name, Attached: st.attached[r.Name], Created: r.Created}
		names := map[string]bool{}
		for _, win := range r.Windows {
			names[win.Name] = true
		}
		for n := range st.windows[r.Name] {
			names[n] = true
		}
		info.Windows = len(names)
		info.Running = len(st.windows[r.Name])
		// Running windows in tmux order, then the recorded ones that exited.
		info.Wins = append(info.Wins, st.order[r.Name]...)
		argv := map[string][]string{}
		for _, win := range r.Windows {
			argv[win.Name] = win.Argv
			if !st.windows[r.Name][win.Name] {
				info.Wins = append(info.Wins, WindowInfo{Name: win.Name, Argv: win.Argv})
			}
		}
		for i := range info.Wins {
			if info.Wins[i].Argv == nil {
				info.Wins[i].Argv = argv[info.Wins[i].Name]
			}
		}
		res = append(res, info)
	}
	for name, wins := range st.windows {
		if !seen[name] {
			res = append(res, SessionInfo{Name: name, Windows: len(wins), Running: len(wins), Attached: st.attached[name], Wins: st.order[name]})
		}
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res, nil
}

// claudeArgs wraps a tmux command so a token read from stdin is added as
// -e CLAUDE_CODE_OAUTH_TOKEN=... right after the tmux subcommand.
func claudeArgs(tmux, argv []string) []string {
	script := `IFS= read -r t; sub=$1; shift; exec tmux "$sub" -e "CLAUDE_CODE_OAUTH_TOKEN=$t" "$@"`
	args := []string{"sh", "-c", script, "sh"}
	args = append(args, tmux[1:]...) // drop "tmux"
	args = append(args, "--")
	return append(args, argv...)
}
