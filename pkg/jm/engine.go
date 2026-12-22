package jm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Mount is a host folder visible in the sandbox.
type Mount struct {
	Host     string
	Target   string // empty: same path as on the host
	ReadOnly bool
}

// PortMap publishes a sandbox port on the host.
type PortMap struct {
	Host    int `yaml:"host" json:"host"`
	Sandbox int `yaml:"sandbox" json:"sandbox"`
}

// SandboxSpec describes a sandbox to create.
type SandboxSpec struct {
	Name   string
	Agent  string // image flavour, e.g. claude, codex, shell
	Mounts []Mount
	Memory string
	CPUs   int
	Ports  []PortMap
}

// ExecOpts controls a command run inside a sandbox.
type ExecOpts struct {
	Interactive bool // attach the terminal (-it)
	Dir         string
	User        string
	Stdin       io.Reader
}

// Sandbox states reported by Engine.Status.
const (
	StateMissing = "missing"
	StateRunning = "running"
	StateStopped = "stopped"
)

// Engine runs sandboxes. v1 has sbx; a "user" engine (su) comes later.
type Engine interface {
	Name() string
	Create(ctx context.Context, s SandboxSpec) error
	Remove(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	// List returns sandbox name -> state.
	List(ctx context.Context) (map[string]string, error)
	// Exec runs a command; with Interactive it shares the terminal.
	Exec(ctx context.Context, name string, o ExecOpts, argv ...string) error
	// Output runs a command and returns its stdout.
	Output(ctx context.Context, name string, o ExecOpts, argv ...string) (string, error)
	// RegisterMCP (re)registers an HTTP MCP server reachable from sandboxes.
	RegisterMCP(ctx context.Context, server, url, token string) error
	LoadMCP(ctx context.Context, server, sandbox string) error
	SetSecret(ctx context.Context, service string, value string) error
	// CheckIsolation reports engine settings that would leak host credentials.
	CheckIsolation(ctx context.Context) error
	// CommandLine is the full host command that runs argv in the sandbox,
	// for callers that start it themselves (the GUI runs it in a PTY).
	CommandLine(name string, o ExecOpts, argv ...string) []string
}

// Sbx is the Docker Sandboxes engine.
type Sbx struct {
	R Runner
}

func (Sbx) Name() string { return "sbx" }

func (e Sbx) sbx(args ...string) Cmd { return Cmd{Name: "sbx", Args: args} }

func (e Sbx) Create(ctx context.Context, s SandboxSpec) error {
	args := []string{"--no-input", "create", "--no-progress", "--name", s.Name, "--skills", "off"}
	if s.Memory != "" {
		args = append(args, "--memory", s.Memory)
	}
	if s.CPUs > 0 {
		args = append(args, "--cpus", strconv.Itoa(s.CPUs))
	}
	for _, p := range s.Ports {
		args = append(args, "-p", fmt.Sprintf("127.0.0.1:%d:%d", p.Host, p.Sandbox))
	}
	agent := s.Agent
	if agent == "" {
		agent = "claude"
	}
	args = append(args, agent)
	for _, m := range s.Mounts {
		if strings.Contains(m.Host, ":") || strings.Contains(m.Target, ":") {
			return fmt.Errorf("mount path may not contain ':': %s", m.Host)
		}
		a := m.Host
		if m.Target != "" {
			a += ":" + m.Target
		}
		if m.ReadOnly {
			a += ":ro"
		}
		args = append(args, a)
	}
	_, err := e.R.Output(ctx, e.sbx(args...))
	return err
}

func (e Sbx) Remove(ctx context.Context, name string) error {
	_, err := e.R.Output(ctx, e.sbx("--no-input", "rm", "--force", name))
	return err
}

func (e Sbx) Stop(ctx context.Context, name string) error {
	_, err := e.R.Output(ctx, e.sbx("--no-input", "stop", name))
	return err
}

func (e Sbx) List(ctx context.Context) (map[string]string, error) {
	out, err := e.R.Output(ctx, e.sbx("ls", "--format", "json"))
	if err != nil {
		return nil, err
	}
	return parseSbxList(out)
}

// parseSbxList reads `sbx ls --format json` without depending on its exact
// shape: an array of objects, or an object holding such an array.
func parseSbxList(out string) (map[string]string, error) {
	res := map[string]string{}
	if strings.TrimSpace(out) == "" {
		return res, nil
	}
	var v any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, fmt.Errorf("sbx ls: unexpected output: %w", err)
	}
	var items []any
	switch t := v.(type) {
	case []any:
		items = t
	case map[string]any:
		for _, x := range t {
			if a, ok := x.([]any); ok {
				items = append(items, a...)
			}
		}
	}
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		name := firstString(m, "name", "Name", "sandbox", "Sandbox")
		if name == "" {
			continue
		}
		st := strings.ToLower(firstString(m, "status", "Status", "state", "State"))
		switch {
		case strings.Contains(st, "run"), strings.Contains(st, "up"), strings.Contains(st, "start"):
			st = StateRunning
		default:
			st = StateStopped
		}
		res[name] = st
	}
	return res, nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func (e Sbx) execArgs(name string, o ExecOpts, argv []string) []string {
	args := []string{"exec"}
	if o.Interactive {
		args = append(args, "-it")
	} else if o.Stdin != nil {
		args = append(args, "-i")
	}
	if o.Dir != "" {
		args = append(args, "-w", o.Dir)
	}
	if o.User != "" {
		args = append(args, "-u", o.User)
	}
	args = append(args, name)
	return append(args, argv...)
}

