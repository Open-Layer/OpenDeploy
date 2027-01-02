package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrTokenName says that another token of the user has the name.
var ErrTokenName = errors.New("store: another token has this name")

// --- The second factor ---

// SecondFactor is what the panel needs to check the codes of a user.
type SecondFactor struct {
	// Secret is encrypted.
	Secret []byte
	// LastStep is the last period whose code somebody used.
	LastStep int64
	// Codes is how many codes to recover the access are left.
	Codes int
}

// SetSecondFactor turns on the second factor of a user, with its codes to recover
// the access. It fails with ErrNotFound when the password is not the one with
// this hash anymore, or when the user already has a second factor.
func (s *Store) SetSecondFactor(ctx context.Context, user int64, passwordHash string, f SecondFactor, codes [][]byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: turn on the second factor: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO second_factors (user_id, secret, last_step, created_at)
		SELECT id, ?, ?, ? FROM users WHERE id = ? AND password_hash = ? AND NOT EXISTS (SELECT 1 FROM second_factors WHERE user_id = users.id)`,
		f.Secret, f.LastStep, formatTime(s.now()), user, passwordHash)
	if err != nil {
		return fmt.Errorf("store: turn on the second factor: %w", err)
	}
	if err := found(result); err != nil {
		return err
	}
	if err := addCodes(ctx, tx, user, codes); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: turn on the second factor: %w", err)
	}
	return nil
}

func addCodes(ctx context.Context, tx *sql.Tx, user int64, codes [][]byte) error {
	for _, code := range codes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`, user, code); err != nil {
			return fmt.Errorf("store: write the codes to recover the access: %w", err)
		}
	}
	return nil
}

// SetRecoveryCodes replaces the codes to recover the access of a user.
func (s *Store) SetRecoveryCodes(ctx context.Context, user int64, codes [][]byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: write the codes to recover the access: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, user); err != nil {
		return fmt.Errorf("store: write the codes to recover the access: %w", err)
	}
	if err := addCodes(ctx, tx, user, codes); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: write the codes to recover the access: %w", err)
	}
	return nil
}

// SecondFactor returns the one of a user, or ErrNotFound when it has none.
func (s *Store) SecondFactor(ctx context.Context, user int64) (SecondFactor, error) {
	var f SecondFactor
	err := s.db.QueryRowContext(ctx, `
		SELECT secret, last_step, (SELECT COUNT(*) FROM recovery_codes WHERE user_id = second_factors.user_id)
		FROM second_factors WHERE user_id = ?`, user).Scan(&f.Secret, &f.LastStep, &f.Codes)
	if errors.Is(err, sql.ErrNoRows) {
		return SecondFactor{}, ErrNotFound
	}
	if err != nil {
		return SecondFactor{}, fmt.Errorf("store: read the second factor: %w", err)
	}
	return f, nil
}

// UseStep says that somebody used the code of a period. It fails with ErrNotFound
// when a code of that period, or of a later one, was already used.
func (s *Store) UseStep(ctx context.Context, user, step int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE second_factors SET last_step = ? WHERE user_id = ? AND last_step < ?`, step, user, step)
	if err != nil {
		return fmt.Errorf("store: use a code: %w", err)
	}
	return found(result)
}

// UseRecoveryCode deletes a code to recover the access. It fails with ErrNotFound
// when the user does not have it.
func (s *Store) UseRecoveryCode(ctx context.Context, user int64, hash []byte) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ? AND code_hash = ?`, user, hash)
	if err != nil {
		return fmt.Errorf("store: use a code to recover the access: %w", err)
	}
	return found(result)
}

// DeleteSecondFactor turns off the second factor of a user. It says whether the
// user had one.
func (s *Store) DeleteSecondFactor(ctx context.Context, user int64) (bool, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM second_factors WHERE user_id = ?`, user)
	if err != nil {
		return false, fmt.Errorf("store: turn off the second factor: %w", err)
	}
	return found(result) == nil, nil
}

// CountSecondFactors returns how many users have one.
func (s *Store) CountSecondFactors(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM second_factors`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the second factors: %w", err)
	}
	return count, nil
}

// --- The tokens of the API ---

// AccessToken lets a program use the API in the name of a user.
type AccessToken struct {
	ID     int64
	UserID int64
	Email  string
	Name   string
	Hash   []byte
	// Start is the first letters of the token, to tell it apart.
	Start string
	// Scope is the role that limits it, or "all".
	Scope string
	// Server is the only one that it reaches, or zero.
	Server int64
	// Restart says that it can also restart a whole server, while its user is an
	// administrator.
	Restart    bool
	CreatedAt  time.Time
	ExpiresAt  time.Time // zero means never
	LastUsedAt time.Time // zero means never
	LastRemote string
}

