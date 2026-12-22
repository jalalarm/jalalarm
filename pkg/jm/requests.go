package jm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// Request statuses.
const (
	ReqPending  = "pending"
	ReqApproved = "approved"
	ReqDenied   = "denied"
	ReqFailed   = "failed"
)

// Request is an agent's request for a repo. Stored in <home>/requests/<slug>/,
// outside the mount, so the agent cannot approve itself.
type Request struct {
	ID      string    `yaml:"id" json:"id"`
	Feature string    `yaml:"feature" json:"feature"`
	OldWS   string    `yaml:"ws,omitempty" json:"-"` // the feature, in files of an older jm
	Slug    string    `yaml:"slug" json:"slug"`
	Repo    string    `yaml:"repo" json:"repo"` // as resolved: host/full_name
	Ref     string    `yaml:"ref" json:"ref"`   // as the agent asked
	Mode    string    `yaml:"mode" json:"mode"`
	Reason  string    `yaml:"reason,omitempty" json:"reason"`
	Via     string    `yaml:"via" json:"via"` // mcp | file
	Status  string    `yaml:"status" json:"status"`
	Created time.Time `yaml:"created" json:"created"`
	Decided time.Time `yaml:"decided,omitempty" json:"decided"`
	Auto    bool      `yaml:"auto,omitempty" json:"auto"`
	Path    string    `yaml:"path,omitempty" json:"path"`
	Error   string    `yaml:"error,omitempty" json:"error"`
}

func (m *Manager) reqPath(slug, id string) string { return m.Home.Path("requests", slug, id+".yaml") }

func newID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("0102-150405") + "-" + hex.EncodeToString(b)
}

func readRequest(path string) (*Request, error) {
	var r Request
	if err := readYAML(path, &r); err != nil {
		return nil, err
	}
	if r.Feature == "" {
		r.Feature = r.OldWS
	}
	r.OldWS = ""
	return &r, nil
}

func (m *Manager) saveRequest(r *Request) error { return writeYAML(m.reqPath(r.Slug, r.ID), r) }

// GetRequest reads one request.
func (m *Manager) GetRequest(slug, id string) (*Request, error) {
	if strings.ContainsAny(id, "/\\.") {
		return nil, fmt.Errorf("invalid request id")
	}
	return readRequest(m.reqPath(slug, id))
}

// Requests lists requests of all features (or one slug), oldest first.
func (m *Manager) Requests(slug string, status string) ([]*Request, error) {
	root := m.Home.Path("requests")
	dirs, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []*Request
	for _, d := range dirs {
		if !d.IsDir() || slug != "" && d.Name() != slug {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(root, d.Name()))
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".yaml") {
				continue
			}
			if r, err := readRequest(filepath.Join(root, d.Name(), f.Name())); err == nil && (status == "" || r.Status == status) {
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, nil
}

// deletedDir holds the answered requests of deleted features. Feature folders
// can't start with a dot, so it is never a feature's own.
const deletedDir = ".deleted"

// RequestLog lists all answered requests, also of deleted features, the last
// answered first.
func (m *Manager) RequestLog() ([]*Request, error) {
	all, err := m.Requests("", "")
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(r *Request) bool { return r.Status == ReqPending })
	sort.SliceStable(all, func(i, j int) bool { return all[i].Decided.After(all[j].Decided) })
	return all, nil
}

// dropRequests removes the requests of a feature that is being deleted. The
// answered ones stay in the log.
func (m *Manager) dropRequests(slug string) error {
	all, err := m.Requests(slug, "")
	if err != nil {
		return err
	}
	for _, r := range all {
		if r.Status != ReqPending {
			if err := writeYAML(m.reqPath(deletedDir, r.ID), r); err != nil {
				return err
			}
		}
	}
	return os.RemoveAll(m.Home.Path("requests", slug))
}

// autoApproved checks the rules of the workspace and its contexts.
func (m *Manager) autoApproved(ws *Workspace, ctxs []*Context, src RepoSource, mode string) bool {
	// Remote repos match "owner/repo"; local repos match their folder name,
	// and ones deeper in a local folder only their full path: a rule for
	// other repos must not cover them.
	key := src.FullName
	if src.Kind == "local" {
		if src.Context == "" {
			return false
		}
		key = src.Path
		for _, c := range ctxs {
			if c.Name != src.Context {
				continue
			}
			for _, r := range c.LocalRepos() {
				if r.Source == src.Path && !strings.Contains(r.FullName, "/") {
					key = r.FullName
				}
			}
		}
	}
	rules := append([]RuleSpec{}, ws.AutoApprove...)
	for _, c := range ctxs {
		rules = append(rules, c.AutoApprove...)
	}
	for _, r := range rules {
		if r.Allows(key, mode) {
			return true
		}
	}
	return false
}

