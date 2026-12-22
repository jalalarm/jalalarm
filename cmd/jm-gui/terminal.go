package main

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

// Terminals runs attach commands in pseudo-terminals for the frontend's
// xterm.js views.
type Terminals struct {
	emit func(event string, data ...any)
	mu   sync.Mutex
	open map[string]*term
}

type term struct {
	cmd  *exec.Cmd
	pty  *os.File
	done chan struct{}
}

func newTerminals(emit func(string, ...any)) *Terminals {
	return &Terminals{emit: emit, open: map[string]*term{}}
}

func clampSize(cols, rows int) *pty.Winsize {
	if cols < 10 {
		cols = 80
	}
	if rows < 3 {
		rows = 24
	}
	return &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}
}

// Open starts argv in a new pseudo-terminal named id.
func (t *Terminals) Open(id string, argv []string, cols, rows int) error {
	if len(argv) == 0 {
		return errors.New("no command")
	}
	if id == "" || len(id) > 64 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return errors.New("bad terminal id")
	}
	t.mu.Lock()
	_, taken := t.open[id]
	t.mu.Unlock()
	if taken {
		return errors.New("terminal id in use")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	f, err := pty.StartWithSize(cmd, clampSize(cols, rows))
	if err != nil {
		return err
	}
	tm := &term{cmd: cmd, pty: f, done: make(chan struct{})}
	t.mu.Lock()
	t.open[id] = tm
	t.mu.Unlock()
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				t.emit("term:"+id, base64.StdEncoding.EncodeToString(buf[:n]))
			}
			if err != nil {
				break
			}
		}
		code := 0
		if err := cmd.Wait(); err != nil {
			code = 1
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
		}
		f.Close()
		t.mu.Lock()
		delete(t.open, id)
		t.mu.Unlock()
		close(tm.done)
		t.emit("term-exit:"+id, code)
	}()
	return nil
}

func (t *Terminals) get(id string) (*term, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tm := t.open[id]
	if tm == nil {
		return nil, errors.New("terminal closed")
	}
	return tm, nil
}

// Write sends keyboard input.
func (t *Terminals) Write(id, data string) error {
	tm, err := t.get(id)
	if err != nil {
		return err
	}
	_, err = tm.pty.Write([]byte(data))
	return err
}

// Resize changes the terminal's size; the program gets SIGWINCH.
func (t *Terminals) Resize(id string, cols, rows int) error {
	tm, err := t.get(id)
	if err != nil {
		return err
	}
	return pty.Setsize(tm.pty, clampSize(cols, rows))
}

// Close ends a terminal. The session keeps running in the sandbox: only
// this attachment goes away.
func (t *Terminals) Close(id string) {
	tm, err := t.get(id)
	if err != nil {
		return
	}
	tm.cmd.Process.Signal(syscall.SIGHUP)
	tm.pty.Close()
	<-tm.done
}

// CloseAll ends every terminal.
func (t *Terminals) CloseAll() {
	t.mu.Lock()
	ids := make([]string, 0, len(t.open))
	for id := range t.open {
		ids = append(ids, id)
	}
	t.mu.Unlock()
	for _, id := range ids {
		t.Close(id)
	}
}
