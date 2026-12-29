package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

var (
	// ErrBackupName says that another place, or another plan of the server, has
	// the name.
	ErrBackupName = errors.New("store: another one has the name")
	// ErrPlaceUsed says that a plan sends its copies to the place.
	ErrPlaceUsed = errors.New("store: a plan uses the place")
	// ErrNoPlace says that there is no such place.
	ErrNoPlace = errors.New("store: there is no such place")
)

// BackupPlace is where copies go.
type BackupPlace struct {
	ID   int64
	Name string
	// Kind is "ssh", "rsync", "folder" or "s3".
	Kind string
	// Server is the only one that can use it, or zero for all of them.
	Server   int64
	Address  string
	Port     int
	Username string
	// Area is the module of rsync, or the bucket.
	Area   string
	Region string
	Path   string
	// Secret is the password or the private key, encrypted.
	Secret  []byte
	Public  string
	HostKey string
	// Keeps is what it can keep of each file.
	Keeps string
	// Flags are what the requests to a storage of S3 also have.
	Flags     []string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// collect reads every row, and closes them.
func collect[T any](rows *sql.Rows, scan func(scanner) (T, error)) ([]T, error) {
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read the rows: %w", err)
	}
	return out, nil
}

// found fails when a statement changed nothing.
func found(result sql.Result) error {
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return ErrNotFound
	}
	return nil
}

const placeColumns = `id, name, kind, server_id, address, port, username, area, region, path, secret, public, host_key, keeps, flags, created_at, updated_at`

func scanPlace(row scanner) (BackupPlace, error) {
	var (
		p                BackupPlace
		server           sql.NullInt64
		flags            string
		created, updated string
	)
	err := row.Scan(&p.ID, &p.Name, &p.Kind, &server, &p.Address, &p.Port, &p.Username, &p.Area, &p.Region, &p.Path, &p.Secret, &p.Public, &p.HostKey, &p.Keeps, &flags, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return BackupPlace{}, ErrNotFound
	}
	if err != nil {
		return BackupPlace{}, fmt.Errorf("store: read a place of the backups: %w", err)
	}
	if err := json.Unmarshal([]byte(flags), &p.Flags); err != nil {
		return BackupPlace{}, fmt.Errorf("store: the place %d cannot be read: %w", p.ID, err)
	}
	p.Server = server.Int64
	return p, parseTimes([]string{created, updated}, &p.CreatedAt, &p.UpdatedAt)
}

// BackupPlaces lists the places, by their name.
func (s *Store) BackupPlaces(ctx context.Context) ([]BackupPlace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+placeColumns+` FROM backup_places ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list the places of the backups: %w", err)
	}
	return collect(rows, scanPlace)
}

// BackupPlace returns a place, or ErrNotFound.
func (s *Store) BackupPlace(ctx context.Context, id int64) (BackupPlace, error) {
	return scanPlace(s.db.QueryRowContext(ctx, `SELECT `+placeColumns+` FROM backup_places WHERE id = ?`, id))
}

// SetBackupPlace adds a place, or changes the one with its ID.
func (s *Store) SetBackupPlace(ctx context.Context, p BackupPlace) (BackupPlace, error) {
	flags, err := json.Marshal(append([]string{}, p.Flags...))
	if err != nil {
		return BackupPlace{}, err
	}
	now := formatTime(s.now())
	stored, err := scanPlace(s.db.QueryRowContext(ctx, `
		INSERT INTO backup_places (id, name, kind, server_id, address, port, username, area, region, path, secret, public, host_key, keeps, flags, created_at, updated_at)
		VALUES (NULLIF(?, 0), ?, ?, NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, server_id = excluded.server_id, address = excluded.address, port = excluded.port,
			username = excluded.username, region = excluded.region, secret = excluded.secret, public = excluded.public, host_key = excluded.host_key,
			keeps = excluded.keeps, flags = excluded.flags, updated_at = excluded.updated_at
		RETURNING `+placeColumns,
		p.ID, p.Name, p.Kind, p.Server, p.Address, p.Port, p.Username, p.Area, p.Region, p.Path, p.Secret, p.Public, p.HostKey, p.Keeps, string(flags), now, now))
	switch {
	case isUnique(err):
		return BackupPlace{}, ErrBackupName
	case isForeign(err):
		return BackupPlace{}, ErrNoServer
	}
	return stored, err
}

// DeleteBackupPlace forgets a place that no plan uses. What it has stays there.
func (s *Store) DeleteBackupPlace(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM backup_places WHERE id = ?`, id)
	if isForeign(err) {
		return ErrPlaceUsed
	}
	if err != nil {
		return fmt.Errorf("store: delete a place of the backups: %w", err)
	}
	return found(result)
}

