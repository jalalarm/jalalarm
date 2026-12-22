package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// ---------- new

func (a *app) cmdNew() *cobra.Command {
	var o jm.NewOpts
	var ctx jm.Context
	var approveRead, local, localRoots []string
	var clearLocal bool
	c := &cobra.Command{
		Use:   "new (-w <ws> | -c <context>)",
		Short: "Create a workspace, or create/update a context",
		Example: `  jm new -w feature/1
  jm new -w feature/1 -c org -r api -r ~/code/web -r gitlab:acme/platform/infra
  jm new -w feature/1 -c org --auto-approve 'acme/lib-*' -p 3000
  jm new -c org --remote github:acme --docs ~/acme-docs
  jm new -c org --local ~/code/api --local-root ~/work --auto-approve-read 'acme/*'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			f := cmd.Flags()
			if a.ws != "" {
				if err := allow(cmd, "ws", "context", "repo"); err != nil {
					return err
				}
				for _, n := range []string{"docs", "remote", "local", "local-root", "clear-local", "default-repo", "auto-approve-read", "policy", "ssh-key", "notify"} {
					if f.Changed(n) {
						return fmt.Errorf("--%s is a context option: jm new -c <context> --%s ...", n, n)
					}
				}
				o.Name, o.Contexts, o.Repos = a.ws, a.contexts, a.repos
				w, err := m.New(cmd.Context(), o)
				if err != nil {
					return err
				}
				fmt.Printf("workspace %s ready: %s\n", w.Name, m.WSDir(w.Slug))
				for _, p := range w.Ports {
					fmt.Printf("  port %d → localhost:%d\n", p.Sandbox, p.Host)
				}
				fmt.Printf("next: jm run -w %s -- claude\n", w.Name)
				return nil
			}
			if len(a.contexts) != 1 {
				return fmt.Errorf("give -w <workspace> to create a workspace, or one -c <context> to create or update a context")
			}
			if err := allow(cmd, "context"); err != nil {
				return err
			}
			for _, n := range []string{"publish", "agent", "allow-ssh-agent"} {
				if f.Changed(n) {
					return fmt.Errorf("--%s is a workspace option: jm new -w <ws> --%s ...", n, n)
				}
			}
			name := a.contexts[0]
			cur := &jm.Context{Name: name}
			if old, err := m.Home.LoadContext(name); err == nil {
				cur = old
			}
			if f.Changed("docs") {
				abs, err := filepath.Abs(expand(ctx.Docs))
				if err != nil {
					return err
				}
				cur.Docs = abs
			}
			if f.Changed("remote") {
				cur.Remote = ctx.Remote
			}
			if clearLocal {
				cur.Local, cur.LocalRoots = nil, nil
			}
			cur.Local = appendUnique(cur.Local, local...)
			cur.LocalRoots = appendUnique(cur.LocalRoots, localRoots...)
			if f.Changed("default-repo") {
				cur.DefaultRepos = ctx.DefaultRepos
			}
			if f.Changed("policy") {
				cur.Policy = ctx.Policy
			}
			if f.Changed("ssh-key") {
				cur.SSHKey = expand(ctx.SSHKey)
			}
			if f.Changed("notify") {
				cur.Notify = ctx.Notify
			}
			if f.Changed("memory") {
				cur.Memory = o.Memory
			}
			if f.Changed("cpus") {
				cur.CPUs = o.CPUs
			}
			if f.Changed("auto-approve") || f.Changed("auto-approve-read") {
				cur.AutoApprove = nil
				if len(o.AutoApprove) > 0 {
					cur.AutoApprove = append(cur.AutoApprove, jm.RuleSpec{Mode: "write", Repos: o.AutoApprove})
				}
				if len(approveRead) > 0 {
					cur.AutoApprove = append(cur.AutoApprove, jm.RuleSpec{Mode: "read", Repos: approveRead})
				}
			}
			if err := m.Home.SaveContext(cur); err != nil {
				return err
			}
			fmt.Println("saved context", name+":", m.Home.Path("contexts", name+".yaml"))
			return nil
		},
	}
	fl := c.Flags()
	// workspace options
	fl.IntSliceVarP(&o.Ports, "publish", "p", nil, "workspace: sandbox port to publish on a free host port (repeatable)")
	fl.StringVar(&o.Agent, "agent", "claude", "workspace: sbx agent image (claude, codex, shell, ...)")
	fl.BoolVar(&o.AllowSSHAgent, "allow-ssh-agent", false, "workspace: allow sbx to forward your ssh-agent (not recommended)")
	// shared
	fl.StringArrayVar(&o.AutoApprove, "auto-approve", nil, "repos agents may add without asking: owner/repo globs, or folder names for local repos (repeatable)")
	fl.StringVar(&o.Memory, "memory", "", "sandbox memory (default 4g)")
	fl.IntVar(&o.CPUs, "cpus", 0, "sandbox CPUs (default 4)")
	// context options
	fl.StringVar(&ctx.Docs, "docs", "", "context: docs folder, mounted read-only at /ctx/<name> in new workspaces")
	fl.StringVar(&ctx.Remote, "remote", "", "context: github:<owner> or gitlab:<group>[/<sub>] for repo names")
	fl.StringArrayVar(&local, "local", nil, "context: add a local git repo, requested by folder name (repeatable)")
	fl.StringArrayVar(&localRoots, "local-root", nil, "context: add a folder whose git subfolders can be requested (repeatable)")
	fl.BoolVar(&clearLocal, "clear-local", false, "context: remove all local repos and roots first")
	fl.StringArrayVar(&ctx.DefaultRepos, "default-repo", nil, "context: repo added to every new workspace (repeatable)")
	fl.StringArrayVar(&approveRead, "auto-approve-read", nil, "context: repos agents may add read-only without asking (repeatable)")
	fl.StringVar(&ctx.Policy, "policy", "", "context: sbx network policy name (informational)")
	fl.StringVar(&ctx.SSHKey, "ssh-key", "", "context: ssh key for host git on this context's repos")
	fl.StringVar(&ctx.Notify, "notify", "", "context: webhook URL (ntfy, Slack) for repo requests")
	return c
}

// ---------- ls

func (a *app) cmdLs() *cobra.Command {
	var refresh bool
	c := &cobra.Command{
		Use:   "ls [-w <ws> | -c <context> [query]]",
		Short: "List workspaces and contexts, one workspace, or a context's repos",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			switch {
			case a.ws != "":
				if err := allow(cmd, "ws"); err != nil {
					return err
				}
				_, w, err := a.loadWS()
				if err != nil {
					return err
				}
				return a.showWS(cmd, m, w)
			case len(a.contexts) > 0:
				if err := allow(cmd, "context"); err != nil {
					return err
				}
				q := ""
				if len(args) == 1 {
					q = args[0]
				}
				return a.showContexts(cmd, m, q, refresh)
			}
			if err := allow(cmd); err != nil {
				return err
			}
			return a.listAll(cmd, m)
		},
	}
	c.Flags().BoolVar(&refresh, "refresh", false, "reload the repo catalog from GitHub/GitLab")
	return c
}

func (a *app) listAll(cmd *cobra.Command, m *jm.Manager) error {
	cfg, _ := m.Home.Config()
	all, err := m.List()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Println("no workspaces (jm new -w <name>)")
	} else {
		states, err := m.Engine.List(cmd.Context())
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: sbx ls:", firstLine(err))
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "WORKSPACE\tSANDBOX\tCONTEXTS\tREPOS\tSESSIONS\tPORTS\tREQUESTS")
		for _, w := range all {
			m.ImportFileRequests(cmd.Context(), w)
			state := jm.StateMissing
			if s, ok := states[w.Sandbox]; ok {
				state = s
			}
			name := w.Name
			if cfg != nil && cfg.DefaultWS == w.Name {
				name += " *"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", name, state, orDash(strings.Join(w.Contexts, " ")),
				orDash(repoList(w)), sessionList(cmd, m, w, state), orDash(portList(w)), pendingCount(m, w))
		}
		tw.Flush()
	}
	names, err := m.Home.ListContexts()
	if err != nil {
		return err
	}
	fmt.Println()
	if len(names) == 0 {
		fmt.Println("no contexts (jm new -c <name> --remote github:<owner> | --local <path>)")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "CONTEXT\tREMOTE\tLOCAL\tDOCS")
	for _, n := range names {
		c, err := m.Home.LoadContext(n)
		if err != nil {
			continue
		}
		if cfg != nil && cfg.DefaultContext == n {
			n += " *"
		}
		local := "-"
		if k := len(c.LocalRepos()); k == 1 {
			local = "1 repo"
		} else if k > 1 {
			local = fmt.Sprintf("%d repos", k)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", n, orDash(c.Remote), local, orDash(c.Docs))
	}
	return tw.Flush()
}

func (a *app) showWS(cmd *cobra.Command, m *jm.Manager, w *jm.Workspace) error {
	states, _ := m.Engine.List(cmd.Context())
	state := jm.StateMissing
	if s, ok := states[w.Sandbox]; ok {
		state = s
	}
	fmt.Printf("workspace  %s\nfolder     %s\nsandbox    %s (%s)\ncontexts   %s\n", w.Name, m.WSDir(w.Slug), w.Sandbox, state, orDash(strings.Join(w.Contexts, " ")))
	if len(w.Ports) > 0 {
		fmt.Printf("ports      %s\n", portList(w))
	}
	fmt.Println("\nrepos")
	if len(w.Repos) == 0 {
		fmt.Println("  none (jm add -w", w.Name, "-r <repo>)")
	} else if state == jm.StateRunning {
		sts, _ := m.Status(cmd.Context(), w)
		for _, s := range sts {
			fmt.Println("  " + s.Summary())
		}
	} else {
		for _, n := range sortedKeys(w.Repos) {
			e := w.Repos[n]
			fmt.Printf("  %-14s %s (%s)\n", n, e.Source, e.Mode)
		}
	}
	fmt.Println("\nsessions")
	if state != jm.StateRunning {
		fmt.Println("  - (sandbox not running)")
	} else if ss, err := m.Sessions(cmd.Context(), w); err == nil && len(ss) > 0 {
		for _, s := range ss {
			att := ""
			if s.Attached {
				att = ", attached"
			}
			fmt.Printf("  %-14s %d window(s)%s\n", s.Name, s.Windows, att)
		}
	} else {
		fmt.Println("  none (jm run -w", w.Name, "-- claude)")
	}
	m.ImportFileRequests(cmd.Context(), w)
	if pend, _ := m.Requests(w.Slug, jm.ReqPending); len(pend) > 0 {
		fmt.Println("\npending requests (answer in jm mcp)")
		for _, p := range pend {
			fmt.Printf("  %s (%s) — %q\n", p.Repo, p.Mode, p.Reason)
		}
	}
	return nil
}

func (a *app) showContexts(cmd *cobra.Command, m *jm.Manager, q string, refresh bool) error {
	for i, n := range a.contexts {
		c, err := m.Home.LoadContext(n)
		if err != nil {
			return err
		}
		if i > 0 {
			fmt.Println()
		}
		b, _ := yaml.Marshal(c)
		fmt.Printf("context %s\n%s\nrepos\n", n, indent(string(b)))
		for _, r := range jm.SearchCatalog(c.LocalRepos(), q) {
			fmt.Printf("  %-38s %s\n", r.FullName, r.Description)
		}
		if c.Remote != "" {
			repos, err := m.Catalog(cmd.Context(), c, refresh)
			if err != nil {
				fmt.Printf("  (catalog of %s unavailable: %s)\n", c.Remote, firstLine(err))
				continue
			}
			for _, r := range jm.SearchCatalog(repos, q) {
				fmt.Printf("  %-38s %s\n", r.FullName, r.Description)
			}
		}
	}
	return nil
}

// ---------- add / attach / detach

func (a *app) cmdAdd() *cobra.Command {
	var as string
	var readOnly bool
	c := &cobra.Command{
		Use:   "add -w <ws> (-r <repo>... | -c <context>...)",
		Short: "Add repos to a workspace, or attach contexts to it",
		Example: `  jm add -w feature/1 -r api -r ~/code/web -r github:acme/billing
  jm add -w feature/1 -r acme/schemas --ref        # read-only reference in _ref/
  jm add -w feature/1 -r gitlab:other/api --as api-legacy
  jm add -w feature/1 -c org`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws", "repo", "context"); err != nil {
				return err
			}
			if len(a.repos) == 0 && len(a.contexts) == 0 {
				return fmt.Errorf("nothing to add: give -r <repo> or -c <context>")
			}
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			if err := a.attachContexts(m, w); err != nil {
				return err
			}
			if as != "" && len(a.repos) > 1 {
				return fmt.Errorf("--as works with one repo at a time")
			}
			mode := "write"
			if readOnly {
				mode = "read"
			}
			var errs []string
			for _, ref := range a.repos {
				if _, err := m.AddRepo(cmd.Context(), w, ref, jm.AddOpts{As: as, Mode: mode, Refs: jm.CLIRefs}); err != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", ref, err))
				}
			}
			if len(errs) > 0 {
				return fmt.Errorf("%s", strings.Join(errs, "\n"))
			}
			return nil
		},
	}
	c.Flags().StringVar(&as, "as", "", "folder name in the workspace")
	c.Flags().BoolVar(&readOnly, "ref", false, "read-only shallow reference in _ref/ (never pushed)")
	return c
}

func (a *app) attachContexts(m *jm.Manager, w *jm.Workspace) error {
	for _, n := range a.contexts {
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
}

func (a *app) cmdAttach() *cobra.Command {
	var window string
	c := &cobra.Command{
		Use:   "attach -w <ws> [-s <session>] | -w <ws> -c <context>",
		Short: "Attach to a session (detach: Ctrl-b d), or attach a context to a workspace",
		Example: `  jm attach -w feature/1              # session main
  jm attach -w feature/1 -s review --window 2
  jm attach -w feature/1 -c org`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			if len(a.contexts) > 0 {
				if err := allow(cmd, "ws", "context"); err != nil {
					return err
				}
				return a.attachContexts(m, w)
			}
			if err := allow(cmd, "ws", "session"); err != nil {
				return err
			}
			if pend, _ := m.Requests(w.Slug, jm.ReqPending); len(pend) > 0 {
				fmt.Fprintf(os.Stderr, "note: %d pending repo request(s); answer them in `jm mcp`\n", len(pend))
				time.Sleep(time.Second)
			}
			return m.Attach(cmd.Context(), w, a.sessionName(), window)
		},
	}
	c.Flags().StringVar(&window, "window", "", "window number inside the session")
	return c
}

func (a *app) cmdDetach() *cobra.Command {
	return &cobra.Command{
		Use:   "detach -w <ws> -c <context>",
		Short: "Detach contexts from a workspace (its repos stay)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws", "context"); err != nil {
				return err
			}
			if len(a.contexts) == 0 {
				return fmt.Errorf("give -c <context> (to leave a session, press Ctrl-b d)")
			}
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			for _, n := range a.contexts {
				if err := m.DetachContext(w, n); err != nil {
					return err
				}
				fmt.Printf("%s no longer uses context %s\n", w.Name, n)
			}
			return nil
		},
	}
}

// ---------- rm

func (a *app) cmdRm() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:   "rm -w <ws> [-s <session> | -r <repo> | -c <context>] | rm -c <context>",
		Short: "Remove a workspace, or a session, repo or context from it, or a context",
		Example: `  jm rm -w feature/1 -s main      # stop a session
  jm rm -w feature/1 -r web       # remove a repo (refuses unsaved work)
  jm rm -w feature/1 -c org       # detach a context
  jm rm -w feature/1              # remove the workspace (refuses unsaved work)
  jm rm -c org                    # delete a context`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			f := cmd.Flags()
			hasParts := f.Changed("session") || f.Changed("repo")
			m, err := a.manager()
			if err != nil {
				return err
			}
			// rm -c without -w deletes contexts (never the default workspace's).
			if !f.Changed("ws") && !hasParts {
				if len(a.contexts) == 0 {
					return fmt.Errorf("nothing to remove: give -w <ws> and/or -s, -r, -c")
				}
				for _, n := range a.contexts {
					if err := m.RemoveContext(n); err != nil {
						return err
					}
					fmt.Println("deleted context", n)
				}
				return nil
			}
			_, w, err := a.loadWS()
			if err != nil {
				return err
			}
			// A whole workspace is removed only when named explicitly with -w.
			if !hasParts && len(a.contexts) == 0 {
				if err := m.Remove(cmd.Context(), w.Name, force); err != nil {
					return err
				}
				if cfg, err := m.Home.Config(); err == nil && cfg.DefaultWS == w.Name {
					cfg.DefaultWS = ""
					_ = m.Home.SaveConfig(cfg)
				}
				fmt.Println("removed workspace", w.Name)
				return nil
			}
			if f.Changed("session") {
				if err := m.Terminate(cmd.Context(), w, a.session); err != nil {
					return err
				}
				fmt.Println("stopped session", a.session)
			}
			for _, r := range a.repos {
				if err := m.RemoveRepo(cmd.Context(), w, r, force); err != nil {
					return err
				}
				fmt.Println("removed repo", r)
			}
			for _, n := range a.contexts {
				if err := m.DetachContext(w, n); err != nil {
					return err
				}
				fmt.Printf("%s no longer uses context %s\n", w.Name, n)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "remove even with uncommitted or unpushed changes")
	return c
}

// ---------- run

func (a *app) cmdRun() *cobra.Command {
	var o jm.RunOpts
	c := &cobra.Command{
		Use:   "run -w <ws> [-s <session>] -- <cmd...>",
		Short: "Start a process as a new window of a session (default main) and attach",
		Example: `  jm run -w feature/1 -- claude
  jm run -w feature/1 -s review -- claude --resume
  jm run -w feature/1 -s bg -d -- claude -p "write tests"
  jm run -w feature/1 -s sh --dir api -- bash`,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 0 || len(args) == 0 {
				return fmt.Errorf("usage: jm run -w <ws> [-s <session>] -- <cmd...>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws", "session"); err != nil {
				return err
			}
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			return m.Run(cmd.Context(), w, a.sessionName(), args, o)
		},
	}
	c.Flags().BoolVarP(&o.Detach, "detach", "d", false, "start without attaching")
	c.Flags().StringVar(&o.Dir, "dir", "", "start in this folder of the workspace (e.g. a repo)")
	return c
}

// ---------- status / diff / push / sync

func (a *app) cmdStatus() *cobra.Command {
	return &cobra.Command{
		Use:   "status -w <ws>",
		Short: "Every repo: branch, new commits, uncommitted files, push state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws"); err != nil {
				return err
			}
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			sts, err := m.Status(cmd.Context(), w)
			if err != nil {
				return err
			}
			if len(sts) == 0 {
				fmt.Println("no repos (jm add -w", w.Name, "-r <repo>)")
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
		Use:   "diff -w <ws>",
		Short: "Combined diff of all repos since the branch started (including new files)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws"); err != nil {
				return err
			}
			m, w, err := a.loadWS()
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
		Use:   "push -w <ws> [-r <repo>...]",
		Short: "Push branch <ws> of every repo back to its source (all or nothing)",
		Example: `  jm push -w feature/1
  jm push -w feature/1 --pr
  jm push -w feature/1 -r api --upstream`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws", "repo"); err != nil {
				return err
			}
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			o.Only = a.repos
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
	return c
}

