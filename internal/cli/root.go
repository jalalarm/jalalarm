// Package cli is the jm command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	{"Workspaces (a set of repos and the features that clone them)", []string{"create ws", "get ws", "describe ws", "delete ws"}},
	{"Repos (of a workspace, or a feature's clones)", []string{"add repo", "get repo", "delete repo"}},
	{"Features (a sandbox plus a branch in a clone of each repo)", []string{"create feature", "get feature", "describe feature", "delete feature", "diff", "push", "sync"}},
	{"Sessions (processes like claude inside a feature)", []string{"run", "attach", "resume", "get session", "delete session"}},
	{"Contexts (where repos come from, docs, auto-approve rules)", []string{"create ctx", "set ctx", "get ctx", "describe ctx", "delete ctx", "link ctx", "unlink ctx"}},
	{"Hosts (remote servers that run jm, reached over ssh)", []string{"create host", "set host", "get host", "delete host"}},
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
	if host, rest, ok := extractHost(args); ok {
		return runRemote(host, rest)
	}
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

// extractHost removes --host (or --host=) from args. Arguments after "--"
// belong to the agent command and are left alone.
func extractHost(args []string) (string, []string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if a == "--host" && i+1 < len(args) {
			rest := append(append([]string{}, args[:i]...), args[i+2:]...)
			return args[i+1], rest, true
		}
		if v, ok := strings.CutPrefix(a, "--host="); ok {
			rest := append(append([]string{}, args[:i]...), args[i+1:]...)
			return v, rest, true
		}
	}
	return "", args, false
}

// runRemote runs jm on the server through ssh with a terminal. The
// server's own --home applies there, so this machine's --home is dropped.
func runRemote(value string, args []string) int {
	h, err := resolveHost(value, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if args[i] == "--home" && i+1 < len(args) {
			i++
			continue
		}
		if strings.HasPrefix(args[i], "--home=") {
			continue
		}
		rest = append(rest, args[i])
	}
	argv := h.SSHCommand(rest, true)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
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
	pf.StringVarP(&a.ws, "workspace", "w", "", "workspace that repos, contexts and features belong to")
	pf.StringVarP(&a.feature, "feature", "f", "", "feature that sessions and clones belong to")
	pf.StringVar(&a.homeFlag, "home", "", "jalalarm home (default: $JALALARM_HOME, nearest .jalalarm/, ~/.jalalarm)")
	pf.String("host", "", "run on a remote host: a name from jm get host, or user@server")

	root.AddCommand(
		a.cmdCreate(), a.cmdSet(), a.cmdGet(), a.cmdDescribe(), a.cmdDelete(), a.cmdAdd(),
		a.cmdLink(), a.cmdUnlink(), a.cmdRun(), a.cmdResume(), a.cmdAttach(),
		a.cmdDiff(), a.cmdPush(), a.cmdSync(),
		a.cmdMCP(), a.cmdAuth(), a.cmdInit(), a.cmdCache(), a.cmdAPI(),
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