const tokenColumns = `access_tokens.id, user_id, email, name, token_hash, start, scope, COALESCE(server_id, 0), can_restart, access_tokens.created_at,
	COALESCE(expires_at, ''), COALESCE(last_used_at, ''), last_remote`

func scanToken(row scanner) (AccessToken, error) {
	var (
		t                    AccessToken
		created, until, used string
	)
	err := row.Scan(&t.ID, &t.UserID, &t.Email, &t.Name, &t.Hash, &t.Start, &t.Scope, &t.Server, &t.Restart, &created, &until, &used, &t.LastRemote)
	if errors.Is(err, sql.ErrNoRows) {
		return AccessToken{}, ErrNotFound
	}
	if err != nil {
		return AccessToken{}, fmt.Errorf("store: read a token: %w", err)
	}
	for _, date := range []struct {
		text string
		out  *time.Time
	}{{created, &t.CreatedAt}, {until, &t.ExpiresAt}, {used, &t.LastUsedAt}} {
		if date.text == "" {
			continue
		}
		if *date.out, err = parseTime(date.text); err != nil {
			return AccessToken{}, fmt.Errorf("store: the token %d has a date that cannot be read: %w", t.ID, err)
		}
	}
	return t, nil
}

// optional is a date for the database, where zero is nothing.
func optional(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return formatTime(at)
}

// AddToken stores a token of a user that can log in. session is the hash of the
// session that asks for it. Without that session it fails with ErrNotFound: a new
// password ended it, and with it the tokens of the user.
func (s *Store) AddToken(ctx context.Context, t AccessToken, session []byte) (AccessToken, error) {
	var server any
	if t.Server != 0 {
		server = t.Server
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO access_tokens (user_id, name, token_hash, start, scope, server_id, can_restart, created_at, expires_at)
		SELECT id, ?, ?, ?, ?, ?, ?, ?, ? FROM users
		WHERE id = ? AND disabled = 0 AND EXISTS (SELECT 1 FROM sessions WHERE token_hash = ? AND user_id = users.id)`,
		t.Name, t.Hash, t.Start, t.Scope, server, t.Restart, formatTime(s.now()), optional(t.ExpiresAt), t.UserID, session)
	switch {
	case isUnique(err):
		return AccessToken{}, ErrTokenName
	case isForeign(err):
		return AccessToken{}, ErrNoServer
	case err != nil:
		return AccessToken{}, fmt.Errorf("store: create a token: %w", err)
	}
	if err := found(result); err != nil {
		return AccessToken{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return AccessToken{}, fmt.Errorf("store: create a token: %w", err)
	}
	return s.token(ctx, `access_tokens.id = ?`, id)
}

func (s *Store) token(ctx context.Context, where string, args ...any) (AccessToken, error) {
	return scanToken(s.db.QueryRowContext(ctx, `SELECT `+tokenColumns+` FROM access_tokens JOIN users ON users.id = user_id WHERE `+where, args...))
}

// TokenWithUser returns a token and its user by the hash of the token, or
// ErrNotFound. It does not say whether the token is still valid.
func (s *Store) TokenWithUser(ctx context.Context, hash []byte) (AccessToken, User, error) {
	token, err := s.token(ctx, `token_hash = ?`, hash)
	if err != nil {
		return AccessToken{}, User{}, err
	}
	user, err := s.User(ctx, token.UserID)
	return token, user, err
}

// Token returns a token by its identifier.
func (s *Store) Token(ctx context.Context, id int64) (AccessToken, error) {
	return s.token(ctx, `access_tokens.id = ?`, id)
}

// Tokens lists the tokens of a user, or of everybody when user is zero.
func (s *Store) Tokens(ctx context.Context, user int64) ([]AccessToken, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+tokenColumns+` FROM access_tokens JOIN users ON users.id = user_id
		WHERE ? = 0 OR user_id = ? ORDER BY email, name`, user, user)
	if err != nil {
		return nil, fmt.Errorf("store: list the tokens: %w", err)
	}
	return collect(rows, scanToken)
}

// CountTokens returns how many tokens a user has.
func (s *Store) CountTokens(ctx context.Context, user int64) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM access_tokens WHERE user_id = ?`, user).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the tokens: %w", err)
	}
	return count, nil
}

// TouchToken stores the moment and the address of the last use of a token.
func (s *Store) TouchToken(ctx context.Context, id int64, at time.Time, remote string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE access_tokens SET last_used_at = ?, last_remote = ? WHERE id = ?`, formatTime(at), remote, id); err != nil {
		return fmt.Errorf("store: update a token: %w", err)
	}
	return nil
}

// DeleteToken deletes a token.
func (s *Store) DeleteToken(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM access_tokens WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete a token: %w", err)
	}
	return found(result)
}
