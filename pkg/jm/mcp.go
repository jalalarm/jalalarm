package jm

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCPName is the name jm registers with sbx for this home.
func (m *Manager) MCPName() string { return "jm-" + m.Home.Hash() }

func (m *Manager) registeredPath() string { return m.Home.Path("runtime", "mcp.registered") }

// LoadMCPInto connects the jm MCP server to a feature sandbox.
func (m *Manager) LoadMCPInto(ctx context.Context, ft *Feature) error {
	if !fileExists(m.registeredPath()) {
		return errors.New("jm mcp has not been started yet")
	}
	return m.Engine.LoadMCP(ctx, m.MCPName(), ft.Sandbox)
}

func (m *Manager) mcpToken() (string, error) {
	p := m.Home.Path("secret", "mcp.token")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b)), nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	t := hex.EncodeToString(buf)
	return t, writeFileAtomic(p, []byte(t+"\n"), 0o600)
}

// ServeOpts are the options of jm mcp.
type ServeOpts struct {
	Port int       // preferred port, default 7777
	In   io.Reader // approval answers; nil for no prompts
	Out  io.Writer
}

// Serve runs the MCP server for every feature of the home plus the
// interactive approval loop, until ctx is done.
func (m *Manager) Serve(ctx context.Context, o ServeOpts) error {
	lockPath := m.Home.Path("runtime", "mcp.lock")
	lock, err := m.Home.TryLock(lockPath)
	if err != nil {
		pid, _ := os.ReadFile(lockPath)
		return fmt.Errorf("jm mcp is already running for %s (pid %s)", m.Home.Dir, strings.TrimSpace(string(pid)))
	}
	defer lock.Close()
	_ = lock.Truncate(0)
	_, _ = lock.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)

	token, err := m.mcpToken()
	if err != nil {
		return err
	}
	if o.Port == 0 {
		o.Port = 7777
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", o.Port))
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = writeFileAtomic(m.Home.Path("runtime", "mcp.port"), []byte(strconv.Itoa(port)+"\n"), 0o600)
	url := fmt.Sprintf("http://127.0.0.1:%d/mcp", port)

	srv := &http.Server{Handler: m.mcpHandler(token), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	defer srv.Close()

	sum := sha256.Sum256([]byte(url + "\n" + token))
	want := hex.EncodeToString(sum[:])
	if got, _ := os.ReadFile(m.registeredPath()); strings.TrimSpace(string(got)) != want {
		fmt.Fprintf(o.Out, "registering %s with sbx at %s ...\n", m.MCPName(), url)
		if err := m.Engine.RegisterMCP(ctx, m.MCPName(), url, token); err != nil {
			return fmt.Errorf("register with sbx: %w", err)
		}
		if err := writeFileAtomic(m.registeredPath(), []byte(want+"\n"), 0o600); err != nil {
			return err
		}
	}
	all, _ := m.Features()
	for _, ft := range all {
		_ = m.WriteAgentDocs(ft) // this version may have more tools
		if err := m.LoadMCPInto(ctx, ft); err != nil {
			fmt.Fprintf(o.Out, "warning: connect %s: %v\n", ft.Name, err)
		}
	}
	fmt.Fprintf(o.Out, "jm mcp: serving %d feature(s) on %s (Ctrl-C to stop)\n", len(all), url)

	loopErr := make(chan error, 1)
	go func() { loopErr <- m.approvalLoop(ctx, o) }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-errc:
		return err
	case err := <-loopErr:
		if err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	}
}

// mcpHandler checks the bearer token, then routes each session to the
// server of the feature named by sbx's sandbox identity header.
func (m *Manager) mcpHandler(token string) http.Handler {
	var mu sync.Mutex
	servers := map[string]*mcp.Server{}
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		ft, err := m.BySandbox(r.Header.Get("X-SBX-Sandbox-Name"))
		if err != nil {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if s, ok := servers[ft.Name]; ok {
			return s
		}
		s := m.newFeatureServer(ft.Name)
		servers[ft.Name] = s
		return s
	}, nil)
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(rw, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-SBX-Sandbox-Name") == "" {
			http.Error(rw, "missing sandbox identity", http.StatusForbidden)
			return
		}
		h.ServeHTTP(rw, r)
	})
}

