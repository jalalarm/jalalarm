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
	featureAliases = []string{"features"}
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

// inScope is the empty-result suffix: " in feature x" with -f, " in
// workspace x" with -w, else "".
func (a *app) inScope() string {
	switch {
	case a.feature != "":
		return " in feature " + a.feature
	case a.ws != "":
		return " in workspace " + a.ws
	}
	return ""
}

// ---------- create / set

func (a *app) cmdCreate() *cobra.Command {
	return group("create", "Create a workspace, a feature, a context or a remote host",
		`Create a workspace (a set of repos), a feature in it (a sandbox plus a branch
in a clone of each repo), a context (where agents can get more repos, docs,
and which repos they may add without asking), or a remote host (a server
that runs jm, over ssh).`,
		`  jm create ws shop -r ~/code/api -r github.com/acme/web
  jm create feature feature/1 -w shop
  jm create ctx org --remote github:acme --local-root ~/code`,
		a.createWS(), a.createFeature(), a.createCtx(), a.createHost())
}

func (a *app) cmdSet() *cobra.Command {
	return group("set", "Change a context or a remote host",
		`Change a context or a remote host. Only the flags you give change.`,
		`  jm set ctx org --local ~/code/web
  jm set host box --ssh me@new-box`,
		a.setCtx(), a.setHost())
}

func (a *app) createWS() *cobra.Command {
	var o jm.WorkspaceOpts
	c := &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Create a workspace: a set of repos that its features clone",
		Long: `Create a workspace: a list of repos, plus the contexts and rules its
features share. Nothing is cloned yet: each feature you create in it
(jm create feature) gets its own clone of every repo.

Repos are given by full path: a folder (/home/me/code/api or ~/code/api),
github.com/owner/name, or a git URL. The contexts' default repos are added
too. Change the list later with jm add repo and jm delete repo.`,
		Example: `  # two local repos and one from GitHub
  jm create ws shop -r ~/code/api -r ~/code/web -r github.com/acme/billing

  # link context org, and let agents add acme/lib-* without asking
  jm create ws shop -c org -r ~/code/api --auto-approve 'acme/lib-*'`,
		Args: needArgs("workspace name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			o.Name = args[0]
			ws, err := m.NewWorkspace(o)
			if err != nil {
				return err
			}
			fmt.Printf("workspace %s created with %d repo(s)\n", ws.Name, len(ws.Repos))
			fmt.Printf("next: jm create feature <branch> -w %s\n", ws.Name)
			return nil
		},
	}
	fl := c.Flags()
	fl.StringArrayVarP(&o.Contexts, "context", "c", nil, "context to link (repeatable)")
	fl.StringArrayVarP(&o.Repos, "repo", "r", nil, "repo by full path: folder, github.com/owner/name or git URL (repeatable)")
	fl.StringArrayVar(&o.AutoApprove, "auto-approve", nil, "repos agents may add without asking: owner/repo globs, or folder names for local repos (repeatable)")
	fl.StringVar(&o.Memory, "memory", "", "sandbox memory of its features (default 4g)")
	fl.IntVar(&o.CPUs, "cpus", 0, "sandbox CPUs of its features (default 4)")
	return c
}

