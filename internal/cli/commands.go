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

// Type aliases, as in kubectl: each type accepts its singular, plural and full form.
var (
	wsAliases      = []string{"workspace", "workspaces"}
	ctxAliases     = []string{"context", "contexts"}
	sessionAliases = []string{"sessions"}
	repoAliases    = []string{"repos"}
)

// ---------- usage errors

// usageError is a wrong call. Main prints it with the command's usage line
// and examples, like kubectl, instead of only the message.
type usageError struct {
	cmd *cobra.Command
	msg string
}

func (e *usageError) Error() string { return e.msg }

func usagef(cmd *cobra.Command, format string, a ...any) error {
	return &usageError{cmd: cmd, msg: fmt.Sprintf(format, a...)}
}

// needArgs checks positional arguments: names are what each one is, e.g.
// "session name"; a trailing "..." on the last name allows more of it.
func needArgs(names ...string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		many := len(names) > 0 && strings.HasSuffix(names[len(names)-1], "...")
		if len(args) < len(names) {
			return usagef(cmd, "missing %s", strings.TrimSuffix(names[len(args)], "..."))
		}
		if !many && len(args) > len(names) {
			return usagef(cmd, "unexpected argument %q", args[len(names)])
		}
		return nil
	}
}

// optArgs allows at most n arguments (an optional name).
func optArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) > n {
			return usagef(cmd, "unexpected argument %q", args[n])
		}
		return nil
	}
}

func group(use, short, long, example string, subs ...*cobra.Command) *cobra.Command {
	var types []string
	for _, s := range subs {
		types = append(types, s.Name())
	}
	c := &cobra.Command{
		Use: use + " <type>", Short: short, Long: long, Example: example,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usagef(cmd, "unknown type %q: use one of %s", args[0], strings.Join(types, ", "))
			}
			return usagef(cmd, "missing type: use one of %s", strings.Join(types, ", "))
		},
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	}
	c.AddCommand(subs...)
	return c
}

// ---------- tables (kubectl style: one value per cell, <none> when empty)

type table struct {
	head []string
	rows [][]string
}

func newTable(head ...string) *table { return &table{head: head} }

func (t *table) add(cells ...string) { t.rows = append(t.rows, cells) }

// drop removes a column, as kubectl drops NAMESPACE when -n is given.
func (t *table) drop(col string) {
	i := -1
	for j, h := range t.head {
		if h == col {
			i = j
		}
	}
	if i < 0 {
		return
	}
	cut := func(r []string) []string { return append(append([]string{}, r[:i]...), r[i+1:]...) }
	t.head = cut(t.head)
	for k, r := range t.rows {
		t.rows[k] = cut(r)
	}
}

