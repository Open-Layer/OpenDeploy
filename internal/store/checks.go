package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrCheckName says that another health check of the server has the name.
var ErrCheckName = errors.New("store: another health check has the name")

// The states of a health check. An empty one is not known yet.
const (
	CheckUp   = "up"
	CheckDown = "down"
)

// HealthCheck is something that the panel visits again and again.
type HealthCheck struct {
	ID     int64
	Server int64
	Name   string
	// Kind is "http" or "tcp", and Target the address of a page, or a name and
	// a port.
	Kind   string
	Target string
	// Every is in minutes, and Timeout in seconds.
	Every   int
	Timeout int
	// Status is the one that the page has to have, or zero for any good one.
	Status int
	// Text is one that the page has to have, or empty.
	Text           string
	AnyCertificate bool
	// Tries is how many times in a row it fails before there is an alert.
	Tries   int
	Enabled bool
	// Private says that it can visit a private network.
	Private bool

	// State is how it is now, and Problem why it does not work.
	State   string
	Problem string
	Misses  int
	Took    time.Duration
	// Answered is the status of the last answer, or zero.
	Answered      int
	CheckedAt     time.Time
	ChangedAt     time.Time
	CertificateAt time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

const checkColumns = `id, server_id, name, kind, target, every, timeout, status, text, any_certificate, tries, enabled, private,
	state, problem, misses, took, answered, checked_at, changed_at, certificate_at, created_at, updated_at`

func scanCheck(row scanner) (HealthCheck, error) {
	var (
		c                                                 HealthCheck
		took                                              int64
		checked, changed, certificate, created, updatedAt sql.NullString
	)
	err := row.Scan(&c.ID, &c.Server, &c.Name, &c.Kind, &c.Target, &c.Every, &c.Timeout, &c.Status, &c.Text, &c.AnyCertificate, &c.Tries, &c.Enabled, &c.Private,
		&c.State, &c.Problem, &c.Misses, &took, &c.Answered, &checked, &changed, &certificate, &created, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return HealthCheck{}, ErrNotFound
	}
	if err == nil {
		err = moments(map[*time.Time]sql.NullString{&c.CheckedAt: checked, &c.ChangedAt: changed, &c.CertificateAt: certificate, &c.CreatedAt: created, &c.UpdatedAt: updatedAt})
	}
	if err != nil {
		return HealthCheck{}, fmt.Errorf("store: read a health check: %w", err)
	}
	c.Took = time.Duration(took) * time.Millisecond
	return c, nil
}

// HealthChecks lists the health checks of a server by name, or the ones of every
// server with zero.
func (s *Store) HealthChecks(ctx context.Context, server int64) ([]HealthCheck, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+checkColumns+` FROM health_checks WHERE ? IN (0, server_id) ORDER BY name`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the health checks: %w", err)
	}
	return collect(rows, scanCheck)
}

// HealthCheck returns a health check of a server, or ErrNotFound.
func (s *Store) HealthCheck(ctx context.Context, server, id int64) (HealthCheck, error) {
	return scanCheck(s.db.QueryRowContext(ctx, `SELECT `+checkColumns+` FROM health_checks WHERE server_id = ? AND id = ?`, server, id))
}

