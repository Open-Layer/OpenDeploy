package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrTemplateName says that another template has the name.
var ErrTemplateName = errors.New("store: another template has the name")

// Template is a template of the catalog that somebody wrote in the panel.
type Template struct {
	ID   int64
	Name string
	// File is a Compose file. It can have passwords that somebody wrote.
	File      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

const templateColumns = `id, name, file, created_at, updated_at`

func scanTemplate(row scanner) (Template, error) {
	var (
		t                Template
		created, updated string
	)
	err := row.Scan(&t.ID, &t.Name, &t.File, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Template{}, ErrNotFound
	}
	if err != nil {
		return Template{}, err
	}
	var errCreated, errUpdated error
	t.CreatedAt, errCreated = parseTime(created)
	t.UpdatedAt, errUpdated = parseTime(updated)
	if err := errors.Join(errCreated, errUpdated); err != nil {
		return Template{}, fmt.Errorf("store: the template %d has a date that cannot be read: %w", t.ID, err)
	}
	return t, nil
}

// Templates lists the templates, by name.
func (s *Store) Templates(ctx context.Context) ([]Template, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+templateColumns+` FROM templates ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("store: list the templates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	templates := []Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the templates: %w", err)
		}
		templates = append(templates, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the templates: %w", err)
	}
	return templates, nil
}

// Template returns a template by its identifier, or ErrNotFound.
func (s *Store) Template(ctx context.Context, id int64) (Template, error) {
	t, err := scanTemplate(s.db.QueryRowContext(ctx, `SELECT `+templateColumns+` FROM templates WHERE id = ?`, id))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Template{}, fmt.Errorf("store: read the template %d: %w", id, err)
	}
	return t, err
}

// CreateTemplate stores a template and returns it with its identifier.
func (s *Store) CreateTemplate(ctx context.Context, name, file string) (Template, error) {
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `INSERT INTO templates (name, file, created_at, updated_at) VALUES (?, ?, ?, ?)`, name, file, now, now)
	if isUnique(err) {
		return Template{}, ErrTemplateName
	}
	if err != nil {
		return Template{}, fmt.Errorf("store: create the template: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Template{}, fmt.Errorf("store: create the template: %w", err)
	}
	return s.Template(ctx, id)
}

// UpdateTemplate stores another name and another file for a template.
func (s *Store) UpdateTemplate(ctx context.Context, id int64, name, file string) (Template, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE templates SET name = ?, file = ?, updated_at = ? WHERE id = ?`, name, file, formatTime(s.now()), id)
	if isUnique(err) {
		return Template{}, ErrTemplateName
	}
	if err != nil {
		return Template{}, fmt.Errorf("store: update the template %d: %w", id, err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return Template{}, ErrNotFound
	}
	return s.Template(ctx, id)
}

// DeleteTemplate deletes a template.
func (s *Store) DeleteTemplate(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM templates WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete the template %d: %w", id, err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted == 0 {
		return ErrNotFound
	}
	return nil
}
