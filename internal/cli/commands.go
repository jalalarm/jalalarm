package cli

import (
	"context"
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
	return group("create", "Create a workspace, a feature, a context, an image, a project, a swimlane or a task",
		`Create a workspace (a group of features), a feature in it (a sandbox plus a
branch in a clone of each of its repos), a context (where agents can get more
repos, and docs), an image (what sandboxes are made from), or a project (a kanban
board) with its swimlanes and tasks.`,
		`  jm create ws shop -c org
  jm create feature feature/1 -w shop -r ~/code/api -r github.com/acme/web
  jm create ctx org --server gl.company.com --type gitlab --local-root ~/code`,
		a.createWS(), a.createFeature(), a.createCtx(), a.createImage(),
		a.createProject(), a.createSwimlane(), a.createTask())
}

func (a *app) cmdSet() *cobra.Command {
	return group("set", "Change a context, an image, request rules, a project, a swimlane or a task",
		`Change a context, an image, request rules, a project, a swimlane or a task. Only the flags you give change.`,
		`  jm set ctx org --local ~/code/web
  jm set task 3 --status test`,
		a.setCtx(), a.setImage(), a.setRules(), a.setProject(), a.setSwimlane(), a.setTask())
}

func (a *app) createWS() *cobra.Command {
	var contexts []string
	c := &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Create a workspace: a group of features sharing contexts",
		Long: `Create a workspace. It groups features and links the contexts that say
where their agents can request repos from. Repos belong to features: give
them with -r on jm create feature.`,
		Example: `  jm create ws shop -c org`,
		Args:    needArgs("workspace name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			ws, err := m.NewWorkspace(args[0], contexts)
			if err != nil {
				return err
			}
			fmt.Printf("workspace %s created\nnext: jm create feature <branch> -w %s -r <repo>\n", ws.Name, ws.Name)
			return nil
		},
	}
	c.Flags().StringArrayVarP(&contexts, "context", "c", nil, "context to link (repeatable)")
	return c
}

