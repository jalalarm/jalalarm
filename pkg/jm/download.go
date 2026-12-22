package jm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Agents can have files downloaded from the package registry of a GitLab
// server: jm fetches them on the host with glab's login and puts them where
// the sandbox can only read. The agent finds the
// files with SearchPackages or in lock files, and installs them itself.

const (
	maxDownloads    = 200     // files in one call
	maxDownloadSize = 1 << 30 // of one file
	downloadTime    = 15 * time.Minute
	downloadKeep    = 10 * time.Minute // how long a finished file is not fetched again
)

// downloads are the files being fetched, or fetched a moment ago.
type downloads struct {
	mu    sync.Mutex
	files map[string]*download // by path on the host
	slots chan struct{}        // limits how many run at once
}

type download struct {
	done     chan struct{}
	finished time.Time
	err      error
}

// packageFile is a file of a package registry.
type packageFile struct {
	URL      string // as the agent gave it
	Host     string
	Path     string // of the API, escaped, without the query
	Endpoint string // for glab api
	Rel      string // where it goes in the feature's downloads folder
}

var (
	packagePath = regexp.MustCompile(`^(?:(?:projects|groups)/[^/]+/(?:-/)?)?packages/([^/]+)/.`)
	badFileChar = regexp.MustCompile(`[^A-Za-z0-9._@+~-]+`)
)

// parsePackageFile checks that an address is a download from a GitLab
// package registry and nothing else the API offers.
func parsePackageFile(raw string) (packageFile, error) {
	fail := func(why string) (packageFile, error) { return packageFile{}, errors.New(why) }
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fail("not a valid address")
	}
	if u.Scheme != "https" || u.User != nil || u.Port() != "" || !hostRe.MatchString(u.Hostname()) {
		return fail("want https://<server>/api/v4/..., without a login or port")
	}
	for _, c := range u.Path {
		if c < ' ' || c == 0x7f || c == '%' || c == '\\' {
			return fail("not a valid address")
		}
	}
	rest, ok := strings.CutPrefix(u.EscapedPath(), "/api/v4/")
	if !ok {
		return fail("not a package download: the address must start with https://" + u.Hostname() + "/api/v4/")
	}
	for _, seg := range strings.Split(strings.TrimPrefix(u.Path, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fail("not a valid address")
		}
	}
	m := packagePath.FindStringSubmatch(rest)
	if m == nil {
		return fail("not a package download; for the code of a repo use request_repo")
	}
	// These two registries hand out the code of repos.
	if kind, _ := url.PathUnescape(m[1]); codePackage(kind) {
		return fail("this kind of package is the code of a repo: use request_repo")
	}
	f := packageFile{URL: raw, Host: strings.ToLower(u.Hostname()), Path: rest}
	// glab replaces words like :id.
	f.Endpoint = strings.ReplaceAll(rest, ":", "%3A")
	if u.RawQuery != "" {
		f.Endpoint += "?" + strings.ReplaceAll(u.RawQuery, ":", "%3A")
	}
	name := strings.TrimLeft(badFileChar.ReplaceAllString(path.Base(u.Path), "-"), ".-")
	if name == "" {
		name = "file"
	}
	if len(name) > 200 {
		name = name[len(name)-200:]
	}
	// Files that are together on the server stay together.
	sum := sha256.Sum256([]byte(f.Host + "\n" + path.Dir(rest) + "\n" + u.RawQuery))
	f.Rel = path.Join("downloads", hex.EncodeToString(sum[:4]), name)
	return f, nil
}

// DownloadedFile says what became of one address.
type DownloadedFile struct {
	URL    string `json:"url"`
	Status string `json:"status"` // downloaded, running or failed
	Path   string `json:"path,omitempty"`
	Error  string `json:"error,omitempty"`
}

// DownloadResult answers an agent's download call.
type DownloadResult struct {
	Status  string           `json:"status"` // done, running, pending, denied or failed
	Message string           `json:"message,omitempty"`
	Files   []DownloadedFile `json:"files,omitempty"`
}