// CountBackupSecrets counts the places with something encrypted.
func (s *Store) CountBackupSecrets(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM backup_places WHERE secret IS NOT NULL`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the places of the backups: %w", err)
	}
	return count, nil
}

// BackupPlan is what is copied from a server, where it goes and when.
type BackupPlan struct {
	ID     int64
	Server int64
	Name   string
	Folder string
	// Kind is "volumes", "stack", "server" or "panel".
	Kind    string
	Stack   string
	Volumes []string
	Places  []int64
	// Mode is "versions" or "mirror".
	Mode string
	Keep int
	// Exclude is what the copies do not have.
	Exclude []string
	Stop    bool
	Enabled bool
	// Schedule is a line of cron, in UTC. The fields after it are only for a plan
	// that somebody wrote with v1.0.0, which does not have it.
	Schedule string
	// Every is "", "hour", "day", "week" or "month".
	Every   string
	Minute  int
	Hour    int
	Weekday int
	Day     int
	Zone    string
	// Due is when it has to run, or zero.
	Due time.Time
	// HostAccess says that whoever wrote it could copy what has access to the
	// server.
	HostAccess bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

const planColumns = `id, server_id, name, folder, kind, stack, volumes, mode, keep, exclude, stop, enabled, schedule, every, minute, hour, weekday, day, zone, due_at, host_access, created_at, updated_at,
	(SELECT json_group_array(place_id) FROM (SELECT place_id FROM backup_plan_places WHERE plan_id = backup_plans.id ORDER BY place_id))`

func scanPlan(row scanner) (BackupPlan, error) {
	var (
		p                                          BackupPlan
		volumes, exclude, places, created, updated string
		due                                        sql.NullString
	)
	err := row.Scan(&p.ID, &p.Server, &p.Name, &p.Folder, &p.Kind, &p.Stack, &volumes, &p.Mode, &p.Keep, &exclude, &p.Stop, &p.Enabled, &p.Schedule, &p.Every, &p.Minute, &p.Hour, &p.Weekday, &p.Day,
		&p.Zone, &due, &p.HostAccess, &created, &updated, &places)
	if errors.Is(err, sql.ErrNoRows) {
		return BackupPlan{}, ErrNotFound
	}
	if err != nil {
		return BackupPlan{}, fmt.Errorf("store: read a plan of the backups: %w", err)
	}
	if err := errors.Join(json.Unmarshal([]byte(volumes), &p.Volumes), json.Unmarshal([]byte(exclude), &p.Exclude), json.Unmarshal([]byte(places), &p.Places), moments(map[*time.Time]sql.NullString{&p.Due: due})); err != nil {
		return BackupPlan{}, fmt.Errorf("store: the plan %d cannot be read: %w", p.ID, err)
	}
	return p, parseTimes([]string{created, updated}, &p.CreatedAt, &p.UpdatedAt)
}

// BackupPlans lists the plans of a server, by their name.
func (s *Store) BackupPlans(ctx context.Context, server int64) ([]BackupPlan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+planColumns+` FROM backup_plans WHERE server_id = ? ORDER BY name`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the plans of the backups: %w", err)
	}
	return collect(rows, scanPlan)
}

// BackupPlan returns a plan of a server, or ErrNotFound.
func (s *Store) BackupPlan(ctx context.Context, server, id int64) (BackupPlan, error) {
	return scanPlan(s.db.QueryRowContext(ctx, `SELECT `+planColumns+` FROM backup_plans WHERE server_id = ? AND id = ?`, server, id))
}

// SetBackupPlan adds a plan, or changes the one with its ID. Its folder stays
// as it was.
func (s *Store) SetBackupPlan(ctx context.Context, p BackupPlan) (BackupPlan, error) {
	volumes, err := json.Marshal(append([]string{}, p.Volumes...))
	if err != nil {
		return BackupPlan{}, err
	}
	exclude, err := json.Marshal(append([]string{}, p.Exclude...))
	if err != nil {
		return BackupPlan{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BackupPlan{}, fmt.Errorf("store: store a plan of the backups: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := formatTime(s.now())
	var id int64
	err = tx.QueryRowContext(ctx, `
			INSERT INTO backup_plans (id, server_id, name, folder, kind, stack, volumes, mode, keep, exclude, stop, enabled, schedule, every, minute, hour, weekday, day, zone, due_at, host_access, created_at, updated_at)
			VALUES (NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, kind = excluded.kind, stack = excluded.stack, volumes = excluded.volumes, mode = excluded.mode,
				keep = excluded.keep, exclude = excluded.exclude, stop = excluded.stop, enabled = excluded.enabled, schedule = excluded.schedule, every = excluded.every, minute = excluded.minute, hour = excluded.hour,
				weekday = excluded.weekday, day = excluded.day, zone = excluded.zone, due_at = excluded.due_at, host_access = excluded.host_access, updated_at = excluded.updated_at
			WHERE server_id = excluded.server_id
			RETURNING id`,
		p.ID, p.Server, p.Name, p.Folder, p.Kind, p.Stack, string(volumes), p.Mode, p.Keep, string(exclude), p.Stop, p.Enabled, p.Schedule, p.Every, p.Minute, p.Hour, p.Weekday, p.Day, p.Zone,
		nullTime(p.Due), p.HostAccess, now, now).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return BackupPlan{}, ErrNotFound
	case isUnique(err):
		return BackupPlan{}, ErrBackupName
	case isForeign(err):
		return BackupPlan{}, ErrNoServer
	case err != nil:
		return BackupPlan{}, fmt.Errorf("store: store a plan of the backups: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM backup_plan_places WHERE plan_id = ?`, id); err != nil {
		return BackupPlan{}, fmt.Errorf("store: store the places of a plan: %w", err)
	}
	for _, place := range p.Places {
		_, err := tx.ExecContext(ctx, `INSERT INTO backup_plan_places (plan_id, place_id) VALUES (?, ?)`, id, place)
		if isForeign(err) {
			return BackupPlan{}, ErrNoPlace
		}
		if err != nil {
			return BackupPlan{}, fmt.Errorf("store: store the places of a plan: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return BackupPlan{}, fmt.Errorf("store: store a plan of the backups: %w", err)
	}
	return s.BackupPlan(ctx, p.Server, id)
}

// SetBackupDue stores when a plan has to run again.
func (s *Store) SetBackupDue(ctx context.Context, id int64, due time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE backup_plans SET due_at = ? WHERE id = ?`, nullTime(due), id); err != nil {
		return fmt.Errorf("store: store when a plan has to run: %w", err)
	}
	return nil
}

// DeleteBackupPlan forgets a plan. Its copies stay in the history.
func (s *Store) DeleteBackupPlan(ctx context.Context, server, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM backup_plans WHERE server_id = ? AND id = ?`, server, id)
	if err != nil {
		return fmt.Errorf("store: delete a plan of the backups: %w", err)
	}
	return found(result)
}

// The states of a run.
const (
	BackupWaiting  = "waiting"
	BackupRunning  = "running"
	BackupDone     = "done"
	BackupFailed   = "failed"
	BackupCanceled = "canceled"
)

// BackupRun is a copy in a place, or a restoration.
type BackupRun struct {
	ID     int64
	Server int64
	// Action is "copy" or "restore". Source is the copy that a restoration is
	// of, or zero.
	Action string
	Source int64
	// Plan and Place are zero when they are gone.
	Plan      int64
	Place     int64
	PlanName  string
	PlaceName string
	// Folder and Stamp are where the place has it.
	Folder string
	Stamp  string
	Kind   string
	// Origin is "person", "schedule" or "search", and User who asked.
	Origin string
	User   string
	State  string
	// Kept says that the place has something of it.
	Kept       bool
	HostAccess bool
	Problem    string
	Detail     string
	Size       int64
	Sent       int64
	// Content is JSON.
	Content   string
	Stopped   []string
	CreatedAt time.Time
	StartedAt time.Time
	EndedAt   time.Time
}

const runColumns = `id, server_id, action, source_id, plan_id, place_id, plan_name, place_name, folder, stamp, kind, origin, username, state, kept, host_access, problem, detail,
	size, sent, content, stopped, created_at, started_at, ended_at`

func scanRun(row scanner) (BackupRun, error) {
	var (
		r                   BackupRun
		source, plan, place sql.NullInt64
		stopped, created    string
		started, ended      sql.NullString
	)
	err := row.Scan(&r.ID, &r.Server, &r.Action, &source, &plan, &place, &r.PlanName, &r.PlaceName, &r.Folder, &r.Stamp, &r.Kind, &r.Origin, &r.User, &r.State, &r.Kept, &r.HostAccess,
		&r.Problem, &r.Detail, &r.Size, &r.Sent, &r.Content, &stopped, &created, &started, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return BackupRun{}, ErrNotFound
	}
	if err != nil {
		return BackupRun{}, fmt.Errorf("store: read a run of the backups: %w", err)
	}
	r.Source, r.Plan, r.Place = source.Int64, plan.Int64, place.Int64
	if err := errors.Join(json.Unmarshal([]byte(stopped), &r.Stopped), moments(map[*time.Time]sql.NullString{&r.StartedAt: started, &r.EndedAt: ended})); err != nil {
		return BackupRun{}, fmt.Errorf("store: the run %d cannot be read: %w", r.ID, err)
	}
	return r, parseTimes([]string{created}, &r.CreatedAt)
}

// BackupRuns lists the last runs of a server, the new ones first.
func (s *Store) BackupRuns(ctx context.Context, server int64, limit int) ([]BackupRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM backup_runs WHERE server_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, server, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list the runs of the backups: %w", err)
	}
	return collect(rows, scanRun)
}

