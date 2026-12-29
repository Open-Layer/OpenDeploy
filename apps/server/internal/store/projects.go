package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrProjectTaken says that the server already has a project with the name.
var ErrProjectTaken = errors.New("store: the server already has the project")

// The kinds of what a project has.
const (
	ProjectStack     = "stack"
	ProjectContainer = "container"
)

// Project groups the stacks and the containers of a server.
type Project struct {
	ID          int64
	Server      int64
	Name        string
	Description string
	// Network is the name of the network that the panel made for it, or empty.
	Network   string
	CreatedAt time.Time
	UpdatedAt time.Time
	// Stacks and Containers are the names of what it has, in order.
	Stacks     []string
	Containers []string
}

const projectColumns = `id, server_id, name, description, network, created_at, updated_at`

func scanProject(row scanner) (Project, error) {
	var (
		p                Project
		created, updated string
	)
	err := row.Scan(&p.ID, &p.Server, &p.Name, &p.Description, &p.Network, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	return p, parseTimes([]string{created, updated}, &p.CreatedAt, &p.UpdatedAt)
}

// Projects lists the projects of a server, by name.
func (s *Store) Projects(ctx context.Context, server int64) ([]Project, error) {
	return s.projects(ctx, `server_id = ?`, server)
}

// Project returns a project of a server, or ErrNotFound.
func (s *Store) Project(ctx context.Context, server, id int64) (Project, error) {
	list, err := s.projects(ctx, `server_id = ? AND id = ?`, server, id)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	return list[0], nil
}

func (s *Store) projects(ctx context.Context, where string, args ...any) ([]Project, error) {
	fail := func(err error) ([]Project, error) { return nil, fmt.Errorf("store: list the projects: %w", err) }
	rows, err := s.db.QueryContext(ctx, `SELECT `+projectColumns+` FROM projects WHERE `+where+` ORDER BY name`, args...)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = rows.Close() }()
	out, places := []Project{}, map[int64]int{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return fail(err)
		}
		places[p.ID] = len(out)
		out = append(out, p)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fail(err)
	}
	items, err := s.db.QueryContext(ctx, `SELECT project_id, kind, name FROM project_items WHERE project_id IN (SELECT id FROM projects WHERE `+where+`) ORDER BY name`, args...)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = items.Close() }()
	for items.Next() {
		var (
			id         int64
			kind, name string
		)
		if err := items.Scan(&id, &kind, &name); err != nil {
			return fail(err)
		}
		place, known := places[id]
		if !known {
			continue
		}
		if kind == ProjectStack {
			out[place].Stacks = append(out[place].Stacks, name)
		} else {
			out[place].Containers = append(out[place].Containers, name)
		}
	}
	if err := items.Err(); err != nil {
		return fail(err)
	}
	return out, nil
}

// SetProject stores the name and the description of a project: a new one
// without an identifier, or one of the server that exists.
func (s *Store) SetProject(ctx context.Context, p Project) (Project, error) {
	now := formatTime(s.now())
	stored, err := scanProject(s.db.QueryRowContext(ctx, `
		INSERT INTO projects (id, server_id, name, description, created_at, updated_at) VALUES (NULLIF(?, 0), ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, description = excluded.description, updated_at = excluded.updated_at
			WHERE server_id = excluded.server_id
		RETURNING `+projectColumns, p.ID, p.Server, p.Name, p.Description, now, now))
	switch {
	case isUnique(err):
		return Project{}, ErrProjectTaken
	case isForeign(err):
		return Project{}, ErrNoServer
	case errors.Is(err, ErrNotFound):
		return Project{}, err
	case err != nil:
		return Project{}, fmt.Errorf("store: store the project: %w", err)
	}
	return s.Project(ctx, p.Server, stored.ID)
}

// SetProjectNetwork stores the name of the network of a project.
func (s *Store) SetProjectNetwork(ctx context.Context, server, id int64, network string) error {
	return s.changeOne(ctx, "store the network of the project", `UPDATE projects SET network = ? WHERE server_id = ? AND id = ?`, network, server, id)
}

// DeleteProject forgets a project of a server, and nothing of what it has.
func (s *Store) DeleteProject(ctx context.Context, server, id int64) error {
	return s.changeOne(ctx, "delete the project", `DELETE FROM projects WHERE server_id = ? AND id = ?`, server, id)
}

// PutInProject puts a stack or a container in a project of its server, and
// takes it out of the one where it was. It fails with ErrNotFound without that
// project.
func (s *Store) PutInProject(ctx context.Context, server, id int64, kind, name string) error {
	return s.changeOne(ctx, "put something in the project", `
		INSERT INTO project_items (server_id, kind, name, project_id) SELECT server_id, ?, ?, id FROM projects WHERE server_id = ? AND id = ?
		ON CONFLICT (server_id, kind, name) DO UPDATE SET project_id = excluded.project_id`, kind, name, server, id)
}

// TakeFromProject takes a stack or a container out of a project, or fails with
// ErrNotFound.
func (s *Store) TakeFromProject(ctx context.Context, server, id int64, kind, name string) error {
	return s.changeOne(ctx, "take something out of the project",
		`DELETE FROM project_items WHERE server_id = ? AND project_id = ? AND kind = ? AND name = ?`, server, id, kind, name)
}

// changeOne runs a statement that has to change something.
func (s *Store) changeOne(ctx context.Context, what, statement string, args ...any) error {
	result, err := s.db.ExecContext(ctx, statement, args...)
	if err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	return found(result)
}

// ForgetInProjects takes out of its project what a server does not have
// anymore. It does nothing for what is in none.
func (s *Store) ForgetInProjects(ctx context.Context, server int64, kind, name string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM project_items WHERE server_id = ? AND kind = ? AND name = ?`, server, kind, name); err != nil {
		return fmt.Errorf("store: take something out of its project: %w", err)
	}
	return nil
}

// RenameInProjects says that a container has another name, so it stays in its
// project.
func (s *Store) RenameInProjects(ctx context.Context, server int64, kind, from, to string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE OR REPLACE project_items SET name = ? WHERE server_id = ? AND kind = ? AND name = ?`, to, server, kind, from); err != nil {
		return fmt.Errorf("store: rename something in its project: %w", err)
	}
	return nil
}
