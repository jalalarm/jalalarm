package jm

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// RepoSource is where a feature repo comes from.
type RepoSource struct {
	Kind     string `yaml:"kind"`                // local | remote
	URL      string `yaml:"url,omitempty"`       // remote: git URL used by the host
	Path     string `yaml:"path,omitempty"`      // local: absolute path of the source repo
	Host     string `yaml:"host,omitempty"`      // remote: e.g. github.com
	FullName string `yaml:"full_name,omitempty"` // remote: e.g. acme/api or acme/platform/web
	Provider string `yaml:"provider,omitempty"`  // github | gitlab | ""
	Context  string `yaml:"context,omitempty"`   // context whose remote resolved it
}

// DefaultName is the default folder name in a feature: the last path segment.
func (s RepoSource) DefaultName() string {
	if s.Kind == "local" {
		return filepath.Base(s.Path)
	}
	return pathBase(s.FullName)
}

func (s RepoSource) String() string {
	if s.Kind == "local" {
		return s.Path
	}
	return s.Host + "/" + s.FullName
}

var (
	scpRe     = regexp.MustCompile(`^([A-Za-z0-9._-]+@)?([A-Za-z0-9.-]+):([^/].*)$`)
	repoPath  = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
	providers = map[string]string{"github": "github.com", "gitlab": "gitlab.com"}
)

// remoteSpec is a context remote: a provider plus an owner/group prefix.
type remoteSpec struct {
	provider, host, prefix string
}

// parseRemote parses "github:acme", "gitlab:acme/platform".
func parseRemote(r string) (remoteSpec, string, error) {
	prov, prefix, ok := strings.Cut(r, ":")
	host, known := providers[prov]
	if !ok || !known || !repoPath.MatchString(prefix) || hasDotDot(prefix) {
		return remoteSpec{}, "", fmt.Errorf("invalid remote %q: use github:<owner> or gitlab:<group>[/<subgroup>]", r)
	}
	return remoteSpec{provider: prov, host: host, prefix: prefix}, prefix, nil
}

// RefOptions limits which reference forms are accepted. Requests from an
// agent allow names only: never URLs or host paths.
type RefOptions struct {
	AllowLocal bool
	AllowURL   bool
}

// CLIRefs accepts every form; AgentRefs accepts only names under a context remote.
var (
	CLIRefs   = RefOptions{AllowLocal: true, AllowURL: true}
	AgentRefs = RefOptions{}
)

// ResolveRef turns a user or agent reference into a RepoSource.
// Forms: local path, git URL, github:o/r, gitlab:g/s/r, o/r or bare name
// (through a context remote).
func ResolveRef(ref string, contexts []*Context, opt RefOptions) (RepoSource, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return RepoSource{}, fmt.Errorf("empty repo reference")
	}
	if strings.HasPrefix(ref, "-") {
		return RepoSource{}, fmt.Errorf("invalid repo reference %q", ref)
	}
	isPathLike := strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "../") || strings.HasPrefix(ref, "~") || ref == "."
	if isPathLike {
		if !opt.AllowLocal {
			return RepoSource{}, fmt.Errorf("local paths are not allowed here: %q", ref)
		}
		return resolveLocal(ref)
	}
	if strings.Contains(ref, "://") || scpRe.MatchString(ref) && !strings.HasPrefix(ref, "github:") && !strings.HasPrefix(ref, "gitlab:") {
		if !opt.AllowURL {
			return RepoSource{}, fmt.Errorf("URLs are not allowed here: %q", ref)
		}
		return resolveURL(ref)
	}
	if prov, rest, ok := strings.Cut(ref, ":"); ok {
		host, known := providers[prov]
		if !known {
			return RepoSource{}, fmt.Errorf("unknown provider %q in %q (github: or gitlab:)", prov, ref)
		}
		if !opt.AllowURL {
			return resolveName(rest, contexts, prov, true)
		}
		return remoteSource(prov, host, rest, "")
	}
	// A bare relative dir like "api" that exists locally counts as local for the CLI.
	if opt.AllowLocal && !strings.Contains(ref, "/") && isGitDir(ref) && !anyRemote(contexts) {
		return resolveLocal("./" + ref)
	}
	return resolveName(ref, contexts, "", !opt.AllowURL)
}

// ResolveFull resolves a repo the user names by its full path: an absolute
// path, host/owner/name (as jm prints it), a git URL, or github:owner/name.
// Short names like "api" are refused, because they mean different repos in
// different places; the error says what the name could be.
func ResolveFull(ref string, contexts []*Context) (RepoSource, error) {
	ref = strings.TrimSpace(ref)
	var src RepoSource
	var err error
	host, rest, _ := strings.Cut(ref, "/")
	switch {
	case ref == "" || strings.HasPrefix(ref, "-"):
		return RepoSource{}, fmt.Errorf("invalid repo %q", ref)
	case strings.HasPrefix(ref, "/"), strings.HasPrefix(ref, "~/"):
		src, err = resolveLocal(ref)
	case strings.Contains(ref, ":"):
		src, err = ResolveRef(ref, nil, CLIRefs)
	case strings.Contains(host, ".") && strings.Trim(host, ".") != "" && strings.Contains(rest, "/"):
		src, err = resolveURL("git@" + host + ":" + rest)
		if err == nil && !strings.HasSuffix(src.URL, ".git") {
			src.URL += ".git"
		}
	default:
		hint := ""
		if s, err := ResolveRef(ref, contexts, CLIRefs); err == nil {
			hint = fmt.Sprintf(": did you mean %s?", s)
		}
		return RepoSource{}, fmt.Errorf("%q is not a full repo path (/path/to/repo, github.com/owner/name or a git URL)%s", ref, hint)
	}
	if err != nil {
		return RepoSource{}, err
	}
	src.Context = contextOf(src, contexts)
	return src, nil
}