// BackupRun returns a run of a server, or ErrNotFound.
func (s *Store) BackupRun(ctx context.Context, server, id int64) (BackupRun, error) {
	return scanRun(s.db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM backup_runs WHERE server_id = ? AND id = ?`, server, id))
}

// KeptBackups lists the copies that a place has of a folder, the new ones
// first. The ones that did not end well are also there.
func (s *Store) KeptBackups(ctx context.Context, server, place int64, folder string) ([]BackupRun, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+runColumns+` FROM backup_runs WHERE server_id = ? AND place_id = ? AND folder = ? AND action = 'copy' AND kept = 1 ORDER BY created_at DESC, id DESC`, server, place, folder)
	if err != nil {
		return nil, fmt.Errorf("store: list the copies of a place: %w", err)
	}
	return collect(rows, scanRun)
}

// UnfinishedBackups lists the runs of a server that did not end, and the ones
// that did not start again what they stopped.
func (s *Store) UnfinishedBackups(ctx context.Context, server int64) ([]BackupRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM backup_runs WHERE server_id = ? AND (state IN ('waiting', 'running') OR stopped <> '[]') ORDER BY id`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the runs that did not end: %w", err)
	}
	return collect(rows, scanRun)
}

// AddBackupRun adds a run.
func (s *Store) AddBackupRun(ctx context.Context, r BackupRun) (BackupRun, error) {
	stopped, err := json.Marshal(append([]string{}, r.Stopped...))
	if err != nil {
		return BackupRun{}, err
	}
	if r.Content == "" {
		r.Content = "{}"
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = s.now()
	}
	return scanRun(s.db.QueryRowContext(ctx, `
		INSERT INTO backup_runs (server_id, action, source_id, plan_id, place_id, plan_name, place_name, folder, stamp, kind, origin, username, state, kept, host_access, problem, detail,
			size, sent, content, stopped, created_at, started_at, ended_at)
		VALUES (?, ?, NULLIF(?, 0), NULLIF(?, 0), NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING `+runColumns,
		r.Server, r.Action, r.Source, r.Plan, r.Place, r.PlanName, r.PlaceName, r.Folder, r.Stamp, r.Kind, r.Origin, r.User, r.State, r.Kept, r.HostAccess, r.Problem, r.Detail,
		r.Size, r.Sent, r.Content, string(stopped), formatTime(r.CreatedAt), nullTime(r.StartedAt), nullTime(r.EndedAt)))
}