func (a *app) createFeature() *cobra.Command {
	var o jm.NewOpts
	c := &cobra.Command{
		Use:     "feature <name> -w <ws>",
		Aliases: featureAliases,
		Short:   "Create a feature: a sandbox plus branch <name> in a clone of each workspace repo",
		Long: `Create a feature in a workspace: an sbx sandbox and a folder with a clone of
each of the workspace's repos, on a branch named after the feature.

The sandbox gets no ssh keys or git credentials. The agent can ask for more
repos, which you approve in jm mcp. Feature names are unique in a home, so
other commands need only -f <name>.`,
		Example: `  jm create feature feature/1 -w shop

  # publish port 3000 of the sandbox, and use the codex image
  jm create feature feature/1 -w shop -p 3000 --agent codex`,
		Args: needArgs("feature name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.feature != "" {
				return usagef(cmd, "jm create feature takes the name as an argument, not -f")
			}
			if a.ws == "" {
				return usagef(cmd, "missing workspace: pass -w <name> (list them with jm get ws)")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			o.Name, o.Workspace = args[0], a.ws
			ft, err := m.NewFeature(cmd.Context(), o)
			if err != nil {
				return err
			}
			fmt.Printf("feature %s created: %s\n", ft.Name, m.FeatureDir(ft.Slug))
			for _, p := range ft.Ports {
				fmt.Printf("  port %d → localhost:%d\n", p.Sandbox, p.Host)
			}
			fmt.Printf("next: jm run main -f %s -- claude\n", ft.Name)
			return nil
		},
	}
	fl := c.Flags()
	fl.IntSliceVarP(&o.Ports, "publish", "p", nil, "sandbox port to publish on a free host port (repeatable)")
	fl.StringVar(&o.Memory, "memory", "", "sandbox memory (default: the workspace's, else 4g)")
	fl.IntVar(&o.CPUs, "cpus", 0, "sandbox CPUs (default: the workspace's, else 4)")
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
	fl.StringVar(&cf.docs, "docs", "", "docs folder, mounted read-only at /ctx/<name> in new features")
	fl.StringArrayVar(&cf.approve, "auto-approve", nil, "repos agents may add without asking: owner/repo globs or local folder names (repeatable; replaces the list)")
	fl.StringArrayVar(&cf.approveRead, "auto-approve-read", nil, "repos agents may add read-only without asking (repeatable; replaces the list)")
	fl.StringArrayVar(&cf.defaultRepos, "default-repo", nil, "repo added to every new workspace that links this context (repeatable)")
	fl.StringVar(&cf.sshKey, "ssh-key", "", "ssh key for host git on this context's repos")
	fl.StringVar(&cf.notify, "notify", "", "webhook URL (ntfy, Slack) for repo requests")
	fl.StringVar(&cf.policy, "policy", "", "sbx network policy name (informational)")
	fl.StringVar(&cf.memory, "memory", "", "sandbox memory for new features")
	fl.IntVar(&cf.cpus, "cpus", 0, "sandbox CPUs for new features")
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
			if err := a.noScope(cmd); err != nil {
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
features mount.`,
		Example: `  # offer one more local repo
  jm set ctx org --local ~/code/web

  # replace the local repos with every git repo inside ~/code
  jm set ctx org --clear-local --local-root ~/code

  # get a phone notification for every repo request
  jm set ctx org --notify https://ntfy.sh/my-topic`,
		Args: needArgs("context name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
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
	return group("get", "List workspaces, features, contexts, sessions, repos or hosts as a table",
		`List workspaces, features, contexts, sessions or repos as a table. -w limits
features, sessions and repos to one workspace, -f limits sessions and repos
to one feature.`,
		`  jm get ws
  jm get feature -w shop
  jm get session
  jm get repo -f feature/1`,
		a.getWS(), a.getFeatures(), a.getCtx(), a.getSessions(), a.getRepos(), a.getHost())
}

// scopeFeatures returns the features a get works on: the one named by -f,
// those of the workspace named by -w, or all.
func (a *app) scopeFeatures(m *jm.Manager) ([]*jm.Feature, error) {
	if a.feature != "" {
		ft, err := m.LoadFeature(a.feature)
		if err != nil {
			return nil, err
		}
		if a.ws != "" && ft.Workspace != a.ws {
			return nil, fmt.Errorf("feature %s is in workspace %s, not %s", ft.Name, ft.Workspace, a.ws)
		}
		return []*jm.Feature{ft}, nil
	}
	if a.ws != "" {
		if _, err := m.LoadWorkspace(a.ws); err != nil {
			return nil, err
		}
		return m.WorkspaceFeatures(a.ws)
	}
	return m.Features()
}

func (a *app) getWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws [name]",
		Aliases: wsAliases,
		Short:   "List workspaces",
		Long: `List workspaces, or one by name, with the number of repos and features in
each. Details: jm describe ws <name>.`,
		Example: `  jm get ws
  jm get ws shop`,
		Args: optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			var all []*jm.Workspace
			if len(args) == 1 {
				ws, err := m.LoadWorkspace(args[0])
				if err != nil {
					return err
				}
				all = []*jm.Workspace{ws}
			} else if all, err = m.Workspaces(); err != nil {
				return err
			}
			t := newTable("NAME", "CONTEXTS", "REPOS", "FEATURES", "AGE")
			for _, ws := range all {
				fts, err := m.WorkspaceFeatures(ws.Name)
				if err != nil {
					return err
				}
				t.add(ws.Name, strings.Join(ws.Contexts, ","), fmt.Sprint(len(ws.Repos)), fmt.Sprint(len(fts)), age(ws.Created))
			}
			return t.print("No workspaces found.")
		},
	}
}

