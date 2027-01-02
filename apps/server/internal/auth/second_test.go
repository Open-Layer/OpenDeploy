package auth

import (
	"context"
	"encoding/base32"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// The values are the ones of the appendix B of RFC 6238, with six digits.
func TestTheCodesAreTheOnesOfTheStandard(t *testing.T) {
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := codeAt(secret, stepOf(time.Unix(at, 0))); got != want {
			t.Errorf("the code of %d is %s, want %s", at, got, want)
		}
	}
	if codeAt("not a secret!", 1) != "" {
		t.Error("a secret that cannot be read has a code")
	}
	if _, matches := matchingStep("not a secret!", "", time.Unix(59, 0)); matches {
		t.Error("nothing is a good code for a secret that cannot be read")
	}
}

// pair turns on the second factor of the user of a request.
func (f *fixture) pair(t *testing.T, ctx context.Context) (secret string, codes []string) {
	t.Helper()
	pairing, err := f.StartSecondFactor(ctx, goodPassword, "panel.example.com", client)
	if err != nil {
		t.Fatal(err)
	}
	codes, err = f.ConfirmSecondFactor(ctx, f.codeNow(pairing.Secret), client)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute)
	return pairing.Secret, codes
}

func (f *fixture) codeNow(secret string) string { return codeAt(secret, stepOf(f.clock.Now())) }

func TestTurningOnTheSecondFactor(t *testing.T) {
	f := newFixture(t)
	user := f.user(t, "ana@example.com", rbac.Viewer)
	ana := f.as(t, user)
	other, err := f.Login(ana, "ana@example.com", goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.StartSecondFactor(ana, "not the password", "panel.example.com", client)
	wantField(t, err, "password", "wrong")
	_, err = f.ConfirmSecondFactor(ana, "123456", client)
	wantError(t, err, http.StatusConflict, "second_factor.expired")

	pairing, err := f.StartSecondFactor(ana, goodPassword, "panel.example.com", client)
	if err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(pairing.Address)
	if err != nil {
		t.Fatal(err)
	}
	if address.Scheme != "otpauth" || address.Host != "totp" || address.Path != "/OpenDeploy:ana@example.com (panel.example.com)" || address.Query().Get("secret") != pairing.Secret || address.Query().Get("issuer") != "OpenDeploy" {
		t.Errorf("the address is %s", pairing.Address)
	}
	// Nothing changed yet.
	if _, err := f.Login(ana, "ana@example.com", goodPassword, "", client); err != nil {
		t.Fatalf("a second factor that nobody confirmed asks for a code: %v", err)
	}
	wrong := "000000"
	if f.codeNow(pairing.Secret) == wrong {
		wrong = "000001"
	}
	_, err = f.ConfirmSecondFactor(ana, wrong, client)
	wantField(t, err, "code", "wrong")
	code := f.codeNow(pairing.Secret)
	codes, err := f.ConfirmSecondFactor(ana, " "+code[:3]+" "+code[3:]+" ", client)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != recoveryCodes || len(codes[0]) != 19 {
		t.Errorf("the codes to recover the access are %v", codes)
	}
	_, err = f.StartSecondFactor(ana, goodPassword, "", client)
	wantError(t, err, http.StatusConflict, "second_factor.on")

	// The session that turned it on goes on, and the others end.
	if !f.SessionAlive(ana, spec.Authenticated) {
		t.Error("the session that turned it on ended")
	}
	if _, err := f.Authorize(f.request(other), operation(spec.Authenticated)); err == nil {
		t.Error("a session of before goes on without a code")
	}
	// The database does not have the secret.
	stored, err := f.store.SecondFactor(ana, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored.Secret), pairing.Secret) || strings.Contains(f.logs.String(), pairing.Secret) || strings.Contains(f.logs.String(), codes[0]) {
		t.Error("the secret is in the database or in the log")
	}
	// The code that confirmed it does not work again.
	_, err = f.Login(ana, "ana@example.com", goodPassword, code, client)
	wantError(t, err, http.StatusUnauthorized, "auth.code_wrong")
}

