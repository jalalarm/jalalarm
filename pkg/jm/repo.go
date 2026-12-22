package jm

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Security model for host-side git:
//   - The host never runs git inside a feature clone after creating it:
//     the agent controls its .git/config and hooks, which could run code on
//     the host. Status, diff and fetch run inside the sandbox instead.
//   - The only host access to a clone is `git fetch <clone>` from a
//     host-owned bare repo (out/), which runs upload-pack and ignores the
//     clone's hooks.
//   - Clones copy objects (--no-hardlinks), so an agent cannot alter the
//     shared mirror through a hardlinked file.

const mirrorTTL = 10 * time.Minute

// remoteProtocols are the git transports host git may use for remote repos.
// ext:: and file:: are never allowed for remotes: ext:: runs commands.
// JM_GIT_PROTOCOLS overrides it (e.g. "ssh:https:http" for a local test server).
func remoteProtocols() string {
	if v := os.Getenv("JM_GIT_PROTOCOLS"); v != "" {
		var keep []string
		for _, p := range strings.Split(v, ":") {
			if p == "ssh" || p == "https" || p == "http" || p == "git" {
				keep = append(keep, p)
			}
		}
		if len(keep) > 0 {
			return strings.Join(keep, ":")
		}
	}
	return "ssh:https"
}

func (m *Manager) mirrorDir(s RepoSource) string {
	return m.Home.Path("mirrors", s.Host, s.FullName+".git")
}

// gitEnv is the environment for host git talking to a source. A context's ssh
// key comes first, then the gh or glab login of the server.
func (m *Manager) gitEnv(ctx context.Context, s RepoSource) []string {
	env := []string{"GIT_TERMINAL_PROMPT=0"}
	if s.Kind == "local" {
		env = append(env, "GIT_ALLOW_PROTOCOL=file")
	} else {
		env = append(env, "GIT_ALLOW_PROTOCOL="+remoteProtocols())
	}
	if s.Context != "" {
		if c, err := m.Home.LoadContext(s.Context); err == nil && c.SSHKey != "" {
			env = append(env, "GIT_SSH_COMMAND=ssh -i '"+strings.ReplaceAll(c.SSHKey, "'", "")+"' -o IdentitiesOnly=yes")
			return env
		}
	}
	return append(env, m.loginEnv(ctx, s)...)
}

func (m *Manager) git(ctx context.Context, env []string, args ...string) (string, error) {
	return m.R.Output(ctx, Cmd{Name: "git", Args: args, Env: env, Dir: m.Home.Dir})
}

// EnsureMirror creates or refreshes the bare mirror of a remote source.
func (m *Manager) EnsureMirror(ctx context.Context, s RepoSource, refresh bool) (string, error) {
	dir := m.mirrorDir(s)
	unlock, err := m.Home.Lock("mirror:" + dir)
	if err != nil {
		return "", err
	}
	defer unlock()
	stamp := filepath.Join(dir, "jm-fetched")
	env := m.gitEnv(ctx, s)
	if !fileExists(dir) {
		m.logf("mirroring %s ...", s.URL)
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return "", err
		}
		if _, err := m.git(ctx, env, "clone", "--mirror", "--", s.URL, dir); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	} else if st, err := os.Stat(stamp); refresh || err != nil || time.Since(st.ModTime()) > mirrorTTL {
		m.logf("fetching %s ...", s.URL)
		if _, err := m.git(ctx, env, "-C", dir, "fetch", "--prune", "--quiet"); err != nil {
			return "", err
		}
	} else {
		return dir, nil
	}
	return dir, os.WriteFile(stamp, []byte(time.Now().UTC().Format(time.RFC3339)), 0o600)
}

// AddOpts are the options of adding a repo.
type AddOpts struct {
	As   string     // folder name
	Mode string     // write (default) | read
	Refs RefOptions // for AddRepo
}

// AddFullRepo clones one more repo into a feature, given by its full path.
func (m *Manager) AddFullRepo(ctx context.Context, ft *Feature, ref string, o AddOpts) (*RepoEntry, error) {
	ctxs, err := m.Contexts(ft)
	if err != nil {
		return nil, err
	}
	src, err := ResolveFull(ref, ctxs)
	if err != nil {
		return nil, err
	}
	return m.addClone(ctx, ft, src, o.As, o.Mode)
}