func (a *app) getFeatures() *cobra.Command {
	return &cobra.Command{
		Use:     "feature [name] [-w <ws>]",
		Aliases: featureAliases,
		Short:   "List features of all workspaces, or of one with -w",
		Long: `List features of all workspaces, of one with -w, or one by name.

Columns: SANDBOX is the sbx sandbox state; REPOS the number of clones;
SESSIONS running/total sessions; PORTS sandbox:host port pairs; REQUESTS
repo requests waiting for you in jm mcp. Details: jm describe feature <name>.`,
		Example: `  jm get feature
  jm get feature -w shop`,
		Args: optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.feature != "" {
				return usagef(cmd, "jm get feature takes the name as an argument, not -f")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				a.feature = args[0]
			}
			all, err := a.scopeFeatures(m)
			if err != nil {
				return err
			}
			states := sandboxStates(cmd, m)
			t := newTable("NAME", "WORKSPACE", "SANDBOX", "REPOS", "SESSIONS", "PORTS", "REQUESTS", "AGE")
			for _, ft := range all {
				m.ImportFileRequests(cmd.Context(), ft)
				state := sandboxState(states, ft)
				t.add(ft.Name, ft.Workspace, state, fmt.Sprint(len(ft.Repos)),
					sessionCount(cmd, m, ft, state), portList(ft), fmt.Sprint(pendingCount(m, ft)), age(ft.Created))
			}
			if a.ws != "" {
				t.drop("WORKSPACE")
			}
			return t.print("No features found" + a.inScope() + ".")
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
			if err := a.noScope(cmd); err != nil {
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
			if all, err := m.Workspaces(); err == nil {
				for _, ws := range all {
					for _, n := range ws.Contexts {
						used[n] = append(used[n], ws.Name)
					}
				}
			}
			t := newTable("CONTEXT", "TYPE", "ADDRESS")
			for _, n := range names {
				c, err := m.Home.LoadContext(n)
				if err != nil {
					return err
				}
				items := c.Items(used[c.Name])
				if len(items) == 0 {
					t.add(c.Name, "", "")
				}
				for _, it := range items {
					t.add(c.Name, it.Type, it.Address)
				}
			}
			return t.print("No contexts found.")
		},
	}
}

func (a *app) getSessions() *cobra.Command {
	return &cobra.Command{
		Use:     "session [-f <feature> | -w <ws>]",
		Aliases: sessionAliases,
		Short:   "List sessions of all features, or of one with -f",
		Long: `List sessions of all features, or of one with -f.

READY is running/total windows. STATUS is running while any window runs,
else exited: a session stays listed after its processes exit or its sandbox
stops, so it can be resumed with jm resume. jm delete session forgets it.`,
		Example: `  jm get session
  jm get session -w shop
  jm get session -f feature/1`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			all, err := a.scopeFeatures(m)
			if err != nil {
				return err
			}
			states := sandboxStates(cmd, m)
			t := newTable("FEATURE", "NAME", "READY", "STATUS", "ATTACHED", "AGE")
			for _, ft := range all {
				ss, err := m.Sessions(cmd.Context(), ft, sandboxState(states, ft) == jm.StateRunning)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: %s: %s\n", ft.Name, firstLine(err))
					continue
				}
				for _, s := range ss {
					t.add(ft.Name, s.Name, s.Ready(), s.Status(), yesNo(s.Attached), age(s.Created))
				}
			}
			if a.feature != "" {
				t.drop("FEATURE")
			}
			return t.print("No sessions found" + a.inScope() + ".")
		},
	}
}

func (a *app) getRepos() *cobra.Command {
	return &cobra.Command{
		Use:     "repo [-w <ws> | -f <feature>]",
		Aliases: repoAliases,
		Short:   "List repos of workspaces, or the clones of a feature with their git status",
		Long: `List the repos of all workspaces, or of one with -w. With -f, list the clones
of one feature with their git status.

MODE is write (cloned on the feature's branch) or read (a read-only
reference in _ref/). FOLDER is where features clone it. COMMITS is the
number of commits since the branch started, UNCOMMITTED the number of
changed files, PUSHED whether jm push sent the latest commit. Git columns
need the sandbox running: for a stopped one they show <unknown>. BRANCH
<not cloned> marks a repo added to the workspace after the feature was
created: jm sync -f <feature> clones it.`,
		Example: `  jm get repo -w shop
  jm get repo -f feature/1`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			if a.feature != "" {
				return a.getClones(cmd, m)
			}
			var all []*jm.Workspace
			if a.ws != "" {
				ws, err := m.LoadWorkspace(a.ws)
				if err != nil {
					return err
				}
				all = []*jm.Workspace{ws}
			} else if all, err = m.Workspaces(); err != nil {
				return err
			}
			t := newTable("WORKSPACE", "REPO", "MODE", "FOLDER")
			for _, ws := range all {
				for _, r := range ws.Repos {
					t.add(ws.Name, r.Source.String(), r.Mode, r.Folder)
				}
			}
			if a.ws != "" {
				t.drop("WORKSPACE")
			}
			return t.print("No repos found" + a.inScope() + ".")
		},
	}
}

