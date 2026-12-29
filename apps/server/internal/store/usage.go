package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// The spans of the points of the history, in minutes.
const (
	// UsageMinute points stay for one day, and UsageQuarter ones for a month.
	UsageMinute  = 1
	UsageQuarter = 15
)

// MaxUsageSeries is how many containers of a server have a history. With more of
// them, the ones that nobody measured since longer ago lose theirs.
const MaxUsageSeries = 1000

// UsagePoint is how much something used for a while. A nil value was not
// measured.
type UsagePoint struct {
	// At is when it starts.
	At        time.Time
	CPU       *float64
	CPUMax    *float64
	Memory    *int64
	MemoryMax *int64
	// Disk is only for a server.
	Disk *int64
}

// UsageSeries is what a point of the history is of.
type UsageSeries struct {
	Server int64
	// Container is empty for the server itself.
	Container string
	// MemoryTotal and DiskTotal are what the server has.
	MemoryTotal int64
	DiskTotal   int64
}

// UsageRecord is a new point of a series.
type UsageRecord struct {
	UsageSeries
	Point UsagePoint
}

// AddUsage writes what was measured in one minute.
func (s *Store) AddUsage(ctx context.Context, records []UsageRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: write the history: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	servers := map[int64]bool{}
	for _, r := range records {
		var id int64
		err := tx.QueryRowContext(ctx, `
			INSERT INTO usage_series (server_id, container, memory_total, disk_total, seen_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (server_id, container) DO UPDATE SET memory_total = excluded.memory_total, disk_total = excluded.disk_total, seen_at = excluded.seen_at RETURNING id`,
			r.Server, r.Container, r.MemoryTotal, r.DiskTotal, r.Point.At.Unix()).Scan(&id)
		if isForeign(err) {
			// Somebody deleted the server meanwhile.
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: write the history: %w", err)
		}
		p := r.Point
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO usage_points (series_id, span, at, cpu, cpu_max, memory, memory_max, disk) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`,
			id, UsageMinute, p.At.Unix(), p.CPU, p.CPUMax, p.Memory, p.MemoryMax, p.Disk); err != nil {
			return fmt.Errorf("store: write the history: %w", err)
		}
		servers[r.Server] = true
	}
	for server := range servers {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM usage_series WHERE id IN (
				SELECT id FROM usage_series WHERE server_id = ? AND container <> '' ORDER BY seen_at DESC, id DESC LIMIT -1 OFFSET ?)`, server, MaxUsageSeries); err != nil {
			return fmt.Errorf("store: write the history: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: write the history: %w", err)
	}
	return nil
}

// SumUsage makes the points of a quarter of an hour from the ones of each
// minute, for the quarters between two moments. Doing it again changes nothing.
func (s *Store) SumUsage(ctx context.Context, from, to time.Time) error {
	const quarter = UsageQuarter * 60
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO usage_points (series_id, span, at, cpu, cpu_max, memory, memory_max, disk)
		SELECT series_id, ?, at / ? * ?, AVG(cpu), MAX(cpu_max), CAST(AVG(memory) AS INTEGER), MAX(memory_max), CAST(AVG(disk) AS INTEGER)
		FROM usage_points WHERE series_id IN (SELECT id FROM usage_series) AND span = ? AND at >= ? AND at < ?
		GROUP BY series_id, at / ?`,
		UsageQuarter, quarter, quarter, UsageMinute, from.Unix()/quarter*quarter, to.Unix()/quarter*quarter, quarter)
	if err != nil {
		return fmt.Errorf("store: sum the history: %w", err)
	}
	return nil
}

// ForgetUsage deletes the points of a span from before a moment, and what has
// no history anymore.
func (s *Store) ForgetUsage(ctx context.Context, span int, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM usage_points WHERE series_id IN (SELECT id FROM usage_series) AND span = ? AND at < ?`, span, before.Unix()); err != nil {
		return fmt.Errorf("store: delete the old history: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM usage_series WHERE NOT EXISTS (SELECT 1 FROM usage_points WHERE series_id = usage_series.id)`); err != nil {
		return fmt.Errorf("store: delete the old history: %w", err)
	}
	return nil
}

// Usage reads the history of a server or of one of its containers since a
// moment, from the oldest point. Each point it returns is of a step, which joins
// the ones of the span. Without a history it returns ErrNotFound.
func (s *Store) Usage(ctx context.Context, server int64, container string, span int, step time.Duration, since time.Time) (UsageSeries, []UsagePoint, error) {
	series := UsageSeries{Server: server, Container: container}
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id, memory_total, disk_total FROM usage_series WHERE server_id = ? AND container = ?`, server, container).
		Scan(&id, &series.MemoryTotal, &series.DiskTotal)
	if err == sql.ErrNoRows {
		return series, nil, ErrNotFound
	}
	if err != nil {
		return series, nil, fmt.Errorf("store: read the history: %w", err)
	}
	seconds := int64(step / time.Second)
	rows, err := s.db.QueryContext(ctx, `
		SELECT at / ? * ?, AVG(cpu), MAX(cpu_max), CAST(AVG(memory) AS INTEGER), MAX(memory_max), CAST(AVG(disk) AS INTEGER)
		FROM usage_points WHERE series_id = ? AND span = ? AND at >= ? GROUP BY at / ? ORDER BY 1`,
		seconds, seconds, id, span, since.Unix(), seconds)
	if err != nil {
		return series, nil, fmt.Errorf("store: read the history: %w", err)
	}
	points, err := collect(rows, func(row scanner) (UsagePoint, error) {
		var (
			p  UsagePoint
			at int64
		)
		err := row.Scan(&at, &p.CPU, &p.CPUMax, &p.Memory, &p.MemoryMax, &p.Disk)
		p.At = time.Unix(at, 0).UTC()
		return p, err
	})
	return series, points, err
}

// LastUsage returns when the panel measured a server for the last time, or the
// zero time.
func (s *Store) LastUsage(ctx context.Context, server int64) (time.Time, error) {
	var at sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT MAX(at) FROM usage_points WHERE series_id = (SELECT id FROM usage_series WHERE server_id = ? AND container = '') AND span = ?`, server, UsageMinute).Scan(&at)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: read the history: %w", err)
	}
	if !at.Valid {
		return time.Time{}, nil
	}
	return time.Unix(at.Int64, 0).UTC(), nil
}
