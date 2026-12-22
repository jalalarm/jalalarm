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

func TestCalls(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	a, err := NewApp(home)
	if err != nil {
		t.Fatal(err)
	}
	defer a.shutdown()
	ctxJSON, _ := json.Marshal(jm.SaveContextParams{Create: true, Context: &jm.Context{Name: "org", Servers: []jm.Server{{Host: "github.com", Group: "acme"}}}})
	if _, err := a.Call("SaveContext", string(ctxJSON)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "contexts", "org.yaml")); err != nil {
		t.Error("context not saved in the home")
	}
	if res, err := a.Call("Version", ""); err != nil || res != `"`+jm.Version+`"` {
		t.Errorf("version %s %v", res, err)
	}
	for _, bad := range [][3]string{{"gl.company.com", "gitlab", "rm -rf"}, {"--help", "gitlab", "login"}, {"gl.company.com", "", "login"}} {
		if err := a.OpenServerTerminal("t-9", bad[0], bad[1], bad[2], 80, 24); err == nil {
			t.Errorf("opened a terminal for %v", bad)
		}
	}
	if _, err := a.Call("Nope", ""); err == nil {
		t.Error("unknown call")
	}
	if _, err := a.attachCommand(Session{Feature: "ghost", Session: "main"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("attach to a missing feature: %v", err)
	}
}

func TestTerminalApps(t *testing.T) {
	line := "jm attach 'a b' -f f"
	for _, list := range [][]TerminalApp{macTerminals(), linuxTerminals()} {
		seen := map[string]bool{}
		for _, a := range list {
			if a.ID == "" || a.Name == "" || seen[a.ID] {
				t.Errorf("app %q %q", a.ID, a.Name)
			}
			seen[a.ID] = true
			if all := strings.Join(a.argv(line), " "); !strings.Contains(all, "jm attach") {
				t.Errorf("%s: %s", a.ID, all)
			}
			if got, ok := pickTerminal(list, a.ID); !ok || got.ID != a.ID {
				t.Errorf("picked %s for %s", got.ID, a.ID)
			}
		}
		for _, id := range []string{"", "rm -rf /", "gone"} {
			if got, ok := pickTerminal(list, id); !ok || got.ID != list[0].ID {
				t.Errorf("picked %s for %q", got.ID, id)
			}
		}
	}
	if _, ok := pickTerminal(nil, "terminal"); ok {
		t.Error("picked one of none")
	}
	// A shell gets the line back whole.
	out, err := exec.Command("/bin/sh", "-c", shellLine("printf '%s|' 'a b' \"it's\"")+" </dev/null").Output()
	if err != nil && len(out) == 0 || !strings.HasPrefix(string(out), "a b|it's|") {
		t.Errorf("shell line: %q %v", out, err)
	}
}

// Kept terminals go on without a view, and a new view shows what was there.
func TestKeptTerminals(t *testing.T) {
	ev := &events{out: map[string]*strings.Builder{}, end: map[string]int{}}
	ts := newTerminals(ev.emit)
	var mu sync.Mutex
	starts, ends := 0, 0
	open := func(id string) {
		t.Helper()
		err := ts.OpenKept(id, "main", func() (*exec.Cmd, func(), error) {
			starts++
			return exec.Command("sh", "-c", `echo hi; trap 'stty size' WINCH; while :; do sleep 0.05; done`), func() { mu.Lock(); ends++; mu.Unlock() }, nil
		}, 80, 24)
		if err != nil {
			t.Fatal(err)
		}
	}
	has := func(id, s string) func() bool {
		return func() bool { return ev.out[id] != nil && strings.Contains(ev.out[id].String(), s) }
	}
	open("a")
	ev.wait(t, has("a", "hi"))
	ts.Close("a")
	if !ts.Runs("main") || ts.Write("a", "x") == nil {
		t.Fatal("ended with its view, or the view still works")
	}
	open("b")
	ev.wait(t, has("b", "hi"))
	ev.wait(t, has("b", "24 80")) // drawn again
	open("c")                     // the view moves
	ev.wait(t, has("c", "hi"))
	ts.Close("b")
	if starts != 1 || !ts.Runs("main") || ts.Resize("c", 90, 30) != nil {
		t.Fatalf("started %d times", starts)
	}
	ts.Stop("main")
	ev.wait(t, func() bool { _, done := ev.end["c"]; return done })
	if ts.Runs("main") || ends != 1 {
		t.Errorf("runs %v, released %d times", ts.Runs("main"), ends)
	}
	open("d")
	ts.Close("d")
	ts.CloseAll()
	if ts.Runs("main") || starts != 2 || ends != 2 {
		t.Errorf("left running: started %d, ended %d", starts, ends)
	}
}

func TestOpenManager(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho started; sleep 60\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "jm"), []byte("#!/bin/sh\necho jm version old\n"), 0o755)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	a, err := NewApp(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.shutdown()
	running := func() bool {
		var snap jm.Snapshot
		res, _ := a.Call("Snapshot", "")
		json.Unmarshal([]byte(res), &snap)
		return len(snap.Managers) == 1 && snap.Managers[0].Running
	}
	if _, err := a.Call("CreateManager", `{"name":"main","agent":"sh"}`); err == nil {
		t.Error("any program accepted")
	}
	if _, err := a.Call("CreateManager", `{"name":"main","agent":"claude"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.OpenManager("t-1", "ghost", 80, 24); err == nil || running() {
		t.Error("started what is not an agent")
	}
	if w, err := a.OpenManager("t-2", "main", 80, 24); err != nil || !strings.Contains(w, "version old") || !running() {
		t.Errorf("open: %q %v", w, err)
	}
	if _, err := a.Call("DeleteManager", `{"name":"main"}`); err == nil {
		t.Error("deleted while it runs")
	}
	a.StopManager("main")
	if running() {
		t.Error("still runs")
	}
	if _, err := a.Call("DeleteManager", `{"name":"main"}`); err != nil {
		t.Error(err)
	}
}
