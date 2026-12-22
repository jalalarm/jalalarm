package jm

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// How agents work on tasks: they start with the task as their first message,
// and move it with the jm tools, or with jm-task in a shell. Agents reach only
// the tasks linked to their own feature.

// taskCLI is the jm-task command. It lies in the feed mount, which every
// sandbox has and no agent can write to.
//
//go:embed task_cli.sh
var taskCLI []byte

// TaskCLI is where jm-task appears in a sandbox.
const TaskCLI = FeedMount + "/bin/jm-task"

func (m *Manager) writeTaskCLI(ft *Feature) error {
	dir := filepath.Join(m.feedDir(ft.Slug), "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, "jm-task"), taskCLI, 0o755)
}

// takesTask tells whether a command takes a first message as an argument.
func takesTask(argv []string) bool {
	return len(argv) > 0 && slices.Contains([]string{"claude", "codex"}, filepath.Base(argv[0]))
}

// StartTask starts an agent on a task in a new session, called task-<id>, and
// returns the session's name. Exact is as in RunOpts.
func (m *Manager) StartTask(ctx context.Context, id int64, ft *Feature, argv []string, exact bool) (string, error) {
	recs, err := m.sessionRecords(ft)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("task-%d", id)
	for i := 2; slices.ContainsFunc(recs, func(r *SessionRecord) bool { return r.Name == name }); i++ {
		name = fmt.Sprintf("task-%d-%d", id, i)
	}
	return name, m.Run(ctx, ft, name, argv, RunOpts{Detach: true, Exact: exact, Task: id})
}

// linkTask notes where an agent works on a task.
func (m *Manager) linkTask(id int64, ft *Feature, session string) error {
	err := m.updateTask(id, func(_ *sql.Tx, t *Task) error {
		t.Feature, t.Session = ft.Name, session
		t.answered()
		return nil
	})
	if err != nil {
		return err
	}
	return m.WriteAgentDocs(ft)
}

// withTask adds a window's task to its command: as the first message unless
// the conversation goes on, and for claude hooks that say when it waits for the user.
func (m *Manager) withTask(ft *Feature, win WindowRecord, argv []string, resumed bool) ([]string, error) {
	if win.Task == 0 {
		return argv, nil
	}
	var add []string
	if !resumed || !isClaude(argv) {
		t, s, err := m.LoadTask(win.Task)
		if err != nil {
			if resumed {
				return argv, nil // deleted meanwhile
			}
			return nil, err
		}
		add = append(add, taskPrompt(t, s))
	}
	if err := m.writeTaskCLI(ft); err != nil {
		return nil, err
	}
	if isClaude(argv) && !slices.ContainsFunc(argv, func(a string) bool { return a == "--settings" || strings.HasPrefix(a, "--settings=") }) {
		add = append(add, "--settings", taskHooks(win.Task))
	}
	// First, as an option that takes several values would swallow the message.
	return slices.Concat(argv[:1], add, argv[1:]), nil
}

// taskHooks are claude settings that mark a task as waiting when claude stops
// or asks, and as resumed when the user answers. They print nothing, as claude
// would read it, and never fail.
func taskHooks(id int64) string {
	run := func(cmd string) map[string]any {
		return map[string]any{"type": "command", "timeout": 30, "command": fmt.Sprintf("sh %s %s %d >/dev/null 2>&1 || true", TaskCLI, cmd, id)}
	}
	on := func(matcher, cmd string) map[string]any {
		h := map[string]any{"hooks": []any{run(cmd)}}
		if matcher != "" {
			h["matcher"] = matcher
		}
		return h
	}
	const asks = "AskUserQuestion|ExitPlanMode"
	b, _ := json.Marshal(map[string]any{"hooks": map[string]any{
		"Stop":             []any{on("", "ask")},
		"Notification":     []any{on("permission_prompt", "ask")},
		"PreToolUse":       []any{on(asks, "ask")},
		"PostToolUse":      []any{on(asks, "resume")},
		"UserPromptSubmit": []any{on("", "resume")},
	}})
	return string(b)
}

// taskText describes a task with its swimlane and the other tasks of it.
func taskText(t *Task, s *Swimlane) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task %d of project %s: %s\n", t.ID, t.Project, t.Title)
	if t.Description != "" {
		fmt.Fprintf(&b, "\n<description>\n%s\n</description>\n", t.Description)
	}
	fmt.Fprintf(&b, "\nIt is in column %s. The columns are %s.\n", t.Status, strings.Join(TaskStatuses, ", "))
	fmt.Fprintf(&b, "\n## It is part of: %s\n", s.Title)
	if s.Description != "" {
		fmt.Fprintf(&b, "\n<description>\n%s\n</description>\n", s.Description)
	}
	const most = 50
	var others []string
	for _, o := range s.Tasks {
		if o.ID != t.ID && len(others) < most {
			others = append(others, fmt.Sprintf("- %s (task %d, %s)", o.Title, o.ID, o.Status))
		}
	}
	if len(others) > 0 {
		fmt.Fprintf(&b, "\nIts other tasks, which are not yours unless the user says so:\n\n%s\n", strings.Join(others, "\n"))
	}
	return b.String()
}