// print writes the table, or the empty message when there are no rows.
func (t *table) print(empty string) error {
	if len(t.rows) == 0 {
		fmt.Println(empty)
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 3, ' ', 0)
	fmt.Fprintln(tw, strings.Join(t.head, "\t"))
	for _, r := range t.rows {
		cells := make([]string, len(r))
		for i, c := range r {
			if c == "" {
				c = "<none>"
			}
			cells[i] = c
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	return tw.Flush()
}

// age is kubectl's AGE: 45s, 12m, 5h, 3d.
func age(t time.Time) string {
	if t.IsZero() {
		return "<unknown>"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// inWS is the empty-result suffix: " in workspace x" with -w, else "".
func (a *app) inWS() string {
	if a.ws != "" {
		return " in workspace " + a.ws
	}
	return ""
}

// ---------- create / set

func (a *app) cmdCreate() *cobra.Command {
	return group("create", "Create a workspace or a context",
		`Create a workspace (a sandbox plus a branch in each of its repos) or a
context (where repos come from, docs, and which repos agents may add
without asking).`,
		`  jm create ctx org --remote github:acme --local-root ~/code
  jm create ws feature/1 -c org -r api`,
		a.createWS(), a.createCtx())
}

func (a *app) cmdSet() *cobra.Command {
	return group("set", "Change a context's settings",
		`Change a context. Only the flags you give change; --local and --local-root
add to the lists.`,
		`  jm set ctx org --local ~/code/web`,
		a.setCtx())
}

func (a *app) createWS() *cobra.Command {
	var o jm.NewOpts
	c := &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Create a workspace: a sandbox plus branch <name> in each repo",
		Long: `Create a workspace: an sbx sandbox and a folder with a clone of each repo,
on a branch named after the workspace. Repos come from -r (a name looked up
through the linked contexts, a local path, a git URL, github:owner/repo or
gitlab:group/repo) and from the contexts' default repos.

The sandbox gets no ssh keys or git credentials. Repos can be added later
with jm add repo, by you or (after your approval in jm mcp) by the agent.`,
		Example: `  # empty workspace, add repos later
  jm create ws feature/1

  # link context org and clone three repos on branch feature/1
  jm create ws feature/1 -c org -r api -r ~/code/web -r gitlab:acme/platform/infra

  # let agents add acme/lib-* without asking, and publish port 3000
  jm create ws feature/1 -c org --auto-approve 'acme/lib-*' -p 3000`,
		Args: needArgs("workspace name"),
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
			fmt.Printf("workspace %s created: %s\n", w.Name, m.WSDir(w.Slug))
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
		Long: `Create a context. A context says where repo names are looked up (a GitHub
owner or GitLab group with --remote, local checkouts with --local and
--local-root), which docs folder agents see, and which repos agents may add
without asking. Link it to workspaces with -c on jm create ws, or with
jm link ctx. Change it later with jm set ctx.`,
		Example: `  # repo names are looked up in the GitHub org acme
  jm create ctx org --remote github:acme

  # local checkouts: one repo, and every git repo directly inside ~/work
  jm create ctx org --local ~/code/api --local-root ~/work

  # read-only docs for agents; acme/lib-* added without asking, acme/* read-only
  jm create ctx org --docs ~/acme-docs --auto-approve 'acme/lib-*' --auto-approve-read 'acme/*'`,
		Args: needArgs("context name"),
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
			fmt.Printf("context %s created; link it with jm create ws <name> -c %s, or jm link ctx %s -w <ws>\n", ctx.Name, ctx.Name, ctx.Name)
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
		Long: `Change a context. Only the flags you give change. --local and --local-root
add to their lists (--clear-local empties them first); --auto-approve and
--auto-approve-read replace their lists. Workspaces that link the context
see the change at once, except a new --docs folder, which only new
workspaces mount.`,
		Example: `  # offer one more local repo
  jm set ctx org --local ~/code/web

  # replace the local repos with every git repo inside ~/code
  jm set ctx org --clear-local --local-root ~/code

  # get a phone notification for every repo request
  jm set ctx org --notify https://ntfy.sh/my-topic`,
		Args: needArgs("context name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noWS(cmd); err != nil {
				return err
			}
			if cmd.Flags().NFlag() == 0 {
				return usagef(cmd, "nothing to change: give flags, e.g. --remote or --local")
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
			fmt.Println("context", ctx.Name, "updated")
			return nil
		},
	}
	cf.bind(c.Flags())
	return c
}

// ---------- get (always a table)

func (a *app) cmdGet() *cobra.Command {
	return group("get", "List workspaces, contexts, sessions or repos as a table",
		`List workspaces, contexts, sessions or repos as a table. Sessions and repos
cover every workspace, with a WORKSPACE column, unless -w picks one.`,
		`  jm get ws
  jm get ctx
  jm get session
  jm get repo -w feature/1`,
		a.getWS(), a.getCtx(), a.getSessions(), a.getRepos())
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
		Short:   "List workspaces",
		Long: `List workspaces, or one by name.

Columns: SANDBOX is the sbx sandbox state; REPOS the number of repos;
SESSIONS running/total sessions; PORTS sandbox:host port pairs; REQUESTS
repo requests waiting for you in jm mcp. Details: jm describe ws <name>.`,
		Example: `  jm get ws
  jm get ws feature/1`,
		Args: optArgs(1),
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
			states := sandboxStates(cmd, m)
			t := newTable("NAME", "SANDBOX", "CONTEXTS", "REPOS", "SESSIONS", "PORTS", "REQUESTS", "AGE")
			for _, w := range all {
				m.ImportFileRequests(cmd.Context(), w)
				state := sandboxState(states, w)
				t.add(w.Name, state, strings.Join(w.Contexts, ","), fmt.Sprint(len(w.Repos)),
					sessionCount(cmd, m, w, state), portList(w), fmt.Sprint(pendingCount(m, w)), age(w.Created))
			}
			return t.print("No workspaces found.")
		},
	}
}

func (a *app) getCtx() *cobra.Command {
	return &cobra.Command{
		Use:     "ctx [name]",
		Aliases: ctxAliases,
		Short:   "List contexts, one row per remote, local repo, folder, rule and linked workspace",
		Long: `List contexts, or one by name, with a row for each thing a context holds.

TYPE is one of: remote, local, local-root, docs, auto-approve,
auto-approve-read, default-repo, ssh-key, notify, policy, memory, cpus,
workspace (a workspace that links the context). The repos a context offers:
jm describe ctx <name>.`,
		Example: `  jm get ctx
  jm get ctx org`,
		Args: optArgs(1),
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
			used := map[string][]string{}
			if all, err := m.List(); err == nil {
				for _, w := range all {
					for _, n := range w.Contexts {
						used[n] = append(used[n], w.Name)
					}
				}
			}
			t := newTable("CONTEXT", "TYPE", "ADDRESS")
			for _, n := range names {
				c, err := m.Home.LoadContext(n)
				if err != nil {
					return err
				}
				items := contextItems(c, used[c.Name])
				if len(items) == 0 {
					t.add(c.Name, "", "")
				}
				for _, it := range items {
					t.add(c.Name, it[0], it[1])
				}
			}
			return t.print("No contexts found.")
		},
	}
}

