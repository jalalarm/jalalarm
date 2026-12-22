package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func (a *app) cmdMCP() *cobra.Command {
	var port int
	var stdinAnswers bool
	c := &cobra.Command{
		Use:   "mcp",
		Short: "Serve the jm tools to agents and approve their repo requests (foreground)",
		Long: `Run the MCP server that agents in every feature of this home use, and an
approval loop in this terminal. Keep it running in its own terminal tab.

Agents call list_repos to see what their contexts offer and request_repo to
ask for a repo. Requests that a context's auto-approve rules allow are
cloned at once; for the others jm asks here: y (clone for writing, in that
feature), a (the same, and add it to the workspace for new features), r
(read-only reference), n (deny) or s (decide later). Ctrl-C stops it.
Only one jm mcp runs per home.`,
		Example: `  jm mcp
  jm mcp --port 7800`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			var in io.Reader
			if stdinAnswers || term.IsTerminal(int(os.Stdin.Fd())) {
				in = os.Stdin
			}
			m.Out = os.Stdout
			return m.Serve(ctx, jm.ServeOpts{Port: port, In: in, Out: os.Stdout})
		},
	}
	c.Flags().IntVar(&port, "port", 7777, "preferred port (a free one is used if busy)")
	c.Flags().BoolVar(&stdinAnswers, "answers-from-stdin", false, "read approval answers from stdin even if it is not a terminal (automation, tests)")
	_ = c.Flags().MarkHidden("answers-from-stdin")
	return c
}

func (a *app) cmdAuth() *cobra.Command {
	c := &cobra.Command{
		Use:   "auth <command>",
		Short: "Store agent credentials",
		Long: `Store the credentials agents use inside sandboxes. Nothing else from your
machine (ssh keys, git credentials, environment) reaches a sandbox.`,
		Example: `  jm auth claude
  jm auth status`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usagef(cmd, "unknown command %q", args[0])
			}
			return usagef(cmd, "missing command")
		},
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	}
	var apiKey, remove bool
	claude := &cobra.Command{
		Use:   "claude",
		Short: "Store a Claude subscription token from `claude setup-token`",
		Long: `Stores a token from ` + "`claude setup-token`" + ` in <home>/run (mode 0600). jm run passes
it to claude as CLAUDE_CODE_OAUTH_TOKEN, sent over stdin so it never appears in
a host command line. The agent inside the sandbox can read it: sbx cannot hide
it, because its proxy does not intercept api.anthropic.com. The token only
allows inference and can be revoked at claude.ai.

--api-key stores an Anthropic API key in sbx secrets instead. The sbx proxy
injects it, so it never enters the sandbox; it is billed per API use.`,
		Example: `  # subscription token: run claude setup-token, then paste its token here
  jm auth claude

  # an API key instead, kept outside the sandbox
  jm auth claude --api-key

  jm auth claude --remove`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			if remove {
				if err := m.RemoveClaudeToken(); err != nil {
					return err
				}
				fmt.Fprintln(os.Stderr, "removed the Claude token of", m.Home.Dir)
				return nil
			}
			if apiKey {
				return a.storeSecret(cmd.Context(), "anthropic", "Paste an Anthropic API key")
			}
			tok, err := readHidden("Run `claude setup-token` in another terminal and paste the token")
			if err != nil {
				return err
			}
			if err := m.SetClaudeToken(tok); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "stored; `jm run <session> -f <feature> -- claude` will use it")
			return nil
		},
	}
	claude.Flags().BoolVar(&apiKey, "api-key", false, "store an Anthropic API key in sbx secrets instead (never enters the sandbox)")
	claude.Flags().BoolVar(&remove, "remove", false, "delete the stored token")
	c.AddCommand(claude)
	c.AddCommand(&cobra.Command{
		Use:   "codex",
		Short: "Store a dedicated OpenAI key for Codex in sbx secrets",
		Long: `Store an OpenAI API key for Codex in sbx secrets. The sbx proxy injects it
into requests, so the key never enters the sandbox. Use a dedicated key.`,
		Example: `  jm auth codex`,
		Args:    needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.storeSecret(cmd.Context(), "openai", "Paste a dedicated OpenAI API key for Codex")
		},
	})
	c.AddCommand(&cobra.Command{
		Use:     "status",
		Short:   "Show which credentials are configured",
		Long:    `Show whether a Claude setup-token is stored, and which agent keys are in sbx secrets.`,
		Example: `  jm auth status`,
		Args:    needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			tok, err := m.ClaudeToken()
			if err != nil {
				return err
			}
			if tok != "" {
				fmt.Printf("claude: setup-token stored (%s…)\n", tok[:min(len(tok), 14)])
			} else {
				fmt.Println("claude: no setup-token (jm auth claude)")
			}
			out, err := m.R.Output(cmd.Context(), jm.Cmd{Name: "sbx", Args: []string{"secret", "ls"}})
			if err == nil {
				for _, l := range strings.Split(out, "\n") {
					if strings.Contains(l, " anthropic ") || strings.Contains(l, " openai ") {
						fmt.Println("sbx secret:", strings.Join(strings.Fields(l), " "))
					}
				}
			}
			return nil
		},
	})
	return c
}

func readHidden(prompt string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("run this in a terminal")
	}
	fmt.Fprint(os.Stderr, prompt+": ")
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", fmt.Errorf("empty token")
	}
	return tok, nil
}

func (a *app) storeSecret(ctx context.Context, service, prompt string) error {
	m, err := a.manager()
	if err != nil {
		return err
	}
	tok, err := readHidden(prompt)
	if err != nil {
		return err
	}
	if err := m.Engine.SetSecret(ctx, service, tok); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "stored as sbx secret %q (injected by the sbx proxy; restart running sandboxes to apply)\n", service)
	return nil
}

func (a *app) cmdCache() *cobra.Command {
	c := &cobra.Command{
		Use:   "cache <command>",
		Short: "Manage the mirror and catalog cache",
		Long: `jm keeps a bare mirror of every remote repo it clones (so new features
clone fast) and a cached list of each context's remote repos.`,
		Example: `  jm cache prune
  jm cache path`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usagef(cmd, "unknown command %q", args[0])
			}
			return usagef(cmd, "missing command")
		},
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	}
	var older time.Duration
	prune := &cobra.Command{
		Use:   "prune",
		Short: "Remove mirrors not used by any workspace or feature and not fetched recently",
		Long: `Remove repo mirrors that no workspace or feature uses and that were not fetched for
--older (default 30 days). They are re-created when needed.`,
		Example: `  jm cache prune
  jm cache prune --older 24h`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			removed, err := m.PruneCache(older)
			for _, r := range removed {
				fmt.Println("removed", r)
			}
			if err == nil && len(removed) == 0 {
				fmt.Println("nothing to prune")
			}
			return err
		},
	}
	prune.Flags().DurationVar(&older, "older", 30*24*time.Hour, "remove mirrors not fetched for this long")
	c.AddCommand(prune)
	c.AddCommand(&cobra.Command{
		Use:     "path",
		Short:   "Print the home folder",
		Long:    `Print the jm home folder in use: --home, $JALALARM_HOME, the nearest .jalalarm above the current folder, or ~/.jalalarm.`,
		Example: `  jm cache path`,
		Args:    needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			fmt.Println(filepath.Clean(m.Home.Dir))
			return nil
		},
	})
	return c
}
