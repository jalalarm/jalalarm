package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

var (
	projectAliases  = []string{"projects"}
	swimlaneAliases = []string{"swimlanes", "lane", "lanes"}
	taskAliases     = []string{"tasks"}
)

// textFlags are the title and description of a swimlane or task.
type textFlags struct{ title, description, file string }

func (t *textFlags) bind(c *cobra.Command, title bool) {
	if title {
		c.Flags().StringVar(&t.title, "title", "", "new title")
	}
	c.Flags().StringVar(&t.description, "description", "", "description, in Markdown")
	c.Flags().StringVar(&t.file, "description-file", "", "read the description from this .md file (- for stdin)")
}

// get is the description given, and whether there is one.
func (t *textFlags) get(cmd *cobra.Command) (string, bool, error) {
	text, file := cmd.Flags().Changed("description"), cmd.Flags().Changed("description-file")
	switch {
	case text && file:
		return "", false, usagef(cmd, "give --description or --description-file, not both")
	case file && t.file == "-":
		b, err := io.ReadAll(os.Stdin)
		return string(b), true, err
	case file:
		b, err := os.ReadFile(expand(t.file))
		return string(b), true, err
	}
	return t.description, text, nil
}

func idArg(cmd *cobra.Command, kind, s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, usagef(cmd, "a %s is given by its number, not %q (see jm get %s)", kind, s, map[string]string{"task": "task", "swimlane": "project"}[kind])
	}
	return id, nil
}

// ---------- project

func (a *app) createProject() *cobra.Command {
	return &cobra.Command{
		Use:     "project <name> -w <ws>",
		Aliases: projectAliases,
		Short:   "Create a project: a kanban board of swimlanes and tasks",
		Long: `Create a project: a kanban board. A swimlane is a larger piece of work with a
description; its tasks move through the columns ` + strings.Join(jm.TaskStatuses, ", ") + `.
-w is the workspace that features for its tasks are made in by default.`,
		Example: `  jm create project shop -w shop
  jm create swimlane "Login with SSO" --project shop --description-file sso.md
  jm create task "Add the endpoint" --swimlane 1
  jm run main -f feature/sso --task 1 -- claude`,
		Args: needArgs("project name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ws, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			if err := m.NewProject(args[0], ws.Name); err != nil {
				return err
			}
			fmt.Println("project", args[0], "created")
			return nil
		},
	}
}

func (a *app) setProject() *cobra.Command {
	return &cobra.Command{
		Use:     "project <name> -w <ws>",
		Aliases: projectAliases,
		Short:   "Change the default workspace of a project",
		Long:    `Change the workspace that features for a project's tasks are made in by default.`,
		Example: `  jm set project shop -w shop-2`,
		Args:    needArgs("project name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, ws, err := a.loadWS(cmd)
			if err != nil {
				return err
			}
			if err := m.SetProject(args[0], ws.Name); err != nil {
				return err
			}
			fmt.Println("project", args[0], "saved")
			return nil
		},
	}
}

// countTasks are the tasks of open swimlanes, and those that wait for the user.
func countTasks(p *jm.Project) (lanes, tasks, waiting int) {
	for _, s := range p.Swimlanes {
		if s.Finished {
			continue
		}
		lanes++
		for _, t := range s.Tasks {
			tasks++
			if t.Waiting {
				waiting++
			}
		}
	}
	return
}

func (a *app) getProjects() *cobra.Command {
	return &cobra.Command{
		Use:     "project [name]",
		Aliases: projectAliases,
		Short:   "List projects",
		Long:    `List projects with the number of open swimlanes, their tasks, and how many of these wait for you.`,
		Example: `  jm get project`,
		Args:    optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			all, err := m.Projects()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				p, err := m.LoadProject(args[0])
				if err != nil {
					return err
				}
				all = []*jm.Project{p}
			}
			t := newTable("NAME", "WORKSPACE", "SWIMLANES", "TASKS", "WAITING", "AGE")
			for _, p := range all {
				lanes, tasks, waiting := countTasks(p)
				t.add(p.Name, p.Workspace, strconv.Itoa(lanes), strconv.Itoa(tasks), strconv.Itoa(waiting), age(p.Created))
			}
			return t.print("No projects. Create one: jm create project <name> -w <ws>")
		},
	}
}

