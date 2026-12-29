package store

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// clock returns a different moment on every call, so the copies of the
// database made by a test have different names.
func clock() func() time.Time {
	var mu sync.Mutex
	current := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		current = current.Add(time.Second)
		return current
	}
}

func migrationsOf(t *testing.T, files map[string]string) []migration {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys["migrations/"+name] = &fstest.MapFile{Data: []byte(content)}
	}
	migrations, err := loadMigrations(fsys, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	return migrations
}

const (
	first  = `CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL) STRICT, WITHOUT ROWID;`
	second = `CREATE TABLE things (id INTEGER PRIMARY KEY, name TEXT NOT NULL) STRICT; INSERT INTO things (name) VALUES ('one');`
)

func backups(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, backupDirName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestOpenAppliesTheEmbeddedMigrations(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "data")
	s, err := Open(ctx, dir, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	embeddedMigrations, err := loadMigrations(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	version, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if version != len(embeddedMigrations) || version == 0 {
		t.Errorf("schema version = %d, want %d", version, len(embeddedMigrations))
	}

	for _, name := range []string{"", fileName} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode&0o077 != 0 {
			t.Errorf("%q can be read by others: %v", name, mode)
		}
	}

	var journal string
	if err := s.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journal); err != nil || journal != "wal" {
		t.Errorf("journal mode = %q, %v", journal, err)
	}
	var foreignKeys int
	if err := s.db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil || foreignKeys != 1 {
		t.Errorf("foreign keys = %d, %v", foreignKeys, err)
	}
}

func TestAnExistingDataDirectoryBecomesPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "volume")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), dir, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("the data directory has the permissions %v, want 0700", mode)
	}
}

func TestSettings(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir(), quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	if _, found, err := s.Setting(ctx, "theme"); err != nil || found {
		t.Fatalf("found = %v, err = %v", found, err)
	}
	for _, value := range []string{"dark", "light"} {
		if err := s.SetSetting(ctx, "theme", value); err != nil {
			t.Fatal(err)
		}
		got, found, err := s.Setting(ctx, "theme")
		if err != nil || !found || got != value {
			t.Errorf("setting = %q, %v, %v; want %q", got, found, err, value)
		}
	}
}

func TestOpeningAgainChangesNothing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	migrations := migrationsOf(t, map[string]string{"0001_settings.sql": first})
	for range 2 {
		s, err := open(ctx, dir, quiet(), migrations, clock())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := backups(t, dir); len(got) != 0 {
		t.Errorf("a start without new migrations copied the database: %v", got)
	}
}