func (a *app) getClones(cmd *cobra.Command, m *jm.Manager) error {
	fts, err := a.scopeFeatures(m)
	if err != nil {
		return err
	}
	ft := fts[0]
	running := sandboxState(sandboxStates(cmd, m), ft) == jm.StateRunning
	byName := map[string]jm.RepoStatus{}
	if running {
		sts, _ := m.Status(cmd.Context(), ft)
		for _, st := range sts {
			byName[st.Repo.Name] = st
		}
	}
	t := newTable("REPO", "MODE", "BRANCH", "COMMITS", "UNCOMMITTED", "PUSHED", "FOLDER")
	var errs []string
	for _, name := range sortedKeys(ft.Repos) {
		e := ft.Repos[name]
		branch, commits, dirty, pushed := "<unknown>", "<unknown>", "<unknown>", "<unknown>"
		st, ok := byName[name]
		switch {
		case e.Mode == "read":
			branch, commits, dirty, pushed = "", "", "", ""
		case !running || !ok:
		case st.Err != nil:
			branch = "<error>"
			errs = append(errs, fmt.Sprintf("%s: %v", e.Source, st.Err))
		default:
			branch, commits, dirty = st.Branch, fmt.Sprint(st.Ahead), fmt.Sprint(st.Dirty)
			pushed = yesNo(st.Ahead == 0 || !st.Unpushed)
		}
		t.add(e.Source.String(), e.Mode, branch, commits, dirty, pushed, e.Rel())
	}
	if ws, err := m.LoadWorkspace(ft.Workspace); err == nil {
		for _, r := range ws.MissingRepos(ft) {
			t.add(r.Source.String(), r.Mode, "<not cloned>", "", "", "", "")
		}
	}
	if err := t.print("No repos found" + a.inScope() + "."); err != nil {
		return err
	}
	for _, e := range errs {
		fmt.Fprintln(os.Stderr, "error:", e)
	}
	return nil
}

// ---------- describe (details of one object)

func (a *app) cmdDescribe() *cobra.Command {
	return group("describe", "Show everything about one workspace, feature or context",
		`Show everything about one workspace, feature or context: where it lives, what it
holds, and for a context every repo it offers.`,
		`  jm describe ws shop
  jm describe feature feature/1
  jm describe ctx org`,
		a.describeWS(), a.describeFeature(), a.describeCtx())
}

func (a *app) describeWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Show a workspace: contexts, rules, repos and features",
		Long: `Show a workspace: its linked contexts, auto-approve rules and sandbox sizes,
and its repos and features as tables.`,
		Example: `  jm describe ws shop`,
		Args:    needArgs("workspace name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			ws, err := m.LoadWorkspace(args[0])
			if err != nil {
				return err
			}
			fts, err := m.WorkspaceFeatures(ws.Name)
			if err != nil {
				return err
			}
			var rules []string
			for _, r := range ws.AutoApprove {
				rules = append(rules, r.Mode+": "+strings.Join(r.Repos, ","))
			}
			cpus := ""
			if ws.CPUs > 0 {
				cpus = fmt.Sprint(ws.CPUs)
			}
			fmt.Printf("Name:          %s\nContexts:      %s\nAuto-approve:  %s\nMemory:        %s\nCPUs:          %s\nCreated:       %s (%s ago)\n",
				ws.Name, orNone(strings.Join(ws.Contexts, ",")), orNone(strings.Join(rules, "; ")), orNone(ws.Memory), orNone(cpus),
				ws.Created.Local().Format("2006-01-02 15:04"), age(ws.Created))

			fmt.Println("\nRepos:")
			rt := newTable("REPO", "MODE", "FOLDER")
			for _, r := range ws.Repos {
				rt.add(r.Source.String(), r.Mode, r.Folder)
			}
			rt.print("<none>")

			fmt.Println("\nFeatures:")
			states := sandboxStates(cmd, m)
			t := newTable("NAME", "SANDBOX", "SESSIONS", "AGE")
			for _, ft := range fts {
				state := sandboxState(states, ft)
				t.add(ft.Name, state, sessionCount(cmd, m, ft, state), age(ft.Created))
			}
			return t.print("<none>")
		},
	}
}

