package jm

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure Go, so jm builds without a C compiler
)

// Projects are kanban boards: swimlanes with tasks that move through
// TaskStatuses. They are kept in projects.db of the home, which the app, the
// CLI and jm mcp use at the same time.

// TaskStatuses are the columns of every board, in the order of the work.
var TaskStatuses = []string{"todo", "design", "implement", "test", "deploy", "done"}

const statusDone = "done"

// Project is a board. New features for its tasks are made in its workspace.
type Project struct {
	Name      string      `json:"name"`
	Workspace string      `json:"workspace"`
	Created   time.Time   `json:"created"`
	Swimlanes []*Swimlane `json:"swimlanes"` // open ones, then the finished, last finished first
}

// Swimlane is a larger piece of work, split into tasks. Descriptions, also of
// tasks, are Markdown.
type Swimlane struct {
	ID          int64     `json:"id"`
	Project     string    `json:"project"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Finished    bool      `json:"finished"`
	Created     time.Time `json:"created"`
	Tasks       []*Task   `json:"tasks"`
}

// Task is one card. Feature and Session say where an agent works on it.
type Task struct {
	ID          int64     `json:"id"`
	Project     string    `json:"project"`
	Swimlane    int64     `json:"swimlane"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Feature     string    `json:"feature"`
	Session     string    `json:"session"`
	Waiting     bool      `json:"waiting"`  // its agent needs the user
	Question    string    `json:"question"` // what the agent asks, if it said
	Created     time.Time `json:"created"`
}

const (
	maxTitle       = 200   // bytes, like the others
	maxDescription = 50000 // two are passed to agents as one argument, which may have 128 KB
	maxQuestion    = 1000
)

// boardDB is the open projects.db.
type boardDB struct {
	mu sync.Mutex
	db *sql.DB
}

const boardSchema = `
CREATE TABLE projects (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	workspace TEXT NOT NULL,
	created INTEGER NOT NULL
);
CREATE TABLE swimlanes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	description TEXT NOT NULL,
	finished INTEGER NOT NULL DEFAULT 0, -- when, or 0
	created INTEGER NOT NULL
);
CREATE INDEX swimlanes_project ON swimlanes(project_id);
CREATE TABLE tasks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	swimlane_id INTEGER NOT NULL REFERENCES swimlanes(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	description TEXT NOT NULL,
	status TEXT NOT NULL,
	feature TEXT NOT NULL DEFAULT '',
	session TEXT NOT NULL DEFAULT '',
	waiting INTEGER NOT NULL DEFAULT 0,
	question TEXT NOT NULL DEFAULT '',
	created INTEGER NOT NULL
);
CREATE INDEX tasks_swimlane ON tasks(swimlane_id);
CREATE INDEX tasks_feature ON tasks(feature);
PRAGMA user_version = 1;`

// boardDB opens projects.db, making it if needed.
func (m *Manager) boardDB() (*sql.DB, error) {
	m.board.mu.Lock()
	defer m.board.mu.Unlock()
	if m.board.db != nil {
		return m.board.db, nil
	}
	path := m.Home.Path("projects.db")
	// SQLite would make it readable for others.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	// immediate: a transaction that reads first could otherwise fail when it writes.
	u := url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	err = inTx(db, func(tx *sql.Tx) error {
		var v int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		switch v {
		case 0:
			_, err := tx.Exec(boardSchema)
			return err
		case 1:
			return nil
		}
		return errors.New("it was made by a newer jm; update this one")
	})
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	m.board.db = db
	return db, nil
}

func inTx(db *sql.DB, f func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *Manager) boardTx(f func(*sql.Tx) error) error {
	db, err := m.boardDB()
	if err != nil {
		return err
	}
	return inTx(db, f)
}

// boardExec runs one statement on an object and says so when it is not there.
func (m *Manager) boardExec(missing error, query string, args ...any) error {
	return m.boardTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 && missing != nil {
			return missing
		}
		return nil
	})
}

func noProject(name string) error {
	return fmt.Errorf("project %q not found (list them: jm get project)", name)
}
func noSwimlane(id int64) error {
	return fmt.Errorf("swimlane %d not found (list them: jm describe project <name>)", id)
}
func noTask(id int64) error { return fmt.Errorf("task %d not found (list them: jm get task)", id) }

// ---- reading