func (a *app) createFeature() *cobra.Command {
	var o jm.NewOpts
	c := &cobra.Command{
		Use:     "feature <name> -w <ws>",
		Aliases: featureAliases,
		Short:   "Create a feature: a sandbox plus branch <name> in a clone of each repo",
		Long: `Create a feature in a workspace: an sbx sandbox and a folder with a clone of
each repo given with -r, on a branch named after the feature. Repos given
with --read are read-only references under _ref/ instead.

Repos are given by full path: a folder (/home/me/code/api or ~/code/api),
github.com/owner/name, or a git URL. Add more later with jm add repo.

The sandbox gets no ssh keys or git credentials. The agent can ask for more
repos, which you approve in jm mcp. Feature names are unique in a home, so
other commands need only -f <name>.`,
		Example: `  jm create feature feature/1 -w shop -r ~/code/api -r github.com/acme/web

  # publish port 3000 of the sandbox, and use the codex image
  jm create feature feature/1 -w shop -r ~/code/api -p 3000 --agent codex

  # use an image of your own (jm create image)
  jm create feature feature/1 -w shop --image go`,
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
	fl.StringArrayVarP(&o.Repos, "repo", "r", nil, "repo to clone, by full path: folder, github.com/owner/name or git URL (repeatable)")
	fl.StringArrayVar(&o.ReadRepos, "read", nil, "repo to clone as a read-only reference under _ref/, by full path (repeatable)")
	fl.IntSliceVarP(&o.Ports, "publish", "p", nil, "sandbox port to publish on a free host port (repeatable)")
	fl.StringVar(&o.Agent, "agent", "", "agent whose stock image to use: claude (default), codex, shell, ...")
	fl.StringVar(&o.Image, "image", "", "image to make the sandbox from, see jm get image (instead of --agent)")
	fl.BoolVar(&o.AllowSSHAgent, "allow-ssh-agent", false, "allow sbx to forward your ssh-agent (not recommended)")
	return c
}

// ctxFlags are the settings of a context, shared by create ctx and set ctx.
type ctxFlags struct {
	prompt, policy, sshKey, serverType string
	servers                            []string
	archived, clearServers             bool // archived: for all servers
	docs                               []string
	local, localRoots                  []string
	localDepth                         int
	clearLocal                         bool
}

func (cf *ctxFlags) bind(fl *pflag.FlagSet) {
	fl.StringArrayVar(&cf.servers, "server", nil, "add a Git server, e.g. gl.company.com for every repo you are a member of, or gl.company.com/team for one group (repeatable)")
	fl.StringVar(&cf.serverType, "type", "", "gitlab or github: what the --server is (default: whichever of glab and gh is logged in to it)")
	fl.BoolVar(&cf.archived, "archived", false, "offer archived repos of all servers too; --archived=false turns it off")
	fl.BoolVar(&cf.clearServers, "clear-servers", false, "remove all servers first")
	fl.StringArrayVar(&cf.local, "local", nil, "add a local git repo, requested by folder name (repeatable)")
	fl.StringArrayVar(&cf.localRoots, "local-root", nil, "add a local folder with multiple repos: each git repo inside is offered, see --local-depth (repeatable)")
	fl.IntVar(&cf.localDepth, "local-depth", jm.DefaultLocalDepth, "how many levels deep to look for git repos in each --local-root, 1 to 10; 1 is directly inside")
	fl.BoolVar(&cf.clearLocal, "clear-local", false, "remove all local repos and roots first")
	fl.StringArrayVar(&cf.docs, "docs", nil, "docs folder, mounted read-only under /ctx/<name> in new features (repeatable; replaces the list)")
	fl.StringVar(&cf.sshKey, "ssh-key", "", "ssh key for host git on this context's repos")
	fl.StringVar(&cf.prompt, "prompt", "", "where agents find what, e.g. which docs to read and which repo to ask for; written to CLAUDE.md and AGENTS.md of every feature of linked workspaces")
	fl.StringVar(&cf.policy, "policy", "", "sbx network policy name (informational)")
}

// apply writes the flags that were given onto c; the others stay as they are.
func (cf *ctxFlags) apply(ctx context.Context, m *jm.Manager, c *jm.Context, f *pflag.FlagSet) error {
	if f.Changed("docs") {
		c.Docs = nil
		for _, d := range cf.docs {
			if d != "" { // --docs "" empties the list
				c.Docs = append(c.Docs, expand(d))
			}
		}
	}
	if cf.serverType != "" && cf.serverType != "gitlab" && cf.serverType != "github" {
		return fmt.Errorf("--type must be gitlab or github, not %q", cf.serverType)
	}
	if cf.serverType != "" && len(cf.servers) == 0 {
		return fmt.Errorf("--type goes with --server")
	}
	if f.Changed("archived") {
		c.Archived = cf.archived
	}
	if cf.clearServers {
		c.Servers = nil
	}
	for _, addr := range cf.servers {
		s, err := jm.ParseServer(addr)
		if err != nil {
			return err
		}
		if s.Type == "" {
			s.Type = cf.serverType
		}
		if s.Type == "" {
			s.Type = m.ServerLogin(ctx, s.Host, "", false).Type
		}
		if s.Type == "" {
			return fmt.Errorf("is %s GitLab or GitHub? Add --type gitlab or --type github", s.Host)
		}
		c.Servers = append(c.Servers, s)
	}
	if cf.clearLocal {
		c.Local, c.LocalRoots = nil, nil
	}
	c.Local = appendUnique(c.Local, cf.local...)
	c.LocalRoots = appendUnique(c.LocalRoots, cf.localRoots...)
	if f.Changed("local-depth") {
		if cf.localDepth < 1 {
			return fmt.Errorf("--local-depth must be 1 to 10, not %d", cf.localDepth)
		}
		c.LocalDepth = cf.localDepth
	}
	if f.Changed("prompt") {
		c.Prompt = cf.prompt
	}
	if f.Changed("policy") {
		c.Policy = cf.policy
	}
	if f.Changed("ssh-key") {
		c.SSHKey = expand(cf.sshKey)
	}
	return nil
}

// serverNotes says how to log in to the servers of a context that need it.
func serverNotes(ctx context.Context, m *jm.Manager, c *jm.Context) {
	for _, s := range c.Servers {
		if p := m.ServerLogin(ctx, s.Host, s.Type, false).Problem(); p != "" {
			fmt.Fprintln(os.Stderr, "note:", p)
		}
	}
}

func (a *app) createCtx() *cobra.Command {
	var cf ctxFlags
	c := &cobra.Command{
		Use:     "ctx <name>",
		Aliases: ctxAliases,
		Short:   "Create a context: where repos come from, and docs",
		Long: `Create a context. A context says where repos come from: Git servers with
--server, local checkouts with --local and --local-root. It also says which
docs folders and instructions (--prompt) agents get. Link it to workspaces with -c on jm create ws, or
with jm link ctx. Change it later with jm set ctx.

jm stores no logins. For a GitLab server it uses glab, for a GitHub server gh:
log in once with glab auth login --hostname <server>, or gh auth login
--hostname <server>. jm then lists, clones, fetches and pushes repos and opens
pull requests with that login. Without it, git clones over ssh.`,
		Example: `  # every repo you are a member of on the company's GitLab
  jm create ctx company --server gl.company.com --type gitlab

  # only the repos of one group
  jm create ctx team --server gl.company.com/team --type gitlab

  # local checkouts: one repo, and every git repo in ~/work
  jm create ctx org --local ~/code/api --local-root ~/work

  # only repos directly inside ~/work, not in nested folders
  jm create ctx org --local-root ~/work --local-depth 1

  # read-only docs for agents
  jm create ctx org --docs ~/acme-docs`,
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
			if err := cf.apply(cmd.Context(), m, ctx, cmd.Flags()); err != nil {
				return err
			}
			if err := m.SaveContext(ctx); err != nil {
				return err
			}
			fmt.Printf("context %s created; link it with jm create ws <name> -c %s, or jm link ctx %s -w <ws>\n", ctx.Name, ctx.Name, ctx.Name)
			serverNotes(cmd.Context(), m, ctx)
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
		Long: `Change a context. Only the flags you give change. --server, --local and
--local-root add to their lists (--clear-servers and --clear-local empty them
first). Workspaces that link
the context see the change at once, except a new --docs folder, which only new
features mount.`,
		Example: `  # offer one more local repo
  jm set ctx org --local ~/code/web

  # tell its agents where to find what
  jm set ctx org --prompt "API contracts: get the team/api-specs repo. Architecture: read the docs folder."

  # replace the local repos with every git repo inside ~/code
  jm set ctx org --clear-local --local-root ~/code`,
		Args: needArgs("context name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			if cmd.Flags().NFlag() == 0 {
				return usagef(cmd, "nothing to change: give flags, e.g. --server or --local")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			ctx, err := m.Home.LoadContext(args[0])
			if err != nil {
				return err
			}
			if err := cf.apply(cmd.Context(), m, ctx, cmd.Flags()); err != nil {
				return err
			}
			if err := m.SaveContext(ctx); err != nil {
				return err
			}
			fmt.Println("context", ctx.Name, "updated")
			if len(cf.servers) > 0 {
				serverNotes(cmd.Context(), m, ctx)
			}
			return nil
		},
	}
	cf.bind(c.Flags())
	return c
}

// ---------- get (always a table)

func (a *app) cmdGet() *cobra.Command {
	return group("get", "List workspaces, features, contexts, sessions, repos, sandboxes, images, rules, manager agents, projects or tasks as a table",
		`List workspaces, features, contexts, sessions, repos, sandboxes, images, request
rules, manager agents, projects or tasks as a table.
-w limits features, sessions, repos and sandboxes to one workspace, -f limits
sessions, repos and sandboxes to one feature.`,
		`  jm get ws
  jm get feature -w shop
  jm get session
  jm get repo -f feature/1`,
		a.getWS(), a.getFeatures(), a.getCtx(), a.getSessions(), a.getRepos(), a.getSandboxes(), a.getImages(), a.getRules(), a.getManagers(),
		a.getProjects(), a.getTasks())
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
		Long: `List workspaces, or one by name, with the contexts and number of features
of each. Details: jm describe ws <name>.`,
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
			t := newTable("NAME", "CONTEXTS", "FEATURES", "AGE")
			for _, ws := range all {
				fts, err := m.WorkspaceFeatures(ws.Name)
				if err != nil {
					return err
				}
				t.add(ws.Name, strings.Join(ws.Contexts, ","), fmt.Sprint(len(fts)), age(ws.Created))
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
		Short:   "List contexts, one row per server, local repo, folder, rule and linked workspace",
		Long: `List contexts, or one by name, with a row for each thing a context holds.

TYPE is one of: prompt, server, archived, local, local-root, local-depth, docs,
auto-approve, auto-approve-read, auto-deny, ssh-key, policy, memory, cpus,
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
		Use:     "repo [-f <feature> | -w <ws>]",
		Aliases: repoAliases,
		Short:   "List the repos of features, with git status for one with -f",
		Long: `List the repos of all features, or of those in one workspace with -w. With
-f, list the repos of one feature with their git status.

MODE is write (cloned on the feature's branch) or read (a read-only
reference in _ref/). FOLDER is the clone's folder in the feature. COMMITS is
the number of commits since the branch started, UNCOMMITTED the number of
changed files, PUSHED whether jm push sent the latest commit. Git columns
need the sandbox running: for a stopped one they show <unknown>.`,
		Example: `  jm get repo -w shop
  jm get repo -f feature/1`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			fts, err := a.scopeFeatures(m)
			if err != nil {
				return err
			}
			if a.feature != "" {
				return a.getClones(cmd, m, fts[0])
			}
			t := newTable("FEATURE", "REPO", "MODE", "FOLDER")
			for _, ft := range fts {
				for _, n := range sortedKeys(ft.Repos) {
					e := ft.Repos[n]
					t.add(ft.Name, e.Source.String(), e.Mode, e.Rel())
				}
			}
			return t.print("No repos found" + a.inScope() + ".")
		},
	}
}

func (a *app) getClones(cmd *cobra.Command, m *jm.Manager, ft *jm.Feature) error {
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
	return group("describe", "Show everything about one workspace, feature, context, sandbox, project or task",
		`Show everything about one workspace, feature, context, sandbox, project or task:
where it lives, what it holds, and for a context every repo it offers.`,
		`  jm describe ws shop
  jm describe feature feature/1
  jm describe ctx org`,
		a.describeWS(), a.describeFeature(), a.describeCtx(), a.describeSandbox(),
		a.describeProject(), a.describeTask())
}

func (a *app) describeWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Show a workspace: contexts and features",
		Long:    `Show a workspace: its linked contexts, and its features as a table.`,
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
			fmt.Printf("Name:      %s\nContexts:  %s\nCreated:   %s (%s ago)\n",
				ws.Name, orNone(strings.Join(ws.Contexts, ",")), ws.Created.Local().Format("2006-01-02 15:04"), age(ws.Created))
			if len(rules) > 0 {
				fmt.Printf("Added without asking: %s\n", strings.Join(rules, "; "))
			}
			if len(ws.AutoDeny) > 0 {
				fmt.Printf("Denied without asking: %s\n", strings.Join(ws.AutoDeny, ","))
			}

			fmt.Println("\nFeatures:")
			states := sandboxStates(cmd, m)
			t := newTable("NAME", "SANDBOX", "REPOS", "SESSIONS", "AGE")
			for _, ft := range fts {
				state := sandboxState(states, ft)
				t.add(ft.Name, state, fmt.Sprint(len(ft.Repos)), sessionCount(cmd, m, ft, state), age(ft.Created))
			}
			return t.print("<none>")
		},
	}
}

func (a *app) describeFeature() *cobra.Command {
	return &cobra.Command{
		Use:     "feature <name>",
		Aliases: featureAliases,
		Short:   "Show a feature: workspace, folder, sandbox, repos, merge requests, sessions, pending requests",
		Long: `Show a feature: its workspace, its folder on this machine, its sandbox,
ports, and its repos, the pull or merge requests opened by jm push --pr,
sessions and pending repo requests as tables.`,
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

			fmt.Println("\nMerge requests:")
			mt := newTable("REPO", "LINK")
			for _, n := range sortedKeys(ft.Repos) {
				if e := ft.Repos[n]; e.PR != "" {
					mt.add(e.Source.String(), e.PR)
				}
			}
			mt.print("<none>")

			fmt.Println("\nSessions:")
			st := newTable("NAME", "READY", "STATUS", "ATTACHED", "AGE")
			if ss, err := m.Sessions(cmd.Context(), ft, state == jm.StateRunning); err == nil {
				for _, s := range ss {
					st.add(s.Name, s.Ready(), s.Status(), yesNo(s.Attached), age(s.Created))
				}
			}
			st.print("<none>")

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
the local repos and git repos in its --local-root folders, then the repos of its
servers (cached for an hour; --refresh reloads them).`,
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
			maxAge := time.Hour
			if refresh {
				maxAge = 0
			}
			repos, failed := m.Offered(cmd.Context(), c, maxAge)
			for _, st := range failed {
				fmt.Fprintln(os.Stderr, "warning:", st.Problem())
			}
			for _, r := range repos {
				name := r.FullName
				if r.Archived {
					name += " (archived)"
				}
				t.add(name, r.Source)
			}
			return t.print("<none>")
		},
	}
	c.Flags().BoolVar(&refresh, "refresh", false, "reload the repo lists from the servers")
	return c
}

