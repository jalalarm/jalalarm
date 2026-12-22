package jm

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Sessions are tmux sessions inside the sandbox; each process is a window.
// The sandbox keeps them alive after jm exits or the terminal closes.

// SessionInfo describes one tmux session.
type SessionInfo struct {
	Name     string
	Windows  int
	Attached bool
}

func (m *Manager) ensureTmux(ctx context.Context, w *Workspace) error {
	if _, err := m.Engine.Output(ctx, w.Sandbox, ExecOpts{}, "sh", "-c", "command -v tmux"); err == nil {
		return nil
	}
	m.logf("installing tmux in the sandbox ...")
	install := "if command -v apt-get >/dev/null; then (apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tmux); " +
		"elif command -v apk >/dev/null; then apk add --no-cache tmux; " +
		"elif command -v dnf >/dev/null; then dnf install -y tmux; else exit 1; fi"
	if _, err := m.Engine.Output(ctx, w.Sandbox, ExecOpts{User: "root"}, "sh", "-c", install); err != nil {
		return fmt.Errorf("tmux is not in the sandbox image and could not be installed: %v", err)
	}
	return nil
}

func (m *Manager) hasSession(ctx context.Context, w *Workspace, s string) bool {
	_, err := m.Engine.Output(ctx, w.Sandbox, ExecOpts{}, "tmux", "has-session", "-t", "="+s)
	return err == nil
}

// RunOpts are the options of jm run.
type RunOpts struct {
	Detach bool
	Dir    string // relative to the workspace folder
}

// Run starts argv as a new window of session (creating it), then attaches.
func (m *Manager) Run(ctx context.Context, w *Workspace, session string, argv []string, o RunOpts) error {
	if err := validName("session", session); err != nil {
		return err
	}
	if len(argv) == 0 {
		return fmt.Errorf("no command: jm run %s -w %s -- claude", session, w.Name)
	}
	if err := m.ensureTmux(ctx, w); err != nil {
		return err
	}
	dir := m.WSDir(w.Slug)
	if o.Dir != "" {
		if strings.Contains(o.Dir, "..") || strings.HasPrefix(o.Dir, "/") {
			return fmt.Errorf("--dir must be a folder inside the workspace")
		}
		dir += "/" + o.Dir
	}
	// A missing command would end a new session at once; say so up front.
	if !strings.Contains(argv[0], "/") || strings.HasPrefix(argv[0], "/") {
		if _, err := m.Engine.Output(ctx, w.Sandbox, ExecOpts{}, "sh", "-c", `command -v -- "$1"`, "sh", argv[0]); err != nil {
			return fmt.Errorf("%s: command not found in the sandbox", argv[0])
		}
	}
	existed := m.hasSession(ctx, w, session)
	var tmux []string
	if existed {
		tmux = []string{"tmux", "new-window", "-t", "=" + session + ":", "-c", dir}
	} else {
		tmux = []string{"tmux", "new-session", "-d", "-s", session, "-c", dir}
	}
	opts := ExecOpts{}
	args := append(append(tmux, "--"), argv...)
	if filepath.Base(argv[0]) == "claude" {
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
	if _, err := m.Engine.Output(ctx, w.Sandbox, opts, args...); err != nil {
		return err
	}
	if !existed && !m.hasSession(ctx, w, session) {
		return fmt.Errorf("%s exited right away, so session %q ended (try it in a shell: jm run sh -w %s -- bash)", argv[0], session, w.Name)
	}
	if o.Detach {
		return nil
	}
	return m.Attach(ctx, w, session, "")
}

// Attach connects the terminal to a session (optionally to one window).
func (m *Manager) Attach(ctx context.Context, w *Workspace, session, window string) error {
	if !m.hasSession(ctx, w, session) {
		return fmt.Errorf("no session %q in %s (list them: jm get session -w %s)", session, w.Name, w.Name)
	}
	if window != "" {
		if _, err := strconv.Atoi(window); err != nil {
			return fmt.Errorf("window must be a number")
		}
		if _, err := m.Engine.Output(ctx, w.Sandbox, ExecOpts{}, "tmux", "select-window", "-t", "="+session+":"+window); err != nil {
			return err
		}
	}
	return m.Engine.Exec(ctx, w.Sandbox, ExecOpts{Interactive: true}, "tmux", "attach-session", "-t", "="+session)
}

// Terminate kills a session and all its processes.
func (m *Manager) Terminate(ctx context.Context, w *Workspace, session string) error {
	if !m.hasSession(ctx, w, session) {
		return fmt.Errorf("no session %q in %s (list them: jm get session -w %s)", session, w.Name, w.Name)
	}
	_, err := m.Engine.Output(ctx, w.Sandbox, ExecOpts{}, "tmux", "kill-session", "-t", "="+session)
	return err
}

// Sessions lists the tmux sessions in the sandbox.
func (m *Manager) Sessions(ctx context.Context, w *Workspace) ([]SessionInfo, error) {
	out, err := m.Engine.Output(ctx, w.Sandbox, ExecOpts{}, "sh", "-c",
		`tmux list-sessions -F '#{session_name} #{session_windows} #{session_attached}' 2>/dev/null || true`)
	if err != nil {
		return nil, err
	}
	var res []SessionInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		n, _ := strconv.Atoi(f[1])
		a, _ := strconv.Atoi(f[2])
		res = append(res, SessionInfo{Name: f[0], Windows: n, Attached: a > 0})
	}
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
