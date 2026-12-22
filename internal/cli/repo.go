package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return h + p[1:]
		}
	}
	return p
}

func (a *app) cmdRepo() *cobra.Command {
	c := &cobra.Command{Use: "repo", Short: "Add, remove, list and sync repos of a workspace"}

	var as string
	var readOnly bool
	add := &cobra.Command{
		Use:   "add <ws> <ref>...",
		Short: "Clone repos into a workspace on branch <ws>",
		Example: `  jm repo add feature/123 ~/code/api ./web
  jm repo add feature/123 https://github.com/acme/api.git git@gitlab.com:acme/platform/web.git
  jm repo add feature/123 github:acme/api gitlab:acme/platform/web
  jm repo add feature/123 billing            # name via the workspace's context remote
  jm repo add feature/123 gitlab:other/api --as api-legacy
  jm repo add feature/123 acme/schemas --ref # read-only reference`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			if as != "" && len(args) > 2 {
				return fmt.Errorf("--as works with one repo at a time")
			}
			mode := "write"
			if readOnly {
				mode = "read"
			}
			var errs []string
			for _, ref := range args[1:] {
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
	c.AddCommand(add)

	var force bool
	rm := &cobra.Command{
		Use:   "rm <ws> <name>...",
		Short: "Remove repos from a workspace (refuses unsaved work)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			for _, n := range args[1:] {
				if err := m.RemoveRepo(cmd.Context(), w, n, force); err != nil {
					return err
				}
				fmt.Println("removed", n)
			}
			return nil
		},
	}
	rm.Flags().BoolVar(&force, "force", false, "remove even with uncommitted or unpushed changes")
	c.AddCommand(rm)

	var refresh bool
	ls := &cobra.Command{
		Use:   "ls [<ws> | query]",
		Short: "List a workspace's repos, or search the context catalog",
		Example: `  jm repo ls feature/123
  jm repo ls -c org
  jm repo ls -c org billing`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := a.manager()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				if w, err := m.Load(args[0]); err == nil {
					sts, err := m.Status(cmd.Context(), w)
					if err != nil {
						return err
					}
					for _, s := range sts {
						fmt.Println(s.Summary())
					}
					return nil
				}
			}
			ctxs, err := m.Home.SelectContexts(a.contexts)
			if err != nil {
				return err
			}
			if len(ctxs) == 0 {
				return fmt.Errorf("give a workspace, or a context with -c to search its repos")
			}
			q := ""
			if len(args) == 1 {
				q = args[0]
			}
			for _, c := range ctxs {
				for _, r := range jm.SearchCatalog(c.LocalRepos(), q) {
					fmt.Printf("%-40s %s\n", r.FullName, r.Description)
				}
				if c.Remote == "" {
					continue
				}
				repos, err := m.Catalog(cmd.Context(), c, refresh)
				if err != nil {
					return fmt.Errorf("context %s: %w", c.Name, err)
				}
				for _, r := range jm.SearchCatalog(repos, q) {
					fmt.Printf("%-40s %s\n", r.FullName, r.Description)
				}
			}
			return nil
		},
	}
	ls.Flags().BoolVar(&refresh, "refresh", false, "reload the catalog from GitHub/GitLab")
	c.AddCommand(ls)

	c.AddCommand(&cobra.Command{
		Use:   "sync <ws> [name...]",
		Short: "Fetch the latest upstream into origin/* of workspace repos",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, w, err := a.withWS(args[0])
			if err != nil {
				return err
			}
			names := args[1:]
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
	})
	return c
}