func TestAPairingEnds(t *testing.T) {
	f := newFixture(t)
	ana := f.as(t, f.user(t, "ana@example.com", rbac.Viewer))
	pairing, err := f.StartSecondFactor(ana, goodPassword, "", client)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(pairingLife + time.Second)
	_, err = f.ConfirmSecondFactor(ana, f.codeNow(pairing.Secret), client)
	wantError(t, err, http.StatusConflict, "second_factor.expired")
}

func TestLoginWithASecondFactor(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	secret, codes := f.pair(t, f.as(t, f.user(t, "ana@example.com", rbac.Viewer)))

	// Only whoever has the password learns that a code is missing.
	_, err := f.Login(ctx, "ana@example.com", "not the password", "", client)
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	_, err = f.Login(ctx, "ana@example.com", "not the password", f.codeNow(secret), client)
	wantError(t, err, http.StatusUnauthorized, "auth.invalid_credentials")
	_, err = f.Login(ctx, "ana@example.com", goodPassword, " ", client)
	wantError(t, err, http.StatusUnauthorized, "auth.code_required")

	code := f.codeNow(secret)
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, code, client); err != nil {
		t.Fatalf("the code of now: %v", err)
	}
	_, err = f.Login(ctx, "ana@example.com", goodPassword, code, client)
	wantError(t, err, http.StatusUnauthorized, "auth.code_wrong")

	// The clock of a phone can be 30 seconds late or early, and not more.
	f.clock.Advance(5 * time.Minute)
	now := stepOf(f.clock.Now())
	for step, good := range map[int64]bool{now - 2: false, now + 2: false, now - 1: true} {
		_, err := f.Login(ctx, "ana@example.com", goodPassword, codeAt(secret, step), client)
		if (err == nil) != good {
			t.Errorf("the code of %d periods away: %v", step-now, err)
		}
	}
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, codeAt(secret, now+1), client); err != nil {
		t.Errorf("the next code: %v", err)
	}
	// An older one than the last does not work anymore.
	_, err = f.Login(ctx, "ana@example.com", goodPassword, codeAt(secret, now), client)
	wantError(t, err, http.StatusUnauthorized, "auth.code_wrong")

	// Each code to recover the access works once, as people write it.
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, strings.ToUpper(strings.ReplaceAll(codes[0], "-", " ")), client); err != nil {
		t.Errorf("a code to recover the access: %v", err)
	}
	_, err = f.Login(ctx, "ana@example.com", goodPassword, codes[0], client)
	wantError(t, err, http.StatusUnauthorized, "auth.code_wrong")
	user, _ := f.store.UserByEmail(ctx, "ana@example.com")
	if left, err := f.RecoveryCodes(ctx, user.ID); err != nil || left != recoveryCodes-1 {
		t.Errorf("%d codes are left (%v)", left, err)
	}
}

// Whoever knows the password has six digits to guess, from as many addresses as
// it wants.
func TestGuessingTheCodeIsSlowedDown(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	secret, _ := f.pair(t, f.as(t, f.user(t, "ana@example.com", rbac.Viewer)))
	from := func(i int) Client { return Client{Remote: "198.51.100." + string(rune('1'+i))} }
	var waited bool
	for i := range 8 {
		_, err := f.Login(ctx, "ana@example.com", goodPassword, "00000"+string(rune('0'+i)), from(i))
		var visible *spec.Error
		if !errors.As(err, &visible) {
			t.Fatalf("err = %v", err)
		}
		waited = waited || visible.Code == "auth.throttled"
	}
	if !waited {
		t.Fatal("nobody has to wait after eight wrong codes")
	}
	_, err := f.Login(ctx, "ana@example.com", goodPassword, f.codeNow(secret), from(8))
	wantError(t, err, http.StatusTooManyRequests, "auth.throttled")
	f.clock.Advance(time.Hour)
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, f.codeNow(secret), client); err != nil {
		t.Errorf("after waiting: %v", err)
	}
}

