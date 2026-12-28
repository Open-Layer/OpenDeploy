// Package secrets encrypts what the panel has to store and be able to read
// again, as the passwords of the registries. The passwords of the users are
// not here: nobody needs to read them, so the panel only keeps their hash.
//
// It uses AES-256-GCM with a key of the panel, which is in the data directory
// and not in the database. A copy of the database alone does not have the
// secrets. See docs/adr/0006-security-model.md.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// KeyFile is the name of the file with the key, in the data directory.
const KeyFile = "secret.key"

const (
	keySize = 32
	// version is the first byte of everything that the box closes, so
	// another way of encrypting can come later.
	version = 1
)

// ErrUnreadable says that a secret cannot be read: it was closed with another
// key or for something else, or it is damaged.
var ErrUnreadable = errors.New("secrets: the secret cannot be read with the key of the panel")

// Box closes and opens secrets with the key of the panel.
type Box struct {
	gcm cipher.AEAD
	key []byte
}

// Load reads the key of the panel, and creates it on the first start. created
// says that it did, because the secrets of before, if there are any, cannot be
// read anymore.
func Load(dataDir string) (box *Box, created bool, err error) {
	path := filepath.Join(dataDir, KeyFile)
	key, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if key, err = create(path); err != nil {
			return nil, false, err
		}
		created = true
	} else if err != nil {
		return nil, false, fmt.Errorf("secrets: read the key: %w", err)
	}
	if len(key) != keySize {
		return nil, false, fmt.Errorf("secrets: the key in %s has %d bytes, and it needs %d", path, len(key), keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, false, fmt.Errorf("secrets: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, false, fmt.Errorf("secrets: %w", err)
	}
	return &Box{gcm: gcm, key: key}, created, nil
}

// create writes a new key. It writes another file first, so a computer that
// stops in the middle does not leave half of a key.
func create(path string) ([]byte, error) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("secrets: create the key: %w", err)
	}
	temporary := path + ".new"
	if err := os.WriteFile(temporary, key, 0o600); err != nil {
		return nil, fmt.Errorf("secrets: write the key: %w", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		return nil, fmt.Errorf("secrets: write the key: %w", err)
	}
	return key, nil
}

// Derive returns another key, for something that is not encrypting. It is the
// same one each time for the same purpose, and says nothing about the others.
func (b *Box) Derive(purpose string) ([]byte, error) {
	key, err := hkdf.Key(sha256.New, b.key, nil, "opendeploy "+purpose, keySize)
	if err != nil {
		return nil, fmt.Errorf("secrets: %w", err)
	}
	return key, nil
}

// Close encrypts a secret. The purpose says what it is for, as
// "registry:ghcr.io", and it is needed to open it: so nobody can move the
// secret of one thing to another one inside the database.
func (b *Box) Close(secret, purpose string) ([]byte, error) {
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secrets: %w", err)
	}
	closed := append([]byte{version}, nonce...)
	return b.gcm.Seal(closed, nonce, []byte(secret), []byte(purpose)), nil
}

// Open decrypts a secret.
func (b *Box) Open(closed []byte, purpose string) (string, error) {
	start := 1 + b.gcm.NonceSize()
	if len(closed) < start || closed[0] != version {
		return "", ErrUnreadable
	}
	secret, err := b.gcm.Open(nil, closed[1:start], closed[start:], []byte(purpose))
	if err != nil {
		return "", ErrUnreadable
	}
	return string(secret), nil
}