// Projects are all boards with their swimlanes and tasks, sorted by name.
func (m *Manager) Projects() ([]*Project, error) {
	var out []*Project
	err := m.boardTx(func(tx *sql.Tx) (err error) {
		out, err = readProjects(tx)
		return err
	})
	return out, err
}

func readProjects(tx *sql.Tx) ([]*Project, error) {
	var out []*Project
	byID := map[int64]*Project{}
	err := eachRow(tx, func(scan func(...any) error) error {
		p := &Project{Swimlanes: []*Swimlane{}}
		var id, created int64
		if err := scan(&id, &p.Name, &p.Workspace, &created); err != nil {
			return err
		}
		p.Created = time.Unix(created, 0).UTC()
		byID[id] = p
		out = append(out, p)
		return nil
	}, "SELECT id, name, workspace, created FROM projects ORDER BY name")
	if err != nil {
		return nil, err
	}
	lanes := map[int64]*Swimlane{}
	err = eachRow(tx, func(scan func(...any) error) error {
		s := &Swimlane{Tasks: []*Task{}}
		var project, created int64
		if err := scan(&s.ID, &project, &s.Title, &s.Description, &s.Finished, &created); err != nil {
			return err
		}
		p := byID[project]
		s.Project, s.Created = p.Name, time.Unix(created, 0).UTC()
		lanes[s.ID] = s
		p.Swimlanes = append(p.Swimlanes, s)
		return nil
	}, "SELECT id, project_id, title, description, finished > 0, created FROM swimlanes ORDER BY finished > 0, finished DESC, id")
	if err != nil {
		return nil, err
	}
	err = eachRow(tx, func(scan func(...any) error) error {
		t := &Task{}
		var created int64
		if err := scan(&t.ID, &t.Swimlane, &t.Title, &t.Description, &t.Status, &t.Feature, &t.Session, &t.Waiting, &t.Question, &created); err != nil {
			return err
		}
		s := lanes[t.Swimlane]
		t.Project, t.Created = s.Project, time.Unix(created, 0).UTC()
		s.Tasks = append(s.Tasks, t)
		return nil
	}, "SELECT id, swimlane_id, title, description, status, feature, session, waiting, question, created FROM tasks ORDER BY id")
	return out, err
}

func eachRow(tx *sql.Tx, f func(scan func(...any) error) error, query string, args ...any) error {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// LoadProject is one board.
func (m *Manager) LoadProject(name string) (*Project, error) {
	all, err := m.Projects()
	if err != nil {
		return nil, err
	}
	for _, p := range all {
		if p.Name == name {
			return p, nil
		}
	}
	return nil, noProject(name)
}

// LoadTask is one task with its swimlane.
func (m *Manager) LoadTask(id int64) (*Task, *Swimlane, error) {
	var t *Task
	var s *Swimlane
	err := m.boardTx(func(tx *sql.Tx) (err error) {
		t, s, err = findTask(tx, id)
		return err
	})
	return t, s, err
}

func findTask(tx *sql.Tx, id int64) (*Task, *Swimlane, error) {
	all, err := readProjects(tx)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range all {
		for _, s := range p.Swimlanes {
			for _, t := range s.Tasks {
				if t.ID == id {
					return t, s, nil
				}
			}
		}
	}
	return nil, nil, noTask(id)
}

// FeatureTasks are the tasks agents of a feature work on.
func (m *Manager) FeatureTasks(feature string) ([]*Task, error) {
	all, err := m.Projects()
	if err != nil {
		return nil, err
	}
	var out []*Task
	for _, p := range all {
		for _, s := range p.Swimlanes {
			for _, t := range s.Tasks {
				if t.Feature == feature {
					out = append(out, t)
				}
			}
		}
	}
	return out, nil
}

// ---- changing

func cleanTitle(s string) (string, error) {
	s = oneLine(s)
	if s == "" {
		return "", errors.New("missing title")
	}
	if len(s) > maxTitle {
		return "", fmt.Errorf("the title is too long: at most %d characters, put the rest in the description", maxTitle)
	}
	return s, nil
}

func cleanDescription(s string) (string, error) {
	s = plainText(s)
	if len(s) > maxDescription {
		return "", fmt.Errorf("the description is too long: at most %d characters", maxDescription)
	}
	return s, nil
}

// plainText keeps line breaks and tabs, but no other control characters.
func plainText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' || r >= 0x7f && r < 0xa0 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "")))
}

