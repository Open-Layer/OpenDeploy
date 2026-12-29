package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The codes of the second factor are the ones of RFC 6238, with the values that
// every application of codes supports: SHA-1, six digits and 30 seconds. SHA-1
// is broken for signatures, and not for this.
const (
	stepLength   = 30 * time.Second
	codeDigits   = 6
	totpIssuer   = "OpenDeploy"
	totpSecret   = 20
	recoverySize = 10 // bytes, which are 16 letters
	// recoveryCodes is how many codes to recover the access a user has.
	recoveryCodes = 10
)

var base32Text = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() string {
	secret := make([]byte, totpSecret)
	_, _ = rand.Read(secret)
	return base32Text.EncodeToString(secret)
}

func stepOf(at time.Time) int64 { return at.Unix() / int64(stepLength/time.Second) }

// codeAt is the code of a period, or empty when the secret cannot be read.
func codeAt(secret string, step int64) string {
	key, err := base32Text.DecodeString(secret)
	if err != nil {
		return ""
	}
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	number := binary.BigEndian.Uint32(sum[at:at+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", codeDigits, number%1_000_000)
}

// matchingStep returns the period of a code: the one of now, or one next to it,
// because the clock of a phone is not exact.
func matchingStep(secret, code string, now time.Time) (int64, bool) {
	current, match, found := stepOf(now), int64(0), false
	for step := current - 1; step <= current+1; step++ {
		want := codeAt(secret, step)
		if want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			match, found = step, true
		}
	}
	return match, found
}

// totpAddress is what the QR code has. The account says the user and the panel,
// for whoever has several.
func totpAddress(email, host, secret string) string {
	account := email
	if host != "" {
		account += " (" + host + ")"
	}
	values := url.Values{"secret": {secret}, "issuer": {totpIssuer}}
	return "otpauth://totp/" + url.PathEscape(totpIssuer+":"+account) + "?" + values.Encode()
}

// newRecoveryCode returns a code as "k3v7-w2qd-9xfa-pm4t", with 80 bits, and its
// hash.
func newRecoveryCode() (code string, hash []byte) {
	random := make([]byte, recoverySize)
	_, _ = rand.Read(random)
	text := strings.ToLower(base32Text.EncodeToString(random))
	return text[:4] + "-" + text[4:8] + "-" + text[8:12] + "-" + text[12:], hashToken(text)
}

// cleanCode removes what people write or copy around a code.
func cleanCode(code string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\t' || r == '\n' || r == '\r' || r == 0x00a0 {
			return -1
		}
		return r
	}, code))
}
