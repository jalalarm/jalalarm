package jm

import (
	"context"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/internal/testutil"
)

func TestMasks(t *testing.T) {
	for _, c := range []struct {
		mask, repo string
		want       bool
	}{
		{"team/api", "team/api", true},
		{"team/*", "team/api", true},
		{"team/*", "team/sub/api", false},
		{"team/**", "team/sub/api", true},
		{"team/**", "team", false},
		{"team/**", "teams/api", false},
		{"team/**/api", "team/a/b/api", true},
		{"**", "team/api", true},
		{"**", "/Users/me/api", false},
		{"*/*/api", "/me/api", false},
		{"/Users/me/**", "/Users/me/x/api", true},
		{"lib-*", "team/lib-a", false},
	} {
		if got := maskMatches(c.mask, c.repo); got != c.want {
			t.Errorf("%s on %s: %v", c.mask, c.repo, got)
		}
	}
	for _, bad := range []string{"team/[a", "team//api", "team/a**", "/"} {
		if s, err := checkMask(bad); err == nil {
			t.Errorf("accepted %q as %q", bad, s)
		}
	}
}

func TestWorkspaceRules(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	cs := testutil.NewCompanyServer(t, "gl.company.test", "glab", `[{"path_with_namespace":"team/lib-a"},{"path_with_namespace":"team/sub/docs"},{"path_with_namespace":"team/lib-secrets"},{"path_with_namespace":"Other/Vault"},{"path_with_namespace":"team/app"}]`)
	for _, r := range []string{"team/lib-a", "team/sub/docs"} {
		cs.AddRepo(t, r)
	}
	// A context rule can't get around a deny mask of the workspace.
	c := &Context{Name: "co", Servers: []Server{{Host: cs.Host, Type: "gitlab"}}, AutoApprove: []RuleSpec{{Mode: "write", Repos: []string{"Other/*"}}}}
	if err := m.SaveContext(c); err != nil {
		t.Fatal(err)
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"co"}})
	if err != nil {
		t.Fatal(err)
	}
	rules := WorkspaceRules{Write: []string{" team/lib-* ", "team/lib-*", ""}, Read: []string{"https://gl.company.test/team/**"}, Deny: []string{"*-secrets", "gl.company.test/other/**"}}
	if err := m.SetRules(ft.Workspace, rules); err != nil {
		t.Fatal(err)
	}
	ws, _ := m.LoadWorkspace(ft.Workspace)
	if r := ws.Rules(); strings.Join(r.Write, " ") != "team/lib-*" || strings.Join(r.Read, " ") != "gl.company.test/team/**" || len(r.Deny) != 2 {
		t.Fatalf("saved %+v", r)
	}
	for _, c := range []struct{ repo, mode, want string }{
		{"team/lib-a", "write", ReqApproved},
		{"team/sub/docs", "read", ReqApproved},
		{"team/app", "write", ReqPending},
		{"team/lib-secrets", "read", ReqDenied},
		{"other/vault", "write", ReqDenied},
	} {
		r, err := m.SubmitRequest(ctx, ft, c.repo, c.mode, "test")
		if err != nil || r.Status != c.want || r.Auto != (c.want != ReqPending) {
			t.Errorf("%s %s: %+v %v", c.repo, c.mode, r, err)
		}
	}
	log, _ := m.RequestLog()
	if len(log) != 4 {
		t.Errorf("history: %d entries", len(log))
	}
	if m.SetRules(ft.Workspace, WorkspaceRules{Deny: []string{"a//b"}}) == nil {
		t.Error("bad mask saved")
	}
	if err := m.SetRules(ft.Workspace, WorkspaceRules{}); err != nil {
		t.Fatal(err)
	}
	if ws, _ := m.LoadWorkspace(ft.Workspace); len(ws.AutoApprove)+len(ws.AutoDeny) != 0 {
		t.Errorf("not cleared: %+v", ws)
	}
}
