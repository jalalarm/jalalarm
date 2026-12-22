package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is what the frontend calls: Call runs jm in this process.
type App struct {
	ctx   context.Context
	home  *jm.Home
	svc   *jm.Service
	terms *Terminals
}

// NewApp opens the jm home (homeDir, else the usual lookup).
func NewApp(homeDir string) (*App, error) {
	cwd, _ := os.Getwd()
	h, err := jm.ResolveHome(homeDir, cwd)
	if err != nil {
		return nil, err
	}
	r := jm.ExecRunner{}
	m := &jm.Manager{Home: h, Engine: jm.Sbx{R: r}, R: r}
	return newApp(h, jm.NewService(m)), nil
}

func newApp(h *jm.Home, svc *jm.Service) *App {
	a := &App{home: h, svc: svc}
	a.terms = newTerminals(a.emit)
	svc.ManagerRuns = a.terms.Runs
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// Serve the agent tools and approvals unless a
	// jm mcp already does (the status then names it).
	go a.svc.StartMCP(context.Background(), jm.MCPParams{})
}

func (a *App) shutdown() {
	a.terms.CloseAll()
	a.svc.Close()
}

func (a *App) emit(event string, data ...any) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, event, data...)
	}
}

// Call runs a jm service call. params and the result are JSON text.
func (a *App) Call(method, params string) (string, error) {
	if params == "" {
		params = "{}"
	}
	res, err := a.svc.Call(context.Background(), method, json.RawMessage(params))
	return string(res), err
}

// Session names one tmux session of a feature.
type Session struct {
	Feature string `json:"feature"`
	Session string `json:"session"`
	Window  string `json:"window"`
}

// attachCommand is the command a terminal runs to attach to a session: sbx
// exec straight into the sandbox's tmux.
func (a *App) attachCommand(s Session) ([]string, error) {
	return a.svc.AttachCommand(context.Background(), jm.SessionParams{Feature: s.Feature, Session: s.Session, Window: s.Window})
}

// OpenTerminal attaches a new terminal with the caller's id to a running
// session. Output arrives as "term:<id>" events (base64), the end as
// "term-exit:<id>"; the caller subscribes before opening so nothing is lost.
func (a *App) OpenTerminal(id string, s Session, cols, rows int) error {
	argv, err := a.attachCommand(s)
	if err != nil {
		return err
	}
	return a.terms.Open(id, argv, cols, rows)
}

// OpenServerTerminal opens a terminal that logs in to a Git server with glab
// or gh (action login), or installs that tool (action install). Only these
// commands can be run, never one the page makes up.
func (a *App) OpenServerTerminal(id, host, typ, action string, cols, rows int) error {
	sv, err := jm.ParseServer(host)
	if err != nil {
		return err
	}
	argv, err := jm.ServerCommand(sv.Host, typ, action)
	if err != nil {
		return err
	}
	return a.terms.Open(id, argv, cols, rows)
}

// OpenManager shows a manager agent, given by its name, and starts it if it
// does not run. It goes on when the view closes. Unlike everything else the
// app starts, it runs on this computer as the user, without a sandbox: what
// runs is fixed in jm.StartManager. It returns a warning to show, if any.
func (a *App) OpenManager(id, name string, cols, rows int) (string, error) {
	warning := ""
	err := a.terms.OpenKept(id, name, func() (*exec.Cmd, func(), error) {
		c, err := a.home.StartManager(name)
		if err != nil {
			return nil, nil, err
		}
		warning = a.svc.M.ManagerWarning(context.Background())
		return &exec.Cmd{Path: c.Argv[0], Args: c.Argv, Dir: c.Dir, Env: c.Env}, c.Release, nil
	}, cols, rows)
	return warning, err
}

// StopManager ends a manager agent. Its conversation can be continued.
func (a *App) StopManager(name string) { a.terms.Stop(name) }

func (a *App) WriteTerminal(id, data string) error { return a.terms.Write(id, data) }

func (a *App) ResizeTerminal(id string, cols, rows int) error { return a.terms.Resize(id, cols, rows) }

func (a *App) CloseTerminal(id string) { a.terms.Close(id) }

// TerminalApps are the installed terminal apps, the default first.
func (a *App) TerminalApps() []TerminalApp { return append([]TerminalApp{}, terminalApps()...) }

// OpenExternal attaches to a session in a terminal app, given by its id from
// TerminalApps; the default if that one is unknown.
func (a *App) OpenExternal(s Session, app string) error {
	args := []string{"attach", s.Session, "-f", s.Feature}
	if s.Window != "" {
		args = append(args, "--window", s.Window)
	}
	if a.home.Dir != "" && os.Getenv("JALALARM_HOME") == "" {
		args = append([]string{"--home", a.home.Dir}, args...)
	}
	return openInTerminal(app, jm.ToolPath("jm"), args)
}

// PickFolders shows the system's folder dialog and returns the chosen
// folders, none when cancelled.
func (a *App) PickFolders(title string) ([]string, error) { return pickFolders(a.ctx, title) }

// Version is the GUI's jm version.
func (a *App) Version() string { return jm.Version }

// Home is the jm home.
func (a *App) Home() string { return a.home.Dir }