func (a *app) describeFeature() *cobra.Command {
	return &cobra.Command{
		Use:     "feature <name>",
		Aliases: featureAliases,
		Short:   "Show a feature: workspace, folder, sandbox, repos, sessions, pending requests",
		Long: `Show a feature: its workspace, its folder on this machine, its sandbox,
ports, and its repos, sessions and pending repo requests as tables.`,
		Example: `  jm describe feature feature/1`,
		Args:    needArgs("feature name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			ft, err := m.LoadFeature(args[0])
			if err != nil {
				return err
			}
			state := sandboxState(sandboxStates(cmd, m), ft)
			fmt.Printf("Name:      %s\nWorkspace: %s\nFolder:    %s\nSandbox:   %s (%s)\nPorts:     %s\nCreated:   %s (%s ago)\n",
				ft.Name, ft.Workspace, m.FeatureDir(ft.Slug), ft.Sandbox, state, orNone(portList(ft)),
				ft.Created.Local().Format("2006-01-02 15:04"), age(ft.Created))

			fmt.Println("\nRepos:")
			rt := newTable("REPO", "MODE", "FOLDER")
			for _, n := range sortedKeys(ft.Repos) {
				rt.add(ft.Repos[n].Source.String(), ft.Repos[n].Mode, ft.Repos[n].Rel())
			}
			rt.print("<none>")

			fmt.Println("\nSessions:")
			st := newTable("NAME", "READY", "STATUS", "ATTACHED", "AGE")
			if ss, err := m.Sessions(cmd.Context(), ft, state == jm.StateRunning); err == nil {
				for _, s := range ss {
					st.add(s.Name, s.Ready(), s.Status(), yesNo(s.Attached), age(s.Created))
				}
			}
			st.print("<none>")

			m.ImportFileRequests(cmd.Context(), ft)
			fmt.Println("\nPending requests (answer them in jm mcp):")
			pt := newTable("REPO", "MODE", "REASON")
			if pend, _ := m.Requests(ft.Slug, jm.ReqPending); len(pend) > 0 {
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
			if err := a.noScope(cmd); err != nil {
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
			repos, err := m.Offered(cmd.Context(), c, refresh)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: %s\n", firstLine(err))
			}
			for _, r := range repos {
				t.add(r.FullName, r.Source)
			}
			return t.print("<none>")
		},
	}
	c.Flags().BoolVar(&refresh, "refresh", false, "reload the repo list from GitHub/GitLab")
	return c
}

// ---------- delete

func (a *app) cmdDelete() *cobra.Command {
	return group("delete", "Delete a workspace, feature, context, session, repo or host",
		`Delete a workspace, a feature, a context, a session of a feature, or a repo.
Deleting a feature or its clone refuses while there is unsaved work (use
--force); deleting a workspace refuses while it has features.`,
		`  jm delete session main -f feature/1
  jm delete feature feature/1
  jm delete ws shop`,
		a.deleteWS(), a.deleteFeature(), a.deleteCtx(), a.deleteSession(), a.deleteRepo(), a.deleteHost())
}

func (a *app) deleteWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Delete a workspace (refused while it has features)",
		Long: `Delete a workspace: its list of repos and its settings. Your repos are not
touched. Refused while it has features: delete those first with
jm delete feature.`,
		Example: `  jm delete ws shop`,
		Args:    needArgs("workspace name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.RemoveWorkspace(args[0]); err != nil {
				return err
			}
			fmt.Println("workspace", args[0], "deleted")
			return nil
		},
	}
}