// taskPrompt is the first message of an agent that starts on a task.
func taskPrompt(t *Task, s *Swimlane) string {
	return "Work on this task.\n\n# " + taskText(t, s) + fmt.Sprintf(`
## Keep the board up to date

Use the `+"`jm`"+` MCP tools, or `+"`%s`"+` in a shell:

- `+"`move_task`"+`: when you start the work of a column, and to done when all of it is finished. Go on from the column the task is in.
- `+"`ask_user`"+`: before you stop because you need an answer, an approval or a push from the user.
- `+"`task_resumed`"+`: when you go on after that.
`, TaskCLI)
}

// ---- tools

type taskIn struct {
	Task int64 `json:"task,omitempty" jsonschema:"number of the task; may be left out if this feature has only one"`
}

type moveTaskIn struct {
	taskIn
	Column string `json:"column" jsonschema:"todo, design, implement, test, deploy or done"`
}

type askUserIn struct {
	taskIn
	Question string `json:"question,omitempty" jsonschema:"what you need, in one or two sentences"`
}

// agentTask is the number of a task an agent of a feature means.
func (m *Manager) agentTask(feature string, id int64) (int64, error) {
	tasks, err := m.FeatureTasks(feature)
	if err != nil {
		return 0, errors.New("the board can't be read right now")
	}
	var have []string
	for _, t := range tasks {
		if t.ID == id || id == 0 && len(tasks) == 1 {
			return t.ID, nil
		}
		have = append(have, fmt.Sprintf("%d (%s)", t.ID, t.Title))
	}
	if len(have) == 0 {
		return 0, errors.New("this feature has no tasks")
	}
	return 0, fmt.Errorf("say which task of this feature you mean: %s", strings.Join(have, ", "))
}

// agentChange changes a task for an agent, which must be of its feature.
func (m *Manager) agentChange(feature string, id int64, change func(*Task) error) (*Task, error) {
	id, err := m.agentTask(feature, id)
	if err != nil {
		return nil, err
	}
	var after *Task
	err = m.updateTask(id, func(_ *sql.Tx, t *Task) error {
		if t.Feature != feature {
			return errors.New("the task is no longer linked to this feature")
		}
		after = t
		return change(t)
	})
	return after, err
}

func (m *Manager) addTaskTools(s *mcp.Server, feature string) {
	text := func(format string, a ...any) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, a...)}}}, nil, nil
	}
	mcp.AddTool(s, &mcp.Tool{Name: "task_info", Description: "Show a task of the user's project board that this feature works on: description, column, swimlane and the other tasks of it."},
		func(_ context.Context, _ *mcp.CallToolRequest, in taskIn) (*mcp.CallToolResult, any, error) {
			id, err := m.agentTask(feature, in.Task)
			if err != nil {
				return nil, nil, err
			}
			t, lane, err := m.LoadTask(id)
			if err != nil {
				return nil, nil, err
			}
			return text("%s", taskText(t, lane))
		})
	mcp.AddTool(s, &mcp.Tool{Name: "move_task", Description: "Move a task of this feature to another column of the user's project board. Do it when you start the work of that column, and to done when everything is finished."},
		func(_ context.Context, _ *mcp.CallToolRequest, in moveTaskIn) (*mcp.CallToolResult, any, error) {
			t, err := m.agentChange(feature, in.Task, func(t *Task) error {
				t.answered()
				return t.move(in.Column)
			})
			if err != nil {
				return nil, nil, err
			}
			return text("Task %d is in %s.", t.ID, t.Status)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "ask_user", Description: "Show the user on the project board that a task of this feature needs them. Call it before you stop to wait for an answer, an approval or a push. It does not wait: ask in your message too, the user answers there."},
		func(_ context.Context, _ *mcp.CallToolRequest, in askUserIn) (*mcp.CallToolResult, any, error) {
			q := plainText(in.Question[:min(len(in.Question), maxQuestion)])
			t, err := m.agentChange(feature, in.Task, func(t *Task) error {
				// Claude's hook asks nothing: it must not undo done, or a question.
				if q == "" && t.Status == statusDone {
					return nil
				}
				t.Waiting = true
				if q != "" {
					t.Question = q
				}
				return nil
			})
			if err != nil {
				return nil, nil, err
			}
			if !t.Waiting {
				return text("Task %d is done.", t.ID)
			}
			return text("The user sees that task %d needs them. Now ask in your message and stop.", t.ID)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "task_resumed", Description: "Take back ask_user: the user has answered and you go on with the task."},
		func(_ context.Context, _ *mcp.CallToolRequest, in taskIn) (*mcp.CallToolResult, any, error) {
			t, err := m.agentChange(feature, in.Task, func(t *Task) error { t.answered(); return nil })
			if err != nil {
				return nil, nil, err
			}
			return text("Task %d no longer waits for the user.", t.ID)
		})
}