// AddRepo clones one more repo into a feature: an approved request of its
// agent, which may name repos in fewer ways (o.Refs).
func (m *Manager) AddRepo(ctx context.Context, ft *Feature, ref string, o AddOpts) (*RepoEntry, error) {
	ctxs, err := m.Contexts(ft)
	if err != nil {
		return nil, err
	}
	src, err := ResolveRef(ref, ctxs, o.Refs)
	if err != nil {
		return nil, err
	}
	return m.addClone(ctx, ft, src, o.As, o.Mode)
}

// addClone clones a repo into the feature on branch <feature>, or a
// read-only shallow reference into _ref/. It is idempotent. Without a name
// the folder is the repo's own, numbered when another repo has it.
func (m *Manager) addClone(ctx context.Context, ft *Feature, src RepoSource, name, mode string) (*RepoEntry, error) {
	if mode == "" {
		mode = "write"
	}
	if mode != "write" && mode != "read" {
		return nil, fmt.Errorf("mode must be write or read")
	}
	unlock, err := m.Home.Lock("feature:" + ft.Slug)
	if err != nil {
		return nil, err
	}
	defer unlock()
	// Reload under the lock: jm mcp may add repos concurrently.
	if fresh, err := m.LoadFeature(ft.Name); err == nil {
		*ft = *fresh
	}
	if ft.Repos == nil {
		ft.Repos = map[string]*RepoEntry{}
	}
	if name == "" {
		name = src.DefaultName()
		if e := ft.bySource(src.String()); e != nil {
			name = e.Name
		}
		base := name
		for i := 2; ft.Repos[name] != nil && ft.Repos[name].Source.String() != src.String(); i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
	}
	if err := validName("repo", name); err != nil || name == "_ref" || name == HomeDirName {
		return nil, fmt.Errorf("invalid repo folder name %q (use --as)", name)
	}
	if e, ok := ft.Repos[name]; ok {
		if e.Source.String() == src.String() && (e.Mode == mode || e.Mode == "write") {
			return e, nil
		}
		return nil, fmt.Errorf("%s already exists in %s (from %s); use --as", name, ft.Name, e.Source)
	}

	from := src.Path
	if src.Kind == "remote" {
		if from, err = m.EnsureMirror(ctx, src, false); err != nil {
			return nil, err
		}
	}
	e := &RepoEntry{Name: name, Mode: mode, Source: src}
	dest := filepath.Join(m.FeatureDir(ft.Slug), e.Rel())
	if fileExists(dest) {
		return nil, fmt.Errorf("%s already exists", dest)
	}
	env := []string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=file"}
	fail := func(err error) (*RepoEntry, error) {
		_ = removeTree(dest)
		return nil, err
	}

	if mode == "read" {
		if _, err := m.git(ctx, env, "clone", "--quiet", "--depth", "1", "--", "file://"+from, dest); err != nil {
			return fail(err)
		}
		if err := makeReadOnly(dest); err != nil {
			return fail(err)
		}
	} else {
		if _, err := m.git(ctx, env, "clone", "--quiet", "--no-hardlinks", "--", from, dest); err != nil {
			return fail(err)
		}
		// The clone is ours until the agent sees it, so configuring it here is safe.
		g := func(args ...string) (string, error) { return m.git(ctx, env, append([]string{"-C", dest}, args...)...) }
		// The branch clone checked out is the source's default; it also works
		// for an empty repo, where HEAD has no commit yet.
		if def, err := g("symbolic-ref", "--short", "-q", "HEAD"); err == nil {
			e.DefaultBranch = def
		}
		if _, err := g("rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+ft.Name); err == nil {
			_, err = g("switch", "--quiet", ft.Name)
			if err != nil {
				return fail(err)
			}
		} else if _, err := g("switch", "--quiet", "-c", ft.Name); err != nil {
			return fail(err)
		}
		if e.Base, err = g("rev-parse", "-q", "--verify", "HEAD"); err != nil {
			e.Base = "" // empty repo: every commit is new
		}
		if src.Kind == "remote" {
			_, _ = g("remote", "set-url", "origin", src.URL)
		}
		_, _ = g("config", "user.name", "jm agent ("+ft.Name+")")
		_, _ = g("config", "user.email", "agent@jalalarm.invalid")
	}
	ft.Repos[name] = e
	if err := m.save(ft); err != nil {
		return nil, err
	}
	m.logf("added %s → %s (%s)", src, dest, mode)
	_ = m.WriteAgentDocs(ft)
	return e, nil
}

func makeReadOnly(dir string) error {
	return filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return err
		}
		return os.Chmod(p, info.Mode().Perm()&^0o222)
	})
}

