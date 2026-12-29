package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	cookieName   = "__Host-test_session"
	goodPassword = "correct horse battery staple"
)

type syncBuffer struct {
	mu      sync.Mutex
	content bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.content.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.content.String()
}

type fixture struct {
	*Service
	store   *store.Store
	clock   *testClock
	logs    *syncBuffer
	dataDir string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dataDir := t.TempDir()
	return openFixture(t, dataDir, newTestClock(), &syncBuffer{})
}

// openFixture opens the authentication of a data directory, as a start of
// the panel does.
func openFixture(t *testing.T, dataDir string, clock *testClock, logs *syncBuffer) *fixture {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	db, err := store.Open(context.Background(), dataDir, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, _, err := secrets.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	service := newService(Options{Store: db, Logger: logger, Box: box, CookieName: cookieName}, cheapHasher(), clock.Now)
	return &fixture{Service: service, store: db, clock: clock, logs: logs, dataDir: dataDir}
}

var client = Client{Remote: "192.0.2.7", UserAgent: "test"}

// user creates a user directly, without the checks of an administrator.
// here is a role on the server of the panel.
func here(role rbac.Role) map[int64]rbac.Role { return map[int64]rbac.Role{store.LocalServer: role} }

// user creates an administrator, or a user with a role on the server of the
// panel.
func (f *fixture) user(t *testing.T, email string, role rbac.Role) store.User {
	t.Helper()
	in := NewUser{Email: email, DisplayName: "Test " + email, Password: goodPassword}
	if in.Admin = role == rbac.Admin; !in.Admin {
		in.Roles = here(role)
	}
	user, err := f.createUser(context.Background(), in, false)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// as returns the context of a request of a user, with a real session.
func (f *fixture) as(t *testing.T, user store.User) context.Context {
	t.Helper()
	login, err := f.openSession(context.Background(), user, client)
	if err != nil {
		t.Fatal(err)
	}
	return WithPrincipal(context.Background(), principalOf(user, 0, hashToken(login.Token)))
}

// wantError checks that an error is one that the client sees, with a status
// and a code.
func wantError(t *testing.T, err error, status int, code string) *spec.Error {
	t.Helper()
	var visible *spec.Error
	if !errors.As(err, &visible) {
		t.Fatalf("err = %v, want %d %s", err, status, code)
	}
	if visible.Status != status || visible.Code != code {
		t.Fatalf("err = %d %s (%s), want %d %s", visible.Status, visible.Code, visible.Detail, status, code)
	}
	return visible
}

func wantField(t *testing.T, err error, field, code string) {
	t.Helper()
	visible := wantError(t, err, http.StatusUnprocessableEntity, "request.invalid")
	for _, problem := range visible.Fields {
		if problem.Field == field && problem.Code == code {
			return
		}
	}
	t.Fatalf("the fields are %+v, want %s %s", visible.Fields, field, code)
}

func TestSetup(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	if required, err := f.SetupRequired(ctx); err != nil || !required {
		t.Fatalf("required = %v, %v", required, err)
	}
	_, err := f.Setup(ctx, "Root User!", "", "short", client)
	wantField(t, err, "email", "invalid_format")
	wantField(t, err, "password", PasswordTooShort)
	if required, _ := f.SetupRequired(ctx); !required {
		t.Fatal("a refused setup created a user")
	}

	login, err := f.Setup(ctx, " Root@Example.com ", " The Administrator ", goodPassword, client)
	if err != nil {
		t.Fatal(err)
	}
	if login.User.Email != "root@example.com" || login.User.DisplayName != "The Administrator" || !login.User.Admin || login.Token == "" {
		t.Errorf("unexpected login: %+v", login.User)
	}
	if required, _ := f.SetupRequired(ctx); required {
		t.Error("the panel still asks for its first administrator")
	}
	if stored, err := f.store.User(ctx, login.User.ID); err != nil || stored.LastLoginAt == nil {
		t.Errorf("the setup logs the administrator in, and that login was not recorded: %v", err)
	}
}

func TestSetupOnlyWorksOnce(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	// Many people at once: one of them is the administrator, and the others
	// create nobody.
	const people = 8
	results := make(chan error, people)
	for i := range people {
		go func() {
			_, err := f.Setup(ctx, "root@example.com"+strconv.Itoa(i), "", goodPassword, client)
			results <- err
		}()
	}
	created := 0
	for range people {
		if err := <-results; err == nil {
			created++
		} else {
			wantError(t, err, http.StatusConflict, "setup.completed")
		}
	}
	if count, err := f.store.CountUsers(ctx); err != nil || created != 1 || count != 1 {
		t.Fatalf("%d setups worked, and the panel has %d users (%v)", created, count, err)
	}
	_ = f.store.Close()

	// A restart does not open it again.
	again := openFixture(t, f.dataDir, f.clock, f.logs)
	if required, err := again.SetupRequired(ctx); err != nil || required {
		t.Errorf("after a restart, required = %v, %v", required, err)
	}
	_, err := again.Setup(ctx, "intruder@example.com", "", goodPassword, client)
	wantError(t, err, http.StatusConflict, "setup.completed")
}

// A panel that nobody finished to install does not wait forever on the Internet.
func TestTheSetupClosesByItself(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	f.clock.Advance(SetupWindow - time.Second)
	if f.SetupClosed() {
		t.Error("the setup closed before its time")
	}
	f.clock.Advance(time.Second)
	if required, err := f.SetupRequired(ctx); err != nil || !required || !f.SetupClosed() {
		t.Errorf("required = %v, %v, closed = %v", required, err, f.SetupClosed())
	}
	_, err := f.Setup(ctx, "intruder@example.com", "", goodPassword, client)
	wantError(t, err, http.StatusConflict, "setup.closed")
	if count, err := f.store.CountUsers(ctx); err != nil || count != 0 {
		t.Fatalf("the panel has %d users (%v)", count, err)
	}
	_ = f.store.Close()

	// Who has the server starts it again, and it has the same time.
	again := openFixture(t, f.dataDir, f.clock, f.logs)
	if again.SetupClosed() {
		t.Error("a restart did not open the setup")
	}
	if _, err := again.Setup(ctx, "root@example.com", "", goodPassword, client); err != nil {
		t.Fatal(err)
	}
	// With an administrator, the reason is another one.
	f.clock.Advance(SetupWindow)
	_, err = again.Setup(ctx, "intruder@example.com", "", goodPassword, client)
	wantError(t, err, http.StatusConflict, "setup.completed")
}

func TestLogin(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	ana := f.user(t, "ana@example.com", rbac.Operator)

	login, err := f.Login(ctx, "  ANA@Example.com ", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}
	if login.User.ID != ana.ID || len(login.Token) != 43 || !login.ExpiresAt.Equal(f.clock.Now().Add(AbsoluteTimeout)) {
		t.Errorf("unexpected login: user %d, token of %d characters, until %v", login.User.ID, len(login.Token), login.ExpiresAt)
	}
	stored, err := f.store.User(ctx, ana.ID)
	if err != nil || stored.LastLoginAt == nil {
		t.Errorf("the login was not recorded: %v", err)
	}
	if _, _, err := f.store.SessionWithUser(ctx, []byte(login.Token)); !errors.Is(err, store.ErrNotFound) {
		t.Error("the database has the token of the session, and not only its hash")
	}
	if session, _, err := f.store.SessionWithUser(ctx, hashToken(login.Token)); err != nil || len(login.Key) != 43 || login.Key == login.Token ||
		bytes.Contains(session.KeyHash, []byte(login.Key)) || !bytes.Equal(session.KeyHash, hashToken(login.Key)) {
		t.Errorf("the database has the key of the session, and not only its hash: %v", err)
	}

	cookie := f.Cookie(login)
	if cookie.Name != cookieName || cookie.Value != login.Token || cookie.Path != "/" || !cookie.Secure || !cookie.HttpOnly ||
		cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" || cookie.MaxAge != int(AbsoluteTimeout.Seconds()) {
		t.Errorf("unexpected cookie: %+v", cookie)
	}
}

func TestAFailedLoginSaysNothingAboutWhy(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.user(t, "ana@example.com", rbac.Operator)
	disabled := f.user(t, "old@example.com", rbac.Viewer)
	off := true
	if _, err := f.store.UpdateUser(ctx, disabled.ID, store.UserChange{Disabled: &off}); err != nil {
		t.Fatal(err)
	}

	var details []string
	for name, attempt := range map[string][2]string{
		"wrong password": {"ana@example.com", "not the password at all"},
		"unknown user":   {"nobody", goodPassword},
		"disabled user":  {"old", goodPassword},
		"empty":          {"", ""},
		"huge password":  {"ana@example.com", strings.Repeat("a", 5000)},
	} {
		_, err := f.Login(ctx, attempt[0], attempt[1], "", Client{Remote: "192.0.2." + name[:1]})
		details = append(details, wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials").Detail)
	}
	for _, detail := range details {
		if detail != details[0] {
			t.Errorf("the failures have different answers: %q", details)
		}
	}
}

func TestTheLogNeverHasPasswordsTokensOrTypedNames(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.user(t, "ana@example.com", rbac.Admin)

	// People type their password in the field of the email.
	_, _ = f.Login(ctx, "hunter2-typed-in-the-wrong-field", "wrong-password-value", "", client)
	_, _ = f.Login(ctx, "ana@example.com", "another-wrong-password", "", client)
	login, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}
	logs := f.logs.String()
	for _, secret := range []string{"hunter2", "wrong-password-value", "another-wrong-password", goodPassword, login.Token, login.Key} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log has %q", secret)
		}
	}
	for _, event := range []string{"event=login.failure", "event=login.success", "user=ana@example.com", `reason="unknown user"`} {
		if !strings.Contains(logs, event) {
			t.Errorf("the log has no %s:\n%s", event, logs)
		}
	}
}

