package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Alert is a problem of a server, or of something that it has.
type Alert struct {
	ID     int64
	Server int64
	Kind   string
	// Key tells it apart from the others of its kind, and Subject is how people
	// know it.
	Key     string
	Subject string
	// Facts is what it says, as how much of the disk is in use.
	Facts     map[string]string
	StartedAt time.Time
	// EndedAt is zero while the problem is there.
	EndedAt time.Time
	// ToldAt is the last time that it was sent to somebody.
	ToldAt time.Time
	// SilencedBy is who does not want to hear more about it.
	SilencedBy string
	SilencedAt time.Time
}

const alertColumns = `id, server_id, kind, subject_key, subject, facts, started_at, ended_at, told_at, silenced_by, silenced_at`

func scanAlert(row scanner) (Alert, error) {
	var (
		a                              Alert
		facts                          string
		started, ended, told, silenced sql.NullString
	)
	err := row.Scan(&a.ID, &a.Server, &a.Kind, &a.Key, &a.Subject, &facts, &started, &ended, &told, &a.SilencedBy, &silenced)
	if errors.Is(err, sql.ErrNoRows) {
		return Alert{}, ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal([]byte(facts), &a.Facts)
	}
	if err == nil {
		err = moments(map[*time.Time]sql.NullString{&a.StartedAt: started, &a.EndedAt: ended, &a.ToldAt: told, &a.SilencedAt: silenced})
	}
	if err != nil {
		return Alert{}, fmt.Errorf("store: read an alert: %w", err)
	}
	return a, nil
}

// OpenAlert stores a new problem, and returns it with its identifier.
func (s *Store) OpenAlert(ctx context.Context, a Alert) (Alert, error) {
	if a.Facts == nil {
		a.Facts = map[string]string{}
	}
	facts, err := json.Marshal(a.Facts)
	if err != nil {
		return Alert{}, fmt.Errorf("store: open an alert: %w", err)
	}
	err = s.db.QueryRowContext(ctx, `INSERT INTO alerts (server_id, kind, subject_key, subject, facts, started_at) VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
		a.Server, a.Kind, a.Key, a.Subject, string(facts), formatTime(a.StartedAt)).Scan(&a.ID)
	if isForeign(err) {
		return Alert{}, ErrNoServer
	}
	if err != nil {
		return Alert{}, fmt.Errorf("store: open an alert: %w", err)
	}
	return a, nil
}

// UpdateAlert stores what an open alert says now, and when it was sent.
func (s *Store) UpdateAlert(ctx context.Context, a Alert) error {
	facts, err := json.Marshal(a.Facts)
	if err != nil {
		return fmt.Errorf("store: update an alert: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE alerts SET subject = ?, facts = ?, told_at = ? WHERE id = ?`, a.Subject, string(facts), nullTime(a.ToldAt), a.ID); err != nil {
		return fmt.Errorf("store: update an alert: %w", err)
	}
	return nil
}

// EndAlert says that a problem is gone.
func (s *Store) EndAlert(ctx context.Context, id int64, at time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE alerts SET ended_at = ? WHERE id = ? AND ended_at IS NULL`, formatTime(at), id); err != nil {
		return fmt.Errorf("store: end an alert: %w", err)
	}
	return nil
}

// SilenceAlert says who does not want to hear more about an open alert. With
// nobody, it is heard again.
func (s *Store) SilenceAlert(ctx context.Context, server, id int64, by string, at time.Time) error {
	if by == "" {
		at = time.Time{}
	}
	result, err := s.db.ExecContext(ctx, `UPDATE alerts SET silenced_by = ?, silenced_at = ? WHERE server_id = ? AND id = ? AND ended_at IS NULL`, by, nullTime(at), server, id)
	if err != nil {
		return fmt.Errorf("store: silence an alert: %w", err)
	}
	return found(result)
}

// OpenAlerts lists the problems that some servers have now, from the newest. The
// monitoring limits how many each server has.
func (s *Store) OpenAlerts(ctx context.Context, servers []int64) ([]Alert, error) {
	return s.alerts(ctx, servers, `ended_at IS NULL`, -1)
}

// PastAlerts lists the last problems of some servers that are gone.
func (s *Store) PastAlerts(ctx context.Context, servers []int64, before int64, limit int) ([]Alert, error) {
	where := `ended_at IS NOT NULL`
	if before > 0 {
		where += fmt.Sprintf(` AND id < %d`, before)
	}
	return s.alerts(ctx, servers, where, limit)
}

func (s *Store) alerts(ctx context.Context, servers []int64, where string, limit int) ([]Alert, error) {
	if len(servers) == 0 {
		return []Alert{}, nil
	}
	args := make([]any, 0, len(servers)+1)
	for _, id := range servers {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+alertColumns+` FROM alerts WHERE server_id IN (?`+strings.Repeat(`, ?`, len(servers)-1)+`) AND `+where+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("store: list the alerts: %w", err)
	}
	return collect(rows, scanAlert)
}

// ForgetAlerts deletes the ones that ended before a moment, and the oldest of a
// server that has more than a number of them.
func (s *Store) ForgetAlerts(ctx context.Context, before time.Time, most int) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM alerts WHERE ended_at < ? OR id IN (
			SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY server_id ORDER BY id DESC) AS place FROM alerts WHERE ended_at IS NOT NULL) WHERE place > ?)`,
		formatTime(before), most); err != nil {
		return fmt.Errorf("store: delete the old alerts: %w", err)
	}
	return nil
}

// FailedBackup is a plan whose last copy in a place failed.
type FailedBackup struct {
	Plan    int64
	Place   int64
	Name    string
	Where   string
	Problem string
}

// FailedBackups lists the plans of a server whose last copy in one of their
// places failed. The ones that run now count as the one before.
func (s *Store) FailedBackups(ctx context.Context, server int64) ([]FailedBackup, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.plan_id, r.place_id, p.name, r.place_name, r.problem FROM backup_plan_places pp
		JOIN backup_plans p ON p.id = pp.plan_id
		JOIN backup_runs r ON r.id = (
			SELECT MAX(id) FROM backup_runs
			WHERE plan_id = pp.plan_id AND place_id = pp.place_id AND action = 'copy' AND origin <> 'search' AND state IN ('done', 'failed'))
		WHERE p.server_id = ? AND r.state = 'failed' ORDER BY p.name, r.place_id`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the backups that failed: %w", err)
	}
	return collect(rows, func(row scanner) (FailedBackup, error) {
		var f FailedBackup
		err := row.Scan(&f.Plan, &f.Place, &f.Name, &f.Where, &f.Problem)
		return f, err
	})
}

// FailedRelease is a stack from Git whose last deployment failed.
type FailedRelease struct {
	Stack   string
	Number  int64
	Problem string
}

// FailedReleases lists the stacks of a server that come from Git and whose last
// deployment failed. One that is running counts as the one before.
func (s *Store) FailedReleases(ctx context.Context, server int64) ([]FailedRelease, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.name, r.number, r.problem FROM stacks s
		JOIN stack_releases r ON r.stack_id = s.id AND r.number = (
			SELECT MAX(number) FROM stack_releases WHERE stack_id = s.id AND state IN ('deployed', 'failed'))
		WHERE s.server_id = ? AND r.state = 'failed' ORDER BY s.name`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the deployments that failed: %w", err)
	}
	return collect(rows, func(row scanner) (FailedRelease, error) {
		var f FailedRelease
		err := row.Scan(&f.Stack, &f.Number, &f.Problem)
		return f, err
	})
}
