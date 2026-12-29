package secrets

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func load(t *testing.T, dir string) (box *Box, created bool) {
	t.Helper()
	box, created, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return box, created
}

func TestCloseAndOpen(t *testing.T) {
	dir := t.TempDir()
	box, created := load(t, dir)
	if !created {
		t.Error("the first start did not create the key")
	}
	info, err := os.Stat(filepath.Join(dir, KeyFile))
	if err != nil || info.Mode().Perm() != 0o600 || info.Size() != keySize {
		t.Errorf("the key is %v, %v", info, err)
	}

	for _, secret := range []string{"hunter2", "", "with ñ and \x00"} {
		closed, err := box.Close(secret, "registry:ghcr.io")
		if err != nil {
			t.Fatal(err)
		}
		if secret != "" && bytes.Contains(closed, []byte(secret)) {
			t.Errorf("the secret can be read without the key: %q", closed)
		}
		again, _ := box.Close(secret, "registry:ghcr.io")
		if bytes.Equal(closed, again) {
			t.Error("the same secret was closed twice in the same way")
		}
		if got, err := box.Open(closed, "registry:ghcr.io"); err != nil || got != secret {
			t.Errorf("Open = %q, %v, want %q", got, err, secret)
		}
	}
}

func TestTheKeyStays(t *testing.T) {
	dir := t.TempDir()
	box, _ := load(t, dir)
	closed, err := box.Close("hunter2", "x")
	if err != nil {
		t.Fatal(err)
	}
	again, created := load(t, dir)
	if created {
		t.Error("another start created another key")
	}
	if got, err := again.Open(closed, "x"); err != nil || got != "hunter2" {
		t.Errorf("after another start: %q, %v", got, err)
	}
}

func TestWhatCannotBeRead(t *testing.T) {
	box, _ := load(t, t.TempDir())
	other, _ := load(t, t.TempDir())
	closed, err := box.Close("hunter2", "registry:a")
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Clone(closed)
	changed[len(changed)-1] ^= 1
	newer := bytes.Clone(closed)
	newer[0] = 2
	for name, attempt := range map[string]struct {
		box     *Box
		closed  []byte
		purpose string
	}{
		"another key":     {other, closed, "registry:a"},
		"another purpose": {box, closed, "registry:b"},
		"a change":        {box, changed, "registry:a"},
		"another version": {box, newer, "registry:a"},
		"a part":          {box, closed[:5], "registry:a"},
		"nothing":         {box, nil, "registry:a"},
	} {
		if got, err := attempt.box.Open(attempt.closed, attempt.purpose); !errors.Is(err, ErrUnreadable) || got != "" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestADamagedKeyIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(dir); err == nil {
		t.Error("a key that is not one was accepted")
	}
	if content, _ := os.ReadFile(path); string(content) != "short" {
		t.Error("the panel wrote over a key that it did not understand")
	}
}

func TestDerive(t *testing.T) {
	dir := t.TempDir()
	box, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	derive := func(b *Box, purpose string) string {
		t.Helper()
		key, err := b.Derive(purpose)
		if err != nil || len(key) != keySize {
			t.Fatalf("Derive = %x, %v", key, err)
		}
		return string(key)
	}
	one := derive(box, "one")
	if one != derive(again, "one") {
		t.Error("the key changes after a restart")
	}
	if one == derive(box, "two") || one == derive(other, "one") || one == string(box.key) {
		t.Error("two keys are the same")
	}
}
