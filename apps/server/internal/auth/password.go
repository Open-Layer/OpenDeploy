// Package auth is the native authentication of the panel: passwords,
// sessions, the first administrator and the users.
//
// See docs/adr/0006-security-model.md.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// The limits of a password. It has no rules about which characters to use:
// its length is what makes it hard to guess.
const (
	MinPasswordLength = 12
	MaxPasswordLength = 128
)

// The cost of a hash: the second option that RFC 9106 recommends, for
// servers without gigabytes of free memory.
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // in KiB
	argonThreads = 4
	saltLength   = 16
	keyLength    = 32
)

// hashingSlots is how many passwords are hashed at once. Each one uses the
// memory of the cost, so this also limits what a flood of logins can take.
const hashingSlots = 2

// Hasher stores passwords as Argon2id hashes, with their salt and their cost
// next to them, in the format that other tools also use:
//
//	$argon2id$v=19$m=65536,t=3,p=4$salt$key
type Hasher struct {
	time    uint32
	memory  uint32
	threads uint8
	slots   chan struct{}
	dummy   string
}

// NewHasher returns a hasher with the cost of the panel.
func NewHasher() *Hasher {
	return newHasher(argonTime, argonMemory, argonThreads)
}

// NewHasherWithCost returns a hasher with another cost: the passes, the
// memory in KiB and the threads. It exists for the tests, which would take
// minutes with the cost of the panel. The panel itself uses NewHasher. A
// hash says which cost made it, and a login replaces the ones that were made
// with another cost.
func NewHasherWithCost(time, memory uint32, threads uint8) *Hasher {
	return newHasher(time, memory, threads)
}

func newHasher(time, memory uint32, threads uint8) *Hasher {
	h := &Hasher{time: time, memory: memory, threads: threads, slots: make(chan struct{}, hashingSlots)}
	// The hash of a password that nobody has. Checking a password against it
	// takes as long as checking it against the hash of a real user.
	salt := make([]byte, saltLength)
	h.dummy = h.encode(salt, argon2.IDKey([]byte("no user has this password"), salt, time, memory, threads, keyLength))
	return h
}

func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.slots }

func (h *Hasher) encode(salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, h.memory, h.time, h.threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// Hash returns the hash of a password, with a new random salt.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: create a salt: %w", err)
	}
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()
	return h.encode(salt, argon2.IDKey([]byte(password), salt, h.time, h.memory, h.threads, keyLength)), nil
}

// Verify says whether a password is the one of a hash. It also says whether
// the hash was made with another cost, and should be made again.
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (matches, outdated bool, err error) {
	params, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false, false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, false, err
	}
	defer h.release()
	candidate := argon2.IDKey([]byte(password), salt, params.time, params.memory, params.threads, uint32(len(key)))
	matches = subtle.ConstantTimeCompare(candidate, key) == 1
	outdated = params.time != h.time || params.memory != h.memory || params.threads != h.threads || len(key) != keyLength
	return matches, outdated, nil
}

// Waste spends the time of checking a password without a user to check. A
// login with an email that does not exist then takes as long as one with
// a wrong password, and the time does not say which emails exist.
func (h *Hasher) Waste(ctx context.Context, password string) {
	_, _, _ = h.Verify(ctx, password, h.dummy)
}

type hashParams struct {
	time    uint32
	memory  uint32
	threads uint8
}

func decodeHash(encoded string) (hashParams, []byte, []byte, error) {
	var params hashParams
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return params, nil, nil, errors.New("auth: the hash of the password is not Argon2id")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return params, nil, nil, errors.New("auth: the hash of the password has an unknown version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.memory, &params.time, &params.threads); err != nil {
		return params, nil, nil, errors.New("auth: the hash of the password has no cost")
	}
	// A hash with an absurd cost would hang the panel. They come from its
	// own database, but checking is cheap.
	if params.time == 0 || params.time > 16 || params.memory < 8 || params.memory > 1024*1024 || params.threads == 0 || params.threads > 64 {
		return params, nil, nil, errors.New("auth: the hash of the password has an unreasonable cost")
	}
	b64 := base64.RawStdEncoding
	salt, errSalt := b64.DecodeString(parts[4])
	key, errKey := b64.DecodeString(parts[5])
	if errSalt != nil || errKey != nil || len(salt) < 8 || len(key) < 16 {
		return params, nil, nil, errors.New("auth: the hash of the password is damaged")
	}
	return params, salt, key, nil
}

// The reasons to refuse a password.
const (
	PasswordTooShort       = "too_short"
	PasswordTooLong        = "too_long"
	PasswordIsTheEmail     = "same_as_email"
	PasswordIsOneCharacter = "too_simple"
)

// CheckPassword returns why a password is not acceptable, or an empty text.
func CheckPassword(password, email string) string {
	length := utf8.RuneCountInString(password)
	name, _, _ := strings.Cut(email, "@")
	switch {
	case length < MinPasswordLength:
		return PasswordTooShort
	case length > MaxPasswordLength:
		return PasswordTooLong
	case email != "" && (strings.EqualFold(password, email) || strings.EqualFold(password, name)):
		return PasswordIsTheEmail
	}
	first, _ := utf8.DecodeRuneInString(password)
	if strings.Count(password, string(first)) == length {
		return PasswordIsOneCharacter
	}
	return ""
}
