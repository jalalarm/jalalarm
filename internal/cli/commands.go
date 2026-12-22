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

// ---------- get (always a table)

func (a *app) cmdGet() *cobra.Command {
	return group("get", "List workspaces, contexts, sessions or repos as a table",
		a.getWS(), a.getCtx(), a.getSessions(), a.getRepos())
}

func newTable() *tabwriter.Writer { return tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0) }

func row(tw *tabwriter.Writer, cells ...string) {
	for i, c := range cells {
		cells[i] = orDash(c)
	}
	fmt.Fprintln(tw, strings.Join(cells, "\t"))
}

// scopeWS returns the workspaces a get works on: the one named by -w, or all.
func (a *app) scopeWS(m *jm.Manager) ([]*jm.Workspace, error) {
	if a.ws != "" {
		w, err := m.Load(a.ws)
		if err != nil {
			return nil, err
		}
		return []*jm.Workspace{w}, nil
	}
	return m.List()
}

func (a *app) getWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws [name]",
		Aliases: wsAliases,
		Short:   "List workspaces (details: jm describe ws <name>)",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			var all []*jm.Workspace
			if len(args) == 1 {
				w, err := m.Load(args[0])
				if err != nil {
					return err
				}
				all = []*jm.Workspace{w}
			} else if all, err = m.List(); err != nil {
				return err
			}
			if len(all) == 0 {
				fmt.Println("no workspaces (jm create ws <name>)")
				return nil
			}
			states := sandboxStates(cmd, m)
			tw := newTable()
			row(tw, "WORKSPACE", "SANDBOX", "CONTEXTS", "REPOS", "SESSIONS", "PORTS", "REQUESTS")
			for _, w := range all {
				m.ImportFileRequests(cmd.Context(), w)
				state := sandboxState(states, w)
				row(tw, w.Name, state, strings.Join(w.Contexts, " "), repoList(w),
					sessionList(cmd, m, w, state), portList(w), pendingCount(m, w))
			}
			return tw.Flush()
		},
	}
}

func (a *app) getCtx() *cobra.Command {
	return &cobra.Command{
		Use:     "ctx [name]",
		Aliases: ctxAliases,
		Short:   "List contexts, one row per remote, local repo, folder, rule and linked workspace",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			names := args
			if len(names) == 0 {
				if names, err = m.Home.ListContexts(); err != nil {
					return err
				}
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
			var ctxs []*jm.Context
			for _, n := range names {
				c, err := m.Home.LoadContext(n)
				if err != nil {
					return err
				}
				ctxs = append(ctxs, c)
			}
			tw := newTable()
			row(tw, "CONTEXT", "TYPE", "ADDRESS")
			for _, c := range ctxs {
				items := contextItems(c, used[c.Name])
				if len(items) == 0 {
					row(tw, c.Name, "", "")
				}
				for _, it := range items {
					row(tw, c.Name, it[0], it[1])
				}
			}
			return tw.Flush()
		},
	}
}

func (a *app) getSessions() *cobra.Command {
	return &cobra.Command{
		Use:     "session [-w <ws>]",
		Aliases: sessionAliases,
		Short:   "List sessions of one workspace, or of all",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			all, err := a.scopeWS(m)
			if err != nil {
				return err
			}
			states := sandboxStates(cmd, m)
			tw := newTable()
			row(tw, "WORKSPACE", "SESSION", "STATUS", "WINDOWS", "ATTACHED")
			n := 0
			for _, w := range all {
				ss, err := m.Sessions(cmd.Context(), w, sandboxState(states, w) == jm.StateRunning)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: %s: %s\n", w.Name, firstLine(err))
					continue
				}
				for _, s := range ss {
					att := "no"
					if s.Attached {
						att = "yes"
					}
					row(tw, w.Name, s.Name, s.Status(), fmt.Sprint(s.Windows), att)
					n++
				}
			}
			if n == 0 {
				fmt.Println("no sessions (jm run <session> -w <ws> -- claude)")
				return nil
			}
			return tw.Flush()
		},
	}
}

