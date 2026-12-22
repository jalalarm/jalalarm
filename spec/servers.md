# Git servers

`jm` must work with private company servers, GitLab and GitHub alike. The user gives the server's **address**; nothing else is required.

## Setup

- A context has any number of servers: an address, a type (GitLab or GitHub) and an optional group.
- **Without a group,** the server offers every repo the user is a member of. **With a group,** it offers only the repos in it; GitLab subgroups are included.
- The type is filled in when the address or an existing login tells it. Otherwise the user picks it.
- In files: `servers: [{host, type, group}]`. The old `remote: github:<owner>` is still read.

## Login

- `jm` relies on the official tools: **`glab` for GitLab, `gh` for GitHub.** It never asks for, reads or stores a token itself.
- One login per server covers listing, cloning, fetching, pushing and opening pull or merge requests. No SSH key is needed.
- The app shows for each server whether the user is logged in, not logged in, missing the tool, or unable to reach the server.
- The app offers **Log in** and **Install** right there, also in the forms where a missing login gets in the way. The tool asks its own questions in a terminal inside the page. The CLI prints the command to run.
- Without a login, git falls back to SSH as it is set up on the computer. An SSH key set on a context always wins over the tool's login.

## Repo lists

- Lists are kept for an hour and can be refreshed. Archived repos are left out of what is offered.
- If one server can't be read, its problem is shown and all other repos stay usable.
- An agent's request is checked against the list, so a repo that doesn't exist is refused before the user is asked. Only for a server limited to a group is the name enough when its list can't be read.
- Any other repo can still be added by its full address when creating a feature.

## Limits

- Servers are reached at their standard HTTPS port. An address with a port is refused.
- Bitbucket, Gitea and plain git servers can't be listed. Their repos can be added one by one.

## Not wanted

- The `github:<owner>` / `gitlab:<group>` notation for setting up a context.
- Token fields in the app.