// SubmitRequest validates an agent request. If a rule approves it, the repo
// is added at once; otherwise it is queued as pending.
func (m *Manager) SubmitRequest(ctx context.Context, ft *Feature, ref, mode, reason, via string) (*Request, error) {
	if mode == "" {
		mode = "write"
	}
	if mode != "write" && mode != "read" {
		return nil, fmt.Errorf("mode must be write or read")
	}
	ws, err := m.LoadWorkspace(ft.Workspace)
	if err != nil {
		return nil, err
	}
	ctxs, err := m.workspaceContexts(ws)
	if err != nil {
		return nil, err
	}
	src, err := m.ResolveRequest(ctx, ref, ctxs)
	if err != nil {
		return nil, err
	}
	if len(reason) > 500 {
		reason = reason[:500]
	}
	r := &Request{
		ID: newID(), Feature: ft.Name, Slug: ft.Slug, Repo: src.String(), Ref: ref, Mode: mode,
		Reason: oneLine(reason), Via: via, Status: ReqPending, Created: time.Now().UTC(),
	}
	// Already there?
	for _, e := range ft.Repos {
		if e.Source.String() == src.String() && (e.Mode == "write" || e.Mode == mode) {
			r.Status, r.Path, r.Decided = ReqApproved, filepath.Join(m.FeatureDir(ft.Slug), e.Rel()), r.Created
			return r, nil
		}
	}
	// Same request already pending?
	if pend, _ := m.Requests(ft.Slug, ReqPending); len(pend) > 0 {
		for _, p := range pend {
			if p.Repo == r.Repo && p.Mode == r.Mode {
				return p, nil
			}
		}
	}
	if m.autoApproved(ws, ctxs, src, mode) {
		r.Auto = true
		return r, m.Decide(ctx, r, mode)
	}
	return r, m.saveRequest(r)
}

// Decide approves (mode write|read) or denies (mode "") a request. The repo
// is added to the requesting feature only.
func (m *Manager) Decide(ctx context.Context, r *Request, mode string) error {
	r.Decided = time.Now().UTC()
	if mode == "" {
		r.Status = ReqDenied
	} else {
		ref := r.Repo // exactly the repo the user saw
		if strings.HasPrefix(ref, "/") {
			ref = r.Ref // agents' refs are never paths: a local repo goes by its name
		}
		ft, err := m.LoadFeature(r.Feature)
		if err != nil {
			r.Status, r.Error = ReqFailed, err.Error()
		} else if err := m.sameLocal(ft, r); err != nil {
			r.Status, r.Error = ReqFailed, err.Error()
		} else if e, err := m.AddRepo(ctx, ft, ref, AddOpts{Mode: mode, Refs: AgentRefs}); err != nil {
			r.Status, r.Error = ReqFailed, err.Error()
		} else {
			r.Status, r.Mode, r.Path = ReqApproved, mode, filepath.Join(m.FeatureDir(ft.Slug), e.Rel())
		}
	}
	m.writeResultFile(r)
	return m.saveRequest(r)
}

// sameLocal checks that the name of a requested local repo still means the
// repo the user saw: folders may have been added or moved since.
func (m *Manager) sameLocal(ft *Feature, r *Request) error {
	if !strings.HasPrefix(r.Repo, "/") {
		return nil
	}
	ctxs, err := m.Contexts(ft)
	if err != nil {
		return err
	}
	src, err := ResolveRef(r.Ref, ctxs, AgentRefs)
	if err == nil && src.String() != r.Repo {
		err = fmt.Errorf("%q now means %s, not %s; request it again", r.Ref, src, r.Repo)
	}
	return err
}

// writeResultFile tells file-based requesters what happened.
func (m *Manager) writeResultFile(r *Request) {
	if r.Via != "file" {
		return
	}
	dir := filepath.Join(m.FeatureDir(r.Slug), HomeDirName, "requests", "results")
	if !realDir(filepath.Join(m.FeatureDir(r.Slug), HomeDirName, "requests")) {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil || !realDir(dir) {
		return
	}
	msg := fmt.Sprintf("repo: %s\nstatus: %s\n", r.Repo, r.Status)
	if r.Path != "" {
		msg += "path: " + r.Path + "\n"
	}
	if r.Error != "" {
		msg += "error: " + oneLine(r.Error) + "\n"
	}
	_ = writeFileAtomic(filepath.Join(dir, safeFileName(r.Ref)+".txt"), []byte(msg), 0o644)
}

// ImportFileRequests turns request files written by the agent into queued
// requests. The folder is agent-controlled, so symlinks and big files are
// ignored, and files are opened without following links.
func (m *Manager) ImportFileRequests(ctx context.Context, ft *Feature) []*Request {
	dir := filepath.Join(m.FeatureDir(ft.Slug), HomeDirName, "requests")
	if !realDir(filepath.Join(m.FeatureDir(ft.Slug), HomeDirName)) || !realDir(dir) {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []*Request
	for _, e := range ents {
		n := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(n, ".") || !(strings.HasSuffix(n, ".yaml") || strings.HasSuffix(n, ".yml") || strings.HasSuffix(n, ".md")) {
			continue
		}
		p := filepath.Join(dir, n)
		b, err := readNoFollow(p, 4096)
		_ = os.Remove(p)
		if err != nil {
			continue
		}
		var spec struct {
			Repo   string `yaml:"repo"`
			Mode   string `yaml:"mode"`
			Reason string `yaml:"reason"`
		}
		if err := yaml.Unmarshal(b, &spec); err != nil || spec.Repo == "" {
			m.writeResultFile(&Request{Slug: ft.Slug, Ref: strings.TrimSuffix(n, filepath.Ext(n)), Via: "file", Repo: n, Status: ReqFailed, Error: "could not read: want repo/mode/reason YAML"})
			continue
		}
		r, err := m.SubmitRequest(ctx, ft, spec.Repo, spec.Mode, spec.Reason, "file")
		if err != nil {
			m.writeResultFile(&Request{Slug: ft.Slug, Ref: spec.Repo, Via: "file", Repo: spec.Repo, Status: ReqFailed, Error: err.Error()})
			continue
		}
		if r.Status != ReqPending {
			m.writeResultFile(r)
		}
		out = append(out, r)
	}
	return out
}

func realDir(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.IsDir()
}

func readNoFollow(p string, max int64) ([]byte, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("too big")
	}
	return b, nil
}

func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f || r == 0x1b {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, s)
}
