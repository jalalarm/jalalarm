package jm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Who a sandbox belongs to.
const (
	OwnerFeature  = "feature"  // a feature of this home
	OwnerLeftover = "leftover" // made by this home, but its feature is gone
	OwnerOther    = "other"    // of another home or tool: only shown
)

// SandboxInfo is what the engine knows about a sandbox.
type SandboxInfo struct {
	Name     string    `json:"name"`
	Agent    string    `json:"agent"`
	State    string    `json:"state"`
	CPUs     int       `json:"cpus"`
	Memory   string    `json:"memory"`
	Disk     int64     `json:"disk"` // bytes of its own, without the image
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used"`
}

// SandboxView is a sandbox with the feature it belongs to.
type SandboxView struct {
	SandboxInfo
	Owner     string    `json:"owner"`
	Feature   string    `json:"feature"`
	Workspace string    `json:"workspace"`
	Image     string    `json:"image"` // name of the image it was made from, if any
	Ports     []PortMap `json:"ports"`
}

// DiskUse is the disk space of all sandboxes and images, in bytes.
type DiskUse struct {
	Total       int64            `json:"total"`
	Reclaimable int64            `json:"reclaimable"` // of images no sandbox uses
	Sandbox     map[string]int64 `json:"-"`
}

// SandboxList is every sandbox on this computer. Disk is nil when unknown.
type SandboxList struct {
	Sandboxes []SandboxView `json:"sandboxes"`
	Disk      *DiskUse      `json:"disk"`
}

// Sandboxes lists the features' sandboxes (also missing ones), then leftovers
// of this home, then those of others.
func (m *Manager) Sandboxes(ctx context.Context) (SandboxList, error) {
	var res SandboxList
	infos, err := m.Engine.Sandboxes(ctx)
	if err != nil {
		return res, err
	}
	// Read after the sandboxes: a feature is saved before its sandbox is made,
	// so a new one is never taken for a leftover.
	features, err := m.Features()
	if err != nil {
		return res, err
	}
	if d, err := m.Engine.Disk(ctx); err != nil {
		m.logf("warning: disk use of sandboxes: %v", err)
	} else {
		res.Disk = &d
	}
	byName := map[string]SandboxInfo{}
	for _, i := range infos {
		if res.Disk != nil {
			i.Disk = res.Disk.Sandbox[i.Name]
		}
		byName[i.Name] = i
	}
	for _, ft := range features {
		i, ok := byName[ft.Sandbox]
		if !ok {
			i = SandboxInfo{Name: ft.Sandbox, Agent: ft.Agent, State: StateMissing, CPUs: ft.CPUs, Memory: ft.Memory, Created: ft.Created}
		}
		delete(byName, ft.Sandbox)
		res.Sandboxes = append(res.Sandboxes, SandboxView{SandboxInfo: i, Owner: OwnerFeature, Feature: ft.Name, Workspace: ft.Workspace, Image: ft.Image, Ports: ft.Ports})
	}
	var rest []SandboxView
	for _, i := range byName {
		owner := OwnerOther
		if m.ownSandbox(i.Name) {
			owner = OwnerLeftover
		}
		rest = append(rest, SandboxView{SandboxInfo: i, Owner: owner})
	}
	sort.Slice(rest, func(i, j int) bool {
		if rest[i].Owner != rest[j].Owner {
			return rest[i].Owner == OwnerLeftover
		}
		return rest[i].Name < rest[j].Name
	})
	res.Sandboxes = append(res.Sandboxes, rest...)
	return res, nil
}

// Mounts are the folders of this computer a feature's sandbox sees.
func (m *Manager) Mounts(ft *Feature) []Mount {
	mounts := []Mount{{Host: m.FeatureDir(ft.Slug)}, {Host: m.feedDir(ft.Slug), Target: FeedMount, ReadOnly: true}}
	for _, d := range m.docsMounts(ft) {
		mounts = append(mounts, Mount{Host: d.Host, Target: d.Path, ReadOnly: true})
	}
	return mounts
}

// ownSandbox tells by the name whether this home made a sandbox.
func (m *Manager) ownSandbox(name string) bool {
	return strings.HasPrefix(name, "jm-"+m.Home.Hash()+"-")
}

// sandboxStateOf is the state of a feature's sandbox now.
func (m *Manager) sandboxStateOf(ctx context.Context, ft *Feature) (string, error) {
	states, err := m.Engine.List(ctx)
	if err != nil {
		return "", err
	}
	if s, ok := states[ft.Sandbox]; ok {
		return s, nil
	}
	return "", fmt.Errorf("the sandbox %s of feature %s no longer exists", ft.Sandbox, ft.Name)
}

// StartSandbox starts a feature's sandbox. Its closed sessions stay closed
// until they are resumed.
func (m *Manager) StartSandbox(ctx context.Context, ft *Feature) error {
	st, err := m.sandboxStateOf(ctx, ft)
	if err != nil || st == StateRunning {
		return err
	}
	return m.Engine.Start(ctx, ft.Sandbox)
}

// StopSandbox stops a feature's sandbox. Its processes end; its files stay,
// and its sessions can be resumed.
func (m *Manager) StopSandbox(ctx context.Context, ft *Feature) error {
	unlock, err := m.Home.Lock("feature:" + ft.Slug)
	if err != nil {
		return err
	}
	defer unlock()
	// Any command run in a stopped sandbox starts it again, such as another jm
	// reading its sessions right now. So look again after stopping.
	for range 3 {
		st, err := m.sandboxStateOf(ctx, ft)
		if err != nil || st != StateRunning {
			return err
		}
		if err := m.Engine.Stop(ctx, ft.Sandbox); err != nil {
			return err
		}
	}
	if st, err := m.sandboxStateOf(ctx, ft); err != nil || st != StateRunning {
		return err
	}
	return fmt.Errorf("the sandbox of %s keeps starting again: something is using it", ft.Name)
}

// RemoveSandbox deletes a leftover sandbox of this home. All others are
// refused: a feature's goes with its feature, and the rest is not jm's.
func (m *Manager) RemoveSandbox(ctx context.Context, name string) error {
	if !m.ownSandbox(name) {
		return fmt.Errorf("sandbox %s was not made by this jm home; delete it with the tool that made it", name)
	}
	if err := m.featureFilesReadable(); err != nil {
		return err
	}
	if ft, err := m.BySandbox(name); err == nil {
		return fmt.Errorf("sandbox %s belongs to feature %s: delete the feature instead", name, ft.Name)
	}
	states, err := m.Engine.List(ctx)
	if err != nil {
		return err
	}
	if _, ok := states[name]; !ok {
		return fmt.Errorf("no sandbox %q (list them: jm get sandbox)", name)
	}
	return m.Engine.Remove(ctx, name)
}

// featureFilesReadable makes sure no feature is overlooked: Features skips
// files it cannot read, whose sandboxes would look like leftovers.
func (m *Manager) featureFilesReadable() error {
	files, err := filepath.Glob(m.Home.Path("ws-meta", "*.yaml"))
	if err != nil {
		return err
	}
	for _, f := range files {
		var ft Feature
		if err := readYAML(f, &ft); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("cannot tell which sandboxes are left over: %w", err)
		}
	}
	return nil
}
