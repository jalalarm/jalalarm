package jm

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PruneCache removes mirrors that no workspace or feature uses and that were not
// fetched within older, plus expired catalog files.
func (m *Manager) PruneCache(older time.Duration) ([]string, error) {
	used := map[string]bool{}
	all, err := m.Features()
	if err != nil {
		return nil, err
	}
	for _, ft := range all {
		for _, e := range ft.Repos {
			if e.Source.Kind == "remote" {
				used[m.mirrorDir(e.Source)] = true
			}
		}
	}
	wss, err := m.Workspaces()
	if err != nil {
		return nil, err
	}
	for _, ws := range wss {
		for _, r := range ws.Repos {
			if r.Source.Kind == "remote" {
				used[m.mirrorDir(r.Source)] = true
			}
		}
	}
	var removed []string
	root := m.Home.Path("mirrors")
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || p == root {
			return err
		}
		if !strings.HasSuffix(p, ".git") {
			return nil
		}
		if !used[p] {
			last := time.Time{}
			if st, err := os.Stat(filepath.Join(p, "jm-fetched")); err == nil {
				last = st.ModTime()
			}
			if time.Since(last) > older {
				unlock, err := m.Home.Lock("mirror:" + p)
				if err == nil {
					if os.RemoveAll(p) == nil {
						removed = append(removed, p)
					}
					unlock()
				}
			}
		}
		return filepath.SkipDir
	})
	cats, _ := filepath.Glob(m.Home.Path("cache", "catalog", "*.json"))
	for _, c := range cats {
		if st, err := os.Stat(c); err == nil && time.Since(st.ModTime()) > catalogTTL {
			if os.Remove(c) == nil {
				removed = append(removed, c)
			}
		}
	}
	return removed, err
}
