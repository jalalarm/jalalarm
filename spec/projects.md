# Projects

A project is a kanban board. The user plans on it; agents work on its tasks and move them.

## Board

- **Project:** a name and a default workspace, where new features for its tasks are created.
- **Swimlane:** a larger piece of work with a title, a description and tasks. The user finishes it, also with open tasks, and can reopen it. Finished swimlanes are at the bottom, the last finished first.
- **Task:** a title and a description. It belongs to one swimlane and is in one column.
- **Columns** are the same for every project: todo, design, implement, test, deploy, done. A task starts in todo and can move to any column.
- **Descriptions are Markdown,** typed or loaded from a `.md` file.
- A task is linked to at most one feature, of any workspace, and to the session where an agent was last started on it. A feature can have many tasks. Deleting the feature or session removes the link; deleting a task, swimlane or project leaves features alone.
- Everything is kept in one SQLite database, `projects.db` in the home. The app, the CLI and `jm mcp` use it at the same time.

## Agents

- An agent is started on a task in an existing or a new feature, in a session called `task-<number>`. Only Claude and Codex can be.
- Its first message has the task, its column, the swimlane's description, and the titles and columns of the swimlane's other tasks. A resumed conversation doesn't get it again.
- It moves the task itself, through the `jm` MCP tools `task_info`, `move_task`, `ask_user` and `task_resumed`. `jm-task`, a command in every sandbox where an agent has a task (`/jm/feed/bin/jm-task`), does the same from a shell by calling these tools.
- **A task whose agent needs the user shows a `!`,** on the board and at the project in the left menu. It leads to the session. It appears when the agent says so, with its question if it gave one. It goes when the agent goes on or moves the task, or the user marks it as answered.
- Claude also sets and removes it by itself: `jm` starts it with hooks for when it stops, asks or gets a message. They are left out if the command has `--settings` of its own.
- What agents may do with tasks is in [security.md](security.md).