// writer is the database, or a transaction.
type writer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// UpdateBackupRun stores how a run goes.
func (s *Store) UpdateBackupRun(ctx context.Context, r BackupRun) error {
	return updateRun(ctx, s.db, r)
}

func updateRun(ctx context.Context, db writer, r BackupRun) error {
	stopped, err := json.Marshal(append([]string{}, r.Stopped...))
	if err != nil {
		return err
	}
	result, err := db.ExecContext(ctx, `
		UPDATE backup_runs SET state = ?, kept = ?, host_access = ?, problem = ?, detail = ?, size = ?, sent = ?, content = ?, stopped = ?, started_at = ?, ended_at = ? WHERE id = ?`,
		r.State, r.Kept, r.HostAccess, r.Problem, r.Detail, r.Size, r.Sent, r.Content, string(stopped), nullTime(r.StartedAt), nullTime(r.EndedAt), r.ID)
	if err != nil {
		return fmt.Errorf("store: store how a backup goes: %w", err)
	}
	return found(result)
}

// StartRestoring stores how a restoration goes, and that some volumes can have
// only a part of its copy until EndRestoring says that each one is complete.
func (s *Store) StartRestoring(ctx context.Context, r BackupRun, volumes []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: start a restoration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := updateRun(ctx, tx, r); err != nil {
		return err
	}
	for _, name := range volumes {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO backup_half_restored (server_id, volume, run_id) VALUES (?, ?, ?)`, r.Server, name, r.ID); err != nil {
			return fmt.Errorf("store: start a restoration: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: start a restoration: %w", err)
	}
	return nil
}

// EndRestoring says that a volume has all of the copy.
func (s *Store) EndRestoring(ctx context.Context, server int64, volume string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM backup_half_restored WHERE server_id = ? AND volume = ?`, server, volume); err != nil {
		return fmt.Errorf("store: end a restoration: %w", err)
	}
	return nil
}