func (a *app) getRepos() *cobra.Command {
	return &cobra.Command{
		Use:     "repo [-w <ws>]",
		Aliases: repoAliases,
		Short:   "List repos of one workspace, or of all, with git status",
		Long: `List repos of one workspace, or of all, with git status.
Git columns need the sandbox running; for a stopped one they show -.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			all, err := a.scopeWS(m)
			if err != nil {
				return err
			}
			states := sandboxStates(cmd, m)
			tw := newTable()
			row(tw, "WORKSPACE", "REPO", "MODE", "BRANCH", "COMMITS", "UNCOMMITTED", "PUSHED", "SOURCE")
			var errs []string
			n := 0
			for _, w := range all {
				byName := map[string]jm.RepoStatus{}
				if sandboxState(states, w) == jm.StateRunning {
					sts, _ := m.Status(cmd.Context(), w)
					for _, st := range sts {
						byName[st.Repo.Name] = st
					}
				}
				for _, name := range sortedKeys(w.Repos) {
					e := w.Repos[name]
					branch, commits, dirty, pushed := "", "", "", ""
					if st, ok := byName[name]; ok && e.Mode == "write" {
						if st.Err != nil {
							branch = "error"
							errs = append(errs, fmt.Sprintf("%s/%s: %v", w.Name, name, st.Err))
						} else {
							branch = st.Branch
							commits = fmt.Sprintf("+%d", st.Ahead)
							dirty = fmt.Sprint(st.Dirty)
							switch {
							case st.Ahead == 0:
							case st.Unpushed:
								pushed = "no"
							default:
								pushed = "yes"
							}
						}
					}
					row(tw, w.Name, name, e.Mode, branch, commits, dirty, pushed, e.Source.String())
					n++
				}
			}
			if n == 0 {
				fmt.Println("no repos (jm add repo <repo> -w <ws>)")
				return nil
			}
			tw.Flush()
			for _, e := range errs {
				fmt.Fprintln(os.Stderr, "error:", e)
			}
			return nil
		},
	}
}

// ---------- describe (details of one object)

func (a *app) cmdDescribe() *cobra.Command {
	return group("describe", "Show everything about one workspace or context",
		a.describeWS(), a.describeCtx())
}

func (a *app) describeWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Show a workspace: folder, sandbox, contexts, repos, sessions, pending requests",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			w, err := m.Load(args[0])
			if err != nil {
				return err
			}
			state := sandboxState(sandboxStates(cmd, m), w)
			fmt.Printf("workspace  %s\nfolder     %s\nsandbox    %s (%s)\ncontexts   %s\nports      %s\n",
				w.Name, m.WSDir(w.Slug), w.Sandbox, state, orDash(strings.Join(w.Contexts, " ")), orDash(portList(w)))
			fmt.Printf("repos      %s\nsessions   %s\n", orDash(repoList(w)), sessionList(cmd, m, w, state))
			m.ImportFileRequests(cmd.Context(), w)
			if pend, _ := m.Requests(w.Slug, jm.ReqPending); len(pend) > 0 {
				fmt.Println("\npending requests (answer them in jm mcp)")
				tw := newTable()
				row(tw, "REPO", "MODE", "REASON")
				for _, p := range pend {
					row(tw, p.Repo, p.Mode, p.Reason)
				}
				tw.Flush()
			}
			fmt.Printf("\nrepo status: jm get repo -w %s\n", w.Name)
			return nil
		},
	}
}

func (a *app) describeCtx() *cobra.Command {
	var refresh bool
	c := &cobra.Command{
		Use:     "ctx <name>",
		Aliases: ctxAliases,
		Short:   "Show a context: settings and every repo it offers",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			c, err := m.Home.LoadContext(args[0])
			if err != nil {
				return err
			}
			b, _ := yaml.Marshal(c)
			fmt.Printf("context %s\n%s\n\nrepos it offers\n", c.Name, indent(string(b)))
			tw := newTable()
			row(tw, "REPO", "SOURCE")
			n := 0
			for _, r := range c.LocalRepos() {
				row(tw, r.FullName, r.Description)
				n++
			}
			if c.Remote != "" {
				repos, err := m.Catalog(cmd.Context(), c, refresh)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: repo list of %s unavailable: %s\n", c.Remote, firstLine(err))
				}
				for _, r := range jm.SearchCatalog(repos, "") {
					row(tw, r.FullName, c.Remote)
					n++
				}
			}
			if n == 0 {
				fmt.Println("  none")
				return nil
			}
			return tw.Flush()
		},
	}
	c.Flags().BoolVar(&refresh, "refresh", false, "reload the repo list from GitHub/GitLab")
	return c
}

// contextItems lists what a context holds as (type, address) rows.
func contextItems(c *jm.Context, workspaces []string) [][2]string {
	var out [][2]string
	add := func(typ string, vals ...string) {
		for _, v := range vals {
			if v != "" {
				out = append(out, [2]string{typ, v})
			}
		}
	}
	add("remote", c.Remote)
	add("local", c.Local...)
	add("local-root", c.LocalRoots...)
	add("docs", c.Docs)
	for _, r := range c.AutoApprove {
		typ := "auto-approve"
		if r.Mode == "read" {
			typ = "auto-approve-read"
		}
		add(typ, r.Repos...)
	}
	add("default-repo", c.DefaultRepos...)
	add("ssh-key", c.SSHKey)
	add("notify", c.Notify)
	add("policy", c.Policy)
	add("memory", c.Memory)
	if c.CPUs > 0 {
		add("cpus", fmt.Sprint(c.CPUs))
	}
	add("workspace", workspaces...)
	return out
}

func sandboxStates(cmd *cobra.Command, m *jm.Manager) map[string]string {
	states, err := m.Engine.List(cmd.Context())
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: sbx ls:", firstLine(err))
	}
	return states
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
		Short:   "Stop sessions and forget them (they can no longer be resumed)",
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

func (a *app) cmdResume() *cobra.Command {
	var detach bool
	c := &cobra.Command{
		Use:   "resume <session> -w <ws>",
		Short: "Restart the exited windows of a session (Claude reopens its conversation), then attach",
		Long: `Restart the windows of a session whose processes have exited, or whose sandbox
was stopped, then attach. Claude windows reopen their own conversation
(claude --resume <id>); other commands run again as they were started.`,
		Example: `  jm resume main -w feature/1
  jm resume main -w feature/1 -d`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS()
			if err != nil {
				return err
			}
			return m.Resume(cmd.Context(), w, args[0], detach)
		},
	}
	c.Flags().BoolVarP(&detach, "detach", "d", false, "restart without attaching")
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
	ss, err := m.Sessions(cmd.Context(), w, state == jm.StateRunning)
	if err != nil || len(ss) == 0 {
		return "-"
	}
	var parts []string
	for _, s := range ss {
		if s.Running == 0 {
			parts = append(parts, s.Name+"(exited)")
		} else {
			parts = append(parts, fmt.Sprintf("%s(%d)", s.Name, s.Running))
		}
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
