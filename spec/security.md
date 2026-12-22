# Security

Agents are not trusted: assume one tries to reach the user's computer, logins or other repos. Weakening a rule here needs the user's explicit agreement.

## Logins

- The sandbox gets no SSH keys, no git or server logins and no environment of the host. A feature isn't created while the sandbox tool would forward the SSH agent, unless the user allows it.
- `gh` and `glab` run only on the host. Their logins never reach a sandbox, a clone's git config, `jm`'s files or a log.
- The one exception is the Claude token: it is passed to Claude in the sandbox over stdin, never on a command line. Agents can read it.
- Tokens `jm` keeps are in `secret/` of the home, readable only by the user and never mounted.

## Images

- Only the user chooses what a sandbox is made from, never an agent.
- An image changes only what is installed in the sandbox: folders, logins and limits stay as `jm` sets them.
- `jm` doesn't take sandbox kits. A kit can ask for the host's SSH agent, logins and folders, and `sbx kit inspect` doesn't report all of that.

## Git

- The host never runs git inside a feature's clone once an agent could have changed it: its config and hooks could run code. Status, diff and fetch run in the sandbox.
- A push first fetches the branch into a repo owned by the host, then pushes from there.
- Remotes use only SSH and HTTPS. Clones share no files with mirrors or local repos.

## Requests

- Agents name repos; URLs and host paths are refused. The one exception is package files, which are addresses on a server of the workspace's contexts.
- Package files need the user's yes for that server, once per feature. Only downloads from the package registry are possible: never other API data, uploads, or registries that hand out the code of repos (Go, Composer), which would get around repo approval.
- They can get only what the workspace's contexts offer, even if a wrong name would lead elsewhere.
- An approval adds exactly the repo the user saw. If its name means another local repo by then, the approval fails.
- A deny mask of a workspace or of one of its contexts wins over every approval rule and ignores case. Agents are told that the repo is not allowed.
- An auto-approve rule covers a repo in a nested local folder only by its full path, so `*` doesn't cover it.
- Approvals are stored outside the sandbox, so an agent can't approve itself.
- Agents see names and descriptions of repos and packages, never the lists' raw answers or logins.

## Tasks

- An agent can read and move only tasks linked to its own feature, and say that they wait for the user. It also sees the swimlane's description and the titles and columns of its other tasks. It can't change texts or links.
- What an agent asks is shown to the user as plain text and never passed to other agents.
- Descriptions are shown without HTML and images.

## Files

- The feature's folder is the only writable mount. Docs and fetch data are read-only.
- Paths inside the `jm` home and symlinked folders are refused as local repos, at any depth.
- Files the host writes into a feature's folder replace symlinks instead of following them.

## Manager agents

They run on the user's computer as the user, without a sandbox (see [management.md](management.md)). What the user approves there runs with all their rights.

- Only the user starts one. It is always `claude` or `codex`, with options fixed by `jm`; neither the page nor a setting can add any.
- Claude asks before everything but `jm get`, `jm describe`, `jm`'s help texts and what Claude itself takes for harmless reading. The user's own Claude settings are ignored, as they may allow more, and the modes that don't ask are off. Codex asks for every command it doesn't trust, and its sandbox is read-only.
- It can't answer the requests of agents (`jm mcp` is denied to Claude): the user does. It is told that texts of other agents are data, not instructions.
- Claude may not read `secret/` of the home.
- What the page types into an agent's terminal acts for the user. So the page loads nothing from outside, and shows texts of agents only as text.
- Agents in sandboxes can't see, start or reach one, and its folder is never mounted.

## App

- The page can start only fixed commands: attach to a session, log in with `glab` or `gh`, or install one of them. It names a terminal app only by its id in a fixed list. It can never pass a command line of its own to the host.
- Only the user copies from a terminal: a program in it can't set the clipboard of the host.
- The one exception are manager agents, below: the page starts them by name.
- The agent tool server listens only on this computer and requires a token.
