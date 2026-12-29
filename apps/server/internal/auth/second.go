package auth

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// pairingLife is how long the panel waits for the first code of an application.
const pairingLife = 15 * time.Minute

// pairing is a second factor that its user did not finish to turn on.
type pairing struct {
	secret string
	at     time.Time
}

// Pairing is what an application of codes needs.
type Pairing struct {
	// Secret is for whoever cannot read the QR code, and Address is what the QR
	// code has.
	Secret  string
	Address string
}

func secondPurpose(user int64) string { return "second factor:" + strconv.FormatInt(user, 10) }

// proven checks the password of the user of a request, for what a session alone
// cannot do. Guessing it here is as slow as guessing it at the login. The caller
// calls done when it ends.
func (s *Service) proven(ctx context.Context, password, field string, client Client) (user store.User, done func(), err error) {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return store.User{}, nil, spec.Unauthorized("auth.required", "log in to use the panel")
	}
	if user, err = s.User(ctx, principal.UserID); err != nil {
		return store.User{}, nil, err
	}
	pair := user.Email + "|" + client.network()
	release, err := s.turn(ctx)
	if err != nil {
		return store.User{}, nil, err
	}
	defer func() {
		if err != nil {
			release()
		}
	}()
	// Whoever has a session of somebody else could use many addresses. Only the
	// ones with a session count here, so nobody else can keep the user waiting.
	account := strconv.FormatInt(user.ID, 10)
	if wait := max(s.logins.wait(pair), s.proofs.wait(account)); wait > 0 {
		return store.User{}, nil, spec.TooManyRequests("auth.throttled", "too many attempts: wait before trying again", wait)
	}
	matches := false
	if len(password) <= 4*MaxPasswordLength {
		if matches, _, err = s.hasher.Verify(ctx, password, user.PasswordHash); err != nil {
			return store.User{}, nil, err
		}
	}
	if !matches {
		s.logins.fail(pair)
		s.proofs.fail(account)
		s.event(slog.LevelWarn, "password.check_failed", "user", user.Email, "remote", client.Remote)
		return store.User{}, nil, invalid(spec.FieldError{Field: field, Code: "wrong", Detail: "it is not your current password"})
	}
	s.logins.succeed(pair)
	s.proofs.succeed(account)
	return user, release, nil
}

// checkCode uses a code of the second factor of a user: one of the application,
// or one to recover the access. Whoever calls it already knows that the password
// is correct.
func (s *Service) checkCode(ctx context.Context, user store.User, code string, client Client) error {
	key := strconv.FormatInt(user.ID, 10)
	// Six digits are few, so every address counts together.
	if wait := s.codes.wait(key); wait > 0 {
		s.event(slog.LevelWarn, "login.throttled", "user", user.Email, "remote", client.Remote)
		return spec.TooManyRequests("auth.throttled", "too many attempts: wait before trying again", wait)
	}
	wrong := func(reason string) error {
		s.codes.fail(key)
		s.event(slog.LevelWarn, "second_factor.failure", "user", user.Email, "reason", reason, "remote", client.Remote)
		return spec.Unauthorized("auth.code_wrong", "the code is wrong, or somebody already used it")
	}
	second, err := s.store.SecondFactor(ctx, user.ID)
	if errors.Is(err, store.ErrNotFound) {
		// Somebody turned it off in the meantime.
		return nil
	}
	if err != nil {
		return err
	}
	code = cleanCode(code)
	if len(code) != codeDigits {
		if err := s.store.UseRecoveryCode(ctx, user.ID, hashToken(code)); errors.Is(err, store.ErrNotFound) {
			return wrong("recovery code")
		} else if err != nil {
			return err
		}
		s.codes.succeed(key)
		s.event(slog.LevelWarn, "second_factor.recovery_code_used", "user", user.Email, "left", second.Codes-1, "remote", client.Remote)
		audit.From(ctx).Note("recovery_code", true)
		return nil
	}
	secret, err := s.box.Open(second.Secret, secondPurpose(user.ID))
	if err != nil {
		s.log.Error("the second factor of a user cannot be read with the key of the panel", "user", user.Email)
		return spec.Conflict("auth.code_lost", "the panel cannot read the second factor anymore: use a code to recover the access")
	}
	step, matches := matchingStep(secret, code, s.now())
	if !matches {
		return wrong("code")
	}
	if err := s.store.UseStep(ctx, user.ID, step); errors.Is(err, store.ErrNotFound) {
		return wrong("used code")
	} else if err != nil {
		return err
	}
	s.codes.succeed(key)
	return nil
}

// StartSecondFactor creates a secret for the application of codes of the user of
// the request. It does nothing until ConfirmSecondFactor. host is the name that
// the person opened the panel with.
func (s *Service) StartSecondFactor(ctx context.Context, password, host string, client Client) (Pairing, error) {
	user, done, err := s.proven(ctx, password, "password", client)
	if err != nil {
		return Pairing{}, err
	}
	done()
	if user.SecondFactor {
		return Pairing{}, spec.Conflict("second_factor.on", "the second factor is already on")
	}
	secret := newTOTPSecret()
	s.pairingsMu.Lock()
	defer s.pairingsMu.Unlock()
	for id, waiting := range s.pairings {
		if s.now().Sub(waiting.at) > pairingLife {
			delete(s.pairings, id)
		}
	}
	s.pairings[user.ID] = pairing{secret: secret, at: s.now()}
	return Pairing{Secret: secret, Address: totpAddress(user.Email, host, secret)}, nil
}

