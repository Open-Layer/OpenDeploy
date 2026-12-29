package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrRegistryName says that another registry has the name.
	ErrRegistryName = errors.New("store: another registry has the name")
	// ErrRegistryAddress says that another registry has the address in the
	// same place: every server, or the same one.
	ErrRegistryAddress = errors.New("store: another registry has the address")
)

// Registry is a place where images come from.
type Registry struct {
	ID   int64
	Name string
	// Address is a host, with a port if it needs one, as "ghcr.io".
	Address string
	// Server is the only server that uses it, or zero when all of them do.
	Server int64
	// Username is empty for a registry without credentials.
	Username string
	// Secret is the password, encrypted. It is nil without credentials.
	Secret    []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

const registryColumns = `id, name, address, IFNULL(server_id, 0), username, secret, created_at, updated_at`

func scanRegistry(row scanner) (Registry, error) {
	var (
		r                Registry
		created, updated string
	)
	err := row.Scan(&r.ID, &r.Name, &r.Address, &r.Server, &r.Username, &r.Secret, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Registry{}, ErrNotFound
	}
	if err != nil {
		return Registry{}, err
	}
	var errCreated, errUpdated error
	r.CreatedAt, errCreated = parseTime(created)
	r.UpdatedAt, errUpdated = parseTime(updated)
	if err := errors.Join(errCreated, errUpdated); err != nil {
		return Registry{}, fmt.Errorf("store: the registry %d has a date that cannot be read: %w", r.ID, err)
	}
	return r, nil
}

// registryConflict says which field of a registry another one already has.
func registryConflict(err error) error {
	switch {
	case !isUnique(err):
		return nil
	case strings.Contains(err.Error(), "registries_by_place"):
		return ErrRegistryAddress
	default:
		return ErrRegistryName
	}
}

// Registries lists the registries, by name.
func (s *Store) Registries(ctx context.Context) ([]Registry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+registryColumns+` FROM registries ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("store: list the registries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	registries := []Registry{}
	for rows.Next() {
		r, err := scanRegistry(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the registries: %w", err)
		}
		registries = append(registries, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the registries: %w", err)
	}
	return registries, nil
}

// Registry returns a registry by its identifier, or ErrNotFound.
func (s *Store) Registry(ctx context.Context, id int64) (Registry, error) {
	r, err := scanRegistry(s.db.QueryRowContext(ctx, `SELECT `+registryColumns+` FROM registries WHERE id = ?`, id))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Registry{}, fmt.Errorf("store: read the registry %d: %w", id, err)
	}
	return r, err
}

// RegistryAt returns the registry with an address for a server, or ErrNotFound.
// The one that is only for the server goes before the one of all of them.
func (s *Store) RegistryAt(ctx context.Context, server int64, address string) (Registry, error) {
	r, err := scanRegistry(s.db.QueryRowContext(ctx, `
		SELECT `+registryColumns+` FROM registries WHERE address = ? AND (server_id = ? OR server_id IS NULL)
		ORDER BY server_id IS NULL LIMIT 1`, address, server))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Registry{}, fmt.Errorf("store: read the registry of an address: %w", err)
	}
	return r, err
}

// CreateRegistry stores a registry and returns it with its identifier.
func (s *Store) CreateRegistry(ctx context.Context, r Registry) (Registry, error) {
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO registries (name, address, server_id, username, secret, created_at, updated_at) VALUES (?, ?, NULLIF(?, 0), ?, ?, ?, ?)`,
		r.Name, r.Address, r.Server, r.Username, r.Secret, now, now)
	if conflict := registryConflict(err); conflict != nil {
		return Registry{}, conflict
	}
	if isForeign(err) {
		return Registry{}, ErrNoServer
	}
	if err != nil {
		return Registry{}, fmt.Errorf("store: create the registry: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Registry{}, fmt.Errorf("store: create the registry: %w", err)
	}
	return s.Registry(ctx, id)
}

// UpdateRegistry stores all the fields of a registry that exists.
func (s *Store) UpdateRegistry(ctx context.Context, r Registry) (Registry, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE registries SET name = ?, address = ?, server_id = NULLIF(?, 0), username = ?, secret = ?, updated_at = ? WHERE id = ?`,
		r.Name, r.Address, r.Server, r.Username, r.Secret, formatTime(s.now()), r.ID)
	if conflict := registryConflict(err); conflict != nil {
		return Registry{}, conflict
	}
	if isForeign(err) {
		return Registry{}, ErrNoServer
	}
	if err != nil {
		return Registry{}, fmt.Errorf("store: update the registry %d: %w", r.ID, err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return Registry{}, ErrNotFound
	}
	return s.Registry(ctx, r.ID)
}

// DeleteRegistry deletes a registry and its credentials.
func (s *Store) DeleteRegistry(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM registries WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete the registry %d: %w", id, err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted == 0 {
		return ErrNotFound
	}
	return nil
}

// CountRegistrySecrets returns how many registries have credentials.
func (s *Store) CountRegistrySecrets(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM registries WHERE secret IS NOT NULL`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the credentials: %w", err)
	}
	return count, nil
}
