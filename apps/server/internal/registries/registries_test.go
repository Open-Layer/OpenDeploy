package registries

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const secret = "hunter2-hunter2"

type fixture struct {
	*Service
	engine *dockertest.Fake
	dir    string
	db     *store.Store
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(context.Background(), dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	engine := &dockertest.Fake{}
	return &fixture{Service: NewService(db, box), engine: engine, dir: dir, db: db}
}

func ptr(value string) *string { return &value }

// problem returns the code of an error of the API, and its first field.
func problem(t *testing.T, err error) (code, field string) {
	t.Helper()
	var refused *spec.Error
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v, want one of the API", err)
	}
	if len(refused.Fields) > 0 {
		return refused.Code, refused.Fields[0].Field + "." + refused.Fields[0].Code
	}
	return refused.Code, ""
}

func TestCreateAndUse(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	created, err := f.Create(ctx, New{Name: " Team ", Address: "https://GHCR.io/", Username: "ana", Password: secret})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "Team" || created.Address != "ghcr.io" || created.Username != "ana" || created.Unreadable {
		t.Errorf("created %+v", created)
	}
	if _, err := f.Create(ctx, New{Name: "Public", Address: "registry.example.com:5000"}); err != nil {
		t.Fatal(err)
	}

	// The images of the registry use the credentials, and no others.
	got, err := f.For(ctx, store.LocalServer, "ghcr.io/team/web:1")
	if err != nil || got == nil || *got != (docker.Credentials{Address: "ghcr.io", Username: "ana", Password: secret}) {
		t.Errorf("For = %+v, %v", got, err)
	}
	for _, reference := range []string{"nginx", "ghcr.io.example.com/x", "registry.example.com:5000/x", "quay.io/ghcr.io/x"} {
		if got, err := f.For(ctx, store.LocalServer, reference); got != nil || err != nil {
			t.Errorf("%s got the credentials %+v, %v", reference, got, err)
		}
	}

	list, err := f.List(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "Public" || list[1].Name != "Team" {
		t.Errorf("List = %+v, %v", list, err)
	}

	// No file of the panel has the password as it is.
	files, err := os.ReadDir(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		content, err := os.ReadFile(filepath.Join(f.dir, file.Name()))
		if err == nil && bytes.Contains(content, []byte(secret)) {
			t.Errorf("%s has the password in clear", file.Name())
		}
	}
}

func TestWhatCannotBeStored(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.Create(ctx, New{Name: "Team", Address: "ghcr.io"}); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		in          New
		code, field string
	}{
		"no name":                {New{Name: "  ", Address: "quay.io"}, "request.invalid", "name.required"},
		"a word":                 {New{Name: "x", Address: "registry"}, "request.invalid", "address.invalid_format"},
		"spaces":                 {New{Name: "x", Address: "a b.com"}, "request.invalid", "address.invalid_format"},
		"a user in the address":  {New{Name: "x", Address: "ana:secret@ghcr.io"}, "request.invalid", "address.invalid_format"},
		"no password":            {New{Name: "x", Address: "quay.io", Username: "ana"}, "request.invalid", "password.required"},
		"no username":            {New{Name: "x", Address: "quay.io", Password: "x"}, "request.invalid", "username.required"},
		"a name that exists":     {New{Name: "TEAM", Address: "quay.io"}, "registry.name_taken", ""},
		"an address that exists": {New{Name: "x", Address: "GHCR.IO"}, "registry.address_taken", ""},
	} {
		_, err := f.Create(ctx, tc.in)
		if code, field := problem(t, err); code != tc.code || field != tc.field {
			t.Errorf("%s: %s %s", name, code, field)
		}
	}
	for _, address := range []string{"localhost", "localhost:5000", "myhost:5000", "10.0.0.9:5000", "[fd00::1]:5000", "a.b-c.example"} {
		if !addressPattern.MatchString(address) {
			t.Errorf("%s is an address, and it was refused", address)
		}
	}
}

