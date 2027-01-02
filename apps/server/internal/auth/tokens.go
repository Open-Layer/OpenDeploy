package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// tokenPrefix starts every token of the API, so whoever finds one, as the
	// tools that look for secrets in code, knows what it is.
	tokenPrefix = "odp_"
	tokenStart  = len(tokenPrefix) + 6
	// ScopeAll is the one of a token that can do what its user can.
	ScopeAll = "all"
	// ScopeSandboxes is the one of a token that only uses sandboxes.
	ScopeSandboxes = "sandboxes"
	// maxTokens is how many tokens a user can have.
	maxTokens = 50
	// maxTokenDays is the longest life of a token that ends.
	maxTokenDays = 3650
)

// NewToken is what creating a token needs.
type NewToken struct {
	Name string
	// Scope is a role of a server, which limits what the token can do,
	// ScopeSandboxes or ScopeAll.
	Scope string
	// Server is the only one that it reaches, or zero.
	Server int64
	// Restart lets a token with the scope of an operator restart a whole server.
	// Only an administrator can give it.
	Restart bool
	// Days is how long it lives, or zero for one that does not end.
	Days int
}

// Tokens lists the tokens of a user.
func (s *Service) Tokens(ctx context.Context, user int64) ([]store.AccessToken, error) {
	return s.store.Tokens(ctx, user)
}

// CreateToken creates a token of the user of the request. The text is only in
// this answer.
func (s *Service) CreateToken(ctx context.Context, in NewToken) (text string, token store.AccessToken, err error) {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return "", token, spec.Unauthorized("auth.required", "log in to use the panel")
	}
	name, ok := cleanDisplayName(in.Name)
	var problems []spec.FieldError
	switch {
	case name == "" && ok:
		problems = append(problems, spec.FieldError{Field: "name", Code: "required", Detail: "it needs a name"})
	case !ok:
		problems = append(problems, spec.FieldError{Field: "name", Code: "invalid_format", Detail: "it accepts at most 64 characters"})
	}
	if in.Scope != ScopeAll && in.Scope != ScopeSandboxes && in.Scope != string(rbac.Operator) && in.Scope != string(rbac.Viewer) {
		problems = append(problems, spec.FieldError{Field: "scope", Code: "not_allowed", Detail: "it is not what a token can do"})
	}
	if in.Restart && (!principal.Admin || in.Scope != string(rbac.Operator)) {
		problems = append(problems, spec.FieldError{Field: "restart", Code: "not_allowed", Detail: "only an administrator gives it, to a token that operates"})
	}
	if in.Days < 0 || in.Days > maxTokenDays {
		problems = append(problems, spec.FieldError{Field: "days", Code: "out_of_range", Detail: "it is from 1 to 3650 days, or zero for one that does not end"})
	}
	if len(problems) > 0 {
		return "", token, invalid(problems...)
	}
	audit.From(ctx).Note("token", name, "scope", in.Scope, "days", in.Days)
	if in.Restart {
		audit.From(ctx).Note("restart", true)
	}
	if in.Server != 0 && !principal.Sees(in.Server) {
		return "", token, NoServer()
	}
	if count, err := s.store.CountTokens(ctx, principal.UserID); err != nil {
		return "", token, err
	} else if count >= maxTokens {
		return "", token, spec.Conflict("token.too_many", "delete some of your tokens first")
	}

	var random [32]byte
	_, _ = rand.Read(random[:])
	text = tokenPrefix + base64.RawURLEncoding.EncodeToString(random[:])
	record := store.AccessToken{UserID: principal.UserID, Name: name, Hash: hashToken(text), Start: text[:tokenStart], Scope: in.Scope, Server: in.Server, Restart: in.Restart}
	if in.Days > 0 {
		record.ExpiresAt = s.now().Add(time.Duration(in.Days) * 24 * time.Hour)
	}
	token, err = s.store.AddToken(ctx, record, principal.session)
	switch {
	case errors.Is(err, store.ErrTokenName):
		return "", token, spec.Conflict("token.name_taken", "another of your tokens has this name")
	case errors.Is(err, store.ErrNoServer):
		return "", token, NoServer()
	case errors.Is(err, store.ErrNotFound):
		// The session ended meanwhile, as with a new password.
		return "", token, spec.Unauthorized("auth.required", "log in to use the panel")
	case err != nil:
		return "", token, err
	}
	s.event(slog.LevelInfo, "token.created", "user", principal.Email, "token", token.Name, "scope", token.Scope, "token_server", token.Server, "restart", token.Restart, "ends", in.Days > 0)
	return text, token, nil
}

// DeleteToken deletes a token of a user.
func (s *Service) DeleteToken(ctx context.Context, user, id int64) error {
	token, err := s.store.Token(ctx, id)
	if err == nil && token.UserID != user {
		err = store.ErrNotFound
	}
	if err == nil {
		audit.From(ctx).Note("user", token.Email, "token", token.Name)
		err = s.store.DeleteToken(ctx, id)
	}
	if errors.Is(err, store.ErrNotFound) {
		return spec.NotFound("token.not_found", "there is no such token")
	}
	if err != nil {
		return err
	}
	s.event(slog.LevelInfo, "token.deleted", "user", token.Email, "token", token.Name, "by", actor(ctx))
	return nil
}

var errNoToken = errors.New("auth: the token of the request is not valid")

// tokenOf returns the token that a request sends. sent says that it tries to
// enter with one, also when it is not valid.
func tokenOf(r *http.Request) (text string, sent bool) {
	header := r.Header.Get("Authorization")
	if header == "" {
		return "", false
	}
	scheme, text, _ := strings.Cut(header, " ")
	if !strings.EqualFold(scheme, "Bearer") {
		// As the password that a proxy in front of the panel asks for.
		return "", false
	}
	return strings.TrimSpace(text), true
}

// valid says whether a token can still enter.
func (s *Service) valid(token store.AccessToken, user store.User) bool {
	return !user.Disabled && (token.ExpiresAt.IsZero() || s.now().Before(token.ExpiresAt))
}

// authenticateToken finds the user of a request by its token.
func (s *Service) authenticateToken(ctx context.Context, text, remote string) (*Principal, error) {
	if !strings.HasPrefix(text, tokenPrefix) {
		return nil, errNoToken
	}
	hash := hashToken(text)
	token, user, err := s.store.TokenWithUser(ctx, hash)
	if errors.Is(err, store.ErrNotFound) || err == nil && !s.valid(token, user) {
		return nil, errNoToken
	}
	if err != nil {
		return nil, err
	}
	if now := s.now(); now.Sub(token.LastUsedAt) >= touchInterval || token.LastRemote != remote {
		if err := s.store.TouchToken(ctx, token.ID, now, remote); err != nil {
			return nil, err
		}
	}
	return principalOfToken(token, user, 0), nil
}

// principalOfToken is the user of a token, with what the token lets it do.
func principalOfToken(token store.AccessToken, user store.User, server int64) *Principal {
	p := principalOf(user, server, nil)
	p.Token, p.token = token.Name, token.Hash
	p.only, p.restarts = token.Server, token.Restart
	switch token.Scope {
	case ScopeAll:
	case ScopeSandboxes:
		p.just = rbac.SandboxesUse
	default:
		p.limit = rbac.Role(token.Scope)
	}
	return p
}