type repoInfo struct {
	Folder string `json:"folder"`
	Source string `json:"source"`
	Mode   string `json:"mode"`
}

type featureInfoOut struct {
	Workspace string     `json:"workspace"`
	Feature   string     `json:"feature"`
	Branch    string     `json:"branch"`
	Dir       string     `json:"dir"`
	Repos     []repoInfo `json:"repos"`
	Docs      []string   `json:"docs,omitempty"`
	Pending   []string   `json:"pending_requests,omitempty"`
}

type listReposIn struct {
	Query string `json:"query,omitempty" jsonschema:"substring to search in repo names and descriptions"`
}

type catRepo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	InFeature   bool   `json:"in_feature,omitempty"`
	Archived    bool   `json:"archived,omitempty" jsonschema:"nothing can be pushed to it: request it with mode read"`
}

type listReposOut struct {
	Repos []catRepo `json:"repos"`
	Note  string    `json:"note,omitempty"`
}

type requestRepoIn struct {
	Repo   string `json:"repo" jsonschema:"repo name (e.g. billing) or owner/name from list_repos; URLs and paths are not accepted"`
	Reason string `json:"reason" jsonschema:"why you need it, shown to the user"`
	Mode   string `json:"mode,omitempty" jsonschema:"write (you will change it, default) or read (reference only)"`
}