func (e Sbx) CommandLine(name string, o ExecOpts, argv ...string) []string {
	return append([]string{ToolPath("sbx")}, e.execArgs(name, o, argv)...)
}

func (e Sbx) Exec(ctx context.Context, name string, o ExecOpts, argv ...string) error {
	c := e.sbx(e.execArgs(name, o, argv)...)
	c.Interactive = o.Interactive
	c.Stdin = o.Stdin
	return e.R.Run(ctx, c)
}

func (e Sbx) Output(ctx context.Context, name string, o ExecOpts, argv ...string) (string, error) {
	o.Interactive = false
	c := e.sbx(e.execArgs(name, o, argv)...)
	c.Stdin = o.Stdin
	return e.R.Output(ctx, c)
}

func (e Sbx) RegisterMCP(ctx context.Context, server, url, token string) error {
	_, _ = e.R.Output(ctx, e.sbx("--no-input", "mcp", "rm", "--force", server))
	set := e.sbx("secret", "set", "mcp:"+server+":token", "--force")
	set.Stdin = strings.NewReader(token + "\n")
	if _, err := e.R.Output(ctx, set); err != nil {
		return fmt.Errorf("store MCP token in sbx secret: %w", err)
	}
	_, err := e.R.Output(ctx, e.sbx("--no-input", "mcp", "add", server, "--url", url,
		"--header", "Authorization: Bearer ${token}", "--sandbox-identity-headers"))
	return err
}

func (e Sbx) LoadMCP(ctx context.Context, server, sandbox string) error {
	_, err := e.R.Output(ctx, e.sbx("--no-input", "mcp", "load", server, "--sandbox", sandbox))
	return err
}

func (e Sbx) SetSecret(ctx context.Context, service, value string) error {
	c := e.sbx("secret", "set", service, "--force")
	c.Stdin = strings.NewReader(value + "\n")
	_, err := e.R.Output(ctx, c)
	return err
}

// CheckIsolation refuses sbx's default ssh-agent forwarding: with it, an
// agent could sign with the host's ssh keys (e.g. to push).
func (e Sbx) CheckIsolation(ctx context.Context) error {
	v, err := e.R.Output(ctx, e.sbx("settings", "get", "ssh.agentForwardingEnabled"))
	if err != nil {
		return fmt.Errorf("cannot read sbx settings: %w", err)
	}
	if strings.TrimSpace(v) != "false" {
		return fmt.Errorf("sbx forwards your ssh-agent into sandboxes, so agents could use your ssh keys.\n" +
			"  fix: sbx settings set ssh.agentForwardingEnabled false && sbx daemon restart\n" +
			"  (or pass --allow-ssh-agent)")
	}
	return nil
}