func (a *app) cmdSync() *cobra.Command {
	return &cobra.Command{
		Use:   "sync -w <ws> [-r <repo>...]",
		Short: "Fetch the latest upstream into origin/* of workspace repos",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws", "repo"); err != nil {
				return err
			}
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			names := a.repos
			if len(names) == 0 {
				for _, n := range sortedKeys(w.Repos) {
					if w.Repos[n].Mode == "write" {
						names = append(names, n)
					}
				}
			}
			for _, n := range names {
				if err := m.SyncRepo(cmd.Context(), w, n); err != nil {
					return fmt.Errorf("%s: %w", n, err)
				}
				fmt.Println("synced", n)
			}
			return nil
		},
	}
}

// ---------- use

func (a *app) cmdUse() *cobra.Command {
	var clear bool
	c := &cobra.Command{
		Use:   "use [-w <ws>] [-c <context>] [--clear]",
		Short: "Set the default workspace and/or context, or show them",
		Example: `  jm use -w feature/1        # then: jm run -- claude, jm status, ...
  jm use -c org              # new workspaces get context org
  jm use --clear             # forget both`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd, "ws", "context"); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			cfg, err := m.Home.Config()
			if err != nil {
				return err
			}
			if clear {
				cfg.DefaultWS, cfg.DefaultContext = "", ""
			}
			if a.ws != "" {
				if _, err := m.Load(a.ws); err != nil {
					return err
				}
				cfg.DefaultWS = a.ws
			}
			if len(a.contexts) > 1 {
				return fmt.Errorf("one default context at a time")
			}
			if len(a.contexts) == 1 {
				if _, err := m.Home.LoadContext(a.contexts[0]); err != nil {
					return err
				}
				cfg.DefaultContext = a.contexts[0]
			}
			if err := m.Home.SaveConfig(cfg); err != nil {
				return err
			}
			fmt.Printf("workspace: %s\ncontext:   %s\n", orDash(cfg.DefaultWS), orDash(cfg.DefaultContext))
			return nil
		},
	}
	c.Flags().BoolVar(&clear, "clear", false, "clear the defaults")
	return c
}

