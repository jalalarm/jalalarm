// Package cli is the jm command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

type app struct {
	homeFlag string
	ws       string
	feature  string
	mgr      *jm.Manager
}

func (a *app) manager() (*jm.Manager, error) {
	if a.mgr != nil {
		return a.mgr, nil
	}
	cwd, _ := os.Getwd()
	h, err := jm.ResolveHome(a.homeFlag, cwd)
	if err != nil {
		return nil, err
	}
	r := jm.ExecRunner{}
	a.mgr = &jm.Manager{Home: h, Engine: jm.Sbx{R: r}, R: r, Out: os.Stderr}
	return a.mgr, nil
}

// loadWS loads the manager and the workspace named by -w, which is required:
// jm has no default workspace.
func (a *app) loadWS(cmd *cobra.Command) (*jm.Manager, *jm.Workspace, error) {
	if a.feature != "" {
		return nil, nil, usagef(cmd, "%s does not take -f; name the workspace with -w", cmd.CommandPath())
	}
	if a.ws == "" {
		return nil, nil, usagef(cmd, "missing workspace: pass -w <name> (list them with jm get ws)")
	}
	m, err := a.manager()
	if err != nil {
		return nil, nil, err
	}
	ws, err := m.LoadWorkspace(a.ws)
	return m, ws, err
}

// loadFeature is loadWS for commands on the feature named by -f.
func (a *app) loadFeature(cmd *cobra.Command) (*jm.Manager, *jm.Feature, error) {
	if a.ws != "" {
		return nil, nil, usagef(cmd, "%s does not take -w; name the feature with -f", cmd.CommandPath())
	}
	if a.feature == "" {
		return nil, nil, usagef(cmd, "missing feature: pass -f <name> (list them with jm get feature)")
	}
	m, err := a.manager()
	if err != nil {
		return nil, nil, err
	}
	ft, err := m.LoadFeature(a.feature)
	return m, ft, err
}

// noScope refuses -w and -f on commands that name their object as an argument.
func (a *app) noScope(cmd *cobra.Command) error {
	for flag, v := range map[string]string{"-w": a.ws, "-f": a.feature} {
		if v != "" {
			return usagef(cmd, "%s does not take %s", cmd.CommandPath(), flag)
		}
	}
	return nil
}

// helpSections is the root help, grouped by object type. Each entry is a
// command path; its usage line and description come from the command itself.
var helpSections = []struct {
	title string
	cmds  []string
}{
	{"Workspaces (a group of features sharing contexts)", []string{"create ws", "get ws", "describe ws", "delete ws"}},
	{"Features (a sandbox plus a branch in a clone of each repo)", []string{"create feature", "get feature", "describe feature", "delete feature"}},
	{"Projects (kanban boards whose tasks agents work on)", []string{"create project", "create swimlane", "create task", "set project", "set swimlane", "set task",
		"get project", "get task", "describe project", "describe task", "delete project", "delete swimlane", "delete task"}},
	{"Repos of a feature", []string{"add repo", "get repo", "delete repo", "diff", "push", "fetch"}},
	{"Sessions (processes like claude inside a feature)", []string{"run", "attach", "resume", "get session", "delete session"}},
	{"Sandboxes (one per feature)", []string{"get sandbox", "describe sandbox", "start", "stop", "delete sandbox"}},
	{"Images (what sandboxes are made from)", []string{"create image", "set image", "get image", "delete image"}},
	{"Contexts (where repos come from, and docs)", []string{"create ctx", "set ctx", "get ctx", "describe ctx", "delete ctx", "link ctx", "unlink ctx"}},
	{"Request rules (which repos agents get without asking you)", []string{"get rules", "set rules"}},
	{"Management (an agent that uses jm for you)", []string{"manage", "get manager", "delete manager"}},
	{"Setup", []string{"mcp", "auth claude", "auth codex", "auth status", "init", "cache prune", "cache path"}},
}

