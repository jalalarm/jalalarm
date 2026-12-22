# jm

`jm` runs Claude/Codex agents in sandboxes ([Docker Sandboxes](https://docs.docker.com/ai/sandboxes/), `sbx`) across any number of git repos.
Each feature gets one workspace: one sandbox plus one folder holding a clone of each repo on the branch named after the workspace.

```sh
go install ./cmd/jm          # or: go build -o ~/bin/jm ./cmd/jm
sbx login                    # once
jm auth claude               # paste the token from `claude setup-token`; jm run passes it to claude

jm context add org --docs ~/acme-docs --remote github:acme --auto-approve 'acme/lib-*'
jm context use org

jm new feature/123 -r api -r ~/code/web -r gitlab:acme/platform/infra
jm run feature/123 main -- claude          # detach: tmux prefix + d
jm attach feature/123 main
jm mcp                                      # in another tab: agent tools + approval loop
jm status feature/123
jm push feature/123 --pr
jm rm feature/123
```

## Commands

| Command | What it does |
|---|---|
| `jm init [dir]` | create a `.jalalarm/` home in a project folder |
| `jm context ls/add/show/use` | contexts: docs folder (read-only in the sandbox), repo remote, auto-approve rules |
| `jm new <ws> [-c ctx] [-r ref]... [-p port] [--auto-approve glob]` | create the workspace, its sandbox and branch `<ws>` in each repo |
| `jm ls` / `jm rm <ws> [--force]` | list workspaces / delete one (refuses unsaved work) |
| `jm repo add <ws> <ref>... [--as n] [--ref]` | clone more repos in; `--ref` adds a read-only reference under `_ref/` |
| `jm repo rm/ls/sync` | remove a repo, list repos or search a context's catalog, refresh `origin/*` |
| `jm run <ws> <session> -- <cmd>` | start a process as a new tmux window in a session |
| `jm attach <ws> <session> [win]` / `jm terminate <ws> <session>` | reattach to a session / stop it |
| `jm status <ws>` / `jm diff <ws>` | status and diff across all repos |
| `jm push <ws> [--pr] [--upstream]` | push branch `<ws>` back to each repo's source, optionally open linked PRs |
| `jm mcp` | MCP server for agents (`request_repo`, `list_repos`, ...) plus the approval loop |
| `jm auth claude [--api-key\|--remove]` / `jm auth codex` / `jm auth status` | Claude setup-token (default) or an API key in sbx secrets |
| `jm cache prune` | remove unused mirrors |
| `--home`, `--host user@server`, `-c` | global flags |

Repo references can be a local path, any ssh/https git URL, `github:owner/repo`, `gitlab:group/sub/repo`, or a bare name resolved through a context.

A context can offer local repos as well as a remote, and agents can request them by folder name:

```sh
jm context add org --remote github:acme --local ~/code/api --local-root ~/work
jm context attach test1 org            # for a workspace created without it
```

- **Name lookup order:** `--local` repos, then git folders directly inside each `--local-root`, then the remote.
- **Auto-approve for local repos:** rules match the folder name, e.g. `--auto-approve 'web'`.
- **Push:** pushing sends the branch back into your local checkout.
- **Refused:** paths inside the jm home, and symlinked folders inside a root.

## Layout

```
<home>/                     --home, $JALALARM_HOME, nearest .jalalarm/ (with home.yaml), or ~/.jalalarm
  home.yaml                 default context
  contexts/<name>.yaml
  mirrors/<host>/<path>.git bare mirrors of remote repos (fetched with your host credentials)
  cache/catalog/<ctx>.json  repo list from gh/glab (1h)
  ws/<slug>/                the only rw mount: CLAUDE.md, AGENTS.md, <repo>/, _ref/<repo>/, .jalalarm/requests/
  ws-meta/<slug>.yaml       workspace metadata (outside the mount)
  ws-meta/<slug>/out/       host-owned repos used for pushing
  ws-meta/<slug>/feed/      sync bundles, mounted read-only at /jm/feed
  requests/<slug>/<id>.yaml approval queue (outside the mount)
  run/                      mcp lock, port, token
```

## Security model

- **Credentials stay on the host.** The sandbox gets no ssh keys, git credentials or host env. `jm new` refuses to run while sbx would forward the host ssh-agent.
- **Claude auth:** the one deliberate exception is the `claude setup-token` token (`jm auth claude`). It's stored in `<home>/run` (0600) and passed to `claude` processes as `CLAUDE_CODE_OAUTH_TOKEN` over stdin, never on a host command line. The agent can read it, because sbx's proxy doesn't intercept api.anthropic.com. It only allows inference and is revocable. To keep the credential out of the sandbox entirely, use `jm auth claude --api-key`, which stores the key in sbx secrets for the proxy to inject.
- **The host never runs git inside a workspace clone after creating it**, because the agent controls its `.git/config` and hooks. Status, diff and sync run inside the sandbox. To push, jm fetches the branch into a host-owned bare repo and pushes from there.
- **Agent requests accept names only**, never URLs or paths, and are checked against context remotes. Approvals are stored outside the mount, so an agent can't approve itself.

## Tests

```sh
make test   # unit + CLI tests; a local git server (git http-backend) stands in for GitHub, a fake gh records PR calls
make e2e    # the whole chain against real Docker Sandboxes (needs `sbx login`, ssh agent forwarding off)
```

The e2e test (`e2e/e2e_test.go`) runs this chain:
1. context → `jm new`, then checks what the sandbox sees: CLAUDE.md, read-only docs and feed, no ssh-agent
2. two processes in one session
3. `jm mcp`, then `list_repos` and `request_repo` called from inside the sandbox through the sbx MCP gateway and approved in the loop. URL requests must be refused.
4. a file-based request that a context rule auto-approves as a read-only reference
5. commits in two repos inside the sandbox, then status/diff, then a push that is refused because one repo is dirty, then `push --pr` with linked PRs
6. an upstream change → `jm repo sync`
7. terminate → rm, and the sandbox and folder are gone
