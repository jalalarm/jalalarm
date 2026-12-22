package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

var managerAliases = []string{"managers"}

func (a *app) cmdManage() *cobra.Command {
	var agent string
	c := &cobra.Command{
		Use:   "manage [name]",
		Short: "Talk to an agent that manages jm for you (runs on this computer, without a sandbox)",
		Long: `Talk to an agent that sets up jm for you: tell it to create a project, and it
uses the jm command to make the context, workspace, features and sessions.

It is claude or codex, running on this computer as you, WITHOUT a sandbox.
Claude asks before every command but jm get, jm describe and jm help texts;
codex asks before all but a few harmless ones of its own. What you approve
runs with your rights.

The name is "main" unless given. An agent that does not exist is created, one
that does continues its conversation. The app shows the same agents under
Management.`,
		Example: `  jm manage

  # a second one, with codex
  jm manage ops --agent codex`,
		Args: optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			name := "main"
			if len(args) == 1 {
				name = args[0]
			}
			all, err := m.Home.Managers()
			if err != nil {
				return err
			}
			i := slices.IndexFunc(all, func(o jm.ManagerAgent) bool { return o.Name == name })
			if i < 0 {
				if err := m.Home.AddManager(name, agent); err != nil {
					return err
				}
			} else if cmd.Flags().Changed("agent") && all[i].Agent != agent {
				return fmt.Errorf("manager agent %s is %s; give another name for one with %s", name, all[i].Agent, agent)
			}
			mc, err := m.Home.StartManager(name)
			if err != nil {
				return err
			}
			defer mc.Release()
			if w := m.ManagerWarning(cmd.Context()); w != "" {
				fmt.Fprintln(os.Stderr, "warning:", w)
			}
			// Ctrl-C is for the agent. Ignoring it instead would be inherited.
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, os.Interrupt, syscall.SIGQUIT)
			defer signal.Stop(sig)
			p := &exec.Cmd{Path: mc.Argv[0], Args: mc.Argv, Dir: mc.Dir, Env: mc.Env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
			err = p.Run()
			if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
				return fmt.Errorf("%s ended with %s", progName(mc.Argv), ee)
			}
			return err
		},
	}
	c.Flags().StringVar(&agent, "agent", jm.ManagerAgents[0], "what a new one runs: "+strings.Join(jm.ManagerAgents, " or "))
	return c
}

func progName(argv []string) string { return argv[0][strings.LastIndexByte(argv[0], '/')+1:] }

func (a *app) getManagers() *cobra.Command {
	return &cobra.Command{
		Use:     "manager",
		Aliases: managerAliases,
		Short:   "List the agents that manage jm",
		Long:    `List the agents that manage jm, see jm manage.`,
		Example: `  jm get manager`,
		Args:    needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			all, err := m.Home.Managers()
			if err != nil {
				return err
			}
			t := newTable("NAME", "AGENT", "AGE")
			for _, o := range all {
				t.add(o.Name, o.Agent, age(o.Created))
			}
			return t.print("No manager agents found.")
		},
	}
}

func (a *app) deleteManager() *cobra.Command {
	return &cobra.Command{
		Use:     "manager <name>",
		Aliases: managerAliases,
		Short:   "Delete an agent that manages jm, with its folder",
		Long: `Delete an agent that manages jm (see jm manage), with its folder in the home.
What it set up in jm stays. Refused while it runs.`,
		Example: `  jm delete manager ops`,
		Args:    needArgs("manager agent name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.Home.RemoveManager(args[0]); err != nil {
				return err
			}
			fmt.Println("manager agent", args[0], "deleted")
			return nil
		},
	}
}

// ---------- request rules

// rulesTarget reads ws/<name> or ctx/<name>.
func rulesTarget(cmd *cobra.Command, arg string) (typ, name string, err error) {
	typ, name, _ = strings.Cut(arg, "/")
	switch {
	case name == "":
	case typ == "ws" || slices.Contains(wsAliases, typ):
		return "ws", name, nil
	case typ == "ctx" || slices.Contains(ctxAliases, typ):
		return "ctx", name, nil
	}
	return "", "", usagef(cmd, "%q is not ws/<name> or ctx/<name>", arg)
}