func rootHelp(root *cobra.Command) {
	w := os.Stdout
	fmt.Fprintln(w, `jm runs Claude/Codex agents in sandboxes (sbx) across many repos.

Commands are jm <verb> <type> [name] [flags], like kubectl. There are no
defaults: commands name their workspace with -w or their feature with -f.
Repos are always given by full path.`)
	for _, sec := range helpSections {
		fmt.Fprintf(w, "\n%s:\n", sec.title)
		for _, path := range sec.cmds {
			c, _, err := root.Find(strings.Fields(path))
			if err != nil || c == root {
				continue
			}
			use := strings.TrimSuffix(strings.TrimPrefix(c.UseLine(), "jm "), " [flags]")
			fmt.Fprintf(w, "  %-34s %s\n", use, c.Short)
		}
	}
	fmt.Fprintf(w, "\nGlobal flags:\n%s\n", root.PersistentFlags().FlagUsages())
	fmt.Fprintln(w, "Run 'jm <command> --help' for details and examples, e.g. jm run --help.")
}

// Main runs jm and returns the exit code.
func Main(args []string) int {
	a := &app{}
	root := newRoot(a)
	root.SetArgs(args)
	if err := root.ExecuteContext(context.Background()); err != nil {
		var ue *usageError
		if errors.As(err, &ue) {
			printUsageError(ue)
			return 1
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

// printUsageError shows a wrong call the way kubectl does: the error, the
// usage line, the examples, and where to read more.
func printUsageError(e *usageError) {
	c := e.cmd
	fmt.Fprintf(os.Stderr, "error: %s\n\nUsage:\n  %s\n", e.msg, strings.TrimSuffix(c.UseLine(), " [flags]"))
	if c.HasAvailableSubCommands() {
		label := "Commands"
		if strings.Contains(c.Use, "<type>") {
			label = "Types"
		}
		fmt.Fprintf(os.Stderr, "\n%s:\n", label)
		for _, s := range c.Commands() {
			if s.IsAvailableCommand() {
				fmt.Fprintf(os.Stderr, "  %-10s %s\n", s.Name(), s.Short)
			}
		}
	}
	if c.Example != "" {
		fmt.Fprintf(os.Stderr, "\nExamples:\n%s\n", c.Example)
	}
	fmt.Fprintf(os.Stderr, "\nSee 'jm %s --help' for all options.\n", strings.TrimPrefix(c.CommandPath(), "jm "))
}

// newRoot builds the command tree.
func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:           "jm",
		Short:         "Run Claude/Codex agents in sandboxes across many repos",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       jm.Version,
	}
	pf := root.PersistentFlags()
	pf.StringVarP(&a.ws, "workspace", "w", "", "workspace that contexts and features belong to")
	pf.StringVarP(&a.feature, "feature", "f", "", "feature that sessions and repos belong to")
	pf.StringVar(&a.homeFlag, "home", "", "jalalarm home (default: $JALALARM_HOME, nearest .jalalarm/, ~/.jalalarm)")

	root.AddCommand(
		a.cmdCreate(), a.cmdSet(), a.cmdGet(), a.cmdDescribe(), a.cmdDelete(), a.cmdAdd(),
		a.cmdLink(), a.cmdUnlink(), a.cmdStart(), a.cmdStop(), a.cmdRun(), a.cmdResume(), a.cmdAttach(),
		a.cmdDiff(), a.cmdPush(), a.cmdFetch(), a.cmdManage(),
		a.cmdMCP(), a.cmdAuth(), a.cmdInit(), a.cmdCache(),
	)
	defaultHelp := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, args []string) {
		if c == root {
			rootHelp(root)
			return
		}
		defaultHelp(c, args)
	})
	root.SetHelpCommand(&cobra.Command{Hidden: true})
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error { return &usageError{cmd: c, msg: err.Error()} })
	return root
}