func TestAnUpgradeCopiesTheDatabaseFirst(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	s, err := open(ctx, dir, quiet(), migrationsOf(t, map[string]string{"0001_settings.sql": first}), clock())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "kept", "yes"); err != nil {
		t.Fatal(err)
	}
	if got := backups(t, dir); len(got) != 0 {
		t.Errorf("the first start copied an empty database: %v", got)
	}
	_ = s.Close()

	upgraded := migrationsOf(t, map[string]string{"0001_settings.sql": first, "0002_things.sql": second})
	s, err = open(ctx, dir, quiet(), upgraded, clock())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	if version, _ := s.SchemaVersion(ctx); version != 2 {
		t.Errorf("schema version = %d", version)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM things`).Scan(&count); err != nil || count != 1 {
		t.Errorf("the second migration did not run all its statements: %d, %v", count, err)
	}
	if got, _, _ := s.Setting(ctx, "kept"); got != "yes" {
		t.Errorf("the upgrade lost data: %q", got)
	}

	copies := backups(t, dir)
	if len(copies) != 1 || !strings.HasSuffix(copies[0], "-before-0002.db") {
		t.Fatalf("copies = %v, want one before the migration 0002", copies)
	}
	// The copy is the database of the old version: it opens with the old
	// migrations and it has the data.
	restored := t.TempDir()
	content, err := os.ReadFile(filepath.Join(dir, backupDirName, copies[0]))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restored, fileName), content, 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := open(ctx, restored, quiet(), migrationsOf(t, map[string]string{"0001_settings.sql": first}), clock())
	if err != nil {
		t.Fatalf("the copy does not open with the old version: %v", err)
	}
	defer func() { _ = old.Close() }()
	if got, _, _ := old.Setting(ctx, "kept"); got != "yes" {
		t.Errorf("the copy lost data: %q", got)
	}
}

func TestANewerDatabaseIsRefused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	newer := migrationsOf(t, map[string]string{"0001_settings.sql": first, "0002_things.sql": second})
	s, err := open(ctx, dir, quiet(), newer, clock())
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	_, err = open(ctx, dir, quiet(), migrationsOf(t, map[string]string{"0001_settings.sql": first}), clock())
	if !errors.Is(err, ErrNewerDatabase) {
		t.Errorf("err = %v, want ErrNewerDatabase", err)
	}
}

func TestAChangedMigrationIsRefused(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := open(ctx, dir, quiet(), migrationsOf(t, map[string]string{"0001_settings.sql": first}), clock())
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	changed := migrationsOf(t, map[string]string{"0001_settings.sql": first + " -- edited"})
	_, err = open(ctx, dir, quiet(), changed, clock())
	if !errors.Is(err, ErrChangedMigration) {
		t.Errorf("err = %v, want ErrChangedMigration", err)
	}
}

func TestAFailedMigrationLeavesNothing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	broken := migrationsOf(t, map[string]string{
		"0001_settings.sql": first,
		"0002_broken.sql":   `CREATE TABLE half (id INTEGER PRIMARY KEY) STRICT; INSERT INTO nowhere VALUES (1);`,
	})
	if _, err := open(ctx, dir, quiet(), broken, clock()); err == nil || !strings.Contains(err.Error(), "0002_broken") {
		t.Fatalf("err = %v, want the failure of the migration 0002", err)
	}

	s, err := open(ctx, dir, quiet(), migrationsOf(t, map[string]string{"0001_settings.sql": first}), clock())
	if err != nil {
		t.Fatalf("the database must still open with the migrations that worked: %v", err)
	}
	defer func() { _ = s.Close() }()
	var count int
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'half'`).Scan(&count)
	if err != nil || count != 0 {
		t.Errorf("the failed migration left a table: %d, %v", count, err)
	}
}

func TestOnlyTheLastCopiesAreKept(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := open(ctx, dir, quiet(), migrationsOf(t, map[string]string{"0001_settings.sql": first}), clock())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	var last string
	for range keptBackups + 3 {
		path, err := s.Backup(ctx, "manual")
		if err != nil {
			t.Fatal(err)
		}
		last = filepath.Base(path)
	}
	copies := backups(t, dir)
	if len(copies) != keptBackups {
		t.Fatalf("copies = %d, want %d", len(copies), keptBackups)
	}
	if copies[len(copies)-1] != last {
		t.Errorf("the newest copy was deleted: %v does not end with %s", copies, last)
	}
	info, err := os.Stat(filepath.Join(dir, backupDirName, last))
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode&0o077 != 0 {
		t.Errorf("the copy can be read by others: %v", mode)
	}
}

func TestWrongMigrationFilesAreRefused(t *testing.T) {
	cases := map[string]map[string]string{
		"must look like": {"0001_settings.sql": first, "notes.txt": "hello"},
		"without gaps":   {"0001_settings.sql": first, "0003_things.sql": second},
		"from 0001":      {"0002_things.sql": second},
	}
	for want, files := range cases {
		fsys := fstest.MapFS{}
		for name, content := range files {
			fsys["migrations/"+name] = &fstest.MapFile{Data: []byte(content)}
		}
		if _, err := loadMigrations(fsys, "migrations"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("files %v: err = %v, want an error with %q", files, err, want)
		}
	}
}

func TestTimestampsSortAsText(t *testing.T) {
	early := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", -6*3600))
	late := early.Add(time.Millisecond)
	a, b := formatTime(early), formatTime(late)
	if a >= b {
		t.Errorf("%q does not sort before %q", a, b)
	}
	parsed, err := parseTime(a)
	if err != nil || !parsed.Equal(early) {
		t.Errorf("parseTime(%q) = %v, %v", a, parsed, err)
	}
}