func TestRepeatedFailedLoginsHaveToWait(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.user(t, "ana@example.com", rbac.Admin)

	for range 5 {
		_, err := f.Login(ctx, "ana@example.com", "not the password at all", "", client)
		wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	}
	// The sixth failure starts the wait, and then the right password waits too.
	_, _ = f.Login(ctx, "ana@example.com", "not the password at all", "", client)
	_, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
	refused := wantError(t, err, http.StatusTooManyRequests, "auth.throttled")
	if refused.Header.Get("Retry-After") != "30" {
		t.Errorf("Retry-After = %q", refused.Header.Get("Retry-After"))
	}

	// From another address, the same account still works.
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, "", Client{Remote: "198.51.100.9"}); err != nil {
		t.Errorf("the account was locked for everybody: %v", err)
	}

	f.clock.Advance(31 * time.Second)
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, "", client); err != nil {
		t.Fatalf("the wait did not end: %v", err)
	}
	// A success forgets the failures.
	for range 5 {
		_, _ = f.Login(ctx, "ana@example.com", "not the password at all", "", client)
	}
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, "", client); err != nil {
		t.Errorf("the failures of before the success still count: %v", err)
	}
}

// Many logins at once must not try more passwords than the same ones in a
// row.
func TestFailedLoginsAtOnceHaveToWaitToo(t *testing.T) {
	f := newFixture(t)
	user := f.user(t, "ana@example.com", rbac.Viewer)
	var group sync.WaitGroup
	start := make(chan struct{})
	for range 60 {
		group.Go(func() {
			<-start
			if _, err := f.Login(context.Background(), "ana@example.com", "not the password", "", client); err == nil {
				t.Error("a wrong password was accepted")
			}
		})
	}
	close(start)
	group.Wait()
	if tried := strings.Count(f.logs.String(), "event=login.failure"); tried != 6 {
		t.Errorf("%d passwords were checked, want 6", tried)
	}

	// The same for who already has a session.
	f = newFixture(t)
	user = f.user(t, "ana@example.com", rbac.Viewer)
	ctx := WithPrincipal(context.Background(), &Principal{UserID: user.ID, Email: "ana@example.com", Roles: here(rbac.Viewer)})
	for range 60 {
		group.Go(func() {
			if _, err := f.ChangePassword(ctx, "not the password", "another good password", client); err == nil {
				t.Error("a wrong password was accepted")
			}
		})
	}
	group.Wait()
	if tried := strings.Count(f.logs.String(), "event=password.check_failed"); tried != 6 {
		t.Errorf("%d passwords were checked, want 6", tried)
	}
}