// ---------- init

func (a *app) cmdInit() *cobra.Command {
	return &cobra.Command{
		Use:   "init [dir]",
		Short: "Create a .jalalarm home in a project folder",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := allow(cmd); err != nil {
				return err
			}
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

// ---------- helpers

func repoList(w *jm.Workspace) string {
	var repos []string
	for _, n := range sortedKeys(w.Repos) {
		if w.Repos[n].Mode == "read" {
			n += "(ro)"
		}
		repos = append(repos, n)
	}
	return strings.Join(repos, " ")
}

func portList(w *jm.Workspace) string {
	var ports []string
	for _, p := range w.Ports {
		ports = append(ports, fmt.Sprintf("%d→%d", p.Sandbox, p.Host))
	}
	return strings.Join(ports, " ")
}

func sessionList(cmd *cobra.Command, m *jm.Manager, w *jm.Workspace, state string) string {
	if state != jm.StateRunning {
		return "-"
	}
	ss, err := m.Sessions(cmd.Context(), w)
	if err != nil || len(ss) == 0 {
		return "-"
	}
	var parts []string
	for _, s := range ss {
		parts = append(parts, fmt.Sprintf("%s(%d)", s.Name, s.Windows))
	}
	return strings.Join(parts, " ")
}

func pendingCount(m *jm.Manager, w *jm.Workspace) string {
	pend, _ := m.Requests(w.Slug, jm.ReqPending)
	if len(pend) == 0 {
		return "-"
	}
	return fmt.Sprintf("%d pending", len(pend))
}

func indent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "  " + l
	}
	return strings.Join(lines, "\n")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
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

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return h + p[1:]
		}
	}
	return p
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