func (a *app) getSessions() *cobra.Command {
	return &cobra.Command{
		Use:     "session [-w <ws>]",
		Aliases: sessionAliases,
		Short:   "List sessions of all workspaces, or of one with -w",
		Long: `List sessions of all workspaces, or of one with -w.

READY is running/total windows. STATUS is running while any window runs,
else exited: a session stays listed after its processes exit or its sandbox
stops, so it can be resumed with jm resume. jm delete session forgets it.`,
		Example: `  jm get session
  jm get session -w feature/1`,
		Args: needArgs(),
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
			t := newTable("WORKSPACE", "NAME", "READY", "STATUS", "ATTACHED", "AGE")
			for _, w := range all {
				ss, err := m.Sessions(cmd.Context(), w, sandboxState(states, w) == jm.StateRunning)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: %s: %s\n", w.Name, firstLine(err))
					continue
				}
				for _, s := range ss {
					t.add(w.Name, s.Name, s.Ready(), s.Status(), yesNo(s.Attached), age(s.Created))
				}
			}
			if a.ws != "" {
				t.drop("WORKSPACE")
			}
			return t.print("No sessions found" + a.inWS() + ".")
		},
	}
}

func (a *app) getRepos() *cobra.Command {
	return &cobra.Command{
		Use:     "repo [-w <ws>]",
		Aliases: repoAliases,
		Short:   "List repos of all workspaces, or of one with -w, with git status",
		Long: `List repos of all workspaces, or of one with -w, with git status.

MODE is write (a clone on the workspace branch) or read (a read-only
reference in _ref/). COMMITS is the number of commits since the branch
started, UNCOMMITTED the number of changed files, PUSHED whether jm push sent
the latest commit. Git columns need the sandbox running: for a stopped one
they show <unknown>.`,
		Example: `  jm get repo
  jm get repo -w feature/1`,
		Args: needArgs(),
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
			t := newTable("WORKSPACE", "NAME", "MODE", "BRANCH", "COMMITS", "UNCOMMITTED", "PUSHED", "SOURCE")
			var errs []string
			for _, w := range all {
				running := sandboxState(states, w) == jm.StateRunning
				byName := map[string]jm.RepoStatus{}
				if running {
					sts, _ := m.Status(cmd.Context(), w)
					for _, st := range sts {
						byName[st.Repo.Name] = st
					}
				}
				for _, name := range sortedKeys(w.Repos) {
					e := w.Repos[name]
					branch, commits, dirty, pushed := "<unknown>", "<unknown>", "<unknown>", "<unknown>"
					st, ok := byName[name]
					switch {
					case e.Mode == "read":
						branch, commits, dirty, pushed = "", "", "", ""
					case !running || !ok:
					case st.Err != nil:
						branch = "<error>"
						errs = append(errs, fmt.Sprintf("%s/%s: %v", w.Name, name, st.Err))
					default:
						branch, commits, dirty = st.Branch, fmt.Sprint(st.Ahead), fmt.Sprint(st.Dirty)
						pushed = yesNo(st.Ahead == 0 || !st.Unpushed)
					}
					t.add(w.Name, name, e.Mode, branch, commits, dirty, pushed, e.Source.String())
				}
			}
			if a.ws != "" {
				t.drop("WORKSPACE")
			}
			if err := t.print("No repos found" + a.inWS() + "."); err != nil {
				return err
			}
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
		`Show everything about one workspace or context: where it lives, what it
holds, and for a context every repo it offers.`,
		`  jm describe ws feature/1
  jm describe ctx org`,
		a.describeWS(), a.describeCtx())
}

