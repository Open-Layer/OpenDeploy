package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestRegistries(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if list, err := s.Registries(ctx); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("a new database has the registries %v, %v", list, err)
	}

	secret := []byte{1, 2, 3}
	private, err := s.CreateRegistry(ctx, Registry{Name: "Team", Address: "ghcr.io", Username: "ana", Secret: secret})
	if err != nil {
		t.Fatal(err)
	}
	if private.ID == 0 || !bytes.Equal(private.Secret, secret) || private.CreatedAt.IsZero() || !private.CreatedAt.Equal(private.UpdatedAt) {
		t.Errorf("created %+v", private)
	}
	public, err := s.CreateRegistry(ctx, Registry{Name: "another", Address: "quay.io"})
	if err != nil || public.Secret != nil {
		t.Fatalf("a registry without credentials: %+v, %v", public, err)
	}
	if list, err := s.Registries(ctx); err != nil || len(list) != 2 || list[0].Name != "another" {
		t.Errorf("the list is %+v, %v", list, err)
	}
	if count, err := s.CountRegistrySecrets(ctx); err != nil || count != 1 {
		t.Errorf("CountRegistrySecrets = %d, %v", count, err)
	}
	if found, err := s.RegistryAt(ctx, LocalServer, "ghcr.io"); err != nil || found.ID != private.ID {
		t.Errorf("RegistryAt = %+v, %v", found, err)
	}

	for name, tc := range map[string]struct {
		r    Registry
		want error
	}{
		"the name of another":    {Registry{Name: "TEAM", Address: "docker.io"}, ErrRegistryName},
		"the address of another": {Registry{Name: "New", Address: "ghcr.io"}, ErrRegistryAddress},
	} {
		if _, err := s.CreateRegistry(ctx, tc.r); !errors.Is(err, tc.want) {
			t.Errorf("create with %s: %v", name, err)
		}
		tc.r.ID = public.ID
		if _, err := s.UpdateRegistry(ctx, tc.r); !errors.Is(err, tc.want) {
			t.Errorf("update with %s: %v", name, err)
		}
	}
	// The database itself refuses half of the credentials.
	for _, half := range []Registry{{Name: "x", Address: "x.io", Username: "ana"}, {Name: "x", Address: "x.io", Secret: secret}} {
		if _, err := s.CreateRegistry(ctx, half); err == nil {
			t.Errorf("half of the credentials were stored: %+v", half)
		}
	}

	private.Name, private.Username, private.Secret = "Ops", "", nil
	if updated, err := s.UpdateRegistry(ctx, private); err != nil || updated.Name != "Ops" || updated.Secret != nil || !updated.UpdatedAt.After(updated.CreatedAt) {
		t.Errorf("updated %+v, %v", updated, err)
	}
	if err := s.DeleteRegistry(ctx, private.ID); err != nil {
		t.Error(err)
	}
	for name, err := range map[string]error{
		"Registry":       func() error { _, err := s.Registry(ctx, private.ID); return err }(),
		"RegistryAt":     func() error { _, err := s.RegistryAt(ctx, LocalServer, "ghcr.io"); return err }(),
		"UpdateRegistry": func() error { _, err := s.UpdateRegistry(ctx, private); return err }(),
		"DeleteRegistry": s.DeleteRegistry(ctx, private.ID),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of a registry that is not there: %v", name, err)
		}
	}
}
