// Package store keeps the data of the panel in one SQLite file. It is the
// only package that runs SQL.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	// The SQLite driver registers itself.
	_ "github.com/mattn/go-sqlite3"
)

//go:embed migrations/*.sql
var embedded embed.FS

const (
	fileName      = "opendeploy.db"
	backupDirName = "backups"
	// keptBackups is how many copies of the database stay in the data
	// directory. Each upgrade with migrations adds one.
	keptBackups = 5
)

// ErrNotFound says that a row does not exist.
var ErrNotFound = errors.New("store: not found")

// Store is the database of the panel.
type Store struct {
	db        *sql.DB
	backupDir string
	log       *slog.Logger
	now       func() time.Time
}

// Open opens the database of a data directory, creating it if needed, and
// applies the migrations that it does not have yet.
func Open(ctx context.Context, dataDir string, logger *slog.Logger) (*Store, error) {
	migrations, err := loadMigrations(embedded, "migrations")
	if err != nil {
		return nil, err
	}
	return open(ctx, dataDir, logger, migrations, time.Now)
}

func open(ctx context.Context, dataDir string, logger *slog.Logger, migrations []migration, now func() time.Time) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: create the data directory: %w", err)
	}
	// A directory that existed before, as the root of a new volume, can be
	// open to others. Nobody else has to read the database or the keys.
	if err := os.Chmod(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: protect the data directory: %w", err)
	}
	path, err := filepath.Abs(filepath.Join(dataDir, fileName))
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	// Create the file first, so nobody else can read it. SQLite gives the
	// same permissions to the files that it creates next to it.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: create the database: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("store: create the database: %w", err)
	}

	options := url.Values{
		"_journal_mode": {"WAL"},
		"_synchronous":  {"NORMAL"},
		"_foreign_keys": {"on"},
		"_busy_timeout": {"5000"},
		"_txlock":       {"immediate"},
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: options.Encode()}).String()
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open the database: %w", err)
	}
	// The panel writes little, and one connection means that a query never
	// finds the database locked by another one.
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open the database: %w", err)
	}

	s := &Store{db: db, backupDir: filepath.Join(dataDir, backupDirName), log: logger, now: now}
	if err := s.migrate(ctx, migrations); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping says whether the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// timestamp is how the database stores a moment: UTC, with a fixed width, so
// that the order of the text is the order of the time.
const timestamp = "2006-01-02T15:04:05.000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timestamp) }

func parseTime(text string) (time.Time, error) { return time.Parse(timestamp, text) }

// Backup writes a consistent copy of the database to the backups directory
// and returns its path. It keeps only the most recent copies.
func (s *Store) Backup(ctx context.Context, label string) (string, error) {
	if err := os.MkdirAll(s.backupDir, 0o700); err != nil {
		return "", fmt.Errorf("store: create the backups directory: %w", err)
	}
	name := fmt.Sprintf("opendeploy-%s-%s.db", s.now().UTC().Format("20060102T150405.000Z"), label)
	target := filepath.Join(s.backupDir, name)
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, target); err != nil {
		return "", fmt.Errorf("store: copy the database: %w", err)
	}
	if err := os.Chmod(target, 0o600); err != nil {
		return "", fmt.Errorf("store: protect the copy of the database: %w", err)
	}
	s.pruneBackups()
	return target, nil
}

func (s *Store) pruneBackups() {
	entries, err := os.ReadDir(s.backupDir)
	if err != nil {
		return
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "opendeploy-") && strings.HasSuffix(entry.Name(), ".db") {
			names = append(names, entry.Name())
		}
	}
	// The names start with the time, so their order is their age.
	slices.Sort(names)
	for len(names) > keptBackups {
		if err := os.Remove(filepath.Join(s.backupDir, names[0])); err != nil {
			s.log.Warn("could not delete an old copy of the database", "file", names[0], "error", err)
		}
		names = names[1:]
	}
}

// Setting returns the value of a setting and whether it exists.
func (s *Store) Setting(ctx context.Context, key string) (value string, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: read the setting %s: %w", key, err)
	}
	return value, true, nil
}

// SetSetting stores the value of a setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, formatTime(s.now()))
	if err != nil {
		return fmt.Errorf("store: write the setting %s: %w", key, err)
	}
	return nil
}
