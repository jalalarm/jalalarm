package jm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestProjects(t *testing.T) {
	m, _ := newTestManager(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refuse := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error with %q, got %v", want, err)
		}
	}
	refuse(m.NewProject("shop", "ghost"), "not found")
	for _, ws := range []string{"a", "b"} {
		_, err := m.NewWorkspace(ws, nil)
		must(err)
	}
	must(m.NewProject("shop", "a"))
	must(m.NewProject("other", "a"))
	refuse(m.NewProject("shop", "b"), "already exists")
	refuse(m.NewProject("x/y", "a"), "invalid project name")
	if fi, err := os.Stat(m.Home.Path("projects.db")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("projects.db: %v %v", fi, err)
	}

	first, err := m.NewSwimlane("shop", " Login\n", "# Why\n\n- sso\x1b[31m")
	must(err)
	second, err := m.NewSwimlane("shop", "Search", "")
	must(err)
	foreign, err := m.NewSwimlane("other", "X", "")
	must(err)
	_, err = m.NewSwimlane("ghost", "X", "")
	refuse(err, "jm get project")
	_, err = m.NewSwimlane("shop", " ", "")
	refuse(err, "missing title")
	id, err := m.NewTask(first, "Endpoint", "")
	must(err)
	_, err = m.NewTask(99, "X", "")
	refuse(err, "swimlane 99 not found")
	_, err = m.NewTask(first, "X", strings.Repeat("x", maxDescription+1))
	refuse(err, "too long")

	must(m.SetTask(id, TaskChange{Status: ptr("test"), Description: ptr("text"), Swimlane: &second}))
	refuse(m.SetTask(id, TaskChange{Status: ptr("later")}), "no column")
	refuse(m.SetTask(id, TaskChange{Swimlane: &foreign}), "belongs to project other")
	refuse(m.SetTask(id, TaskChange{Feature: ptr("ghost")}), "not found")
	refuse(m.SetTask(99, TaskChange{}), "task 99 not found")
	task, lane, err := m.LoadTask(id)
	must(err)
	if task.Status != "test" || task.Description != "text" || task.Title != "Endpoint" || lane.ID != second {
		t.Errorf("task: %+v in %+v", task, lane)
	}

	// A finished swimlane goes to the bottom, and comes back.
	must(m.SetSwimlane(first, SwimlaneChange{Finished: ptr(true)}))
	p, err := m.LoadProject("shop")
	must(err)
	if len(p.Swimlanes) != 2 || p.Swimlanes[0].ID != second || !p.Swimlanes[1].Finished || p.Swimlanes[1].Title != "Login" || p.Swimlanes[1].Description != "# Why\n\n- sso[31m" {
		t.Errorf("finished: %+v %+v", p.Swimlanes[0], p.Swimlanes[1])
	}
	must(m.SetSwimlane(first, SwimlaneChange{Finished: ptr(false)}))
	if p, _ = m.LoadProject("shop"); p.Swimlanes[0].ID != first {
		t.Error("not reopened")
	}

	// A default workspace can't be deleted.
	refuse(m.RemoveWorkspace("a"), "default of project other, shop")
	must(m.SetProject("shop", "b"))
	must(m.RemoveProject("other"))
	must(m.RemoveWorkspace("a"))

	must(m.RemoveSwimlane(second))
	_, _, err = m.LoadTask(id)
	refuse(err, "not found")
	refuse(m.RemoveTask(id), "not found")

	// Another process has the same home open and writes at the same time.
	other := &Manager{Home: m.Home, Engine: m.Engine, R: m.R}
	var wg sync.WaitGroup
	for _, x := range []*Manager{m, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if _, err := x.NewTask(first, "T", ""); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if p, _ = other.LoadProject("shop"); len(p.Swimlanes[0].Tasks) != 40 {
		t.Errorf("%d tasks", len(p.Swimlanes[0].Tasks))
	}
}

