package jm

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// errNotOffered marks a well-formed name that no context offers.
var errNotOffered = errors.New("not offered")

func notOffered(name string) error {
	return fmt.Errorf("repo %q is %w by any context of this workspace; list_repos shows what is. The user can add a server or repo to a context (`jm set ctx <context> --server <address>`, `--local <path>` or `--local-root <dir>`), link another context (`jm link ctx <context> -w <workspace>`) or add the repo (`jm add repo <repo> -f <feature>`)", name, errNotOffered)
}

// RefOptions limits which reference forms are accepted. Requests from an
// agent allow names only: never URLs or host paths.
type RefOptions struct {
	AllowLocal bool
	AllowURL   bool
}

// CLIRefs accepts every form; AgentRefs accepts only names under a context's servers.
var (
	CLIRefs   = RefOptions{AllowLocal: true, AllowURL: true}
	AgentRefs = RefOptions{}
)

// ResolveRef turns a user or agent reference into a RepoSource.
// Forms: local path, git URL, github:o/r, gitlab:g/s/r, o/r or bare name
// (through the servers of a context).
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
	c, s := contextOf(src, contexts)
	src.Context = c
	if s.Type != "" {
		src.Provider = s.Type
	}
	return src, nil
}

// contextOf is the first context that offers a repo, whose settings host git
// uses, and the server it is on.
func contextOf(src RepoSource, contexts []*Context) (string, Server) {
	for _, c := range contexts {
		if src.Kind == "local" {
			if slices.ContainsFunc(c.LocalRepos(), func(r CatalogRepo) bool { return r.Source == src.Path }) {
				return c.Name, Server{}
			}
			continue
		}
		for _, s := range c.Servers {
			if s.Host == src.Host && s.has(src.FullName) {
				return c.Name, s
			}
		}
	}
	return "", Server{}
}

func anyRemote(cs []*Context) bool {
	for _, c := range cs {
		if len(c.Servers) > 0 || len(c.Local) > 0 || len(c.LocalRoots) > 0 {
			return true
		}
	}
	return false
}

// resolveName resolves "api", "acme/api" or "github.com/acme/api" through the
// servers of contexts, without asking them. strict requires the result to be
// one a context offers.
func resolveName(name string, contexts []*Context, wantProvider string, strict bool) (RepoSource, error) {
	name = strings.TrimSuffix(strings.Trim(name, "/"), ".git")
	if !repoPath.MatchString(name) || hasDotDot(name) {
		return RepoSource{}, fmt.Errorf("invalid repo name %q", name)
	}
	// Local repos of a context come first: they are the user's own checkouts.
	// A name that starts with a server's address is never a local one.
	onServer := slices.ContainsFunc(contexts, func(c *Context) bool {
		return slices.ContainsFunc(c.Servers, func(s Server) bool { return strings.HasPrefix(name, s.Host+"/") })
	})
	if wantProvider == "" && !onServer {
		if src, err := findLocal(name, contexts); err != nil || src.Path != "" {
			return src, err
		}
	}
	for _, c := range contexts {
		for _, s := range c.Servers {
			if wantProvider != "" && s.Type != wantProvider {
				continue
			}
			full, hosted := strings.CutPrefix(name, s.Host+"/")
			switch {
			case strings.Contains(full, "/") && s.has(full):
			case hosted:
				continue
			case !strings.Contains(full, "/") && s.Group != "":
				full = s.Group + "/" + full
			case !strings.Contains(full, "/") || strict:
				continue
			}
			return remoteSource(s.Type, s.Host, full, c.Name)
		}
	}
	if strict {
		return RepoSource{}, notOffered(name)
	}
	return RepoSource{}, fmt.Errorf("cannot resolve %q: give a full path, a git URL, or host/owner/repo", name)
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
	host = strings.ToLower(host)
	prov := publicType(host)
	if prov == "" && strings.Contains(host, "gitlab") {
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