// NewProject creates a board whose features go to a workspace.
func (m *Manager) NewProject(name, workspace string) error {
	if err := validName("project", name); err != nil {
		return err
	}
	return m.withWorkspace(workspace, func() error {
		return m.boardTx(func(tx *sql.Tx) error {
			var n int
			if err := tx.QueryRow("SELECT count(*) FROM projects WHERE name = ?", name).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return fmt.Errorf("project %q already exists", name)
			}
			_, err := tx.Exec("INSERT INTO projects (name, workspace, created) VALUES (?, ?, ?)", name, workspace, time.Now().Unix())
			return err
		})
	})
}

// SetProject changes the default workspace of a board.
func (m *Manager) SetProject(name, workspace string) error {
	return m.withWorkspace(workspace, func() error {
		return m.boardExec(noProject(name), "UPDATE projects SET workspace = ? WHERE name = ?", workspace, name)
	})
}

// withWorkspace runs f while the workspace exists and can't be deleted.
func (m *Manager) withWorkspace(name string, f func() error) error {
	if err := validName("workspace", name); err != nil {
		return err
	}
	unlock, err := m.lockWorkspace(name)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := m.LoadWorkspace(name); err != nil {
		return err
	}
	return f()
}

// RemoveProject deletes a board with its swimlanes and tasks. Features stay.
func (m *Manager) RemoveProject(name string) error {
	return m.boardExec(noProject(name), "DELETE FROM projects WHERE name = ?", name)
}

