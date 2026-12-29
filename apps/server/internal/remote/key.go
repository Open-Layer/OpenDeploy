package remote

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Key is the key of the panel, with which it enters the servers.
type Key struct{ signer ssh.Signer }

// NewKey creates a key. It returns its private half as text, for the caller to
// encrypt and to store.
func NewKey() (string, error) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("remote: create the key: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(private, "opendeploy")
	if err != nil {
		return "", fmt.Errorf("remote: write the key: %w", err)
	}
	return string(pem.EncodeToMemory(block)), nil
}

// ParseKey reads the private half of a key.
func ParseKey(text string) (*Key, error) {
	signer, err := ssh.ParsePrivateKey([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("remote: read the key: %w", err)
	}
	return &Key{signer: signer}, nil
}

// Public is the line that lets the panel enter a server, for the file
// ~/.ssh/authorized_keys of a user.
func (k *Key) Public() string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k.signer.PublicKey()))) + " opendeploy"
}
