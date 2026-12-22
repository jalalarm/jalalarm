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
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"
)

// Type aliases, as in kubectl: each type accepts its singular, plural and short form.
var (
	wsAliases      = []string{"workspace", "workspaces"}
	ctxAliases     = []string{"context", "contexts"}
	sessionAliases = []string{"sessions", "s"}
	repoAliases    = []string{"repos", "r"}
)

func group(use, short string, subs ...*cobra.Command) *cobra.Command {
	c := &cobra.Command{Use: use + " <type>", Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() }}
	c.AddCommand(subs...)
	return c
}

// ---------- create / set

func (a *app) cmdCreate() *cobra.Command {
	return group("create", "Create a workspace or a context", a.createWS(), a.createCtx())
}

func (a *app) cmdSet() *cobra.Command {
	return group("set", "Change a context's settings", a.setCtx())
}

func (a *app) createWS() *cobra.Command {
	var o jm.NewOpts
	c := &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Create a workspace: a sandbox plus branch <name> in each repo",
		Example: `  jm create ws feature/1
  jm create ws feature/1 -c org -r api -r ~/code/web -r gitlab:acme/platform/infra
  jm create ws feature/1 -c org --auto-approve 'acme/lib-*' -p 3000`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			o.Name = args[0]
			w, err := m.New(cmd.Context(), o)
			if err != nil {
				return err
			}
			fmt.Printf("workspace %s ready: %s\n", w.Name, m.WSDir(w.Slug))
			for _, p := range w.Ports {
				fmt.Printf("  port %d → localhost:%d\n", p.Sandbox, p.Host)
			}
			fmt.Printf("next: jm run main -w %s -- claude\n", w.Name)
			return nil
		},
	}
	fl := c.Flags()
	fl.StringArrayVarP(&o.Contexts, "context", "c", nil, "context to link (repeatable)")
	fl.StringArrayVarP(&o.Repos, "repo", "r", nil, "repo: name, path, URL, github:o/r, gitlab:g/r (repeatable)")
	fl.IntSliceVarP(&o.Ports, "publish", "p", nil, "sandbox port to publish on a free host port (repeatable)")
	fl.StringArrayVar(&o.AutoApprove, "auto-approve", nil, "repos agents may add without asking: owner/repo globs, or folder names for local repos (repeatable)")
	fl.StringVar(&o.Memory, "memory", "", "sandbox memory (default 4g)")
	fl.IntVar(&o.CPUs, "cpus", 0, "sandbox CPUs (default 4)")
	fl.StringVar(&o.Agent, "agent", "claude", "sbx agent image (claude, codex, shell, ...)")
	fl.BoolVar(&o.AllowSSHAgent, "allow-ssh-agent", false, "allow sbx to forward your ssh-agent (not recommended)")
	return c
}

// ctxFlags are the settings of a context, shared by create ctx and set ctx.
type ctxFlags struct {
	docs, remote, policy, sshKey, notify, memory string
	local, localRoots, defaultRepos, approve     []string
	approveRead                                  []string
	clearLocal                                   bool
	cpus                                         int
}

func (cf *ctxFlags) bind(fl *pflag.FlagSet) {
	fl.StringVar(&cf.remote, "remote", "", "github:<owner> or gitlab:<group>[/<sub>]: where repo names are looked up")
	fl.StringArrayVar(&cf.local, "local", nil, "add a local git repo, requested by folder name (repeatable)")
	fl.StringArrayVar(&cf.localRoots, "local-root", nil, "add a folder whose git subfolders can be requested by name (repeatable)")
	fl.BoolVar(&cf.clearLocal, "clear-local", false, "remove all local repos and roots first")
	fl.StringVar(&cf.docs, "docs", "", "docs folder, mounted read-only at /ctx/<name> in new workspaces")
	fl.StringArrayVar(&cf.approve, "auto-approve", nil, "repos agents may add without asking: owner/repo globs or local folder names (repeatable; replaces the list)")
	fl.StringArrayVar(&cf.approveRead, "auto-approve-read", nil, "repos agents may add read-only without asking (repeatable; replaces the list)")
	fl.StringArrayVar(&cf.defaultRepos, "default-repo", nil, "repo added to every new workspace that links this context (repeatable)")
	fl.StringVar(&cf.sshKey, "ssh-key", "", "ssh key for host git on this context's repos")
	fl.StringVar(&cf.notify, "notify", "", "webhook URL (ntfy, Slack) for repo requests")
	fl.StringVar(&cf.policy, "policy", "", "sbx network policy name (informational)")
	fl.StringVar(&cf.memory, "memory", "", "sandbox memory for new workspaces")
	fl.IntVar(&cf.cpus, "cpus", 0, "sandbox CPUs for new workspaces")
}