// SetHealthCheck stores a health check, a new one when it has no identifier.
// What it visits begins again when it is another thing.
func (s *Store) SetHealthCheck(ctx context.Context, c HealthCheck) (HealthCheck, error) {
	now := formatTime(s.now())
	var err error
	if c.ID == 0 {
		err = s.db.QueryRowContext(ctx, `
			INSERT INTO health_checks (server_id, name, kind, target, every, timeout, status, text, any_certificate, tries, enabled, private, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			c.Server, c.Name, c.Kind, c.Target, c.Every, c.Timeout, c.Status, c.Text, bit(c.AnyCertificate), c.Tries, bit(c.Enabled), bit(c.Private), now, now).Scan(&c.ID)
	} else {
		// The columns on the right are the ones of before.
		const same = `kind = ?3 AND target = ?4 AND status = ?7 AND text = ?8 AND any_certificate = ?9 AND enabled = ?11`
		var result sql.Result
		result, err = s.db.ExecContext(ctx, `
			UPDATE health_checks SET
				state = CASE WHEN `+same+` THEN state ELSE '' END,
				problem = CASE WHEN `+same+` THEN problem ELSE '' END,
				misses = CASE WHEN `+same+` THEN misses ELSE 0 END,
				certificate_at = CASE WHEN `+same+` THEN certificate_at ELSE NULL END,
				name = ?2, kind = ?3, target = ?4, every = ?5, timeout = ?6, status = ?7, text = ?8, any_certificate = ?9, tries = ?10, enabled = ?11, private = ?12, updated_at = ?13
			WHERE server_id = ?1 AND id = ?14`,
			c.Server, c.Name, c.Kind, c.Target, c.Every, c.Timeout, c.Status, c.Text, bit(c.AnyCertificate), c.Tries, bit(c.Enabled), bit(c.Private), now, c.ID)
		if err == nil {
			err = found(result)
		}
	}
	switch {
	case isUnique(err):
		return HealthCheck{}, ErrCheckName
	case isForeign(err):
		return HealthCheck{}, ErrNoServer
	case errors.Is(err, ErrNotFound):
		return HealthCheck{}, err
	case err != nil:
		return HealthCheck{}, fmt.Errorf("store: store a health check: %w", err)
	}
	return s.HealthCheck(ctx, c.Server, c.ID)
}

// DeleteHealthCheck forgets a health check and its history.
func (s *Store) DeleteHealthCheck(ctx context.Context, server, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM health_checks WHERE server_id = ? AND id = ?`, server, id)
	if err != nil {
		return fmt.Errorf("store: delete a health check: %w", err)
	}
	return found(result)
}

// AddHealthResult stores how a visit went: the state of the check after it, and
// one more point of its history. A check that somebody changed meanwhile stays
// as it is.
func (s *Store) AddHealthResult(ctx context.Context, c HealthCheck, good bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: write a visit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	took := c.Took.Milliseconds()
	result, err := tx.ExecContext(ctx, `
		UPDATE health_checks SET state = ?, problem = ?, misses = ?, took = ?, answered = ?, checked_at = ?, changed_at = ?, certificate_at = ?
		WHERE id = ? AND updated_at = ?`,
		c.State, c.Problem, c.Misses, took, c.Answered, formatTime(c.CheckedAt), nullTime(c.ChangedAt), nullTime(c.CertificateAt), c.ID, formatTime(c.UpdatedAt))
	if err != nil {
		return fmt.Errorf("store: write a visit: %w", err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return nil
	}
	if !good {
		took = 0
	}
	for _, span := range []int64{1, 60} {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO health_points (check_id, span, at, total, good, took) VALUES (?, ?, ?, 1, ?, ?)
			ON CONFLICT DO UPDATE SET total = total + 1, good = good + excluded.good, took = took + excluded.took`,
			c.ID, span, c.CheckedAt.Unix()/(span*60)*(span*60), bit(good), took); err != nil {
			return fmt.Errorf("store: write a visit: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: write a visit: %w", err)
	}
	return nil
}

// HealthPoint is how some visits of a health check went.
type HealthPoint struct {
	At    time.Time
	Total int
	Good  int
	// Took is the average of the good ones.
	Took time.Duration
}

func scanHealthPoint(row scanner) (HealthPoint, error) {
	var (
		p        HealthPoint
		at, took int64
	)
	if err := row.Scan(&at, &p.Total, &p.Good, &took); err != nil {
		return p, fmt.Errorf("store: read the visits: %w", err)
	}
	p.At = time.Unix(at, 0).UTC()
	if p.Good > 0 {
		p.Took = time.Duration(took/int64(p.Good)) * time.Millisecond
	}
	return p, nil
}

// HealthPoints reads the visits of a health check since a moment, joined in
// steps, from the oldest. span is 1 or 60 minutes.
func (s *Store) HealthPoints(ctx context.Context, check int64, span int, step time.Duration, since time.Time) ([]HealthPoint, error) {
	seconds := int64(step / time.Second)
	rows, err := s.db.QueryContext(ctx, `
		SELECT at / ? * ?, SUM(total), SUM(good), SUM(took) FROM health_points WHERE check_id = ? AND span = ? AND at >= ? GROUP BY at / ? ORDER BY 1`,
		seconds, seconds, check, span, since.Unix(), seconds)
	if err != nil {
		return nil, fmt.Errorf("store: read the visits: %w", err)
	}
	return collect(rows, scanHealthPoint)
}

// HealthTotals sums the visits of each health check of a server since a moment.
func (s *Store) HealthTotals(ctx context.Context, server int64, span int, since time.Time) (map[int64]HealthPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT check_id, MIN(at), SUM(total), SUM(good), SUM(took) FROM health_points
		WHERE check_id IN (SELECT id FROM health_checks WHERE server_id = ?) AND span = ? AND at >= ? GROUP BY check_id`, server, span, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: sum the visits: %w", err)
	}
	out := map[int64]HealthPoint{}
	_, err = collect(rows, func(row scanner) (struct{}, error) {
		var id int64
		p, err := scanHealthPoint(after{row, &id})
		out[id] = p
		return struct{}{}, err
	})
	return out, err
}

// after reads a first column before the others.
type after struct {
	scanner
	first any
}

func (a after) Scan(targets ...any) error {
	return a.scanner.Scan(append([]any{a.first}, targets...)...)
}

// ForgetHealth deletes the visits of a span from before a moment.
func (s *Store) ForgetHealth(ctx context.Context, span int, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM health_points WHERE check_id IN (SELECT id FROM health_checks) AND span = ? AND at < ?`, span, before.Unix()); err != nil {
		return fmt.Errorf("store: delete the old visits: %w", err)
	}
	return nil
}
