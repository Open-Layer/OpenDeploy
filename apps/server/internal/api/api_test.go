package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/backups"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/catalog"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/monitor"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/sandboxes"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/updates"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/upgrade"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
)

const testPassword = "correct horse battery staple"

// here is the start of the paths about the server of the panel.
const here = "/servers/1"

// panel is the API of a panel with its own database, as a start creates it.
type panel struct {
	t       *testing.T
	handler http.Handler
	reg     *spec.Registry
	access  *auth.Service
	store   *store.Store
	// engine is the Docker of the server of the panel, and away the one of
	// every other server.
	engine *dockertest.Fake
	away   *dockertest.Fake
	host   *hostinfo.Sampler
	logs   *logBuffer
}

func newPanel(t *testing.T, change ...func(deps *Dependencies)) *panel {
	t.Helper()
	dataDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(context.Background(), dataDir, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, _, err := secrets.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	access := auth.New(auth.Options{
		Store:      db,
		Logger:     logger,
		Box:        box,
		CookieName: SessionCookie,
		// The cost of the panel would make these tests take minutes.
		Hasher: auth.NewHasherWithCost(1, 64, 1),
	})
	engine := &dockertest.Fake{}
	// The metrics of the machine that runs the tests, taken often enough for
	// a test to see several samples.
	host := hostinfo.NewSampler(hostinfo.NewReader(dataDir), 10*time.Millisecond, 20)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	go host.Run(ctx)

	logs := &logBuffer{}
	events := slog.New(slog.NewTextHandler(logs, nil))
	images := registries.NewService(db, box)
	code := repositories.NewService(db, box, git.NewClient(nil))
	places := backups.NewPlaces(db, box)
	away := &dockertest.Fake{InfoValue: docker.Info{Version: "29.1.0"}}
	uploaded, err := uploads.New(filepath.Join(dataDir, "code"))
	if err != nil {
		t.Fatal(err)
	}
	machines, err := servers.New(ctx, servers.Options{
		Store: db, Box: box, Registries: images, Repositories: code, Builds: filepath.Join(dataDir, "builds"), Uploads: uploaded, Log: events, Engine: engine, Host: host, StackKey: []byte("a key"), Explain: ExplainStack, ExplainProxy: ExplainProxy, Places: places, ExplainBackup: ExplainBackup,
		Open:      func(docker.Door) (docker.Engine, error) { return away, nil },
		Installer: func() ([]byte, error) { return []byte("the script"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop()
		machines.Wait(5 * time.Second)
	})
	templates, err := catalog.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	network := &outside.Network{Allow: func(netip.AddrPort) bool { return true }}
	notices := notify.New(notify.Options{Store: db, Box: box, Log: events, Network: network})
	watch := monitor.New(monitor.Options{Store: db, Log: events, Machines: monitor.Machines(machines), Network: network, Notify: notices.Notify})
	versions := upgrade.New(upgrade.Options{
		Store: db, Engine: engine, Registries: images, Servers: machines, Image: servers.HostImage, Log: events, Version: "1.2.0", Every: time.Millisecond,
		Latest: func(context.Context) (string, error) { return "1.3.0", nil },
	})
	recorder := audit.New(db, events, func(r *http.Request) string { return auth.ClientOf(r).Remote })
	t.Cleanup(func() { checkFacts(t, recorder) })
	deps := Dependencies{Store: db, Auth: access, Servers: machines, Registries: images, Repositories: code, Places: places, Monitor: watch, Notify: notices, Catalog: templates, Projects: db, Updates: updates.New(updates.Options{Store: db, Registries: images, Log: events, Machines: updates.Machines(machines)}), Upgrade: versions, Sandboxes: sandboxes.New(images), Log: events, Audit: recorder}
	for _, apply := range change {
		apply(&deps)
	}
	reg := New(deps)
	return &panel{t: t, handler: reg.Handler(), reg: reg, access: access, store: db, engine: engine, away: away, host: host, logs: logs}
}

// fakeEngine is the engine of the tests.
type fakeEngine = dockertest.Fake

// logBuffer is the log of a test. Several goroutines write and read it.
type logBuffer struct {
	mu      sync.Mutex
	content bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.content.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.content.String()
}

type answer struct {
	*httptest.ResponseRecorder
}

func (a answer) decode(t *testing.T, target any) {
	t.Helper()
	if err := json.Unmarshal(a.Body.Bytes(), target); err != nil {
		t.Fatalf("the answer is not the expected JSON: %v; body: %s", err, a.Body)
	}
}

func (a answer) code(t *testing.T) string {
	t.Helper()
	var problem spec.Problem
	a.decode(t, &problem)
	return problem.Code
}

// caller is who sends a request: the two halves of its session.
type caller struct {
	cookie *http.Cookie
	key    string
	// token is an access token, in the place of the other two.
	token string
}

// sign adds the session to a request, as a page of the panel does. Nobody has
// no session.
func (c *caller) sign(r *http.Request) {
	if c != nil && c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	} else if c != nil {
		r.AddCookie(&http.Cookie{Name: c.cookie.Name, Value: c.cookie.Value})
		r.Header.Set(auth.KeyHeader, c.key)
	}
}

// caller returns the session that an answer starts.
func (a answer) caller(t *testing.T) *caller {
	t.Helper()
	var started NewSession
	a.decode(t, &started)
	cookie := a.sessionCookie()
	if cookie == nil || started.Key == "" {
		t.Fatalf("the answer starts no session: %d %s", a.Code, a.Body)
	}
	return &caller{cookie: cookie, key: started.Key}
}

// sessionCookie returns the cookie of the session that an answer sets.
func (a answer) sessionCookie() *http.Cookie {
	for _, cookie := range a.Result().Cookies() {
		if cookie.Name == SessionCookie {
			return cookie
		}
	}
	return nil
}

// do sends a request to the API. The body, when there is one, is sent as JSON.
func (p *panel) do(method, path string, body any, as *caller) answer {
	p.t.Helper()
	return p.doContext(context.Background(), method, path, body, as)
}

// doContext sends a request that ends with a context, as a browser that
// closes a stream.
func (p *panel) doContext(ctx context.Context, method, path string, body any, as *caller) answer {
	p.t.Helper()
	var reader io.Reader
	if body != nil {
		content, err := json.Marshal(body)
		if err != nil {
			p.t.Fatal(err)
		}
		reader = bytes.NewReader(content)
	}
	r := httptest.NewRequest(method, BasePath+path, reader).WithContext(ctx)
	r.RemoteAddr = "192.0.2.7:5555"
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	as.sign(r)
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	return answer{w}
}

// setup creates the first administrator and returns its session.
func (p *panel) setup() *caller {
	p.t.Helper()
	created := p.do("POST", "/setup", SetupRequest{Email: "root@example.com", DisplayName: "Root", Password: testPassword}, nil)
	if created.Code != http.StatusCreated {
		p.t.Fatalf("setup: %d %s", created.Code, created.Body)
	}
	return created.caller(p.t)
}

// member creates a user with a role on the server of the panel, or on the one of
// the call, and returns its session.
func (p *panel) member(admin *caller, username string, role rbac.Role, server ...int64) (User, *caller) {
	p.t.Helper()
	server = append(server, 1)
	created := p.do("POST", "/users", NewUser{Email: username + "@example.com", Password: testPassword, Roles: []ServerRole{{Server: server[0], Role: string(role)}}}, admin)
	if created.Code != http.StatusCreated {
		p.t.Fatalf("create %s: %d %s", username, created.Code, created.Body)
	}
	var user User
	created.decode(p.t, &user)
	login := p.do("POST", "/auth/login", LoginRequest{Email: username + "@example.com", Password: testPassword}, nil)
	if login.Code != http.StatusOK {
		p.t.Fatalf("login of %s: %d %s", username, login.Code, login.Body)
	}
	return user, login.caller(p.t)
}

func TestSetupLoginAndLogout(t *testing.T) {
	p := newPanel(t)

	var status Status
	p.do("GET", "/status", nil, nil).decode(t, &status)
	if !status.SetupRequired || status.SetupClosed {
		t.Fatal("a new panel does not ask for its first administrator")
	}

	root := p.setup()
	p.do("GET", "/status", nil, nil).decode(t, &status)
	if status.SetupRequired {
		t.Error("the panel still asks for its first administrator")
	}
	if again := p.do("POST", "/setup", SetupRequest{Email: "intruder@example.com", Password: testPassword}, nil); again.Code != http.StatusConflict || again.code(t) != "setup.completed" || again.sessionCookie() != nil {
		t.Errorf("a second first administrator: %d %s", again.Code, again.Body)
	}

	var session Session
	current := p.do("GET", "/auth/session", nil, root)
	current.decode(t, &session)
	if current.Code != http.StatusOK || session.User.Email != "root@example.com" || session.User.DisplayName != "Root" || !session.User.Admin || len(session.User.Roles) != 0 {
		t.Fatalf("unexpected session: %d %+v", current.Code, session)
	}
	if len(session.Permissions) != len(rbac.Permissions) || session.Theme != "system" || session.Locale != "" {
		t.Errorf("unexpected session: %+v", session)
	}

	out := p.do("POST", "/auth/logout", nil, root)
	if out.Code != http.StatusNoContent || out.sessionCookie() == nil || out.sessionCookie().MaxAge >= 0 {
		t.Errorf("logout: %d, cookie %+v", out.Code, out.sessionCookie())
	}
	if after := p.do("GET", "/auth/session", nil, root); after.Code != http.StatusUnauthorized || after.code(t) != "auth.required" {
		t.Errorf("the session works after the logout: %d %s", after.Code, after.Body)
	}

	if wrong := p.do("POST", "/auth/login", LoginRequest{Email: "root@example.com", Password: "not the password at all"}, nil); wrong.Code != http.StatusUnauthorized || wrong.code(t) != "auth.invalid_credentials" || wrong.sessionCookie() != nil {
		t.Errorf("a wrong password: %d %s", wrong.Code, wrong.Body)
	}
	login := p.do("POST", "/auth/login", LoginRequest{Email: "ROOT@EXAMPLE.COM", Password: testPassword}, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}
	if again := p.do("GET", "/auth/session", nil, login.caller(t)); again.Code != http.StatusOK {
		t.Errorf("the session of the login: %d %s", again.Code, again.Body)
	}
}

func TestTheSessionCookieIsProtected(t *testing.T) {
	p := newPanel(t)
	p.setup()
	login := p.do("POST", "/auth/login", LoginRequest{Email: "root@example.com", Password: testPassword}, nil)

	header := login.Header().Get("Set-Cookie")
	for _, want := range []string{"__Host-opendeploy_session=", "Path=/", "HttpOnly", "Secure", "SameSite=Strict", "Max-Age="} {
		if !strings.Contains(header, want) {
			t.Errorf("the cookie has no %q: %s", want, header)
		}
	}
	if strings.Contains(header, "Domain=") {
		t.Errorf("the cookie has a domain, which the __Host- prefix forbids: %s", header)
	}
	if strings.Contains(login.Body.String(), login.sessionCookie().Value) {
		t.Error("the body of the answer has the token of the session, where a script could read it")
	}
	if strings.Contains(header, login.caller(t).key) {
		t.Error("the cookies have the key of the session, and a browser sends them to other applications")
	}
}

// send calls an operation with placeholders in its path and an empty body.
// The request is good enough to reach the access control, which runs first.
func (p *panel) send(op *spec.Operation, as *caller) answer {
	path := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(strings.Replace(op.Path, onServer, here, 1), "999999")
	var body any
	if op.Method == http.MethodPost || op.Method == http.MethodPut || op.Method == http.MethodPatch {
		body = map[string]any{}
	}
	ctx := context.Background()
	if op.Kind() != spec.KindJSON {
		// A stream answers until its client goes away.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
	}
	return p.doContext(ctx, op.Method, path, body, as)
}

// TestEveryOperationIsGuarded goes through every operation of the API with
// every kind of caller. Nothing answers without a session unless it is
// public, and a role only reaches the operations of its permissions.
func TestEveryOperationIsGuarded(t *testing.T) {
	p := newPanel(t)
	callers := map[rbac.Role]*caller{rbac.Admin: p.setup()}
	_, callers[rbac.Operator] = p.member(callers[rbac.Admin], "operator", rbac.Operator)
	_, callers[rbac.Viewer] = p.member(callers[rbac.Admin], "viewer", rbac.Viewer)

	// The webhook has its own check: the signature of its secret.
	public := map[string]bool{"meta.health": true, "meta.status": true, "setup.create": true, "auth.login": true, "webhooks.receive": true}
	checked := 0
	for _, op := range p.reg.Operations() {
		if (op.Permission == spec.Public) != public[op.ID] {
			t.Errorf("%s: permission %q; the public operations are a short list that this test knows", op.ID, op.Permission)
		}
		if op.Permission != spec.Public && op.Permission != spec.Authenticated && !rbac.Permission(op.Permission).Valid() {
			t.Errorf("%s needs %q, which is not a permission of the roles", op.ID, op.Permission)
		}

		anonymous := p.send(op, nil)
		if op.Permission == spec.Public {
			if anonymous.Code == http.StatusUnauthorized || anonymous.Code == http.StatusForbidden {
				t.Errorf("%s is public and refused a request without a session: %d", op.ID, anonymous.Code)
			}
			continue
		}
		if anonymous.Code != http.StatusUnauthorized {
			t.Errorf("%s answered %d to a request without a session, want 401", op.ID, anonymous.Code)
		}
		// Other applications of the server receive the cookie, without the key.
		if stolen := p.send(op, &caller{cookie: callers[rbac.Admin].cookie}); stolen.Code != http.StatusUnauthorized {
			t.Errorf("%s answered %d to the cookie of an administrator without its key, want 401", op.ID, stolen.Code)
		}

		for _, role := range rbac.Roles {
			allowed := op.Permission == spec.Authenticated || rbac.Allows(role, rbac.Permission(op.Permission))
			// Logging out ends the session of the caller: do it with a copy.
			as := callers[role]
			if op.ID == "auth.logout" {
				username := map[rbac.Role]string{rbac.Admin: "root", rbac.Operator: "operator", rbac.Viewer: "viewer"}[role]
				as = p.do("POST", "/auth/login", LoginRequest{Email: username + "@example.com", Password: testPassword}, nil).caller(t)
			}
			got := p.send(op, as)
			switch {
			case allowed && (got.Code == http.StatusUnauthorized || got.Code == http.StatusForbidden):
				t.Errorf("%s refused a %s, whose role has %q: %d %s", op.ID, role, op.Permission, got.Code, got.Body)
			case !allowed && got.Code != http.StatusForbidden:
				t.Errorf("%s answered %d to a %s, whose role does not have %q; want 403", op.ID, got.Code, role, op.Permission)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no operation was checked")
	}
}

// TestATokenNeverChangesWhoEnters calls the operations that need a session with
// the token of an administrator that can do everything.
func TestATokenNeverChangesWhoEnters(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	var created CreatedToken
	got := p.do("POST", "/account/tokens", NewAccessToken{Name: "robot", Scope: "all"}, admin)
	got.decode(t, &created)
	if got.Code != http.StatusCreated {
		t.Fatalf("a new token: %d %s", got.Code, got.Body)
	}
	call := func(method, path string) *answer {
		r := httptest.NewRequest(method, BasePath+path, strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer "+created.Text)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		p.handler.ServeHTTP(w, r)
		return &answer{ResponseRecorder: w}
	}
	needSession := map[string]bool{}
	for _, op := range p.reg.Operations() {
		if !op.SessionOnly {
			continue
		}
		needSession[op.ID] = true
		path := strings.NewReplacer("{id}", "1", "{token}", "1").Replace(strings.TrimPrefix(op.Path, BasePath))
		if refused := call(op.Method, path); refused.Code != http.StatusForbidden || refused.code(t) != "auth.session_only" {
			t.Errorf("%s answered %d to a token: %s", op.ID, refused.Code, refused.Body)
		}
	}
	for _, op := range p.reg.Operations() {
		about := (op.Tag == tagUsers || op.Tag == tagAccess) && op.Changes() && op.Permission != spec.Public
		if about && !needSession[op.ID] {
			t.Errorf("a token can run %s, which changes who enters the panel", op.ID)
		}
	}

	// It works for the rest, and says what it can do.
	if users := call("GET", "/users"); users.Code != http.StatusOK {
		t.Errorf("the users with a token: %d %s", users.Code, users.Body)
	}
	got = p.do("POST", "/account/tokens", NewAccessToken{Name: "eyes", Scope: "viewer", Server: 1, Days: 1}, admin)
	got.decode(t, &created)
	var session Session
	call("GET", "/auth/session").decode(t, &session)
	if session.User.Email != "root@example.com" || !slices.Equal(session.Permissions, []string{"resources.read"}) {
		t.Errorf("the session of a token that only sees: %+v", session)
	}
	if refused := call("GET", "/users"); refused.Code != http.StatusForbidden {
		t.Errorf("a token that only sees read the users: %d", refused.Code)
	}
	if entries := p.audit(admin, "?problems=true"); len(entries) == 0 || entries[0].Token != "eyes" || entries[0].User != "root@example.com" {
		t.Errorf("the audit log does not say which token it was: %+v", entries)
	}

	var tokens []Token
	list := p.do("GET", "/account/tokens", nil, admin)
	list.decode(t, &tokens)
	if len(tokens) != 2 || tokens[0].Name != "eyes" || tokens[0].ExpiresAt == nil || tokens[0].LastUsedAt == nil || tokens[1].ExpiresAt != nil || strings.Contains(list.Body.String(), created.Text) {
		t.Errorf("the tokens: %s", list.Body)
	}
	if gone := p.do("DELETE", fmt.Sprintf("/users/1/tokens/%d", tokens[0].ID), nil, admin); gone.Code != http.StatusNoContent {
		t.Errorf("deleting the token of a user: %d %s", gone.Code, gone.Body)
	}
	if refused := call("GET", "/auth/session"); refused.Code != http.StatusUnauthorized || refused.code(t) != "auth.token_invalid" {
		t.Errorf("a deleted token: %d %s", refused.Code, refused.Body)
	}
}

// TestATokenOfOneServerDoesNotManageThePanel calls each operation about what
// every server shares with the token of an administrator for one server. Some of
// them have that server in their path.
func TestATokenOfOneServerDoesNotManageThePanel(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	var created CreatedToken
	p.do("POST", "/account/tokens", NewAccessToken{Name: "one", Scope: "all", Server: 1}, admin).decode(t, &created)
	checked := 0
	for _, op := range p.reg.Operations() {
		if !rbac.Permission(op.Permission).OfPanel() || op.SessionOnly {
			continue
		}
		checked++
		path := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(op.Path, "1")
		r := httptest.NewRequest(op.Method, BasePath+strings.TrimPrefix(path, BasePath), strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer "+created.Text)
		r.Header.Set("Content-Type", "application/json")
		w := &answer{ResponseRecorder: httptest.NewRecorder()}
		p.handler.ServeHTTP(w.ResponseRecorder, r)
		if w.Code != http.StatusForbidden || w.code(t) != "auth.forbidden" {
			t.Errorf("%s answered %d to the token of one server: %s", op.ID, w.Code, w.Body)
		}
	}
	if checked < 30 {
		t.Errorf("only %d operations are about the panel", checked)
	}
}

func TestUsers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	bob, asBob := p.member(admin, "bob", rbac.Viewer)

	var users []User
	list := p.do("GET", "/users", nil, admin)
	list.decode(t, &users)
	if len(users) != 2 || users[0].Email != "bob@example.com" || users[1].Email != "root@example.com" {
		t.Fatalf("unexpected users: %s", list.Body)
	}
	for _, secret := range []string{"argon2", "password", "hash", testPassword} {
		if strings.Contains(strings.ToLower(list.Body.String()), secret) {
			t.Errorf("the list of users has %q: %s", secret, list.Body)
		}
	}

	if taken := p.do("POST", "/users", NewUser{Email: "BOB@EXAMPLE.COM", Password: testPassword, Roles: []ServerRole{{Server: 1, Role: "viewer"}}}, admin); taken.Code != http.StatusConflict || taken.code(t) != "user.email_taken" {
		t.Errorf("a taken email: %d %s", taken.Code, taken.Body)
	}
	if weak := p.do("POST", "/users", NewUser{Email: "carol@example.com", Password: "short", Roles: []ServerRole{{Server: 1, Role: "viewer"}}}, admin); weak.Code != http.StatusUnprocessableEntity {
		t.Errorf("a short password: %d %s", weak.Code, weak.Body)
	}
	if unknown := p.do("POST", "/users", map[string]any{"email": "carol@example.com", "password": testPassword, "role": "viewer"}, admin); unknown.Code != http.StatusUnprocessableEntity {
		t.Errorf("a field that does not exist was accepted: %d %s", unknown.Code, unknown.Body)
	}

	// A change of role applies at once, and it ends the sessions of the user.
	changed := p.do("PATCH", "/users/"+itoa(bob.ID), UserUpdate{Roles: []ServerRole{{Server: 1, Role: "operator"}}}, admin)
	var updated User
	changed.decode(t, &updated)
	if changed.Code != http.StatusOK || !slices.Equal(updated.Roles, []ServerRole{{Server: 1, Role: "operator"}}) || updated.Email != "bob@example.com" {
		t.Fatalf("update: %d %s", changed.Code, changed.Body)
	}
	if stale := p.do("GET", "/auth/session", nil, asBob); stale.Code != http.StatusUnauthorized {
		t.Errorf("the session of before the new role still works: %d", stale.Code)
	}

	if reset := p.do("POST", "/users/"+itoa(bob.ID)+"/password", NewPassword{Password: "another good password"}, admin); reset.Code != http.StatusNoContent {
		t.Fatalf("new password: %d %s", reset.Code, reset.Body)
	}
	if old := p.do("POST", "/auth/login", LoginRequest{Email: "bob@example.com", Password: testPassword}, nil); old.Code != http.StatusUnauthorized {
		t.Errorf("the old password still works: %d", old.Code)
	}
	if fresh := p.do("POST", "/auth/login", LoginRequest{Email: "bob@example.com", Password: "another good password"}, nil); fresh.Code != http.StatusOK {
		t.Errorf("the new password does not work: %d %s", fresh.Code, fresh.Body)
	}

	var root Session
	p.do("GET", "/auth/session", nil, admin).decode(t, &root)
	if self := p.do("DELETE", "/users/"+itoa(root.User.ID), nil, admin); self.Code != http.StatusConflict || self.code(t) != "user.self_delete" {
		t.Errorf("an administrator deleted itself: %d %s", self.Code, self.Body)
	}
	if gone := p.do("DELETE", "/users/"+itoa(bob.ID), nil, admin); gone.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", gone.Code, gone.Body)
	}
	if missing := p.do("GET", "/users/"+itoa(bob.ID), nil, admin); missing.Code != http.StatusNotFound || missing.code(t) != "user.not_found" {
		t.Errorf("a deleted user: %d %s", missing.Code, missing.Body)
	}
}

func TestAccount(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, ana := p.member(admin, "ana", rbac.Viewer)

	name, locale, theme := "Ana", "es", "dark"
	changed := p.do("PATCH", "/account", AccountUpdate{DisplayName: &name, Locale: &locale, Theme: &theme}, ana)
	var session Session
	changed.decode(t, &session)
	if changed.Code != http.StatusOK || session.User.DisplayName != "Ana" || session.Locale != "es" || session.Theme != "dark" || session.User.Admin {
		t.Fatalf("account: %d %s", changed.Code, changed.Body)
	}
	if escalate := p.do("PATCH", "/account", map[string]any{"role": "admin"}, ana); escalate.Code != http.StatusUnprocessableEntity {
		t.Errorf("a user tried to change its own role and got %d", escalate.Code)
	}

	if moved := p.do("PUT", "/account/email", EmailChange{CurrentPassword: testPassword, Email: "Ana.New@example.com"}, ana); moved.Code != http.StatusOK || !strings.Contains(moved.Body.String(), `"ana.new@example.com"`) {
		t.Errorf("change of email: %d %s", moved.Code, moved.Body)
	}
	if wrong := p.do("PUT", "/account/email", EmailChange{CurrentPassword: "not the one", Email: "other@example.com"}, ana); wrong.Code == http.StatusOK {
		t.Error("the email changed without the password")
	}
	renewed := p.do("POST", "/account/password", PasswordChange{CurrentPassword: testPassword, NewPassword: "a brand new password"}, ana)
	if renewed.Code != http.StatusOK {
		t.Fatalf("change of password: %d %s", renewed.Code, renewed.Body)
	}
	if old := p.do("GET", "/auth/session", nil, ana); old.Code != http.StatusUnauthorized {
		t.Errorf("the session of before the new password still works: %d", old.Code)
	}
	if fresh := p.do("GET", "/auth/session", nil, renewed.caller(t)); fresh.Code != http.StatusOK {
		t.Errorf("the new session does not work: %d", fresh.Code)
	}
}

func TestRoles(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "ana", rbac.Viewer)

	var model AccessModel
	p.do("GET", "/roles", nil, viewer).decode(t, &model)
	if len(model.Permissions) != len(rbac.Permissions) || len(model.Roles) != 3 {
		t.Fatalf("unexpected model: %+v", model)
	}
	if model.Roles[0].Name != "admin" || len(model.Roles[0].Permissions) != len(rbac.Permissions) {
		t.Errorf("unexpected administrator: %+v", model.Roles[0])
	}
	if model.Roles[2].Name != "viewer" || len(model.Roles[2].Permissions) != 1 || model.Roles[2].Permissions[0] != "resources.read" {
		t.Errorf("unexpected viewer: %+v", model.Roles[2])
	}
}

func TestThePanelServesItsContract(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	got := p.do("GET", "/openapi.json", nil, viewer)
	var served, written map[string]any
	got.decode(t, &served)
	if err := json.Unmarshal(New(Dependencies{}).OpenAPI(), &written); err != nil {
		t.Fatal(err)
	}
	if got.Code != http.StatusOK || !reflect.DeepEqual(served, written) {
		t.Errorf("the panel answered %d, and not the contract of docs/openapi.json", got.Code)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
