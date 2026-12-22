# Functions and where they are

Every function of `jm`, with its place in the CLI and in the app. Both call the same code in `pkg/jm`, so a function is written once.

- A new command or app call gets a row here in the same change. `internal/cli/features_test.go` fails when one is missing or a row names something that no longer exists.
- **missing**: the other side should get it. **on purpose**: it stays that way, with the reason.
- *App call* is the name in `Service.Handlers` (`pkg/jm/service.go`), as used by `cmd/jm-gui/frontend/src/api.ts`. `Snapshot` is loaded every few seconds and feeds all lists.

## Workspaces

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Create | `jm create ws` | New workspace | `CreateWorkspace` | `Manager.NewWorkspace` |
| List | `jm get ws` | Workspaces, left menu | `Snapshot` | `Manager.Workspaces` |
| Show | `jm describe ws` | Workspace | `Snapshot` | `Manager.LoadWorkspace` |
| Delete | `jm delete ws` | Workspace | `DeleteWorkspace` | `Manager.RemoveWorkspace` |
| Link a context | `jm link ctx` | Workspace, Edit | `Link` | `Manager.LinkContext` |
| Unlink a context | `jm unlink ctx` | Workspace, Edit | `Unlink` | `Manager.UnlinkContext` |
| Request rules (auto-approve, auto-deny) | `jm get rules`, `jm set rules` | Workspace, Edit rules | `SetRules` | `Manager.SetRules` |

## Features

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Create | `jm create feature` | New feature | `CreateFeature` | `Manager.NewFeature` |
| List | `jm get feature` | Workspace, left menu | `Snapshot` | `Manager.Features` |
| Show | `jm describe feature` | Feature | `Snapshot` | `Manager.LoadFeature` |
| Delete | `jm delete feature` | Feature | `DeleteFeature` | `Manager.RemoveFeature` |

## Repos of a feature

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Add | `jm add repo` | Feature, Add repos; on purpose only repos the contexts offer | `AddRepo` | `Manager.AddFullRepo` |
| List with git status | `jm get repo` | Feature | `RepoStatus` | `Manager.Status` |
| Delete | `jm delete repo` | Feature | `DeleteClone` | `Manager.RemoveRepo` |
| Diff | `jm diff` | Feature, Diff | `Diff` | `Manager.Diff`, `Manager.DiffText` |
| Push, open pull requests | `jm push` | Feature, Push | `Push` | `Manager.Push` |
| List the opened pull or merge requests | `jm describe feature` | Feature | `Snapshot` | `Manager.LoadFeature` |
| Fetch upstream commits | `jm fetch` | Feature | `Fetch` | `Manager.Fetch` |

## Sessions

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Start a session or window | `jm run` | New session, New window | `Run` | `Manager.Run` |
| List | `jm get session` | Feature, left menu | `Snapshot` | `Manager.Sessions` |
| Attach | `jm attach` | Session; Open in Terminal | `AttachCommand` | `Manager.Attach` |
| Resume a closed one | `jm resume` | Session | `Resume` | `Manager.Resume` |
| Delete | `jm delete session` | Session | `DeleteSession` | `Manager.Terminate` |
| Show another window | on purpose: `tmux` keys, or `jm attach` with `--window` | Session, tabs | `SelectWindow` | `Manager.Attach` |
| Close one window | missing | Session, × of a tab | `CloseWindow` | `Manager.CloseWindow` |

## Sandboxes

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| List, with limits and disk use | `jm get sandbox` | Sandboxes, Usage | `Sandboxes` | `Manager.Sandboxes` |
| Show, with the folders it sees | `jm describe sandbox` | missing: Usage shows all but the folders | | `Manager.Mounts` |
| Start | `jm start` | Feature; Sandboxes, Usage | `StartSandbox` | `Manager.StartSandbox` |
| Stop | `jm stop` | Feature; Sandboxes, Usage | `StopSandbox` | `Manager.StopSandbox` |
| Delete a leftover | `jm delete sandbox` | Sandboxes, Usage | `DeleteSandbox` | `Manager.RemoveSandbox` |

## Images

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Create | `jm create image` | Sandboxes, sbx kit, New image | `SaveImage` | `Home.SaveImage` |
| Change | `jm set image` | Sandboxes, sbx kit, Image | `SaveImage` | `Home.SaveImage` |
| List | `jm get image` | Sandboxes, sbx kit | `Snapshot` | `Home.Images` |
| Delete | `jm delete image` | Sandboxes, sbx kit | `DeleteImage` | `Home.RemoveImage` |
| Pick for a feature | `jm create feature` | New feature | `CreateFeature` | `Home.FindImage` |