// RemoveRepo deletes a repo folder; without force it refuses unsaved work.
func (m *Manager) RemoveRepo(ctx context.Context, ft *Feature, name string, force bool) error {
	e, ok := ft.Repos[name]
	if !ok {
		return fmt.Errorf("%s has no repo %q", ft.Name, name)
	}
	if !force && e.Mode == "write" {
		st, err := m.repoStatus(ctx, ft, e)
		if err != nil {
			return fmt.Errorf("cannot check %s (%v); use --force", name, err)
		}
		if st.Unsaved() {
			return fmt.Errorf("unsaved work: %s; use --force", st.Summary())
		}
	}
	unlock, err := m.Home.Lock("feature:" + ft.Slug)
	if err != nil {
		return err
	}
	defer unlock()
	if err := removeTree(filepath.Join(m.FeatureDir(ft.Slug), e.Rel())); err != nil {
		return err
	}
	_ = os.RemoveAll(filepath.Join(m.metaDir(ft.Slug), "out", name+".git"))
	delete(ft.Repos, name)
	if err := m.save(ft); err != nil {
		return err
	}
	return m.WriteAgentDocs(ft)
}

// RepoStatus is the state of one feature repo, read inside the sandbox.
type RepoStatus struct {
	Repo      *RepoEntry
	Branch    string
	Head      string
	Ahead     int // commits since Base
	Dirty     int // uncommitted files
	Err       error
	Unpushed  bool
	BranchErr bool
}

func (s RepoStatus) Unsaved() bool {
	return s.Repo.Mode == "write" && (s.Err != nil || s.Dirty > 0 || s.Unpushed)
}

func (s RepoStatus) Summary() string {
	if s.Err != nil {
		return fmt.Sprintf("%s: %v", s.Repo.Name, s.Err)
	}
	if s.Repo.Mode == "read" {
		return fmt.Sprintf("%-14s read-only reference (%s)", s.Repo.Name, s.Repo.Source)
	}
	parts := []string{fmt.Sprintf("%-14s %s", s.Repo.Name, s.Branch)}
	parts = append(parts, fmt.Sprintf("+%d commits", s.Ahead))
	if s.Dirty > 0 {
		parts = append(parts, fmt.Sprintf("%d uncommitted", s.Dirty))
	}
	if s.Unpushed {
		parts = append(parts, "not pushed")
	}
	return strings.Join(parts, ", ")
}

// sandboxPath is a repo's path inside the sandbox (same as on the host).
func (m *Manager) sandboxPath(ft *Feature, e *RepoEntry) string {
	return filepath.Join(m.FeatureDir(ft.Slug), e.Rel())
}

func (m *Manager) repoStatus(ctx context.Context, ft *Feature, e *RepoEntry) (RepoStatus, error) {
	st := RepoStatus{Repo: e}
	if e.Mode == "read" {
		return st, nil
	}
	p := m.sandboxPath(ft, e)
	// Works for an empty repo too (no HEAD commit, empty base).
	script := `cd "$1" || exit 1
branch=$(git symbolic-ref --short -q HEAD || echo DETACHED)
head=$(git rev-parse -q --verify HEAD || echo none)
if [ "$head" = none ]; then ahead=0
elif [ -n "$2" ]; then ahead=$(git rev-list --count "$2"..HEAD) || exit 1
else ahead=$(git rev-list --count HEAD) || exit 1; fi
dirty=$(git status --porcelain | wc -l) || exit 1
echo "$branch $head $ahead $dirty"`
	out, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "sh", "-c", script, "sh", p, e.Base)
	if err != nil {
		return st, err
	}
	f := strings.Fields(out)
	if len(f) < 4 {
		return st, fmt.Errorf("unexpected status output from sandbox: %q", out)
	}
	st.Branch, st.Head = f[0], f[1]
	st.Ahead, _ = strconv.Atoi(f[2])
	st.Dirty, _ = strconv.Atoi(f[3])
	st.Unpushed = st.Head != e.Base && st.Head != e.Pushed && st.Ahead > 0
	return st, nil
}

// Status reads every repo's state inside the sandbox.
func (m *Manager) Status(ctx context.Context, ft *Feature) ([]RepoStatus, error) {
	var out []RepoStatus
	for _, name := range sortedRepoNames(ft) {
		e := ft.Repos[name]
		st, err := m.repoStatus(ctx, ft, e)
		if err != nil {
			st.Err = err
		}
		out = append(out, st)
	}
	return out, nil
}

