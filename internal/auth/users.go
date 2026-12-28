package auth

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/internal/store"
)

// The languages and the themes that a user can choose. An empty language
// follows the browser.
var (
	locales = []string{"", "en", "es"}
	themes  = []string{"light", "dark", "system"}
)

// NewUser is what creating a user needs.
type NewUser struct {
	Username    string
	DisplayName string
	Password    string
	// Admin makes the user an administrator, on every server.
	Admin bool
	// Roles is the role on each server of who is not.
	Roles map[int64]rbac.Role
}

// UserChange is what an administrator can change in a user. A nil field
// stays as it is.
type UserChange struct {
	DisplayName *string
	Admin       *bool
	// Roles replaces the role on every server when it is not nil.
	Roles    map[int64]rbac.Role
	Disabled *bool
}

// ProfileChange is what a user can change in its own account. A nil field
// stays as it is.
type ProfileChange struct {
	DisplayName *string
	Locale      *string
	Theme       *string
}

func invalid(fields ...spec.FieldError) *spec.Error {
	return &spec.Error{Status: 422, Code: "request.invalid", Detail: "the request is not valid", Fields: fields}
}

func passwordProblem(field, reason string) spec.FieldError {
	details := map[string]string{
		PasswordTooShort:       "it needs at least 12 characters",
		PasswordTooLong:        "it accepts at most 128 characters",
		PasswordIsTheUsername:  "it cannot be the username",
		PasswordIsOneCharacter: "it cannot be one character repeated",
	}
	return spec.FieldError{Field: field, Code: reason, Detail: details[reason]}
}

// checkRoles prepares the roles of a user for the database. An administrator has
// none: it can do everything on every server.
func checkRoles(admin bool, roles map[int64]rbac.Role) (map[int64]string, []spec.FieldError) {
	out := map[int64]string{}
	for server, role := range roles {
		if role != rbac.Operator && role != rbac.Viewer {
			return nil, []spec.FieldError{{Field: "roles", Code: "not_allowed", Detail: "it is not a role of a server"}}
		}
		out[server] = string(role)
	}
	if admin && len(out) > 0 {
		return nil, []spec.FieldError{{Field: "roles", Code: "not_allowed", Detail: "an administrator has every permission on every server"}}
	}
	return out, nil
}

// createUser checks and stores a new user. The first one of the panel is
// created only if no other exists.
func (s *Service) createUser(ctx context.Context, in NewUser, first bool) (store.User, error) {
	var problems []spec.FieldError
	username := normalizeUsername(in.Username)
	if !usernamePattern.MatchString(username) {
		problems = append(problems, spec.FieldError{Field: "username", Code: "invalid_format",
			Detail: "it needs 3 to 32 characters: lower case letters, digits, dots, dashes and underscores, starting with a letter or a digit"})
	}
	displayName, ok := cleanDisplayName(in.DisplayName)
	if !ok {
		problems = append(problems, spec.FieldError{Field: "displayName", Code: "invalid_format", Detail: "it accepts at most 64 characters"})
	}
	roles, wrong := checkRoles(in.Admin, in.Roles)
	problems = append(problems, wrong...)
	if reason := CheckPassword(in.Password, username); reason != "" {
		problems = append(problems, passwordProblem("password", reason))
	}
	if len(problems) > 0 {
		return store.User{}, invalid(problems...)
	}

	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return store.User{}, err
	}
	record := store.NewUser{Username: username, DisplayName: displayName, PasswordHash: hash, Admin: in.Admin, Roles: roles}
	if first {
		user, err := s.store.CreateFirstUser(ctx, record)
		if errors.Is(err, store.ErrAlreadySetUp) {
			return store.User{}, spec.Conflict("setup.completed", "the panel already has an administrator")
		}
		return user, err
	}
	user, err := s.store.CreateUser(ctx, record)
	if errors.Is(err, store.ErrUsernameTaken) {
		return store.User{}, spec.Conflict("user.username_taken", "another user has this username")
	}
	if errors.Is(err, store.ErrNoServer) {
		return store.User{}, NoServer()
	}
	return user, err
}

func notFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return spec.NotFound("user.not_found", "there is no such user")
	}
	return err
}

// --- The users, for an administrator ---

// Users lists the users.
func (s *Service) Users(ctx context.Context) ([]store.User, error) {
	return s.store.Users(ctx)
}

// User returns a user.
func (s *Service) User(ctx context.Context, id int64) (store.User, error) {
	user, err := s.store.User(ctx, id)
	return user, notFound(err)
}