// apply writes the flags that were given onto c; the others stay as they are.
func (cf *ctxFlags) apply(c *jm.Context, f *pflag.FlagSet) error {
	if f.Changed("docs") {
		abs, err := filepath.Abs(expand(cf.docs))
		if err != nil {
			return err
		}
		c.Docs = abs
	}
	if f.Changed("remote") {
		c.Remote = cf.remote
	}
	if cf.clearLocal {
		c.Local, c.LocalRoots = nil, nil
	}
	c.Local = appendUnique(c.Local, cf.local...)
	c.LocalRoots = appendUnique(c.LocalRoots, cf.localRoots...)
	if f.Changed("default-repo") {
		c.DefaultRepos = cf.defaultRepos
	}
	if f.Changed("policy") {
		c.Policy = cf.policy
	}
	if f.Changed("ssh-key") {
		c.SSHKey = expand(cf.sshKey)
	}
	if f.Changed("notify") {
		c.Notify = cf.notify
	}
	if f.Changed("memory") {
		c.Memory = cf.memory
	}
	if f.Changed("cpus") {
		c.CPUs = cf.cpus
	}
	if f.Changed("auto-approve") || f.Changed("auto-approve-read") {
		var rules []jm.RuleSpec
		keep := func(mode string) {
			for _, r := range c.AutoApprove {
				if r.Mode == mode {
					rules = append(rules, r)
				}
			}
		}
		if f.Changed("auto-approve") {
			if len(cf.approve) > 0 {
				rules = append(rules, jm.RuleSpec{Mode: "write", Repos: cf.approve})
			}
		} else {
			keep("write")
		}
		if f.Changed("auto-approve-read") {
			if len(cf.approveRead) > 0 {
				rules = append(rules, jm.RuleSpec{Mode: "read", Repos: cf.approveRead})
			}
		} else {
			keep("read")
		}
		c.AutoApprove = rules
	}
	return nil
}

func (a *app) createCtx() *cobra.Command {
	var cf ctxFlags
	c := &cobra.Command{
		Use:     "ctx <name>",
		Aliases: ctxAliases,
		Short:   "Create a context: where repos come from, docs, auto-approve rules",
		Example: `  jm create ctx org --remote github:acme
  jm create ctx org --remote github:acme --local ~/code/api --local-root ~/work
  jm create ctx org --docs ~/acme-docs --auto-approve 'acme/lib-*' --auto-approve-read 'acme/*'`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if _, err := m.Home.LoadContext(args[0]); err == nil {
				return fmt.Errorf("context %s exists; change it with jm set ctx %s ...", args[0], args[0])
			}
			ctx := &jm.Context{Name: args[0]}
			if err := cf.apply(ctx, cmd.Flags()); err != nil {
				return err
			}
			if err := m.Home.SaveContext(ctx); err != nil {
				return err
			}
			fmt.Printf("created context %s; use it with jm create ws <name> -c %s, or jm link ctx %s -w <ws>\n", ctx.Name, ctx.Name, ctx.Name)
			return nil
		},
	}
	cf.bind(c.Flags())
	return c
}

func (a *app) setCtx() *cobra.Command {
	var cf ctxFlags
	c := &cobra.Command{
		Use:     "ctx <name>",
		Aliases: ctxAliases,
		Short:   "Change a context: only the flags given change (--local adds to the list)",
		Example: `  jm set ctx org --local ~/code/web
  jm set ctx org --docs ~/acme-docs --notify https://ntfy.sh/my-topic
  jm set ctx org --clear-local --local-root ~/code`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			if cmd.Flags().NFlag() == 0 {
				return fmt.Errorf("nothing to change: give flags, e.g. --remote or --local (see jm set ctx --help)")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			ctx, err := m.Home.LoadContext(args[0])
			if err != nil {
				return err
			}
			if err := cf.apply(ctx, cmd.Flags()); err != nil {
				return err
			}
			if err := m.Home.SaveContext(ctx); err != nil {
				return err
			}
			fmt.Println("updated context", ctx.Name)
			return nil
		},
	}
	cf.bind(c.Flags())
	return c
}

// ---------- get

func (a *app) cmdGet() *cobra.Command {
	return group("get", "List or show workspaces, contexts, sessions, repos",
		a.getWS(), a.getCtx(), a.getSessions(), a.getRepos())
}

