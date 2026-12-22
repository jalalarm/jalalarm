package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

// ---------- hosts

func (a *app) hostFlags(c *cobra.Command, h *jm.Host) {
	c.Flags().StringVar(&h.SSH, "ssh", "", "ssh destination: user@server, or an alias from ~/.ssh/config")
	c.Flags().StringVar(&h.JM, "jm", "", "path of jm on the server (default: jm on the login shell's PATH)")
	c.Flags().StringVar(&h.Home, "home-dir", "", "jm home on the server (default: the server's default, ~/.jalalarm)")
}

func (a *app) createHost() *cobra.Command {
	var h jm.Host
	c := &cobra.Command{
		Use:   "host <name> --ssh <user@server>",
		Short: "Add a remote server that runs jm, reached over ssh",
		Long: `Add a remote server. jm must be installed there (and sbx set up); the server
keeps its own contexts, workspaces and features. Afterwards any command runs there
with --host <name>, and the GUI shows the host in its sidebar.

ssh must log in without prompts: use a key in your ssh-agent (or with no
passphrase) and accept the server's host key once with a plain ssh.`,
		Example: `  jm create host box --ssh me@box.example.com
  jm create host box --ssh box --jm /usr/local/bin/jm --home-dir /srv/jalalarm

  # then, on that server
  jm --host box get ws`,
		Args: needArgs("host name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			if h.SSH == "" {
				return usagef(cmd, "missing --ssh <user@server>")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if _, err := m.Home.LookupHost(args[0]); err == nil {
				return fmt.Errorf("host %s exists; change it with jm set host %s ...", args[0], args[0])
			}
			h.Name = args[0]
			if err := m.Home.SaveHost(&h); err != nil {
				return err
			}
			fmt.Printf("host %s added; check it with jm get host %s\n", h.Name, h.Name)
			return nil
		},
	}
	a.hostFlags(c, &h)
	return c
}

func (a *app) setHost() *cobra.Command {
	var h jm.Host
	c := &cobra.Command{
		Use:   "host <name>",
		Short: "Change a remote host: only the flags given change",
		Long:  `Change a remote host's ssh destination, jm path or jm home. Only the flags you give change.`,
		Example: `  jm set host box --ssh me@new-box.example.com
  jm set host box --jm /opt/jm/bin/jm`,
		Args: needArgs("host name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			f := cmd.Flags()
			if !f.Changed("ssh") && !f.Changed("jm") && !f.Changed("home-dir") {
				return usagef(cmd, "nothing to change: give --ssh, --jm or --home-dir")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			cur, err := m.Home.LookupHost(args[0])
			if err != nil {
				return err
			}
			if f.Changed("ssh") {
				cur.SSH = h.SSH
			}
			if f.Changed("jm") {
				cur.JM = h.JM
			}
			if f.Changed("home-dir") {
				cur.Home = h.Home
			}
			if err := m.Home.SaveHost(cur); err != nil {
				return err
			}
			fmt.Println("host", cur.Name, "updated")
			return nil
		},
	}
	a.hostFlags(c, &h)
	return c
}

func (a *app) getHost() *cobra.Command {
	return &cobra.Command{
		Use:     "host [name]",
		Aliases: []string{"hosts"},
		Short:   "List remote hosts and whether jm answers there",
		Long: `List remote hosts. VERSION is the jm version the server reports over ssh
(checked now, 10 s at most); <unreachable> means ssh or jm failed, with the
reason printed below the table.`,
		Example: `  jm get host
  jm get host box`,
		Args: optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			hosts, err := m.Home.Hosts()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				h, err := m.Home.LookupHost(args[0])
				if err != nil {
					return err
				}
				hosts = []*jm.Host{h}
			}
			versions := make([]string, len(hosts))
			problems := make([]string, len(hosts))
			var wg sync.WaitGroup
			for i, h := range hosts {
				wg.Add(1)
				go func(i int, h *jm.Host) {
					defer wg.Done()
					versions[i], problems[i] = probeHost(cmd.Context(), h)
				}(i, h)
			}
			wg.Wait()
			t := newTable("NAME", "SSH", "JM", "HOME", "VERSION")
			for i, h := range hosts {
				t.add(h.Name, h.SSH, h.JM, h.Home, versions[i])
			}
			if err := t.print("No hosts found."); err != nil {
				return err
			}
			for i, p := range problems {
				if p != "" {
					fmt.Fprintf(os.Stderr, "%s: %s\n", hosts[i].Name, p)
				}
			}
			return nil
		},
	}
}

// probeHost asks the server for its jm version.
func probeHost(ctx context.Context, h *jm.Host) (version, problem string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	argv := h.SSHCommand([]string{"--version"}, false)
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return "<unreachable>", firstLine(fmt.Errorf("%s", text))
	}
	f := strings.Fields(text)
	if len(f) == 0 {
		return "<unknown>", ""
	}
	return f[len(f)-1], ""
}

func (a *app) deleteHost() *cobra.Command {
	return &cobra.Command{
		Use:     "host <name>...",
		Aliases: []string{"hosts"},
		Short:   "Remove remote hosts from the list (nothing changes on the servers)",
		Long:    `Remove remote hosts from this machine's list. The servers and their workspaces are not touched.`,
		Example: `  jm delete host box`,
		Args:    needArgs("host name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			for _, n := range args {
				if err := m.Home.RemoveHost(n); err != nil {
					return err
				}
				fmt.Println("host", n, "deleted")
			}
			return nil
		},
	}
}

// ---------- api (for the GUI)

func (a *app) cmdAPI() *cobra.Command {
	return &cobra.Command{
		Use:    "api",
		Short:  "Serve jm as JSON calls on stdin/stdout (used by the GUI over ssh)",
		Long:   `Serve jm as newline-delimited JSON calls on stdin and stdout. The GUI starts it over ssh to manage a remote host.`,
		Hidden: true,
		Args:   needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			svc := jm.NewService(m)
			defer svc.Close()
			return jm.ServeRPC(ctx, svc, os.Stdin, os.Stdout)
		},
	}
}

// resolveHost turns a --host value into a host: a saved host by name, or
// a plain ssh destination.
func resolveHost(value string, args []string) (*jm.Host, error) {
	if value == "" || strings.HasPrefix(value, "-") {
		return nil, fmt.Errorf("invalid --host")
	}
	home := ""
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == "--home" && i+1 < len(args) {
			home = args[i+1]
		} else if v, ok := strings.CutPrefix(a, "--home="); ok {
			home = v
		}
	}
	cwd, _ := os.Getwd()
	if h, err := jm.ResolveHome(home, cwd); err == nil {
		if x, err := h.LookupHost(value); err == nil {
			return x, nil
		}
	}
	return &jm.Host{Name: value, SSH: value}, nil
}