// HalfRestored lists the volumes of a server that can have only a part of a
// copy.
func (s *Store) HalfRestored(ctx context.Context, server int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT volume FROM backup_half_restored WHERE server_id = ? ORDER BY volume`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the volumes with a part of a copy: %w", err)
	}
	return collect(rows, func(row scanner) (string, error) {
		var name string
		err := row.Scan(&name)
		return name, err
	})
}

// ForgetBackupRuns deletes the oldest runs of a server without a copy, and
// leaves some of them. The ones that left a volume with a part of a copy stay
// too.
func (s *Store) ForgetBackupRuns(ctx context.Context, server int64, leave int) error {
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM backup_runs WHERE server_id = ? AND kept = 0 AND stopped = '[]' AND state NOT IN ('waiting', 'running')
			AND id NOT IN (SELECT run_id FROM backup_half_restored)
			AND id NOT IN (SELECT id FROM backup_runs WHERE server_id = ? ORDER BY id DESC LIMIT ?)`, server, server, leave)
	if err != nil {
		return fmt.Errorf("store: delete old runs of the backups: %w", err)
	}
	return nil
}

// Snapshot writes a consistent copy of the database in a file that does not
// exist yet.
func (s *Store) Snapshot(ctx context.Context, path string) error {
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return fmt.Errorf("store: copy the database: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("store: protect the copy of the database: %w", err)
	}
	return nil
}

// DeleteBackupRun forgets a run of a server.
func (s *Store) DeleteBackupRun(ctx context.Context, server, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM backup_runs WHERE server_id = ? AND id = ?`, server, id)
	if err != nil {
		return fmt.Errorf("store: delete a run of the backups: %w", err)
	}
	return found(result)
}