// taskSetup has a project with one swimlane, and a feature "f" and "g".
func taskSetup(t *testing.T) (m *Manager, se *sessEngine, f, g *Feature, lane int64) {
	t.Helper()
	m, fe := newTestManager(t)
	se = &sessEngine{fakeEngine: fe}
	m.Engine = se
	var err error
	if f, err = newFeature(context.Background(), m, featureOpts{Name: "f"}); err != nil {
		t.Fatal(err)
	}
	if g, err = newFeature(context.Background(), m, featureOpts{Name: "g"}); err != nil {
		t.Fatal(err)
	}
	if err := m.NewProject("shop", "f"); err != nil {
		t.Fatal(err)
	}
	if lane, err = m.NewSwimlane("shop", "Login with SSO", "Use *OIDC*."); err != nil {
		t.Fatal(err)
	}
	return
}

func TestStartTask(t *testing.T) {
	ctx := context.Background()
	m, se, f, _, lane := taskSetup(t)
	id, _ := m.NewTask(lane, "Endpoint", "POST /login")
	m.NewTask(lane, "Form", "")
	m.SetTask(id, TaskChange{Status: ptr("design")})

	if _, err := m.StartTask(ctx, id, f, []string{"bash"}, true); err == nil || !strings.Contains(err.Error(), "only claude and codex") {
		t.Errorf("bash: %v", err)
	}
	if _, err := m.StartTask(ctx, 99, f, []string{"claude"}, true); err == nil {
		t.Error("started on a task that does not exist")
	}
	se.calls = nil
	name, err := m.StartTask(ctx, id, f, []string{"claude", "--model", "opus"}, true)
	if err != nil || name != "task-1" {
		t.Fatal(name, err)
	}
	calls := strings.Join(se.calls, "\n")
	for _, s := range []string{"-- claude Work on this task.", "Task 1 of project shop: Endpoint", "POST /login", "in column design", "Login with SSO", "Use *OIDC*.", "- Form (task 2, todo)",
		"--settings {\"hooks\":", TaskCLI + " ask 1 ", TaskCLI + " resume 1 ", "--model opus"} {
		if !strings.Contains(calls, s) {
			t.Errorf("missing %q in\n%s", s, calls)
		}
	}
	if task, _, _ := m.LoadTask(id); task.Feature != "f" || task.Session != "task-1" {
		t.Errorf("not linked: %+v", task)
	}
	if b, _ := os.ReadFile(filepath.Join(m.FeatureDir(f.Slug), "CLAUDE.md")); !strings.Contains(string(b), "move_task") {
		t.Errorf("CLAUDE.md: %s", b)
	}
	if fi, err := os.Stat(filepath.Join(m.feedDir(f.Slug), "bin", "jm-task")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("jm-task: %v %v", fi, err)
	}

	// Resumed, it goes on with its conversation: no first message again.
	se.exit("task-1", "claude")
	se.calls = nil
	if err := m.Resume(ctx, f, "task-1", true); err != nil {
		t.Fatal(err)
	}
	calls = strings.Join(se.calls, "\n")
	if strings.Contains(calls, "Work on this task") || !strings.Contains(calls, "-- claude --settings {") || !strings.Contains(calls, "--resume ") {
		t.Errorf("resume: %s", calls)
	}

	// Settings of the user are not replaced; a second session has its own name.
	se.calls = nil
	if name, err = m.StartTask(ctx, id, f, []string{"claude", "--settings", "mine.json"}, true); err != nil || name != "task-1-2" {
		t.Fatal(name, err)
	}
	if calls = strings.Join(se.calls, "\n"); strings.Contains(calls, "hooks") {
		t.Error("replaced the user's --settings")
	}
	se.calls = nil
	if name, err = m.StartTask(ctx, id, f, []string{"codex"}, true); err != nil {
		t.Fatal(err)
	}
	if calls = strings.Join(se.calls, "\n"); !strings.Contains(calls, "-- codex Work on this task.") || strings.Contains(calls, "--settings") {
		t.Errorf("codex: %s", calls)
	}

	// What is deleted is no longer linked.
	m.SetTask(id, TaskChange{Waiting: ptr(true)})
	if err := m.Terminate(ctx, f, name); err != nil {
		t.Fatal(err)
	}
	if task, _, _ := m.LoadTask(id); task.Feature != "f" || task.Session != "" || task.Waiting {
		t.Errorf("after the session: %+v", task)
	}
	if err := m.RemoveFeature(ctx, "f", true); err != nil {
		t.Fatal(err)
	}
	if task, _, _ := m.LoadTask(id); task.Feature != "" {
		t.Errorf("after the feature: %+v", task)
	}
}

