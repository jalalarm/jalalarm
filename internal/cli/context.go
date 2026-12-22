package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func sortStrings(s []string) { sort.Strings(s) }

func (a *app) cmdContext() *cobra.Command {
	c := &cobra.Command{Use: "context", Short: "Manage contexts (docs, repo source, auto-approve rules)"}

	c.AddCommand(&cobra.Command{
		Use:   "ls",
		Short: "List contexts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			names, err := m.Home.ListContexts()
			if err != nil {
				return err
			}
			cfg, _ := m.Home.Config()
			for _, n := range names {
				mark := " "
				if cfg != nil && cfg.DefaultContext == n {
					mark = "*"
				}
				fmt.Println(mark, n)
			}
			if len(names) == 0 {
				fmt.Println("no contexts (jm context add <name> --docs <dir> --remote github:<owner>)")
			}
			return nil
		},
	})

	var add jm.Context
	var approve, approveRead, local, localRoots []string
	var clearLocal bool
	addCmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Create or update a context",
		Example: `  jm context add org --docs ~/acme-docs --remote github:acme --auto-approve 'acme/lib-*' --auto-approve-read 'acme/*'
  jm context add gl --remote gitlab:acme/platform --ssh-key ~/.ssh/acme_bot
  jm context add org --local ~/code/api --local-root ~/work   # local repos, by folder name`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			ctx := &jm.Context{Name: args[0]}
			if old, err := m.Home.LoadContext(args[0]); err == nil {
				ctx = old
			}
			f := cmd.Flags()
			if f.Changed("docs") {
				abs, err := filepath.Abs(expand(add.Docs))
				if err != nil {
					return err
				}
				ctx.Docs = abs
			}
			if f.Changed("remote") {
				ctx.Remote = add.Remote
			}
			if clearLocal {
				ctx.Local, ctx.LocalRoots = nil, nil
			}
			ctx.Local = appendUnique(ctx.Local, local...)
			ctx.LocalRoots = appendUnique(ctx.LocalRoots, localRoots...)
			if f.Changed("default-repo") {
				ctx.DefaultRepos = add.DefaultRepos
			}
			if f.Changed("policy") {
				ctx.Policy = add.Policy
			}
			if f.Changed("ssh-key") {
				ctx.SSHKey = expand(add.SSHKey)
			}
			if f.Changed("notify") {
				ctx.Notify = add.Notify
			}
			if f.Changed("memory") {
				ctx.Memory = add.Memory
			}
			if f.Changed("cpus") {
				ctx.CPUs = add.CPUs
			}
			if f.Changed("auto-approve") || f.Changed("auto-approve-read") {
				ctx.AutoApprove = nil
				if len(approve) > 0 {
					ctx.AutoApprove = append(ctx.AutoApprove, jm.RuleSpec{Mode: "write", Repos: approve})
				}
				if len(approveRead) > 0 {
					ctx.AutoApprove = append(ctx.AutoApprove, jm.RuleSpec{Mode: "read", Repos: approveRead})
				}
			}
			if err := m.Home.SaveContext(ctx); err != nil {
				return err
			}
			fmt.Println("saved", m.Home.Path("contexts", ctx.Name+".yaml"))
			return nil
		},
	}
	fl := addCmd.Flags()
	fl.StringVar(&add.Docs, "docs", "", "docs folder, mounted read-only at /ctx/<name>")
	fl.StringVar(&add.Remote, "remote", "", "repo source for bare names: github:<owner> or gitlab:<group>[/<sub>]")
	fl.StringArrayVar(&local, "local", nil, "add a local git repo, requested by its folder name (repeatable)")
	fl.StringArrayVar(&localRoots, "local-root", nil, "add a folder whose git subfolders can be requested by name (repeatable)")
	fl.BoolVar(&clearLocal, "clear-local", false, "remove all local repos and roots before adding")
	fl.StringArrayVar(&add.DefaultRepos, "default-repo", nil, "repo added to every new workspace (repeatable)")
	fl.StringArrayVar(&approve, "auto-approve", nil, "glob of repos agents may add without asking (repeatable)")
	fl.StringArrayVar(&approveRead, "auto-approve-read", nil, "glob of repos agents may add read-only without asking")
	fl.StringVar(&add.Policy, "policy", "", "sbx network policy name (informational for now)")
	fl.StringVar(&add.SSHKey, "ssh-key", "", "ssh key for host git on this context's repos")
	fl.StringVar(&add.Notify, "notify", "", "webhook URL (ntfy, Slack) for repo requests")
	fl.StringVar(&add.Memory, "memory", "", "default sandbox memory")
	fl.IntVar(&add.CPUs, "cpus", 0, "default sandbox CPUs")
	c.AddCommand(addCmd)

	c.AddCommand(&cobra.Command{
		Use:   "show <name>",
		Short: "Print a context",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			ctx, err := m.Home.LoadContext(args[0])
			if err != nil {
				return err
			}
			b, err := yaml.Marshal(ctx)
			if err != nil {
				return err
			}
			fmt.Print(string(b))
			return nil
		},
	})

	c.AddCommand(&cobra.Command{
		Use:   "attach <ws> <name>...",
		Short: "Add contexts to an existing workspace (remote and auto-approve apply at once)",
		Example: `  jm context add org --remote github:acme
  jm context attach test1 org`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			for _, n := range args[1:] {
				docs, err := m.AttachContext(w, n)
				if err != nil {
					return err
				}
				fmt.Printf("%s now uses context %s\n", w.Name, n)
				if docs {
					fmt.Fprintf(os.Stderr, "note: docs of %s are not mounted: sbx fixes mounts when the sandbox is created (new workspaces get them)\n", n)
				}
			}
			return nil
		},
	})
	c.AddCommand(&cobra.Command{
		Use:   "detach <ws> <name>",
		Short: "Remove a context from a workspace (its repos stay)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			return m.DetachContext(w, args[1])
		},
	})
	c.AddCommand(&cobra.Command{
		Use:   "use <name>",
		Short: "Set the default context (use \"\" to clear)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			if args[0] != "" {
				if _, err := m.Home.LoadContext(args[0]); err != nil {
					return err
				}
			}
			cfg, err := m.Home.Config()
			if err != nil {
				return err
			}
			cfg.DefaultContext = args[0]
			return m.Home.SaveConfig(cfg)
		},
	})
	return c
}

func appendUnique(list []string, add ...string) []string {
	for _, a := range add {
		a = expand(a)
		if abs, err := filepath.Abs(a); err == nil {
			a = abs
		}
		dup := false
		for _, l := range list {
			dup = dup || l == a
		}
		if !dup {
			list = append(list, a)
		}
	}
	return list
}
