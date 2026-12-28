package store

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
)

func mustServer(t *testing.T, s *Store, name, address string) Server {
	t.Helper()
	created, err := s.CreateServer(context.Background(), Server{Name: name, Address: address, Port: 22, Username: "root", HostKey: "ssh-ed25519 AAAA", Tags: []string{"web"}})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func TestServers(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	local, err := s.Server(ctx, LocalServer)
	if err != nil || local.Name != "" || local.Address != "" || len(local.Tags) != 0 || local.CreatedAt.IsZero() {
		t.Fatalf("a new database has the server %+v, %v", local, err)
	}

	shop := mustServer(t, s, "Shop", "shop.example.com")
	if shop.ID == LocalServer || shop.Port != 22 || shop.Username != "root" || !reflect.DeepEqual(shop.Tags, []string{"web"}) {
		t.Errorf("created %+v", shop)
	}
	backup := mustServer(t, s, "backup", "192.0.2.4")
	list, err := s.Servers(ctx)
	if err != nil || len(list) != 3 || list[0].ID != LocalServer || list[1].ID != backup.ID || list[2].ID != shop.ID {
		t.Errorf("the list is %+v, %v", list, err)
	}

	for name, tc := range map[string]struct {
		server Server
		want   error
	}{
		"the name of another":    {Server{Name: "SHOP", Address: "a.example.com", Port: 22, Username: "root", HostKey: "k"}, ErrServerName},
		"the address of another": {Server{Name: "New", Address: "Shop.example.com", Port: 22, Username: "ana", HostKey: "k"}, ErrServerAddress},
	} {
		if _, err := s.CreateServer(ctx, tc.server); !errors.Is(err, tc.want) {
			t.Errorf("create with %s: %v", name, err)
		}
		tc.server.ID = backup.ID
		if _, err := s.UpdateServer(ctx, tc.server); !errors.Is(err, tc.want) {
			t.Errorf("update with %s: %v", name, err)
		}
	}
	// The same machine can have two servers of SSH.
	if _, err := s.CreateServer(ctx, Server{Name: "New", Address: "shop.example.com", Port: 2222, Username: "root", HostKey: "k"}); err != nil {
		t.Errorf("the same address with another port: %v", err)
	}
	// Only the server of the panel has no address.
	if _, err := s.CreateServer(ctx, Server{Name: "Nowhere"}); err == nil {
		t.Error("a server without an address was stored")
	}
	local.Address, local.Port, local.Username, local.HostKey = "example.com", 22, "root", "k"
	if _, err := s.UpdateServer(ctx, local); err == nil {
		t.Error("the server of the panel got an address")
	}

	// The first engine that the panel finds stays, unless a person changes it.
	for _, tc := range []struct {
		id      int64
		socket  string
		changed bool
		want    string
	}{
		{shop.ID, "/run/podman/podman.sock", true, "/run/podman/podman.sock"},
		{shop.ID, "/var/run/docker.sock", false, "/run/podman/podman.sock"},
		{LocalServer, "/run/podman/podman.sock", false, ""},
	} {
		changed, err := s.SetServerSocket(ctx, tc.id, tc.socket)
		if now, _ := s.Server(ctx, tc.id); err != nil || changed != tc.changed || now.Socket != tc.want {
			t.Errorf("the engine %s for the server %d: %v, %v, and it has %q", tc.socket, tc.id, changed, err, now.Socket)
		}
	}
	shop, _ = s.Server(ctx, shop.ID)
	shop.Socket = ""
	if same, err := s.UpdateServer(ctx, shop); err != nil || same.Socket != "/run/podman/podman.sock" {
		t.Errorf("a change of something else left the engine %q, %v", same.Socket, err)
	}
	shop.Socket = "/var/run/docker.sock"
	if other, err := s.UpdateServer(ctx, shop); err != nil || other.Socket != shop.Socket {
		t.Errorf("a person chose another engine, and it is %q, %v", other.Socket, err)
	}

	local, _ = s.Server(ctx, LocalServer)
	local.Name, local.Tags = "Panel", nil
	if updated, err := s.UpdateServer(ctx, local); err != nil || updated.Name != "Panel" {
		t.Errorf("updated %+v, %v", updated, err)
	}
	if err := s.DeleteServer(ctx, LocalServer); !errors.Is(err, ErrLocalServer) {
		t.Errorf("the server of the panel was deleted: %v", err)
	}
}

// TestDeletingAServer checks that what is only of a server goes with it, and
// nothing else.
func TestDeletingAServer(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	shop := mustServer(t, s, "shop", "shop.example.com")
	ana, err := s.CreateUser(ctx, NewUser{Username: "ana", PasswordHash: "x", Roles: map[int64]string{LocalServer: "viewer", shop.ID: "operator"}})
	if err != nil || ana.Roles[LocalServer] != "viewer" || ana.Roles[shop.ID] != "operator" {
		t.Fatalf("a role on each server: %+v, %v", ana, err)
	}
	for _, server := range []int64{LocalServer, shop.ID} {
		if _, err := s.CreateStack(ctx, server, "blog", "file", ""); err != nil {
			t.Fatalf("the same name on another server: %v", err)
		}
		if _, err := s.CreateRegistry(ctx, Registry{Name: "of " + string(rune('0'+server)), Address: "localhost:5000", Server: server}); err != nil {
			t.Fatalf("the same address on another server: %v", err)
		}
	}
	if _, err := s.CreateRegistry(ctx, Registry{Name: "again", Address: "localhost:5000", Server: shop.ID}); !errors.Is(err, ErrRegistryAddress) {
		t.Errorf("the same address twice on a server: %v", err)
	}
	if _, err := s.CreateRegistry(ctx, Registry{Name: "again", Address: "ghcr.io", Server: 99}); !errors.Is(err, ErrNoServer) {
		t.Errorf("a registry of a server that does not exist: %v", err)
	}
	if count, err := s.InterruptStacks(ctx, shop.ID); err != nil || count != 1 {
		t.Errorf("InterruptStacks = %d, %v", count, err)
	}
	if stack, err := s.Stack(ctx, LocalServer, "blog"); err != nil || stack.State != StackDeploying {
		t.Errorf("the stack of the other server is %+v, %v", stack, err)
	}

	if err := s.DeleteServer(ctx, shop.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteServer(ctx, shop.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if after, err := s.User(ctx, ana.ID); err != nil || !reflect.DeepEqual(after.Roles, here("viewer")) {
		t.Errorf("the roles are %v, %v", after.Roles, err)
	}
	if _, err := s.Stack(ctx, shop.ID, "blog"); !errors.Is(err, ErrNotFound) {
		t.Errorf("its stack is still there: %v", err)
	}
	if _, err := s.Stack(ctx, LocalServer, "blog"); err != nil {
		t.Errorf("the stack of the other server went too: %v", err)
	}
	if list, err := s.Registries(ctx); err != nil || len(list) != 1 || list[0].Server != LocalServer {
		t.Errorf("the registries are %+v, %v", list, err)
	}
	// Its identifier never is the one of another server: somebody could keep a
	// role there.
	if next := mustServer(t, s, "next", "next.example.com"); next.ID == shop.ID {
		t.Error("the identifier was used again")
	}
}

func TestTheRegistryOfAServerGoesFirst(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	shop := mustServer(t, s, "shop", "shop.example.com")
	everywhere, err := s.CreateRegistry(ctx, Registry{Name: "all", Address: "ghcr.io"})
	if err != nil {
		t.Fatal(err)
	}
	only, err := s.CreateRegistry(ctx, Registry{Name: "shop", Address: "ghcr.io", Server: shop.ID})
	if err != nil {
		t.Fatal(err)
	}
	for server, want := range map[int64]int64{LocalServer: everywhere.ID, shop.ID: only.ID} {
		if found, err := s.RegistryAt(ctx, server, "ghcr.io"); err != nil || found.ID != want {
			t.Errorf("the server %d uses %+v, %v", server, found, err)
		}
	}
}

func TestTheKeyOfTheServers(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, err := s.ServerKey(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("a new database has a key: %v", err)
	}
	for _, text := range []string{"first", "second"} {
		key, err := s.SetServerKey(ctx, text, []byte(text))
		if err != nil || key.Public != text || !bytes.Equal(key.Secret, []byte(text)) || key.CreatedAt.IsZero() {
			t.Errorf("stored %+v, %v", key, err)
		}
	}
}

// TestUpgradeToSeveralServers fills a database of v0.3.0 and upgrades it.
func TestUpgradeToSeveralServers(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	migrations, err := loadMigrations(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	before, err := open(ctx, dir, quiet(), migrations[:6], clock())
	if err != nil {
		t.Fatal(err)
	}
	const at = "2026-12-27T10:00:00.000Z"
	_, err = before.db.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'root', 'h1', 'admin', '`+at+`', '`+at+`'), (2, 'ana', 'h2', 'operator', '`+at+`', '`+at+`'), (5, 'bob', 'h3', 'viewer', '`+at+`', '`+at+`');
		INSERT INTO sessions (token_hash, user_id, created_at, last_used_at, expires_at, key_hash) VALUES (x'01', 2, '`+at+`', '`+at+`', '`+at+`', x'02');
		INSERT INTO registries (id, name, address, username, secret, created_at, updated_at) VALUES
			(3, 'GitHub', 'ghcr.io', 'ana', x'0102', '`+at+`', '`+at+`'), (4, 'Mine', 'localhost:5000', '', NULL, '`+at+`', '`+at+`');
		INSERT INTO registries (name, address, created_at, updated_at) SELECT value, value, '`+at+`', '`+at+`'
			FROM json_each('["localhost", "my.localhost", "my.localhost:80", "127.0.0.1:5000", "0.0.0.0", "0.0.0.0:5000", "[::1]", "[::1]:5000", "[::]:5000", "[0:0:0:0:0:0:0:1]", "[::ffff:7f00:1]:5000",
				"ip6-localhost:5000", "ip6-loopback", "localhost.localdomain:5000", "localhost6.localdomain6", "localhost4:5000", "127.1:5000", "127.0.1", "0:5000", "2130706433:5000", "0177.0.0.1:5000", "10.0.010.1:5000", "0x7f.1:5000", "0x7f000001",
				"8.8.8.8", "10.0.0.10:5000", "registry:5000", "r2.example.com",
				"10.0.0.9:5000", "0.example.com", "mylocalhost:5000", "localhost.example.com", "[fd00::1]:5000"]');
		INSERT INTO stacks (id, name, file, variables, state, problem, started_at, finished_at, deployed_file, deployed_variables, deployed_at,
			previous_file, previous_variables, previous_at, created_at, updated_at) VALUES
			(7, 'shop', 'f3', 'v3', 'failed', '{"code":"x"}', '`+at+`', '`+at+`', 'f2', 'v2', '`+at+`', 'f1', 'v1', '`+at+`', '`+at+`', '`+at+`');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := open(ctx, dir, quiet(), migrations, clock())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for id, want := range map[int64]User{1: {Admin: true, Roles: map[int64]string{}}, 2: {Roles: here("operator")}, 5: {Roles: here("viewer")}} {
		if user, err := s.User(ctx, id); err != nil || user.Admin != want.Admin || !reflect.DeepEqual(user.Roles, want.Roles) {
			t.Errorf("the user %d is %+v, %v", id, user, err)
		}
	}
	if count, err := s.CountSessions(ctx, 2); err != nil || count != 1 {
		t.Errorf("the upgrade ended the sessions: %d, %v", count, err)
	}
	stack, err := s.Stack(ctx, LocalServer, "shop")
	if err != nil || stack.ID != 7 || stack.State != StackFailed || stack.Problem != `{"code":"x"}` || stack.DeployedAt.IsZero() {
		t.Errorf("the stack is %+v, %v", stack, err)
	}
	texts, err := s.StackTexts(ctx, LocalServer, "shop")
	if err != nil || texts.Last.File != "f3" || texts.Deployed == nil || texts.Deployed.Variables != "v2" || texts.Previous == nil || texts.Previous.File != "f1" {
		t.Errorf("its texts are %+v, %v", texts, err)
	}
	if github, err := s.Registry(ctx, 3); err != nil || github.Server != 0 || !bytes.Equal(github.Secret, []byte{1, 2}) {
		t.Errorf("a registry of before is %+v, %v", github, err)
	}
	if mine, err := s.Registry(ctx, 4); err != nil || mine.Server != LocalServer {
		t.Errorf("the registry at localhost is %+v, %v", mine, err)
	}
	everywhere := map[string]bool{"8.8.8.8": true, "10.0.0.10:5000": true, "registry:5000": true, "r2.example.com": true, "ghcr.io": true, "10.0.0.9:5000": true, "0.example.com": true, "mylocalhost:5000": true, "localhost.example.com": true, "[fd00::1]:5000": true}
	all, err := s.Registries(ctx)
	if err != nil || len(all) != 35 {
		t.Errorf("%d registries, %v", len(all), err)
	}
	for _, r := range all {
		if (r.Server == 0) != everywhere[r.Address] {
			t.Errorf("the registry %s is of the server %d", r.Address, r.Server)
		}
	}
	var broken int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken != 0 {
		t.Errorf("%d broken references, %v", broken, err)
	}
	if copies := backups(t, dir); len(copies) != 1 {
		t.Errorf("the copies are %v", copies)
	}
}

// TestUpgradeToTwoEngines fills a database of v0.8.0 and upgrades it: a server
// that already has stacks keeps the Docker where they are.
func TestUpgradeToTwoEngines(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	migrations, err := loadMigrations(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	before, err := open(ctx, dir, quiet(), migrations[:12], clock())
	if err != nil {
		t.Fatal(err)
	}
	const at = "2026-12-28T10:00:00.000Z"
	_, err = before.db.ExecContext(ctx, `
		INSERT INTO servers (id, name, address, port, username, host_key, created_at, updated_at) VALUES
			(2, 'Shop', 'shop.example.com', 22, 'root', 'k', '`+at+`', '`+at+`'), (3, 'New', 'new.example.com', 22, 'root', 'k', '`+at+`', '`+at+`');
		INSERT INTO stacks (server_id, name, file, variables, state, started_at, created_at, updated_at) VALUES
			(1, 'here', 'f', '', 'deployed', '`+at+`', '`+at+`', '`+at+`'), (2, 'shop', 'f', '', 'deployed', '`+at+`', '`+at+`', '`+at+`');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := open(ctx, dir, quiet(), migrations, clock())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for id, want := range map[int64]string{LocalServer: "", 2: "/var/run/docker.sock", 3: ""} {
		if server, err := s.Server(ctx, id); err != nil || server.Socket != want {
			t.Errorf("the engine of the server %d is at %q, %v; want %q", id, server.Socket, err, want)
		}
	}
}
