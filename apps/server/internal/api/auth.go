package api

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// User is a user of the panel. The API never returns a password or its hash.
type User struct {
	ID          int64        `json:"id"`
	Email       string       `json:"email" doc:"The address to log in with. It is unique, in lower case. A user of before v1.0.0 has a name here until somebody writes its address."`
	DisplayName string       `json:"displayName" doc:"The name that the interface shows. It can be empty."`
	Admin       bool         `json:"admin" doc:"Whether it can do everything, on every server."`
	Roles       []ServerRole `json:"roles" doc:"The role on each server of who is not an administrator. A server that is not here does not exist for the user."`
	Disabled    bool         `json:"disabled" doc:"A disabled user cannot log in."`
	// Whoever manages the users wants to know who only has a password.
	SecondFactor bool       `json:"secondFactor" doc:"Whether its login needs a code too."`
	Tokens       int        `json:"tokens" doc:"How many tokens of the API it has."`
	CreatedAt    time.Time  `json:"createdAt"`
	LastLoginAt  *time.Time `json:"lastLoginAt" doc:"Null when the user never logged in."`
}

// ServerRole is what a user can do on a server.
type ServerRole struct {
	Server int64  `json:"server"`
	Role   string `json:"role" enum:"operator,viewer"`
}

func rolesOf(roles map[int64]string) []ServerRole {
	out := []ServerRole{}
	for _, server := range slices.Sorted(maps.Keys(roles)) {
		out = append(out, ServerRole{Server: server, Role: roles[server]})
	}
	return out
}

func userOf(u store.User) User {
	return User{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Admin:       u.Admin,
		Roles:       rolesOf(u.Roles),
		Disabled:    u.Disabled,
		CreatedAt:   u.CreatedAt,
		LastLoginAt: u.LastLoginAt,

		SecondFactor: u.SecondFactor, Tokens: u.Tokens,
	}
}

// Session says who the browser is logged in as, and what that user can do.
type Session struct {
	User        User     `json:"user"`
	Permissions []string `json:"permissions" doc:"What the user can do in the panel, or on some server: servers.list says what it can do on each one. The interface uses it to hide what the user cannot use, and the server checks every request anyway."`
	Locale      string   `json:"locale" enum:",en,es" doc:"The language that the user chose. Empty means the one of the browser."`
	Theme       string   `json:"theme" enum:"light,dark,system"`
}

// sessionOf describes the user of a request. A token can do less than its user.
func sessionOf(ctx context.Context, u store.User) Session {
	principal := auth.PrincipalOf(u)
	if current := auth.PrincipalFrom(ctx); current != nil && current.Token != "" {
		principal = current
	}
	permissions := []string{}
	for _, permission := range principal.Permissions() {
		permissions = append(permissions, string(permission))
	}
	return Session{User: userOf(u), Permissions: permissions, Locale: u.Locale, Theme: u.Theme}
}

// NewSession is a session that just started.
type NewSession struct {
	Session Session `json:"session"`
	Key     string  `json:"key" doc:"The second half of the session, next to the cookie. Each request sends it in the header OpenDeploy-Session-Key."`
}

func newSessionOf(ctx context.Context, login *auth.Login) NewSession {
	return NewSession{Session: sessionOf(ctx, login.User), Key: login.Key}
}

// Status says what the panel needs before anybody can log in.
type Status struct {
	SetupRequired bool `json:"setupRequired" doc:"True while the panel has no users. Whoever opens it then creates the first administrator."`
	SetupClosed   bool `json:"setupClosed" doc:"True when nobody created the first administrator in the first hour. Starting the panel again opens it for another hour."`
}

// SetupRequest creates the first administrator.
type SetupRequest struct {
	Email       string `json:"email" maxLength:"254" example:"ana@example.com"`
	DisplayName string `json:"displayName,omitempty" maxLength:"64"`
	Password    string `json:"password" maxLength:"512" format:"password" doc:"12 to 128 characters."`
}

// LoginRequest starts a session.
type LoginRequest struct {
	Email    string `json:"email" maxLength:"254" example:"ana@example.com"`
	Password string `json:"password" maxLength:"512" format:"password"`
	Code     string `json:"code,omitempty" maxLength:"64" example:"123456" doc:"For a user with a second factor: the code of the application, or one to recover the access."`
}

// AccountUpdate changes the name and the preferences of the user of the
// session. A field that is left out stays as it is.
type AccountUpdate struct {
	DisplayName *string `json:"displayName,omitempty" maxLength:"64"`
	Locale      *string `json:"locale,omitempty" enum:",en,es" doc:"Empty follows the language of the browser."`
	Theme       *string `json:"theme,omitempty" enum:"light,dark,system"`
}

// EmailChange replaces the email of the user of the session.
type EmailChange struct {
	Email           string `json:"email" maxLength:"254" example:"ana@example.com" doc:"The address to log in with from now on."`
	CurrentPassword string `json:"currentPassword" maxLength:"512" format:"password"`
}

// PasswordChange replaces the password of the user of the session.
type PasswordChange struct {
	CurrentPassword string `json:"currentPassword" maxLength:"512" format:"password"`
	NewPassword     string `json:"newPassword" maxLength:"512" format:"password" doc:"12 to 128 characters."`
}

// setCookie adds a cookie to the answer of an operation.
func setCookie(ctx context.Context, cookie *http.Cookie) {
	spec.ResponseHeader(ctx).Add("Set-Cookie", cookie.String())
}

