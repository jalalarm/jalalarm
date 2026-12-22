# Command line

- Commands are `jm <verb> <type> [name] [flags]`, like kubectl. Types: `ws`, `feature`, `ctx`, `session`, `repo`, `sandbox`, `image`, `rules`, `manager`, `project`, `swimlane`, `task`.
- **No defaults:** commands name their workspace with `-w` or their feature with `-f`.
- Repos are given by full path (see [core.md](core.md)).
- `get` always prints a table; `describe` shows one object in detail.
- Errors say what to do next. An unknown or removed flag is an error, never ignored.
- Every command has help with examples.

## Commands that carry requirements

| Command | Requirement |
|---|---|
| `create ws <name> [-c ctx]...` | A name and contexts, nothing else |
| `create feature <name> -w <ws> [-r repo]... [--read repo]...` | `-r` for writing, `--read` for read-only; also `-p port`, and `--image` or `--agent` |
| `add repo` / `delete repo <repo>... -f <feature>` | Repos belong to features, so `-w` is refused |
| `create ctx` / `set ctx <name>` | `--prompt`, `--server` with `--type`, `--archived` (for all servers), `--local`, `--local-root`, `--local-depth`, `--docs`, `--ssh-key`, `--policy`; `set` changes only what is given |
| `push -f <feature> [--pr]` | Pushes commits only; repos without new ones are skipped. `--upstream` pushes local repos to their origin too |
| `get sandbox` / `describe sandbox -f <feature>` | All sandboxes of the computer; one with the folders it sees |
| `start` / `stop -f <feature>` | The feature's sandbox. `stop` doesn't ask |
| `delete sandbox <name>` | Leftovers only (see [core.md](core.md)) |
| `create image <name> --template <container image> [--agent a]` / `set image` | `set` changes only what is given |
| `get image` | The user's images, then the stock ones |
| `set rules <ws/name or ctx/name>` | `--approve`, `--approve-read` and `--deny`; each replaces its list, `''` empties it, the others stay |
| `get rules` | One row per mask, of all workspaces and contexts or of one |
| `manage [name] [--agent claude or codex]` | Starts or continues a manager agent (see [management.md](management.md)) in this terminal; creates it if needed |
| `create project <name> -w <ws>` / `set project` | `-w` is the default workspace |
| `create swimlane <title> --project <name>` / `create task <title> --swimlane <number>` | `--description` or `--description-file <file.md>`. Both are named by their number afterwards |
| `set swimlane <number>` / `set task <number>` | `set` changes only what is given: `--finished`; `--status`, `--swimlane`, `-f`, `--answered` |
| `get task` | Tasks of open swimlanes, with `!` where an agent waits for the user; `--project`, `--waiting`, `-f` |
| `run ... --task <number>` | Starts Claude or Codex on a task (see [projects.md](projects.md)) |
| `mcp` | Serves the agent tools and asks the user about requests |

- `--server`, `--local` and `--local-root` add to their lists; `--clear-servers` and `--clear-local` empty them first. `--docs` replaces its list.
- Ports can be set only when a feature is created.

## Not wanted

- Repos on workspaces (`create ws -r`, `add repo -w`).
- Flags for request rules on `create` or `set ctx` (`set rules` does it), and flags for memory, CPUs, default repos, notifications, or `--remote`.
- Commands for remote hosts.