// TestTaskCLI runs jm-task as an agent does, against the real tool server.
func TestTaskCLI(t *testing.T) {
	m, _, f, g, lane := taskSetup(t)
	mine, _ := m.NewTask(lane, `Say "hi" <b> \ é`, "line 1\n\tline 2")
	other, _ := m.NewTask(lane, "Not mine", "")
	m.SetTask(mine, TaskChange{Feature: ptr("f")})
	m.SetTask(other, TaskChange{Feature: ptr("g")})

	// Like sbx's gateway: it adds the name of the sandbox.
	sandbox := f.Sandbox
	h := m.mcpHandler("tok")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-SBX-Sandbox-Name", sandbox)
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()
	script := filepath.Join(t.TempDir(), "jm-task")
	os.WriteFile(script, taskCLI, 0o755)
	cli := func(args ...string) (string, bool) {
		c := exec.Command("sh", append([]string{script}, args...)...)
		c.Env = append(os.Environ(), "MCP_GATEWAY_URL="+ts.URL, "MCP_SENTINEL_TOKEN_NAME=T", "T=tok")
		out, err := c.CombinedOutput()
		return string(out), err == nil
	}
	task := func() *Task { x, _, _ := m.LoadTask(mine); return x }

	out, ok := cli("show")
	for _, s := range []string{`Task 1 of project shop: Say "hi" <b> \ `, "line 1\n\tline 2", "Login with SSO", "Not mine (task 2, todo)"} {
		if !ok || !strings.Contains(out, s) {
			t.Errorf("show: missing %q in %s", s, out)
		}
	}
	if out, ok := cli("move", "1", "implement"); !ok || out != "Task 1 is in implement.\n" || task().Status != "implement" {
		t.Errorf("move: %s", out)
	}
	question := "Which \"key\"?\nA \\ or B: $HOME `id`"
	if out, ok := cli("ask", "1", question); !ok || !task().Waiting || task().Question != question {
		t.Errorf("ask: %s %+v", out, task())
	}
	if _, ok := cli("ask", "1"); !ok || task().Question != question {
		t.Errorf("a hook dropped the question: %+v", task())
	}
	if out, ok := cli("resume", "1"); !ok || task().Waiting || task().Question != "" {
		t.Errorf("resume: %s %+v", out, task())
	}
	cli("move", "1", "done")
	if out, ok := cli("ask", "1"); !ok || task().Waiting {
		t.Errorf("a done task waits: %s", out)
	}
	for _, bad := range [][]string{{"move", "1", "later"}, {"move", "2", "done"}, {"show", "2"}, {"ask", "99", "x"}, {"move", "x", "done"}, {"nope"}, {"move", "1"}} {
		if out, ok := cli(bad...); ok || !strings.Contains(out, "jm-task: ") {
			t.Errorf("accepted %v: %s", bad, out)
		}
	}
	if x, _, _ := m.LoadTask(other); x.Status != "todo" || x.Waiting {
		t.Errorf("changed a task of another feature: %+v", x)
	}
	sandbox = g.Sandbox
	if out, ok := cli("show"); !ok || !strings.Contains(out, "Task 2 of project shop: Not mine") {
		t.Errorf("the other feature: %s", out)
	}
}