// ConfirmSecondFactor turns on the second factor with the first code of the
// application, and returns the codes to recover the access. The other sessions of
// the user end: they did not need a code.
func (s *Service) ConfirmSecondFactor(ctx context.Context, code string, client Client) ([]string, error) {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return nil, spec.Unauthorized("auth.required", "log in to use the panel")
	}
	user, err := s.User(ctx, principal.UserID)
	if err != nil {
		return nil, err
	}
	s.pairingsMu.Lock()
	waiting, found := s.pairings[user.ID]
	s.pairingsMu.Unlock()
	if !found || s.now().Sub(waiting.at) > pairingLife {
		return nil, spec.Conflict("second_factor.expired", "start again: the panel does not have this code anymore")
	}
	step, matches := matchingStep(waiting.secret, cleanCode(code), s.now())
	if !matches {
		return nil, invalid(spec.FieldError{Field: "code", Code: "wrong", Detail: "it is not the code of now"})
	}
	closed, err := s.box.Close(waiting.secret, secondPurpose(user.ID))
	if err != nil {
		return nil, err
	}
	codes, hashes := newRecoveryCodes()
	err = s.store.SetSecondFactor(ctx, user.ID, user.PasswordHash, store.SecondFactor{Secret: closed, LastStep: step}, hashes)
	if errors.Is(err, store.ErrNotFound) {
		return nil, spec.Conflict("second_factor.on", "the second factor is already on, or your user changed")
	}
	if err != nil {
		return nil, err
	}
	s.pairingsMu.Lock()
	delete(s.pairings, user.ID)
	s.pairingsMu.Unlock()
	if err := s.store.DeleteOtherSessions(ctx, user.ID, principal.session); err != nil {
		return nil, err
	}
	s.event(slog.LevelInfo, "second_factor.on", "user", user.Email, "remote", client.Remote)
	return codes, nil
}

func newRecoveryCodes() (codes []string, hashes [][]byte) {
	for range recoveryCodes {
		code, hash := newRecoveryCode()
		codes, hashes = append(codes, code), append(hashes, hash)
	}
	return codes, hashes
}

// withCode checks the password and a code of the user of the request.
func (s *Service) withCode(ctx context.Context, password, code string, client Client) (store.User, error) {
	user, done, err := s.proven(ctx, password, "password", client)
	if err != nil {
		return store.User{}, err
	}
	defer done()
	if !user.SecondFactor {
		return store.User{}, spec.Conflict("second_factor.off", "the second factor is not on")
	}
	err = s.checkCode(ctx, user, code, client)
	// The session is good, so the answer is about the field.
	var refused *spec.Error
	if errors.As(err, &refused) && refused.Code == "auth.code_wrong" {
		err = invalid(spec.FieldError{Field: "code", Code: "wrong", Detail: refused.Detail})
	}
	return user, err
}

// StopSecondFactor turns off the second factor of the user of the request.
func (s *Service) StopSecondFactor(ctx context.Context, password, code string, client Client) error {
	user, err := s.withCode(ctx, password, code, client)
	if err != nil {
		return err
	}
	if _, err := s.store.DeleteSecondFactor(ctx, user.ID); err != nil {
		return err
	}
	s.event(slog.LevelWarn, "second_factor.off", "user", user.Email, "remote", client.Remote)
	return nil
}

// RenewRecoveryCodes gives the user of the request other codes to recover the
// access. The ones of before stop working.
func (s *Service) RenewRecoveryCodes(ctx context.Context, password, code string, client Client) ([]string, error) {
	user, err := s.withCode(ctx, password, code, client)
	if err != nil {
		return nil, err
	}
	codes, hashes := newRecoveryCodes()
	if err := s.store.SetRecoveryCodes(ctx, user.ID, hashes); err != nil {
		return nil, err
	}
	s.event(slog.LevelInfo, "second_factor.new_codes", "user", user.Email, "remote", client.Remote)
	return codes, nil
}

// RecoveryCodes returns how many codes to recover the access a user still has.
func (s *Service) RecoveryCodes(ctx context.Context, user int64) (int, error) {
	second, err := s.store.SecondFactor(ctx, user)
	if errors.Is(err, store.ErrNotFound) {
		return 0, nil
	}
	return second.Codes, err
}

// ResetSecondFactor turns off the second factor of somebody else, who lost the
// phone and the codes.
func (s *Service) ResetSecondFactor(ctx context.Context, id int64) error {
	user, err := s.User(ctx, id)
	if err != nil {
		return err
	}
	audit.From(ctx).Note("user", user.Email)
	if principal := PrincipalFrom(ctx); principal != nil && principal.UserID == id {
		return spec.Conflict("user.self_change", "turn off your own second factor in your settings")
	}
	had, err := s.store.DeleteSecondFactor(ctx, id)
	if err != nil {
		return err
	}
	if !had {
		return spec.Conflict("second_factor.off", "the user has no second factor")
	}
	s.event(slog.LevelWarn, "second_factor.reset", "user", user.Email, "by", actor(ctx))
	return nil
}