func registerAuth(reg *spec.Registry, deps Dependencies) {
	spec.Handle(reg, spec.Operation{
		ID:          "meta.status",
		Method:      http.MethodGet,
		Path:        "/status",
		Tag:         tagMeta,
		Summary:     "Says whether the panel still needs its first administrator.",
		Description: "The interface asks it before showing the login.",
		Permission:  spec.Public,
	}, func(ctx context.Context, _ *struct{}) (Status, error) {
		required, err := deps.Auth.SetupRequired(ctx)
		return Status{SetupRequired: required, SetupClosed: required && deps.Auth.SetupClosed()}, err
	})

	spec.Handle(reg, spec.Operation{
		ID:      "setup.create",
		Method:  http.MethodPost,
		Path:    "/setup",
		Tag:     tagAccess,
		Summary: "Creates the first administrator.",
		Description: "It only works while the panel has no users, and during the first hour after it starts. " +
			"The answer starts the session of the new administrator, as a login does.",
		Permission: spec.Public,
		Status:     http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body SetupRequest }) (NewSession, error) {
		login, err := deps.Auth.Setup(ctx, in.Body.Email, in.Body.DisplayName, in.Body.Password, auth.ClientOf(spec.Request(ctx)))
		if err != nil {
			return NewSession{}, err
		}
		setCookie(ctx, deps.Auth.Cookie(login))
		return newSessionOf(ctx, login), nil
	})

	spec.Handle(reg, spec.Operation{
		ID:      "auth.login",
		Method:  http.MethodPost,
		Path:    "/auth/login",
		Tag:     tagAccess,
		Summary: "Starts a session with an email and a password.",
		Description: "The answer sets the cookie of the session, and has its key. A wrong email, a wrong password and a disabled user get the same answer. " +
			"When the password is correct and the user has a second factor, a login without a code answers `auth.code_required`: send all of it again with the code. " +
			"After several failures the panel answers 429 and says in `Retry-After` how many seconds to wait.",
		Permission: spec.Public,
	}, func(ctx context.Context, in *struct{ Body LoginRequest }) (NewSession, error) {
		login, err := deps.Auth.Login(ctx, in.Body.Email, in.Body.Password, in.Body.Code, auth.ClientOf(spec.Request(ctx)))
		if err != nil {
			return NewSession{}, err
		}
		setCookie(ctx, deps.Auth.Cookie(login))
		return newSessionOf(ctx, login), nil
	})

	spec.Handle(reg, spec.Operation{
		ID:          "auth.logout",
		Method:      http.MethodPost,
		Path:        "/auth/logout",
		Tag:         tagAccess,
		Summary:     "Ends the session.",
		Permission:  spec.Authenticated,
		SessionOnly: true,
	}, func(ctx context.Context, _ *struct{}) (spec.None, error) {
		if err := deps.Auth.Logout(ctx); err != nil {
			return spec.None{}, err
		}
		setCookie(ctx, deps.Auth.ExpiredCookie())
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID:         "auth.session",
		Method:     http.MethodGet,
		Path:       "/auth/session",
		Tag:        tagAccess,
		Summary:    "Returns the user of the session and what it can do.",
		Permission: spec.Authenticated,
	}, func(ctx context.Context, _ *struct{}) (Session, error) {
		user, err := deps.Auth.Account(ctx)
		if err != nil {
			return Session{}, err
		}
		return sessionOf(ctx, user), nil
	})

	spec.Handle(reg, spec.Operation{
		ID:          "account.update",
		Method:      http.MethodPatch,
		Path:        "/account",
		Tag:         tagAccess,
		Summary:     "Changes the name and the preferences of the user of the session.",
		Permission:  spec.Authenticated,
		SessionOnly: true,
	}, func(ctx context.Context, in *struct{ Body AccountUpdate }) (Session, error) {
		user, err := deps.Auth.UpdateAccount(ctx, auth.ProfileChange{
			DisplayName: in.Body.DisplayName,
			Locale:      in.Body.Locale,
			Theme:       in.Body.Theme,
		})
		if err != nil {
			return Session{}, err
		}
		return sessionOf(ctx, user), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "account.changeEmail", Method: http.MethodPut, Path: "/account/email", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary:     "Changes the email of the user of the session.",
		Description: "It needs the current password, because the next login is with the new address. The panel does not write to it to know whether it exists.",
	}, func(ctx context.Context, in *struct{ Body EmailChange }) (User, error) {
		user, err := deps.Auth.ChangeEmail(ctx, in.Body.CurrentPassword, in.Body.Email, auth.ClientOf(spec.Request(ctx)))
		return userOf(user), err
	})

	spec.Handle(reg, spec.Operation{
		ID:      "account.changePassword",
		Method:  http.MethodPost,
		Path:    "/account/password",
		Tag:     tagAccess,
		Summary: "Changes the password of the user of the session.",
		Description: "It needs the current password. Every session of the user ends, also the ones of other browsers, " +
			"and the answer starts a new session for this one, as a login does.",
		Permission:  spec.Authenticated,
		SessionOnly: true,
	}, func(ctx context.Context, in *struct{ Body PasswordChange }) (NewSession, error) {
		login, err := deps.Auth.ChangePassword(ctx, in.Body.CurrentPassword, in.Body.NewPassword, auth.ClientOf(spec.Request(ctx)))
		if err != nil {
			return NewSession{}, err
		}
		setCookie(ctx, deps.Auth.Cookie(login))
		return newSessionOf(ctx, login), nil
	})
}