func (a *app) describeWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Show a workspace: folder, sandbox, contexts, repos, sessions, pending requests",
		Long: `Show a workspace: its folder on this machine, its sandbox, linked contexts,
ports, and its repos, sessions and pending repo requests as tables.`,
		Example: `  jm describe ws feature/1`,
		Args:    needArgs("workspace name"),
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
			fmt.Printf("Name:      %s\nFolder:    %s\nSandbox:   %s (%s)\nContexts:  %s\nPorts:     %s\nCreated:   %s (%s ago)\n",
				w.Name, m.WSDir(w.Slug), w.Sandbox, state, orNone(strings.Join(w.Contexts, ",")), orNone(portList(w)),
				w.Created.Local().Format("2006-01-02 15:04"), age(w.Created))

			fmt.Println("\nRepos:")
			rt := newTable("NAME", "MODE", "SOURCE")
			for _, n := range sortedKeys(w.Repos) {
				rt.add(n, w.Repos[n].Mode, w.Repos[n].Source.String())
			}
			rt.print("<none>")

			fmt.Println("\nSessions:")
			st := newTable("NAME", "READY", "STATUS", "ATTACHED", "AGE")
			if ss, err := m.Sessions(cmd.Context(), w, state == jm.StateRunning); err == nil {
				for _, s := range ss {
					st.add(s.Name, s.Ready(), s.Status(), yesNo(s.Attached), age(s.Created))
				}
			}
			st.print("<none>")

			m.ImportFileRequests(cmd.Context(), w)
			fmt.Println("\nPending requests (answer them in jm mcp):")
			pt := newTable("REPO", "MODE", "REASON")
			if pend, _ := m.Requests(w.Slug, jm.ReqPending); len(pend) > 0 {
				for _, p := range pend {
					pt.add(p.Repo, p.Mode, p.Reason)
				}
			}
			return pt.print("<none>")
		},
	}
}

func (a *app) describeCtx() *cobra.Command {
	var refresh bool
	c := &cobra.Command{
		Use:     "ctx <name>",
		Aliases: ctxAliases,
		Short:   "Show a context: settings and every repo it offers",
		Long: `Show a context: its settings, and every repo agents can request through it:
the local repos and git folders in its local roots, then the repos of its
remote (cached for an hour; --refresh reloads them from GitHub/GitLab).`,
		Example: `  jm describe ctx org
  jm describe ctx org --refresh`,
		Args: needArgs("context name"),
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
			fmt.Printf("Name: %s\nSettings:\n%s\n\nRepos it offers:\n", c.Name, indent(string(b)))
			t := newTable("NAME", "SOURCE")
			for _, r := range c.LocalRepos() {
				t.add(r.FullName, strings.TrimPrefix(r.Description, "local: "))
			}
			if c.Remote != "" {
				repos, err := m.Catalog(cmd.Context(), c, refresh)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: repo list of %s unavailable: %s\n", c.Remote, firstLine(err))
				}
				for _, r := range jm.SearchCatalog(repos, "") {
					t.add(r.FullName, c.Remote)
				}
			}
			return t.print("<none>")
		},
	}
	c.Flags().BoolVar(&refresh, "refresh", false, "reload the repo list from GitHub/GitLab")
	return c
}

// ---------- delete

func (a *app) cmdDelete() *cobra.Command {
	return group("delete", "Delete a workspace, context, session or repo",
		`Delete a workspace, a context, or a session or repo of a workspace. Deleting
a workspace or repo refuses while there is unsaved work (use --force).`,
		`  jm delete session main -w feature/1
  jm delete ws feature/1`,
		a.deleteWS(), a.deleteCtx(), a.deleteSession(), a.deleteRepo())
}