// ---------- delete

func (a *app) cmdDelete() *cobra.Command {
	return group("delete", "Delete a workspace, feature, context, session, repo, image, manager agent, project, swimlane, task or leftover sandbox",
		`Delete a workspace, a feature, a context, a session of a feature, a repo, an image, a
manager agent, a project, a swimlane, a task, or a sandbox whose feature is gone.
Deleting a feature or its clone refuses while there is unsaved work (use
--force); deleting a workspace refuses while it has features.`,
		`  jm delete session main -f feature/1
  jm delete feature feature/1
  jm delete ws shop`,
		a.deleteWS(), a.deleteFeature(), a.deleteCtx(), a.deleteSession(), a.deleteRepo(), a.deleteSandbox(), a.deleteImage(), a.deleteManager(),
		a.deleteProject(), a.deleteSwimlane(), a.deleteTask())
}

func (a *app) deleteWS() *cobra.Command {
	return &cobra.Command{
		Use:     "ws <name>",
		Aliases: wsAliases,
		Short:   "Delete a workspace (refused while it has features)",
		Long: `Delete a workspace. Its contexts and your repos are not touched. Refused while it has features: delete those first with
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
		Use:     "repo <repo>... -f <feature>",
		Aliases: repoAliases,
		Short:   "Delete repos from a feature",
		Long: `Delete a feature's clones of repos, given by full path as jm get repo shows
them. Refused while a clone has uncommitted changes or unpushed commits
(--force deletes anyway). The source repos are not touched.`,
		Example: `  jm delete repo ~/code/web github.com/acme/billing -f feature/1`,
		Args:    needArgs("repo..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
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
				fmt.Printf("repo %s deleted from feature %s\n", src, ft.Name)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "delete even with uncommitted or unpushed changes")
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
		Use:     "repo <repo>... -f <feature>",
		Aliases: repoAliases,
		Short:   "Clone more repos into a feature, by full path",
		Long: `Clone more repos into a feature; a running agent sees them at once.

A repo is given by its full path: a folder (/home/me/code/api or
~/code/api), github.com/owner/name, or a git URL. It is cloned on a branch
named after the feature (an existing remote branch of that name is checked
out). With --ref it is a shallow read-only reference under _ref/ instead,
which is never pushed.`,
		Example: `  # a local checkout and a GitHub repo
  jm add repo ~/code/web github.com/acme/billing -f feature/1

  # read-only reference in _ref/schemas
  jm add repo github.com/acme/schemas --ref -f feature/1

  # pick the folder name
  jm add repo gitlab.com/other/api --as api-legacy -f feature/1`,
		Args: needArgs("repo..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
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
				r, err := m.AddFullRepo(cmd.Context(), ft, ref, jm.AddOpts{As: as, Mode: mode})
				if err != nil {
					return err
				}
				fmt.Printf("repo %s added to feature %s (%s)\n", r.Source, ft.Name, r.Mode)
			}
			return nil
		},
	}
	add.Flags().StringVar(&as, "as", "", "folder name in the feature (default: the repo's own)")
	add.Flags().BoolVar(&readOnly, "ref", false, "read-only shallow reference in _ref/ (never pushed)")
	return group("add", "Add repos to a feature",
		`Add repos to a feature.`, `  jm add repo ~/code/api -f feature/1`, add)
}

func (a *app) cmdLink() *cobra.Command {
	link := &cobra.Command{
		Use:     "ctx <name>... -w <ws>",
		Aliases: ctxAliases,
		Short:   "Link contexts to a workspace",
		Long: `Link contexts to a workspace. Agents of all its features can at once
request the repos they offer. A docs folder is only mounted in features created afterwards (sbx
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
conversation id so jm resume can reopen it later.

--task starts claude or codex on a task of a project: it gets the task, its
swimlane and column as its first message, and moves the task while it works.
For that, the app or jm mcp must be running.`,
		Example: `  jm run main -f feature/1 -- claude
  jm run review -f feature/1 -- claude --model opus

  # start without attaching
  jm run bg -f feature/1 -d -- claude -p "write tests"

  # work on task 3 of a project
  jm run task-3 -f feature/1 --task 3 -- claude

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
	c.Flags().Int64Var(&o.Task, "task", 0, "number of the project's task to work on (claude and codex)")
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

// ---------- diff / push / fetch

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
		Short: "Push branch <feature> of every repo back to its source",
		Long: `Push the feature branch of every repo (or only of those given by full path) to
where it came from: the remote for cloned repos, your local checkout for
local repos. With --upstream, local repos are then pushed to their origin too.

Only commits are pushed: uncommitted changes stay in the sandbox, and repos
without new commits are skipped. --pr opens a pull/merge request per repo with gh or glab,
each linking the others.`,
		Example: `  jm push -f feature/1
  jm push -f feature/1 --pr

  # only one repo: to the local checkout, then to its origin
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
				return fmt.Errorf("some repos failed to push")
			}
			return nil
		},
	}
	c.Flags().BoolVar(&o.PR, "pr", false, "open a PR/MR per repo (gh/glab), linked to each other")
	c.Flags().BoolVar(&o.Upstream, "upstream", false, "push local repos to the local repo and then to its origin")
	c.Flags().BoolVar(&o.ForcePush, "force-push", false, "allow non-fast-forward (force-with-lease)")
	return c
}

func (a *app) cmdFetch() *cobra.Command {
	return &cobra.Command{
		Use:   "fetch -f <feature> [repo...]",
		Short: "Bring the latest upstream commits into the feature's repos",
		Long: `Fetch the latest commits of each repo's source and hand them to the sandbox,
where they appear as origin/* (the sandbox itself has no git credentials).
Your branch is not changed: merge or rebase inside the sandbox. Repos are
given by full path; without any, all are fetched.`,
		Example: `  jm fetch -f feature/1
  jm fetch -f feature/1 github.com/acme/api`,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ft, err := a.loadFeature(cmd)
			if err != nil {
				return err
			}
			names, err := cloneFolders(ft, args)
			if err != nil {
				return err
			}
			fetched, err := m.Fetch(cmd.Context(), ft, names)
			for _, r := range fetched {
				fmt.Println("fetched", r)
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
