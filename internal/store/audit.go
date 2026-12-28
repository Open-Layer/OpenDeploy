package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// The ways in which something that a person asked for can end.
const (
	AuditDone    = "done"
	AuditRefused = "refused"
	AuditFailed  = "failed"
)

// AuditFact is one thing that an entry of the audit log says, as the name of a
// container.
type AuditFact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AuditEntry is something that somebody did, or tried to do.
type AuditEntry struct {
	ID int64
	// At is the first time, LastAt the last one, and Times how many there were.
	At     time.Time
	LastAt time.Time
	Times  int
	// Action is the operation of the API.
	Action  string
	Outcome string
	// Code is the one of the error, or empty.
	Code string
	// Username is who did it. When Known is false, it is only the user whose
	// account somebody tried to use, or empty.
	Username string
	Known    bool
	// Token is the name of the token that did it, or empty.
	Token  string
	Remote string
	// Server is zero when it is about none.
	Server     int64
	ServerName string
	Facts      []AuditFact
}

// AuditFilter says which entries to read. An empty field accepts everything.
type AuditFilter struct {
	Username string
	Server   int64
	// Area is the first part of the action, as "containers".
	Area string
	// Problems leaves only what did not end well.
	Problems bool
	From     time.Time
	To       time.Time
	// Before is the identifier of the last entry that the reader has, or zero.
	Before int64
	Limit  int
}

// AddAudit writes an entry. When it is a problem that repeats since a moment, it
// only counts it once more.
func (s *Store) AddAudit(ctx context.Context, e AuditEntry, since time.Time) error {
	if e.Facts == nil {
		e.Facts = []AuditFact{}
	}
	facts, err := json.Marshal(e.Facts)
	if err != nil {
		return fmt.Errorf("store: write the audit log: %w", err)
	}
	at := formatTime(e.At)
	if e.Outcome != AuditDone {
		result, err := s.db.ExecContext(ctx, `
			UPDATE audit SET times = times + 1, last_at = ? WHERE id = (
				SELECT id FROM audit INDEXED BY audit_problems
				WHERE outcome <> 'done' AND action = ? AND at >= ? AND outcome = ? AND code = ? AND username = ? AND known = ? AND token = ? AND remote = ? AND server_id = ? AND facts = ?
				ORDER BY id DESC LIMIT 1)`,
			at, e.Action, formatTime(since), e.Outcome, e.Code, e.Username, bit(e.Known), e.Token, e.Remote, e.Server, string(facts))
		if err != nil {
			return fmt.Errorf("store: write the audit log: %w", err)
		}
		if changed, err := result.RowsAffected(); err == nil && changed > 0 {
			return nil
		}
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO audit (at, last_at, action, outcome, code, username, known, token, remote, server_id, server, facts)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		at, at, e.Action, e.Outcome, e.Code, e.Username, bit(e.Known), e.Token, e.Remote, e.Server, e.ServerName, string(facts))
	if err != nil {
		return fmt.Errorf("store: write the audit log: %w", err)
	}
	return nil
}

// CountUnknownAudit returns how many entries there are since a moment of who the
// panel does not know.
func (s *Store) CountUnknownAudit(ctx context.Context, since time.Time) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit WHERE at >= ? AND known = 0`, formatTime(since)).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the audit log: %w", err)
	}
	return count, nil
}

// CountAuditProblems returns how many entries of a user since a moment are of
// something that the panel did not do.
func (s *Store) CountAuditProblems(ctx context.Context, username string, since time.Time) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit INDEXED BY audit_problems WHERE outcome <> 'done' AND username = ? AND at >= ? AND known = 1`,
		username, formatTime(since)).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the audit log: %w", err)
	}
	return count, nil
}

// Audit reads the audit log, from the newest to the oldest.
func (s *Store) Audit(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	where, args := []string{"1 = 1"}, []any{}
	add := func(text string, values ...any) { where, args = append(where, text), append(args, values...) }
	if f.Username != "" {
		add("username = ?", f.Username)
	}
	if f.Server != 0 {
		add("server_id = ?", f.Server)
	}
	if f.Area != "" {
		// A range and not LIKE, so nothing in the text is a pattern. A slash is
		// what goes after a dot.
		add("action >= ? AND action < ?", f.Area+".", f.Area+"/")
	}
	if f.Problems {
		add("outcome <> 'done'")
	}
	if !f.From.IsZero() {
		add("last_at >= ?", formatTime(f.From))
	}
	if !f.To.IsZero() {
		add("at < ?", formatTime(f.To))
	}
	if f.Before > 0 {
		add("id < ?", f.Before)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, at, last_at, times, action, outcome, code, username, known, token, remote, server_id, server, facts
		FROM audit WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, append(args, f.Limit)...)
	if err != nil {
		return nil, fmt.Errorf("store: read the audit log: %w", err)
	}
	return collect(rows, func(row scanner) (AuditEntry, error) {
		var (
			e               AuditEntry
			at, last, facts string
		)
		if err := row.Scan(&e.ID, &at, &last, &e.Times, &e.Action, &e.Outcome, &e.Code, &e.Username, &e.Known, &e.Token, &e.Remote, &e.Server, &e.ServerName, &facts); err != nil {
			return AuditEntry{}, fmt.Errorf("store: read the audit log: %w", err)
		}
		if err := json.Unmarshal([]byte(facts), &e.Facts); err != nil {
			return AuditEntry{}, fmt.Errorf("store: the entry %d of the audit log cannot be read: %w", e.ID, err)
		}
		return e, parseTimes([]string{at, last}, &e.At, &e.LastAt)
	})
}

// AuditUsers lists the names of who is in the audit log.
func (s *Store) AuditUsers(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT username FROM audit WHERE username <> '' ORDER BY username`)
	if err != nil {
		return nil, fmt.Errorf("store: list the users of the audit log: %w", err)
	}
	return collect(rows, func(row scanner) (string, error) {
		var name string
		err := row.Scan(&name)
		return name, err
	})
}

// ForgetAudit deletes the entries from before a moment.
func (s *Store) ForgetAudit(ctx context.Context, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM audit WHERE last_at < ?`, formatTime(before)); err != nil {
		return fmt.Errorf("store: delete the old part of the audit log: %w", err)
	}
	return nil
}