// CreateUser creates a user.
func (s *Service) CreateUser(ctx context.Context, in NewUser) (store.User, error) {
	user, err := s.createUser(ctx, in, false)
	if err != nil {
		return store.User{}, err
	}
	s.event(slog.LevelInfo, "user.created", "user", user.Username, "admin", user.Admin, "roles", user.Roles, "by", actor(ctx))
	return user, nil
}

// UpdateUser changes a user. A change of its roles, or disabling it, ends
// its sessions.
//
// Nobody changes its own roles or disables itself: a mistake there would
// lock the person out. The panel always keeps an administrator that can
// log in.
func (s *Service) UpdateUser(ctx context.Context, id int64, change UserChange) (store.User, error) {
	current, err := s.User(ctx, id)
	if err != nil {
		return store.User{}, err
	}
	record := store.UserChange{Disabled: change.Disabled}
	if change.DisplayName != nil {
		name, ok := cleanDisplayName(*change.DisplayName)
		if !ok {
			return store.User{}, invalid(spec.FieldError{Field: "displayName", Code: "invalid_format", Detail: "it accepts at most 64 characters"})
		}
		record.DisplayName = &name
	}
	admin, roles := current.Admin, current.Roles
	if change.Admin != nil {
		admin, record.Admin = *change.Admin, change.Admin
	}
	if change.Roles != nil {
		checked, wrong := checkRoles(admin, change.Roles)
		if len(wrong) > 0 {
			return store.User{}, invalid(wrong...)
		}
		roles, record.Roles = checked, checked
	}
	newRole := admin != current.Admin || !admin && !maps.Equal(roles, current.Roles)
	newState := record.Disabled != nil && *record.Disabled != current.Disabled
	if principal := PrincipalFrom(ctx); principal != nil && principal.UserID == id && (newRole || newState) {
		return store.User{}, spec.Conflict("user.self_change", "another administrator has to change your role or disable you")
	}

	updated, err := s.store.UpdateUser(ctx, id, record)
	if errors.Is(err, store.ErrLastAdmin) {
		return store.User{}, spec.Conflict("user.last_admin", "the panel needs an administrator that can log in")
	}
	if errors.Is(err, store.ErrNoServer) {
		return store.User{}, NoServer()
	}
	if err != nil {
		return store.User{}, notFound(err)
	}
	if newRole || (newState && updated.Disabled) {
		if _, err := s.store.DeleteUserSessions(ctx, id); err != nil {
			return store.User{}, err
		}
	}
	s.event(slog.LevelInfo, "user.updated", "user", updated.Username, "admin", updated.Admin, "roles", updated.Roles, "disabled", updated.Disabled, "by", actor(ctx))
	return updated, nil
}

// SetUserPassword gives a user a new password and ends its sessions.
func (s *Service) SetUserPassword(ctx context.Context, id int64, password string) error {
	user, err := s.User(ctx, id)
	if err != nil {
		return err
	}
	if reason := CheckPassword(password, user.Username); reason != "" {
		return invalid(passwordProblem("password", reason))
	}
	if err := s.replacePassword(ctx, user, password); err != nil {
		return err
	}
	s.event(slog.LevelInfo, "user.password_reset", "user", user.Username, "by", actor(ctx))
	return nil
}

func (s *Service) replacePassword(ctx context.Context, user store.User, password string) error {
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	if err := s.store.SetPassword(ctx, user.ID, hash); err != nil {
		return notFound(err)
	}
	_, err = s.store.DeleteUserSessions(ctx, user.ID)
	return err
}

// DeleteUser deletes a user and its sessions. Nobody deletes itself, and the
// panel always keeps an administrator that can log in.
func (s *Service) DeleteUser(ctx context.Context, id int64) error {
	user, err := s.User(ctx, id)
	if err != nil {
		return err
	}
	if principal := PrincipalFrom(ctx); principal != nil && principal.UserID == id {
		return spec.Conflict("user.self_delete", "another administrator has to delete your user")
	}
	err = s.store.DeleteUser(ctx, id)
	if errors.Is(err, store.ErrLastAdmin) {
		return spec.Conflict("user.last_admin", "the panel needs an administrator that can log in")
	}
	if err != nil {
		return notFound(err)
	}
	s.event(slog.LevelInfo, "user.deleted", "user", user.Username, "by", actor(ctx))
	return nil
}

func actor(ctx context.Context) string {
	if principal := PrincipalFrom(ctx); principal != nil {
		return principal.Username
	}
	return ""
}

// --- The account of the user of the request ---

