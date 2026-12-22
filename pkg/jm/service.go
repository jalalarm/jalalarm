package jm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Service is jm as a set of JSON calls. The GUI calls it in-process for the
// machine it runs on, and through `jm api` over ssh for remote hosts, so
// both work the same way. Every call takes one params struct and returns
// one result.
type Service struct {
	M *Manager

	// ManagerRuns tells whether this program runs a manager agent; may be nil.
	ManagerRuns func(name string) bool

	// reading is held while a snapshot runs commands in sandboxes, which would
	// start one that is being stopped.
	reading sync.RWMutex

	mu       sync.Mutex
	mcpStop  context.CancelFunc
	mcpErr   string
	warnings []Warning
	warned   map[string]time.Time // when each text came last
	warnID   int
}

// NewService wraps a manager; the warnings it prints are kept for Snapshot.
func NewService(m *Manager) *Service {
	s := &Service{M: m, warned: map[string]time.Time{}}
	m.Out = logWriter{s}
	return s
}

// Warning is a problem that failed no call, so the app has to be told.
type Warning struct {
	ID   int    `json:"id"` // grows
	Text string `json:"text"`
}

const maxWarnings = 20

// logWriter picks the warnings out of the manager's messages. One that keeps
// coming back, as from a page that reloads, is kept once.
type logWriter struct{ s *Service }

func (w logWriter) Write(p []byte) (int, error) {
	s := w.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if text, ok := strings.CutPrefix(strings.TrimSpace(string(p)), "warning: "); ok {
		last := s.warned[text]
		s.warned[text] = time.Now()
		if time.Since(last) > time.Minute {
			s.warnID++
			s.warnings = append(s.warnings, Warning{s.warnID, text})
			s.warnings = s.warnings[max(0, len(s.warnings)-maxWarnings):]
		}
	}
	return len(p), nil
}

// ---- views

// Snapshot is everything the sidebar and lists show, in one call.
type Snapshot struct {
	Home        string          `json:"home"`
	Version     string          `json:"version"`
	OS          string          `json:"os"`
	Contexts    []ContextView   `json:"contexts"`
	Workspaces  []WorkspaceView `json:"workspaces"`
	Requests    []*Request      `json:"requests"` // pending, oldest first
	MCP         MCPStatus       `json:"mcp"`
	Agents      []Agent         `json:"agents"`
	Managers    []ManagerView   `json:"managers"`
	Projects    []*Project      `json:"projects"`
	Images      []Image         `json:"images"`       // the user's own
	StockAgents []string        `json:"stock_agents"` // agents sbx has an image for
	ClaudeToken bool            `json:"claude_token"`
	Warnings    []Warning       `json:"warnings"` // the last ones, oldest first
}

// ManagerView is a manager agent. Running is only known of those this
// program started.
type ManagerView struct {
	ManagerAgent
	Running bool `json:"running"`
}

type ContextView struct {
	Name       string        `json:"name"`
	Items      []ContextItem `json:"items"`
	Rules      RequestRules  `json:"rules"`
	Settings   *Context      `json:"settings"`
	Workspaces []string      `json:"workspaces"`
}

// WorkspaceView is a workspace with its features.
type WorkspaceView struct {
	Name     string        `json:"name"`
	Contexts []string      `json:"contexts"`
	Rules    RequestRules  `json:"rules"`
	Features []FeatureView `json:"features"`
	Created  time.Time     `json:"created"`
}

type FeatureView struct {
	Name      string        `json:"name"`
	Folder    string        `json:"folder"`
	Sandbox   string        `json:"sandbox"`
	State     string        `json:"state"`
	Agent     string        `json:"agent"`
	Workspace string        `json:"workspace"`
	Repos     []RepoView    `json:"repos"`
	Sessions  []SessionInfo `json:"sessions"`
	Ports     []PortMap     `json:"ports"`
	Pending   int           `json:"pending"`
	Created   time.Time     `json:"created"`
}

// RepoView is a feature's clone of a repo. Source is the repo's full path,
// Name the folder of the clone.
type RepoView struct {
	Name   string `json:"name"`
	Mode   string `json:"mode"`
	Source string `json:"source"`
	PR     string `json:"pr,omitempty"`
}

