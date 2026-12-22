package jm

import (
	"context"
	"strings"
	"testing"
)

func TestImages(t *testing.T) {
	ctx := context.Background()
	m, fe := newTestManager(t)
	h := m.Home
	if err := h.SaveAgents([]Agent{{"Mine", "claude --model opus"}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Image{
		{"", "claude", "docker.io/a/b:1"},
		{"claude", "claude", "docker.io/a/b:1"},
		{"x", "vim", "docker.io/a/b:1"},
		{"x", "claude", ""},
		{"x", "claude", "acme/claude:1"},
		{"x", "claude", "--privileged"},
		{"x", "claude", "-v.io/a"},
		{"x", "claude", "./kit/a"},
		{"x", "claude", "docker.io/a b"},
	} {
		if err := h.SaveImage(bad, true); err == nil {
			t.Errorf("saved %+v", bad)
		}
	}
	if err := h.SaveImage(Image{Name: "go", Template: " docker.io/acme/go:1 "}, false); err == nil {
		t.Error("changed an image that does not exist")
	}
	if err := h.SaveImage(Image{Name: "go", Template: " docker.io/acme/go:1 "}, true); err != nil {
		t.Fatal(err)
	}
	if err := h.SaveImage(Image{Name: "go", Template: "docker.io/acme/go:2"}, true); err == nil {
		t.Error("created an image twice")
	}

	if _, err := m.NewWorkspace("w", nil); err != nil {
		t.Fatal(err)
	}
	a, err := m.NewFeature(ctx, NewOpts{Name: "a", Workspace: "w", Image: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if s := fe.created[0]; s.Agent != "claude" || s.Template != "docker.io/acme/go:1" || a.Image != "go" {
		t.Errorf("created %+v for %+v", s, a)
	}
	// A stock image, and none: the agent's own container image.
	for name, o := range map[string]NewOpts{"b": {Image: "shell"}, "c": {Agent: "shell"}} {
		o.Name, o.Workspace = name, "w"
		if _, err := m.NewFeature(ctx, o); err != nil {
			t.Fatal(err)
		}
		if s := fe.created[len(fe.created)-1]; s.Agent != "shell" || s.Template != "" {
			t.Errorf("%s: created %+v", name, s)
		}
	}
	if _, err := m.NewFeature(ctx, NewOpts{Name: "d", Workspace: "w", Image: "nope"}); err == nil || !strings.Contains(err.Error(), "jm get image") {
		t.Errorf("unknown image: %v", err)
	}
	if _, err := m.NewFeature(ctx, NewOpts{Name: "d", Workspace: "w", Image: "go", Agent: "codex"}); err == nil {
		t.Error("took an image and another agent")
	}

	// Deleting it leaves the feature and the other settings alone.
	if err := h.RemoveImage("go"); err != nil {
		t.Fatal(err)
	}
	if err := h.RemoveImage("go"); err == nil {
		t.Error("deleted twice")
	}
	if ag, _ := h.Agents(); len(ag) != 1 || ag[0].Name != "Mine" {
		t.Errorf("agents lost: %v", ag)
	}
	if ft, err := m.LoadFeature("a"); err != nil || ft.Image != "go" {
		t.Errorf("feature: %+v %v", ft, err)
	}
}

func TestSbxCreateWithImage(t *testing.T) {
	r := &recRunner{}
	if err := (Sbx{R: r}).Create(context.Background(), SandboxSpec{Name: "n", Agent: "claude", Template: "docker.io/a/b:1", Mounts: []Mount{{Host: "/x"}}}); err != nil {
		t.Fatal(err)
	}
	if want := "--template docker.io/a/b:1 claude /x"; !strings.HasSuffix(r.calls[0], want) {
		t.Errorf("%q does not end with %q", r.calls[0], want)
	}
}