func (a *app) deleteWS() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Delete a workspace: sandbox, folder, sessions, requests",
		Long: `Delete a workspace: its sandbox, its folder with every clone, its sessions
and its repo requests. Refuses while a repo has uncommitted changes or
commits that were not pushed (jm get repo -w <name> shows them); --force
deletes anyway.`,
		Example: `  jm delete ws feature/1
  jm delete ws feature/1 --force`,
		Args: needArgs("workspace name"),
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
			fmt.Println("workspace", args[0], "deleted")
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
		Long: `Delete contexts. Refused while a workspace links the context: unlink it
first with jm unlink ctx <name> -w <ws>.`,
		Example: `  jm delete ctx org`,
		Args:    needArgs("context name..."),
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
				fmt.Println("context", n, "deleted")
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
		Long: `Stop every process of the sessions and forget them, so they no longer show
in jm get session and cannot be resumed. To only leave a session, press
Ctrl-b d inside it.`,
		Example: `  jm delete session main -w feature/1
  jm delete session review bg -w feature/1`,
		Args: needArgs("session name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			for _, s := range args {
				if err := m.Terminate(cmd.Context(), w, s); err != nil {
					return err
				}
				fmt.Println("session", s, "deleted")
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
		Short:   "Remove repos from a workspace",
		Long: `Remove repos from a workspace (their clones are deleted). Refuses while a
repo has uncommitted changes or unpushed commits; --force removes anyway.`,
		Example: `  jm delete repo web -w feature/1
  jm delete repo web --force -w feature/1`,
		Args: needArgs("repo name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			for _, r := range args {
				if err := m.RemoveRepo(cmd.Context(), w, r, force); err != nil {
					return err
				}
				fmt.Println("repo", r, "deleted")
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
		Long: `Clone repos into a workspace, on a branch named after the workspace (an
existing remote branch of that name is checked out). A repo is a name looked
up through the workspace's contexts, a local path, a git URL,
github:owner/repo or gitlab:group/repo. --ref adds a shallow read-only
reference under _ref/ instead; it is never pushed.`,
		Example: `  # by name, through the linked contexts
  jm add repo api -w feature/1

  # a local checkout and a GitHub repo
  jm add repo ~/code/web github:acme/billing -w feature/1

  # read-only reference in _ref/schemas
  jm add repo acme/schemas --ref -w feature/1

  # pick the folder name
  jm add repo gitlab:other/api --as api-legacy -w feature/1`,
		Args: needArgs("repo..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			if as != "" && len(args) > 1 {
				return usagef(cmd, "--as works with one repo at a time")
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
	return group("add", "Add repos to a workspace",
		`Add repos to a workspace.`, `  jm add repo api -w feature/1`, add)
}

func (a *app) cmdLink() *cobra.Command {
	link := &cobra.Command{
		Use:     "ctx <name>... -w <ws>",
		Aliases: ctxAliases,
		Short:   "Link contexts to a workspace",
		Long: `Link contexts to a workspace. Their remotes, local repos and auto-approve
rules apply at once: you can add their repos by name, and the agent can
request them. A docs folder is only mounted in workspaces created with the
context (sbx fixes mounts when it creates the sandbox).`,
		Example: `  jm link ctx org -w feature/1`,
		Args:    needArgs("context name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			for _, n := range args {
				docs, err := m.AttachContext(w, n)
				if err != nil {
					return err
				}
				fmt.Printf("context %s linked to %s\n", n, w.Name)
				if docs {
					fmt.Fprintf(os.Stderr, "note: docs of %s are not mounted: sbx fixes mounts when the sandbox is created (new workspaces get them)\n", n)
				}
			}
			return nil
		},
	}
	return group("link", "Link a context to a workspace",
		`Link a context to a workspace.`, `  jm link ctx org -w feature/1`, link)
}

func (a *app) cmdUnlink() *cobra.Command {
	unlink := &cobra.Command{
		Use:     "ctx <name>... -w <ws>",
		Aliases: ctxAliases,
		Short:   "Unlink contexts from a workspace (repos already added stay)",
		Long: `Unlink contexts from a workspace. Repos already added stay; the agent can no
longer request new repos through these contexts.`,
		Example: `  jm unlink ctx org -w feature/1`,
		Args:    needArgs("context name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			for _, n := range args {
				if err := m.DetachContext(w, n); err != nil {
					return err
				}
				fmt.Printf("context %s unlinked from %s\n", n, w.Name)
			}
			return nil
		},
	}
	return group("unlink", "Unlink a context from a workspace",
		`Unlink a context from a workspace.`, `  jm unlink ctx org -w feature/1`, unlink)
}

// ---------- run / resume / attach