func TestOneAddressCannotTryManyAccounts(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.user(t, "ana@example.com", rbac.Admin)
	names := []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"}
	for attempt := range 21 {
		_, _ = f.Login(ctx, names[attempt%len(names)]+"x", "not the password at all", "", client)
	}
	_, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
	wantError(t, err, http.StatusTooManyRequests, "auth.throttled")
}

// request is what a page of the panel sends with a session, or without one.
func (f *fixture) request(login *Login) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/anything", nil)
	r.RemoteAddr = "192.0.2.7:5555"
	if login != nil {
		r.AddCookie(f.Cookie(login))
		r.Header.Set(KeyHeader, login.Key)
	}
	return r
}

func operation(permission string) *spec.Operation {
	return &spec.Operation{ID: "things.do", Permission: permission}
}

func TestAuthorize(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.user(t, "viewer@example.com", rbac.Viewer)
	login, err := f.Login(ctx, "viewer@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}

	// A public operation needs nothing, and it gets no user.
	if authorized, err := f.Authorize(f.request(nil), operation(spec.Public)); err != nil || authorized != nil {
		t.Errorf("public: ctx = %v, err = %v", authorized, err)
	}

	// Without a session, nothing else answers.
	for _, permission := range []string{spec.Authenticated, string(rbac.ResourcesRead), string(rbac.UsersManage), "a permission that does not exist"} {
		_, err := f.Authorize(f.request(nil), operation(permission))
		refused := wantError(t, err, http.StatusUnauthorized, "auth.required")
		if refused.Header.Get("Set-Cookie") != "" {
			t.Error("a request without a cookie was told to delete one")
		}
	}

	// A cookie that is not a session is refused, and the browser is told to forget it.
	_, err = f.Authorize(f.request(&Login{Token: "not-a-session", Key: login.Key}), operation(spec.Authenticated))
	refused := wantError(t, err, http.StatusUnauthorized, "auth.required")
	if set := refused.Header.Get("Set-Cookie"); !strings.Contains(set, cookieName+"=;") || !strings.Contains(set, "Max-Age=0") {
		t.Errorf("Set-Cookie = %q", set)
	}

	// With a session, the role decides.
	authorized, err := f.Authorize(f.request(login), operation(string(rbac.ResourcesRead)))
	if err != nil {
		t.Fatal(err)
	}
	principal := PrincipalFrom(authorized)
	if principal == nil || principal.Email != "viewer@example.com" || principal.Admin || principal.Roles[store.LocalServer] != rbac.Viewer || !principal.Can(rbac.ResourcesRead) || principal.Can(rbac.UsersManage) {
		t.Errorf("unexpected principal: %+v", principal)
	}
	if _, err := f.Authorize(f.request(login), operation(spec.Authenticated)); err != nil {
		t.Errorf("an operation for any user refused a viewer: %v", err)
	}
	for _, permission := range []string{string(rbac.UsersManage), string(rbac.ContainersExec), "a permission that does not exist", ""} {
		_, err := f.Authorize(f.request(login), operation(permission))
		wantError(t, err, http.StatusForbidden, "auth.forbidden")
	}
	if !strings.Contains(f.logs.String(), "event=access.denied") {
		t.Error("a refused request is not in the log")
	}
	if PrincipalFrom(context.Background()) != nil || (*Principal)(nil).Can(rbac.ResourcesRead) {
		t.Error("a request without a user has permissions")
	}
}

// A browser sends the cookie of the session to every port of the server, and
// so to other applications. They do not have its key.
func TestASessionNeedsItsTwoHalves(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	user := f.user(t, "ana@example.com", rbac.Admin)
	login, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func(r *http.Request){
		"no key":                     func(r *http.Request) { r.Header.Del(KeyHeader) },
		"an empty key":               func(r *http.Request) { r.Header.Set(KeyHeader, "") },
		"the key of another session": func(r *http.Request) { r.Header.Set(KeyHeader, other.Key) },
		"the token as the key":       func(r *http.Request) { r.Header.Set(KeyHeader, login.Token) },
		"a protocol that is no key": func(r *http.Request) {
			r.Header.Del(KeyHeader)
			r.Header.Set("Sec-WebSocket-Protocol", "opendeploy.terminal, "+login.Key)
		},
	} {
		r := f.request(login)
		change(r)
		_, err := f.Authorize(r, operation(spec.Authenticated))
		refused := wantError(t, err, http.StatusUnauthorized, "auth.required")
		// Another application must not be able to close the sessions either.
		if set := refused.Header.Get("Set-Cookie"); set != "" {
			t.Errorf("%s: the browser was told to forget the session: %s", name, set)
		}
	}
	if !strings.Contains(f.logs.String(), "event=session.without_key user=ana@example.com remote=192.0.2.7") {
		t.Errorf("a cookie without its key is not in the log: %s", f.logs)
	}

	keyOnly := f.request(login)
	keyOnly.Header.Del("Cookie")
	_, err = f.Authorize(keyOnly, operation(spec.Authenticated))
	wantError(t, err, http.StatusUnauthorized, "auth.required")

	// A WebSocket has no headers of the page, so the key is one of the
	// protocols that it offers.
	socket := f.request(login)
	socket.Header.Del(KeyHeader)
	socket.Header.Set("Sec-WebSocket-Protocol", "opendeploy.terminal, "+KeyProtocol+login.Key)
	for name, r := range map[string]*http.Request{"a request": f.request(login), "a WebSocket": socket} {
		if _, err := f.Authorize(r, operation(spec.Authenticated)); err != nil {
			t.Errorf("%s with the two halves: %v", name, err)
		}
	}
	if count, _ := f.store.CountSessions(ctx, user.ID); count != 2 {
		t.Errorf("%d sessions are left, want 2", count)
	}
}

func TestSessionsEnd(t *testing.T) {
	ctx := context.Background()
	open := func(t *testing.T) (*fixture, store.User, *Login) {
		f := newFixture(t)
		user := f.user(t, "ana@example.com", rbac.Operator)
		login, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
		if err != nil {
			t.Fatal(err)
		}
		return f, user, login
	}
	check := func(t *testing.T, f *fixture, login *Login) error {
		t.Helper()
		_, err := f.Authorize(f.request(login), operation(spec.Authenticated))
		return err
	}

	t.Run("a session in use stays open until its limit", func(t *testing.T) {
		f, user, login := open(t)
		for elapsed := time.Duration(0); elapsed < AbsoluteTimeout-time.Hour; elapsed += 6 * time.Hour {
			if err := check(t, f, login); err != nil {
				t.Fatalf("after %v: %v", elapsed, err)
			}
			f.clock.Advance(6 * time.Hour)
		}
		f.clock.Advance(time.Hour)
		wantError(t, check(t, f, login), http.StatusUnauthorized, "auth.required")
		if count, _ := f.store.CountSessions(ctx, user.ID); count != 0 {
			t.Error("a session that ended is still in the database")
		}
	})

	t.Run("a session that nobody uses ends", func(t *testing.T) {
		f, _, login := open(t)
		f.clock.Advance(IdleTimeout - time.Minute)
		if err := check(t, f, login); err != nil {
			t.Fatalf("just before the limit: %v", err)
		}
		f.clock.Advance(IdleTimeout)
		wantError(t, check(t, f, login), http.StatusUnauthorized, "auth.required")
	})

	t.Run("a disabled user loses its session", func(t *testing.T) {
		f, user, login := open(t)
		off := true
		if _, err := f.store.UpdateUser(ctx, user.ID, store.UserChange{Disabled: &off}); err != nil {
			t.Fatal(err)
		}
		wantError(t, check(t, f, login), http.StatusUnauthorized, "auth.required")
	})

	t.Run("a change of role applies to the next request", func(t *testing.T) {
		f, user, login := open(t)
		role := map[int64]string{store.LocalServer: "viewer"}
		if _, err := f.store.UpdateUser(ctx, user.ID, store.UserChange{Roles: role}); err != nil {
			t.Fatal(err)
		}
		_, err := f.Authorize(f.request(login), operation(string(rbac.ResourcesWrite)))
		wantError(t, err, http.StatusForbidden, "auth.forbidden")
	})

	t.Run("logout ends the session", func(t *testing.T) {
		f, _, login := open(t)
		authorized, err := f.Authorize(f.request(login), operation(spec.Authenticated))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Logout(authorized); err != nil {
			t.Fatal(err)
		}
		wantError(t, check(t, f, login), http.StatusUnauthorized, "auth.required")
		if expired := f.ExpiredCookie(); expired.MaxAge >= 0 || expired.Value != "" || expired.Name != cookieName {
			t.Errorf("unexpected cookie: %+v", expired)
		}
	})

	t.Run("old sessions are deleted", func(t *testing.T) {
		f, user, _ := open(t)
		f.clock.Advance(IdleTimeout + time.Minute)
		if err := f.CleanSessions(ctx); err != nil {
			t.Fatal(err)
		}
		if count, _ := f.store.CountSessions(ctx, user.ID); count != 0 {
			t.Errorf("%d sessions are left", count)
		}
	})
}

// TestEachServerHasItsRole gives a user a different role on two servers, and
// none on a third one.
func TestEachServerHasItsRole(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	var ids []int64
	for _, name := range []string{"shop", "bank"} {
		server, err := f.store.CreateServer(ctx, store.Server{Name: name, Address: name + ".example.com", Port: 22, Username: "root", HostKey: "k"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, server.ID)
	}
	shop, bank := ids[0], ids[1]
	if _, err := f.createUser(ctx, NewUser{Email: "ana@example.com", Password: goodPassword, Roles: map[int64]rbac.Role{store.LocalServer: rbac.Viewer, shop: rbac.Operator}}, false); err != nil {
		t.Fatal(err)
	}
	f.user(t, "root@example.com", rbac.Admin)
	login := func(email string) *Login {
		login, err := f.Login(ctx, email, goodPassword, "", client)
		if err != nil {
			t.Fatal(err)
		}
		return login
	}
	ana, root := login("ana@example.com"), login("root@example.com")

	ask := func(login *Login, server, permission string) (context.Context, error) {
		r := f.request(login)
		r.SetPathValue(ServerParam, server)
		op := operation(permission)
		op.Path = "/servers/{server}/things"
		return f.Authorize(r, op)
	}
	read, write, manage := string(rbac.ResourcesRead), string(rbac.ResourcesWrite), string(rbac.ServersManage)
	for _, tc := range []struct {
		login      *Login
		server     int64
		permission string
		want       string
	}{
		{ana, store.LocalServer, read, ""},
		{ana, store.LocalServer, write, "auth.forbidden"},
		{ana, shop, write, ""},
		{ana, shop, manage, "auth.forbidden"},
		{ana, shop, string(rbac.HostAccess), "auth.forbidden"},
		{ana, bank, read, "server.not_found"},
		{ana, bank, spec.Authenticated, "server.not_found"},
		{ana, bank, manage, "server.not_found"},
		{ana, 99, read, "server.not_found"},
		{root, bank, write, ""},
		{root, bank, manage, ""},
	} {
		authorized, err := ask(tc.login, strconv.FormatInt(tc.server, 10), tc.permission)
		var refused *spec.Error
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s on %d: %v", tc.permission, tc.server, err)
		case tc.want == "" && PrincipalFrom(authorized).Server != tc.server:
			t.Errorf("%s on %d: the user is on %d", tc.permission, tc.server, PrincipalFrom(authorized).Server)
		case tc.want != "" && (!errors.As(err, &refused) || refused.Code != tc.want):
			t.Errorf("%s on %d: %v, want %s", tc.permission, tc.server, err, tc.want)
		}
	}
	for _, server := range []string{"", "0", "-1", "shop", "1 ", "01x", "99999999999999999999"} {
		if _, err := ask(root, server, read); err == nil {
			t.Errorf("the server %q was accepted", server)
		}
	}

	// What is about no server needs the permission on some of them.
	if _, err := f.Authorize(f.request(ana), operation(string(rbac.SecretsRead))); err != nil {
		t.Errorf("an operator of a server cannot see the templates: %v", err)
	}
	if _, err := f.Authorize(f.request(ana), operation(string(rbac.TemplatesManage))); err == nil {
		t.Error("an operator of a server manages the panel")
	}

	// A stream of a server ends when the user loses the role there, and not
	// when it changes on another one.
	stream, err := ask(ana, strconv.FormatInt(shop, 10), read)
	if err != nil {
		t.Fatal(err)
	}
	id := PrincipalFrom(stream).UserID
	for _, tc := range []struct {
		roles map[int64]string
		want  bool
	}{
		{map[int64]string{shop: "operator"}, true},
		{map[int64]string{shop: "viewer", bank: "viewer"}, true},
		{map[int64]string{bank: "operator"}, false},
	} {
		if _, err := f.store.UpdateUser(ctx, id, store.UserChange{Roles: tc.roles}); err != nil {
			t.Fatal(err)
		}
		if got := f.SessionAlive(stream, read); got != tc.want {
			t.Errorf("with the roles %v, the stream is alive: %v", tc.roles, got)
		}
	}
	if f.SessionAlive(stream, spec.Authenticated) {
		t.Error("a stream of a server is alive for who does not see it")
	}
}

func TestAStreamAsksWhetherItsSessionIsStillValid(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	user := f.user(t, "ana@example.com", rbac.Operator)
	login, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := f.Authorize(f.request(login), operation(string(rbac.ResourcesWrite)))
	if err != nil {
		t.Fatal(err)
	}
	write, read := string(rbac.ResourcesWrite), string(rbac.ResourcesRead)

	if !f.SessionAlive(stream, write) || !f.SessionAlive(stream, spec.Authenticated) {
		t.Fatal("a valid session is not alive")
	}
	if f.SessionAlive(stream, string(rbac.UsersManage)) || f.SessionAlive(context.Background(), read) {
		t.Error("a session is alive for a permission that it does not have, or without a user")
	}

	// A stream that stays open keeps its session in use, until its limit.
	f.clock.Advance(IdleTimeout + time.Hour)
	if !f.SessionAlive(stream, write) {
		t.Error("an open stream let its own session end for lack of use")
	}

	// A change of role applies to the streams that are already open.
	role := map[int64]string{store.LocalServer: "viewer"}
	if _, err := f.store.UpdateUser(ctx, user.ID, store.UserChange{Roles: role}); err != nil {
		t.Fatal(err)
	}
	if f.SessionAlive(stream, write) || !f.SessionAlive(stream, read) {
		t.Error("a stream kept the permission that its user lost")
	}

	off := true
	if _, err := f.store.UpdateUser(ctx, user.ID, store.UserChange{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	if f.SessionAlive(stream, read) {
		t.Error("the stream of a disabled user is still alive")
	}

	other := f.user(t, "bob@example.com", rbac.Viewer)
	login, err = f.Login(ctx, "bob@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}
	stream, err = f.Authorize(f.request(login), operation(read))
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(AbsoluteTimeout + time.Minute)
	if f.SessionAlive(stream, read) {
		t.Error("a stream outlived the limit of its session")
	}
	if _, err := f.store.DeleteUserSessions(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if f.SessionAlive(stream, read) {
		t.Error("a stream is alive after its session was deleted")
	}
}

func TestCreateUser(t *testing.T) {
	f := newFixture(t)
	admin := f.as(t, f.user(t, "root@example.com", rbac.Admin))

	created, err := f.CreateUser(admin, NewUser{Email: " Bob.Smith@Example.com ", DisplayName: " Bob ", Password: goodPassword, Roles: here(rbac.Viewer)})
	if err != nil {
		t.Fatal(err)
	}
	if created.Email != "bob.smith@example.com" || created.DisplayName != "Bob" || created.Admin || created.Roles[store.LocalServer] != "viewer" || created.PasswordHash == goodPassword {
		t.Errorf("unexpected user: %+v", created)
	}

	_, err = f.CreateUser(admin, NewUser{Email: " BOB.SMITH@Example.com ", Password: goodPassword, Roles: here(rbac.Viewer)})
	wantError(t, err, http.StatusConflict, "user.email_taken")

	for _, email := range []string{
		"", "ana", "ana@", "@example.com", "ana@@example.com", "ana@example..com", "ana@-example.com", "ana@example.com.", ".ana@example.com", "ana.@example.com", "a na@example.com",
		"ñandú@example.com", "ana;b@example.com", "Ana <ana@example.com>", "ana@example.com,bob@example.com", "ana@example.com\r\nbcc: x@example.com", strings.Repeat("a", 243) + "@example.com",
	} {
		_, err := f.CreateUser(admin, NewUser{Email: email, Password: goodPassword, Roles: here(rbac.Viewer)})
		wantField(t, err, "email", "invalid_format")
	}
	_, err = f.CreateUser(admin, NewUser{Email: "carol@example.com", Password: goodPassword, Roles: here("root")})
	wantField(t, err, "roles", "not_allowed")
	_, err = f.CreateUser(admin, NewUser{Email: "carol@example.com", Password: goodPassword, Roles: here(rbac.Admin)})
	wantField(t, err, "roles", "not_allowed")
	_, err = f.CreateUser(admin, NewUser{Email: "carol@example.com", Password: goodPassword, Admin: true, Roles: here(rbac.Viewer)})
	wantField(t, err, "roles", "not_allowed")
	_, err = f.CreateUser(admin, NewUser{Email: "carol@example.com", Password: goodPassword, Roles: map[int64]rbac.Role{9: rbac.Viewer}})
	wantError(t, err, http.StatusNotFound, "server.not_found")
	_, err = f.CreateUser(admin, NewUser{Email: "carol@example.com", Password: "carol", Roles: here(rbac.Viewer)})
	wantField(t, err, "password", PasswordTooShort)
	_, err = f.CreateUser(admin, NewUser{Email: "carolcarolcarol@example.com", Password: "CarolCarolCarol", Roles: here(rbac.Viewer)})
	wantField(t, err, "password", PasswordIsTheEmail)
	_, err = f.CreateUser(admin, NewUser{Email: "carol@example.com", DisplayName: strings.Repeat("x", 65), Password: goodPassword, Roles: here(rbac.Viewer)})
	wantField(t, err, "displayName", "invalid_format")
	_, err = f.CreateUser(admin, NewUser{Email: "carol@example.com", DisplayName: "Line\nbreak", Password: goodPassword, Roles: here(rbac.Viewer)})
	wantField(t, err, "displayName", "invalid_format")

	if !strings.Contains(f.logs.String(), "event=user.created") || !strings.Contains(f.logs.String(), "by=root") {
		t.Error("creating a user is not in the log")
	}
}

func TestUpdateUser(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	root := f.user(t, "root@example.com", rbac.Admin)
	admin := f.as(t, root)
	bob := f.user(t, "bob@example.com", rbac.Viewer)
	if _, err := f.Login(ctx, "bob@example.com", goodPassword, "", client); err != nil {
		t.Fatal(err)
	}

	// A change of name keeps the sessions.
	name := "Robert"
	updated, err := f.UpdateUser(admin, bob.ID, UserChange{DisplayName: &name})
	if err != nil || updated.DisplayName != "Robert" {
		t.Fatalf("user = %+v, err = %v", updated, err)
	}
	if count, _ := f.store.CountSessions(ctx, bob.ID); count != 1 {
		t.Errorf("a change of name ended the sessions: %d left", count)
	}

	// A change of role ends them.
	if updated, err = f.UpdateUser(admin, bob.ID, UserChange{Roles: here(rbac.Operator)}); err != nil || updated.Roles[store.LocalServer] != "operator" {
		t.Fatalf("user = %+v, err = %v", updated, err)
	}
	if count, _ := f.store.CountSessions(ctx, bob.ID); count != 0 {
		t.Errorf("a change of role kept %d sessions", count)
	}

	// Disabling a user ends them too, and the user cannot log in.
	if _, err := f.Login(ctx, "bob@example.com", goodPassword, "", client); err != nil {
		t.Fatal(err)
	}
	off, on := true, false
	if _, err := f.UpdateUser(admin, bob.ID, UserChange{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	if count, _ := f.store.CountSessions(ctx, bob.ID); count != 0 {
		t.Errorf("a disabled user kept %d sessions", count)
	}
	_, err = f.Login(ctx, "bob@example.com", goodPassword, "", client)
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	if _, err := f.UpdateUser(admin, bob.ID, UserChange{Disabled: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Login(ctx, "bob@example.com", goodPassword, "", client); err != nil {
		t.Errorf("an enabled user cannot log in: %v", err)
	}

	_, err = f.UpdateUser(admin, bob.ID, UserChange{Roles: here("root")})
	wantField(t, err, "roles", "not_allowed")
	_, err = f.UpdateUser(admin, bob.ID, UserChange{Roles: map[int64]rbac.Role{9: rbac.Viewer}})
	wantError(t, err, http.StatusNotFound, "server.not_found")
	_, err = f.UpdateUser(admin, root.ID, UserChange{Roles: here(rbac.Viewer)})
	wantField(t, err, "roles", "not_allowed")
	_, err = f.UpdateUser(admin, 9999, UserChange{DisplayName: &name})
	wantError(t, err, http.StatusNotFound, "user.not_found")

	// Nobody changes its own role or disables itself.
	no := false
	_, err = f.UpdateUser(admin, root.ID, UserChange{Admin: &no, Roles: here(rbac.Viewer)})
	wantError(t, err, http.StatusConflict, "user.self_change")
	_, err = f.UpdateUser(admin, root.ID, UserChange{Disabled: &off})
	wantError(t, err, http.StatusConflict, "user.self_change")
	if _, err := f.UpdateUser(admin, root.ID, UserChange{DisplayName: &name}); err != nil {
		t.Errorf("an administrator cannot change its own name: %v", err)
	}
	same := true
	if _, err := f.UpdateUser(admin, root.ID, UserChange{Admin: &same, Roles: map[int64]rbac.Role{}, Disabled: &on}); err != nil {
		t.Errorf("a change that changes nothing was refused: %v", err)
	}
}

func TestThePanelKeepsAnAdministrator(t *testing.T) {
	f := newFixture(t)
	root := f.user(t, "root@example.com", rbac.Admin)
	second := f.user(t, "second@example.com", rbac.Admin)
	asSecond := f.as(t, second)

	// The second administrator removes the first one, and is then the last.
	if err := f.DeleteUser(asSecond, root.ID); err != nil {
		t.Fatal(err)
	}
	third := f.user(t, "third@example.com", rbac.Viewer)
	asThird := WithPrincipal(context.Background(), &Principal{UserID: third.ID, Email: "third@example.com", Admin: true})
	no, off := false, true
	_, err := f.UpdateUser(asThird, second.ID, UserChange{Admin: &no})
	wantError(t, err, http.StatusConflict, "user.last_admin")
	_, err = f.UpdateUser(asThird, second.ID, UserChange{Disabled: &off})
	wantError(t, err, http.StatusConflict, "user.last_admin")
	wantError(t, f.DeleteUser(asThird, second.ID), http.StatusConflict, "user.last_admin")
}

func TestDeleteUser(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	root := f.user(t, "root@example.com", rbac.Admin)
	admin := f.as(t, root)
	bob := f.user(t, "bob@example.com", rbac.Viewer)
	if _, err := f.Login(ctx, "bob@example.com", goodPassword, "", client); err != nil {
		t.Fatal(err)
	}

	wantError(t, f.DeleteUser(admin, root.ID), http.StatusConflict, "user.self_delete")
	wantError(t, f.DeleteUser(admin, 9999), http.StatusNotFound, "user.not_found")
	if err := f.DeleteUser(admin, bob.ID); err != nil {
		t.Fatal(err)
	}
	if count, _ := f.store.CountSessions(ctx, bob.ID); count != 0 {
		t.Error("a deleted user kept a session")
	}
	_, err := f.Login(ctx, "bob@example.com", goodPassword, "", client)
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
}

// A user of before v1.0.0 has a name, and enters with it until somebody writes
// its address.
func TestTheEmailOfAUser(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	hash, err := f.hasher.Hash(ctx, goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	old, err := f.store.CreateUser(ctx, store.NewUser{Email: "ana", PasswordHash: hash, Roles: map[int64]string{store.LocalServer: "viewer"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Login(ctx, "Ana", goodPassword, "", client); err != nil {
		t.Fatalf("a user of before cannot enter: %v", err)
	}
	ana, admin := f.as(t, old), f.as(t, f.user(t, "root@example.com", rbac.Admin))

	_, err = f.ChangeEmail(ana, "not my password, sorry", "ana@example.com", client)
	wantField(t, err, "currentPassword", "wrong")
	_, err = f.ChangeEmail(ana, goodPassword, "ana at example.com", client)
	wantField(t, err, "email", "invalid_format")
	_, err = f.ChangeEmail(ana, goodPassword, "ROOT@example.com", client)
	wantError(t, err, http.StatusConflict, "user.email_taken")
	changed, err := f.ChangeEmail(ana, goodPassword, " Ana@Example.com ", client)
	if err != nil || changed.Email != "ana@example.com" {
		t.Fatalf("the new address: %+v, %v", changed, err)
	}
	if !f.SessionAlive(ana, spec.Authenticated) {
		t.Error("the session ended")
	}
	_, err = f.Login(ctx, "ana", goodPassword, "", client)
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, "", client); err != nil {
		t.Fatal(err)
	}

	// An administrator writes the one of others. What stays the same is not
	// checked, so a user of before can change without it.
	next, name, same := "ana.p@example.com", "Ana", "ana.p@example.com"
	if changed, err = f.UpdateUser(admin, old.ID, UserChange{Email: &next}); err != nil || changed.Email != next || changed.Roles[store.LocalServer] != "viewer" {
		t.Errorf("by an administrator: %+v, %v", changed, err)
	}
	if changed, err = f.UpdateUser(admin, old.ID, UserChange{Email: &same, DisplayName: &name}); err != nil || changed.DisplayName != name {
		t.Errorf("the same address: %+v, %v", changed, err)
	}
	taken := "root@example.com"
	_, err = f.UpdateUser(admin, old.ID, UserChange{Email: &taken})
	wantError(t, err, http.StatusConflict, "user.email_taken")
}

func TestSetUserPassword(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := f.as(t, f.user(t, "root@example.com", rbac.Admin))
	bob := f.user(t, "bob@example.com", rbac.Viewer)
	if _, err := f.Login(ctx, "bob@example.com", goodPassword, "", client); err != nil {
		t.Fatal(err)
	}

	wantField(t, f.SetUserPassword(admin, bob.ID, "short"), "password", PasswordTooShort)
	wantError(t, f.SetUserPassword(admin, 9999, "another good password"), http.StatusNotFound, "user.not_found")
	if err := f.SetUserPassword(admin, bob.ID, "another good password"); err != nil {
		t.Fatal(err)
	}
	if count, _ := f.store.CountSessions(ctx, bob.ID); count != 0 {
		t.Error("the sessions of before the new password are still open")
	}
	_, err := f.Login(ctx, "bob@example.com", goodPassword, "", client)
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	if _, err := f.Login(ctx, "bob@example.com", "another good password", "", client); err != nil {
		t.Errorf("the new password does not work: %v", err)
	}
}

func TestAccount(t *testing.T) {
	f := newFixture(t)
	ana := f.as(t, f.user(t, "ana@example.com", rbac.Viewer))

	account, err := f.Account(ana)
	if err != nil || account.Email != "ana@example.com" {
		t.Fatalf("account = %+v, err = %v", account, err)
	}
	name, locale, theme := "Ana María", "es", "dark"
	updated, err := f.UpdateAccount(ana, ProfileChange{DisplayName: &name, Locale: &locale, Theme: &theme})
	if err != nil || updated.DisplayName != name || updated.Locale != "es" || updated.Theme != "dark" || updated.Roles[store.LocalServer] != "viewer" {
		t.Fatalf("account = %+v, err = %v", updated, err)
	}
	follow := ""
	if updated, err = f.UpdateAccount(ana, ProfileChange{Locale: &follow}); err != nil || updated.Locale != "" || updated.Theme != "dark" {
		t.Errorf("account = %+v, err = %v", updated, err)
	}

	klingon, neon := "tlh", "neon"
	_, err = f.UpdateAccount(ana, ProfileChange{Locale: &klingon, Theme: &neon})
	wantField(t, err, "locale", "not_allowed")
	wantField(t, err, "theme", "not_allowed")

	_, err = f.Account(context.Background())
	wantError(t, err, http.StatusUnauthorized, "auth.required")
	_, err = f.UpdateAccount(context.Background(), ProfileChange{})
	wantError(t, err, http.StatusUnauthorized, "auth.required")
}

func TestChangePassword(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	user := f.user(t, "ana@example.com", rbac.Viewer)
	first, err := f.Login(ctx, "ana@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.Login(ctx, "ana@example.com", goodPassword, "", Client{Remote: "198.51.100.9"})
	if err != nil {
		t.Fatal(err)
	}
	ana, err := f.Authorize(f.request(first), operation(spec.Authenticated))
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.ChangePassword(ana, "not my password, sorry", "a brand new password", client)
	wantField(t, err, "currentPassword", "wrong")
	_, err = f.ChangePassword(ana, goodPassword, "short", client)
	wantField(t, err, "newPassword", PasswordTooShort)
	_, err = f.ChangePassword(ana, goodPassword, goodPassword, client)
	wantField(t, err, "newPassword", "unchanged")

	renewed, err := f.ChangePassword(ana, goodPassword, "a brand new password", client)
	if err != nil {
		t.Fatal(err)
	}
	// Every session of before is over, also the one of this browser, and a
	// new one replaces it.
	for name, login := range map[string]*Login{"this browser": first, "the other browser": other} {
		_, err := f.Authorize(f.request(login), operation(spec.Authenticated))
		if err == nil {
			t.Errorf("the session of %s survived the change of password", name)
		}
	}
	if _, err := f.Authorize(f.request(renewed), operation(spec.Authenticated)); err != nil {
		t.Errorf("the new session does not work: %v", err)
	}
	if count, _ := f.store.CountSessions(ctx, user.ID); count != 1 {
		t.Errorf("the user has %d sessions, want only the new one", count)
	}
	_, err = f.Login(ctx, "ana@example.com", goodPassword, "", client)
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	if _, err := f.Login(ctx, "ana@example.com", "a brand new password", "", client); err != nil {
		t.Errorf("the new password does not work: %v", err)
	}
}

func TestGuessingTheCurrentPasswordIsSlowedDown(t *testing.T) {
	f := newFixture(t)
	ana := f.as(t, f.user(t, "ana@example.com", rbac.Viewer))
	for range 6 {
		_, err := f.ChangePassword(ana, "not my password, sorry", "a brand new password", client)
		wantField(t, err, "currentPassword", "wrong")
	}
	_, err := f.ChangePassword(ana, goodPassword, "a brand new password", client)
	wantError(t, err, http.StatusTooManyRequests, "auth.throttled")
}

// Whoever took the session of somebody can have many addresses, and nobody else
// can make the user wait.
func TestGuessingTheCurrentPasswordFromManyAddresses(t *testing.T) {
	f := newFixture(t)
	ana, luis := f.as(t, f.user(t, "ana@example.com", rbac.Viewer)), f.as(t, f.user(t, "luis@example.com", rbac.Viewer))
	guess := func(who context.Context, password string, address int) error {
		_, err := f.ChangePassword(who, password, "a brand new password", Client{Remote: fmt.Sprintf("198.51.100.%d", address)})
		return err
	}
	for i := range 21 {
		wantField(t, guess(ana, "not my password, sorry", i+1), "currentPassword", "wrong")
	}
	wantError(t, guess(ana, goodPassword, 99), http.StatusTooManyRequests, "auth.throttled")
	if err := guess(luis, goodPassword, 1); err != nil {
		t.Errorf("another user: %v", err)
	}
}

func TestRecoverAccess(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	root := f.user(t, "root@example.com", rbac.Admin)
	f.user(t, "second@example.com", rbac.Admin)
	off := true
	if _, err := f.store.UpdateUser(ctx, root.ID, store.UserChange{Disabled: &off}); err != nil {
		t.Fatal(err)
	}

	password, _, err := f.RecoverAccess(ctx, " ROOT@example.com ")
	if err != nil {
		t.Fatal(err)
	}
	if CheckPassword(password, "root") != "" || strings.Contains(f.logs.String(), password) {
		t.Error("the new password is weak or it is in the log")
	}
	if _, err := f.Login(ctx, "root@example.com", password, "", client); err != nil {
		t.Errorf("the recovered user cannot log in: %v", err)
	}
	_, err = f.Login(ctx, "root@example.com", goodPassword, "", Client{Remote: "198.51.100.9"})
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")

	if _, _, err := f.RecoverAccess(ctx, "nobody@example.com"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestClientOf(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "[2001:db8::7]:4444"
	r.Header.Set("User-Agent", strings.Repeat("a", 500))
	r.Header.Set("X-Forwarded-For", "203.0.113.99")
	got := ClientOf(r)
	if got.Remote != "2001:db8::7" {
		t.Errorf("remote = %q: it must be the address of the connection, and not a header", got.Remote)
	}
	if len(got.UserAgent) != maxUserAgent {
		t.Errorf("the user agent has %d characters", len(got.UserAgent))
	}
}

// Hashing takes time, and a password can change in the meantime. Whoever
// changes it expects that the old one opens nothing any more.
func TestALoginInProgressDoesNotSurviveANewPassword(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := f.as(t, f.user(t, "root@example.com", rbac.Admin))
	count := 0
	for name, change := range map[string]func(store.User) error{
		"a new password": func(user store.User) error { return f.SetUserPassword(admin, user.ID, "another good password") },
		"disabled": func(user store.User) error {
			disabled := true
			_, err := f.UpdateUser(admin, user.ID, UserChange{Disabled: &disabled})
			return err
		},
		"deleted":   func(user store.User) error { return f.DeleteUser(admin, user.ID) },
		"recovered": func(user store.User) error { _, _, err := f.RecoverAccess(ctx, user.Email); return err },
	} {
		// This is the user that a login read before the change.
		count++
		user := f.user(t, fmt.Sprintf("bob%d@example.com", count), rbac.Operator)
		if err := change(user); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_, err := f.openSession(ctx, user, client)
		wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
		if count, _ := f.store.CountSessions(ctx, user.ID); count != 0 {
			t.Errorf("%s: the user has %d sessions", name, count)
		}
	}
}

// Whoever has an address of IPv6 usually has all the ones of its network.
func TestTheAddressesOfANetworkCountTogether(t *testing.T) {
	for remote, want := range map[string]string{
		"192.0.2.7":               "192.0.2.7",
		"::ffff:192.0.2.7":        "192.0.2.7",
		"2001:db8:1:2::7":         "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::9":    "2001:db8:1:2::/64",
		"2001:db8:1:3::7":         "2001:db8:1:3::/64",
		"fe80::1%eth0":            "fe80::/64",
		"something without order": "something without order",
	} {
		if got := (Client{Remote: remote}).network(); got != want {
			t.Errorf("the network of %s is %s, want %s", remote, got, want)
		}
	}

	ctx := context.Background()
	f := newFixture(t)
	f.user(t, "ana@example.com", rbac.Admin)
	from := func(i int) Client { return Client{Remote: fmt.Sprintf("2001:db8:1:2::%x", i+1)} }
	for i := range 6 {
		_, err := f.Login(ctx, "ana@example.com", "wrong password", "", from(i))
		wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	}
	_, err := f.Login(ctx, "ana@example.com", goodPassword, "", from(99))
	wantError(t, err, http.StatusTooManyRequests, "auth.throttled")
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, "", Client{Remote: "2001:db8:1:3::1"}); err != nil {
		t.Errorf("another network has to wait too: %v", err)
	}
}
