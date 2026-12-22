# jm

`jm` runs Claude/Codex agents in sandboxes ([Docker Sandboxes](https://docs.docker.com/ai/sandboxes/), `sbx`) across any number of git repos.

- A **workspace** is a set of repos, with the contexts and rules its features share.
- A **feature** belongs to a workspace: one sandbox plus one folder holding its own clone of every repo of the workspace, on the branch named after the feature.
- **Sessions** run inside a feature; each window is one process, like claude.
- A **context** says where agents can request more repos from.

```
Host → Home ─┬─ Context ◄── linked ──┐
             └─ Workspace ───────────┘
                ├─ Repo      (full path, write or read-only)
                └─ Feature   (branch + sandbox + folder)
                   ├─ Clone    one per workspace repo
                   ├─ Session  → Window
                   └─ Request  an agent asking for another repo
```

```sh
go install ./cmd/jm          # or: go build -o ~/bin/jm ./cmd/jm
sbx login                    # once
jm auth claude               # paste the token from `claude setup-token`; jm run passes it to claude

jm create ctx org --remote github:acme --local-root ~/code --auto-approve 'acme/lib-*'
jm create ws shop -c org -r ~/code/web -r github.com/acme/api
jm create feature feature/123 -w shop         # clones both repos
jm run main -f feature/123 -- claude          # leave: Ctrl-b d
jm attach main -f feature/123
jm mcp                                        # in another tab: agent tools + approval loop
jm get repo -f feature/123
jm push -f feature/123 --pr
jm delete feature feature/123
```

## Commands

Commands are `jm <verb> <type> [name] [flags]`, like kubectl.
Types: `ws` (workspace), `feature`, `ctx` (context), `session`, `repo`, `host`; plurals and full names work too (`workspaces`, `contexts`).
Name the workspace with `-w` and the feature with `-f`; there are no defaults. Feature names are unique in a home. `get` always prints a table; `describe` shows one object in detail.

Repos are always given and shown by **full path**: a folder (`/home/me/code/api`, `~/code/api`), `github.com/owner/name`, or a git URL. A short name like `api` is refused, with the full path it could mean. (Agents still request repos by name: they never get to pass paths or URLs.)

| Command | What it does |
|---|---|
| `jm create ws <name> [-r repo]... [-c ctx]... [--auto-approve glob]` | create a workspace: a list of repos and shared settings |
| `jm create feature <name> -w <ws> [-p port] [--agent codex]` | create a feature: sandbox plus branch `<name>` in a clone of each repo |
| `jm create ctx <name> [--remote] [--local] [--local-root] [--docs] [--auto-approve…]` | create a context |
| `jm set ctx <name> [flags]` | change a context; only the flags given change, `--local` adds |
| `jm get ws [name]` | table of workspaces |
| `jm get feature [name] [-w ws]` | table of features |
| `jm get ctx [name]` | table of contexts: one row per remote, local repo, folder, rule and linked workspace |
| `jm get session [-f feature \| -w ws]` | table of sessions |
| `jm get repo [-w ws]` / `jm get repo -f <feature>` | repos of workspaces / a feature's clones with git status |
| `jm describe ws <name>` / `jm describe feature <name>` | one workspace or feature in detail, with pending requests |
| `jm describe ctx <name>` | a context's settings and every repo it offers |
| `jm add repo <repo>... -w <ws> [--ref] [--as name]` | add repos to a workspace; `--ref` is a read-only reference under `_ref/`. Existing features get them with `jm sync` |
| `jm link ctx <name> -w <ws>` / `jm unlink ctx <name> -w <ws>` | link or unlink a context |
| `jm run <session> -f <feature> [-d] [--dir repo] -- <cmd>` | start a process as a new window of a session |
| `jm attach <session> -f <feature> [--window n]` | attach to a session |
| `jm resume <session> -f <feature> [-d]` | reopen a closed session: restart exited windows (claude reopens its conversation), then attach |
| `jm delete ws <name>` | delete a workspace (refused while it has features) |
| `jm delete feature <name> [--force]` | delete a feature (refuses unsaved work) |
| `jm delete ctx <name>` | delete a context (refused while a workspace links it) |
| `jm delete session <name> -f <feature>` | stop and forget a session |
| `jm delete repo <repo> -w <ws>` / `-f <feature>` | take a repo off a workspace (features keep their clones) / delete a feature's clone |
| `jm diff -f <feature>` | diff across all repos |
| `jm push -f <feature> [repo...] [--pr] [--upstream]` | push the feature's branch back to each repo's source, all or nothing |
| `jm sync -f <feature> [repo...]` | clone repos added to the workspace since, and refresh `origin/*` inside the sandbox |
| `jm mcp` | MCP server for agents (`request_repo`, `list_repos`, ...) plus the approval loop |
| `jm auth claude [--api-key\|--remove]` / `jm auth codex` / `jm auth status` | Claude setup-token (default) or an API key in sbx secrets |
| `jm init [dir]` / `jm cache prune` | create a `.jalalarm/` home in a folder / remove unused mirrors |
| `jm create host <name> --ssh user@server [--jm path] [--home-dir dir]` | add a remote server that runs jm |
| `jm get host [name]` / `jm set host <name> …` / `jm delete host <name>` | list hosts (with the jm version each answers with), change, forget |
| `--home`, `--host <host>\|user@server` | global flags; `--host` runs the command on that server over ssh |

A context can offer local repos as well as a remote, and agents can request them by folder name:

```sh
jm create ctx org --remote github:acme --local ~/code/api --local-root ~/work
jm link ctx org -w shop                # for a workspace created without it
```

- **Name lookup order (agent requests):** `--local` repos, then git folders directly inside each `--local-root`, then the remote.
- **Auto-approve for local repos:** rules match the folder name, e.g. `--auto-approve 'web'`.
- **Push:** pushing sends the branch back into your local checkout.
- **Refused:** paths inside the jm home, and symlinked folders inside a root.

## Sessions

A session is a tmux session in the sandbox; each `jm run` adds a window. jm also records every window on the host (`ws-meta/<slug>/sessions/`), so a session whose processes exited, or whose sandbox stopped, stays listed as `exited` in `jm get session`.

- **Claude windows** start with `--session-id <uuid>`, so `jm resume` reopens that exact conversation with `claude --resume <uuid>`. Other commands run again as they were started.
- **If you start a different conversation inside claude** (e.g. `/clear`), resume still opens the original id; pick another with `jm run main -f <feature> -- claude --resume`.

## Layout

```
<home>/                     --home, $JALALARM_HOME, nearest .jalalarm/ (with home.yaml), or ~/.jalalarm
  home.yaml                 marks the folder as a jm home
  contexts/<name>.yaml
  workspaces/<name>.yaml    repos, contexts and settings of a workspace
  mirrors/<host>/<path>.git bare mirrors of remote repos (fetched with your host credentials)
  cache/catalog/<ctx>.json  repo list from gh/glab (1h)
  ws/<slug>/                a feature's folder, the only rw mount: CLAUDE.md, AGENTS.md, <repo>/, _ref/<repo>/, .jalalarm/requests/
  ws-meta/<slug>.yaml       feature metadata (outside the mount)
  ws-meta/<slug>/out/       host-owned repos used for pushing
  ws-meta/<slug>/feed/      sync bundles, mounted read-only at /jm/feed
  requests/<slug>/<id>.yaml approval queue (outside the mount)
  run/                      mcp lock, port, token
```

**Upgrading:** homes from before features existed are converted the first time a new jm opens them: each old workspace becomes a workspace of the same name (`/` turns into `-`) holding one feature with the old name. Sandboxes and files stay where they are. Older versions of jm do not understand a converted home, so update the CLI, the app and remote hosts together.

## Security model

- **Credentials stay on the host.** The sandbox gets no ssh keys, git credentials or host env. `jm create feature` refuses to run while sbx would forward the host ssh-agent.
- **Claude auth:** the one deliberate exception is the `claude setup-token` token (`jm auth claude`). It's stored in `<home>/run` (0600) and passed to `claude` processes as `CLAUDE_CODE_OAUTH_TOKEN` over stdin, never on a host command line. The agent can read it, because sbx's proxy doesn't intercept api.anthropic.com. It only allows inference and is revocable. To keep the credential out of the sandbox entirely, use `jm auth claude --api-key`, which stores the key in sbx secrets for the proxy to inject.
- **The host never runs git inside a feature's clone after creating it**, because the agent controls its `.git/config` and hooks. Status, diff and sync run inside the sandbox. To push, jm fetches the branch into a host-owned bare repo and pushes from there.
- **Agent requests accept names only**, never URLs or paths, and are checked against context remotes. Approvals are stored outside the mount, so an agent can't approve itself.

## Remote hosts

A host is a server with jm and sbx installed. It keeps its own home, contexts, workspaces and features; this machine only stores how to reach it (`<home>/hosts.yaml`).

```sh
jm create host box --ssh me@box.example.com      # ssh must log in without prompts
jm get host                                      # NAME SSH JM HOME VERSION
jm --host box create ws shop -c org -r /srv/code/api   # any command, run on box (paths are on box)
jm --host box create feature feature/9 -w shop
jm --host box attach main -f feature/9
```

The GUI talks to a host by running the hidden `jm api` over ssh: one JSON call per line on stdin/stdout. That is the same `jm.Service` the GUI runs in-process for this machine.

## GUI

`cmd/jm-gui` is a desktop app (Wails: Go plus a React/TypeScript page) for macOS and Linux.

- **Sidebar:** this machine and each remote host. Under each: workspaces, their features and sessions, and contexts. Status dots show running, partly running and closed sessions; badges count pending requests.
- **Sessions:** open in an embedded terminal (xterm.js on a pseudo-terminal running `sbx exec … tmux attach`, or `ssh -t host jm attach` for a remote host). Each window is a tab; its × stops and forgets that window. Resume, new window, delete, and Open in Terminal (Terminal.app; on Linux x-terminal-emulator, gnome-terminal, konsole, …). Closing the view only detaches.
- **Workspaces:** repos by full path (add, with a folder picker on this machine, and remove), features, link/unlink contexts, new feature.
- **Features:** git status of every clone, diff, push (optionally opening PRs), sync (also clones repos added to the workspace since), new session.
- **Contexts:** what each offers, an editor for every setting, and the list of repos it offers, which can be added to a linked workspace.
- **Requests:** repos agents asked for, from all hosts, answered with Write, Read-only or Deny, for that feature or also for its workspace. The app serves the agent tools for this machine while it runs, unless a `jm mcp` already does.
- **Hosts:** add, edit, remove, reconnect; the Claude token and the agent tool server per host.

```sh
make gui          # build/bin/jm.app (macOS) or build/bin/jm-gui (Linux)
make gui-dev      # live reload
```

To install `jm` and the app for every user of the computer (`/usr/local/bin`, and `/Applications` on macOS):

```sh
make build gui            # as yourself
sudo make install-global     # only copies the built files
```

Building needs Go, Node and the Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`). On Linux it also needs `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`; the Makefile adds the `webkit2_41` build tag there.

## Tests

```sh
make test   # unit + CLI tests; a local git server (git http-backend) stands in for GitHub, a fake gh records PR calls
make gui-test  # GUI backend (terminals, local and remote calls), frontend type-check, and every view rendered in jsdom against a stand-in backend
make e2e    # the whole chain against real Docker Sandboxes (needs `sbx login`, ssh agent forwarding off)
```

The e2e test (`e2e/e2e_test.go`) runs this chain:
1. `create ctx` → `create ws` → `create feature`, then checks what the sandbox sees: CLAUDE.md, read-only docs and feed, no ssh-agent
2. two processes in one session
3. `jm mcp`, then `list_repos` and `request_repo` called from inside the sandbox through the sbx MCP gateway and approved in the loop. URL requests must be refused.
4. a file-based request that a context rule auto-approves as a read-only reference
5. commits in two repos inside the sandbox, then status/diff, then a push that is refused because one repo is dirty, then `push --pr` with linked PRs
6. an upstream change → `jm sync`
7. `delete session` → `delete feature` → `delete ws`, and the sandbox and folder are gone