func loadRules(m *jm.Manager, typ, name string) (jm.RequestRules, error) {
	if typ == "ctx" {
		c, err := m.Home.LoadContext(name)
		if err != nil {
			return jm.RequestRules{}, err
		}
		return c.Rules(), nil
	}
	ws, err := m.LoadWorkspace(name)
	if err != nil {
		return jm.RequestRules{}, err
	}
	return ws.Rules(), nil
}

func (a *app) getRules() *cobra.Command {
	return &cobra.Command{
		Use:     "rules [ws/<name> | ctx/<name>]",
		Aliases: []string{"rule"},
		Short:   "List the rules that answer agents' repo requests, one row per mask",
		Long: `List the rules that answer agents' repo requests without asking you: of all
workspaces and contexts, or of one. Change them with jm set rules.`,
		Example: `  jm get rules
  jm get rules ws/shop`,
		Args: optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			var targets [][2]string
			if len(args) == 1 {
				typ, name, err := rulesTarget(cmd, args[0])
				if err != nil {
					return err
				}
				targets = append(targets, [2]string{typ, name})
			} else {
				wss, err := m.Workspaces()
				if err != nil {
					return err
				}
				for _, ws := range wss {
					targets = append(targets, [2]string{"ws", ws.Name})
				}
				names, err := m.Home.ListContexts()
				if err != nil {
					return err
				}
				for _, n := range names {
					targets = append(targets, [2]string{"ctx", n})
				}
			}
			t := newTable("OF", "RULE", "MASK")
			for _, o := range targets {
				r, err := loadRules(m, o[0], o[1])
				if err != nil {
					return err
				}
				for _, l := range []struct {
					rule  string
					masks []string
				}{{"approve", r.Write}, {"approve-read", r.Read}, {"deny", r.Deny}} {
					for _, mask := range l.masks {
						t.add(o[0]+"/"+o[1], l.rule, mask)
					}
				}
			}
			return t.print("No rules found: you are asked about every request.")
		},
	}
}

func (a *app) setRules() *cobra.Command {
	var write, read, deny []string
	c := &cobra.Command{
		Use:     "rules <ws/<name> | ctx/<name>>",
		Aliases: []string{"rule"},
		Short:   "Set which repo requests of agents are answered without asking you",
		Long: `Set which repo requests of agents are answered without asking you, for a
workspace or for every workspace that links a context. Each flag replaces its
list, and '' empties it; lists without a flag stay. Deny wins over the others,
wherever it is set.

A mask is a repo's path: * stands for a part of a name, ** for everything
below. A mask without a slash means repos of that name in any group, so *
is every repo.`,
		Example: `  # libraries for writing, the rest of the team for reading, no secrets
  jm set rules ws/shop --approve 'team/lib-*' --approve-read 'team/**' --deny '*-secrets'

  # ask again before anything is added
  jm set rules ctx/org --approve '' --approve-read ''`,
		Args: needArgs("ws/<name> or ctx/<name>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			typ, name, err := rulesTarget(cmd, args[0])
			if err != nil {
				return err
			}
			f := cmd.Flags()
			if !f.Changed("approve") && !f.Changed("approve-read") && !f.Changed("deny") {
				return usagef(cmd, "nothing to change: give --approve, --approve-read or --deny")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			r, err := loadRules(m, typ, name)
			if err != nil {
				return err
			}
			if f.Changed("approve") {
				r.Write = write
			}
			if f.Changed("approve-read") {
				r.Read = read
			}
			if f.Changed("deny") {
				r.Deny = deny
			}
			if typ == "ctx" {
				err = m.SetContextRules(name, r)
			} else {
				err = m.SetRules(name, r)
			}
			if err != nil {
				return err
			}
			fmt.Printf("rules of %s/%s updated\n", typ, name)
			return nil
		},
	}
	c.Flags().StringArrayVar(&write, "approve", nil, "mask of repos added for writing or reading (repeatable; replaces the list)")
	c.Flags().StringArrayVar(&read, "approve-read", nil, "mask of repos added if the agent only wants to read (repeatable; replaces the list)")
	c.Flags().StringArrayVar(&deny, "deny", nil, "mask of repos refused (repeatable; replaces the list)")
	return c
}
