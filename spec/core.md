# Core

## Objects

```
Project ─ Swimlane ─ Task ── worked on in ──► Feature
Workspace ── links ──► Context
└─ Feature             one branch, one sandbox, one folder
   ├─ Repo             its own clone, write or read
   ├─ Session ─ Window
   └─ Request          an agent asking for another repo
```

- **Workspace:** a name and its linked contexts. It groups features. It has no repos.
- **Feature:** belongs to one workspace. It has one sandbox, one folder and one branch, all named after it. Feature names are unique in a home and must be valid branch names.
- **Repo:** belongs to a feature. It is chosen when the feature is created or added later.
- **Context:** where repos come from, plus docs. It offers repos and never adds any to a feature by itself. It holds:
  - a prompt: tells agents where to find what (which docs to read, which repo to ask for)
  - servers (see [servers.md](servers.md))
  - local repos: single git folders
  - local folders with multiple repos: every git repo inside, down to a max depth of 1 (directly inside) to 10, 4 by default. Nothing inside a repo, a hidden folder or `node_modules` is offered
  - docs folders, any number
  - request rules (see below)
- **Session:** a tmux session in the feature's sandbox. Each window runs one process.
- **Project:** a kanban board, see [projects.md](projects.md).

A workspace that has features or is the default of a project, and a context that is linked, can't be deleted.

## Repos

- Users always see and give a repo by its **full path**: `/Users/me/code/api`, `gl.company.com/team/api` or a git URL. A short name is refused, with the full path it could mean when that is known.
- **Write** clones have full history and are on the feature's branch. If the source already has that branch, the clone continues from it.
- **Read** clones hold only the latest version, are read-only and live under `_ref/`.
- Two repos with the same folder name both fit: the second folder gets a number (`api-2`).
- A feature with a repo that can't be cloned is not created at all.
- Remote repos are cloned through one mirror per repo, shared by features and refreshed at most every 10 minutes.
- Cloning never changes the user's local repo, and its uncommitted work is not copied.

## Fetch, push, delete

- **Fetch** brings new upstream commits into the clone as `origin/*`. It never merges.
- **Push** happens only when the user asks. It covers the feature's write repos that have commits, or of these the ones named. Only commits are pushed: uncommitted changes don't matter and stay in the clone.
- Push sends a remote repo's branch to its server, and a local repo's branch into that local repo and, on request, then to its `origin` too. It remembers for each of the two what it has.
- Push can open one pull or merge request per remote repo, linked to each other.
- Deleting a feature or a clone is refused while there is unsaved work, unless forced.

## Agent requests

- An agent asks for a repo by name, with a mode (write or read) and a reason, through the `jm` MCP tools. Everything an agent asks of `jm` goes through them, never through files.
- Only repos offered by the workspace's contexts can be requested. A name that fits several repos is refused, and the answer names them.
- The user answers write, read-only or deny. The approved repo is exactly the one the user saw, and it is added to the requesting feature only.
- The agent's call waits up to 50 seconds, then returns "pending" so the agent can go on working.
- Every answered request is kept, with its answer and time, also after its feature is deleted.
- **A workspace and each context have masks that answer repo requests without asking:** auto-approve, auto-approve read-only and auto-deny. Those of a context hold in every workspace that links it, for all repos requested there. Deny wins, wherever it is set. All other requests wait for the user.
- A mask is a repo's path like `team/api`; `*` stands for a part of a name, `**` for everything below. It can start with the server. A mask without a slash means repos of that name in every group, so `*` is every repo. Case doesn't matter. All lists read masks the same way; the one exception is in [security.md](security.md).
- Masks answer only agents' repo requests. They do not limit what the user adds, or package downloads.

## Private packages

- An agent finds packages by name and version on the GitLab servers of the workspace's contexts, many at once, and has their files downloaded. It installs them itself with the project's own tools.
- The search covers the server's group, or all groups of the user. It also names repos called like that, because a dependency may come from a git repo; those are requested as repos.
- Searching needs no approval.
- The user allows a server once per feature. Downloads are listed in the request history.
- The files appear read-only under `/jm/feed/downloads` and are deleted with the feature.

## Agent instructions

`CLAUDE.md` and `AGENTS.md` stay as short as possible: the repos and docs folders, the user's prompts, and which `jm` tools to use. How to use a tool is in the tool's own description.

## Prompt

The prompts of a workspace's contexts are written into `CLAUDE.md` and `AGENTS.md` of each of its features. Changing, linking or unlinking a context updates existing features; agents read it when they start.

## Docs folders

They are mounted read-only when a feature is created; later changes apply to new features only. A single folder appears at `/ctx/<context>`, several at `/ctx/<context>/<folder>`.

## Sessions

- **Agents** are a list of names and commands, kept in `home.yaml` (`agents: [{name, command}]`) and edited in the app's settings. By default Claude, which runs without asking before it acts (`claude --dangerously-skip-permissions`) because the sandbox is what limits it, and Codex.
- A sandbox has only the agent its feature was created with. The app creates it from the image picked, or else for the agent picked for the first session.
- The app runs exactly the command it shows; only an agent started on a task gets more (see [projects.md](projects.md)). `jm run` gives a `claude` command without a permission option the one from the settings.
- A session whose processes ended stays listed and can be resumed. Resume restarts every window that exited and leaves the running ones alone. Claude windows reopen the same conversation, or start a new one if nothing was said yet.
- Closing a view or a terminal only detaches.

## Sandboxes

- A feature has exactly one sandbox, deleted with it. Everything on this computer's sandbox list is shown: those of features, leftovers (made by this home, their feature is gone) and those of other homes and tools.
- Each shows its state, agent, CPUs, memory, disk use, ports and last use. CPUs and memory are only shown.
- Only sandboxes of this home's features can be started and stopped. Stopping ends every process and keeps the files; sessions can be resumed. Starting doesn't resume them.
- Only leftovers can be deleted on their own. This is refused when it isn't certain that no feature owns the sandbox.
- Looking at a stopped sandbox never starts it.

## Images

- An image is a name for an agent and a container image that replaces the agent's own. They are kept in `home.yaml` (`images: [{name, agent, template}]`).
- The stock image of every agent `sbx` knows is always offered, under the agent's name. Those names can't be taken.
- A container image is named with its registry.
- A feature is created from one image and remembers its name. Changing or deleting an image affects new features only.

## Files

- Everything lives in one home: `--home`, else `$JALALARM_HOME`, else the nearest `.jalalarm/`, else `~/.jalalarm`. The README describes its layout. Tokens are in `secret/` and nowhere else in the home; locks and the port of the agent tool server are in `runtime/`.
- Homes and context files of older versions keep working. Settings that no longer exist are ignored.
- `memory` and `cpus` have no form or flag. The masks of a workspace or context (`auto_approve`, `auto_deny`) are edited in the app or with `jm set rules`. Values in files still apply, stay visible and survive edits made in the app or the CLI.

## Not wanted

- Saving a sandbox as an image. `sbx template save` does it.
- Repos that belong to a workspace, or are cloned into every feature by default.
- Notifications, on the desktop or through webhooks.
- Remote hosts that run `jm`. The code in `pkg/jm/hosts.go` and `rpc.go` is kept, but nothing in the CLI or the app uses it.
