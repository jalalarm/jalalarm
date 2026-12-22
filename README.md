# jm

`jm` runs Claude/Codex agents in sandboxes ([Docker Sandboxes](https://docs.docker.com/ai/sandboxes/), `sbx`) across any number of git repos.

- A **workspace** groups features that share contexts.
- A **feature** belongs to a workspace: one sandbox plus one folder holding its own clones of the repos you pick, on the branch named after the feature.
- **Sessions** run inside a feature; each window is one process, like claude.
- A **context** says where agents can request more repos from.
- A **project** is a kanban board whose tasks agents work on, see [Projects](#projects).

```
Home ─┬─ Context ◄── linked ──┐
      └─ Workspace ───────────┘
         └─ Feature   (branch + sandbox + folder)
            ├─ Repo     its own clone, write or read-only
            ├─ Session  → Window
            └─ Request  an agent asking for another repo
```

```sh
go install ./cmd/jm          # or: go build -o ~/bin/jm ./cmd/jm
sbx login                    # once
jm auth claude               # paste the token from `claude setup-token`; jm run passes it to claude

glab auth login --hostname gl.company.com     # once per server; gh for GitHub
jm create ctx org --server gl.company.com --local-root ~/code
jm create ws shop -c org
jm create feature feature/123 -w shop -r ~/code/web -r gl.company.com/team/api
jm run main -f feature/123 -- claude          # leave: Ctrl-b d
jm attach main -f feature/123
jm mcp                                        # in another tab: agent tools + approval loop
jm get repo -f feature/123
jm push -f feature/123 --pr
jm delete feature feature/123
```

## Commands

Commands are `jm <verb> <type> [name] [flags]`, like kubectl.
Types: `ws` (workspace), `feature`, `ctx` (context), `session`, `repo`, `sandbox`, `image`, `project`, `swimlane`, `task`; plurals and full names work too (`workspaces`, `contexts`).
Name the workspace with `-w` and the feature with `-f`; there are no defaults. Feature names are unique in a home. `get` always prints a table; `describe` shows one object in detail.

Repos are always given and shown by **full path**: a folder (`/home/me/code/api`, `~/code/api`), `gl.company.com/team/api`, or a git URL. A short name like `api` is refused, with the full path it could mean. (Agents still request repos by name: they never get to pass paths or URLs.)

| Command | What it does |
|---|---|
| `jm create ws <name> [-c ctx]...` | create a workspace |
| `jm create feature <name> -w <ws> [-r repo]... [--read repo]... [-p port] [--agent codex \| --image name]` | create a feature: sandbox plus branch `<name>` in a clone of each `-r` repo; `--read` repos are read-only references under `_ref/` |
| `jm create ctx <name> [--prompt text] [--server host[/group] [--type gitlab\|github]] [--archived] [--local] [--local-root [--local-depth n]] [--docs]` | create a context; the lists can be repeated |
| `jm set ctx <name> [flags]` | change a context; only the flags given change, `--local` adds |
| `jm get ws [name]` | table of workspaces |
| `jm get feature [name] [-w ws]` | table of features |
| `jm get ctx [name]` | table of contexts: one row per server, local repo, folder, rule and linked workspace |
| `jm get session [-f feature \| -w ws]` | table of sessions |
| `jm get repo [-w ws \| -f feature]` | table of the features' repos; with `-f` their git status |
| `jm describe ws <name>` / `jm describe feature <name>` | one workspace or feature in detail, with pending requests |
| `jm describe ctx <name>` | a context's settings and every repo it offers |
| `jm add repo <repo>... -f <feature> [--ref] [--as name]` | clone more repos into a feature; `--ref` is a read-only reference under `_ref/` |
| `jm link ctx <name> -w <ws>` / `jm unlink ctx <name> -w <ws>` | link or unlink a context |
| `jm run <session> -f <feature> [-d] [--dir repo] -- <cmd>` | start a process as a new window of a session |
| `jm attach <session> -f <feature> [--window n]` | attach to a session |
| `jm resume <session> -f <feature> [-d]` | reopen a closed session: restart exited windows (claude reopens its conversation), then attach |
| `jm get sandbox [-f feature \| -w ws]` | every sandbox on the computer: feature, state, CPUs, memory, disk, ports, last use |
| `jm describe sandbox -f <feature>` | one sandbox in detail, with the folders it sees |
| `jm start -f <feature>` / `jm stop -f <feature>` | start or stop a feature's sandbox; stopping ends its processes and keeps its files (reopen sessions with `jm resume`) |
| `jm delete sandbox <name>` | delete a leftover sandbox, whose feature is gone |
| `jm create image <name> --template <container image> [--agent a]` / `jm set image` | name a container image to make sandboxes from, see [Images](#images) |
| `jm get image` / `jm delete image <name>` | your images and the stock ones / delete one |
| `jm delete ws <name>` | delete a workspace (refused while it has features) |
| `jm delete feature <name> [--force]` | delete a feature (refuses unsaved work) |
| `jm delete ctx <name>` | delete a context (refused while a workspace links it) |
| `jm delete session <name> -f <feature>` | stop and forget a session |
| `jm delete repo <repo>... -f <feature> [--force]` | delete a feature's clones (refuses unsaved work) |
| `jm diff -f <feature>` | diff across all repos |
| `jm push -f <feature> [repo...] [--pr] [--upstream]` | push the feature's branch back to each repo's source: commits only, repos without new ones are skipped; `--upstream` pushes local repos to their origin too |
| `jm fetch -f <feature> [repo...]` | refresh `origin/*` inside the sandbox |
| `jm get rules [ws/name \| ctx/name]` / `jm set rules <ws/name \| ctx/name> [--approve mask] [--approve-read mask] [--deny mask]` | which repo requests are answered without asking you |
| `jm create project <name> -w <ws>` / `jm create swimlane <title> --project <name>` / `jm create task <title> --swimlane <n>` | a kanban board, see [Projects](#projects) |
| `jm set project <name> -w <ws>` / `jm set swimlane <n> [--finished]` / `jm set task <n> [--status test] [-f feature]` | change them, move a task |
| `jm get project` / `jm describe project <name>` / `jm get task [--waiting]` / `jm describe task <n>` | list and show them |
| `jm delete project <name>` / `jm delete swimlane <n>` / `jm delete task <n>` | delete them; features stay |
| `jm manage [name] [--agent codex]` | talk to an agent that manages jm for you, see [Management](#management) |
| `jm get manager` / `jm delete manager <name>` | list these agents / delete one |
| `jm mcp` | MCP server for agents (`request_repo`, `list_repos`, ...) plus the approval loop |
| `jm auth claude [--api-key\|--remove]` / `jm auth codex` / `jm auth status` | Claude setup-token (default) or an API key in sbx secrets |
| `jm init [dir]` / `jm cache prune` | create a `.jalalarm/` home in a folder / remove unused mirrors |
| `--home` | global flag: which jm home to use |

### Projects

A project is a kanban board. A swimlane is a larger piece of work; its tasks move through todo, design, implement, test, deploy and done. Descriptions are Markdown. In the app it is all under **Projects**; with the CLI:

```sh
jm create project shop -w shop
jm create swimlane "Login with SSO" --project shop --description-file sso.md
jm create task "Add the endpoint" --swimlane 1
jm run task-1 -f feature/sso --task 1 -- claude     # or codex
jm get task --waiting                               # whose agents need you
jm set swimlane 1 --finished
```

The agent gets the task and its swimlane as its first message and moves the task while it works. When it needs you, the task shows a **!**; click it to go to the session. The app or `jm mcp` must be running for that. Agents use the `jm` tools for it, or `/jm/feed/bin/jm-task` in the sandbox's shell (`show`, `move`, `ask`, `resume`), and can change only tasks of their own feature. For Claude, jm adds hooks that set and clear the ! by themselves, unless your command has its own `--settings`; Codex has to say it.

### Management

Instead of typing commands, tell an agent what you want: *"Create a project shop with our GitLab group team and start Claude on a feature login."* Start one with **Management** in the app or with `jm manage`. It is Claude or Codex and must be installed on your computer, together with the `jm` command.

**It runs on your computer as you, not in a sandbox.** Claude asks before every command except `jm get`, `jm describe` and help texts, and ignores your own Claude settings, so nothing you allowed elsewhere counts here; Codex asks for all commands it doesn't trust. Read what you approve: it runs with your rights. An agent keeps running when you leave its page and stops with the app; started again, it continues its conversation.

### Git servers

A context offers repos from your company's GitLab or GitHub. You only give the address:

```sh
glab auth login --hostname gl.company.com                    # once; gh auth login --hostname … for GitHub
jm create ctx company --server gl.company.com                # every repo you are a member of
jm create ctx team --server gl.company.com/team              # only one group
jm set ctx team --archived                                   # archived repos of all its servers too
```

- **Logins:** jm stores none. It uses those of `glab` and `gh` on your computer to list, clone, fetch and push repos and to open merge requests. The app shows each server's login and has **Log in** and **Install** buttons.
- **Type:** if jm can't tell whether a server is GitLab or GitHub (no tool is logged in to it yet), add `--type gitlab` or `--type github`.
- **SSH instead:** without a login, git uses SSH as it is set up on your computer. A key set with `--ssh-key` always wins over the login.

### Prompt

`--prompt` tells agents where to find what: which docs to read, which repo to ask for.

```sh
jm set ctx org --prompt "API contracts: get the team/api-specs repo. Architecture: read the docs folder."
```

jm writes it into `CLAUDE.md` and `AGENTS.md` of every feature whose workspace links the context, also when you change it later. Agents that are already running see it after a restart.

### Private packages

Sandboxes have no GitLab login, so installing private packages (gems, npm, pip, ...) fails there. Agents know to ask jm instead: they search for the packages by name, you allow the server once per feature, and jm downloads the files with your `glab` login. The files appear read-only in the sandbox under `/jm/feed/downloads`, and the agent installs them. The app or `jm mcp` must be running. Dependencies that come from git repos, and Go and Composer packages, are requested as repos.

### Local repos

A context can offer local repos too, and agents can request them by folder name:

```sh
jm set ctx org --local ~/code/api --local-root ~/work
jm link ctx org -w shop                # for a workspace created without it
```

- **Name lookup order (agent requests):** `--local` repos, then git folders in each `--local-root`, then the servers. A name that fits several server repos is refused with their full names.
- **Nested folders:** repos in a `--local-root` are offered down to 4 levels deep; `--local-depth` (1 to 10) changes that, and 1 means directly inside. `~/work/platform/api` is offered as `work/platform/api`; just `api` works too if no other local repo has that name. Repos inside other repos, hidden folders and `node_modules` are skipped.
- **Request rules:** a workspace or a context can answer repo requests without asking you; a context's rules hold in every workspace it is linked to. In the app, open it and click **Edit rules**, or use `jm set rules`: masks like `team/api`, `team/lib-*`, `team/**` or `*` for every repo to auto-approve, auto-approve read-only, or auto-deny. Deny wins, wherever it is set. In files they are `auto_approve` and `auto_deny`; `jm get ctx` shows those of contexts. `memory` and `cpus` can only be set in files.
- **Push:** pushing sends the branch back into your local checkout.
- **Refused:** paths inside the jm home, and symlinked folders inside a root.

## Images

A sandbox is made from its agent's stock image (`--agent claude`, `codex`, `shell`, ...). To have your own tools in every new sandbox, name a container image and use it:

```sh
jm create image go --template docker.io/acme/claude-go:1
jm create feature feature/1 -w shop --image go
```

The container image must contain the agent. Build it `FROM docker/sandbox-templates:claude-code`, or save a sandbox you set up: `sbx stop <sandbox>`, then `sbx template save <sandbox> docker.io/me/claude-go:1` (kept on this computer, nothing is uploaded). Changing or deleting an image affects new features only.

## Sessions

A session is a tmux session in the sandbox; each `jm run` adds a window. jm also records every window on the host (`ws-meta/<slug>/sessions/`), so a session whose processes exited, or whose sandbox stopped, stays listed as `exited` in `jm get session`.

- **Claude does not ask before it acts,** because it runs in a sandbox: its command is `claude --dangerously-skip-permissions`. Change it, or add other agents, under **Settings → Agents** in the app (`agents` in `home.yaml`). `jm run` gives a plain `claude` the same permission option; to be asked once, use `claude --permission-mode manual`.
- **A sandbox has only the agent its feature was created with** (`--agent`, or the agent picked in the app).
- **Claude windows** start with `--session-id <uuid>`, so `jm resume` reopens that exact conversation with `claude --resume <uuid>`. If nothing was said in it yet, claude starts afresh. Other commands run again as they were started.
- **If you start a different conversation inside claude** (e.g. `/clear`), resume still opens the original id; pick another with `jm run main -f <feature> -- claude --resume`.

## Layout

```
<home>/                     --home, $JALALARM_HOME, nearest .jalalarm/ (with home.yaml), or ~/.jalalarm
  home.yaml                 marks the folder as a jm home; agents and their commands
  contexts/<name>.yaml
  workspaces/<name>.yaml    contexts of a workspace
  managers.yaml             the agents under Management
  projects.db               projects with their swimlanes and tasks (SQLite)
  manager/<name>/           folder of such an agent, with its instructions
  mirrors/<host>/<path>.git bare mirrors of remote repos (fetched with your logins)
  cache/catalog/*.json      repo lists of the servers (1h)
  ws/<slug>/                a feature's folder, the only rw mount: CLAUDE.md, AGENTS.md, <repo>/, _ref/<repo>/
  ws-meta/<slug>.yaml       feature metadata (outside the mount)
  ws-meta/<slug>/out/       host-owned repos used for pushing
  ws-meta/<slug>/feed/      fetch bundles, and the jm-task command, mounted read-only at /jm/feed
  requests/<slug>/<id>.yaml approval queue (outside the mount)
  secret/                   Claude token, token of the agent tool server (only you can read it)
  runtime/                  locks, port of the agent tool server
```

**Upgrading:** homes from before features existed are converted the first time a new jm opens them: each old workspace becomes a workspace of the same name (`/` turns into `-`) holding one feature with the old name. Sandboxes and files stay where they are. A `run/` folder is split into `secret/` and `runtime/`. Older versions of jm do not understand a converted home, so update the CLI and the app together.

## Security model

- **Credentials stay on the host.** The sandbox gets no ssh keys, git credentials or host env. `jm create feature` refuses to run while sbx would forward the host ssh-agent.
- **Claude auth:** the one deliberate exception is the `claude setup-token` token (`jm auth claude`). It's stored in `<home>/secret` (0600) and passed to `claude` processes as `CLAUDE_CODE_OAUTH_TOKEN` over stdin, never on a host command line. The agent can read it, because sbx's proxy doesn't intercept api.anthropic.com. It only allows inference and is revocable. To keep the credential out of the sandbox entirely, use `jm auth claude --api-key`, which stores the key in sbx secrets for the proxy to inject.
- **The host never runs git inside a feature's clone after creating it**, because the agent controls its `.git/config` and hooks. Status, diff and fetch run inside the sandbox. To push, jm fetches the branch into a host-owned bare repo and pushes from there.
- **Agent requests accept names only**, never URLs or paths, and are checked against what the workspace's contexts offer. Approvals are stored outside the mount, so an agent can't approve itself.

- **Manager agents are the exception:** they run on your computer without a sandbox, see [Management](#management). Agents in sandboxes can't reach them.

## GUI

`cmd/jm-gui` is a desktop app (Wails: Go plus a React/TypeScript page) for macOS and Linux.

- **Left menu:** events, management, workspaces with their features and sessions, projects and contexts, with sandboxes and settings at the bottom. Status dots show running, partly running and closed sessions; badges count pending requests.
- **Pages:** every page has a breadcrumb back to its workspace or context. Forms (new workspace, feature, session, context, push, …) are pages too; only yes/no confirmations pop up.
- **Sessions:** open in an embedded terminal (xterm.js on a pseudo-terminal running `sbx exec … tmux attach`). Each window is a tab; its × stops and forgets that window. Resume, new window, delete, and Open in Terminal (choose the app in Settings: Terminal, iTerm, Ghostty, kitty, Alacritty or WezTerm if installed; on Linux also gnome-terminal, konsole, …). Closing the view only detaches. To copy, hold Option (Shift on Linux) and drag, then press ⌘C (Ctrl+Shift+C).
- **Workspaces:** features, link/unlink contexts, new feature.
- **Features:** pick repos from a table (write or read) when creating one, and add more later; git status of every clone, diff, push (optionally opening PRs, which are then listed with links), fetch, new session, start and stop the sandbox.
- **Projects:** a board per project; drag tasks between columns, start agents on them, and see with a ! which ones need you.
- **Contexts:** what each offers, the login of its servers, an editor, and a searchable list of the repos it offers.
- **Events:** repos agents asked for, answered with Write, Read-only or Deny, and below them the history of all answers, newest first. The app serves the agent tools while it runs, unless a `jm mcp` already does.
- **Sandboxes:** Usage is what runs on this computer and what it takes; start, stop, and delete leftovers. sbx kit is what new sandboxes are made from: your images.
- **Settings:** light, dark or system colors, the agent tool server, the Claude token and the activity log.

```sh
make gui          # build/bin/jm.app (macOS) or build/bin/jm-gui (Linux)
make gui-dev      # live reload
make gui-preview  # only the page, in a browser with sample data: http://127.0.0.1:5199
```

To install `jm` and the app for every user of the computer (`/usr/local/bin`, and `/Applications` on macOS):

```sh
make build gui            # as yourself
sudo make install-global     # only copies the built files
```

Building needs Go, Node and the Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`). On Linux it also needs `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`; the Makefile adds the `webkit2_41` build tag there.

## Requirements

The major requirements are in [`spec/`](spec/README.md).

## Tests

```sh
make test   # unit + CLI tests; a local git server (git http-backend) stands in for GitHub, GitLab and a private company server, with fake `gh` and `glab`
make gui-test  # GUI backend (terminals, jm calls), frontend type-check, and every view rendered in jsdom against a stand-in backend
make e2e    # the whole chain against real Docker Sandboxes (needs `sbx login`, ssh agent forwarding off)
```

The e2e test (`e2e/e2e_test.go`) runs this chain:
1. `create ctx` → `create ws` → `create feature`, then checks what the sandbox sees: CLAUDE.md, read-only docs and feed, no ssh-agent
2. two processes in one session
3. `jm mcp`, then `list_repos` and `request_repo` called from inside the sandbox through the sbx MCP gateway and approved in the loop. URL requests must be refused. Before that, a task of a project is moved with `jm-task`, and marked by the hooks of a claude that runs against a fake model API
4. a request that a context rule auto-approves as a read-only reference
5. commits in two repos inside the sandbox, then status/diff, then `push --pr` with linked PRs while one repo also has an uncommitted file
6. an upstream change → `jm fetch`
7. `delete session` → `delete feature` → `delete ws`, and the sandbox and folder are gone