func TestTurningOffTheSecondFactor(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	user := f.user(t, "ana@example.com", rbac.Viewer)
	ana := f.as(t, user)
	wantError(t, f.StopSecondFactor(ana, goodPassword, "123456", client), http.StatusConflict, "second_factor.off")
	secret, codes := f.pair(t, ana)

	wantField(t, f.StopSecondFactor(ana, "not the password", f.codeNow(secret), client), "password", "wrong")
	wantField(t, f.StopSecondFactor(ana, goodPassword, "aaaa-bbbb-cccc-dddd", client), "code", "wrong")
	fresh, err := f.RenewRecoveryCodes(ana, goodPassword, f.codeNow(secret), client)
	if err != nil || len(fresh) != recoveryCodes {
		t.Fatalf("other codes: %v, %v", fresh, err)
	}
	wantField(t, f.StopSecondFactor(ana, goodPassword, codes[1], client), "code", "wrong")
	if err := f.StopSecondFactor(ana, goodPassword, fresh[0], client); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, "", client); err != nil {
		t.Errorf("a login without a second factor: %v", err)
	}
}

func TestAnAdministratorTurnsOffTheSecondFactorOfAnother(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	root, ana := f.user(t, "root@example.com", rbac.Admin), f.user(t, "ana@example.com", rbac.Viewer)
	asRoot := f.as(t, root)
	wantError(t, f.ResetSecondFactor(asRoot, ana.ID), http.StatusConflict, "second_factor.off")
	f.pair(t, f.as(t, ana))
	f.pair(t, asRoot)
	wantError(t, f.ResetSecondFactor(asRoot, root.ID), http.StatusConflict, "user.self_change")
	if err := f.ResetSecondFactor(asRoot, ana.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, "", client); err != nil {
		t.Errorf("after it: %v", err)
	}
	// The server turns off the one of the only administrator.
	password, second, err := f.RecoverAccess(ctx, "root@example.com")
	if err != nil || !second {
		t.Fatalf("the access of root: %v, %v", second, err)
	}
	if _, err := f.Login(ctx, "root@example.com", password, "", client); err != nil {
		t.Errorf("the recovered administrator: %v", err)
	}
}

// Without the key of the panel, as after restoring only the database, the codes
// of the application cannot be checked. The others can.
func TestALostKeyLeavesTheCodesToRecoverTheAccess(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	secret, codes := f.pair(t, f.as(t, f.user(t, "ana@example.com", rbac.Viewer)))
	f.Service.box = newFixture(t).Service.box
	_, err := f.Login(ctx, "ana@example.com", goodPassword, f.codeNow(secret), client)
	wantError(t, err, http.StatusConflict, "auth.code_lost")
	if _, err := f.Login(ctx, "ana@example.com", goodPassword, codes[0], client); err != nil {
		t.Errorf("a code to recover the access: %v", err)
	}
}

// --- The tokens ---

func bearer(text string) *http.Request {
	r, _ := http.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "203.0.113.5:4444"
	r.Header.Set("Authorization", "Bearer "+text)
	return r
}

func onServer(r *http.Request, id string) *http.Request {
	r.SetPathValue(ServerParam, id)
	return r
}

func aboutServer(permission rbac.Permission) *spec.Operation {
	return &spec.Operation{ID: "about.server", Path: "/servers/{" + ServerParam + "}/things", Permission: string(permission)}
}

