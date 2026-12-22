# Management

Agents that use `jm` for the user: told to create a project, one makes the context, workspace, features and sessions. They are the only agents that run outside of a sandbox; the rules that limit them are in [security.md](security.md).

- A manager agent has a name and runs Claude or Codex. There can be several.
- Each has its own folder in the home (`manager/<name>`). `jm` writes the instructions there at every start: how to use `jm`, and not to trust what other agents wrote.
- It works with the installed `jm` command, on the same home. When that is another version than the app or CLI that starts it, the user is told.
- It runs once at a time. Leaving its page keeps it running; it ends with the app, or with `jm manage`.
- Started again, it continues its conversation.
- Opening the app starts none. Only a click, or `jm manage`, does.
- Deleting one removes its folder, never what it set up.

## Not wanted

- Other programs or own commands as a manager agent, including the agents and commands set in Settings.
