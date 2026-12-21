package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

func (a *app) cmdInit() *cobra.Command {
	return &cobra.Command{
		Use:   "init [dir]",
		Short: "Create a .jalalarm home in a project folder",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			h := &jm.Home{Dir: filepath.Join(abs, jm.HomeDirName)}
			if err := h.Init(); err != nil {
				return err
			}
			fmt.Println("created", h.Dir)
			fmt.Println("tip: add .jalalarm/ to .gitignore")
			return nil
		},
	}
}

func (a *app) cmdNew() *cobra.Command {
	var o jm.NewOpts
	c := &cobra.Command{
		Use:   "new <ws>",
		Short: "Create a workspace: folder, sandbox, branch <ws> in each repo",
		Example: `  jm new feature/123
  jm new feature/123 -c org -r api -r ~/code/web -r gitlab:acme/platform/infra
  jm new feature/123 -c org --auto-approve 'acme/lib-*' -p 3000`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			o.Name, o.Contexts = args[0], a.contexts
			w, err := m.New(cmd.Context(), o)
			if err != nil {
				return err
			}
			fmt.Printf("workspace %s ready: %s\n", w.Name, m.WSDir(w.Slug))
			for _, p := range w.Ports {
				fmt.Printf("  port %d → localhost:%d\n", p.Sandbox, p.Host)
			}
			fmt.Printf("next: jm run %s main -- claude\n", w.Name)
			return nil
		},
	}
	c.Flags().StringArrayVarP(&o.Repos, "repo", "r", nil, "repo to add: path, URL, github:o/r, gitlab:g/r, or name via context (repeatable)")
	c.Flags().StringArrayVar(&o.AutoApprove, "auto-approve", nil, "glob of repos the agent may add without asking, e.g. 'acme/lib-*'")
	c.Flags().IntSliceVarP(&o.Ports, "publish", "p", nil, "sandbox port to publish on a free host port (repeatable)")
	c.Flags().StringVar(&o.Memory, "memory", "", "sandbox memory (default 4g)")
	c.Flags().IntVar(&o.CPUs, "cpus", 0, "sandbox CPUs (default 4)")
	c.Flags().StringVar(&o.Agent, "agent", "claude", "sbx agent image: claude, codex, shell, ...")
	c.Flags().BoolVar(&o.AllowSSHAgent, "allow-ssh-agent", false, "allow sbx to forward your ssh-agent (not recommended)")
	return c
}

func (a *app) cmdLs() *cobra.Command {
	return &cobra.Command{
		Use:   "ls",
		Short: "List workspaces with repos, sessions, ports and pending requests",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			all, err := m.List()
			if err != nil {
				return err
			}
			if len(all) == 0 {
				fmt.Println("no workspaces (jm new <ws>)")
				return nil
			}
			states, err := m.Engine.List(cmd.Context())
			if err != nil {
				fmt.Fprintln(os.Stderr, "warning: sbx ls:", firstLine(err))
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "WORKSPACE\tSANDBOX\tREPOS\tSESSIONS\tPORTS\tREQUESTS")
			for _, w := range all {
				for _, r := range m.ImportFileRequests(cmd.Context(), w) {
					_ = r
				}
				state := jm.StateMissing
				if s, ok := states[w.Sandbox]; ok {
					state = s
				}
				var repos []string
				for _, n := range sortedKeys(w.Repos) {
					e := w.Repos[n]
					if e.Mode == "read" {
						n += "(ro)"
					}
					repos = append(repos, n)
				}
				sess := "-"
				if state == jm.StateRunning {
					if ss, err := m.Sessions(cmd.Context(), w); err == nil && len(ss) > 0 {
						var parts []string
						for _, s := range ss {
							parts = append(parts, fmt.Sprintf("%s(%d)", s.Name, s.Windows))
						}
						sess = strings.Join(parts, " ")
					}
				}
				var ports []string
				for _, p := range w.Ports {
					ports = append(ports, fmt.Sprintf("%d→%d", p.Sandbox, p.Host))
				}
				pend, _ := m.Requests(w.Slug, jm.ReqPending)
				req := "-"
				if len(pend) > 0 {
					req = fmt.Sprintf("%d pending", len(pend))
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", w.Name, state, orDash(strings.Join(repos, " ")), sess, orDash(strings.Join(ports, " ")), req)
			}
			return tw.Flush()
		},
	}
}

func (a *app) cmdRm() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:   "rm <ws>",
		Short: "Remove a workspace: sandbox and folder (refuses unsaved work)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.Remove(cmd.Context(), args[0], force); err != nil {
				return err
			}
			fmt.Println("removed", args[0])
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "delete even with uncommitted or unpushed changes")
	return c
}

func (a *app) cmdStatus() *cobra.Command {
	return &cobra.Command{
		Use:   "status <ws>",
		Short: "Show every repo: branch, new commits, uncommitted files, push state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			sts, err := m.Status(cmd.Context(), w)
			if err != nil {
				return err
			}
			if len(sts) == 0 {
				fmt.Println("no repos (jm repo add", w.Name, "<ref>)")
			}
			for _, s := range sts {
				fmt.Println(s.Summary())
			}
			return nil
		},
	}
}

func (a *app) cmdDiff() *cobra.Command {
	return &cobra.Command{
		Use:   "diff <ws>",
		Short: "Show the combined diff of all repos since the branch started",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			return m.Diff(cmd.Context(), w)
		},
	}
}

func (a *app) cmdPush() *cobra.Command {
	var o jm.PushOpts
	c := &cobra.Command{
		Use:   "push <ws>",
		Short: "Push branch <ws> of every repo back to where it came from",
		Example: `  jm push feature/123
  jm push feature/123 --pr
  jm push feature/123 --repo api --upstream`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			res, err := m.Push(cmd.Context(), w, o)
			failed := false
			for _, r := range res {
				switch {
				case r.Err != nil:
					failed = true
					fmt.Printf("✗ %-14s %v\n", r.Repo, r.Err)
				case r.Note != "":
					line := fmt.Sprintf("- %-14s %s", r.Repo, r.Note)
					if r.PR != "" {
						line += "  " + r.PR
					}
					fmt.Println(line)
				default:
					line := fmt.Sprintf("✓ %-14s %s → %s", r.Repo, short(r.Commit), r.Target)
					if r.PR != "" {
						line += "  " + r.PR
					}
					fmt.Println(line)
				}
			}
			if err != nil {
				return err
			}
			if failed {
				for _, r := range res {
					if strings.HasPrefix(r.Note, "not pushed") {
						return fmt.Errorf("nothing was pushed: every repo must be ready first")
					}
				}
				return fmt.Errorf("some repos failed to push")
			}
			return nil
		},
	}
	c.Flags().BoolVar(&o.PR, "pr", false, "open a PR/MR per repo (gh/glab), linked to each other")
	c.Flags().BoolVar(&o.Upstream, "upstream", false, "for local repos, push to their origin instead of the local repo")
	c.Flags().BoolVar(&o.Force, "force", false, "push even with uncommitted changes")
	c.Flags().BoolVar(&o.ForcePush, "force-push", false, "allow non-fast-forward (force-with-lease)")
	c.Flags().StringArrayVar(&o.Only, "repo", nil, "push only these repos (repeatable)")
	return c
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func short(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func firstLine(err error) string {
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
