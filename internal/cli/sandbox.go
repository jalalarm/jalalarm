package cli

import (
	"fmt"
	"strings"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

var sandboxAliases = []string{"sandboxes", "sb"}

func (a *app) getSandboxes() *cobra.Command {
	return &cobra.Command{
		Use:     "sandbox [-f <feature> | -w <ws>]",
		Aliases: sandboxAliases,
		Short:   "List the sandboxes on this computer, with what they may use and take",
		Long: `List every sandbox on this computer, those of one workspace with -w, or that of
one feature with -f.

Columns: FEATURE is the feature it belongs to, "leftover" when this home made it
but its feature is gone (jm delete sandbox removes it), or "other" when another
home or tool made it; IMAGE is the one of jm get image it was made from;
CPUS and MEMORY are its limits; DISK is what it takes
itself, without the image that sandboxes share.`,
		Example: `  jm get sandbox
  jm get sandbox -w shop`,
		Args: optArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			scoped := a.feature != "" || a.ws != ""
			wanted := map[string]bool{}
			if scoped {
				fts, err := a.scopeFeatures(m)
				if err != nil {
					return err
				}
				for _, ft := range fts {
					wanted[ft.Name] = true
				}
			}
			list, err := m.Sandboxes(cmd.Context())
			if err != nil {
				return err
			}
			t := newTable("NAME", "FEATURE", "WORKSPACE", "STATE", "AGENT", "IMAGE", "CPUS", "MEMORY", "DISK", "PORTS", "USED")
			for _, s := range list.Sandboxes {
				if scoped && !wanted[s.Feature] {
					continue
				}
				feature := s.Feature
				if s.Owner != jm.OwnerFeature {
					feature = "<" + s.Owner + ">"
				}
				t.add(s.Name, feature, s.Workspace, s.State, s.Agent, s.Image, cpus(s.CPUs), s.Memory, disk(list, s), ports(s.Ports), used(s))
			}
			if err := t.print("No sandboxes found" + a.inScope() + "."); err != nil {
				return err
			}
			if list.Disk != nil && !scoped {
				fmt.Printf("\nDisk: %s for all sandboxes and images, %s of it container images no sandbox uses\n", size(list.Disk.Total), size(list.Disk.Reclaimable))
			}
			return nil
		},
	}
}

func (a *app) describeSandbox() *cobra.Command {
	return &cobra.Command{
		Use:     "sandbox -f <feature>",
		Aliases: sandboxAliases,
		Short:   "Show a feature's sandbox: state, limits, disk, ports and folders",
		Long: `Show the sandbox of a feature: its state, agent, limits, disk use and ports, and
the folders of this computer it can see.`,
		Example: `  jm describe sandbox -f feature/1`,
		Args:    optArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			list, err := m.Sandboxes(cmd.Context())
			if err != nil {
				return err
			}
			for _, s := range list.Sandboxes {
				if s.Feature != ft.Name {
					continue
				}
				fmt.Printf("Name:      %s\nFeature:   %s\nWorkspace: %s\nState:     %s\nAgent:     %s\nImage:     %s\nCPUs:      %s\nMemory:    %s\nDisk:      %s\nPorts:     %s\nCreated:   %s ago\nUsed:      %s\n",
					s.Name, s.Feature, s.Workspace, s.State, s.Agent, orNone(s.Image), orNone(cpus(s.CPUs)), orNone(s.Memory), orNone(disk(list, s)),
					orNone(ports(s.Ports)), age(s.Created), used(s))
			}
			fmt.Println("\nFolders:")
			t := newTable("HERE", "IN THE SANDBOX", "ACCESS")
			for _, mt := range m.Mounts(ft) {
				target, access := mt.Target, "write"
				if target == "" {
					target = mt.Host
				}
				if mt.ReadOnly {
					access = "read"
				}
				t.add(mt.Host, target, access)
			}
			return t.print("<none>")
		},
	}
}

func (a *app) deleteSandbox() *cobra.Command {
	return &cobra.Command{
		Use:     "sandbox <name>...",
		Aliases: sandboxAliases,
		Short:   "Delete leftover sandboxes, whose feature is gone",
		Long: `Delete sandboxes that this home made and whose feature is gone, shown as
<leftover> in jm get sandbox. The sandbox of a feature goes with it: jm delete
feature. Sandboxes of other homes and tools are refused.`,
		Example: `  jm delete sandbox jm-139031-old`,
		Args:    needArgs("sandbox name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			for _, n := range args {
				if err := m.RemoveSandbox(cmd.Context(), n); err != nil {
					return err
				}
				fmt.Println("sandbox", n, "deleted")
			}
			return nil
		},
	}
}

func (a *app) cmdStart() *cobra.Command {
	return &cobra.Command{
		Use:   "start -f <feature>",
		Short: "Start a feature's sandbox",
		Long: `Start the sandbox of a feature. Its closed sessions stay closed: reopen them with
jm resume. Running or resuming a session starts the sandbox too.`,
		Example: `  jm start -f feature/1`,
		Args:    optArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			if err := m.StartSandbox(cmd.Context(), ft); err != nil {
				return err
			}
			fmt.Println("sandbox of", ft.Name, "is running")
			return nil
		},
	}
}

func (a *app) cmdStop() *cobra.Command {
	return &cobra.Command{
		Use:   "stop -f <feature>",
		Short: "Stop a feature's sandbox: its processes end, its files stay",
		Long: `Stop the sandbox of a feature, to free its CPUs and memory. Every process in it
ends, also working agents. Its files stay, and its sessions can be reopened with
jm resume.`,
		Example: `  jm stop -f feature/1`,
		Args:    optArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			if err := m.StopSandbox(cmd.Context(), ft); err != nil {
				return err
			}
			fmt.Printf("sandbox of %s is stopped; reopen its sessions with jm resume <session> -f %s\n", ft.Name, ft.Name)
			return nil
		},
	}
}

func cpus(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func ports(pp []jm.PortMap) string { return portList(&jm.Feature{Ports: pp}) }

func used(s jm.SandboxView) string {
	if s.LastUsed.IsZero() {
		return "<unknown>"
	}
	return age(s.LastUsed) + " ago"
}

func disk(l jm.SandboxList, s jm.SandboxView) string {
	if l.Disk == nil || s.State == jm.StateMissing {
		return ""
	}
	return size(s.Disk)
}

// size writes bytes as the app does: 125 MB, 1.5 GB.
func size(n int64) string {
	switch {
	case n >= 1e9:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e9), ".0") + " GB"
	case n >= 1e6:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.0f kB", float64(n)/1e3)
}