// contextOf is the first context that offers a repo; host git uses its ssh key.
func contextOf(src RepoSource, contexts []*Context) string {
	for _, c := range contexts {
		if src.Kind == "local" {
			if c.localPath(filepath.Base(src.Path)) == src.Path {
				return c.Name
			}
			continue
		}
		if rs, _, err := parseRemote(c.Remote); err == nil && rs.host == src.Host && strings.HasPrefix(src.FullName, rs.prefix+"/") {
			return c.Name
		}
	}
	return ""
}

func anyRemote(cs []*Context) bool {
	for _, c := range cs {
		if c.Remote != "" || len(c.Local) > 0 || len(c.LocalRoots) > 0 {
			return true
		}
	}
	return false
}

// resolveName resolves "api" or "acme/api" through context remotes.
// strict requires the result to be under the context prefix.
func resolveName(name string, contexts []*Context, wantProvider string, strict bool) (RepoSource, error) {
	name = strings.TrimSuffix(strings.Trim(name, "/"), ".git")
	if !repoPath.MatchString(name) || hasDotDot(name) {
		return RepoSource{}, fmt.Errorf("invalid repo name %q", name)
	}
	// Local repos of a context come first: they are the user's own checkouts.
	if wantProvider == "" && !strings.Contains(name, "/") {
		for _, c := range contexts {
			if p := c.localPath(name); p != "" {
				return RepoSource{Kind: "local", Path: p, Context: c.Name}, nil
			}
		}
	}
	for _, c := range contexts {
		if c.Remote == "" {
			continue
		}
		rs, _, err := parseRemote(c.Remote)
		if err != nil {
			return RepoSource{}, fmt.Errorf("context %s: %w", c.Name, err)
		}
		if wantProvider != "" && rs.provider != wantProvider {
			continue
		}
		full := name
		switch {
		case strings.HasPrefix(name, rs.prefix+"/"):
		case !strings.Contains(name, "/"):
			full = rs.prefix + "/" + name
		case strict:
			continue
		}
		return remoteSource(rs.provider, rs.host, full, c.Name)
	}
	if strict {
		return RepoSource{}, fmt.Errorf("repo %q is not under any context remote of this workspace; ask the user to run `jm link ctx <context> -w <workspace>` (a context made with `jm create ctx <context> --remote github:<owner>`, `--local <path>` or `--local-root <dir>`) or `jm add repo <repo> -w <workspace>`", name)
	}
	return RepoSource{}, fmt.Errorf("cannot resolve %q: give a path, URL, github:owner/repo, or use a context with a remote", name)
}

func remoteSource(prov, host, full, ctx string) (RepoSource, error) {
	full = strings.TrimSuffix(strings.Trim(full, "/"), ".git")
	if !repoPath.MatchString(full) || hasDotDot(full) || !strings.Contains(full, "/") {
		return RepoSource{}, fmt.Errorf("invalid repo path %q (want owner/repo)", full)
	}
	return RepoSource{
		Kind: "remote", URL: "git@" + host + ":" + full + ".git", Host: host,
		FullName: full, Provider: prov, Context: ctx,
	}, nil
}

func resolveURL(ref string) (RepoSource, error) {
	var host, p string
	if m := scpRe.FindStringSubmatch(ref); m != nil && !strings.Contains(ref, "://") {
		host, p = m[2], m[3]
	} else {
		u, err := url.Parse(ref)
		if err != nil {
			return RepoSource{}, fmt.Errorf("invalid URL %q: %w", ref, err)
		}
		switch u.Scheme {
		case "ssh", "https", "http", "git+ssh":
		default:
			return RepoSource{}, fmt.Errorf("unsupported URL scheme %q (ssh or https)", u.Scheme)
		}
		host, p = u.Hostname(), u.Path
	}
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	if host == "" || !repoPath.MatchString(p) || hasDotDot(p) {
		return RepoSource{}, fmt.Errorf("invalid repo URL %q", ref)
	}
	prov := ""
	switch {
	case host == "github.com":
		prov = "github"
	case strings.Contains(host, "gitlab"):
		prov = "gitlab"
	}
	return RepoSource{Kind: "remote", URL: ref, Host: host, FullName: p, Provider: prov}, nil
}

func resolveLocal(ref string) (RepoSource, error) {
	abs, err := filepath.Abs(expandTilde(ref))
	if err != nil {
		return RepoSource{}, err
	}
	if !isGitDir(abs) {
		return RepoSource{}, fmt.Errorf("%s is not a git repository", abs)
	}
	return RepoSource{Kind: "local", Path: abs}, nil
}

func isGitDir(p string) bool {
	st, err := os.Stat(filepath.Join(p, ".git"))
	if err == nil {
		return st.IsDir() || st.Mode().IsRegular()
	}
	// bare repo
	return fileExists(filepath.Join(p, "HEAD")) && fileExists(filepath.Join(p, "objects"))
}

func hasDotDot(p string) bool {
	for _, s := range strings.Split(p, "/") {
		if s == ".." || s == "." {
			return true
		}
	}
	return false
}

func pathBase(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
