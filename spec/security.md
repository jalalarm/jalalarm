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

## Files

- The feature's folder is the only writable mount. Docs and fetch data are read-only.
- Paths inside the `jm` home and symlinked folders are refused as local repos, at any depth.
- Files the host writes into a feature's folder replace symlinks instead of following them.

## App

- The page can start only fixed commands: attach to a session, log in with `glab` or `gh`, or install one of them. It names a terminal app only by its id in a fixed list. It can never pass a command line of its own to the host.
- Only the user copies from a terminal: a program in it can't set the clipboard of the host.
- The agent tool server listens only on this computer and requires a token.