// NewSwimlane adds a swimlane to a board and returns its id.
func (m *Manager) NewSwimlane(project, title, description string) (id int64, err error) {
	if title, err = cleanTitle(title); err != nil {
		return 0, err
	}
	if description, err = cleanDescription(description); err != nil {
		return 0, err
	}
	err = m.boardTx(func(tx *sql.Tx) error {
		var pid int64
		if err := tx.QueryRow("SELECT id FROM projects WHERE name = ?", project).Scan(&pid); errors.Is(err, sql.ErrNoRows) {
			return noProject(project)
		} else if err != nil {
			return err
		}
		res, err := tx.Exec("INSERT INTO swimlanes (project_id, title, description, created) VALUES (?, ?, ?, ?)", pid, title, description, time.Now().Unix())
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// SwimlaneChange has what to change; nil stays.
type SwimlaneChange struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Finished    *bool   `json:"finished"`
}

// SetSwimlane changes a swimlane, finishes it or opens it again.
func (m *Manager) SetSwimlane(id int64, c SwimlaneChange) error {
	return m.boardTx(func(tx *sql.Tx) error {
		var title, description string
		var finished int64
		err := tx.QueryRow("SELECT title, description, finished FROM swimlanes WHERE id = ?", id).Scan(&title, &description, &finished)
		if errors.Is(err, sql.ErrNoRows) {
			return noSwimlane(id)
		} else if err != nil {
			return err
		}
		if c.Title != nil {
			if title, err = cleanTitle(*c.Title); err != nil {
				return err
			}
		}
		if c.Description != nil {
			if description, err = cleanDescription(*c.Description); err != nil {
				return err
			}
		}
		if c.Finished != nil && *c.Finished != (finished > 0) {
			finished = 0
			if *c.Finished {
				finished = time.Now().Unix()
			}
		}
		_, err = tx.Exec("UPDATE swimlanes SET title = ?, description = ?, finished = ? WHERE id = ?", title, description, finished, id)
		return err
	})
}

// RemoveSwimlane deletes a swimlane with its tasks. Features stay.
func (m *Manager) RemoveSwimlane(id int64) error {
	return m.boardExec(noSwimlane(id), "DELETE FROM swimlanes WHERE id = ?", id)
}

// NewTask adds a task to a swimlane, in the first column, and returns its id.
func (m *Manager) NewTask(swimlane int64, title, description string) (id int64, err error) {
	if title, err = cleanTitle(title); err != nil {
		return 0, err
	}
	if description, err = cleanDescription(description); err != nil {
		return 0, err
	}
	err = m.boardTx(func(tx *sql.Tx) error {
		if err := hasSwimlane(tx, swimlane); err != nil {
			return err
		}
		res, err := tx.Exec("INSERT INTO tasks (swimlane_id, title, description, status, created) VALUES (?, ?, ?, ?, ?)",
			swimlane, title, description, TaskStatuses[0], time.Now().Unix())
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func hasSwimlane(tx *sql.Tx, id int64) error {
	var n int
	if err := tx.QueryRow("SELECT count(*) FROM swimlanes WHERE id = ?", id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return noSwimlane(id)
	}
	return nil
}

// TaskChange has what to change; nil stays.
type TaskChange struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Status      *string `json:"status"`
	Swimlane    *int64  `json:"swimlane"` // of the same project
	Feature     *string `json:"feature"`  // "" for none
	Waiting     *bool   `json:"waiting"`  // false: the user has answered
}

// SetTask changes a task.
func (m *Manager) SetTask(id int64, c TaskChange) error {
	if c.Feature != nil && *c.Feature != "" {
		if _, err := m.LoadFeature(*c.Feature); err != nil {
			return err
		}
	}
	err := m.updateTask(id, func(tx *sql.Tx, t *Task) (err error) {
		if c.Title != nil {
			if t.Title, err = cleanTitle(*c.Title); err != nil {
				return err
			}
		}
		if c.Description != nil {
			if t.Description, err = cleanDescription(*c.Description); err != nil {
				return err
			}
		}
		if c.Swimlane != nil && *c.Swimlane != t.Swimlane {
			var project string
			err := tx.QueryRow("SELECT p.name FROM swimlanes s JOIN projects p ON p.id = s.project_id WHERE s.id = ?", *c.Swimlane).Scan(&project)
			if errors.Is(err, sql.ErrNoRows) {
				return noSwimlane(*c.Swimlane)
			} else if err != nil {
				return err
			}
			if project != t.Project {
				return fmt.Errorf("swimlane %d belongs to project %s, the task to %s", *c.Swimlane, project, t.Project)
			}
			t.Swimlane = *c.Swimlane
		}
		if c.Feature != nil && *c.Feature != t.Feature {
			t.Feature, t.Session = *c.Feature, ""
			t.answered()
		}
		if c.Waiting != nil {
			if *c.Waiting {
				t.Waiting = true
			} else {
				t.answered()
			}
		}
		if c.Status != nil {
			return t.move(*c.Status)
		}
		return nil
	})
	if err != nil || c.Feature == nil || *c.Feature == "" {
		return err
	}
	ft, err := m.LoadFeature(*c.Feature)
	if err != nil {
		return err
	}
	return m.WriteAgentDocs(ft) // they name the task tools
}

func (t *Task) answered() { t.Waiting, t.Question = false, "" }

// move puts a task into another column.
func (t *Task) move(status string) error {
	if !slices.Contains(TaskStatuses, status) {
		return fmt.Errorf("no column %q: use one of %s", status, strings.Join(TaskStatuses, ", "))
	}
	t.Status = status
	if status == statusDone {
		t.answered()
	}
	return nil
}

// updateTask changes a task in one transaction.
func (m *Manager) updateTask(id int64, change func(*sql.Tx, *Task) error) error {
	return m.boardTx(func(tx *sql.Tx) error {
		t, _, err := findTask(tx, id)
		if err != nil {
			return err
		}
		if err := change(tx, t); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE tasks SET swimlane_id = ?, title = ?, description = ?, status = ?, feature = ?, session = ?, waiting = ?, question = ? WHERE id = ?`,
			t.Swimlane, t.Title, t.Description, t.Status, t.Feature, t.Session, t.Waiting, t.Question, id)
		return err
	})
}

// RemoveTask deletes a task. Its feature stays.
func (m *Manager) RemoveTask(id int64) error {
	return m.boardExec(noTask(id), "DELETE FROM tasks WHERE id = ?", id)
}

// ---- features and sessions that go away

// featureGone unlinks the tasks of a deleted feature: another one with its
// name has nothing to do with them.
func (m *Manager) featureGone(feature string) {
	if err := m.boardExec(nil, "UPDATE tasks SET feature = '', session = '', waiting = 0, question = '' WHERE feature = ?", feature); err != nil {
		m.logf("warning: tasks of %s: %v", feature, err)
	}
}

// sessionGone is featureGone for a deleted session.
func (m *Manager) sessionGone(feature, session string) {
	if err := m.boardExec(nil, "UPDATE tasks SET session = '', waiting = 0, question = '' WHERE feature = ? AND session = ?", feature, session); err != nil {
		m.logf("warning: tasks of session %s: %v", session, err)
	}
}

// workspaceProjects are the boards that have a workspace as their default.
func (m *Manager) workspaceProjects(workspace string) ([]string, error) {
	all, err := m.Projects()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range all {
		if p.Workspace == workspace {
			out = append(out, p.Name)
		}
	}
	return out, nil
}