func (a *app) cmdRun() *cobra.Command {
	var o jm.RunOpts
	c := &cobra.Command{
		Use:   "run <session> -w <ws> -- <cmd...>",
		Short: "Start a process in a session (created if needed), then attach",
		Long: `Start a command inside the workspace's sandbox as a new window of a session,
then attach to it. The session is created if it does not exist; running
again adds another window. Leave with Ctrl-b d: the processes keep running.

claude gets the token stored with jm auth claude, and starts with a known
conversation id so jm resume can reopen it later.`,
		Example: `  jm run main -w feature/1 -- claude
  jm run review -w feature/1 -- claude --model opus

  # start without attaching
  jm run bg -w feature/1 -d -- claude -p "write tests"

  # a shell inside the repo folder api
  jm run sh -w feature/1 --dir api -- bash`,
		Args: func(cmd *cobra.Command, args []string) error {
			dash := cmd.ArgsLenAtDash()
			switch {
			case dash == 0 || len(args) == 0:
				return usagef(cmd, "missing session name")
			case dash < 0:
				return usagef(cmd, "missing command: put it after --, e.g. jm run %s -w <ws> -- claude", args[0])
			case dash > 1:
				return usagef(cmd, "unexpected argument %q before --", args[1])
			case len(args) == 1:
				return usagef(cmd, "missing command after --")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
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
		Short: "Reopen a closed session: restart its exited windows, then attach",
		Long: `Reopen a closed session: one whose processes have exited, or whose sandbox
was stopped (STATUS exited, or READY below total, in jm get session).
Its exited windows are restarted, then you are attached. Claude windows
reopen their own conversation (claude --resume <id>); other commands run
again as they were started. Windows still running are left alone.

For a session that is fully running there is nothing to resume: use
jm attach.`,
		Example: `  jm resume main -w feature/1
  jm resume main -w feature/1 -d`,
		Args: needArgs("session name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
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
		Short: "Attach your terminal to a running session (closed: jm resume)",
		Long: `Attach your terminal to a running session. Leave again with Ctrl-b d; the
processes keep running. For a session that has exited, use jm resume.
Sessions: jm get session -w <ws>.`,
		Example: `  jm attach main -w feature/1

  # open at the second window of the session
  jm attach main -w feature/1 --window 2`,
		Args: needArgs("session name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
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
		Short: "Show the combined diff of all repos since their branch started",
		Long: `Show one diff across all repos of a workspace: every change since the
workspace branch started, committed or not, including new files. Paths are
prefixed with the repo folder. Needs the sandbox running.`,
		Example: `  jm diff -w feature/1
  jm diff -w feature/1 | less -R`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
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
		Long: `Push the workspace branch of every repo (or only the repos named) back to
where it came from: the remote for cloned repos, your local checkout for
local repos (--upstream pushes to that checkout's origin instead).

All or nothing: if any repo has uncommitted changes or fails a check, no
repo is pushed. --pr opens a pull/merge request per repo with gh or glab,
each linking the others.`,
		Example: `  jm push -w feature/1
  jm push -w feature/1 --pr

  # only api, to the origin of the local checkout
  jm push -w feature/1 api --upstream`,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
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
		Short: "Bring the latest upstream commits into the workspace's repos",
		Long: `Fetch the latest commits of each repo's source and hand them to the sandbox,
where they appear as origin/* (the sandbox itself has no git credentials).
Your branch is not changed: merge or rebase inside the sandbox.`,
		Example: `  jm sync -w feature/1
  jm sync -w feature/1 api`,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.loadWS(cmd)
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
		Long: `Create a .jalalarm home in a folder (default: the current one). jm uses the
nearest .jalalarm above the current folder instead of ~/.jalalarm, so a
project can keep its own contexts and workspaces.`,
		Example: `  jm init
  jm init ~/projects/acme`,
		Args: optArgs(1),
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

func sandboxState(states map[string]string, w *jm.Workspace) string {
	if s, ok := states[w.Sandbox]; ok {
		return s
	}
	return jm.StateMissing
}

// sessionCount is running/total sessions.
func sessionCount(cmd *cobra.Command, m *jm.Manager, w *jm.Workspace, state string) string {
	ss, _ := m.Sessions(cmd.Context(), w, state == jm.StateRunning)
	running := 0
	for _, s := range ss {
		if s.Running > 0 {
			running++
		}
	}
	return fmt.Sprintf("%d/%d", running, len(ss))
}

func portList(w *jm.Workspace) string {
	var ports []string
	for _, p := range w.Ports {
		ports = append(ports, fmt.Sprintf("%d:%d", p.Sandbox, p.Host))
	}
	return strings.Join(ports, ",")
}

func pendingCount(m *jm.Manager, w *jm.Workspace) int {
	pend, _ := m.Requests(w.Slug, jm.ReqPending)
	return len(pend)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func orNone(s string) string {
	if s == "" {
		return "<none>"
	}
	return s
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
