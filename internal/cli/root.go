// Package cli is the jm command line.
package cli

import (
	"context"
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
func (a *app) loadWS() (*jm.Manager, *jm.Workspace, error) {
	if a.ws == "" {
		return nil, nil, fmt.Errorf("which workspace? pass -w <name> (list them with jm get ws)")
	}
	m, err := a.manager()
	if err != nil {
		return nil, nil, err
	}
	w, err := m.Load(a.ws)
	return m, w, err
}

// noWS refuses -w on commands that name their object as an argument.
func (a *app) noWS(cmd *cobra.Command) error {
	if a.ws != "" {
		return fmt.Errorf("jm %s does not take -w", cmd.CommandPath()[len("jm "):])
	}
	return nil
}

const rootLong = `jm runs Claude/Codex agents in sandboxes (sbx) across many repos.

Commands are jm <verb> <type> [name] [flags], like kubectl.
Types: ws (workspace), ctx (context), session, repo. Sessions and repos live
inside a workspace, named with -w. There are no defaults: every command says
which workspace it works on.

  jm create ws feature/1 -c org -r api      create a workspace (branch feature/1 in each repo)
  jm create ctx org --remote github:acme    create a context; jm set ctx changes one
  jm get ws | ctx | session | repo          list as a table (-w: one workspace)
  jm describe ws feature/1                  one workspace in detail, with pending requests
  jm describe ctx org                       a context's settings and the repos it offers
  jm add repo web -w feature/1              add a repo (--ref: read-only)
  jm link ctx org -w feature/1              link a context (unlink to remove)
  jm run main -w feature/1 -- claude        start claude in session main
  jm attach main -w feature/1               attach to a session (leave: Ctrl-b d)
  jm resume main -w feature/1               restart exited windows; claude reopens its conversation
  jm delete ws|ctx|session|repo <name>      remove things
  jm diff | push | sync -w feature/1        git work across the workspace's repos
  jm mcp                                    agent tools + approval of repo requests`

// Main runs jm and returns the exit code.
func Main(args []string) int {
	if host, rest, ok := extractHost(args); ok {
		return runRemote(host, rest)
	}
	a := &app{}
	root := &cobra.Command{
		Use:           "jm",
		Short:         "Run Claude/Codex agents in sandboxes across many repos",
		Long:          rootLong,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       jm.Version,
	}
	pf := root.PersistentFlags()
	pf.StringVarP(&a.ws, "workspace", "w", "", "workspace that sessions and repos belong to")
	pf.StringVar(&a.homeFlag, "home", "", "jalalarm home (default: $JALALARM_HOME, nearest .jalalarm/, ~/.jalalarm)")
	pf.String("host", "", "run on a remote server over ssh (user@server)")

	root.AddCommand(
		a.cmdCreate(), a.cmdSet(), a.cmdGet(), a.cmdDescribe(), a.cmdDelete(), a.cmdAdd(),
		a.cmdLink(), a.cmdUnlink(), a.cmdRun(), a.cmdResume(), a.cmdAttach(),
		a.cmdDiff(), a.cmdPush(), a.cmdSync(),
		a.cmdMCP(), a.cmdAuth(), a.cmdInit(), a.cmdCache(),
	)
	root.SetArgs(args)
	if err := root.ExecuteContext(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "jm:", err)
		return 1
	}
	return 0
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

// runRemote runs jm on the server through ssh with a terminal.
func runRemote(host string, args []string) int {
	if host == "" || strings.HasPrefix(host, "-") {
		fmt.Fprintln(os.Stderr, "jm: invalid --host")
		return 2
	}
	quoted := []string{"jm"}
	for _, a := range args {
		quoted = append(quoted, shellQuote(a))
	}
	// Login shell so PATH includes where jm is installed on the server.
	remote := "exec \"${SHELL:-sh}\" -lc " + shellQuote(strings.Join(quoted, " "))
	cmd := exec.Command(jm.ToolPath("ssh"), "-t", "--", host, remote)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "jm:", err)
		return 1
	}
	return 0
}

func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:@,+", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
