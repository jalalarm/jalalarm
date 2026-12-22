package jm

import (
	"context"
	"os"
	"strings"
	"testing"
)

func (f *fakeEngine) Start(context.Context, string) error { return nil }
func (f *fakeEngine) Sandboxes(ctx context.Context) ([]SandboxInfo, error) {
	var out []SandboxInfo
	for _, s := range f.created {
		out = append(out, SandboxInfo{Name: s.Name, Agent: s.Agent, State: StateRunning, CPUs: s.CPUs, Memory: s.Memory})
	}
	return out, nil
}
func (f *fakeEngine) Disk(context.Context) (DiskUse, error) { return DiskUse{}, nil }

// stateEngine is a fakeEngine whose sandboxes can be stopped and go missing.
type stateEngine struct {
	*fakeEngine
	states  map[string]string
	stops   int
	wakes   int // stops after which something starts the sandbox again
	removed []string
}

func (e *stateEngine) List(context.Context) (map[string]string, error) { return e.states, nil }
func (e *stateEngine) Sandboxes(context.Context) ([]SandboxInfo, error) {
	var out []SandboxInfo
	for n, st := range e.states {
		out = append(out, SandboxInfo{Name: n, State: st, Agent: "claude"})
	}
	return out, nil
}
func (e *stateEngine) Disk(context.Context) (DiskUse, error) {
	return DiskUse{Total: 100, Sandbox: map[string]int64{"mine": 7}}, nil
}
func (e *stateEngine) Start(_ context.Context, n string) error {
	e.states[n] = StateRunning
	return nil
}
func (e *stateEngine) Stop(_ context.Context, n string) error {
	if e.stops++; e.stops > e.wakes {
		e.states[n] = StateStopped
	}
	return nil
}
func (e *stateEngine) Remove(_ context.Context, n string) error {
	e.removed = append(e.removed, n)
	delete(e.states, n)
	return nil
}

func TestSandboxes(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	a, err := newFeature(ctx, m, featureOpts{Name: "feature/a", Ports: []int{3000}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := newFeature(ctx, m, featureOpts{Name: "feature/b"})
	if err != nil {
		t.Fatal(err)
	}
	left := "jm-" + m.Home.Hash() + "-gone"
	e := &stateEngine{fakeEngine: fe, states: map[string]string{a.Sandbox: StateRunning, "zz": StateRunning, "jm-000000-x": StateStopped, left: StateStopped}}
	m.Engine = e

	list, err := m.Sandboxes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range list.Sandboxes {
		got = append(got, s.Name+" "+s.Owner+" "+s.State+" "+s.Feature)
	}
	want := []string{a.Sandbox + " feature running feature/a", b.Sandbox + " feature missing feature/b", left + " leftover stopped ", "jm-000000-x other stopped ", "zz other running "}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("sandboxes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(list.Sandboxes[0].Ports) != 1 || list.Disk == nil || list.Disk.Total != 100 {
		t.Errorf("ports or disk: %+v %+v", list.Sandboxes[0], list.Disk)
	}

	// Only a leftover can be deleted.
	for _, n := range []string{a.Sandbox, "zz", "jm-000000-x", "jm-" + m.Home.Hash() + "-never"} {
		if err := m.RemoveSandbox(ctx, n); err == nil {
			t.Errorf("deleted %s", n)
		}
	}
	// A feature file that cannot be read may own it.
	broken := m.Home.Path("ws-meta", "broken.yaml")
	os.WriteFile(broken, []byte("name: [\n"), 0o600)
	if err := m.RemoveSandbox(ctx, left); err == nil {
		t.Error("deleted a sandbox although a feature is unreadable")
	}
	os.Remove(broken)
	if len(e.removed) != 0 {
		t.Fatalf("removed %v", e.removed)
	}
	if err := m.RemoveSandbox(ctx, left); err != nil || len(e.removed) != 1 || e.removed[0] != left {
		t.Errorf("leftover: %v %v", err, e.removed)
	}
}

func TestStopSandbox(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	ft, err := newFeature(ctx, m, featureOpts{Name: "feature/a"})
	if err != nil {
		t.Fatal(err)
	}
	e := &stateEngine{fakeEngine: fe, states: map[string]string{ft.Sandbox: StateRunning}, wakes: 1}
	m.Engine = e
	if err := m.StopSandbox(ctx, ft); err != nil || e.states[ft.Sandbox] != StateStopped || e.stops != 2 {
		t.Errorf("stop: %v, %s after %d stops", err, e.states[ft.Sandbox], e.stops)
	}
	if err := m.StopSandbox(ctx, ft); err != nil || e.stops != 2 {
		t.Errorf("stopping a stopped one: %v, %d stops", err, e.stops)
	}
	if err := m.StartSandbox(ctx, ft); err != nil || e.states[ft.Sandbox] != StateRunning {
		t.Errorf("start: %v, %s", err, e.states[ft.Sandbox])
	}
	e.wakes = 100
	if err := m.StopSandbox(ctx, ft); err == nil {
		t.Error("said it is stopped while it runs")
	}
	delete(e.states, ft.Sandbox)
	if err := m.StartSandbox(ctx, ft); err == nil {
		t.Error("started a missing sandbox")
	}
}

func TestParseSandboxes(t *testing.T) {
	got, err := parseSandboxes(`[{"name":"jm-1-a","agent":"claude","status":"stopped","last_used_at":"2026-12-22T00:59:06.574951Z","cpus":4,"memory":"4g","created_at":"2026-12-21T23:37:16Z"}]`)
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if s := got[0]; s.Agent != "claude" || s.State != StateStopped || s.CPUs != 4 || s.Memory != "4g" || s.LastUsed.Year() != 2026 || s.Created.Day() != 21 {
		t.Errorf("%+v", s)
	}
	d, err := parseDisk(`{"containers":[{"name":"jm-1-a","size":100}],"volumes":[{"name":"jm-1-a-docker","size":20},{"name":"x","size":3}],
		"summaries":[{"type":"Images","size":500,"reclaimable":300},{"type":"Containers","size":100,"reclaimable":100},{"type":"Local Volumes","size":23}]}`)
	if err != nil || d.Total != 623 || d.Reclaimable != 300 || d.Sandbox["jm-1-a"] != 120 {
		t.Errorf("%+v %v", d, err)
	}
}
