package jm

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"gopkg.in/yaml.v3"
)

// HomeDirName is the folder name of a jalalarm home.
const HomeDirName = ".jalalarm"

// homeMarker marks a folder as a jalalarm home. A feature's own
// .jalalarm/ folder (agent requests) has no marker, so it is never mistaken
// for a home when walking up from the cwd.
const homeMarker = "home.yaml"

// Home is the root where jm keeps contexts, workspaces, features and mirrors.
type Home struct {
	Dir string
}

// HomeConfig is home.yaml. It marks a folder as a jm home and has the settings
// all workspaces share.
type HomeConfig struct {
	Agents []Agent `yaml:"agents,omitempty"` // see Home.Agents
	Images []Image `yaml:"images,omitempty"` // see Home.Images
}

// ResolveHome picks the home: flag, then JALALARM_HOME, then the nearest
// .jalalarm/ with a home.yaml above cwd, then ~/.jalalarm.
func ResolveHome(flag, cwd string) (*Home, error) {
	dir := flag
	if dir == "" {
		dir = os.Getenv("JALALARM_HOME")
	}
	if dir == "" && cwd != "" {
		for d := cwd; ; d = filepath.Dir(d) {
			cand := filepath.Join(d, HomeDirName)
			if fileExists(filepath.Join(cand, homeMarker)) {
				dir = cand
				break
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	if dir == "" {
		uh, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(uh, HomeDirName)
	}
	abs, err := filepath.Abs(expandTilde(dir))
	if err != nil {
		return nil, err
	}
	h := &Home{Dir: abs}
	return h, h.Init()
}

// Init creates the home layout if missing.
func (h *Home) Init() error {
	if err := h.splitRunDir(); err != nil {
		return err
	}
	for _, d := range []string{"contexts", "mirrors", "cache/catalog", "workspaces", "ws", "ws-meta", "requests", "secret", "runtime/locks"} {
		if err := os.MkdirAll(filepath.Join(h.Dir, d), 0o700); err != nil {
			return err
		}
	}
	if !fileExists(h.Path(homeMarker)) {
		return writeYAML(h.Path(homeMarker), &HomeConfig{})
	}
	return h.migrate()
}

// splitRunDir moves run/ of older homes to secret/ (tokens) and runtime/ (the
// rest). The tokens go first, so a stop halfway never leaves them in runtime/.
func (h *Home) splitRunDir() error {
	if !fileExists(h.Path("run")) {
		return nil
	}
	if err := os.MkdirAll(h.Path("secret"), 0o700); err != nil {
		return err
	}
	for _, n := range []string{"claude-oauth-token", "mcp.token"} {
		if fileExists(h.Path("secret", n)) {
			continue
		}
		// Not there: never set, or another jm is moving it right now.
		if err := os.Rename(h.Path("run", n), h.Path("secret", n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if fileExists(h.Path("runtime")) {
		// An older jm made run/ again. Remove it if it is empty.
		os.Remove(h.Path("run", "locks"))
		os.Remove(h.Path("run"))
		return nil
	}
	// A rename keeps locks that are held.
	if err := os.Rename(h.Path("run"), h.Path("runtime")); err != nil && !fileExists(h.Path("runtime")) {
		return err
	}
	return nil
}

func (h *Home) Path(parts ...string) string {
	return filepath.Join(append([]string{h.Dir}, parts...)...)
}

// Hash is a short stable id of this home, used in sandbox and MCP names.
func (h *Home) Hash() string {
	sum := sha256.Sum256([]byte(h.Dir))
	return hex.EncodeToString(sum[:])[:6]
}

func (h *Home) Config() (*HomeConfig, error) {
	var c HomeConfig
	if err := readYAML(h.Path(homeMarker), &c); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &c, nil
}

func (h *Home) SaveConfig(c *HomeConfig) error { return writeYAML(h.Path(homeMarker), c) }

// Lock takes an exclusive file lock named key until the returned func is called.
func (h *Home) Lock(key string) (func(), error) {
	f, err := os.OpenFile(h.Path("runtime", "locks", shortHash(key)+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// TryLock is Lock without waiting; it fails if the lock is held.
func (h *Home) TryLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:16]
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func expandTilde(p string) string {
	if p == "~" || len(p) > 1 && p[:2] == "~/" {
		if uh, err := os.UserHomeDir(); err == nil {
			return filepath.Join(uh, p[1:])
		}
	}
	return p
}

func readYAML(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// writeYAML writes atomically (temp file + rename).
func writeYAML(path string, v any) error {
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b, 0o600)
}

func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