func (a *app) getWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws [name]",
		Aliases: wsAliases,
		Short:   "List workspaces, or show one: repos, sessions, pending requests",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				w, err := m.Load(args[0])
				if err != nil {
					return err
				}
				return showWS(cmd, m, w)
			}
			return listWS(cmd, m)
		},
	}
}

func listWS(cmd *cobra.Command, m *jm.Manager) error {
	all, err := m.List()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Println("no workspaces (jm create ws <name>)")
		return nil
	}
	states, err := m.Engine.List(cmd.Context())
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: sbx ls:", firstLine(err))
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKSPACE\tSANDBOX\tCONTEXTS\tREPOS\tSESSIONS\tPORTS\tREQUESTS")
	for _, w := range all {
		m.ImportFileRequests(cmd.Context(), w)
		state := sandboxState(states, w)
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", w.Name, state, orDash(strings.Join(w.Contexts, " ")),
			orDash(repoList(w)), sessionList(cmd, m, w, state), orDash(portList(w)), pendingCount(m, w))
	}
	return tw.Flush()
}

func showWS(cmd *cobra.Command, m *jm.Manager, w *jm.Workspace) error {
	states, _ := m.Engine.List(cmd.Context())
	state := sandboxState(states, w)
	fmt.Printf("workspace  %s\nfolder     %s\nsandbox    %s (%s)\ncontexts   %s\n", w.Name, m.WSDir(w.Slug), w.Sandbox, state, orDash(strings.Join(w.Contexts, " ")))
	if len(w.Ports) > 0 {
		fmt.Printf("ports      %s\n", portList(w))
	}
	fmt.Println("\nrepos")
	printRepos(cmd, m, w, state, "  ")
	fmt.Println("\nsessions")
	printSessions(cmd, m, w, state, "  ")
	m.ImportFileRequests(cmd.Context(), w)
	if pend, _ := m.Requests(w.Slug, jm.ReqPending); len(pend) > 0 {
		fmt.Println("\npending requests (answer them in jm mcp)")
		for _, p := range pend {
			fmt.Printf("  %s (%s): %q\n", p.Repo, p.Mode, p.Reason)
		}
	}
	return nil
}

func printRepos(cmd *cobra.Command, m *jm.Manager, w *jm.Workspace, state, pre string) {
	if len(w.Repos) == 0 {
		fmt.Printf("%snone (jm add repo <repo> -w %s)\n", pre, w.Name)
		return
	}
	if state == jm.StateRunning {
		if sts, err := m.Status(cmd.Context(), w); err == nil {
			for _, s := range sts {
				fmt.Println(pre + s.Summary())
			}
			return
		}
	}
	for _, n := range sortedKeys(w.Repos) {
		e := w.Repos[n]
		fmt.Printf("%s%-14s %s (%s)\n", pre, n, e.Source, e.Mode)
	}
	if state != jm.StateRunning {
		fmt.Printf("%s(sandbox %s: git status shows once a session runs)\n", pre, state)
	}
}

func printSessions(cmd *cobra.Command, m *jm.Manager, w *jm.Workspace, state, pre string) {
	if state != jm.StateRunning {
		fmt.Printf("%snone (sandbox %s)\n", pre, state)
		return
	}
	ss, err := m.Sessions(cmd.Context(), w)
	if err != nil || len(ss) == 0 {
		fmt.Printf("%snone (jm run main -w %s -- claude)\n", pre, w.Name)
		return
	}
	for _, s := range ss {
		att := ""
		if s.Attached {
			att = ", attached"
		}
		fmt.Printf("%s%-14s %d window(s)%s\n", pre, s.Name, s.Windows, att)
	}
}

func (a *app) getCtx() *cobra.Command {
	var query string
	var refresh bool
	c := &cobra.Command{
		Use:     "ctx [name]",
		Aliases: ctxAliases,
		Short:   "List contexts, or show one with the repos it offers",
		Example: `  jm get ctx
  jm get ctx org
  jm get ctx org --query billing`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				return showCtx(cmd, m, args[0], query, refresh)
			}
			names, err := m.Home.ListContexts()
			if err != nil {
				return err
			}
			if len(names) == 0 {
				fmt.Println("no contexts (jm create ctx <name> --remote github:<owner> | --local <path>)")
				return nil
			}
			used := map[string][]string{}
			if all, err := m.List(); err == nil {
				for _, w := range all {
					for _, n := range w.Contexts {
						used[n] = append(used[n], w.Name)
					}
				}
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "CONTEXT\tREMOTE\tLOCAL\tDOCS\tWORKSPACES")
			for _, n := range names {
				c, err := m.Home.LoadContext(n)
				if err != nil {
					continue
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", n, orDash(c.Remote), countRepos(len(c.LocalRepos())), orDash(c.Docs), orDash(strings.Join(used[n], " ")))
			}
			return tw.Flush()
		},
	}
	c.Flags().StringVarP(&query, "query", "q", "", "only repos whose name or description contains this")
	c.Flags().BoolVar(&refresh, "refresh", false, "reload the repo list from GitHub/GitLab")
	return c
}

