package store

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	migrations, err := loadMigrations(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	s, err := open(context.Background(), t.TempDir(), quiet(), migrations, clock())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// here is a role on the server of the panel.
func here(role string) map[int64]string { return map[int64]string{LocalServer: role} }

// mustCreate creates an administrator, or a user with a role on the server of
// the panel.
func mustCreate(t *testing.T, s *Store, username, role string) User {
	t.Helper()
	u := NewUser{Username: username, DisplayName: "Test " + username, PasswordHash: "hash-of-" + username}
	if u.Admin = role == "admin"; !u.Admin {
		u.Roles = here(role)
	}
	created, err := s.CreateUser(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func ptr[T any](value T) *T { return &value }

func TestCreateAndReadUsers(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	if count, err := s.CountUsers(ctx); err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
	alice := mustCreate(t, s, "alice", "admin")
	if alice.ID == 0 || alice.Username != "alice" || !alice.Admin || len(alice.Roles) != 0 || alice.Disabled || alice.Theme != "system" || alice.Locale != "" {
		t.Errorf("unexpected user: %+v", alice)
	}
	if alice.CreatedAt.IsZero() || !alice.CreatedAt.Equal(alice.UpdatedAt) || alice.LastLoginAt != nil {
		t.Errorf("unexpected dates: %+v", alice)
	}

	if _, err := s.CreateUser(ctx, NewUser{Username: "ALICE", PasswordHash: "x", Roles: here("viewer")}); !errors.Is(err, ErrUsernameTaken) {
		t.Errorf("a username that only differs in its case was accepted: %v", err)
	}
	if _, err := s.CreateUser(ctx, NewUser{Username: "mallory", PasswordHash: "x", Roles: here("root")}); err == nil {
		t.Error("the database accepted a role that does not exist")
	}
	if _, err := s.CreateUser(ctx, NewUser{Username: "mallory", PasswordHash: "x", Roles: map[int64]string{7: "viewer"}}); !errors.Is(err, ErrNoServer) {
		t.Errorf("a role on a server that does not exist: %v", err)
	}

	found, err := s.UserByUsername(ctx, "Alice")
	if err != nil || found.ID != alice.ID {
		t.Errorf("UserByUsername = %+v, %v", found, err)
	}
	if _, err := s.UserByUsername(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if _, err := s.User(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}

	mustCreate(t, s, "Zoe", "viewer")
	mustCreate(t, s, "bob", "operator")
	users, err := s.Users(ctx)
	if err != nil || len(users) != 3 {
		t.Fatalf("users = %v, %v", users, err)
	}
	if users[0].Username != "alice" || users[1].Username != "bob" || users[2].Username != "Zoe" {
		t.Errorf("the users are not sorted by name whatever their case: %s, %s, %s", users[0].Username, users[1].Username, users[2].Username)
	}
}

func TestOnlyOneFirstUser(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Go(func() {
			_, results[i] = s.CreateFirstUser(ctx, NewUser{Username: "admin" + string(rune('a'+i)), PasswordHash: "x", Admin: true})
		})
	}
	wg.Wait()

	created := 0
	for _, err := range results {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, ErrAlreadySetUp):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if count, _ := s.CountUsers(ctx); created != 1 || count != 1 {
		t.Errorf("%d requests created the first user, and the panel has %d users", created, count)
	}
}

func TestUpdateUser(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	mustCreate(t, s, "root", "admin")
	bob := mustCreate(t, s, "bob", "viewer")

	updated, err := s.UpdateUser(ctx, bob.ID, UserChange{DisplayName: ptr("Robert"), Roles: here("operator"), Locale: ptr("es"), Theme: ptr("dark")})
	if err != nil {
		t.Fatal(err)
	}
	if updated.DisplayName != "Robert" || updated.Roles[LocalServer] != "operator" || updated.Locale != "es" || updated.Theme != "dark" || updated.Disabled {
		t.Errorf("unexpected user: %+v", updated)
	}
	if !updated.UpdatedAt.After(bob.UpdatedAt) || !updated.CreatedAt.Equal(bob.CreatedAt) {
		t.Errorf("unexpected dates: created %v, updated %v", updated.CreatedAt, updated.UpdatedAt)
	}

	// A field that the change does not name stays as it is.
	again, err := s.UpdateUser(ctx, bob.ID, UserChange{Disabled: ptr(true)})
	if err != nil || !again.Disabled || again.DisplayName != "Robert" || again.Roles[LocalServer] != "operator" {
		t.Errorf("unexpected user: %+v, %v", again, err)
	}

	if _, err := s.UpdateUser(ctx, bob.ID, UserChange{Theme: ptr("neon")}); err == nil {
		t.Error("the database accepted a theme that does not exist")
	}
	if _, err := s.UpdateUser(ctx, 9999, UserChange{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestThePanelAlwaysHasAnActiveAdministrator(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	root := mustCreate(t, s, "root", "admin")
	mustCreate(t, s, "bob", "operator")

	for name, change := range map[string]UserChange{
		"another role": {Admin: ptr(false)},
		"disabled":     {Disabled: ptr(true)},
	} {
		if _, err := s.UpdateUser(ctx, root.ID, change); !errors.Is(err, ErrLastAdmin) {
			t.Errorf("%s: err = %v, want ErrLastAdmin", name, err)
		}
	}
	if err := s.DeleteUser(ctx, root.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("delete: err = %v, want ErrLastAdmin", err)
	}
	// Changes that keep it as an administrator are fine.
	if _, err := s.UpdateUser(ctx, root.ID, UserChange{DisplayName: ptr("Root")}); err != nil {
		t.Errorf("a change of name was refused: %v", err)
	}

	// A disabled administrator does not count.
	second := mustCreate(t, s, "second", "admin")
	if _, err := s.UpdateUser(ctx, second.ID, UserChange{Disabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, root.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("the only administrator that can log in was deleted: %v", err)
	}
	if err := s.DeleteUser(ctx, second.ID); err != nil {
		t.Errorf("a disabled administrator could not be deleted: %v", err)
	}

	// With another active administrator, the first one can go.
	third := mustCreate(t, s, "third", "admin")
	if _, err := s.UpdateUser(ctx, root.ID, UserChange{Admin: ptr(false), Roles: here("viewer")}); err != nil {
		t.Errorf("err = %v", err)
	}
	if err := s.DeleteUser(ctx, third.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("err = %v, want ErrLastAdmin", err)
	}
}

func TestTwoRequestsCannotRemoveTheLastTwoAdministrators(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	first := mustCreate(t, s, "first", "admin")
	second := mustCreate(t, s, "second", "admin")

	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, id := range []int64{first.ID, second.ID} {
		wg.Go(func() { results[i] = s.DeleteUser(ctx, id) })
	}
	wg.Wait()

	if (results[0] == nil) == (results[1] == nil) {
		t.Errorf("exactly one deletion must work: %v and %v", results[0], results[1])
	}
	if count, _ := s.CountUsers(ctx); count != 1 {
		t.Errorf("the panel has %d users", count)
	}
}

func TestPasswordAndLogin(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	alice := mustCreate(t, s, "alice", "admin")

	if err := s.SetPassword(ctx, alice.ID, "new-hash"); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordLogin(ctx, alice.ID); err != nil {
		t.Fatal(err)
	}
	found, err := s.User(ctx, alice.ID)
	if err != nil || found.PasswordHash != "new-hash" || found.LastLoginAt == nil {
		t.Errorf("unexpected user: %+v, %v", found, err)
	}
	if err := s.SetPassword(ctx, 9999, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	alice := mustCreate(t, s, "alice", "admin")
	bob := mustCreate(t, s, "bob", "viewer")
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	session := func(hash string, user User, used, until time.Time) Session {
		return Session{TokenHash: []byte(hash), KeyHash: []byte("key of " + hash), UserID: user.ID, CreatedAt: now, LastUsedAt: used, ExpiresAt: until, Remote: "192.0.2.7", UserAgent: "test"}
	}
	for _, sess := range []Session{
		session("alice-1", alice, now, now.Add(time.Hour)),
		session("alice-2", alice, now.Add(-2*time.Hour), now.Add(time.Hour)),
		session("alice-3", alice, now, now.Add(-time.Minute)),
		session("bob-1", bob, now, now.Add(time.Hour)),
	} {
		if err := s.CreateSession(ctx, sess, map[int64]string{alice.ID: alice.PasswordHash, bob.ID: bob.PasswordHash}[sess.UserID]); err != nil {
			t.Fatal(err)
		}
	}

	found, user, err := s.SessionWithUser(ctx, []byte("alice-1"))
	if err != nil || user.ID != alice.ID || !bytes.Equal(found.TokenHash, []byte("alice-1")) || !bytes.Equal(found.KeyHash, []byte("key of alice-1")) {
		t.Fatalf("session = %+v, user = %+v, err = %v", found, user, err)
	}
	if !found.ExpiresAt.Equal(now.Add(time.Hour)) || found.Remote != "192.0.2.7" || found.UserAgent != "test" {
		t.Errorf("unexpected session: %+v", found)
	}
	if _, _, err := s.SessionWithUser(ctx, []byte("nothing")); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}

	later := now.Add(10 * time.Minute)
	if err := s.TouchSession(ctx, []byte("alice-1"), later); err != nil {
		t.Fatal(err)
	}
	if found, _, _ = s.SessionWithUser(ctx, []byte("alice-1")); !found.LastUsedAt.Equal(later) {
		t.Errorf("last use = %v", found.LastUsedAt)
	}

	// alice-2 was not used for two hours, and alice-3 ended.
	deleted, err := s.DeleteExpiredSessions(ctx, now, now.Add(-time.Hour))
	if err != nil || deleted != 2 {
		t.Errorf("deleted = %d, %v, want 2", deleted, err)
	}
	if count, _ := s.CountSessions(ctx, alice.ID); count != 1 {
		t.Errorf("alice has %d sessions", count)
	}

	if err := s.DeleteSession(ctx, []byte("alice-1")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionWithUser(ctx, []byte("alice-1")); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted session still exists: %v", err)
	}

	if err := s.CreateSession(ctx, session("bob-2", bob, now, now.Add(time.Hour)), bob.PasswordHash); err != nil {
		t.Fatal(err)
	}
	if deleted, err := s.DeleteUserSessions(ctx, bob.ID); err != nil || deleted != 2 {
		t.Errorf("deleted = %d, %v, want 2", deleted, err)
	}
}

func TestDeletingAUserEndsItsSessions(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	mustCreate(t, s, "root", "admin")
	bob := mustCreate(t, s, "bob", "viewer")
	now := time.Now()
	if err := s.CreateSession(ctx, Session{TokenHash: []byte("bob"), KeyHash: []byte("key"), UserID: bob.ID, CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(time.Hour)}, bob.PasswordHash); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionWithUser(ctx, []byte("bob")); !errors.Is(err, ErrNotFound) {
		t.Errorf("the session of a deleted user still exists: %v", err)
	}
	if err := s.DeleteUser(ctx, bob.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}

	// The identifier of a deleted user is never given to another one.
	carol := mustCreate(t, s, "carol", "viewer")
	if carol.ID <= bob.ID {
		t.Errorf("the new user has the identifier %d, and the deleted one had %d", carol.ID, bob.ID)
	}
}

// A session and a new password only follow the password that somebody proved
// to know.
func TestAPasswordThatIsNotTheOneOfBefore(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	mustCreate(t, s, "root", "admin")
	bob := mustCreate(t, s, "bob", "viewer")
	now := time.Now()
	session := Session{TokenHash: []byte("bob"), KeyHash: []byte("key"), UserID: bob.ID, CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(time.Hour)}

	if err := s.ReplacePassword(ctx, bob.ID, "not this one", "stolen"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a password that is not the current one: %v", err)
	}
	if err := s.ReplacePassword(ctx, bob.ID, bob.PasswordHash, "second"); err != nil {
		t.Fatal(err)
	}
	if found, err := s.User(ctx, bob.ID); err != nil || found.PasswordHash != "second" {
		t.Errorf("the password is %q, %v", found.PasswordHash, err)
	}
	if err := s.CreateSession(ctx, session, bob.PasswordHash); !errors.Is(err, ErrNotFound) {
		t.Errorf("a session with the old password: %v", err)
	}
	disabled := true
	if _, err := s.UpdateUser(ctx, bob.ID, UserChange{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, session, "second"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a session of a user that is disabled: %v", err)
	}
	if count, _ := s.CountSessions(ctx, bob.ID); count != 0 {
		t.Errorf("bob has %d sessions", count)
	}
}