// The password of a registry must not travel to another address. Otherwise
// who can edit it could read it with a server of their own.
func TestThePasswordStaysWithItsAddress(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	r, err := f.Create(ctx, New{Name: "Team", Address: "ghcr.io", Username: "ana", Password: secret})
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.Update(ctx, r.ID, Change{Address: ptr("evil.example.com")})
	if code, field := problem(t, err); code != "request.invalid" || field != "password.required" {
		t.Errorf("another address without a password: %s %s", code, field)
	}
	err = f.Check(ctx, f.engine, Check{ID: r.ID, Address: "evil.example.com", Username: "ana"})
	if code, field := problem(t, err); code != "request.invalid" || field != "password.required" {
		t.Errorf("a check of another address: %s %s", code, field)
	}
	if len(f.engine.Changes) != 0 {
		t.Errorf("Docker received %+v", f.engine.Changes)
	}
	// Moving the encrypted password inside the database does not work either.
	stored, err := f.db.Registry(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.Address = "evil.example.com"
	if _, err := f.db.UpdateRegistry(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if got, err := f.For(ctx, store.LocalServer, "evil.example.com/x"); got != nil || err == nil {
		t.Errorf("the password went to another address: %+v, %v", got, err)
	}
}

// "localhost" is another registry on each server. Somebody can listen there on
// one of them, and must not receive the password of another one.
func TestTheRegistryOfOneServer(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	shop, err := f.db.CreateServer(ctx, store.Server{Name: "shop", Address: "shop.example.com", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"localhost", "localhost:5000", "127.0.0.1:5000", "127.8.8.8", "[::1]:5000", "[::1]", "0.0.0.0:5000", "[::ffff:7f00:1]:5000", "my.localhost:80",
		"ip6-localhost:5000", "ip6-loopback:5000", "localhost.localdomain:5000", "localhost4:5000", "localhost6.localdomain6:5000", "127.1:5000", "127.0.1:5000", "0:5000", "0.0:5000", "2130706433:5000", "0177.0.0.1:5000", "0x7f.1:5000", "0x7f000001:5000"} {
		_, err := f.Create(ctx, New{Name: address, Address: address, Username: "ana", Password: secret})
		if code, field := problem(t, err); code != "request.invalid" || field != "server.required" {
			t.Errorf("%s of every server: %s %s", address, code, field)
		}
	}
	for _, address := range []string{"ghcr.io", "10.0.0.9:5000", "[fd00::1]:5000", "localhost.example.com", "mylocalhost:5000", "registry:5000", "r2.example.com", "ip6-localhost.example.com", "8.8.8.8:5000", "x0x7f:5000"} {
		if ofOneServer(address) {
			t.Errorf("%s is the same registry for every server", address)
		}
	}

	local, err := f.Create(ctx, New{Name: "here", Address: "localhost:5000", Server: store.LocalServer, Username: "ana", Password: secret})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.For(ctx, store.LocalServer, "localhost:5000/x"); err != nil || got == nil || got.Password != secret {
		t.Errorf("on its server: %+v, %v", got, err)
	}
	if got, err := f.For(ctx, shop.ID, "localhost:5000/x"); got != nil || err != nil {
		t.Errorf("another server got %+v, %v", got, err)
	}
	_, err = f.Update(ctx, local.ID, Change{Server: &shop.ID})
	if code, field := problem(t, err); code != "request.invalid" || field != "password.required" {
		t.Errorf("another server without the password: %s %s", code, field)
	}
	err = f.Check(ctx, f.engine, Check{ID: local.ID, Address: "localhost:5000", Server: shop.ID, Username: "ana"})
	if code, field := problem(t, err); code != "request.invalid" || field != "password.required" {
		t.Errorf("a check on another server: %s %s", code, field)
	}
	stored, err := f.db.Registry(ctx, local.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.Server = shop.ID
	if _, err := f.db.UpdateRegistry(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if got, err := f.For(ctx, shop.ID, "localhost:5000/x"); got != nil || err == nil {
		t.Errorf("the password went to another server: %+v, %v", got, err)
	}

	// Any other address is the same registry from every server.
	team, err := f.Create(ctx, New{Name: "team", Address: "ghcr.io", Server: shop.ID, Username: "ana", Password: secret})
	if err != nil || team.Server != shop.ID {
		t.Fatalf("created %+v, %v", team, err)
	}
	if got, err := f.For(ctx, store.LocalServer, "ghcr.io/x"); got != nil || err != nil {
		t.Errorf("a server that must not use it got %+v, %v", got, err)
	}
	every := int64(0)
	if team, err = f.Update(ctx, team.ID, Change{Server: &every}); err != nil || team.Server != 0 {
		t.Errorf("updated %+v, %v", team, err)
	}
	if got, err := f.For(ctx, store.LocalServer, "ghcr.io/x"); err != nil || got == nil || got.Password != secret {
		t.Errorf("a registry of every server: %+v, %v", got, err)
	}
	nowhere := int64(99)
	_, err = f.Update(ctx, team.ID, Change{Server: &nowhere})
	if _, field := problem(t, err); field != "server.not_allowed" {
		t.Errorf("a server that does not exist: %s", field)
	}
}

func TestUpdate(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	r, err := f.Create(ctx, New{Name: "Team", Address: "ghcr.io", Username: "ana", Password: secret})
	if err != nil {
		t.Fatal(err)
	}
	password := func(want string) {
		t.Helper()
		got, err := f.For(ctx, store.LocalServer, "ghcr.io/x")
		if err != nil || (got == nil) != (want == "") || got != nil && got.Password != want {
			t.Errorf("the credentials are %+v, %v, want the password %q", got, err, want)
		}
	}

	// A new name, or a mistake in the username, does not need the password.
	if r, err = f.Update(ctx, r.ID, Change{Name: ptr("Ops"), Username: ptr("ana.p"), Password: ptr("")}); err != nil || r.Name != "Ops" || r.Username != "ana.p" {
		t.Errorf("Update = %+v, %v", r, err)
	}
	password(secret)
	if _, err = f.Update(ctx, r.ID, Change{Password: ptr("another")}); err != nil {
		t.Error(err)
	}
	password("another")
	// Without a username, the password is deleted.
	if r, err = f.Update(ctx, r.ID, Change{Username: ptr("")}); err != nil || r.Username != "" {
		t.Errorf("Update = %+v, %v", r, err)
	}
	password("")
	_, err = f.Update(ctx, r.ID, Change{Username: ptr("ana")})
	if _, field := problem(t, err); field != "password.required" {
		t.Errorf("a username without a password: %s", field)
	}
	if _, err = f.Update(ctx, r.ID, Change{Address: ptr("quay.io"), Username: ptr("ana"), Password: ptr("third")}); err != nil {
		t.Error(err)
	}
	if got, err := f.For(ctx, store.LocalServer, "quay.io/x"); err != nil || got == nil || got.Password != "third" {
		t.Errorf("after moving it: %+v, %v", got, err)
	}

	if deleted, err := f.Delete(ctx, r.ID); err != nil || deleted.Address != "quay.io" {
		t.Errorf("Delete = %+v, %v", deleted, err)
	}
	for name, err := range map[string]error{
		"delete": func() error { _, err := f.Delete(ctx, r.ID); return err }(),
		"update": func() error { _, err := f.Update(ctx, r.ID, Change{}); return err }(),
		"check":  f.Check(ctx, f.engine, Check{ID: r.ID, Address: "quay.io", Username: "ana"}),
	} {
		if code, _ := problem(t, err); code != "registry.not_found" {
			t.Errorf("%s of a registry that is not there: %s", name, code)
		}
	}
}

func TestCheck(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	r, err := f.Create(ctx, New{Name: "Team", Address: "ghcr.io", Username: "ana", Password: secret})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		in   Check
		want docker.Credentials
	}{
		"before storing it":   {Check{Address: "quay.io", Username: "ana", Password: "new"}, docker.Credentials{Address: "quay.io", Username: "ana", Password: "new"}},
		"without credentials": {Check{Address: "Quay.io"}, docker.Credentials{Address: "quay.io"}},
		"the stored password": {Check{ID: r.ID, Address: "ghcr.io", Username: "ana"}, docker.Credentials{Address: "ghcr.io", Username: "ana", Password: secret}},
		"another password":    {Check{ID: r.ID, Address: "ghcr.io", Username: "ana", Password: "new"}, docker.Credentials{Address: "ghcr.io", Username: "ana", Password: "new"}},
	} {
		f.engine.Changes = nil
		if err := f.Check(ctx, f.engine, tc.in); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(f.engine.Changes) != 1 || f.engine.Changes[0].Detail != tc.want {
			t.Errorf("%s: Docker received %+v, want %+v", name, f.engine.Changes, tc.want)
		}
	}
	f.engine.ChangeErr = docker.ErrDenied
	if err := f.Check(ctx, f.engine, Check{ID: r.ID, Address: "ghcr.io", Username: "ana"}); !errors.Is(err, docker.ErrDenied) {
		t.Errorf("credentials that the registry refuses: %v", err)
	}
}

// After losing the key, the panel says which passwords it needs again.
func TestALostKey(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	r, err := f.Create(ctx, New{Name: "Team", Address: "ghcr.io", Username: "ana", Password: secret})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.dir, secrets.KeyFile)); err != nil {
		t.Fatal(err)
	}
	box, created, err := secrets.Load(f.dir)
	if err != nil || !created {
		t.Fatalf("Load: %v, %v", created, err)
	}
	f.Service = NewService(f.db, box)

	if list, err := f.List(ctx); err != nil || !list[0].Unreadable {
		t.Errorf("List = %+v, %v", list, err)
	}
	if _, err := f.For(ctx, store.LocalServer, "ghcr.io/x"); err == nil {
		t.Error("a download went on without the credentials that it needs")
	} else if code, _ := problem(t, err); code != "registry.unreadable" {
		t.Errorf("For: %s", code)
	}
	if code, _ := problem(t, f.Check(ctx, f.engine, Check{ID: r.ID, Address: "ghcr.io", Username: "ana"})); code != "registry.unreadable" {
		t.Errorf("Check: %s", code)
	}
	if r, err := f.Update(ctx, r.ID, Change{Password: ptr(secret)}); err != nil || r.Unreadable {
		t.Errorf("writing it again: %+v, %v", r, err)
	}
}