type requestOut struct {
	ID      string `json:"id,omitempty"`
	Status  string `json:"status"`
	Repo    string `json:"repo,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Path    string `json:"path,omitempty"`
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

type requestStatusIn struct {
	ID string `json:"id" jsonschema:"id returned by request_repo"`
}

type fetchRepoIn struct {
	Repo string `json:"repo" jsonschema:"repo folder name in the feature"`
}

type fetchRepoOut struct {
	Message string `json:"message"`
}

type searchPackagesIn struct {
	Packages []PackageQuery `json:"packages" jsonschema:"up to 20 packages; look for all you need in one call"`
}

type downloadIn struct {
	URLs   []string `json:"urls" jsonschema:"file addresses from search_packages, or https://<server>/api/v4/.../packages/... from a lock file; up to 200, all you need in one call"`
	Reason string   `json:"reason" jsonschema:"why you need them, shown to the user"`
}

const requestWait = 50 * time.Second

func reqOut(r *Request) requestOut {
	o := requestOut{ID: r.ID, Status: r.Status, Repo: r.Repo, Mode: r.Mode, Path: r.Path, Error: r.Error}
	if r.Kind == KindPackages && r.Status == ReqApproved {
		o.Message = "Packages from this server are allowed: call download again."
		return o
	}
	switch r.Status {
	case ReqPending:
		o.Message = "Waiting for the user to approve. Continue with other work and call request_status later."
	case ReqApproved:
		o.Message = "The repo is available at path."
	case ReqDenied:
		o.Message = "The user denied this request."
		if r.Auto {
			o.Message = "The user does not allow this repo. Do not ask for it again."
		}
	}
	return o
}

func (m *Manager) newFeatureServer(featureName string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "jm", Version: Version}, nil)
	load := func() (*Feature, error) { return m.LoadFeature(featureName) }

	mcp.AddTool(s, &mcp.Tool{Name: "feature_info", Description: "Show this feature: branch, repo folders, documentation and pending repo requests."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, featureInfoOut, error) {
			ft, err := load()
			if err != nil {
				return nil, featureInfoOut{}, err
			}
			out := featureInfoOut{Workspace: ft.Workspace, Feature: ft.Name, Branch: ft.Name, Dir: m.FeatureDir(ft.Slug)}
			for _, n := range sortedRepoNames(ft) {
				e := ft.Repos[n]
				out.Repos = append(out.Repos, repoInfo{Folder: e.Rel(), Source: e.Source.String(), Mode: e.Mode})
			}
			for _, d := range m.docsMounts(ft) {
				out.Docs = append(out.Docs, d.Path)
			}
			pend, _ := m.Requests(ft.Slug, ReqPending)
			for _, p := range pend {
				out.Pending = append(out.Pending, p.ID+" "+p.Repo+" ("+p.Mode+")")
			}
			return nil, out, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_repos", Description: "Search the repos you may request (from the workspace's contexts)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in listReposIn) (*mcp.CallToolResult, listReposOut, error) {
			ft, err := load()
			if err != nil {
				return nil, listReposOut{}, err
			}
			ctxs, err := m.Contexts(ft)
			if err != nil {
				return nil, listReposOut{}, err
			}
			out := listReposOut{}
			out.Repos, out.Note = m.offeredRepos(ctx, ft, ctxs, in.Query)
			if out.Repos == nil {
				out.Repos = []catRepo{}
			}
			if len(out.Repos) == 0 && out.Note == "" {
				out.Note = fmt.Sprintf("No repos found. The workspace needs a context with a server or local repos (the user can run `jm link ctx <context> -w %s`).", ft.Workspace)
			}
			return nil, out, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "request_repo", Description: "Ask the user to add a repo to this feature. It appears as a new folder once approved. A dependency that is a git repo can be used from that folder (mode read)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in requestRepoIn) (*mcp.CallToolResult, requestOut, error) {
			ft, err := load()
			if err != nil {
				return nil, requestOut{}, err
			}
			r, err := m.SubmitRequest(ctx, ft, in.Repo, in.Mode, in.Reason)
			if err != nil {
				return nil, requestOut{Status: ReqFailed, Error: err.Error()}, nil
			}
			if r.Status == ReqPending {
				m.logf("\n[%s] request: %s (%s) — %q", ft.Name, r.Repo, r.Mode, r.Reason)
				r = m.waitRequest(ctx, r, requestWait)
			} else if r.Auto {
				m.logf("[%s] %s by a rule: %s (%s)", ft.Name, r.Status, r.Repo, r.Mode)
			}
			return nil, reqOut(r), nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "request_status", Description: "Check a repo request made with request_repo."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in requestStatusIn) (*mcp.CallToolResult, requestOut, error) {
			ft, err := load()
			if err != nil {
				return nil, requestOut{}, err
			}
			r, err := m.GetRequest(ft.Slug, in.ID)
			if err != nil {
				return nil, requestOut{Status: ReqFailed, Error: "unknown request id"}, nil
			}
			if r.Status == ReqPending {
				r = m.waitRequest(ctx, r, 20*time.Second)
			}
			return nil, reqOut(r), nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "search_packages", Description: "Find private packages of any kind (gem, npm, pip, Maven, generic, ...) by name on the user's GitLab. Use it when a private dependency can't be installed: " +
		"take the missing names and versions, also of indirect dependencies, from the lock file. Returns file addresses for download. If a dependency comes from a git repo, it returns the repo for request_repo."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in searchPackagesIn) (*mcp.CallToolResult, PackageSearchResult, error) {
			ft, err := load()
			if err != nil {
				return nil, PackageSearchResult{}, err
			}
			res, err := m.SearchPackages(ctx, ft, in.Packages)
			if res.Results == nil {
				res.Results = []PackageMatch{}
			}
			return nil, res, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "download", Description: "Download private package files found with search_packages. The user has to allow it the first time. " +
		"Returns read-only paths: install from there with what the project's tools offer for local files, without committing such changes."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in downloadIn) (*mcp.CallToolResult, DownloadResult, error) {
			ft, err := load()
			if err != nil {
				return nil, DownloadResult{}, err
			}
			res, err := m.Download(ctx, ft, in.URLs, in.Reason, requestWait)
			return nil, res, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "fetch_repo", Description: "Fetch the latest upstream branches into origin/* of a feature repo, so you can rebase."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in fetchRepoIn) (*mcp.CallToolResult, fetchRepoOut, error) {
			ft, err := load()
			if err != nil {
				return nil, fetchRepoOut{}, err
			}
			if err := m.FetchRepo(ctx, ft, in.Repo); err != nil {
				return nil, fetchRepoOut{Message: "fetch failed: " + firstLine(err.Error())}, nil
			}
			return nil, fetchRepoOut{Message: "origin/* of " + in.Repo + " is up to date"}, nil
		})
	m.addTaskTools(s, featureName)
	return s
}

func (m *Manager) waitRequest(ctx context.Context, r *Request, d time.Duration) *Request {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return r
		case <-time.After(time.Second):
		}
		if cur, err := m.GetRequest(r.Slug, r.ID); err == nil && cur.Status != ReqPending {
			return cur
		}
	}
	return r
}

// approvalLoop shows pending requests and asks y/r/n/s, polling for new
// ones.
func (m *Manager) approvalLoop(ctx context.Context, o ServeOpts) error {
	lines := make(chan string)
	interactive := o.In != nil
	if interactive {
		go func() {
			sc := bufio.NewScanner(o.In)
			for sc.Scan() {
				lines <- strings.TrimSpace(sc.Text())
			}
			close(lines)
		}()
	} else {
		fmt.Fprintln(o.Out, "no terminal input: requests stay pending (auto-approve rules still apply)")
	}
	skipped := map[string]bool{}
	var cur *Request
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		pend, _ := m.Requests("", ReqPending)
		if cur != nil {
			if fresh, err := m.GetRequest(cur.Slug, cur.ID); err != nil || fresh.Status != ReqPending {
				cur = nil // decided elsewhere
			}
		}
		if cur == nil && interactive {
			for _, p := range pend {
				if !skipped[p.ID] {
					cur = p
					if p.Kind == KindPackages {
						fmt.Fprintf(o.Out, "\n[%s] download packages from %s (%s) — %q\n  [y]es, for this feature / [n]o / [s]kip ? ", p.Feature, p.Repo, fileNames(p.Files), p.Reason)
						break
					}
					fmt.Fprintf(o.Out, "\n[%s] %s (%s) — %q\n  [y]es write / [r]ead-only / [n]o / [s]kip ? ", p.Feature, p.Repo, p.Mode, p.Reason)
					break
				}
			}
			if cur == nil && len(pend) > 0 && len(skipped) > 0 {
				skipped = map[string]bool{} // show skipped ones again
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case line, ok := <-lines:
			if !ok {
				interactive = false
				lines = nil
				continue
			}
			if cur == nil {
				continue
			}
			var err error
			switch strings.ToLower(line) {
			case "y", "yes", "w":
				err = m.Decide(ctx, cur, "write")
			case "r", "read":
				err = m.Decide(ctx, cur, "read")
			case "n", "no":
				err = m.Decide(ctx, cur, "")
			case "s", "skip", "":
				skipped[cur.ID] = true
				cur = nil
				continue
			default:
				fmt.Fprint(o.Out, "  y / a / r / n / s ? ")
				continue
			}
			switch {
			case err != nil:
				fmt.Fprintf(o.Out, "  error: %v\n", err)
			case cur.Status == ReqApproved:
				done := cur.Path
				if cur.Kind == KindPackages {
					done = "allowed"
				}
				fmt.Fprintf(o.Out, "  ✓ %s\n", done)
			case cur.Status == ReqFailed:
				fmt.Fprintf(o.Out, "  ✗ %s\n", cur.Error)
			default:
				fmt.Fprintf(o.Out, "  %s\n", cur.Status)
			}
			cur = nil
		}
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
