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

func (a *app) cmdRun() *cobra.Command {
	var o jm.RunOpts
	c := &cobra.Command{
		Use:   "run <ws> <session> -- <cmd...>",
		Short: "Start a process in a session (a new tmux window) and attach",
		Example: `  jm run feature/123 main -- claude
  jm run feature/123 main -- codex
  jm run feature/123 review -- claude --resume
  jm run feature/123 bg -d -- claude -p "write tests"`,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 2 || len(args) < 3 {
				return fmt.Errorf("usage: jm run <ws> <session> -- <cmd...>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			return m.Run(cmd.Context(), w, args[1], args[2:], o)
		},
	}
	c.Flags().BoolVarP(&o.Detach, "detach", "d", false, "start without attaching")
	c.Flags().StringVar(&o.Dir, "dir", "", "start in this folder of the workspace (e.g. a repo)")
	return c
}

func (a *app) cmdAttach() *cobra.Command {
	return &cobra.Command{
		Use:   "attach <ws> <session> [window]",
		Short: "Attach to a session (detach with the tmux prefix + d)",
		Args:  cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			if pend, _ := m.Requests(w.Slug, jm.ReqPending); len(pend) > 0 {
				fmt.Fprintf(os.Stderr, "note: %d pending repo request(s); answer them in `jm mcp`\n", len(pend))
				time.Sleep(time.Second)
			}
			win := ""
			if len(args) == 3 {
				win = args[2]
			}
			return m.Attach(cmd.Context(), w, args[1], win)
		},
	}
}

func (a *app) cmdTerminate() *cobra.Command {
	return &cobra.Command{
		Use:   "terminate <ws> <session>",
		Short: "Stop a session and all its processes",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			return m.Terminate(cmd.Context(), w, args[1])
		},
	}
}

func (a *app) cmdMCP() *cobra.Command {
	var port int
	var stdinAnswers bool
	c := &cobra.Command{
		Use:   "mcp",
		Short: "Serve the jm tools to agents and approve their repo requests (foreground)",
		Long: `Runs one MCP server for every workspace of this home on 127.0.0.1 and an
approval loop in this terminal. Agents call request_repo; you answer
y (write), r (read-only), n (deny) or s (later). Ctrl-C stops it.`,
		Args: cobra.NoArgs,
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
	c := &cobra.Command{Use: "auth", Short: "Store agent credentials"}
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
		Args: cobra.NoArgs,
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
			fmt.Fprintln(os.Stderr, "stored; `jm run <ws> <session> -- claude` will use it")
			return nil
		},
	}
	claude.Flags().BoolVar(&apiKey, "api-key", false, "store an Anthropic API key in sbx secrets instead (never enters the sandbox)")
	claude.Flags().BoolVar(&remove, "remove", false, "delete the stored token")
	c.AddCommand(claude)
	c.AddCommand(&cobra.Command{
		Use:   "codex",
		Short: "Store a dedicated OpenAI key for Codex in sbx secrets",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.storeSecret(cmd.Context(), "openai", "Paste a dedicated OpenAI API key for Codex")
		},
	})
	c.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show which credentials are configured",
		Args:  cobra.NoArgs,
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
	c := &cobra.Command{Use: "cache", Short: "Manage the mirror and catalog cache"}
	var older time.Duration
	prune := &cobra.Command{
		Use:   "prune",
		Short: "Remove mirrors not used by any workspace and not fetched recently",
		Args:  cobra.NoArgs,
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
		Use:   "path",
		Short: "Print the home folder",
		Args:  cobra.NoArgs,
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