// Diff prints the combined diff (commits since base plus uncommitted) of
// every write repo, computed inside the sandbox.
func (m *Manager) Diff(ctx context.Context, ft *Feature) error {
	return m.eachDiff(ctx, ft, true, func(out string) error {
		_, err := io.WriteString(os.Stdout, out)
		return err
	})
}

// DiffText is Diff as plain text, without colors (for the GUI).
func (m *Manager) DiffText(ctx context.Context, ft *Feature) (string, error) {
	var b strings.Builder
	err := m.eachDiff(ctx, ft, false, func(out string) error {
		b.WriteString(out)
		return nil
	})
	return b.String(), err
}

// eachDiff passes on the diff of each write repo. The command gets no
// terminal: with one, sbx loses the end of the output.
func (m *Manager) eachDiff(ctx context.Context, ft *Feature, color bool, show func(string) error) error {
	for _, name := range sortedRepoNames(ft) {
		e := ft.Repos[name]
		if e.Mode != "write" {
			continue
		}
		out, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, m.diffArgv(ft, e, color)...)
		if err != nil {
			return err
		}
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if err := show(out); err != nil {
			return err
		}
	}
	return nil
}

// diffArgv is the command (run in the sandbox) for one repo's changes since
// the branch started: tracked changes, then untracked files diffed against
// /dev/null without touching the agent's index.
func (m *Manager) diffArgv(ft *Feature, e *RepoEntry, color bool) []string {
	base := e.Base
	if base == "" {
		base = "4b825dc642cb6eb9a060e54bf8d69288fbee4904" // empty tree: the repo started empty
	}
	c := "never"
	if color {
		c = "always"
	}
	script := `cd "$1" || exit 1
git -c color.ui=$4 --no-pager diff --src-prefix="a/$2/" --dst-prefix="b/$2/" "$3"
git ls-files --others --exclude-standard | while IFS= read -r f; do
  git -c color.ui=$4 --no-pager diff --no-index --src-prefix="a/$2/" --dst-prefix="b/$2/" -- /dev/null "$f"
done
true`
	return []string{"sh", "-c", script, "sh", m.sandboxPath(ft, e), e.Name, base, c}
}

// Fetch brings the latest upstream commits into a feature's write repos, or
// only those named by folder. It returns the full paths of the fetched ones.
func (m *Manager) Fetch(ctx context.Context, ft *Feature, names []string) ([]string, error) {
	if len(names) == 0 {
		for _, n := range sortedRepoNames(ft) {
			if ft.Repos[n].Mode == "write" {
				names = append(names, n)
			}
		}
	}
	var fetched []string
	for _, n := range names {
		if err := m.FetchRepo(ctx, ft, n); err != nil {
			return fetched, fmt.Errorf("%s: %w", n, err)
		}
		fetched = append(fetched, ft.Repos[n].Source.String())
	}
	return fetched, nil
}

// FetchRepo refreshes the source and fetches it into the clone's origin/*.
// The host writes a bundle to the read-only feed mount; the fetch itself
// runs inside the sandbox.
func (m *Manager) FetchRepo(ctx context.Context, ft *Feature, name string) error {
	e, ok := ft.Repos[name]
	if !ok {
		return fmt.Errorf("%s has no repo %q", ft.Name, name)
	}
	if e.Mode != "write" {
		return fmt.Errorf("%s is a read-only reference; remove and add it again to refresh", name)
	}
	from := e.Source.Path
	env := m.gitEnv(ctx, e.Source)
	if e.Source.Kind == "remote" {
		var err error
		if from, err = m.EnsureMirror(ctx, e.Source, true); err != nil {
			return err
		}
		env = []string{"GIT_TERMINAL_PROMPT=0"}
	}
	bundle := filepath.Join(m.feedDir(ft.Slug), name+".bundle")
	if err := os.MkdirAll(filepath.Dir(bundle), 0o755); err != nil {
		return err
	}
	if _, err := m.git(ctx, env, "-C", from, "bundle", "create", "--quiet", bundle, "--branches"); err != nil {
		if strings.Contains(err.Error(), "empty bundle") {
			return nil // the source has no commits yet: nothing to fetch
		}
		return err
	}
	_ = os.Chmod(bundle, 0o644)
	inside := filepath.Join(FeedMount, name+".bundle")
	_, err := m.Engine.Output(ctx, ft.Sandbox, ExecOpts{}, "git", "-C", m.sandboxPath(ft, e), "fetch", "--quiet", "--prune", inside, "+refs/heads/*:refs/remotes/origin/*")
	return err
}

