package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jalalarm/jalalarm/pkg/jm"
)

type events struct {
	mu  sync.Mutex
	out map[string]*strings.Builder
	end map[string]int
}

func (e *events) emit(name string, data ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if id, ok := strings.CutPrefix(name, "term:"); ok {
		b, _ := base64.StdEncoding.DecodeString(data[0].(string))
		if e.out[id] == nil {
			e.out[id] = &strings.Builder{}
		}
		e.out[id].Write(b)
	}
	if id, ok := strings.CutPrefix(name, "term-exit:"); ok {
		e.end[id] = data[0].(int)
	}
}

func (e *events) wait(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		e.mu.Lock()
		ok := cond()
		e.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out; output %v", e.out)
}

func TestTerminals(t *testing.T) {
	ev := &events{out: map[string]*strings.Builder{}, end: map[string]int{}}
	ts := newTerminals(ev.emit)
	id := "t-1"
	if err := ts.Open(id, []string{"sh", "-c", `stty size; IFS= read -r l; echo "got:$l"; exit 3`}, 100, 30); err != nil {
		t.Fatal(err)
	}
	ev.wait(t, func() bool { return ev.out[id] != nil && strings.Contains(ev.out[id].String(), "30 100") })
	if err := ts.Write(id, "hello\r"); err != nil {
		t.Fatal(err)
	}
	ev.wait(t, func() bool { _, done := ev.end[id]; return done })
	if !strings.Contains(ev.out[id].String(), "got:hello") || ev.end[id] != 3 {
		t.Errorf("output %q exit %d", ev.out[id], ev.end[id])
	}
	if err := ts.Write(id, "x"); err == nil {
		t.Error("write to an ended terminal")
	}

	// Resize reaches the program; Close ends it.
	id2 := "t-2"
	ts.Open(id2, []string{"sh", "-c", `trap 'stty size' WINCH; while :; do sleep 0.05; done`}, 80, 24)
	if err := ts.Open(id2, []string{"true"}, 80, 24); err == nil {
		t.Error("id reused")
	}
	if err := ts.Open("../x", []string{"true"}, 80, 24); err == nil {
		t.Error("bad id accepted")
	}
	time.Sleep(200 * time.Millisecond)
	if err := ts.Resize(id2, 120, 40); err != nil {
		t.Fatal(err)
	}
	ev.wait(t, func() bool { return ev.out[id2] != nil && strings.Contains(ev.out[id2].String(), "40 120") })
	ts.CloseAll()
	ev.wait(t, func() bool { _, done := ev.end[id2]; return done })
	if err := ts.Open("t-3", nil, 0, 0); err == nil {
		t.Error("empty command accepted")
	}
}

func TestLocalAndRemoteCalls(t *testing.T) {
	if testing.Short() {
		t.Skip("builds jm")
	}
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "jm"), "./cmd/jm")
	build.Dir = "../.." // the repo's own module
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	fake := filepath.Join(bin, "fake-ssh")
	os.WriteFile(fake, []byte("#!/bin/sh\nfor a; do last=$a; done\nexec sh -c \"$last\"\n"), 0o755)
	t.Setenv("JM_SSH", fake)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("JALALARM_HOME", "")

	local := filepath.Join(t.TempDir(), "local")
	remote := filepath.Join(t.TempDir(), "remote")
	a, err := NewApp(local)
	if err != nil {
		t.Fatal(err)
	}
	defer a.shutdown()
	if err := a.SaveHost(jm.Host{Name: Local, SSH: "x"}); err == nil {
		t.Error(`host "local" accepted`)
	}
	if err := a.SaveHost(jm.Host{Name: "box", SSH: "me@box", Home: remote, JM: filepath.Join(bin, "jm")}); err != nil {
		t.Fatal(err)
	}
	a.SaveHost(jm.Host{Name: "broken", SSH: "me@x", JM: "/nonexistent/jm"})

	ctxJSON, _ := json.Marshal(jm.SaveContextParams{Create: true, Context: &jm.Context{Name: "org", Remote: "github:acme"}})
	if _, err := a.Call("box", "SaveContext", string(ctxJSON)); err != nil {
		t.Fatal(err)
	}
	res, err := a.Call("box", "Version", "")
	if err != nil || res != `"`+jm.Version+`"` {
		t.Errorf("remote version %s %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(remote, "contexts", "org.yaml")); err != nil {
		t.Error("context not on the remote home")
	}
	if _, err := os.Stat(filepath.Join(local, "contexts", "org.yaml")); err == nil {
		t.Error("context on the local home")
	}
	if _, err := a.Call("broken", "Version", ""); err == nil {
		t.Error("broken host answered")
	}
	hs, _ := a.Hosts()
	if len(hs) != 3 || hs[0].Name != Local || !hs[1].Connected || hs[1].Name != "box" || hs[2].Error == "" {
		t.Errorf("hosts: %+v", hs)
	}
	if _, err := a.Call(Local, "Nope", ""); err == nil {
		t.Error("unknown call")
	}
	// Remote attach goes through ssh with a terminal.
	argv, err := a.attachCommand(Session{Host: "box", Feature: "w", Session: "main", Window: "2"})
	if err != nil || argv[0] != fake || argv[1] != "-t" || !strings.Contains(argv[len(argv)-1], "attach main -f w --window 2") {
		t.Errorf("remote attach: %q %v", argv, err)
	}
	if _, err := a.attachCommand(Session{Host: "ghost", Feature: "w", Session: "m"}); err == nil {
		t.Error("unknown host")
	}
	if err := a.RemoveHost("box"); err != nil {
		t.Fatal(err)
	}
	if hs, _ := a.Hosts(); len(hs) != 2 {
		t.Errorf("after remove: %+v", hs)
	}
}

func TestLinuxTerminals(t *testing.T) {
	for _, c := range linuxTerminals("jm attach 'a b' -w w") {
		if len(c) < 2 {
			t.Errorf("command %q", c)
		}
	}
}
