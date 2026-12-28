package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
)

// The migrations are SQL files in the migrations directory, embedded in the
// binary. Their names start with four digits, as 0001_settings.sql, and the
// numbers have no gaps. Each one runs once, inside a transaction, in order.
//
// A migration that was applied never changes: a new change is a new file.
// Migrations only go forward. To go back to an older version of the panel,
// restore the copy of the database that the upgrade made.

var (
	// ErrNewerDatabase says that a newer version of the panel changed the
	// database, and this one does not know how to use it.
	ErrNewerDatabase = errors.New("store: the database comes from a newer version of OpenDeploy")
	// ErrChangedMigration says that a migration is not the one that was
	// applied to the database.
	ErrChangedMigration = errors.New("store: a migration changed after it was applied")
)

type migration struct {
	version  int
	name     string
	sql      string
	checksum string
}

var migrationFile = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

func loadMigrations(fsys fs.FS, dir string) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("store: read the migrations: %w", err)
	}
	var migrations []migration
	for _, entry := range entries {
		match := migrationFile.FindStringSubmatch(entry.Name())
		if entry.IsDir() || match == nil {
			return nil, fmt.Errorf("store: %q is not a migration: the name must look like 0001_name.sql", entry.Name())
		}
		version, _ := strconv.Atoi(match[1])
		content, err := fs.ReadFile(fsys, dir+"/"+entry.Name())
		if err != nil {
			return nil, fmt.Errorf("store: read the migration %s: %w", entry.Name(), err)
		}
		sum := sha256.Sum256(content)
		migrations = append(migrations, migration{
			version:  version,
			name:     match[2],
			sql:      string(content),
			checksum: hex.EncodeToString(sum[:]),
		})
	}
	slices.SortFunc(migrations, func(a, b migration) int { return a.version - b.version })
	for i, m := range migrations {
		if m.version != i+1 {
			return nil, fmt.Errorf("store: the migrations must be numbered from 0001 without gaps, and %04d_%s.sql is in position %d", m.version, m.name, i+1)
		}
	}
	return migrations, nil
}

type appliedMigration struct {
	version  int
	name     string
	checksum string
}

func (s *Store) migrate(ctx context.Context, migrations []migration) error {
	_, err := s.db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
		    version    INTEGER PRIMARY KEY,
		    name       TEXT NOT NULL,
		    checksum   TEXT NOT NULL,
		    applied_at TEXT NOT NULL
		) STRICT`)
	if err != nil {
		return fmt.Errorf("store: prepare the migrations: %w", err)
	}

	applied, err := s.appliedMigrations(ctx)
	if err != nil {
		return err
	}
	for i, row := range applied {
		if i >= len(migrations) || migrations[i].version != row.version {
			return fmt.Errorf("%w: it has the migration %04d_%s, which this version does not have", ErrNewerDatabase, row.version, row.name)
		}
		if migrations[i].checksum != row.checksum {
			return fmt.Errorf("%w: %04d_%s.sql", ErrChangedMigration, row.version, row.name)
		}
	}

	pending := migrations[len(applied):]
	if len(pending) == 0 {
		return nil
	}
	if len(applied) > 0 {
		// The database has data of an older version: keep a copy, to be able
		// to go back.
		label := "before-" + fmt.Sprintf("%04d", pending[0].version)
		backup, err := s.Backup(ctx, label)
		if err != nil {
			return err
		}
		s.log.Info("copied the database before the upgrade", "file", backup)
	}
	for _, m := range pending {
		if err := s.apply(ctx, m); err != nil {
			return err
		}
		s.log.Info("applied a migration", "version", m.version, "name", m.name)
	}
	return nil
}

func (s *Store) appliedMigrations(ctx context.Context) ([]appliedMigration, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("store: read the applied migrations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var applied []appliedMigration
	for rows.Next() {
		var row appliedMigration
		if err := rows.Scan(&row.version, &row.name, &row.checksum); err != nil {
			return nil, fmt.Errorf("store: read the applied migrations: %w", err)
		}
		applied = append(applied, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read the applied migrations: %w", err)
	}
	return applied, nil
}

// apply runs one migration and records it, in the same transaction. If any
// statement fails, the database stays as it was.
func (s *Store) apply(ctx context.Context, m migration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: migration %04d_%s: %w", m.version, m.name, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		return fmt.Errorf("store: migration %04d_%s: %w", m.version, m.name, err)
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)`,
		m.version, m.name, m.checksum, formatTime(s.now()))
	if err != nil {
		return fmt.Errorf("store: record the migration %04d_%s: %w", m.version, m.name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: migration %04d_%s: %w", m.version, m.name, err)
	}
	return nil
}

// SchemaVersion returns the number of the last migration of the database.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var version int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("store: read the version of the database: %w", err)
	}
	return version, nil
}
