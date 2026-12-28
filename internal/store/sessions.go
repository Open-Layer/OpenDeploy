package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Session is a login of a user. It is identified by the hash of its token,
// and it can only be used with its key.
type Session struct {
	TokenHash  []byte
	KeyHash    []byte
	UserID     int64
	CreatedAt  time.Time
	LastUsedAt time.Time
	// ExpiresAt is when the session ends, whether it is used or not.
	ExpiresAt time.Time
	Remote    string
	UserAgent string
}

// CreateSession stores a new session of a user as it was when it proved who it
// is: with that password, and with a second factor or not. It fails with
// ErrNotFound when one of them is another by now, or when the user cannot log in
// any more: that check takes time, and the change ended only the sessions that
// existed.
func (s *Store) CreateSession(ctx context.Context, session Session, user User) error {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, key_hash, user_id, created_at, last_used_at, expires_at, remote, user_agent)
		SELECT ?, ?, id, ?, ?, ?, ?, ? FROM users
		WHERE id = ? AND password_hash = ? AND disabled = 0 AND EXISTS (SELECT 1 FROM second_factors WHERE user_id = users.id) = ?`,
		session.TokenHash, session.KeyHash, formatTime(session.CreatedAt), formatTime(session.LastUsedAt),
		formatTime(session.ExpiresAt), session.Remote, session.UserAgent, session.UserID, user.PasswordHash, bit(user.SecondFactor))
	if err != nil {
		return fmt.Errorf("store: create the session: %w", err)
	}
	created, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: create the session: %w", err)
	}
	if created == 0 {
		return ErrNotFound
	}
	return nil
}

// SessionWithUser returns a session and its user by the hash of the token,
// or ErrNotFound. It does not say whether the session is still valid.
func (s *Store) SessionWithUser(ctx context.Context, tokenHash []byte) (Session, User, error) {
	var (
		session              Session
		created, used, until string
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT token_hash, key_hash, user_id, created_at, last_used_at, expires_at, remote, user_agent
		FROM sessions WHERE token_hash = ?`, tokenHash).
		Scan(&session.TokenHash, &session.KeyHash, &session.UserID, &created, &used, &until, &session.Remote, &session.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, User{}, ErrNotFound
	}
	if err != nil {
		return Session{}, User{}, fmt.Errorf("store: read the session: %w", err)
	}
	var errCreated, errUsed, errUntil error
	session.CreatedAt, errCreated = parseTime(created)
	session.LastUsedAt, errUsed = parseTime(used)
	session.ExpiresAt, errUntil = parseTime(until)
	if err := errors.Join(errCreated, errUsed, errUntil); err != nil {
		return Session{}, User{}, fmt.Errorf("store: the session has a date that cannot be read: %w", err)
	}
	user, err := s.User(ctx, session.UserID)
	if err != nil {
		return Session{}, User{}, err
	}
	return session, user, nil
}

// TouchSession stores the moment of the last use of a session.
func (s *Store) TouchSession(ctx context.Context, tokenHash []byte, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_used_at = ? WHERE token_hash = ?`, formatTime(at), tokenHash)
	if err != nil {
		return fmt.Errorf("store: update the session: %w", err)
	}
	return nil
}

// DeleteSession ends a session.
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("store: delete the session: %w", err)
	}
	return nil
}

// DeleteOtherSessions ends every session of a user but one.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID int64, tokenHash []byte) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, tokenHash); err != nil {
		return fmt.Errorf("store: delete the other sessions of the user %d: %w", userID, err)
	}
	return nil
}

// DeleteUserSessions ends every session of a user and returns how many
// there were.
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) (int64, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	if err != nil {
		return 0, fmt.Errorf("store: delete the sessions of the user %d: %w", userID, err)
	}
	deleted, _ := result.RowsAffected()
	return deleted, nil
}

// DeleteExpiredSessions deletes the sessions that ended, or that nobody used
// since a moment, and returns how many there were.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now, unusedSince time.Time) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM sessions WHERE expires_at <= ? OR last_used_at <= ?`, formatTime(now), formatTime(unusedSince))
	if err != nil {
		return 0, fmt.Errorf("store: delete the expired sessions: %w", err)
	}
	deleted, _ := result.RowsAffected()
	return deleted, nil
}

// CountSessions returns how many sessions a user has.
func (s *Store) CountSessions(ctx context.Context, userID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = ?`, userID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("store: count the sessions of the user %d: %w", userID, err)
	}
	return count, nil
}