// Account returns the user of the request.
func (s *Service) Account(ctx context.Context) (store.User, error) {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return store.User{}, spec.Unauthorized("auth.required", "log in to use the panel")
	}
	return s.User(ctx, principal.UserID)
}

// UpdateAccount changes the name and the preferences of the user of the
// request.
func (s *Service) UpdateAccount(ctx context.Context, change ProfileChange) (store.User, error) {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return store.User{}, spec.Unauthorized("auth.required", "log in to use the panel")
	}
	var problems []spec.FieldError
	record := store.UserChange{Locale: change.Locale, Theme: change.Theme}
	if change.DisplayName != nil {
		name, ok := cleanDisplayName(*change.DisplayName)
		if !ok {
			problems = append(problems, spec.FieldError{Field: "displayName", Code: "invalid_format", Detail: "it accepts at most 64 characters"})
		}
		record.DisplayName = &name
	}
	if change.Locale != nil && !slices.Contains(locales, *change.Locale) {
		problems = append(problems, spec.FieldError{Field: "locale", Code: "not_allowed", Detail: "the panel does not have this language"})
	}
	if change.Theme != nil && !slices.Contains(themes, *change.Theme) {
		problems = append(problems, spec.FieldError{Field: "theme", Code: "not_allowed", Detail: "the panel does not have this theme"})
	}
	if len(problems) > 0 {
		return store.User{}, invalid(problems...)
	}
	user, err := s.store.UpdateUser(ctx, principal.UserID, record)
	return user, notFound(err)
}

// ChangePassword replaces the password of the user of the request, who has
// to prove that it knows the current one. Every session of the user ends,
// and a new one starts for this browser.
func (s *Service) ChangePassword(ctx context.Context, current, next string, client Client) (*Login, error) {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return nil, spec.Unauthorized("auth.required", "log in to use the panel")
	}
	user, err := s.User(ctx, principal.UserID)
	if err != nil {
		return nil, err
	}

	// Guessing the current password here is as slow as guessing it at the
	// login.
	pair := user.Username + "|" + client.network()
	done, err := s.turn(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	if wait := s.logins.wait(pair); wait > 0 {
		return nil, spec.TooManyRequests("auth.throttled", "too many attempts: wait before trying again", wait)
	}
	matches := false
	if len(current) <= 4*MaxPasswordLength {
		if matches, _, err = s.hasher.Verify(ctx, current, user.PasswordHash); err != nil {
			return nil, err
		}
	}
	if !matches {
		s.logins.fail(pair)
		s.event(slog.LevelWarn, "password.change_failed", "user", user.Username, "remote", client.Remote)
		return nil, invalid(spec.FieldError{Field: "currentPassword", Code: "wrong", Detail: "it is not your current password"})
	}
	s.logins.succeed(pair)

	if reason := CheckPassword(next, user.Username); reason != "" {
		return nil, invalid(passwordProblem("newPassword", reason))
	}
	if next == current {
		return nil, invalid(spec.FieldError{Field: "newPassword", Code: "unchanged", Detail: "it is your current password"})
	}
	hash, err := s.hasher.Hash(ctx, next)
	if err != nil {
		return nil, err
	}
	// Somebody else can give the user another password while this one is
	// checked. Then this change is of somebody with the old one.
	err = s.store.ReplacePassword(ctx, user.ID, user.PasswordHash, hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, invalid(spec.FieldError{Field: "currentPassword", Code: "wrong", Detail: "it is not your current password"})
	}
	if err != nil {
		return nil, err
	}
	user.PasswordHash = hash
	if _, err := s.store.DeleteUserSessions(ctx, user.ID); err != nil {
		return nil, err
	}
	s.event(slog.LevelInfo, "password.changed", "user", user.Username, "remote", client.Remote)
	return s.openSession(ctx, user, client)
}

// RecoverAccess gives a user a new random password, ends its sessions and
// enables it again. It is for the command that somebody with access to the
// server runs when nobody can log in.
func (s *Service) RecoverAccess(ctx context.Context, username string) (password string, err error) {
	user, err := s.store.UserByUsername(ctx, normalizeUsername(username))
	if err != nil {
		return "", err
	}
	password = newPassword()
	if err := s.replacePassword(ctx, user, password); err != nil {
		return "", err
	}
	if user.Disabled {
		enabled := false
		if _, err := s.store.UpdateUser(ctx, user.ID, store.UserChange{Disabled: &enabled}); err != nil {
			return "", err
		}
	}
	s.event(slog.LevelWarn, "user.access_recovered", "user", user.Username)
	return password, nil
}
