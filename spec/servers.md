# Git servers

`jm` must work with private company servers, GitLab and GitHub alike. The user gives the server's **address**; nothing else is required.

## Setup

- A context has any number of servers: an address, a type (GitLab or GitHub) and an optional group.
- **Without a group,** the server offers every repo the user is a member of. **With a group,** it offers only the repos in it; GitLab subgroups are included.
- The type is filled in when the address or an existing login tells it. Otherwise the user picks it.
- In the form, the group can be typed or picked from the groups the user is a member of. The server lists and searches them when the field is used.
- One setting of the context includes the archived repos of all its servers, off by default.
- In files: `servers: [{host, type, group}]` and `archived: true`. The old `remote: github:<owner>` is still read.

## Login

- `jm` relies on the official tools: **`glab` for GitLab, `gh` for GitHub.** It never asks for, reads or stores a token itself.
- One login per server covers listing, cloning, fetching, pushing and opening pull or merge requests. No SSH key is needed.
- The app shows for each server whether the user is logged in, not logged in, missing the tool, or unable to reach the server.
- The app offers **Log in** and **Install** right there, also in the forms where a missing login gets in the way. The tool asks its own questions in a terminal inside the page. The CLI prints the command to run.
- Without a login, git falls back to SSH as it is set up on the computer. An SSH key set on a context always wins over the tool's login.

## Finding repos

- **Repos show up by themselves, without a load button:** the first 100 per server, the ones changed last first. Typing searches all repos on the server.
- **It must be fast with thousands of repos.** Never load a whole list to show a page. GitHub can't search only the user's repos, so there the list is loaded and kept for an hour.
- Archived repos are left out, unless the context is set to include them. Then people and agents find and request them like any other repo. Lists mark them "(archived)"; the app offers them read-only, because servers refuse pushes to them.
- If one server can't be asked, its problem is shown and all other repos stay usable.
- An agent's request is checked on the server, so a repo that doesn't exist is refused before the user is asked. Only for a server limited to a group is the name enough when the server can't be asked.
- Any other repo can still be added by its full address to an existing feature, or with `jm create feature -r`.

## Limits

- Servers are reached at their standard HTTPS port. An address with a port is refused.
- Bitbucket, Gitea and plain git servers can't be listed. Their repos can be added one by one.

## Not wanted

- The `github:<owner>` / `gitlab:<group>` notation for setting up a context.
- Token fields in the app.
- A setting for archived repos on each server.
- A button or filter for archived repos in repo lists.