func (a *app) deleteFeature() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:     "feature <name>",
		Aliases: featureAliases,
		Short:   "Delete a feature: sandbox, folder, sessions, requests",
		Long: `Delete a feature: its sandbox, its folder with every clone, its sessions
and its repo requests. Refuses while a repo has uncommitted changes or
commits that were not pushed (jm get repo -f <name> shows them); --force
deletes anyway.`,
		Example: `  jm delete feature feature/1
  jm delete feature feature/1 --force`,
		Args: needArgs("feature name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.RemoveFeature(cmd.Context(), args[0], force); err != nil {
				return err
			}
			fmt.Println("feature", args[0], "deleted")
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
			if err := a.noScope(cmd); err != nil {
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
		Use:     "session <name>... -f <feature>",
		Aliases: sessionAliases,
		Short:   "Stop sessions and forget them (they can no longer be resumed)",
		Long: `Stop every process of the sessions and forget them, so they no longer show
in jm get session and cannot be resumed. To only leave a session, press
Ctrl-b d inside it.`,
		Example: `  jm delete session main -f feature/1
  jm delete session review bg -f feature/1`,
		Args: needArgs("session name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			for _, s := range args {
				if err := m.Terminate(cmd.Context(), ft, s); err != nil {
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
		Use:     "repo <repo>... -w <ws> | -f <feature>",
		Aliases: repoAliases,
		Short:   "Remove repos from a workspace, or their clones from a feature",
		Long: `Remove repos, given by full path as jm get repo shows them.

With -w they leave the workspace: new features no longer clone them, and
existing features keep the clones they have. With -f only that feature's
clone is deleted, which is refused while it has uncommitted changes or
unpushed commits (--force deletes anyway); jm sync brings back a repo that
is still in the workspace.`,
		Example: `  jm delete repo ~/code/web -w shop
  jm delete repo github.com/acme/billing -f feature/1`,
		Args: needArgs("repo..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			if (a.ws == "") == (a.feature == "") {
				return usagef(cmd, "pass either -w <workspace> or -f <feature>")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if a.ws != "" {
				ws, err := m.LoadWorkspace(a.ws)
				if err != nil {
					return err
				}
				have := map[string]string{}
				for _, r := range ws.Repos {
					have[r.Source.String()] = r.Folder
				}
				for _, arg := range args {
					src, err := pickRepo(arg, have, "workspace "+ws.Name)
					if err != nil {
						return err
					}
					if err := m.RemoveWorkspaceRepo(ws.Name, src); err != nil {
						return err
					}
					fmt.Printf("repo %s removed from workspace %s\n", src, ws.Name)
				}
				return nil
			}
			ft, err := m.LoadFeature(a.feature)
			if err != nil {
				return err
			}
			folders, err := cloneFolders(ft, args)
			if err != nil {
				return err
			}
			for _, n := range folders {
				src := ft.Repos[n].Source.String()
				if err := m.RemoveRepo(cmd.Context(), ft, n, force); err != nil {
					return err
				}
				fmt.Printf("repo %s removed from feature %s\n", src, ft.Name)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "with -f: remove even with uncommitted or unpushed changes")
	return c
}

// pickRepo finds the repo a full path names among have (full path ->
// folder). A folder name is refused with the full path to use.
func pickRepo(arg string, have map[string]string, where string) (string, error) {
	want := strings.TrimSuffix(expand(arg), "/")
	if _, ok := have[want]; ok {
		return want, nil
	}
	if src, err := jm.ResolveFull(arg, nil); err == nil {
		if _, ok := have[src.String()]; ok {
			return src.String(), nil
		}
	}
	for _, src := range sortedKeys(have) {
		if have[src] == arg {
			return "", fmt.Errorf("%q is not a full repo path: did you mean %s?", arg, src)
		}
	}
	return "", fmt.Errorf("%s has no repo %s (it has: %s)", where, arg, orNone(strings.Join(sortedKeys(have), ", ")))
}

// cloneFolders turns full repo paths into a feature's clone folders.
func cloneFolders(ft *jm.Feature, args []string) ([]string, error) {
	have := map[string]string{}
	for n, e := range ft.Repos {
		have[e.Source.String()] = n
	}
	var out []string
	for _, arg := range args {
		src, err := pickRepo(arg, have, "feature "+ft.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, have[src])
	}
	return out, nil
}

// ---------- add / link / unlink

func (a *app) cmdAdd() *cobra.Command {
	var as string
	var readOnly bool
	add := &cobra.Command{
		Use:     "repo <repo>... -w <ws>",
		Aliases: repoAliases,
		Short:   "Add repos to a workspace, by full path",
		Long: `Add repos to a workspace. New features clone them; existing features get them
with jm sync -f <feature>, so a running agent is not surprised.

A repo is given by its full path: a folder (/home/me/code/api or
~/code/api), github.com/owner/name, or a git URL. Features clone it on a
branch named after the feature (an existing remote branch of that name is
checked out). With --ref they get a shallow read-only reference under _ref/
instead; it is never pushed.`,
		Example: `  # a local checkout and a GitHub repo
  jm add repo ~/code/web github.com/acme/billing -w shop

  # read-only reference in _ref/schemas
  jm add repo github.com/acme/schemas --ref -w shop

  # pick the folder name
  jm add repo gitlab.com/other/api --as api-legacy -w shop`,
		Args: needArgs("repo..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ws, err := a.loadWS(cmd)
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
			for _, ref := range args {
				r, err := m.AddWorkspaceRepo(ws.Name, ref, jm.AddOpts{As: as, Mode: mode})
				if err != nil {
					return err
				}
				fmt.Printf("repo %s added to workspace %s (%s)\n", r.Source, ws.Name, r.Mode)
			}
			if fts, _ := m.WorkspaceFeatures(ws.Name); len(fts) > 0 {
				fmt.Printf("existing features get them with jm sync -f <feature>\n")
			}
			return nil
		},
	}
	add.Flags().StringVar(&as, "as", "", "folder name in the features (default: the repo's own)")
	add.Flags().BoolVar(&readOnly, "ref", false, "read-only shallow reference in _ref/ (never pushed)")
	return group("add", "Add repos to a workspace",
		`Add repos to a workspace.`, `  jm add repo ~/code/api -w shop`, add)
}

func (a *app) cmdLink() *cobra.Command {
	link := &cobra.Command{
		Use:     "ctx <name>... -w <ws>",
		Aliases: ctxAliases,
		Short:   "Link contexts to a workspace",
		Long: `Link contexts to a workspace. Their remotes, local repos and auto-approve
rules apply at once to all its features: agents can request the repos they
offer. A docs folder is only mounted in features created afterwards (sbx
fixes mounts when it creates the sandbox).`,
		Example: `  jm link ctx org -w shop`,
		Args:    needArgs("context name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ws, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			for _, n := range args {
				docs, err := m.LinkContext(ws.Name, n)
				if err != nil {
					return err
				}
				fmt.Printf("context %s linked to %s\n", n, ws.Name)
				if docs {
					fmt.Fprintf(os.Stderr, "note: docs of %s are not mounted in existing features: sbx fixes mounts when the sandbox is created (new features get them)\n", n)
				}
			}
			return nil
		},
	}
	return group("link", "Link a context to a workspace",
		`Link a context to a workspace.`, `  jm link ctx org -w shop`, link)
}

func (a *app) cmdUnlink() *cobra.Command {
	unlink := &cobra.Command{
		Use:     "ctx <name>... -w <ws>",
		Aliases: ctxAliases,
		Short:   "Unlink contexts from a workspace (repos already added stay)",
		Long: `Unlink contexts from a workspace. Repos already added stay; the agent can no
longer request new repos through these contexts.`,
		Example: `  jm unlink ctx org -w shop`,
		Args:    needArgs("context name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ws, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			for _, n := range args {
				if err := m.UnlinkContext(ws.Name, n); err != nil {
					return err
				}
				fmt.Printf("context %s unlinked from %s\n", n, ws.Name)
			}
			return nil
		},
	}
	return group("unlink", "Unlink a context from a workspace",
		`Unlink a context from a workspace.`, `  jm unlink ctx org -w shop`, unlink)
}

// ---------- run / resume / attach

func (a *app) cmdRun() *cobra.Command {
	var o jm.RunOpts
	c := &cobra.Command{
		Use:   "run <session> -f <feature> -- <cmd...>",
		Short: "Start a process in a session (created if needed), then attach",
		Long: `Start a command inside the feature's sandbox as a new window of a session,
then attach to it. The session is created if it does not exist; running
again adds another window. Leave with Ctrl-b d: the processes keep running.

claude gets the token stored with jm auth claude, and starts with a known
conversation id so jm resume can reopen it later.`,
		Example: `  jm run main -f feature/1 -- claude
  jm run review -f feature/1 -- claude --model opus

  # start without attaching
  jm run bg -f feature/1 -d -- claude -p "write tests"

  # a shell inside the repo folder api
  jm run sh -f feature/1 --dir api -- bash`,
		Args: func(cmd *cobra.Command, args []string) error {
			dash := cmd.ArgsLenAtDash()
			switch {
			case dash == 0 || len(args) == 0:
				return usagef(cmd, "missing session name")
			case dash < 0:
				return usagef(cmd, "missing command: put it after --, e.g. jm run %s -f <feature> -- claude", args[0])
			case dash > 1:
				return usagef(cmd, "unexpected argument %q before --", args[1])
			case len(args) == 1:
				return usagef(cmd, "missing command after --")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			return m.Run(cmd.Context(), ft, args[0], args[1:], o)
		},
	}
	c.Flags().BoolVarP(&o.Detach, "detach", "d", false, "start without attaching")
	c.Flags().StringVar(&o.Dir, "dir", "", "start in this folder of the feature (e.g. a repo)")
	return c
}

func (a *app) cmdResume() *cobra.Command {
	var detach bool
	c := &cobra.Command{
		Use:   "resume <session> -f <feature>",
		Short: "Reopen a closed session: restart its exited windows, then attach",
		Long: `Reopen a closed session: one whose processes have exited, or whose sandbox
was stopped (STATUS exited, or READY below total, in jm get session).
Its exited windows are restarted, then you are attached. Claude windows
reopen their own conversation (claude --resume <id>); other commands run
again as they were started. Windows still running are left alone.

For a session that is fully running there is nothing to resume: use
jm attach.`,
		Example: `  jm resume main -f feature/1
  jm resume main -f feature/1 -d`,
		Args: needArgs("session name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			return m.Resume(cmd.Context(), ft, args[0], detach)
		},
	}
	c.Flags().BoolVarP(&detach, "detach", "d", false, "restart without attaching")
	return c
}

func (a *app) cmdAttach() *cobra.Command {
	var window string
	c := &cobra.Command{
		Use:   "attach <session> -f <feature>",
		Short: "Attach your terminal to a running session (closed: jm resume)",
		Long: `Attach your terminal to a running session. Leave again with Ctrl-b d; the
processes keep running. For a session that has exited, use jm resume.
Sessions: jm get session -f <feature>.`,
		Example: `  jm attach main -f feature/1

  # open at the second window of the session
  jm attach main -f feature/1 --window 2`,
		Args: needArgs("session name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			if pend, _ := m.Requests(ft.Slug, jm.ReqPending); len(pend) > 0 {
				fmt.Fprintf(os.Stderr, "note: %d pending repo request(s); answer them in jm mcp\n", len(pend))
				time.Sleep(time.Second)
			}
			return m.Attach(cmd.Context(), ft, args[0], window)
		},
	}
	c.Flags().StringVar(&window, "window", "", "window number inside the session")
	return c
}

// ---------- diff / push / sync

func (a *app) cmdDiff() *cobra.Command {
	return &cobra.Command{
		Use:   "diff -f <feature>",
		Short: "Show the combined diff of all repos since their branch started",
		Long: `Show one diff across all repos of a feature: every change since the
feature branch started, committed or not, including new files. Paths are
prefixed with the repo folder. Needs the sandbox running.`,
		Example: `  jm diff -f feature/1
  jm diff -f feature/1 | less -R`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			return m.Diff(cmd.Context(), ft)
		},
	}
}