func (f *fixture) token(t *testing.T, ctx context.Context, in NewToken) string {
	t.Helper()
	text, _, err := f.CreateToken(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestATokenDoesWhatItsUserCanOrLess(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	second, err := f.store.CreateServer(ctx, store.Server{Name: "Shop", Address: "shop.example.com", Port: 22, Username: "root", HostKey: "ssh-ed25519 AAAA"})
	if err != nil {
		t.Fatal(err)
	}
	root := f.as(t, f.user(t, "root@example.com", rbac.Admin))
	olga := f.as(t, f.user(t, "olga@example.com", rbac.Operator))
	other := strconv.FormatInt(second.ID, 10)

	all := f.token(t, root, NewToken{Name: "all", Scope: ScopeAll})
	see := f.token(t, root, NewToken{Name: "see", Scope: "viewer"})
	one := f.token(t, root, NewToken{Name: "one", Scope: ScopeAll, Server: second.ID})
	work := f.token(t, olga, NewToken{Name: "work", Scope: ScopeAll})
	most := f.token(t, olga, NewToken{Name: "most", Scope: "operator"})
	try := f.token(t, root, NewToken{Name: "try", Scope: ScopeSandboxes})
	again := f.token(t, root, NewToken{Name: "again", Scope: "operator", Restart: true})
	there := f.token(t, root, NewToken{Name: "there", Scope: "operator", Server: second.ID, Restart: true})
	plain := f.token(t, root, NewToken{Name: "plain", Scope: "operator"})

	for _, test := range []struct {
		name, token, server string
		permission          rbac.Permission
		allowed             bool
	}{
		{"everything of an administrator", all, "", rbac.ServersManage, true},
		{"everything of an administrator", all, "1", rbac.HostAccess, true},
		{"seeing", see, "1", rbac.ResourcesRead, true},
		{"seeing", see, "1", rbac.SecretsRead, false},
		{"seeing", see, "", rbac.RegistriesManage, false},
		{"one server", one, other, rbac.HostAccess, true},
		{"one server", one, other, rbac.ServersManage, false},
		{"one server", one, other, rbac.DestinationsManage, false},
		{"one server", one, "1", rbac.ResourcesRead, false},
		{"one server", one, "", rbac.ServersManage, false},
		{"one server", one, "", rbac.RegistriesManage, false},
		{"one server", one, "", rbac.ResourcesRead, true},
		{"an operator", work, "1", rbac.ResourcesWrite, true},
		{"an operator", work, "1", rbac.HostAccess, false},
		{"an operator", work, other, rbac.ResourcesRead, false},
		{"an operator", work, "", rbac.UsersManage, false},
		{"the scope of an operator", most, "1", rbac.HostAccess, false},
		{"the sandboxes", try, "1", rbac.SandboxesUse, true},
		{"the sandboxes", try, "1", rbac.ResourcesRead, false},
		{"the sandboxes", try, "1", rbac.ResourcesWrite, false},
		{"the sandboxes", try, "", rbac.UsersManage, false},
		{"everything of an administrator", all, "1", rbac.ServersRestart, true},
		{"one server", one, other, rbac.ServersRestart, false},
		{"operating", plain, "1", rbac.ServersRestart, false},
		{"restarting", again, "1", rbac.ServersRestart, true},
		{"restarting", again, "", rbac.ServersRestart, true},
		{"restarting", again, "1", rbac.ResourcesWrite, true},
		{"restarting", again, "1", rbac.ServersManage, false},
		{"restarting", again, "1", rbac.HostAccess, false},
		{"restarting", again, "1", rbac.SystemPrune, false},
		{"restarting one server", there, other, rbac.ServersRestart, true},
		{"restarting one server", there, "1", rbac.ServersRestart, false},
		{"restarting one server", there, other, rbac.ServersManage, false},
	} {
		op, r := operation(string(test.permission)), bearer(test.token)
		if test.server != "" {
			op, r = aboutServer(test.permission), onServer(r, test.server)
		}
		entered, err := f.Authorize(r, op)
		if (err == nil) != test.allowed {
			t.Errorf("a token for %s, %s on server %q: %v, want allowed %v", test.name, test.permission, test.server, err, test.allowed)
		}
		if err == nil && !f.SessionAlive(entered, op.Permission) {
			t.Errorf("a stream of a token for %s ends at once", test.name)
		}
	}

	// Nobody enters the panel through a token.
	for _, permission := range []string{spec.Authenticated, string(rbac.UsersManage)} {
		op := operation(permission)
		op.SessionOnly = true
		_, err := f.Authorize(bearer(all), op)
		wantError(t, err, http.StatusForbidden, "auth.session_only")
	}
}

func TestWhoGivesATokenThatRestarts(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	boss := f.user(t, "root@example.com", rbac.Admin)
	root, olga := f.as(t, boss), f.as(t, f.user(t, "olga@example.com", rbac.Operator))
	for name, try := range map[string]struct {
		who   context.Context
		scope string
	}{
		"an operator":                 {olga, "operator"},
		"an operator with everything": {olga, ScopeAll},
		"for one that only sees":      {root, "viewer"},
		"for one of sandboxes":        {root, ScopeSandboxes},
		"for one that already can":    {root, ScopeAll},
	} {
		_, _, err := f.CreateToken(try.who, NewToken{Name: name, Scope: try.scope, Restart: true})
		if err == nil {
			t.Errorf("%s: it exists", name)
			continue
		}
		wantError(t, err, http.StatusUnprocessableEntity, "request.invalid")
	}

	// It is of an administrator, and only while its user is one.
	text := f.token(t, root, NewToken{Name: "again", Scope: "operator", Restart: true})
	restart := func() error {
		_, err := f.Authorize(onServer(bearer(text), "1"), aboutServer(rbac.ServersRestart))
		return err
	}
	if err := restart(); err != nil {
		t.Fatal(err)
	}
	f.user(t, "other@example.com", rbac.Admin)
	no := false
	if _, err := f.store.UpdateUser(ctx, boss.ID, store.UserChange{Admin: &no, Roles: map[int64]string{1: string(rbac.Operator)}}); err != nil {
		t.Fatal(err)
	}
	wantError(t, restart(), http.StatusForbidden, "auth.forbidden")
}

func TestARequestWithoutAccessToTheServer(t *testing.T) {
	f := newFixture(t)
	root := f.as(t, f.user(t, "root@example.com", rbac.Admin))
	all := f.token(t, root, NewToken{Name: "all", Scope: ScopeAll})
	r := onServer(bearer(all), "1")
	r = r.WithContext(WithoutHostAccess(r.Context()))
	_, err := f.Authorize(r, aboutServer(rbac.HostAccess))
	wantError(t, err, http.StatusForbidden, "auth.forbidden")
	ctx, err := f.Authorize(r, aboutServer(rbac.ResourcesWrite))
	if err != nil {
		t.Fatal(err)
	}
	if p := PrincipalFrom(ctx); p.Can(rbac.HostAccess) || slices.Contains(p.Permissions(), rbac.HostAccess) || !p.Can(rbac.ServersManage) {
		t.Errorf("it can %v", p.Permissions())
	}
}

func TestATokenEnds(t *testing.T) {
	f := newFixture(t)
	root := f.user(t, "root@example.com", rbac.Admin)
	asRoot := f.as(t, root)
	olga := f.user(t, "olga@example.com", rbac.Operator)
	asOlga := f.as(t, olga)
	enter := func(text string) (context.Context, error) {
		return f.Authorize(onServer(bearer(text), "1"), aboutServer(rbac.ResourcesWrite))
	}
	invalid := func(what, text string) {
		t.Helper()
		_, err := enter(text)
		if err == nil {
			t.Fatalf("a token still works after %s", what)
		}
		wantError(t, err, http.StatusUnauthorized, "auth.token_invalid")
	}

	short := f.token(t, asOlga, NewToken{Name: "short", Scope: ScopeAll, Days: 1})
	entered, err := enter(short)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(24*time.Hour + time.Second)
	invalid("its last day", short)
	if f.SessionAlive(entered, string(rbac.ResourcesWrite)) {
		t.Error("a stream goes on after the last day of its token")
	}

	asOlga, asRoot = f.as(t, olga), f.as(t, root)
	text, token, err := f.CreateToken(asOlga, NewToken{Name: "deleted", Scope: ScopeAll})
	if err != nil {
		t.Fatal(err)
	}
	wantError(t, f.DeleteToken(asRoot, root.ID, token.ID), http.StatusNotFound, "token.not_found")
	if err := f.DeleteToken(asOlga, olga.ID, token.ID); err != nil {
		t.Fatal(err)
	}
	invalid("somebody deleted it", text)

	// It follows its user.
	text = f.token(t, asOlga, NewToken{Name: "follows", Scope: ScopeAll})
	off, on := true, false
	if _, err := f.UpdateUser(asRoot, olga.ID, UserChange{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	invalid("its user cannot log in", text)
	if _, err := f.UpdateUser(asRoot, olga.ID, UserChange{Disabled: &on, Roles: here(rbac.Viewer)}); err != nil {
		t.Fatal(err)
	}
	_, err = enter(text)
	wantError(t, err, http.StatusForbidden, "auth.forbidden")
	if _, err := f.UpdateUser(asRoot, olga.ID, UserChange{Roles: here(rbac.Operator)}); err != nil {
		t.Fatal(err)
	}
	if _, err := enter(text); err != nil {
		t.Fatal(err)
	}
	if err := f.SetUserPassword(asRoot, olga.ID, "a brand new password"); err != nil {
		t.Fatal(err)
	}
	invalid("an administrator gave its user a new password", text)
	// Not even a request that entered before creates another one.
	_, _, err = f.CreateToken(asOlga, NewToken{Name: "late", Scope: ScopeAll})
	wantError(t, err, http.StatusUnauthorized, "auth.required")

	for _, strange := range []string{"", "odp_", "odp_nothing", strings.TrimPrefix(short, tokenPrefix)} {
		invalid("nobody created it", strange)
	}
}

func TestCreateToken(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	user := f.user(t, "olga@example.com", rbac.Operator)
	olga := f.as(t, user)

	text, token, err := f.CreateToken(olga, NewToken{Name: "  Deployments ", Scope: "operator", Server: 1, Days: 90})
	if err != nil {
		t.Fatal(err)
	}
	if token.Name != "Deployments" || !strings.HasPrefix(text, token.Start) || len(text) != len(tokenPrefix)+43 || len(token.Start) != tokenStart {
		t.Errorf("the token %+v has %d letters", token, len(text))
	}
	if strings.Contains(string(token.Hash), text) || strings.Contains(f.logs.String(), text) {
		t.Error("the text of the token is in the database or in the log")
	}
	_, _, err = f.CreateToken(olga, NewToken{Name: "deployments", Scope: "viewer"})
	wantError(t, err, http.StatusConflict, "token.name_taken")
	_, _, err = f.CreateToken(olga, NewToken{Name: "other", Scope: "viewer", Server: 99})
	wantError(t, err, http.StatusNotFound, "server.not_found")
	_, _, err = f.CreateToken(olga, NewToken{Name: " ", Scope: "admin", Days: -1})
	wantField(t, err, "name", "required")
	wantField(t, err, "scope", "not_allowed")
	wantField(t, err, "days", "out_of_range")

	// Who used it last, and from where.
	if _, err := f.Authorize(bearer(text), operation(spec.Authenticated)); err != nil {
		t.Fatal(err)
	}
	tokens, err := f.Tokens(ctx, user.ID)
	if err != nil || len(tokens) != 1 || tokens[0].LastRemote != "203.0.113.5" || !tokens[0].LastUsedAt.Equal(f.clock.Now()) {
		t.Errorf("the last use: %+v, %v", tokens, err)
	}
}

// A proxy in front of the panel can ask for its own password, which browsers
// send in the same header.
func TestAnotherPasswordInTheHeaderIsNotAToken(t *testing.T) {
	f := newFixture(t)
	login, err := f.openSession(context.Background(), f.user(t, "ana@example.com", rbac.Viewer), client)
	if err != nil {
		t.Fatal(err)
	}
	r := f.request(login)
	r.SetBasicAuth("visitor", "a password of the proxy")
	if _, err := f.Authorize(r, operation(spec.Authenticated)); err != nil {
		t.Errorf("the session does not work next to the password of a proxy: %v", err)
	}
}
