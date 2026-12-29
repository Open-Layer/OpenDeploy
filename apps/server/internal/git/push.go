package git

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// ErrSignature says that a notice does not come from who has the secret.
var ErrSignature = errors.New("git: the notice does not have the right signature")

// Push is what somebody pushed.
type Push struct {
	Branch string
	Hash   string
}

// Pushed reads what a server sends to a webhook. It returns nothing for a
// notice about something else than a branch, as the one that a server sends to
// try the address.
func Pushed(kind Kind, header http.Header, body []byte, secret string) (Push, error) {
	if secret == "" || !signed(kind, header, body, secret) {
		return Push{}, ErrSignature
	}
	event := header.Get("X-GitHub-Event")
	switch kind {
	case GitLab:
		event = strings.ToLower(strings.TrimSuffix(header.Get("X-Gitlab-Event"), " Hook"))
	case Gitea:
		event = header.Get("X-Gitea-Event")
	}
	if event != "push" {
		return Push{}, nil
	}
	var push struct {
		Ref   string `json:"ref"`
		After string `json:"after"`
	}
	if err := json.Unmarshal(body, &push); err != nil {
		// It has the signature, and it is not what the server says that it
		// sends. GitHub can send a form, if somebody chose that.
		return Push{}, ErrStrange
	}
	name, isBranch := strings.CutPrefix(push.Ref, "refs/heads/")
	if !isBranch || strings.Trim(push.After, "0") == "" {
		// A tag, or a branch that somebody deleted.
		return Push{}, nil
	}
	return Push{Branch: name, Hash: push.After}, nil
}

func signed(kind Kind, header http.Header, body []byte, secret string) bool {
	if kind == GitLab {
		return subtle.ConstantTimeCompare([]byte(header.Get("X-Gitlab-Token")), []byte(secret)) == 1
	}
	text := header.Get("X-Gitea-Signature")
	if kind == GitHub {
		text = strings.TrimPrefix(header.Get("X-Hub-Signature-256"), "sha256=")
	}
	given, err := hex.DecodeString(text)
	if err != nil {
		return false
	}
	sum := hmac.New(sha256.New, []byte(secret))
	sum.Write(body)
	return hmac.Equal(given, sum.Sum(nil))
}