// PushOpts are the options of jm push.
type PushOpts struct {
	PR        bool
	Upstream  bool // push local repos to their origin too
	ForcePush bool // allow non-fast-forward (git push --force-with-lease)
	Only      []string
}

// PushResult is the outcome for one repo.
type PushResult struct {
	Repo   string
	Target string
	Commit string
	PR     string
	Note   string
	Err    error
}

// Push sends branch <feature> of every write repo back to its source: the
// server of a remote repo, or a local repo and then, if asked, its origin.
// Only commits count: uncommitted changes stay in the clone, and repos without
// new commits are skipped.
func (m *Manager) Push(ctx context.Context, ft *Feature, o PushOpts) ([]PushResult, error) {
	var results []PushResult
	only := map[string]bool{}
	for _, n := range o.Only {
		only[n] = true
	}
	var todo []*RepoEntry
	for _, name := range sortedRepoNames(ft) {
		e := ft.Repos[name]
		if e.Mode == "write" && (len(only) == 0 || only[name]) {
			todo = append(todo, e)
		}
	}
	for _, e := range todo {
		results = append(results, m.pushOne(ctx, ft, e, o))
	}
	if err := m.save(ft); err != nil {
		return results, err
	}
	if o.PR {
		m.openPRs(ctx, ft, results)
		if err := m.save(ft); err != nil {
			return results, err
		}
	}
	return results, nil
}

func (m *Manager) pushOne(ctx context.Context, ft *Feature, e *RepoEntry, o PushOpts) PushResult {
	res := PushResult{Repo: e.Name}
	out := filepath.Join(m.metaDir(ft.Slug), "out", e.Name+".git")
	env := []string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=file"}
	if !fileExists(out) {
		if _, err := m.git(ctx, env, "init", "--quiet", "--bare", out); err != nil {
			res.Err = err
			return res
		}
	}
	clone := filepath.Join(m.FeatureDir(ft.Slug), e.Rel())
	ref := "refs/heads/" + ft.Name
	if _, err := m.git(ctx, env, "-C", out, "-c", "safe.directory="+clone, "-c", "protocol.file.allow=always",
		"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--", clone, "+"+ref+":"+ref); err != nil {
		if e.Base == "" && strings.Contains(err.Error(), "find remote ref") {
			res.Note = "no new commits" // an empty repo, still empty
			return res
		}
		res.Err = fmt.Errorf("read branch %s from feature: %w", ft.Name, err)
		return res
	}
	head, err := m.git(ctx, env, "-C", out, "rev-parse", ref)
	if err != nil {
		res.Err = err
		return res
	}
	res.Commit = head
	if head == e.Base {
		res.Note = "no new commits"
		return res
	}
	type step struct {
		target string
		env    []string
		done   *string // the commit pushed there last
	}
	steps := []step{{e.Source.URL, m.gitEnv(ctx, e.Source), &e.Pushed}}
	if e.Source.Kind == "local" {
		steps[0].target = e.Source.Path
		if o.Upstream {
			origin, err := m.git(ctx, nil, "-C", e.Source.Path, "remote", "get-url", "origin")
			if err != nil {
				res.Err = fmt.Errorf("not pushed: %s has no origin", e.Source.Path)
				return res
			}
			steps = append(steps, step{origin, []string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=" + remoteProtocols()}, &e.PushedOrigin})
		}
	}
	args := []string{"-C", out, "push", "--quiet"}
	if o.ForcePush {
		args = append(args, "--force-with-lease")
	}
	var targets []string
	for i, s := range steps {
		if *s.done == head {
			continue
		}
		if _, err := m.git(ctx, s.env, append(slices.Clone(args), "--", s.target, ref+":"+ref)...); err != nil {
			res.Err = err
			if i > 0 {
				res.Err = fmt.Errorf("the local repo has the branch, but its origin %s does not: %w", s.target, err)
			}
			return res
		}
		*s.done = head
		targets = append(targets, s.target)
	}
	if res.Target = strings.Join(targets, " and "); res.Target == "" {
		res.Note = "already pushed"
	}
	return res
}

func sortedRepoNames(ft *Feature) []string {
	names := make([]string, 0, len(ft.Repos))
	for n := range ft.Repos {
		names = append(names, n)
	}
	sortStrings(names)
	return names
}
