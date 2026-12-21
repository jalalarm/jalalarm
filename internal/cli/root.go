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
	contexts []string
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

// withWS loads the manager and a workspace.
func (a *app) withWS(name string) (*jm.Manager, *jm.Workspace, error) {
	m, err := a.manager()
	if err != nil {
		return nil, nil, err
	}
	w, err := m.Load(name)
	return m, w, err
}

// Main runs jm and returns the exit code.
func Main(args []string) int {
	if host, rest, ok := extractHost(args); ok {
		return runRemote(host, rest)
	}
	a := &app{}
	root := &cobra.Command{
		Use:           "jm",
		Short:         "Run Claude/Codex agents in sandboxes across many repos",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       jm.Version,
	}
	root.PersistentFlags().StringVar(&a.homeFlag, "home", "", "jalalarm home (default: $JALALARM_HOME, nearest .jalalarm/, ~/.jalalarm)")
	root.PersistentFlags().StringArrayVarP(&a.contexts, "context", "c", nil, "context name (repeatable; default: $JM_CONTEXT or the context set by jm context use)")
	root.PersistentFlags().String("host", "", "run on a remote server over ssh (user@server)")

	root.AddCommand(
		a.cmdInit(), a.cmdContext(), a.cmdNew(), a.cmdLs(), a.cmdRm(), a.cmdRepo(),
		a.cmdRun(), a.cmdAttach(), a.cmdTerminate(), a.cmdStatus(), a.cmdDiff(), a.cmdPush(),
		a.cmdMCP(), a.cmdAuth(), a.cmdCache(),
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
