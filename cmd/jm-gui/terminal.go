package main

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// Terminals runs commands in pseudo-terminals for the frontend's xterm.js
// views. Most end with their view. Kept ones, the manager agents, go on
// without one and are shown again later.
type Terminals struct {
	emit func(event string, data ...any)
	mu   sync.Mutex
	open map[string]*term // by view id
	kept map[string]*term // by name

	starting sync.Mutex // one kept terminal starts at a time
}

type term struct {
	cmd  *exec.Cmd
	pty  *os.File
	done chan struct{}
	name string // set for kept ones

	mu   sync.Mutex // taken after Terminals.mu
	view string     // where output goes; empty: nowhere
	past []byte     // the last output of a kept one
}

const (
	maxPast  = 512 * 1024
	stopWait = 3 * time.Second // then it is killed
)

func newTerminals(emit func(string, ...any)) *Terminals {
	return &Terminals{emit: emit, open: map[string]*term{}, kept: map[string]*term{}}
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

func (t *Terminals) checkID(id string) error {
	if id == "" || len(id) > 64 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return errors.New("bad terminal id")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open[id] != nil {
		return errors.New("terminal id in use")
	}
	return nil
}

// Open starts argv in a new pseudo-terminal named id.
func (t *Terminals) Open(id string, argv []string, cols, rows int) error {
	if len(argv) == 0 {
		return errors.New("no command")
	}
	if err := t.checkID(id); err != nil {
		return err
	}
	return t.start(id, "", exec.Command(argv[0], argv[1:]...), cols, rows, func() {})
}

// OpenKept shows the kept terminal of a name in the view id. If it does not
// run, command gives what to start, and what to call when that has ended.
func (t *Terminals) OpenKept(id, name string, command func() (*exec.Cmd, func(), error), cols, rows int) error {
	if err := t.checkID(id); err != nil {
		return err
	}
	t.starting.Lock()
	defer t.starting.Unlock()
	if t.show(id, name) {
		// Two changes of the size make a program draw its screen again.
		size := clampSize(cols, rows)
		t.Resize(id, int(size.Cols), int(size.Rows)-1)
		return t.Resize(id, cols, rows)
	}
	cmd, release, err := command()
	if err != nil {
		return err
	}
	if err := t.start(id, name, cmd, cols, rows, release); err != nil {
		release()
		return err
	}
	return nil
}

// show moves a running kept terminal to the view id.
func (t *Terminals) show(id, name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	tm := t.kept[name]
	if tm == nil {
		return false
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	delete(t.open, tm.view)
	tm.view = id
	t.open[id] = tm
	t.emit("term:"+id, base64.StdEncoding.EncodeToString(tm.past))
	return true
}

// Runs tells whether the kept terminal of a name runs.
func (t *Terminals) Runs(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.kept[name] != nil
}

// start runs cmd; ended is called after it has ended.
func (t *Terminals) start(id, name string, cmd *exec.Cmd, cols, rows int, ended func()) error {
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", "COLORTERM=truecolor")
	f, err := pty.StartWithSize(cmd, clampSize(cols, rows))
	if err != nil {
		return err
	}
	tm := &term{cmd: cmd, pty: f, done: make(chan struct{}), name: name, view: id}
	t.mu.Lock()
	t.open[id] = tm
	if name != "" {
		t.kept[name] = tm
	}
	t.mu.Unlock()
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				t.output(tm, buf[:n])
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
		ended()
		t.mu.Lock()
		tm.mu.Lock()
		view := tm.view
		tm.mu.Unlock()
		delete(t.open, view)
		if name != "" {
			delete(t.kept, name)
		}
		t.mu.Unlock()
		close(tm.done)
		if view != "" {
			t.emit("term-exit:"+view, code)
		}
	}()
	return nil
}

func (t *Terminals) output(tm *term, b []byte) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if tm.name != "" {
		tm.past = append(tm.past, b...)
		if len(tm.past) > maxPast {
			// Copied, or the array would grow forever. Half, so that it is rare.
			tm.past = append([]byte{}, tm.past[len(tm.past)-maxPast/2:]...)
		}
	}
	if tm.view != "" {
		t.emit("term:"+tm.view, base64.StdEncoding.EncodeToString(b))
	}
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

// Close ends a terminal. A session keeps running in the sandbox, only this
// attachment goes away. A kept terminal keeps running, without a view.
func (t *Terminals) Close(id string) {
	t.mu.Lock()
	tm := t.open[id]
	if tm != nil && tm.name != "" {
		tm.mu.Lock()
		tm.view = ""
		tm.mu.Unlock()
		delete(t.open, id)
		tm = nil
	}
	t.mu.Unlock()
	if tm != nil {
		tm.stop()
	}
}

// Stop ends a kept terminal.
func (t *Terminals) Stop(name string) {
	t.mu.Lock()
	tm := t.kept[name]
	t.mu.Unlock()
	if tm != nil {
		tm.stop()
	}
}

func (tm *term) stop() {
	tm.cmd.Process.Signal(syscall.SIGHUP)
	tm.pty.Close()
	select {
	case <-tm.done:
	case <-time.After(stopWait):
		tm.cmd.Process.Kill()
		<-tm.done
	}
}

// CloseAll ends every terminal, also the kept ones.
func (t *Terminals) CloseAll() {
	t.mu.Lock()
	all := map[*term]bool{}
	for _, tm := range t.open {
		all[tm] = true
	}
	for _, tm := range t.kept {
		all[tm] = true
	}
	t.mu.Unlock()
	var wg sync.WaitGroup
	for tm := range all {
		wg.Go(tm.stop)
	}
	wg.Wait()
}
