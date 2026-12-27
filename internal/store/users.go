package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The role that can do everything. The database guarantees that one active
// user always has it.
const adminRole = "admin"

var (
	// ErrUsernameTaken says that another user has the username.
	ErrUsernameTaken = errors.New("store: the username is taken")
	// ErrAlreadySetUp says that the first user already exists.
	ErrAlreadySetUp = errors.New("store: the panel already has users")
	// ErrLastAdmin says that a change would leave the panel without an
	// administrator that can log in.
	ErrLastAdmin = errors.New("store: the panel needs an active administrator")
)

// User is a user of the panel.
type User struct {
	ID           int64
	Username     string
	DisplayName  string
	PasswordHash string
	Role         string
	Disabled     bool
	Locale       string
	Theme        string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastLoginAt  *time.Time
}

// NewUser is what creating a user needs.
type NewUser struct {
	Username     string
	DisplayName  string
	PasswordHash string
	Role         string
}

// UserChange is what can change in a user. A nil field stays as it is.
type UserChange struct {
	DisplayName *string
	Role        *string
	Disabled    *bool
	Locale      *string
	Theme       *string
}

const userColumns = `id, username, display_name, password_hash, role, disabled, locale, theme, created_at, updated_at, last_login_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanUser(row scanner) (User, error) {
	var (
		u                User
		created, updated string
		lastLogin        sql.NullString
		disabled         int
	)
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Role, &disabled, &u.Locale, &u.Theme, &created, &updated, &lastLogin)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.Disabled = disabled != 0

	var errCreated, errUpdated, errLogin error
	u.CreatedAt, errCreated = parseTime(created)
	u.UpdatedAt, errUpdated = parseTime(updated)
	if lastLogin.Valid {
		var at time.Time
		at, errLogin = parseTime(lastLogin.String)
		u.LastLoginAt = &at
	}
	if err := errors.Join(errCreated, errUpdated, errLogin); err != nil {
		return User{}, fmt.Errorf("store: the user %d has a date that cannot be read: %w", u.ID, err)
	}
	return u, nil
}

// isUnique says whether an error is a broken UNIQUE constraint.
func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// CountUsers returns how many users exist.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the users: %w", err)
	}
	return count, nil
}

// CreateFirstUser creates the first user of the panel. It fails with
// ErrAlreadySetUp when a user exists, also if two requests arrive together.
func (s *Store) CreateFirstUser(ctx context.Context, u NewUser) (User, error) {
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO users (username, display_name, password_hash, role, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM users)`,
		u.Username, u.DisplayName, u.PasswordHash, u.Role, now, now)
	if err != nil {
		return User{}, fmt.Errorf("store: create the first user: %w", err)
	}
	if created, err := result.RowsAffected(); err != nil || created == 0 {
		return User{}, ErrAlreadySetUp
	}
	id, err := result.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("store: create the first user: %w", err)
	}
	return s.User(ctx, id)
}

// CreateUser creates a user. It fails with ErrUsernameTaken when another
// user has the username, whatever its case.
func (s *Store) CreateUser(ctx context.Context, u NewUser) (User, error) {
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO users (username, display_name, password_hash, role, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		u.Username, u.DisplayName, u.PasswordHash, u.Role, now, now)
	if isUnique(err) {
		return User{}, ErrUsernameTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("store: create the user: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("store: create the user: %w", err)
	}
	return s.User(ctx, id)
}

// User returns a user by its identifier, or ErrNotFound.
func (s *Store) User(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("store: read the user %d: %w", id, err)
	}
	return u, err
}

// UserByUsername returns a user by its username, whatever its case, or
// ErrNotFound.
func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE username = ?`, username))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("store: read the user: %w", err)
	}
	return u, err
}

// Users lists the users, by username.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY username COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("store: list the users: %w", err)
	}
	defer func() { _ = rows.Close() }()
	users := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the users: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the users: %w", err)
	}
	return users, nil
}

// activeAdmins counts the administrators that can log in, without one user.
func activeAdmins(ctx context.Context, tx *sql.Tx, except int64) (int, error) {
	var count int
	err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role = ? AND disabled = 0 AND id <> ?`, adminRole, except).Scan(&count)
	return count, err
}

// UpdateUser changes a user. It fails with ErrLastAdmin when the change
// would leave the panel without an administrator that can log in. The check
// and the change happen together, so two requests cannot remove the last two
// administrators at once.
func (s *Store) UpdateUser(ctx context.Context, id int64, change UserChange) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
	}

	next := current
	if change.DisplayName != nil {
		next.DisplayName = *change.DisplayName
	}
	if change.Role != nil {
		next.Role = *change.Role
	}
	if change.Disabled != nil {
		next.Disabled = *change.Disabled
	}
	if change.Locale != nil {
		next.Locale = *change.Locale
	}
	if change.Theme != nil {
		next.Theme = *change.Theme
	}

	wasAdmin := current.Role == adminRole && !current.Disabled
	staysAdmin := next.Role == adminRole && !next.Disabled
	if wasAdmin && !staysAdmin {
		others, err := activeAdmins(ctx, tx, id)
		if err != nil {
			return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
		}
		if others == 0 {
			return User{}, ErrLastAdmin
		}
	}

	disabled := 0
	if next.Disabled {
		disabled = 1
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE users SET display_name = ?, role = ?, disabled = ?, locale = ?, theme = ?, updated_at = ? WHERE id = ?`,
		next.DisplayName, next.Role, disabled, next.Locale, next.Theme, formatTime(s.now()), id)
	if err != nil {
		return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
	}
	updated, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err != nil {
		return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
	}
	return updated, nil
}

// SetPassword replaces the hash of the password of a user.
func (s *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, formatTime(s.now()), id)
	if err != nil {
		return fmt.Errorf("store: set the password of the user %d: %w", id, err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return ErrNotFound
	}
	return nil
}

// ReplacePassword does the same only while the password is still the one with
// the first hash. Otherwise it fails with ErrNotFound, and the password that
// somebody else set stays.
func (s *Store) ReplacePassword(ctx context.Context, id int64, from, to string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ? AND password_hash = ?`, to, formatTime(s.now()), id, from)
	if err != nil {
		return fmt.Errorf("store: replace the password of the user %d: %w", id, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: replace the password of the user %d: %w", id, err)
	}
	if changed == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordLogin stores the moment of the last login of a user.
func (s *Store) RecordLogin(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, formatTime(s.now()), id)
	if err != nil {
		return fmt.Errorf("store: record the login of the user %d: %w", id, err)
	}
	return nil
}

// DeleteUser deletes a user and its sessions. It fails with ErrLastAdmin
// when the user is the only administrator that can log in.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete the user %d: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("store: delete the user %d: %w", id, err)
	}
	if current.Role == adminRole && !current.Disabled {
		others, err := activeAdmins(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("store: delete the user %d: %w", id, err)
		}
		if others == 0 {
			return ErrLastAdmin
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete the user %d: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete the user %d: %w", id, err)
	}
	return nil
}