func (a *app) describeProject() *cobra.Command {
	return &cobra.Command{
		Use:     "project <name>",
		Aliases: projectAliases,
		Short:   "Show a project's swimlanes and their tasks",
		Long:    `Show the board of a project: every swimlane with its description and tasks. Finished swimlanes come last, without details.`,
		Example: `  jm describe project shop`,
		Args:    needArgs("project name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			p, err := m.LoadProject(args[0])
			if err != nil {
				return err
			}
			fmt.Printf("Name:       %s\nWorkspace:  %s\n", p.Name, p.Workspace)
			for _, s := range p.Swimlanes {
				if s.Finished {
					fmt.Printf("\nSwimlane %d: %s (finished)\n", s.ID, s.Title)
					continue
				}
				fmt.Printf("\nSwimlane %d: %s\n", s.ID, s.Title)
				if s.Description != "" {
					fmt.Println(indent(s.Description))
				}
				if err := taskTable(s.Tasks, false).print("  No tasks. Create one: jm create task <title> --swimlane " + fmt.Sprint(s.ID)); err != nil {
					return err
				}
			}
			if len(p.Swimlanes) == 0 {
				fmt.Printf("\nNo swimlanes. Create one: jm create swimlane <title> --project %s\n", p.Name)
			}
			return nil
		},
	}
}

func (a *app) deleteProject() *cobra.Command {
	return &cobra.Command{
		Use:     "project <name>",
		Aliases: projectAliases,
		Short:   "Delete a project with its swimlanes and tasks",
		Long:    `Delete a project with all its swimlanes and tasks. Features and their sessions stay.`,
		Example: `  jm delete project shop`,
		Args:    needArgs("project name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.RemoveProject(args[0]); err != nil {
				return err
			}
			fmt.Println("project", args[0], "deleted")
			return nil
		},
	}
}

// ---------- swimlane

func (a *app) createSwimlane() *cobra.Command {
	var text textFlags
	var project string
	c := &cobra.Command{
		Use:     "swimlane <title> --project <name>",
		Aliases: swimlaneAliases,
		Short:   "Create a swimlane: a larger piece of work with tasks",
		Long:    `Create a swimlane in a project. Agents that work on one of its tasks get its description too.`,
		Example: `  jm create swimlane "Login with SSO" --project shop --description-file sso.md`,
		Args:    needArgs("title"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			if project == "" {
				return usagef(cmd, "missing project: pass --project <name> (list them with jm get project)")
			}
			desc, _, err := text.get(cmd)
			if err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			id, err := m.NewSwimlane(project, args[0], desc)
			if err != nil {
				return err
			}
			fmt.Println("swimlane", id, "created")
			return nil
		},
	}
	text.bind(c, false)
	c.Flags().StringVar(&project, "project", "", "project it belongs to")
	return c
}