func (a *app) cmdPush() *cobra.Command {
	var o jm.PushOpts
	c := &cobra.Command{
		Use:   "push -f <feature> [repo...]",
		Short: "Push branch <feature> of every repo back to its source (all or nothing)",
		Long: `Push the feature branch of every repo (or only of those given by full path) to
where it came from: the remote for cloned repos, your local checkout for
local repos (--upstream pushes to that checkout's origin instead).

All or nothing: if any repo has uncommitted changes or fails a check, no
repo is pushed. --pr opens a pull/merge request per repo with gh or glab,
each linking the others.`,
		Example: `  jm push -f feature/1
  jm push -f feature/1 --pr

  # only one repo, to the origin of the local checkout
  jm push -f feature/1 ~/code/api --upstream`,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			if o.Only, err = cloneFolders(ft, args); err != nil {
				return err
			}
			res, err := m.Push(cmd.Context(), ft, o)
			failed := false
			for _, r := range res {
				repo := ft.Repos[r.Repo].Source.String()
				switch {
				case r.Err != nil:
					failed = true
					fmt.Printf("✗ %s: %v\n", repo, r.Err)
				case r.Note != "":
					line := fmt.Sprintf("- %s: %s", repo, r.Note)
					if r.PR != "" {
						line += "  " + r.PR
					}
					fmt.Println(line)
				default:
					line := fmt.Sprintf("✓ %s: %s → %s", repo, short(r.Commit), r.Target)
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
		Use:   "sync -f <feature> [repo...]",
		Short: "Clone new workspace repos into a feature and fetch the latest upstream commits",
		Long: `Clone the workspace repos the feature does not have yet (added after it was
created), then fetch the latest commits of each repo's source and hand them
to the sandbox, where they appear as origin/* (the sandbox itself has no git credentials).
Your branch is not changed: merge or rebase inside the sandbox. With repos
given by full path, only those are fetched and nothing is cloned.`,
		Example: `  jm sync -f feature/1
  jm sync -f feature/1 github.com/acme/api`,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			names, err := cloneFolders(ft, args)
			if err != nil {
				return err
			}
			res, err := m.Sync(cmd.Context(), ft, names)
			for _, r := range res.Cloned {
				fmt.Println("cloned", r)
			}
			for _, r := range res.Synced {
				fmt.Println("synced", r)
			}
			return err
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
project can keep its own contexts, workspaces and features.`,
		Example: `  jm init
  jm init ~/projects/acme`,
		Args: optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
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

func sandboxStates(cmd *cobra.Command, m *jm.Manager) map[string]string {
	states, err := m.Engine.List(cmd.Context())
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: sbx ls:", firstLine(err))
	}
	return states
}

func sandboxState(states map[string]string, ft *jm.Feature) string {
	if s, ok := states[ft.Sandbox]; ok {
		return s
	}
	return jm.StateMissing
}

// sessionCount is running/total sessions.
func sessionCount(cmd *cobra.Command, m *jm.Manager, ft *jm.Feature, state string) string {
	ss, _ := m.Sessions(cmd.Context(), ft, state == jm.StateRunning)
	running := 0
	for _, s := range ss {
		if s.Running > 0 {
			running++
		}
	}
	return fmt.Sprintf("%d/%d", running, len(ss))
}

func portList(ft *jm.Feature) string {
	var ports []string
	for _, p := range ft.Ports {
		ports = append(ports, fmt.Sprintf("%d:%d", p.Sandbox, p.Host))
	}
	return strings.Join(ports, ",")
}

func pendingCount(m *jm.Manager, ft *jm.Feature) int {
	pend, _ := m.Requests(ft.Slug, jm.ReqPending)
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