func showCtx(cmd *cobra.Command, m *jm.Manager, name, q string, refresh bool) error {
	c, err := m.Home.LoadContext(name)
	if err != nil {
		return err
	}
	b, _ := yaml.Marshal(c)
	fmt.Printf("context %s\n%s\n\nrepos\n", name, indent(string(b)))
	n := 0
	for _, r := range jm.SearchCatalog(c.LocalRepos(), q) {
		fmt.Printf("  %-38s %s\n", r.FullName, r.Description)
		n++
	}
	if c.Remote != "" {
		repos, err := m.Catalog(cmd.Context(), c, refresh)
		if err != nil {
			fmt.Printf("  (repo list of %s unavailable: %s)\n", c.Remote, firstLine(err))
			return nil
		}
		for _, r := range jm.SearchCatalog(repos, q) {
			fmt.Printf("  %-38s %s\n", r.FullName, r.Description)
			n++
		}
	}
	if n == 0 {
		fmt.Println("  none")
	}
	return nil
}

func (a *app) getSessions() *cobra.Command {
	return &cobra.Command{
		Use:     "session -w <ws>",
		Aliases: sessionAliases,
		Short:   "List the sessions of a workspace",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			states, _ := m.Engine.List(cmd.Context())
			printSessions(cmd, m, w, sandboxState(states, w), "")
			return nil
		},
	}
}

func (a *app) getRepos() *cobra.Command {
	return &cobra.Command{
		Use:     "repo -w <ws>",
		Aliases: repoAliases,
		Short:   "List the repos of a workspace with branch, commits, uncommitted files, push state",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			states, _ := m.Engine.List(cmd.Context())
			printRepos(cmd, m, w, sandboxState(states, w), "")
			return nil
		},
	}
}

// ---------- delete

func (a *app) cmdDelete() *cobra.Command {
	return group("delete", "Delete a workspace, context, session or repo",
		a.deleteWS(), a.deleteCtx(), a.deleteSession(), a.deleteRepo())
}

func (a *app) deleteWS() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Delete a workspace: sandbox, folder, requests (refuses unsaved work)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.Remove(cmd.Context(), args[0], force); err != nil {
				return err
			}
			fmt.Println("deleted workspace", args[0])
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "delete even with uncommitted or unpushed changes")
	return c
}

func (a *app) deleteCtx() *cobra.Command {
	return &cobra.Command{
		Use:     "ctx <name>...",
		Aliases: ctxAliases,
		Short:   "Delete contexts (refused while a workspace links them)",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			for _, n := range args {
				if err := m.RemoveContext(n); err != nil {
					return err
				}
				fmt.Println("deleted context", n)
			}
			return nil
		},
	}
}

func (a *app) deleteSession() *cobra.Command {
	return &cobra.Command{
		Use:     "session <name>... -w <ws>",
		Aliases: sessionAliases,
		Short:   "Stop sessions and every process in them",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			for _, s := range args {
				if err := m.Terminate(cmd.Context(), w, s); err != nil {
					return err
				}
				fmt.Println("stopped session", s)
			}
			return nil
		},
	}
}

func (a *app) deleteRepo() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:     "repo <name>... -w <ws>",
		Aliases: repoAliases,
		Short:   "Remove repos from a workspace (refuses unsaved work)",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			for _, r := range args {
				if err := m.RemoveRepo(cmd.Context(), w, r, force); err != nil {
					return err
				}
				fmt.Println("removed repo", r)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "remove even with uncommitted or unpushed changes")
	return c
}

// ---------- add / link / unlink

