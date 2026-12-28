package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

var (
	// ErrEmailTaken says that another user has the email.
	ErrEmailTaken = errors.New("store: the email is taken")
	// ErrAlreadySetUp says that the first user already exists.
	ErrAlreadySetUp = errors.New("store: the panel already has users")
	// ErrLastAdmin says that a change would leave the panel without an
	// administrator that can log in.
	ErrLastAdmin = errors.New("store: the panel needs an active administrator")
)

// User is a user of the panel.
type User struct {
	ID           int64
	Email        string
	DisplayName  string
	PasswordHash string
	// Admin says that the user can do everything, on every server. The
	// database guarantees that one active user always can.
	Admin bool
	// Roles is the role on each server, by its identifier. It is empty for an
	// administrator.
	Roles       map[int64]string
	Disabled    bool
	Locale      string
	Theme       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	LastLoginAt *time.Time
	// SecondFactor says whether the login needs a code too.
	SecondFactor bool
	// Tokens is how many tokens of the API it has.
	Tokens int
}

// NewUser is what creating a user needs.
type NewUser struct {
	Email        string
	DisplayName  string
	PasswordHash string
	Admin        bool
	// Roles is not for an administrator.
	Roles map[int64]string
}

// UserChange is what can change in a user. A nil field stays as it is.
type UserChange struct {
	Email       *string
	DisplayName *string
	Admin       *bool
	// Roles replaces the role on every server when it is not nil.
	Roles    map[int64]string
	Disabled *bool
	Locale   *string
	Theme    *string
}

const userColumns = `id, email, display_name, password_hash, admin, disabled, locale, theme, created_at, updated_at, last_login_at,
	(SELECT json_group_object(server_id, role) FROM server_roles WHERE user_id = users.id),
	EXISTS (SELECT 1 FROM second_factors WHERE user_id = users.id), (SELECT COUNT(*) FROM access_tokens WHERE user_id = users.id)`

type scanner interface {
	Scan(dest ...any) error
}

func scanUser(row scanner) (User, error) {
	var (
		u                User
		created, updated string
		lastLogin        sql.NullString
		admin, disabled  int
		second           int
		roles            string
	)
	err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.PasswordHash, &admin, &disabled, &u.Locale, &u.Theme, &created, &updated, &lastLogin, &roles, &second, &u.Tokens)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.Admin, u.Disabled, u.SecondFactor = admin != 0, disabled != 0, second != 0
	if err := json.Unmarshal([]byte(roles), &u.Roles); err != nil {
		return User{}, fmt.Errorf("store: the roles of the user %d cannot be read: %w", u.ID, err)
	}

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

// isForeign says whether an error is about something that names a thing that
// does not exist.
func isForeign(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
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
// ErrAlreadySetUp when a user exists, also if two requests arrive together. It
// is always an administrator.
func (s *Store) CreateFirstUser(ctx context.Context, u NewUser) (User, error) {
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO users (email, display_name, password_hash, admin, created_at, updated_at)
		SELECT ?, ?, ?, 1, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM users)`,
		u.Email, u.DisplayName, u.PasswordHash, now, now)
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

// CreateUser creates a user. It fails with ErrEmailTaken when another
// user has the email, whatever its case, and with ErrNoServer when it has a
// role on a server that does not exist.
func (s *Store) CreateUser(ctx context.Context, u NewUser) (User, error) {
	fail := func(err error) (User, error) { return User{}, fmt.Errorf("store: create the user: %w", err) }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback() }()

	now := formatTime(s.now())
	result, err := tx.ExecContext(ctx, `
		INSERT INTO users (email, display_name, password_hash, admin, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		u.Email, u.DisplayName, u.PasswordHash, bit(u.Admin), now, now)
	if isUnique(err) {
		return User{}, ErrEmailTaken
	}
	if err != nil {
		return fail(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return fail(err)
	}
	if err := setRoles(ctx, tx, id, u.Roles); errors.Is(err, ErrNoServer) {
		return User{}, err
	} else if err != nil {
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return s.User(ctx, id)
}

func bit(value bool) int {
	if value {
		return 1
	}
	return 0
}

// setRoles replaces the role of a user on every server.
func setRoles(ctx context.Context, tx *sql.Tx, user int64, roles map[int64]string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM server_roles WHERE user_id = ?`, user); err != nil {
		return err
	}
	for server, role := range roles {
		_, err := tx.ExecContext(ctx, `INSERT INTO server_roles (user_id, server_id, role) VALUES (?, ?, ?)`, user, server, role)
		if isForeign(err) {
			return ErrNoServer
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// User returns a user by its identifier, or ErrNotFound.
func (s *Store) User(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("store: read the user %d: %w", id, err)
	}
	return u, err
}

// UserByEmail returns a user by its email, whatever its case, or
// ErrNotFound.
func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE email = ?`, email))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("store: read the user: %w", err)
	}
	return u, err
}

// Users lists the users, by email.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY email COLLATE NOCASE`)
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
		`SELECT COUNT(*) FROM users WHERE admin = 1 AND disabled = 0 AND id <> ?`, except).Scan(&count)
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
	if change.Email != nil {
		next.Email = *change.Email
	}
	if change.DisplayName != nil {
		next.DisplayName = *change.DisplayName
	}
	if change.Admin != nil {
		next.Admin = *change.Admin
	}
	if change.Roles != nil {
		next.Roles = change.Roles
	}
	if next.Admin {
		next.Roles = nil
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

	wasAdmin := current.Admin && !current.Disabled
	staysAdmin := next.Admin && !next.Disabled
	if wasAdmin && !staysAdmin {
		others, err := activeAdmins(ctx, tx, id)
		if err != nil {
			return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
		}
		if others == 0 {
			return User{}, ErrLastAdmin
		}
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE users SET email = ?, display_name = ?, admin = ?, disabled = ?, locale = ?, theme = ?, updated_at = ? WHERE id = ?`,
		next.Email, next.DisplayName, bit(next.Admin), bit(next.Disabled), next.Locale, next.Theme, formatTime(s.now()), id)
	if isUnique(err) {
		return User{}, ErrEmailTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
	}
	if !maps.Equal(current.Roles, next.Roles) {
		if err := setRoles(ctx, tx, id, next.Roles); errors.Is(err, ErrNoServer) {
			return User{}, err
		} else if err != nil {
			return User{}, fmt.Errorf("store: update the user %d: %w", id, err)
		}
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

// ResetPassword replaces the hash of the password of a user, ends its sessions
// and deletes its tokens, all at once.
func (s *Store) ResetPassword(ctx context.Context, id int64, hash string) error {
	wrong := func(err error) error { return fmt.Errorf("store: set the password of the user %d: %w", id, err) }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return wrong(err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, formatTime(s.now()), id)
	if err != nil {
		return wrong(err)
	}
	if err := found(result); err != nil {
		return err
	}
	for _, statement := range []string{`DELETE FROM sessions WHERE user_id = ?`, `DELETE FROM access_tokens WHERE user_id = ?`} {
		if _, err := tx.ExecContext(ctx, statement, id); err != nil {
			return wrong(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return wrong(err)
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
	if current.Admin && !current.Disabled {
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
