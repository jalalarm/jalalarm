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
	session  string
	contexts []string
	repos    []string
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

// wsName is -w, else $JM_WS, else the default set by `jm use -w`.
func (a *app) wsName() (string, error) {
	if a.ws != "" {
		return a.ws, nil
	}
	if v := os.Getenv("JM_WS"); v != "" {
		return v, nil
	}
	m, err := a.manager()
	if err != nil {
		return "", err
	}
	if cfg, err := m.Home.Config(); err == nil && cfg.DefaultWS != "" {
		return cfg.DefaultWS, nil
	}
	return "", fmt.Errorf("no workspace: pass -w <name> (or set a default with jm use -w <name>)")
}

// loadWS loads the manager and the workspace in scope.
func (a *app) loadWS() (*jm.Manager, *jm.Workspace, error) {
	name, err := a.wsName()
	if err != nil {
		return nil, nil, err
	}
	m, err := a.manager()
	if err != nil {
		return nil, nil, err
	}
	w, err := m.Load(name)
	return m, w, err
}

// sessionName is -s, default "main".
func (a *app) sessionName() string {
	if a.session != "" {
		return a.session
	}
	return "main"
}

// allow rejects scope flags a command does not use.
func allow(cmd *cobra.Command, scopes ...string) error {
	ok := map[string]bool{}
	for _, s := range scopes {
		ok[s] = true
	}
	for _, f := range []string{"ws", "session", "context", "repo"} {
		if cmd.Flags().Changed(f) && !ok[f] {
			return fmt.Errorf("jm %s does not take --%s", cmd.Name(), f)
		}
	}
	return nil
}

const rootLong = `jm runs Claude/Codex agents in sandboxes (sbx) across many repos.

Every command is: jm <verb> <scope> [options]. The scope flags say what the verb acts on:
  -w workspace   -s session (default main)   -c context   -r repo

  jm new -w feature/1 -c org -r api       create a workspace (branch feature/1 in each repo)
  jm new -c org --remote github:acme      create or update a context
  jm ls                                   workspaces and contexts
  jm ls -w feature/1                      one workspace: repos, sessions, requests
  jm ls -c org [query]                    a context and the repos it offers
  jm add -w feature/1 -r web -r billing   add repos      (--ref for read-only)
  jm add -w feature/1 -c org              attach a context (same as jm attach -w … -c …)
  jm run -w feature/1 -s main -- claude   start a process in a session
  jm attach -w feature/1 -s main          attach to a session (detach: Ctrl-b d)
  jm rm -w feature/1 -s main              stop a session
  jm rm -w feature/1 -r web               remove a repo
  jm rm -w feature/1 -c org               detach a context
  jm rm -w feature/1                      remove the workspace
  jm rm -c org                            delete a context
  jm status|diff|push|sync -w feature/1   work with the workspace's repos
  jm use -w feature/1                     default workspace, so -w can be left out
  jm mcp                                  agent tools + approval of repo requests`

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
	pf.StringVarP(&a.ws, "ws", "w", "", "workspace (default: $JM_WS or jm use -w)")
	pf.StringVarP(&a.session, "session", "s", "", "session (default main)")
	pf.StringArrayVarP(&a.contexts, "context", "c", nil, "context (repeatable)")
	pf.StringArrayVarP(&a.repos, "repo", "r", nil, "repo: name, path, URL, github:o/r, gitlab:g/r (repeatable)")
	pf.StringVar(&a.homeFlag, "home", "", "jalalarm home (default: $JALALARM_HOME, nearest .jalalarm/, ~/.jalalarm)")
	pf.String("host", "", "run on a remote server over ssh (user@server)")

	root.AddCommand(
		a.cmdNew(), a.cmdLs(), a.cmdAdd(), a.cmdRm(), a.cmdAttach(), a.cmdDetach(),
		a.cmdRun(), a.cmdStatus(), a.cmdDiff(), a.cmdPush(), a.cmdSync(), a.cmdUse(),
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
