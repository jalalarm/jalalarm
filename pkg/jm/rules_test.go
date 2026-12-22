package jm

import (
	"context"
	"path/filepath"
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
	rules := RequestRules{Write: []string{" team/lib-* ", "team/lib-*", ""}, Read: []string{"https://gl.company.test/team/**"}, Deny: []string{"*-secrets", "gl.company.test/other/**"}}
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
	if m.SetRules(ft.Workspace, RequestRules{Deny: []string{"a//b"}}) == nil {
		t.Error("bad mask saved")
	}
	if err := m.SetRules(ft.Workspace, RequestRules{}); err != nil {
		t.Fatal(err)
	}
	if ws, _ := m.LoadWorkspace(ft.Workspace); len(ws.AutoApprove)+len(ws.AutoDeny) != 0 {
		t.Errorf("not cleared: %+v", ws)
	}
}

// A context's masks hold in the workspaces that link it, and its deny masks
// win over approvals of the workspace and of other contexts.
func TestContextRules(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	cs := testutil.NewCompanyServer(t, "gl.company.test", "glab", `[{"path_with_namespace":"team/lib-a"},{"path_with_namespace":"team/docs"},{"path_with_namespace":"team/vault"},{"path_with_namespace":"team/app"}]`)
	for _, r := range []string{"team/lib-a", "team/docs"} {
		cs.AddRepo(t, r)
	}
	for _, c := range []*Context{
		{Name: "co", Prompt: "Use tabs.", Servers: []Server{{Host: cs.Host, Type: "gitlab"}}, Memory: "4g", AutoApprove: []RuleSpec{{Mode: "write", Repos: []string{"old"}}}},
		{Name: "strict"}, {Name: "unlinked"},
	} {
		if err := m.SaveContext(c); err != nil {
			t.Fatal(err)
		}
	}
	ft, err := newFeature(ctx, m, featureOpts{Name: "f", Contexts: []string{"co", "strict"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]RequestRules{
		"co":       {Write: []string{" team/lib-* ", "team/vault"}, Read: []string{"team/docs"}},
		"strict":   {Deny: []string{"Vault"}},
		"unlinked": {Write: []string{"**"}, Deny: []string{"**"}},
	} {
		if err := m.SetContextRules(name, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.SetRules(ft.Workspace, RequestRules{Write: []string{"team/vault"}}); err != nil {
		t.Fatal(err)
	}
	c, _ := m.Home.LoadContext("co")
	if r := c.Rules(); strings.Join(r.Write, " ") != "team/lib-* team/vault" || strings.Join(r.Read, " ") != "team/docs" || len(r.Deny) != 0 {
		t.Errorf("saved %+v", r)
	}
	if c.Prompt != "Use tabs." || c.Memory != "4g" || len(c.Servers) != 1 {
		t.Errorf("other settings changed: %+v", c)
	}
	for _, c := range []struct{ repo, mode, want string }{
		{"team/lib-a", "write", ReqApproved},
		{"team/docs", "read", ReqApproved},
		{"team/app", "write", ReqPending},
		{"team/vault", "read", ReqDenied},
	} {
		r, err := m.SubmitRequest(ctx, ft, c.repo, c.mode, "test")
		if err != nil || r.Status != c.want || r.Auto != (c.want != ReqPending) {
			t.Errorf("%s %s: %+v %v", c.repo, c.mode, r, err)
		}
	}
	if m.SetContextRules("co", RequestRules{Deny: []string{"a//b"}}) == nil {
		t.Error("bad mask saved")
	}
	if err := m.SetContextRules("strict", RequestRules{}); err != nil {
		t.Fatal(err)
	}
	if c, _ := m.Home.LoadContext("strict"); len(c.AutoApprove)+len(c.AutoDeny) != 0 {
		t.Errorf("not cleared: %+v", c)
	}
}

// TestRuleExamples: the examples on the app's rules page (Rules.tsx) cover
// what it says.
func TestRuleExamples(t *testing.T) {
	m, _ := newTestManager(t)
	repos := []string{"team/api", "team/lib-a", "team/sub/lib-b", "team/devops", "team/devops-tools", "devops/terraform", "team/devops/x"}
	for _, c := range []struct {
		mask, want string
	}{
		{"*", strings.Join(repos, " ")},
		{"team/api", "team/api"},
		{"Team/Api", "team/api"},
		{"team/lib-*", "team/lib-a"},
		{"team/**", "team/api team/lib-a team/sub/lib-b team/devops team/devops-tools team/devops/x"},
		{"gl.company.com/team/**", "team/api team/lib-a team/sub/lib-b team/devops team/devops-tools team/devops/x"},
		{"devops", "team/devops"},
		{"*devops*", "team/devops team/devops-tools"},
		{"**/devops/**", "devops/terraform team/devops/x"},
	} {
		var denied, approved []string
		for _, r := range repos {
			src := RepoSource{Kind: "gitlab", Host: "gl.company.com", FullName: r}
			if autoDenied(&Workspace{AutoDeny: []string{c.mask}}, nil, src) {
				denied = append(denied, r)
			}
			if m.autoApproved(&Workspace{AutoApprove: []RuleSpec{{Mode: "write", Repos: []string{c.mask}}}}, nil, src, "write") {
				approved = append(approved, r)
			}
		}
		if got := strings.Join(denied, " "); got != c.want {
			t.Errorf("deny %s: %s", c.mask, got)
		}
		if got := strings.Join(approved, " "); got != c.want {
			t.Errorf("approve %s: %s", c.mask, got)
		}
	}
	src := RepoSource{Kind: "gitlab", Host: "gl.other.com", FullName: "team/api"}
	if autoDenied(&Workspace{AutoDeny: []string{"gl.company.com/team/**"}}, nil, src) {
		t.Error("a mask with a server covers another one")
	}

	// Local repos: one directly in a local folder, one deeper.
	root, _ := filepath.EvalSymlinks(t.TempDir())
	testutil.NewRepo(t, filepath.Join(root, "tool"), false)
	testutil.NewRepo(t, filepath.Join(root, "sub", "deep"), false)
	ctxs := []*Context{{Name: "loc", LocalRoots: []string{root}}}
	for _, c := range []struct {
		mask, repo    string
		deny, approve bool
	}{
		{"*", "tool", true, true},
		{"*", "sub/deep", true, false},
		{root + "/**", "tool", true, true},
		{root + "/**", "sub/deep", true, true},
	} {
		src := RepoSource{Kind: "local", Path: filepath.Join(root, c.repo), Context: "loc"}
		if got := autoDenied(&Workspace{AutoDeny: []string{c.mask}}, ctxs, src); got != c.deny {
			t.Errorf("deny %s on %s: %v", c.mask, c.repo, got)
		}
		if got := m.autoApproved(&Workspace{AutoApprove: []RuleSpec{{Mode: "write", Repos: []string{c.mask}}}}, ctxs, src, "write"); got != c.approve {
			t.Errorf("approve %s on %s: %v", c.mask, c.repo, got)
		}
	}
}
