package jm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Cmd describes one external command. jm never goes through a shell.
type Cmd struct {
	Name  string
	Args  []string
	Dir   string
	Env   []string // extra KEY=VALUE pairs added to the host environment
	Stdin io.Reader
	// Stdout gets the output as it is, instead of Output returning it.
	Stdout io.Writer
	// Interactive connects the command to the current terminal.
	Interactive bool
}

// Runner runs external commands. Tests replace it with a fake.
type Runner interface {
	// Output runs the command and returns its trimmed stdout.
	Output(ctx context.Context, c Cmd) (string, error)
	// Run runs the command; interactive commands share the terminal.
	Run(ctx context.Context, c Cmd) error
}

// ExecRunner runs commands on the host.
type ExecRunner struct{}

func (ExecRunner) build(ctx context.Context, c Cmd) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ToolPath(c.Name), c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	return cmd
}

func (r ExecRunner) Output(ctx context.Context, c Cmd) (string, error) {
	cmd := r.build(ctx, c)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout
	}
	cmd.Stderr = &errb
	cmd.Stdin = c.Stdin
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(out.String()), &CmdError{Cmd: c, Err: err, Stderr: strings.TrimSpace(errb.String())}
	}
	return strings.TrimSpace(out.String()), nil
}

func (r ExecRunner) Run(ctx context.Context, c Cmd) error {
	cmd := r.build(ctx, c)
	if c.Interactive {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return &CmdError{Cmd: c, Err: err}
		}
		return nil
	}
	_, err := r.Output(ctx, c)
	return err
}

// CmdError reports a failed external command with its stderr.
type CmdError struct {
	Cmd    Cmd
	Err    error
	Stderr string
}

func (e *CmdError) Error() string {
	s := fmt.Sprintf("%s %s: %v", e.Cmd.Name, strings.Join(redactArgs(e.Cmd.Args), " "), e.Err)
	if e.Stderr != "" {
		s += "\n" + e.Stderr
	}
	return s
}

func (e *CmdError) Unwrap() error { return e.Err }

func redactArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.Contains(strings.ToLower(a), "bearer ") && !strings.Contains(a, "${") {
			a = "[redacted]"
		}
		out[i] = a
	}
	return out
}

// toolDirs are searched when a tool is not on PATH, because jm mcp or a
// remote ssh session can start with a minimal PATH.
var toolDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}

// ToolPath returns an absolute path for a tool, or the bare name if not found.
func ToolPath(name string) string {
	if strings.ContainsRune(name, os.PathSeparator) {
		return name
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, d := range toolDirs {
		p := d + "/" + name
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return name
}