func (a *app) setSwimlane() *cobra.Command {
	var text textFlags
	var finished bool
	c := &cobra.Command{
		Use:     "swimlane <number>",
		Aliases: swimlaneAliases,
		Short:   "Change, finish or reopen a swimlane",
		Long:    `Change a swimlane. Only the flags given change. A finished one goes to the bottom of the board; --finished=false opens it again.`,
		Example: `  jm set swimlane 1 --finished
  jm set swimlane 1 --title "Login with SSO and passkeys"`,
		Args: needArgs("swimlane number"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			id, err := idArg(cmd, "swimlane", args[0])
			if err != nil {
				return err
			}
			var ch jm.SwimlaneChange
			if cmd.Flags().Changed("title") {
				ch.Title = &text.title
			}
			if desc, given, err := text.get(cmd); err != nil {
				return err
			} else if given {
				ch.Description = &desc
			}
			if cmd.Flags().Changed("finished") {
				ch.Finished = &finished
			}
			if ch == (jm.SwimlaneChange{}) {
				return usagef(cmd, "nothing to change: pass --title, --description, --description-file or --finished")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.SetSwimlane(id, ch); err != nil {
				return err
			}
			fmt.Println("swimlane", id, "saved")
			return nil
		},
	}
	text.bind(c, true)
	c.Flags().BoolVar(&finished, "finished", false, "finish it, or open it again with --finished=false")
	return c
}

func (a *app) deleteSwimlane() *cobra.Command {
	return &cobra.Command{
		Use:     "swimlane <number>",
		Aliases: swimlaneAliases,
		Short:   "Delete a swimlane with its tasks",
		Long:    `Delete a swimlane with all its tasks. Features stay. To keep it on the board, finish it instead: jm set swimlane <number> --finished.`,
		Example: `  jm delete swimlane 1`,
		Args:    needArgs("swimlane number"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.deleteByID(cmd, "swimlane", args[0], (*jm.Manager).RemoveSwimlane)
		},
	}
}

func (a *app) deleteByID(cmd *cobra.Command, kind, arg string, remove func(*jm.Manager, int64) error) error {
	if err := a.noScope(cmd); err != nil {
		return err
	}
	id, err := idArg(cmd, kind, arg)
	if err != nil {
		return err
	}
	m, err := a.manager()
	if err != nil {
		return err
	}
	if err := remove(m, id); err != nil {
		return err
	}
	fmt.Println(kind, id, "deleted")
	return nil
}

// ---------- task

func (a *app) createTask() *cobra.Command {
	var text textFlags
	var lane int64
	c := &cobra.Command{
		Use:     "task <title> --swimlane <number>",
		Aliases: taskAliases,
		Short:   "Create a task in a swimlane",
		Long:    `Create a task. It starts in the first column, ` + jm.TaskStatuses[0] + `. Start an agent on it with jm run --task.`,
		Example: `  jm create task "Add the endpoint" --swimlane 1 --description "POST /login/sso"`,
		Args:    needArgs("title"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			if lane == 0 {
				return usagef(cmd, "missing swimlane: pass --swimlane <number> (see jm describe project <name>)")
			}
			desc, _, err := text.get(cmd)
			if err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			id, err := m.NewTask(lane, args[0], desc)
			if err != nil {
				return err
			}
			fmt.Println("task", id, "created")
			return nil
		},
	}
	text.bind(c, false)
	c.Flags().Int64Var(&lane, "swimlane", 0, "number of the swimlane it belongs to")
	return c
}

func (a *app) setTask() *cobra.Command {
	var text textFlags
	var status string
	var lane int64
	var answered bool
	c := &cobra.Command{
		Use:     "task <number>",
		Aliases: taskAliases,
		Short:   "Change a task or move it to another column",
		Long: `Change a task. Only the flags given change. The columns are
` + strings.Join(jm.TaskStatuses, ", ") + `. -f links it to a feature, whose agents can
then move it; -f '' unlinks it.`,
		Example: `  jm set task 3 --status test
  jm set task 3 -f feature/sso
  jm set task 3 --description-file endpoint.md`,
		Args: needArgs("task number"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.ws != "" {
				return usagef(cmd, "%s does not take -w", cmd.CommandPath())
			}
			id, err := idArg(cmd, "task", args[0])
			if err != nil {
				return err
			}
			var ch jm.TaskChange
			given := cmd.Flags().Changed
			if given("title") {
				ch.Title = &text.title
			}
			if desc, given, err := text.get(cmd); err != nil {
				return err
			} else if given {
				ch.Description = &desc
			}
			if given("status") {
				ch.Status = &status
			}
			if given("swimlane") {
				ch.Swimlane = &lane
			}
			if given("feature") {
				ch.Feature = &a.feature
			}
			if answered {
				waiting := false
				ch.Waiting = &waiting
			}
			if ch == (jm.TaskChange{}) {
				return usagef(cmd, "nothing to change: pass --status, --title, --description, --description-file, --swimlane, -f or --answered")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			if err := m.SetTask(id, ch); err != nil {
				return err
			}
			fmt.Println("task", id, "saved")
			return nil
		},
	}
	text.bind(c, true)
	c.Flags().StringVar(&status, "status", "", "column: "+strings.Join(jm.TaskStatuses, ", "))
	c.Flags().Int64Var(&lane, "swimlane", 0, "move it to this swimlane of the project")
	c.Flags().BoolVar(&answered, "answered", false, "it no longer waits for you")
	return c
}

// taskTable lists tasks. INPUT is ! for those whose agent waits for the user.
func taskTable(tasks []*jm.Task, project bool) *table {
	t := newTable("TASK", "PROJECT", "STATUS", "INPUT", "FEATURE", "SESSION", "TITLE")
	for _, k := range tasks {
		input := "-"
		if k.Waiting {
			input = "!"
		}
		t.add(strconv.FormatInt(k.ID, 10), k.Project, k.Status, input, k.Feature, k.Session, k.Title)
	}
	if !project {
		t.drop("PROJECT")
	}
	return t
}

func (a *app) getTasks() *cobra.Command {
	var project string
	var waiting bool
	c := &cobra.Command{
		Use:     "task [--project <name>] [-f <feature>]",
		Aliases: taskAliases,
		Short:   "List tasks of open swimlanes; INPUT shows ! when an agent waits for you",
		Long: `List the tasks of all open swimlanes, or only those of a project or a feature.
INPUT is ! when the agent of a task waits for you: answer it in its session,
with jm attach.`,
		Example: `  jm get task --project shop
  jm get task --waiting`,
		Args: needArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.ws != "" {
				return usagef(cmd, "%s does not take -w", cmd.CommandPath())
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			all, err := m.Projects()
			if err != nil {
				return err
			}
			if project != "" {
				p, err := m.LoadProject(project)
				if err != nil {
					return err
				}
				all = []*jm.Project{p}
			}
			var tasks []*jm.Task
			for _, p := range all {
				for _, s := range p.Swimlanes {
					for _, t := range s.Tasks {
						if !s.Finished && (!waiting || t.Waiting) && (a.feature == "" || t.Feature == a.feature) {
							tasks = append(tasks, t)
						}
					}
				}
			}
			return taskTable(tasks, true).print("No tasks" + a.inScope() + ".")
		},
	}
	c.Flags().StringVar(&project, "project", "", "only tasks of this project")
	c.Flags().BoolVar(&waiting, "waiting", false, "only tasks that wait for you")
	return c
}

func (a *app) describeTask() *cobra.Command {
	return &cobra.Command{
		Use:     "task <number>",
		Aliases: taskAliases,
		Short:   "Show a task with its description and what its agent asks",
		Long:    `Show a task: its swimlane, column, feature, session, description, and what its agent asks if it waits for you.`,
		Example: `  jm describe task 3`,
		Args:    needArgs("task number"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			id, err := idArg(cmd, "task", args[0])
			if err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			t, s, err := m.LoadTask(id)
			if err != nil {
				return err
			}
			fmt.Printf("Task:      %d %s\nProject:   %s\nSwimlane:  %d %s\nStatus:    %s\nFeature:   %s\nSession:   %s\n",
				t.ID, t.Title, t.Project, s.ID, s.Title, t.Status, orNone(t.Feature), orNone(t.Session))
			if t.Waiting {
				fmt.Printf("Waiting:   its agent needs you")
				if t.Session != "" {
					fmt.Printf(": jm attach %s -f %s", t.Session, t.Feature)
				}
				fmt.Println()
			}
			if t.Question != "" {
				fmt.Printf("\nQuestion:\n%s\n", indent(t.Question))
			}
			if t.Description != "" {
				fmt.Printf("\nDescription:\n%s\n", indent(t.Description))
			}
			return nil
		},
	}
}

func (a *app) deleteTask() *cobra.Command {
	return &cobra.Command{
		Use:     "task <number>",
		Aliases: taskAliases,
		Short:   "Delete a task",
		Long:    `Delete a task. Its feature and sessions stay.`,
		Example: `  jm delete task 3`,
		Args:    needArgs("task number"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.deleteByID(cmd, "task", args[0], (*jm.Manager).RemoveTask)
		},
	}
}
