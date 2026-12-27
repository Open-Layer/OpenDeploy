package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// newSessionToken returns a new random token of 256 bits and its hash. The
// browser keeps the token, and the database only the hash.
func newSessionToken() (token string, hash []byte) {
	var random [32]byte
	_, _ = rand.Read(random[:])
	token = base64.RawURLEncoding.EncodeToString(random[:])
	return token, hashToken(token)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// newPassword returns a random password of 24 characters, for the command
// that recovers the access of a user.
func newPassword() string {
	var random [18]byte
	_, _ = rand.Read(random[:])
	return base64.RawURLEncoding.EncodeToString(random[:])
}
