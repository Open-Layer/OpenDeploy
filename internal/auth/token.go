package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"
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

// setupAlphabet has 32 characters that cannot be confused with each other
// when somebody copies them by hand: no 0 and O, no 1 and I.
const setupAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// newSetupToken returns a token of 100 bits as four groups of five
// characters, such as "K7QWX-2MNPA-9RTBC-HJ4LE".
func newSetupToken() string {
	var random [20]byte
	_, _ = rand.Read(random[:])
	var b strings.Builder
	for i, value := range random {
		if i > 0 && i%5 == 0 {
			b.WriteByte('-')
		}
		// 256 is a multiple of 32, so every character is as likely.
		b.WriteByte(setupAlphabet[int(value)%len(setupAlphabet)])
	}
	return b.String()
}

// normalizeSetupToken removes what a person adds or changes when copying a
// setup token: spaces, dashes and lower case.
func normalizeSetupToken(token string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\t", "", "\n", "", "\r", "").Replace(token))
}

// sameSetupToken compares two setup tokens without telling, through the time
// that it takes, how much of them is equal.
func sameSetupToken(given, expected string) bool {
	a, b := normalizeSetupToken(given), normalizeSetupToken(expected)
	return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// newPassword returns a random password of 24 characters, for the command
// that recovers the access of a user.
func newPassword() string {
	var random [18]byte
	_, _ = rand.Read(random[:])
	return base64.RawURLEncoding.EncodeToString(random[:])
}