// Download fetches package files for a feature's agent. The user allows each
// server once per feature. It returns after at most wait; what is not ready
// by then goes on, and the same call picks it up.
func (m *Manager) Download(ctx context.Context, ft *Feature, urls []string, reason string, wait time.Duration) (DownloadResult, error) {
	deadline := time.Now().Add(wait)
	if len(urls) == 0 || len(urls) > maxDownloads {
		return DownloadResult{Status: ReqFailed, Message: fmt.Sprintf("give 1 to %d addresses", maxDownloads)}, nil
	}
	ctxs, err := m.Contexts(ft)
	if err != nil {
		return DownloadResult{}, err
	}
	res := DownloadResult{Files: make([]DownloadedFile, len(urls))}
	files := make([]packageFile, len(urls))
	byHost := map[string][]string{}
	var hosts []string
	for i, raw := range urls {
		res.Files[i] = DownloadedFile{URL: raw, Status: ReqFailed}
		f, err := parsePackageFile(raw)
		if err == nil {
			err = packageServer(ctxs, f.Host)
		}
		if err != nil {
			res.Files[i].Error = err.Error()
			continue
		}
		files[i] = f
		if byHost[f.Host] == nil {
			hosts = append(hosts, f.Host)
		}
		byHost[f.Host] = append(byHost[f.Host], f.Path)
	}
	if len(hosts) == 0 {
		res.Status = ReqFailed
		return res, nil
	}
	for _, h := range hosts {
		r, err := m.requestPackages(ft, h, byHost[h], reason)
		if err != nil {
			return DownloadResult{}, err
		}
		if r == nil {
			continue // allowed before
		}
		m.logf("\n[%s] request: packages from %s — %q", ft.Name, h, r.Reason)
		switch r = m.waitRequest(ctx, r, time.Until(deadline)); r.Status {
		case ReqApproved:
		case ReqPending:
			return DownloadResult{Status: ReqPending, Message: "Waiting for the user to allow packages from " + h + ". Continue with other work and make the same call again later."}, nil
		case ReqDenied:
			return DownloadResult{Status: ReqDenied, Message: "The user does not allow packages from " + h + "."}, nil
		default:
			return DownloadResult{Status: ReqFailed, Message: r.Error}, nil
		}
	}

	jobs := make([]*download, len(urls))
	var started []packageFile
	var startedJobs []*download
	for i, f := range files {
		if f.Host == "" {
			continue
		}
		job, isNew := m.startDownload(ft, f)
		if jobs[i] = job; isNew {
			started, startedJobs = append(started, f), append(startedJobs, job)
		}
	}
	logged := make(chan struct{})
	go func() {
		defer close(logged)
		m.logDownloads(ft, started, startedJobs, reason)
	}()

	timeout := time.NewTimer(time.Until(deadline))
	defer timeout.Stop()
	late := false
	res.Status = "done"
	for i, job := range jobs {
		if job == nil {
			continue
		}
		if !late {
			select {
			case <-job.done:
			case <-timeout.C:
				late = true
			case <-ctx.Done():
				late = true
			}
		}
		out := &res.Files[i]
		select {
		case <-job.done:
			if job.err != nil {
				out.Error = job.err.Error()
			} else {
				out.Status, out.Path = "downloaded", path.Join(FeedMount, files[i].Rel)
			}
		default:
			out.Status = "running"
			res.Status, res.Message = "running", "Some files are still downloading. Make the same call again to get them."
		}
	}
	if res.Status == "done" {
		<-logged
	}
	return res, nil
}

// packageServer checks that a context has the server and that jm can
// download packages from it.
func packageServer(ctxs []*Context, host string) error {
	for _, c := range ctxs {
		for _, s := range c.Servers {
			if strings.EqualFold(s.Host, host) {
				if s.Type != "gitlab" {
					return fmt.Errorf("%s is not a GitLab server; packages come only from GitLab for now", host)
				}
				return nil
			}
		}
	}
	return fmt.Errorf("%s is not a server of this workspace's contexts", host)
}

// requestPackages asks the user to let a feature download packages from a
// server. It returns nil if that is allowed already.
func (m *Manager) requestPackages(ft *Feature, host string, files []string, reason string) (*Request, error) {
	fresh, err := m.LoadFeature(ft.Name)
	if err != nil {
		return nil, err
	}
	if slices.Contains(fresh.Packages, host) {
		return nil, nil
	}
	pend, _ := m.Requests(ft.Slug, ReqPending)
	for _, p := range pend {
		if p.Kind == KindPackages && p.Repo == host {
			return p, nil
		}
	}
	r := &Request{ID: newID(), Kind: KindPackages, Feature: ft.Name, Slug: ft.Slug, Repo: host, Ref: host, Mode: "read",
		Files: files, Reason: shortReason(reason), Status: ReqPending, Created: time.Now().UTC()}
	return r, m.saveRequest(r)
}

