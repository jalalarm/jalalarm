package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Local is the host name of this machine in the GUI.
const Local = "local"

// App is what the frontend calls. Every jm call goes through Call with a
// host name: "local" runs the service in this process, any other name is a
// saved remote host reached with `jm api` over ssh.
type App struct {
	ctx   context.Context
	home  *jm.Home
	local *jm.Service
	terms *Terminals

	mu      sync.Mutex
	remotes map[string]*jm.RemoteHost
	errs    map[string]string // last connection error per host
	dialing map[string]chan struct{}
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
	a := &App{home: h, local: svc, remotes: map[string]*jm.RemoteHost{}, errs: map[string]string{}, dialing: map[string]chan struct{}{}}
	a.terms = newTerminals(a.emit)
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// Serve the agent tools and approvals for this machine unless a
	// jm mcp already does (the status then names it).
	go a.local.StartMCP(context.Background(), jm.MCPParams{})
}

func (a *App) shutdown() {
	a.terms.CloseAll()
	a.local.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.remotes {
		r.Close()
	}
}

func (a *App) emit(event string, data ...any) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, event, data...)
	}
}

// HostView is one entry of the sidebar's host list.
type HostView struct {
	Name      string `json:"name"`
	SSH       string `json:"ssh,omitempty"`
	JM        string `json:"jm,omitempty"`
	Home      string `json:"home,omitempty"`
	Local     bool   `json:"local"`
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
}

// Hosts lists this machine and the saved remote hosts.
func (a *App) Hosts() ([]HostView, error) {
	out := []HostView{{Name: Local, Home: a.home.Dir, Local: true, Connected: true}}
	hs, err := a.home.Hosts()
	if err != nil {
		return out, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, h := range hs {
		v := HostView{Name: h.Name, SSH: h.SSH, JM: h.JM, Home: h.Home, Error: a.errs[h.Name]}
		if r := a.remotes[h.Name]; r != nil {
			select {
			case <-r.Done():
			default:
				v.Connected = true
			}
		}
		out = append(out, v)
	}
	sort.SliceStable(out[1:], func(i, j int) bool { return out[1+i].Name < out[1+j].Name })
	return out, nil
}

// SaveHost adds or changes a remote host and drops its old connection.
func (a *App) SaveHost(h jm.Host) error {
	if h.Name == Local {
		return errors.New(`"local" is this machine; pick another name`)
	}
	if err := a.home.SaveHost(&h); err != nil {
		return err
	}
	a.disconnect(h.Name)
	return nil
}

// RemoveHost forgets a remote host (nothing changes on the server).
func (a *App) RemoveHost(name string) error {
	a.disconnect(name)
	return a.home.RemoveHost(name)
}

func (a *App) disconnect(name string) {
	a.mu.Lock()
	r := a.remotes[name]
	delete(a.remotes, name)
	delete(a.errs, name)
	a.mu.Unlock()
	if r != nil {
		r.Close()
	}
}

// Reconnect drops a host's connection; the next call opens a new one.
func (a *App) Reconnect(name string) { a.disconnect(name) }

// remote returns a live connection to a saved host, connecting once at a
// time per host.
func (a *App) remote(ctx context.Context, name string) (*jm.RemoteHost, error) {
	for {
		a.mu.Lock()
		if r := a.remotes[name]; r != nil {
			select {
			case <-r.Done():
				delete(a.remotes, name)
			default:
				a.mu.Unlock()
				return r, nil
			}
		}
		if ch := a.dialing[name]; ch != nil {
			a.mu.Unlock()
			select {
			case <-ch:
				a.mu.Lock()
				r, msg := a.remotes[name], a.errs[name]
				a.mu.Unlock()
				if r == nil && msg != "" {
					return nil, errors.New(msg)
				}
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		ch := make(chan struct{})
		a.dialing[name] = ch
		a.mu.Unlock()

		h, err := a.home.LookupHost(name)
		var r *jm.RemoteHost
		if err == nil {
			cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			r, err = jm.Connect(cctx, h)
			cancel()
		}
		a.mu.Lock()
		delete(a.dialing, name)
		if err != nil {
			a.errs[name] = err.Error()
		} else {
			delete(a.errs, name)
			a.remotes[name] = r
		}
		a.mu.Unlock()
		close(ch)
		if err != nil {
			return nil, err
		}
		return r, nil
	}
}

// Call runs a jm service call on a host. params and the result are JSON text.
func (a *App) Call(host, method, params string) (string, error) {
	res, err := a.call(host, method, json.RawMessage(params))
	return string(res), err
}

func (a *App) call(host, method string, params json.RawMessage) (json.RawMessage, error) {
	ctx := context.Background()
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	if host == Local || host == "" {
		return a.local.Call(ctx, method, params)
	}
	r, err := a.remote(ctx, host)
	if err != nil {
		return nil, err
	}
	var res json.RawMessage
	if err := r.Call(ctx, method, params, &res); err != nil {
		return nil, err
	}
	return res, nil
}

// Session names one tmux session of a feature on a host.
type Session struct {
	Host    string `json:"host"`
	Feature string `json:"feature"`
	Session string `json:"session"`
	Window  string `json:"window"`
}

// attachCommand is the command a terminal runs to attach to a session.
// Locally that is sbx exec straight into the sandbox's tmux; on a remote
// host it is `jm attach` over ssh with a terminal.
func (a *App) attachCommand(s Session) ([]string, error) {
	if s.Host == Local || s.Host == "" {
		raw, _ := json.Marshal(jm.SessionParams{Feature: s.Feature, Session: s.Session, Window: s.Window})
		res, err := a.local.Call(context.Background(), "AttachCommand", raw)
		if err != nil {
			return nil, err
		}
		var argv []string
		return argv, json.Unmarshal(res, &argv)
	}
	h, err := a.home.LookupHost(s.Host)
	if err != nil {
		return nil, err
	}
	args := []string{"attach", s.Session, "-f", s.Feature}
	if s.Window != "" {
		args = append(args, "--window", s.Window)
	}
	return h.SSHCommand(args, true), nil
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

func (a *App) WriteTerminal(id, data string) error { return a.terms.Write(id, data) }

func (a *App) ResizeTerminal(id string, cols, rows int) error { return a.terms.Resize(id, cols, rows) }

func (a *App) CloseTerminal(id string) { a.terms.Close(id) }

// OpenExternal attaches to a session in the system's terminal app.
func (a *App) OpenExternal(s Session) error {
	args := []string{}
	if s.Host != Local && s.Host != "" {
		args = append(args, "--host", s.Host)
	}
	args = append(args, "attach", s.Session, "-f", s.Feature)
	if s.Window != "" {
		args = append(args, "--window", s.Window)
	}
	if a.home.Dir != "" && os.Getenv("JALALARM_HOME") == "" {
		args = append([]string{"--home", a.home.Dir}, args...)
	}
	return openInTerminal(jm.ToolPath("jm"), args)
}

// PickFolder shows the system's folder dialog on this machine and returns the
// chosen folder, or "" when cancelled.
func (a *App) PickFolder(title string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
}

// Version is the GUI's jm version.
func (a *App) Version() string { return jm.Version }

// Home is this machine's jm home.
func (a *App) Home() string { return a.home.Dir }