func (a *app) cmdAdd() *cobra.Command {
	var as string
	var readOnly bool
	add := &cobra.Command{
		Use:     "repo <repo>... -w <ws>",
		Aliases: repoAliases,
		Short:   "Clone repos into a workspace on branch <ws>",
		Example: `  jm add repo api -w feature/1                  # name, via the linked contexts
  jm add repo ~/code/web github:acme/billing -w feature/1
  jm add repo acme/schemas --ref -w feature/1      # read-only reference in _ref/
  jm add repo gitlab:other/api --as api-legacy -w feature/1`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			if as != "" && len(args) > 1 {
				return fmt.Errorf("--as works with one repo at a time")
			}
			mode := "write"
			if readOnly {
				mode = "read"
			}
			var errs []string
			for _, ref := range args {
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
	add.Flags().StringVar(&as, "as", "", "folder name in the workspace")
	add.Flags().BoolVar(&readOnly, "ref", false, "read-only shallow reference in _ref/ (never pushed)")
	return group("add", "Add repos to a workspace", add)
}

func (a *app) cmdLink() *cobra.Command {
	link := &cobra.Command{
		Use:     "ctx <name>... -w <ws>",
		Aliases: ctxAliases,
		Short:   "Link contexts to a workspace: their repos and auto-approve rules apply at once",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			for _, n := range args {
				docs, err := m.AttachContext(w, n)
				if err != nil {
					return err
				}
				fmt.Printf("linked context %s to %s\n", n, w.Name)
				if docs {
					fmt.Fprintf(os.Stderr, "note: docs of %s are not mounted: sbx fixes mounts when the sandbox is created (new workspaces get them)\n", n)
				}
			}
			return nil
		},
	}
	return group("link", "Link a context to a workspace", link)
}

func (a *app) cmdUnlink() *cobra.Command {
	unlink := &cobra.Command{
		Use:     "ctx <name>... -w <ws>",
		Aliases: ctxAliases,
		Short:   "Unlink contexts from a workspace (repos already added stay)",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			for _, n := range args {
				if err := m.DetachContext(w, n); err != nil {
					return err
				}
				fmt.Printf("unlinked context %s from %s\n", n, w.Name)
			}
			return nil
		},
	}
	return group("unlink", "Unlink a context from a workspace", unlink)
}

// ---------- run / attach

func (a *app) cmdRun() *cobra.Command {
	var o jm.RunOpts
	c := &cobra.Command{
		Use:   "run <session> -w <ws> -- <cmd...>",
		Short: "Start a process as a new window of a session, then attach",
		Long: `Start a process as a new window of a session, then attach (leave with Ctrl-b d).
The session is created if it does not exist; running again adds another window.`,
		Example: `  jm run main -w feature/1 -- claude
  jm run review -w feature/1 -- claude --resume
  jm run bg -w feature/1 -d -- claude -p "write tests"
  jm run sh -w feature/1 --dir api -- bash`,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 1 || len(args) < 2 {
				return fmt.Errorf("usage: jm run <session> -w <ws> -- <cmd...>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			return m.Run(cmd.Context(), w, args[0], args[1:], o)
		},
	}
	c.Flags().BoolVarP(&o.Detach, "detach", "d", false, "start without attaching")
	c.Flags().StringVar(&o.Dir, "dir", "", "start in this folder of the workspace (e.g. a repo)")
	return c
}

func (a *app) cmdAttach() *cobra.Command {
	var window string
	c := &cobra.Command{
		Use:   "attach <session> -w <ws>",
		Short: "Attach to a session (leave with Ctrl-b d)",
		Example: `  jm attach main -w feature/1
  jm attach main -w feature/1 --window 2`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			if pend, _ := m.Requests(w.Slug, jm.ReqPending); len(pend) > 0 {
				fmt.Fprintf(os.Stderr, "note: %d pending repo request(s); answer them in jm mcp\n", len(pend))
				time.Sleep(time.Second)
			}
			return m.Attach(cmd.Context(), w, args[0], window)
		},
	}
	c.Flags().StringVar(&window, "window", "", "window number inside the session")
	return c
}

// ---------- diff / push / sync

func (a *app) cmdDiff() *cobra.Command {
	return &cobra.Command{
		Use:   "diff -w <ws>",
		Short: "Combined diff of all repos since the branch started (including new files)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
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
		Use:   "push -w <ws> [repo...]",
		Short: "Push branch <ws> of every repo back to its source (all or nothing)",
		Example: `  jm push -w feature/1
  jm push -w feature/1 --pr
  jm push -w feature/1 api --upstream`,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			o.Only = args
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
		Use:   "sync -w <ws> [repo...]",
		Short: "Fetch the latest upstream into origin/* of the workspace's repos",
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			names := args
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

// ---------- init

func (a *app) cmdInit() *cobra.Command {
	return &cobra.Command{
		Use:   "init [dir]",
		Short: "Create a .jalalarm home in a project folder",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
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

func sandboxState(states map[string]string, w *jm.Workspace) string {
	if s, ok := states[w.Sandbox]; ok {
		return s
	}
	return jm.StateMissing
}

func countRepos(n int) string {
	switch n {
	case 0:
		return "-"
	case 1:
		return "1 repo"
	}
	return fmt.Sprintf("%d repos", n)
}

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
