# jm

`jm` runs Claude and Codex agents in sandboxes across many git repos: a Go core (`pkg/jm`), a CLI (`internal/cli`, `cmd/jm`) and a desktop app (`cmd/jm-gui`).

## Requirements live in `spec/`

`spec/*.md` holds the major requirements: what the product must do and must not do. [`spec/README.md`](spec/README.md) lists the files.

- **Before changing behavior,** read the spec files for the area.
- **When a major requirement is added, changed or dropped, update `spec/` in the same change.** That covers the object model, what a page or form contains, commands and flags, file formats, how logins and repos are accessed, and every security rule.
- Write the requirement as it is now, not its history. Delete what no longer holds. A dropped feature that must not come back unasked goes under "Not wanted" in its file.
- Skip small things: wording, styling, refactoring and bug fixes that restore the specified behavior.
- If a request contradicts the spec, the request wins: do it, update the spec, and say so. The exception is `spec/security.md`: point out what would be weakened and ask first.

Keep `README.md` (for users) and command help in step with the spec too.

**The app and the CLI should be able to do the same.** `spec/features.md` lists every function and where each side has it: add a row for every new command or app call (a test checks it), and say so when one side lacks something.

## Checks

Run what the change touches; run all of it before calling a feature done.

- `go vet -tags e2e ./...`, `make test`
- `make gui-test` for `cmd/jm-gui`
- `make e2e` runs against real Docker Sandboxes (about 70 s, needs `sbx login`)
- `make build gui` builds both binaries

Tests must never use the developer's own logins or `~/.jalalarm`.