// allowPackages records the user's yes to requestPackages.
func (m *Manager) allowPackages(r *Request) error {
	unlock, err := m.Home.Lock("feature:" + r.Slug)
	if err != nil {
		return err
	}
	defer unlock()
	ft, err := m.LoadFeature(r.Feature)
	if err != nil {
		return err
	}
	ctxs, err := m.Contexts(ft)
	if err != nil {
		return err
	}
	if err := packageServer(ctxs, r.Repo); err != nil {
		return err
	}
	if !slices.Contains(ft.Packages, r.Repo) {
		ft.Packages = append(ft.Packages, r.Repo)
	}
	return m.save(ft)
}

// startDownload fetches a file in the background, unless that is under way
// or was done a moment ago.
func (m *Manager) startDownload(ft *Feature, f packageFile) (job *download, isNew bool) {
	dest := filepath.Join(m.feedDir(ft.Slug), filepath.FromSlash(f.Rel))
	d := &m.downloads
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.files == nil {
		d.files, d.slots = map[string]*download{}, make(chan struct{}, 4)
	}
	for p, j := range d.files {
		select {
		case <-j.done:
			if j.err != nil || time.Since(j.finished) > downloadKeep || !fileExists(p) {
				delete(d.files, p)
			}
		default:
		}
	}
	if j := d.files[dest]; j != nil {
		return j, false
	}
	job = &download{done: make(chan struct{})}
	d.files[dest] = job
	go func() {
		d.slots <- struct{}{}
		defer func() { <-d.slots }()
		// Not the call's context: a slow file outlives the call.
		ctx, cancel := context.WithTimeout(context.Background(), downloadTime)
		defer cancel()
		err := m.fetchPackage(ctx, f, dest)
		d.mu.Lock()
		job.err, job.finished = err, time.Now()
		d.mu.Unlock()
		close(job.done)
	}()
	return job, true
}

func (m *Manager) fetchPackage(ctx context.Context, f packageFile, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	w := &limitWriter{w: tmp, left: maxDownloadSize}
	_, err = m.R.Output(ctx, Cmd{Name: "glab", Dir: m.Home.Dir, Env: toolEnv, Stdout: w,
		Args: []string{"api", "--hostname", f.Host, "--method", "GET", f.Endpoint}})
	switch {
	case w.left < 0:
		return fmt.Errorf("larger than %d MB", maxDownloadSize>>20)
	case ctx.Err() != nil:
		return fmt.Errorf("not finished within %s", downloadTime)
	case err != nil:
		if st := m.ServerLogin(ctx, f.Host, "gitlab", true); st.State == LoginNeeded || st.State == LoginNoTool {
			return errors.New(firstLine(st.Problem()))
		}
		return errors.New(errDetail(err))
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// limitWriter fails once more than left bytes were written.
type limitWriter struct {
	w    io.Writer
	left int64
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.left -= int64(len(p)); l.left < 0 {
		return 0, errors.New("file too large")
	}
	return l.w.Write(p)
}

// logDownloads waits for files and adds them to the request log, one entry
// for those that came and one for those that failed.
func (m *Manager) logDownloads(ft *Feature, files []packageFile, jobs []*download, reason string) {
	type key struct{ host, status string }
	entries := map[key]*Request{}
	var order []key
	for i, f := range files {
		<-jobs[i].done
		k := key{f.Host, ReqApproved}
		if jobs[i].err != nil {
			k.status = ReqFailed
		}
		r := entries[k]
		if r == nil {
			r = &Request{ID: newID(), Kind: KindDownload, Feature: ft.Name, Slug: ft.Slug, Repo: f.Host, Ref: f.Host, Mode: "read",
				Reason: shortReason(reason), Status: k.status, Created: time.Now().UTC()}
			entries[k], order = r, append(order, k)
		}
		if r.Files = append(r.Files, f.Path); jobs[i].err != nil {
			r.Error = oneLine(jobs[i].err.Error())
		}
	}
	for _, k := range order {
		r := entries[k]
		r.Decided = time.Now().UTC()
		if _, err := m.LoadFeature(ft.Name); err != nil {
			return // deleted meanwhile
		}
		if err := m.saveRequest(r); err != nil {
			m.logf("warning: request log: %v", err)
		}
		m.logf("[%s] %d package file(s) from %s: %s", ft.Name, len(r.Files), r.Repo, map[string]string{ReqApproved: "downloaded", ReqFailed: "failed: " + r.Error}[r.Status])
	}
}

func shortReason(s string) string {
	if len(s) > 500 {
		s = s[:500]
	}
	return oneLine(s)
}

// fileNames shortens a list of paths for a prompt.
func fileNames(files []string) string {
	var names []string
	for i, f := range files {
		if i == 5 {
			names = append(names, fmt.Sprintf("%d more", len(files)-i))
			break
		}
		names = append(names, path.Base(f))
	}
	return strings.Join(names, ", ")
}
