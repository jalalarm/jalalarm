# Desktop app

For macOS and Linux. It does what the CLI does, on the same home.

## Navigation

- **Left menu:** Events come first, then Management with its agents, workspaces, each with its features and their sessions, projects, with a `!` where an agent waits for the user, and contexts. Sandboxes (usage and sbx kit) and settings are at the bottom. All entries of the top level look the same. Those with items can be folded, like each workspace and feature; the app remembers that.
- **Every page has a breadcrumb** that leads back.
- **Forms are pages, not popups.** Creating, editing, pushing and diffs each have a page. Only yes/no confirmations may pop up.
- Results and errors appear for a moment over the bottom of the page and disappear by themselves, errors later. Several are stacked, at most four at once; the others wait. One the mouse is on stays. Warnings about work in the background appear the same way. A yellow alert there, like that a feature's sandbox is stopped, stays until it no longer holds, the page is left or it is dismissed.

## Forms

Forms ask only for what is needed, with the name first. Explanations have one text style everywhere, and a field's stands between its label and its input.

| Form | Fields, in order |
|---|---|
| New workspace | Name, Contexts |
| Edit workspace | Contexts |
| New feature | Name, Repos, Ports, Image, start a session "main" with one of the agents |
| New image | Name, Agent, Container image |
| New session, new window | Name (session only), Agent, Command: picking an agent fills in its full command, which can be changed for this time |
| New manager agent | Name, Agent (Claude or Codex); it says that the agent runs without a sandbox |
| New project | Name, Default workspace |
| Edit project | Default workspace |
| New and edit swimlane | Title, Description |
| New task | Title, Description |
| Edit task | Title, Description, Feature |
| Start agent (on a task) | Feature, Agent, Command. The feature of the task or its swimlane is preselected |
| New context | Name, Prompt, Servers (with one checkbox to include archived repos), Local repos, Local folder with multiple repos (with max depth), Docs folders |

- **Repos of a feature are a table** with a **write** and a **read** checkbox per repo; ticking one clears the other. It shows repos the workspace's contexts offer, with a search box; what is ticked stays in view. No other repos can be added there: a repo has to be in one of the workspace's contexts.
- **Anything that can have several values is a list:** one row per item with a × and a way to add more. Text areas are only for free text, never for one item per line.
- **Folders are chosen with the system's folder dialog,** several at once on macOS. A path can also be typed.
- Text typed into an "add" box but not added yet is saved too.
- Settings that have no field are kept when a form is saved.

## Pages

- **A button that can't do anything now is disabled,** and its tooltip says why: a feature without writable repos has nothing to refresh, diff, fetch or push.
- **A button that creates or adds something stands on the left, right below the table or list the new item will be in,** also when that is empty. Buttons that act on a table's items, like push and fetch for repos, stand in the same row; only the create button is highlighted. New window stands after the last tab. Only actions on the page's own object, like Delete, are at the top right.
- **Every list of offered repos** can be searched and limited to all, local or remote repos, or to one server.
- **Workspace:** its features, contexts and request rules (masks to auto-approve, auto-approve read-only and auto-deny, edited on their own page, with examples of masks below the lists). Edit, at the top right, adds and removes contexts. While it has features it can't be deleted, and the button's tooltip says so.
- **Feature:** its repos with git status, sessions, ports and requests; add repos, fetch, push, diff. Start or Stop sandbox, at the top right, needs no session; stopping asks first while sessions run. The push page offers only repos that have commits. The pull or merge requests opened by pushing are listed with their links below the repos.
- **Session:** an embedded terminal with a tab per window. Closing a tab stops that window; leaving the page only detaches. It can also open in a terminal app of the computer. Text can be selected and copied even while a program has the mouse (Option-drag on macOS, Shift-drag on Linux); the page says how.
- **Context:** the same lists as its form, request rules like those of a workspace, also edited on their own page, the login of each server, and the repos it offers, with a search box. It only shows them; repos are added on the feature page.
- **Project:** the board: swimlanes as rows, columns as in [projects.md](projects.md). Tasks are dragged to another column or swimlane. A card shows its feature and a `!` that leads to the session when its agent waits. Finished swimlanes are at the bottom, collapsed. New task stands in the first column, New swimlane below the open ones.
- **Task:** what its agent asks, column, feature and session, description. Start agent uses an existing feature; New feature opens that form for the task and starts an agent on it.
- **Management:** the manager agents (see [management.md](management.md)), each with an embedded terminal, Stop and Delete.
- **Events:** the requests of agents. Answer each repo with write, read-only or deny, and packages with allow for this feature or deny. Below them is the history of all answered requests, newest first, including ones a rule approved.
- **Sandboxes, Usage:** every sandbox on the computer with its feature, state, agent, CPUs, memory, disk use, ports and last use, and the disk use of all. Start and Stop for those of features; Stop asks when sessions are running. Delete only for leftovers.
- **Sandboxes, sbx kit:** what new sandboxes are made from: the user's images; create, change, delete.
- **Settings:** the colors (system, light or dark; system by default, and it follows changes at once), the terminal app that sessions open in (of those installed; kept by the app, like the colors), the agents with their commands, the agent tool server and the Claude token. A token is either set and can be deleted, or missing and can be added; it is never shown.

The app serves the agent tools while it runs, unless a `jm mcp` already does.

The chosen colors apply to every page and to the embedded terminals, whose text stays readable on light too. The choice is kept by the app, not in the home.

## Preview

`make gui-preview` shows the page in a browser with sample data, so the design can be reviewed without running the app.

## Not wanted

- Adding repos to a feature from the context page.
- Adding repos by address or folder in the new feature form or on Add repos.
- Renaming a workspace.
- An activity log.
- A choice to push with uncommitted changes.
- Memory and CPU fields, and request rules in the context form: they have their own page.
- Default repos, notification, SSH key and policy fields in the context form.
- A choice of host, or anything about remote hosts.