// MCPStatus says who serves the agent tools and approvals for this home.
type MCPStatus struct {
	Running bool   `json:"running"`
	Owner   string `json:"owner"` // "this app", "jm mcp (pid N)" or ""
	Port    int    `json:"port"`
	Error   string `json:"error,omitempty"`
}

type RepoStatusView struct {
	Name        string `json:"name"`
	Mode        string `json:"mode"`
	Source      string `json:"source"`
	Branch      string `json:"branch"`
	Commits     int    `json:"commits"`
	Uncommitted int    `json:"uncommitted"`
	Pushed      bool   `json:"pushed"`
	Error       string `json:"error,omitempty"`
}

type PushResultView struct {
	Repo   string `json:"repo"`
	Source string `json:"source"`
	Target string `json:"target"`
	Commit string `json:"commit"`
	PR     string `json:"pr,omitempty"`
	Note   string `json:"note,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ---- params

type Empty struct{}

type FeatureParams struct {
	Feature string `json:"feature"`
}

type CreateWorkspaceParams struct {
	Name     string   `json:"name"`
	Contexts []string `json:"contexts"`
}

type CreateFeatureParams struct {
	WS            string   `json:"ws"`
	Name          string   `json:"name"`
	Repos         []string `json:"repos"`      // to work on, full paths
	ReadRepos     []string `json:"read_repos"` // read-only references, full paths
	Ports         []int    `json:"ports"`
	Agent         string   `json:"agent"` // a program; only without an image
	Image         string   `json:"image"`
	AllowSSHAgent bool     `json:"allow_ssh_agent"`
}

type DeleteFeatureParams struct {
	Name  string `json:"name"`
	Force bool   `json:"force"`
}

// DeleteCloneParams names a feature's clone by its folder.
type DeleteCloneParams struct {
	Feature string `json:"feature"`
	Name    string `json:"name"`
	Force   bool   `json:"force"`
}

type SaveContextParams struct {
	Context *Context `json:"context"`
	Create  bool     `json:"create"` // refuse if it exists
}

type NameParams struct {
	Name string `json:"name"`
}

type LinkParams struct {
	WS      string `json:"ws"`
	Context string `json:"context"`
}

type AddRepoParams struct {
	Feature  string `json:"feature"`
	Ref      string `json:"ref"` // full path
	As       string `json:"as"`
	ReadOnly bool   `json:"read_only"`
}

type RunParams struct {
	Feature string   `json:"feature"`
	Session string   `json:"session"`
	Argv    []string `json:"argv"`
	Dir     string   `json:"dir"`
}

type SessionParams struct {
	Feature string `json:"feature"`
	Session string `json:"session"`
	Window  string `json:"window"`
}

type CloseWindowParams struct {
	Feature string `json:"feature"`
	Session string `json:"session"`
	Name    string `json:"name"`
	Index   int    `json:"index"`
}

type PushParams struct {
	Feature   string   `json:"feature"`
	Repos     []string `json:"repos"`
	PR        bool     `json:"pr"`
	Upstream  bool     `json:"upstream"`
	ForcePush bool     `json:"force_push"`
}

type FetchParams struct {
	Feature string   `json:"feature"`
	Repos   []string `json:"repos"`
}

type DecideParams struct {
	Slug string `json:"slug"`
	ID   string `json:"id"`
	Mode string `json:"mode"` // write | read | deny
}

type TokenParams struct {
	Token string `json:"token"`
}

type MCPParams struct {
	Port int `json:"port"`
}

type ContextReposParams struct {
	Name  string `json:"name"`
	Query string `json:"query"`
	From  string `json:"from"` // "" (all), "local", "remote", or a server as in Server.String
}

// ContextReposResult has the repos found, and the servers that could not be
// asked, with the reason.
type ContextReposResult struct {
	Repos  []CatalogRepo  `json:"repos"`
	More   bool           `json:"more"` // the servers have more that match
	Failed []ServerStatus `json:"failed"`
}

// ServerLoginParams names a server; Type may be empty to find it out.
type ServerLoginParams struct {
	Host    string `json:"host"`
	Type    string `json:"type"`
	Refresh bool   `json:"refresh"`
}

// ---- calls

// Snapshot reads the home and every sandbox's sessions. Sessions of running
// sandboxes are read in parallel.
func (s *Service) Snapshot(ctx context.Context, _ Empty) (*Snapshot, error) {
	m := s.M
	snap := &Snapshot{Home: m.Home.Dir, Version: Version, OS: runtime.GOOS, StockAgents: StockAgents}
	var err error
	if snap.Agents, err = m.Home.Agents(); err != nil {
		return nil, err
	}
	managers, err := m.Home.Managers()
	if err != nil {
		return nil, err
	}
	for _, a := range managers {
		snap.Managers = append(snap.Managers, ManagerView{a, s.ManagerRuns != nil && s.ManagerRuns(a.Name)})
	}
	if snap.Projects, err = m.Projects(); err != nil {
		return nil, err
	}
	if snap.Images, err = m.Home.Images(); err != nil {
		return nil, err
	}
	wss, err := m.Workspaces()
	if err != nil {
		return nil, err
	}
	all, err := m.Features()
	if err != nil {
		return nil, err
	}
	used := map[string][]string{}
	for _, ws := range wss {
		for _, n := range ws.Contexts {
			used[n] = append(used[n], ws.Name)
		}
	}
	names, err := m.Home.ListContexts()
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		c, err := m.Home.LoadContext(n)
		if err != nil {
			continue
		}
		snap.Contexts = append(snap.Contexts, ContextView{Name: n, Items: c.Items(used[n]), Rules: c.Rules(), Settings: c, Workspaces: used[n]})
	}
	s.reading.RLock()
	states, _ := m.Engine.List(ctx)
	views := make([]FeatureView, len(all))
	var wg sync.WaitGroup
	for i, ft := range all {
		state, ok := states[ft.Sandbox]
		if !ok {
			state = StateMissing
		}
		v := FeatureView{Name: ft.Name, Workspace: ft.Workspace, Folder: m.FeatureDir(ft.Slug), Sandbox: ft.Sandbox, State: state,
			Agent: ft.Agent, Ports: ft.Ports, Created: ft.Created}
		for _, n := range sortedRepoNames(ft) {
			e := ft.Repos[n]
			v.Repos = append(v.Repos, RepoView{Name: n, Mode: e.Mode, Source: e.Source.String(), PR: e.PR})
		}
		pend, _ := m.Requests(ft.Slug, ReqPending)
		v.Pending = len(pend)
		views[i] = v
		wg.Add(1)
		go func(i int, ft *Feature, running bool) {
			defer wg.Done()
			views[i].Sessions, _ = m.Sessions(ctx, ft, running)
		}(i, ft, state == StateRunning)
	}
	wg.Wait()
	s.reading.RUnlock()
	for _, ws := range wss {
		v := WorkspaceView{Name: ws.Name, Contexts: ws.Contexts, Rules: ws.Rules(), Created: ws.Created}
		for _, f := range views {
			if f.Workspace == ws.Name {
				v.Features = append(v.Features, f)
			}
		}
		snap.Workspaces = append(snap.Workspaces, v)
	}
	pend, _ := m.Requests("", ReqPending)
	sort.Slice(pend, func(i, j int) bool { return pend[i].Created.Before(pend[j].Created) })
	snap.Requests = pend
	snap.MCP = s.mcpStatus()
	tok, _ := m.ClaudeToken()
	snap.ClaudeToken = tok != ""
	s.mu.Lock()
	snap.Warnings = append([]Warning{}, s.warnings...)
	s.mu.Unlock()
	return snap, nil
}

// Version is jm's version on this machine.
func (s *Service) Version(_ context.Context, _ Empty) (string, error) { return Version, nil }

func (s *Service) load(name string) (*Feature, error) {
	if name == "" {
		return nil, errors.New("missing feature")
	}
	return s.M.LoadFeature(name)
}

func (s *Service) CreateWorkspace(_ context.Context, p CreateWorkspaceParams) (string, error) {
	ws, err := s.M.NewWorkspace(p.Name, p.Contexts)
	if err != nil {
		return "", err
	}
	return ws.Name, nil
}

func (s *Service) DeleteWorkspace(_ context.Context, p NameParams) (Empty, error) {
	return Empty{}, s.M.RemoveWorkspace(p.Name)
}

func (s *Service) CreateFeature(ctx context.Context, p CreateFeatureParams) (string, error) {
	agent := ""
	if p.Image == "" {
		agent = sandboxAgent(p.Agent)
	}
	ft, err := s.M.NewFeature(ctx, NewOpts{Name: p.Name, Workspace: p.WS, Repos: p.Repos, ReadRepos: p.ReadRepos, Ports: p.Ports,
		Agent: agent, Image: p.Image, AllowSSHAgent: p.AllowSSHAgent})
	if err != nil {
		return "", err
	}
	return ft.Name, nil
}

func (s *Service) DeleteFeature(ctx context.Context, p DeleteFeatureParams) (Empty, error) {
	return Empty{}, s.M.RemoveFeature(ctx, p.Name, p.Force)
}

// Sandboxes lists every sandbox on this computer.
func (s *Service) Sandboxes(ctx context.Context, _ Empty) (SandboxList, error) {
	return s.M.Sandboxes(ctx)
}

func (s *Service) StartSandbox(ctx context.Context, p FeatureParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	return Empty{}, s.M.StartSandbox(ctx, ft)
}

func (s *Service) StopSandbox(ctx context.Context, p FeatureParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	s.reading.Lock()
	defer s.reading.Unlock()
	return Empty{}, s.M.StopSandbox(ctx, ft)
}

// DeleteSandbox deletes a leftover one, see Manager.RemoveSandbox.
func (s *Service) DeleteSandbox(ctx context.Context, p NameParams) (Empty, error) {
	return Empty{}, s.M.RemoveSandbox(ctx, p.Name)
}

// SaveImageParams are an image and whether it is new.
type SaveImageParams struct {
	Image  Image `json:"image"`
	Create bool  `json:"create"`
}

func (s *Service) SaveImage(_ context.Context, p SaveImageParams) (Empty, error) {
	return Empty{}, s.M.Home.SaveImage(p.Image, p.Create)
}

func (s *Service) DeleteImage(_ context.Context, p NameParams) (Empty, error) {
	return Empty{}, s.M.Home.RemoveImage(p.Name)
}

// CreateManagerParams name a manager agent and what it runs.
type CreateManagerParams struct {
	Name  string `json:"name"`
	Agent string `json:"agent"`
}

func (s *Service) CreateManager(_ context.Context, p CreateManagerParams) (Empty, error) {
	return Empty{}, s.M.Home.AddManager(p.Name, p.Agent)
}

func (s *Service) DeleteManager(_ context.Context, p NameParams) (Empty, error) {
	return Empty{}, s.M.Home.RemoveManager(p.Name)
}

func (s *Service) SaveContext(_ context.Context, p SaveContextParams) (Empty, error) {
	c := p.Context
	if c == nil {
		return Empty{}, errors.New("missing context")
	}
	if p.Create {
		if _, err := s.M.Home.LoadContext(c.Name); err == nil {
			return Empty{}, fmt.Errorf("context %s exists", c.Name)
		}
	}
	for i := range c.Local {
		c.Local[i] = expandTilde(c.Local[i])
	}
	for i := range c.LocalRoots {
		c.LocalRoots[i] = expandTilde(c.LocalRoots[i])
	}
	return Empty{}, s.M.SaveContext(c)
}

func (s *Service) DeleteContext(_ context.Context, p NameParams) (Empty, error) {
	return Empty{}, s.M.RemoveContext(p.Name)
}

// ContextRepos finds repos a context offers, see SearchOffered.
func (s *Service) ContextRepos(ctx context.Context, p ContextReposParams) (ContextReposResult, error) {
	c, err := s.M.Home.LoadContext(p.Name)
	if err != nil {
		return ContextReposResult{}, err
	}
	var res ContextReposResult
	res.Repos, res.More, res.Failed = s.M.SearchOffered(ctx, c, p.Query, p.From)
	return res, nil
}

// ServerGroupsParams names a server and what its groups should contain.
type ServerGroupsParams struct {
	Host  string `json:"host"`
	Type  string `json:"type"`
	Query string `json:"query"`
}

// ServerGroupsResult has the groups found, and whether there are more.
type ServerGroupsResult struct {
	Groups []string `json:"groups"`
	More   bool     `json:"more"`
}

// ServerGroups finds groups the user could limit a server to.
func (s *Service) ServerGroups(ctx context.Context, p ServerGroupsParams) (ServerGroupsResult, error) {
	sv, err := Server{Host: p.Host, Type: p.Type}.check()
	if err != nil {
		return ServerGroupsResult{}, err
	}
	var res ServerGroupsResult
	res.Groups, res.More, err = s.M.ServerGroups(ctx, sv, p.Query)
	return res, err
}

// ServerLogin says whether this computer is logged in to a server. The host
// may be given with a group or as a URL, as in ParseServer.
func (s *Service) ServerLogin(ctx context.Context, p ServerLoginParams) (ServerStatus, error) {
	sv, err := ParseServer(p.Host)
	if err != nil {
		return ServerStatus{}, err
	}
	return s.M.ServerLogin(ctx, sv.Host, p.Type, p.Refresh), nil
}

func (s *Service) Link(_ context.Context, p LinkParams) (Empty, error) {
	_, err := s.M.LinkContext(p.WS, p.Context)
	return Empty{}, err
}

func (s *Service) Unlink(_ context.Context, p LinkParams) (Empty, error) {
	return Empty{}, s.M.UnlinkContext(p.WS, p.Context)
}

// SetRulesParams are the masks of a workspace.
type SetRulesParams struct {
	WS    string       `json:"ws"`
	Rules RequestRules `json:"rules"`
}

func (s *Service) SetRules(_ context.Context, p SetRulesParams) (Empty, error) {
	return Empty{}, s.M.SetRules(p.WS, p.Rules)
}

// SetContextRulesParams are the masks of a context.
type SetContextRulesParams struct {
	Context string       `json:"context"`
	Rules   RequestRules `json:"rules"`
}

func (s *Service) SetContextRules(_ context.Context, p SetContextRulesParams) (Empty, error) {
	return Empty{}, s.M.SetContextRules(p.Context, p.Rules)
}

// ProjectParams are a board and its default workspace.
type ProjectParams struct {
	Name      string `json:"name"`
	Workspace string `json:"workspace"`
}

func (s *Service) CreateProject(_ context.Context, p ProjectParams) (Empty, error) {
	return Empty{}, s.M.NewProject(p.Name, p.Workspace)
}

func (s *Service) SetProject(_ context.Context, p ProjectParams) (Empty, error) {
	return Empty{}, s.M.SetProject(p.Name, p.Workspace)
}

func (s *Service) DeleteProject(_ context.Context, p NameParams) (Empty, error) {
	return Empty{}, s.M.RemoveProject(p.Name)
}

// IDParams name a swimlane or a task.
type IDParams struct {
	ID int64 `json:"id"`
}

type CreateSwimlaneParams struct {
	Project     string `json:"project"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (s *Service) CreateSwimlane(_ context.Context, p CreateSwimlaneParams) (int64, error) {
	return s.M.NewSwimlane(p.Project, p.Title, p.Description)
}

type SetSwimlaneParams struct {
	ID int64 `json:"id"`
	SwimlaneChange
}

func (s *Service) SetSwimlane(_ context.Context, p SetSwimlaneParams) (Empty, error) {
	return Empty{}, s.M.SetSwimlane(p.ID, p.SwimlaneChange)
}

func (s *Service) DeleteSwimlane(_ context.Context, p IDParams) (Empty, error) {
	return Empty{}, s.M.RemoveSwimlane(p.ID)
}

type CreateTaskParams struct {
	Swimlane    int64  `json:"swimlane"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (s *Service) CreateTask(_ context.Context, p CreateTaskParams) (int64, error) {
	return s.M.NewTask(p.Swimlane, p.Title, p.Description)
}

type SetTaskParams struct {
	ID int64 `json:"id"`
	TaskChange
}

func (s *Service) SetTask(_ context.Context, p SetTaskParams) (Empty, error) {
	return Empty{}, s.M.SetTask(p.ID, p.TaskChange)
}

func (s *Service) DeleteTask(_ context.Context, p IDParams) (Empty, error) {
	return Empty{}, s.M.RemoveTask(p.ID)
}

type StartTaskParams struct {
	ID      int64    `json:"id"`
	Feature string   `json:"feature"`
	Argv    []string `json:"argv"`
}

// StartTask starts an agent on a task and returns the name of its session.
func (s *Service) StartTask(ctx context.Context, p StartTaskParams) (string, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return "", err
	}
	return s.M.StartTask(ctx, p.ID, ft, p.Argv, true)
}

// AddRepo clones a repo into a feature and returns its folder name.
func (s *Service) AddRepo(ctx context.Context, p AddRepoParams) (string, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return "", err
	}
	mode := "write"
	if p.ReadOnly {
		mode = "read"
	}
	e, err := s.M.AddFullRepo(ctx, ft, p.Ref, AddOpts{As: p.As, Mode: mode})
	if err != nil {
		return "", err
	}
	return e.Name, nil
}

// DeleteClone removes one repo from a feature.
func (s *Service) DeleteClone(ctx context.Context, p DeleteCloneParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	return Empty{}, s.M.RemoveRepo(ctx, ft, p.Name, p.Force)
}

func (s *Service) RepoStatus(ctx context.Context, p FeatureParams) ([]RepoStatusView, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return nil, err
	}
	sts, err := s.M.Status(ctx, ft)
	if err != nil {
		return nil, err
	}
	out := []RepoStatusView{}
	for _, st := range sts {
		v := RepoStatusView{Name: st.Repo.Name, Mode: st.Repo.Mode, Source: st.Repo.Source.String(), Branch: st.Branch,
			Commits: st.Ahead, Uncommitted: st.Dirty, Pushed: st.Ahead == 0 || !st.Unpushed}
		if st.Err != nil {
			v.Error = st.Err.Error()
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) Diff(ctx context.Context, p FeatureParams) (string, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return "", err
	}
	return s.M.DiffText(ctx, ft)
}

func (s *Service) Push(ctx context.Context, p PushParams) ([]PushResultView, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return nil, err
	}
	res, err := s.M.Push(ctx, ft, PushOpts{PR: p.PR, Upstream: p.Upstream, ForcePush: p.ForcePush, Only: p.Repos})
	out := []PushResultView{}
	for _, r := range res {
		v := PushResultView{Repo: r.Repo, Source: ft.Repos[r.Repo].Source.String(), Target: r.Target, Commit: r.Commit, PR: r.PR, Note: r.Note}
		if r.Err != nil {
			v.Error = r.Err.Error()
		}
		out = append(out, v)
	}
	return out, err
}

// Fetch refreshes origin/* of a feature's write repos, or only of those named,
// and returns their full paths.
func (s *Service) Fetch(ctx context.Context, p FetchParams) ([]string, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return nil, err
	}
	return s.M.Fetch(ctx, ft, p.Repos)
}

// AgentsParams are the agents to offer.
type AgentsParams struct {
	Agents []Agent `json:"agents"`
}

// SaveAgents sets the agents and returns what is offered now.
func (s *Service) SaveAgents(_ context.Context, p AgentsParams) ([]Agent, error) {
	if err := s.M.Home.SaveAgents(p.Agents); err != nil {
		return nil, err
	}
	return s.M.Home.Agents()
}

// Run starts a command in a session without attaching (the GUI attaches
// through AttachCommand).
func (s *Service) Run(ctx context.Context, p RunParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	return Empty{}, s.M.Run(ctx, ft, p.Session, p.Argv, RunOpts{Detach: true, Dir: p.Dir, Exact: true})
}

// Resume restarts the exited windows of a closed session without attaching.
func (s *Service) Resume(ctx context.Context, p SessionParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	return Empty{}, s.M.Resume(ctx, ft, p.Session, true)
}

func (s *Service) DeleteSession(ctx context.Context, p SessionParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	return Empty{}, s.M.Terminate(ctx, ft, p.Session)
}

// CloseWindow stops and forgets one window; the last one takes the session with it.
func (s *Service) CloseWindow(ctx context.Context, p CloseWindowParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	return Empty{}, s.M.CloseWindow(ctx, ft, p.Session, p.Name, p.Index)
}

// SelectWindow makes a window current; terminals attached to the session follow.
func (s *Service) SelectWindow(ctx context.Context, p SessionParams) (Empty, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return Empty{}, err
	}
	if _, err := strconv.Atoi(p.Window); err != nil {
		return Empty{}, errors.New("window must be a number")
	}
	_, err = s.M.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "tmux", "select-window", "-t", "="+p.Session+":"+p.Window)
	return Empty{}, err
}

// AttachCommand is the host command that attaches a terminal to a running
// session; the caller runs it in a PTY on this machine.
func (s *Service) AttachCommand(ctx context.Context, p SessionParams) ([]string, error) {
	ft, err := s.load(p.Feature)
	if err != nil {
		return nil, err
	}
	if err := validName("session", p.Session); err != nil {
		return nil, err
	}
	if !s.M.hasSession(ctx, ft, p.Session) {
		return nil, fmt.Errorf("session %q is not running", p.Session)
	}
	if p.Window != "" {
		if _, err := s.SelectWindow(ctx, p); err != nil {
			return nil, err
		}
	}
	return s.M.Engine.CommandLine(ft.Sandbox, ExecOpts{Interactive: true}, "tmux", "attach-session", "-t", "="+p.Session), nil
}

// RequestLog lists the answered requests, the last one first.
func (s *Service) RequestLog(context.Context, Empty) ([]*Request, error) { return s.M.RequestLog() }

// Decide answers a pending repo request: write, read or deny.
func (s *Service) Decide(ctx context.Context, p DecideParams) (*Request, error) {
	r, err := s.M.GetRequest(p.Slug, p.ID)
	if err != nil {
		return nil, err
	}
	if r.Status != ReqPending {
		return r, fmt.Errorf("request is already %s", r.Status)
	}
	mode := p.Mode
	switch mode {
	case "write", "read":
	case "deny":
		mode = ""
	default:
		return nil, fmt.Errorf("mode must be write, read or deny")
	}
	return r, s.M.Decide(ctx, r, mode)
}

func (s *Service) SetClaudeToken(_ context.Context, p TokenParams) (Empty, error) {
	return Empty{}, s.M.SetClaudeToken(strings.TrimSpace(p.Token))
}

func (s *Service) RemoveClaudeToken(_ context.Context, _ Empty) (Empty, error) {
	return Empty{}, s.M.RemoveClaudeToken()
}

// StartMCP serves the agent tools for this home in the background, without
// a terminal prompt: requests wait for Decide. If another jm mcp already
// serves this home, the status says so.
func (s *Service) StartMCP(ctx context.Context, p MCPParams) (MCPStatus, error) {
	s.mu.Lock()
	if s.mcpStop != nil {
		s.mu.Unlock()
		return s.mcpStatus(), nil
	}
	mctx, stop := context.WithCancel(context.Background())
	s.mcpStop, s.mcpErr = stop, ""
	s.mu.Unlock()
	errc := make(chan error, 1)
	go func() {
		err := s.M.Serve(mctx, ServeOpts{Port: p.Port, Out: io.Discard})
		s.mu.Lock()
		if err != nil && mctx.Err() == nil {
			s.mcpErr = err.Error()
		}
		s.mcpStop = nil
		s.mu.Unlock()
		stop()
		errc <- err
	}()
	// Wait until it listens (port file written) or fails.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-errc:
			st := s.mcpStatus()
			if err != nil && st.Error == "" {
				st.Error = err.Error()
			}
			return st, nil
		case <-time.After(100 * time.Millisecond):
		}
		if st := s.mcpStatus(); st.Running {
			return st, nil
		}
	}
	return s.mcpStatus(), nil
}

func (s *Service) StopMCP(_ context.Context, _ Empty) (Empty, error) {
	s.mu.Lock()
	stop := s.mcpStop
	s.mu.Unlock()
	if stop != nil {
		stop()
		for i := 0; i < 50; i++ {
			s.mu.Lock()
			done := s.mcpStop == nil
			s.mu.Unlock()
			if done {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return Empty{}, nil
}

func (s *Service) mcpStatus() MCPStatus {
	s.mu.Lock()
	ours, errMsg := s.mcpStop != nil, s.mcpErr
	s.mu.Unlock()
	st := MCPStatus{Error: errMsg}
	port, _ := os.ReadFile(s.M.Home.Path("runtime", "mcp.port"))
	st.Port, _ = strconv.Atoi(strings.TrimSpace(string(port)))
	if ours {
		st.Running, st.Owner = st.Port > 0, "this app"
		return st
	}
	lockPath := s.M.Home.Path("runtime", "mcp.lock")
	if f, err := s.M.Home.TryLock(lockPath); err == nil {
		f.Close() // nobody serves this home
		st.Port = 0
		return st
	}
	pid, _ := os.ReadFile(lockPath)
	st.Running, st.Owner = true, "jm mcp (pid "+strings.TrimSpace(string(pid))+")"
	return st
}

// Close stops what the service started.
func (s *Service) Close() {
	s.StopMCP(context.Background(), Empty{})
}

// ---- dispatch

// Handler is one JSON call.
type Handler func(ctx context.Context, params json.RawMessage) (any, error)

func handler[P any, R any](f func(context.Context, P) (R, error)) Handler {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var p P
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("bad params: %w", err)
			}
		}
		return f(ctx, p)
	}
}

// Handlers maps call names to the service's methods.
func (s *Service) Handlers() map[string]Handler {
	return map[string]Handler{
		"Version":           handler(s.Version),
		"Snapshot":          handler(s.Snapshot),
		"CreateWorkspace":   handler(s.CreateWorkspace),
		"DeleteWorkspace":   handler(s.DeleteWorkspace),
		"CreateFeature":     handler(s.CreateFeature),
		"DeleteFeature":     handler(s.DeleteFeature),
		"Sandboxes":         handler(s.Sandboxes),
		"StartSandbox":      handler(s.StartSandbox),
		"StopSandbox":       handler(s.StopSandbox),
		"DeleteSandbox":     handler(s.DeleteSandbox),
		"SaveImage":         handler(s.SaveImage),
		"DeleteImage":       handler(s.DeleteImage),
		"CreateManager":     handler(s.CreateManager),
		"DeleteManager":     handler(s.DeleteManager),
		"SaveContext":       handler(s.SaveContext),
		"DeleteContext":     handler(s.DeleteContext),
		"ContextRepos":      handler(s.ContextRepos),
		"Link":              handler(s.Link),
		"ServerLogin":       handler(s.ServerLogin),
		"ServerGroups":      handler(s.ServerGroups),
		"Unlink":            handler(s.Unlink),
		"AddRepo":           handler(s.AddRepo),
		"DeleteClone":       handler(s.DeleteClone),
		"RepoStatus":        handler(s.RepoStatus),
		"Diff":              handler(s.Diff),
		"Push":              handler(s.Push),
		"Fetch":             handler(s.Fetch),
		"Run":               handler(s.Run),
		"Resume":            handler(s.Resume),
		"DeleteSession":     handler(s.DeleteSession),
		"CloseWindow":       handler(s.CloseWindow),
		"SelectWindow":      handler(s.SelectWindow),
		"AttachCommand":     handler(s.AttachCommand),
		"Decide":            handler(s.Decide),
		"RequestLog":        handler(s.RequestLog),
		"SetRules":          handler(s.SetRules),
		"SetContextRules":   handler(s.SetContextRules),
		"CreateProject":     handler(s.CreateProject),
		"SetProject":        handler(s.SetProject),
		"DeleteProject":     handler(s.DeleteProject),
		"CreateSwimlane":    handler(s.CreateSwimlane),
		"SetSwimlane":       handler(s.SetSwimlane),
		"DeleteSwimlane":    handler(s.DeleteSwimlane),
		"CreateTask":        handler(s.CreateTask),
		"SetTask":           handler(s.SetTask),
		"DeleteTask":        handler(s.DeleteTask),
		"StartTask":         handler(s.StartTask),
		"SaveAgents":        handler(s.SaveAgents),
		"SetClaudeToken":    handler(s.SetClaudeToken),
		"RemoveClaudeToken": handler(s.RemoveClaudeToken),
		"StartMCP":          handler(s.StartMCP),
		"StopMCP":           handler(s.StopMCP),
	}
}

// Call runs one call with JSON params and returns the JSON result.
func (s *Service) Call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	h, ok := s.Handlers()[method]
	if !ok {
		return nil, fmt.Errorf("unknown call %q", method)
	}
	res, err := h(ctx, params)
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}