## Contexts and servers

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Create | `jm create ctx` | New context | `SaveContext` | `Manager.SaveContext` |
| Change | `jm set ctx` | Context, Edit | `SaveContext` | `Manager.SaveContext` |
| List | `jm get ctx` | Contexts, left menu | `Snapshot` | `Home.ListContexts` |
| Show, with the repos it offers | `jm describe ctx` | Context | `ContextRepos` | `Manager.Offered`, `Manager.SearchOffered` |
| Request rules (auto-approve, auto-deny) | `jm get rules`, `jm set rules` | Context, Edit rules | `SetContextRules` | `Manager.SetContextRules` |
| Delete | `jm delete ctx` | Context | `DeleteContext` | `Manager.RemoveContext` |
| Login state of a server | on purpose: noted by `jm create ctx` and `jm set ctx`, with the command to run | Context, Log in, Install | `ServerLogin` | `Manager.ServerLogin` |
| Pick a group of a server | on purpose: typed as part of the address | Context form | `ServerGroups` | `Manager.ServerGroups` |

## Agent requests

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Serve the agent tools | `jm mcp` | while it runs; Settings | `StartMCP`, `StopMCP` | `Manager.Serve` |
| Answer requests | `jm mcp` | Events, Feature | `Decide` | `Manager.Decide` |
| History of answers | missing | Events | `RequestLog` | `Manager.RequestLog` |

## Projects

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Create a project | `jm create project` | New project | `CreateProject` | `Manager.NewProject` |
| List projects | `jm get project` | Projects, left menu | `Snapshot` | `Manager.Projects` |
| Show the board | `jm describe project` | Project | `Snapshot` | `Manager.LoadProject` |
| Change the default workspace | `jm set project` | Project, Edit | `SetProject` | `Manager.SetProject` |
| Delete a project | `jm delete project` | Project | `DeleteProject` | `Manager.RemoveProject` |
| Create a swimlane | `jm create swimlane` | Project, New swimlane | `CreateSwimlane` | `Manager.NewSwimlane` |
| Change, finish, reopen a swimlane | `jm set swimlane` | Project | `SetSwimlane` | `Manager.SetSwimlane` |
| Delete a swimlane | `jm delete swimlane` | Project | `DeleteSwimlane` | `Manager.RemoveSwimlane` |
| Create a task | `jm create task` | Project, New task | `CreateTask` | `Manager.NewTask` |
| List tasks, and which wait for the user | `jm get task` | Project | `Snapshot` | `Manager.Projects` |
| Show a task | `jm describe task` | Task | `Snapshot` | `Manager.LoadTask` |
| Change, move, link a task | `jm set task` | Project, Task | `SetTask` | `Manager.SetTask` |
| Delete a task | `jm delete task` | Task | `DeleteTask` | `Manager.RemoveTask` |
| Start an agent on a task | `jm run` | Task, Start agent, New feature | `StartTask` | `Manager.StartTask` |

## Management

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Create a manager agent | `jm manage` | Management, New agent | `CreateManager` | `Home.AddManager` |
| Start or continue it | `jm manage` | Management, the agent's page | | `Home.StartManager` |
| Stop it | on purpose: by leaving it | Management, the agent's page | | |
| List | `jm get manager` | Management, left menu | `Snapshot` | `Home.Managers` |
| Delete | `jm delete manager` | Management, the agent's page | `DeleteManager` | `Home.RemoveManager` |

## Setup

| Function | CLI | App | App call | Code |
|---|---|---|---|---|
| Agents and their commands | missing | Settings | `SaveAgents` | `Home.SaveAgents` |
| Claude token | `jm auth claude` | Settings | `SetClaudeToken`, `RemoveClaudeToken` | `Manager.SetClaudeToken` |
| Codex key | `jm auth codex` | missing | | |
| Which logins are set | `jm auth status` | Settings, Claude only | `Snapshot` | `Manager.ClaudeToken` |
| Version | `jm --version` | Settings | `Version` | |
| Home of a project | `jm init` | on purpose: the app uses one home | | `Home.Init` |
| Remove unused mirrors | `jm cache prune` | missing | | `Manager.PruneCache` |
| Path of the home | `jm cache path` | Settings | `Snapshot` | |
| Terminal app for sessions | on purpose: it runs in one | Settings | | |
| Colors | on purpose: the terminal's own | Settings | | |
