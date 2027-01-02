package proxy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

type fixture struct {
	*Service
	engine *dockertest.Fake
	db     *store.Store
}

func in(network string) []docker.ContainerNetwork {
	if network == "" {
		return nil
	}
	return []docker.ContainerNetwork{{Name: network}}
}

func newFixture(t *testing.T) *fixture { return calmFixture(t, time.Millisecond) }

func calmFixture(t *testing.T, calm time.Duration) *fixture {
	t.Helper()
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(context.Background(), dir, log)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	engine := &dockertest.Fake{}
	for _, c := range []docker.Container{
		{Name: "shop-web-1", State: docker.StateRunning, Project: "shop", Service: "web", Networks: in("shop_default")},
		{Name: "shop-web-2", State: docker.StateRunning, Project: "shop", Service: "web", Networks: in("shop_default")},
		{Name: "blog", State: docker.StateRunning, Networks: in("blog")},
		{Name: "alone", State: docker.StateRunning, Networks: in("host")},
		{Name: "strong", State: docker.StateRunning, HostAccess: []string{docker.HostPrivileged}, Networks: in("strong")},
		{Name: "panel", State: docker.StateRunning, Self: true, HostAccess: []string{docker.HostPaths}, Networks: in("panel")},
	} {
		engine.Add(c)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := New(ctx, Options{
		Store: db, Box: box, Server: store.LocalServer, Engine: engine, Log: log, Explain: func(err error) error { return err }, Calm: calm,
		Panel: &PanelAccess{Port: 9700, Secret: "between-us", Certificate: []byte("der"), Name: "localhost"},
	})
	t.Cleanup(func() {
		cancel()
		s.Wait(5 * time.Second)
		_ = db.Close()
	})
	return &fixture{Service: s, engine: engine, db: db}
}

// on is a fixture whose proxy is on.
func on(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	if _, err := f.Turn(t.Context(), Settings{HTTPPort: 80, HTTPSPort: 443}); err != nil {
		t.Fatal(err)
	}
	return f
}

// wanted is what the proxy has, once it is what a test expects.
func (f *fixture) wanted(t *testing.T, ready func(spec docker.ProxySpec) bool) docker.ProxySpec {
	t.Helper()
	var last docker.ProxySpec
	for range 400 {
		f.engine.Set(func(e *dockertest.Fake) {
			if e.ProxyWanted != nil {
				last = *e.ProxyWanted
			}
		})
		if ready(last) {
			return last
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the proxy never was as the test expects. It is in %v with\n%s", last.Networks, last.Config)
	return last
}

func problemOf(err error) (code string, fields []string) {
	var refused *spec.Error
	if !errors.As(err, &refused) {
		return fmt.Sprint(err), nil
	}
	for _, field := range refused.Fields {
		fields = append(fields, field.Field+" "+field.Code)
	}
	return refused.Code, fields
}

// signedFor creates a certificate for some names.
func signedFor(t *testing.T, ends time.Time, names ...string) (chain, key string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Somebody"}, NotBefore: ends.AddDate(-1, 0, 0), NotAfter: ends, DNSNames: names}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
}

func web(host string) Draft {
	return Draft{Host: host, Kind: KindService, Stack: "shop", Service: "web", Port: 3000, TLS: TLSAutomatic}
}

func TestADomainOfAService(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	if _, err := f.SetDomain(ctx, 0, web("shop.example.com"), true); err == nil {
		t.Fatal("a server without a proxy accepts a domain")
	} else if code, _ := problemOf(err); code != "proxy.off" {
		t.Errorf("without a proxy: %v", err)
	}
	if _, err := f.Turn(ctx, Settings{HTTPPort: 80, HTTPSPort: 443}); err != nil {
		t.Fatal(err)
	}
	d, err := f.SetDomain(ctx, 0, web(" Shop.Example.COM. "), false)
	if err != nil || d.ID == 0 || d.Host != "shop.example.com" || d.Problem != "" || d.Signed.State != SignedPending {
		t.Fatalf("%+v, %v", d, err)
	}
	proxy := f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "shop.example.com") })
	if !slices.Equal(proxy.Networks, []string{"shop_default"}) {
		t.Errorf("the proxy is in %v", proxy.Networks)
	}
	for _, want := range []string{`"dial": "shop-web-1:3000"`, `"dial": "shop-web-2:3000"`, letsEncrypt} {
		if !strings.Contains(string(proxy.Config), want) {
			t.Errorf("the proxy does not have %s:\n%s", want, proxy.Config)
		}
	}
	if _, err := f.SetDomain(ctx, 0, web("shop.example.com"), true); err == nil {
		t.Error("two applications have a domain")
	}

	d2 := web("shop.example.com")
	d2.Port = 8080
	if _, err := f.SetDomain(ctx, d.ID, d2, false); err != nil {
		t.Fatal(err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool {
		return strings.Contains(string(spec.Config), "shop-web-1:8080") && !strings.Contains(string(spec.Config), ":3000")
	})
	if host, err := f.DeleteDomain(ctx, d.ID, false); err != nil || host != "shop.example.com" {
		t.Errorf("deleted %q, %v", host, err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool {
		return !strings.Contains(string(spec.Config), "shop.example.com") && len(spec.Networks) == 0
	})
}

// A change that the proxy does not take is not stored.
func TestAChangeThatFails(t *testing.T) {
	f, ctx := on(t), t.Context()
	f.engine.Set(func(e *dockertest.Fake) { e.ProxyErr = docker.ErrProxyConfig })
	if _, err := f.SetDomain(ctx, 0, web("shop.example.com"), true); !errors.Is(err, docker.ErrProxyConfig) {
		t.Errorf("%v", err)
	}
	if list, err := f.Domains(ctx); err != nil || len(list) != 0 {
		t.Errorf("%+v, %v", list, err)
	}
	if _, err := f.Turn(ctx, Settings{HTTPPort: 8080, HTTPSPort: 8443}); err == nil {
		t.Error("the proxy changed its ports")
	}
	if status, err := f.Status(ctx); err != nil || status.Settings.HTTPPort != 80 {
		t.Errorf("%+v, %v", status.Settings, err)
	}
}

func TestWhatIsNotADomain(t *testing.T) {
	f, ctx := on(t), t.Context()
	chain, key := signedFor(t, time.Now().AddDate(0, 1, 0), "*.example.com")
	c, err := f.SetCertificate(ctx, 0, chain, key, false)
	if err != nil {
		t.Fatal(err)
	}
	with := func(change func(d *Draft)) Draft {
		d := web("shop.example.com")
		change(&d)
		return d
	}
	for name, test := range map[string]struct {
		draft Draft
		want  string
	}{
		"empty":                     {Draft{}, "host invalid_format, kind not_allowed, tls not_allowed"},
		"a path":                    {with(func(d *Draft) { d.Host = "example.com/x" }), "host invalid_format"},
		"a port":                    {with(func(d *Draft) { d.Host = "example.com:80" }), "host invalid_format"},
		"a placeholder":             {with(func(d *Draft) { d.Host = "{http.vars.x}.example.com" }), "host invalid_format"},
		"an address":                {with(func(d *Draft) { d.Host = "192.0.2.1" }), "host address"},
		"other letters":             {with(func(d *Draft) { d.Host = "peña.example.com" }), "host invalid_format"},
		"a star in the middle":      {with(func(d *Draft) { d.Host = "a.*.example.com" }), "host invalid_format"},
		"a star from Let's Encrypt": {with(func(d *Draft) { d.Host = "*.example.com" }), "tls wildcard"},
		"a private name":            {with(func(d *Draft) { d.Host = "shop.local" }), "tls not_public"},
		"no port":                   {with(func(d *Draft) { d.Port = 0 }), "port too_small"},
		"no service":                {with(func(d *Draft) { d.Service = "" }), "service required"},
		"itself":                    {Draft{Host: "a.example.com", Kind: KindRedirect, Redirect: "a.example.com", TLS: TLSNone}, "redirect same"},
		"in circles":                {Draft{Host: "*.example.com", Kind: KindRedirect, Redirect: "a.example.com", TLS: TLSNone}, "redirect same"},
		"the panel without HTTPS":   {Draft{Host: "a.example.com", Kind: KindPanel, TLS: TLSNone}, "tls not_allowed"},
		"no certificate":            {with(func(d *Draft) { d.TLS = TLSOwn }), "certificateId required"},
		"another certificate":       {with(func(d *Draft) { d.Host, d.TLS, d.Certificate = "a.b.example.com", TLSOwn, c.ID }), "certificateId other_name"},
	} {
		_, err := f.SetDomain(ctx, 0, test.draft, true)
		if code, fields := problemOf(err); code != "request.invalid" || strings.Join(fields, ", ") != test.want {
			t.Errorf("%s: %s %v", name, code, fields)
		}
	}
	for want, draft := range map[string]Draft{
		"domain.target_missing":    with(func(d *Draft) { d.Service = "db" }),
		"domain.target_no_network": {Host: "a.example.com", Kind: KindContainer, Container: "alone", Port: 80, TLS: TLSAutomatic},
		"domain.is_panel":          {Host: "a.example.com", Kind: KindContainer, Container: "panel", Port: 80, TLS: TLSAutomatic},
	} {
		_, err := f.SetDomain(ctx, 0, draft, true)
		if code, _ := problemOf(err); code != want {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestWhoGivesADomain(t *testing.T) {
	f, ctx := on(t), t.Context()
	strong := Draft{Host: "strong.example.com", Kind: KindContainer, Container: "strong", Port: 80, TLS: TLSAutomatic}
	panel := Draft{Host: "panel.example.com", Kind: KindPanel, TLS: TLSAutomatic}
	refused := func(what string, err error, want string) {
		t.Helper()
		if code, _ := problemOf(err); code != want {
			t.Errorf("%s: %v", what, err)
		}
	}
	for name, draft := range map[string]Draft{"an application with access": strong, "the panel": panel} {
		_, err := f.SetDomain(ctx, 0, draft, false)
		refused(name, err, "container.host_access")
		d, err := f.SetDomain(ctx, 0, draft, true)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.SetDomain(ctx, d.ID, web(draft.Host), false)
		refused("taking the name of "+name, err, "container.host_access")
		_, err = f.DeleteDomain(ctx, d.ID, false)
		refused("deleting the one of "+name, err, "container.host_access")
	}

	// The browsers keep the session of the panel for its name.
	domains, err := f.Domains(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range domains {
		if d.Kind == KindPanel {
			if _, err := f.DeleteDomain(ctx, d.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, err = f.SetDomain(ctx, 0, web("panel.example.com"), false)
	refused("a name that the panel had", err, "domain.panel_name")
	chain, key := signedFor(t, time.Now().AddDate(0, 1, 0), "*.example.com")
	c, err := f.SetCertificate(ctx, 0, chain, key, true)
	if err != nil {
		t.Fatal(err)
	}
	all := web("*.example.com")
	all.TLS, all.Certificate = TLSOwn, c.ID
	_, err = f.SetDomain(ctx, 0, all, false)
	refused("all the names, and with them the one that the panel had", err, "domain.panel_name")
	if _, err = f.SetDomain(ctx, 0, all, true); err != nil {
		t.Error(err)
	}
}

// Whoever receives the name of the panel receives the session of an
// administrator. So nobody gets it by being there before, or after.
func TestTheNameOfThePanel(t *testing.T) {
	f, ctx := on(t), t.Context()
	code := func(err error) string {
		code, fields := problemOf(err)
		return strings.TrimSpace(code + " " + strings.Join(fields, " "))
	}
	configured := func(texts ...string) func(docker.ProxySpec) bool {
		return func(spec docker.ProxySpec) bool {
			return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(string(spec.Config), text) })
		}
	}

	// An operator has all the names of a domain, and a certificate for them.
	chain, key := signedFor(t, time.Now().AddDate(0, 1, 0), "*.example.com")
	c, err := f.SetCertificate(ctx, 0, chain, key, false)
	if err != nil {
		t.Fatal(err)
	}
	all := web("*.example.com")
	all.TLS, all.Certificate = TLSOwn, c.ID
	if _, err := f.SetDomain(ctx, 0, all, false); err != nil {
		t.Fatal(err)
	}
	// And one that is also for the name of the panel, before there is one.
	early, earlyKey := signedFor(t, time.Now().AddDate(0, 1, 0), "early.example.org", "panel.example.com")
	mine, err := f.SetCertificate(ctx, 0, early, earlyKey, false)
	if err != nil {
		t.Fatal(err)
	}
	own := web("early.example.org")
	own.TLS, own.Certificate = TLSOwn, mine.ID
	if _, err := f.SetDomain(ctx, 0, own, false); err != nil {
		t.Fatal(err)
	}

	if _, err := f.SetDomain(ctx, 0, Draft{Host: "*.example.org", Kind: KindPanel, TLS: TLSInternal}, true); code(err) != "request.invalid host panel_wildcard" {
		t.Errorf("a panel with all the names: %v", err)
	}
	panel, err := f.SetDomain(ctx, 0, Draft{Host: "panel.example.com", Kind: KindPanel, TLS: TLSAutomatic}, true)
	if err != nil {
		t.Fatal(err)
	}
	quoted, _ := json.Marshal(earlyKey)
	if spec := f.wanted(t, configured("between-us")); strings.Contains(string(spec.Config), string(quoted)) {
		t.Error("the proxy has a certificate of an operator for the name of the panel")
	}
	list, err := f.Domains(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if want := map[bool]string{true: NotAllowed}[d.Host == "early.example.org"]; d.Problem != want {
			t.Errorf("%s has the problem %q, not %q", d.Host, d.Problem, want)
		}
	}
	for _, names := range [][]string{{"other.example.org", "panel.example.com"}, {"*.example.com"}} {
		chain, key := signedFor(t, time.Now().AddDate(0, 1, 0), names...)
		if _, err := f.SetCertificate(ctx, 0, chain, key, false); code(err) != "certificate.protected_name" {
			t.Errorf("an operator brings a certificate for %q: %v", names, err)
		}
		if _, err := f.SetCertificate(ctx, 0, chain, key, true); err != nil {
			t.Errorf("an administrator brings a certificate for %q: %v", names, err)
		}
	}

	// The panel leaves the name, and it does not go to who has all of them.
	if _, err := f.DeleteDomain(ctx, panel.ID, true); err != nil {
		t.Fatal(err)
	}
	spec := f.wanted(t, func(spec docker.ProxySpec) bool { return !strings.Contains(string(spec.Config), "between-us") })
	var config shape
	if err := json.Unmarshal(spec.Config, &config); err != nil {
		t.Fatal(err)
	}
	if first := config.Apps.HTTP.Servers["https"].Routes[0]; first.Match[0].Host[0] != "panel.example.com" || first.Handle[0].StatusCode != 404 {
		t.Errorf("the name that the panel left goes to %+v", first)
	}

	// Without HTTPS, nobody can tell the panel from another program.
	f.Panel.Certificate = nil
	if _, err := f.SetDomain(ctx, 0, Draft{Host: "panel.example.com", Kind: KindPanel, TLS: TLSAutomatic}, true); code(err) != "proxy.panel_plain" {
		t.Errorf("a panel that speaks HTTP: %v", err)
	}
}

// The name of the panel goes to the server also while the proxy is off.
func TestThePortsOfTheProxy(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	reserved := func(what string, want ...uint16) {
		t.Helper()
		if got := f.engine.ReservedPorts; !slices.Equal(got, want) {
			t.Errorf("%s: %v, not %v", what, got, want)
		}
	}
	reserved("without a proxy")
	if _, err := f.Turn(ctx, Settings{HTTPPort: 8080, HTTPSPort: 8443}); err != nil {
		t.Fatal(err)
	}
	reserved("with a proxy", 80, 443, 8080, 8443)
	if err := f.Off(ctx); err != nil {
		t.Fatal(err)
	}
	reserved("after turning it off")
	if _, err := f.Turn(ctx, Settings{HTTPPort: 80, HTTPSPort: 8443}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetDomain(ctx, 0, Draft{Host: "panel.example.com", Kind: KindPanel, TLS: TLSAutomatic}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Turn(ctx, Settings{HTTPPort: 80, HTTPSPort: 9443}); err != nil {
		t.Fatal(err)
	}
	if err := f.Off(ctx); err != nil {
		t.Fatal(err)
	}
	reserved("after turning off the one of the panel", 80, 443, 8443, 9443)
}

// Somebody could wait for the moment in which an administrator creates the
// application again.
func TestADomainWhoseApplicationIsGone(t *testing.T) {
	f, ctx := on(t), t.Context()
	d, err := f.SetDomain(ctx, 0, Draft{Host: "strong.example.com", Kind: KindContainer, Container: "strong", Port: 80, TLS: TLSAutomatic}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.engine.RemoveContainer(ctx, "strong", docker.RemoveOptions{Force: true, AllowHostAccess: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetDomain(ctx, d.ID, web("strong.example.com"), false); err == nil {
		t.Error("an operator took the domain of an application with access")
	}
	if _, err := f.DeleteDomain(ctx, d.ID, false); err == nil {
		t.Error("an operator deleted the domain of an application with access")
	}
}

// Events that do not end cannot keep the proxy as it was. And the address of an
// application with access can be of another container at once.
func TestTheProxyDoesNotWaitForever(t *testing.T) {
	f, ctx := on(t), t.Context()
	if _, err := f.SetDomain(ctx, 0, Draft{Host: "strong.example.com", Kind: KindContainer, Container: "strong", Port: 80, TLS: TLSAutomatic}, true); err != nil {
		t.Fatal(err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "strong:80") })
	strong, err := f.engine.Container(ctx, "strong")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		event docker.Event
		want  bool
	}{
		{docker.Event{Type: "container", Action: "die", ID: strong.ID}, true},
		{docker.Event{Type: "container", Action: "destroy", ID: strong.ID}, true},
		{docker.Event{Type: "container", Action: "start", ID: strong.ID}, false},
		{docker.Event{Type: "container", Action: "die", ID: "another"}, false},
		{docker.Event{Type: "network", Action: "die", ID: strong.ID}, false},
	} {
		if got := f.urgent(test.event); got != test.want {
			t.Errorf("%+v is urgent: %v", test.event, got)
		}
	}

	f = calmFixture(t, 40*time.Millisecond)
	if _, err := f.Turn(ctx, Settings{HTTPPort: 80, HTTPSPort: 443}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetDomain(ctx, 0, web("shop.example.com"), true); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"shop-web-1", "shop-web-2"} {
		if err := f.engine.RemoveContainer(ctx, name, docker.RemoveOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	events, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		for events.Err() == nil {
			f.engine.Emit(docker.Event{Type: "container", Action: "start"})
			time.Sleep(5 * time.Millisecond)
		}
	}()
	f.wanted(t, func(spec docker.ProxySpec) bool { return !strings.Contains(string(spec.Config), "shop-web-1") })
}

// An operator cannot write a domain for something that does not exist yet and
// wait. But an application can get access to the server later.
func TestAnApplicationThatGetsAccessLater(t *testing.T) {
	f, ctx := on(t), t.Context()
	draft := Draft{Host: "blog.example.com", Kind: KindContainer, Container: "blog", Port: 80, TLS: TLSAutomatic}
	d, err := f.SetDomain(ctx, 0, draft, false)
	if err != nil {
		t.Fatal(err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "blog:80") })
	if err := f.engine.RemoveContainer(ctx, "blog", docker.RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	f.engine.Add(docker.Container{Name: "blog", State: docker.StateRunning, HostAccess: []string{docker.HostPrivileged}, Networks: in("blog")})
	f.engine.Emit(docker.Event{Type: "container", Action: "start"})
	f.wanted(t, func(spec docker.ProxySpec) bool { return !strings.Contains(string(spec.Config), "blog:80") })
	if list, err := f.Domains(ctx); err != nil || list[0].Problem != NotAllowed || !list[0].Access {
		t.Errorf("%+v, %v", list, err)
	}
	if _, err := f.SetDomain(ctx, d.ID, draft, true); err != nil {
		t.Fatal(err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "blog:80") })
}

// A stack has its containers some time after somebody creates it with a domain.
func TestAStackWithoutContainersYet(t *testing.T) {
	f, ctx := on(t), t.Context()
	draft := Draft{Host: "new.example.com", Kind: KindService, Stack: "new", Service: "app", Port: 80, TLS: TLSNone}
	if _, err := f.SetDomain(ctx, 0, draft, false); err == nil {
		t.Error("a stack that does not exist has a domain")
	} else if code, _ := problemOf(err); code != "domain.target_missing" {
		t.Errorf("a stack that does not exist: %v", err)
	}
	if _, err := f.db.CreateStack(ctx, store.LocalServer, "new", "services: {}", ""); err != nil {
		t.Fatal(err)
	}
	if d, err := f.SetDomain(ctx, 0, draft, false); err != nil || d.Problem != docker.PlaceMissing {
		t.Fatalf("%+v, %v", d, err)
	}
	app := docker.Container{Name: "new-app-1", State: docker.StateRunning, Project: "new", Service: "app", Networks: in("new_default")}
	f.engine.Add(app)
	f.engine.Emit(docker.Event{Type: "container", Action: "start"})
	proxy := f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "new-app-1:80") })
	if !slices.Equal(proxy.Networks, []string{"new_default"}) {
		t.Errorf("the proxy is in %v", proxy.Networks)
	}

	// The access that its containers bring still needs somebody who can give it.
	strong := app
	strong.Name, strong.Service, strong.HostAccess = "new-root-1", "root", []string{docker.HostPrivileged}
	draft.Host, draft.Service = "root.example.com", "root"
	if _, err := f.SetDomain(ctx, 0, draft, false); err != nil {
		t.Fatal(err)
	}
	f.engine.Add(strong)
	f.engine.Emit(docker.Event{Type: "container", Action: "start"})
	list, err := f.Domains(ctx)
	if err != nil || len(list) != 2 || list[1].Problem != NotAllowed {
		t.Errorf("%+v, %v", list, err)
	}
	if last := f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "root.example.com") }); strings.Contains(string(last.Config), "new-root-1") {
		t.Errorf("the proxy sends visits to an application with access:\n%s", last.Config)
	}
}

func TestAContainerWithAnotherName(t *testing.T) {
	f, ctx := on(t), t.Context()
	if _, err := f.SetDomain(ctx, 0, Draft{Host: "blog.example.com", Kind: KindContainer, Container: "blog", Port: 80, TLS: TLSNone}, false); err != nil {
		t.Fatal(err)
	}
	if err := f.engine.RemoveContainer(ctx, "blog", docker.RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	f.engine.Add(docker.Container{Name: "news", State: docker.StateRunning, Networks: in("blog")})
	if err := f.RenameContainer(ctx, "blog", "news"); err != nil {
		t.Fatal(err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "news:80") })
	if list, err := f.Domains(ctx); err != nil || len(list) != 1 || list[0].Container != "news" || list[0].Problem != "" {
		t.Errorf("%+v, %v", list, err)
	}
}

func TestAStackThatIsGone(t *testing.T) {
	f, ctx := on(t), t.Context()
	if _, err := f.SetDomain(ctx, 0, web("shop.example.com"), true); err != nil {
		t.Fatal(err)
	}
	if deleted, err := f.ForgetStack(ctx, "shop"); err != nil || deleted != 1 {
		t.Errorf("deleted %d, %v", deleted, err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool { return !strings.Contains(string(spec.Config), "shop.example.com") })
}

func TestTurningTheProxyOff(t *testing.T) {
	f, ctx := on(t), t.Context()
	d, err := f.SetDomain(ctx, 0, web("shop.example.com"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Off(ctx); err != nil {
		t.Fatal(err)
	}
	if status, err := f.Status(ctx); err != nil || status.Settings != nil {
		t.Errorf("%+v, %v", status, err)
	}
	if list, err := f.Domains(ctx); err != nil || len(list) != 1 || list[0].Signed.State != SignedUnknown {
		t.Errorf("%+v, %v", list, err)
	}
	if _, err := f.Turn(ctx, Settings{HTTPPort: 80, HTTPSPort: 443}); err != nil {
		t.Fatal(err)
	}
	f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "shop.example.com") })
	if err := f.Off(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.DeleteDomain(ctx, d.ID, true); err != nil {
		t.Errorf("a server without a proxy keeps its domains for ever: %v", err)
	}
}

func TestHowTheProxyCanBe(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	root, key := signedFor(t, time.Now().AddDate(1, 0, 0), "ca.example.com")
	for name, test := range map[string]struct {
		settings Settings
		want     string
	}{
		"no ports":         {Settings{}, "httpPort too_small, httpsPort duplicate, httpsPort too_small"},
		"one port":         {Settings{HTTPPort: 80, HTTPSPort: 80}, "httpsPort duplicate"},
		"a name":           {Settings{HTTPPort: 80, HTTPSPort: 443, Address: "localhost"}, "address invalid_format"},
		"HTTP":             {Settings{HTTPPort: 80, HTTPSPort: 443, Authority: "http://ca.example.com/dir"}, "authority invalid_format"},
		"a placeholder":    {Settings{HTTPPort: 80, HTTPSPort: 443, Authority: "https://ca.example.com/{env.X}"}, "authority invalid_format"},
		"a root for no CA": {Settings{HTTPPort: 80, HTTPSPort: 443, Root: root}, "authorityRoot not_allowed"},
		"not a root":       {Settings{HTTPPort: 80, HTTPSPort: 443, Authority: "https://ca.example.com/dir", Root: key}, "authorityRoot invalid_format"},
	} {
		_, err := f.Turn(ctx, test.settings)
		code, fields := problemOf(err)
		slices.Sort(fields)
		if code != "request.invalid" || strings.Join(fields, ", ") != test.want {
			t.Errorf("%s: %s %v", name, code, fields)
		}
	}
	status, err := f.Turn(ctx, Settings{HTTPPort: 8080, HTTPSPort: 8443, Address: "[::1]", Authority: "https://ca.example.com/dir", Root: root})
	if err != nil || status.Settings.Address != "::1" {
		t.Fatalf("%+v, %v", status.Settings, err)
	}
	private := web("shop.local")
	if _, err := f.SetDomain(ctx, 0, private, true); err != nil {
		t.Errorf("another authority can sign a private name: %v", err)
	}
	proxy := f.wanted(t, func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), "shop.local") })
	if len(proxy.Files) != 1 || proxy.HTTPSPort != 8443 || proxy.Address != "::1" {
		t.Errorf("the proxy has %d files, and listens on %s, %d", len(proxy.Files), proxy.Address, proxy.HTTPSPort)
	}
	for name := range proxy.Files {
		if !strings.Contains(string(proxy.Config), docker.ProxyFiles+"/"+name) {
			t.Errorf("the configuration does not name %s", name)
		}
	}
	if _, err := f.Turn(ctx, Settings{HTTPPort: 80, HTTPSPort: 443}); err == nil {
		t.Error("Let's Encrypt has to sign a private name")
	}
}

func TestCertificatesOfPeople(t *testing.T) {
	f, ctx := on(t), t.Context()
	soon := time.Now().AddDate(0, 1, 0)
	chain, key := signedFor(t, soon, "example.com", "*.example.com")
	_, other := signedFor(t, soon, "example.com")
	old, oldKey := signedFor(t, time.Now().Add(-time.Hour), "example.com")
	none, noneKey := signedFor(t, soon)
	for name, test := range map[string]struct{ chain, key, want string }{
		"nothing":                  {"", "", "chain invalid_format"},
		"a key for a certificate":  {key, key, "chain invalid_format"},
		"no key":                   {chain, chain, "key invalid_format"},
		"the key of another one":   {chain, other, "key other_certificate"},
		"one that ended":           {old, oldKey, "chain expired"},
		"one without a name":       {none, noneKey, "chain no_names"},
		"a key with a password":    {chain, strings.ReplaceAll(key, "PRIVATE KEY", "ENCRYPTED PRIVATE KEY"), "key encrypted"},
		"a certificate that is no": {"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----", key, "chain invalid_format"},
	} {
		_, err := f.SetCertificate(ctx, 0, test.chain, test.key, true)
		if code, fields := problemOf(err); code != "request.invalid" || strings.Join(fields, ", ") != test.want {
			t.Errorf("%s: %s %v", name, code, fields)
		}
	}

	c, err := f.SetCertificate(ctx, 0, "a comment\n"+chain, key, false)
	if err != nil || !slices.Equal(c.Names, []string{"example.com", "*.example.com"}) || c.State != SignedValid {
		t.Fatalf("%+v, %v", c, err)
	}
	stored, err := f.db.Certificates(ctx, store.LocalServer)
	if err != nil || strings.Contains(string(stored[0].Secret), "PRIVATE KEY") {
		t.Errorf("the key is stored as it is, %v", err)
	}
	draft := web("shop.example.com")
	draft.TLS, draft.Certificate = TLSOwn, c.ID
	if d, err := f.SetDomain(ctx, 0, draft, false); err != nil || d.Signed.State != SignedValid {
		t.Fatalf("%+v, %v", d, err)
	}
	has := func(key string) func(spec docker.ProxySpec) bool {
		quoted, _ := json.Marshal(key)
		return func(spec docker.ProxySpec) bool { return strings.Contains(string(spec.Config), string(quoted)) }
	}
	f.wanted(t, has(key))
	if err := f.DeleteCertificate(ctx, c.ID); err == nil {
		t.Error("a domain lost its certificate")
	}
	narrow, narrowKey := signedFor(t, soon, "example.com")
	if _, err := f.SetCertificate(ctx, c.ID, narrow, narrowKey, false); err == nil {
		t.Error("the new certificate is not for the domain that uses it")
	}
	again, againKey := signedFor(t, soon, "*.example.com")
	if _, err := f.SetCertificate(ctx, c.ID, again, againKey, false); err != nil {
		t.Error(err)
	}
	f.wanted(t, has(againKey))

	// The one of the panel is only for administrators.
	if _, err := f.SetDomain(ctx, 0, Draft{Host: "panel.example.com", Kind: KindPanel, TLS: TLSOwn, Certificate: c.ID}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetCertificate(ctx, c.ID, again, againKey, false); err == nil {
		t.Error("an operator changed the certificate of the panel")
	}
}

func TestHowACertificateIs(t *testing.T) {
	f, ctx := on(t), t.Context()
	signed, _ := signedFor(t, time.Now().AddDate(0, 3, 0), "ready.example.com")
	line := func(message, host, text string) string {
		out, _ := json.Marshal(map[string]any{"level": "error", "ts": float64(time.Now().Add(time.Minute).Unix()), "logger": "tls.obtain", "msg": message, "identifier": host, "error": text})
		return string(out) + "\n"
	}
	const failed = "could not get certificate from issuer"
	f.engine.Set(func(e *dockertest.Fake) {
		e.ProxyFiles = map[string][]byte{
			"caddy/certificates/acme-v02.api.letsencrypt.org-directory/ready.example.com/ready.example.com.crt": []byte(signed),
			tlsLog: []byte("not JSON\n" +
				line(failed, "dns.example.com", "[dns.example.com] Obtain: authorization failed: HTTP 400 urn:ietf:params:acme:error:dns - DNS problem: NXDOMAIN looking up A for dns.example.com") +
				line(failed, "far.example.com", `performing request: Get "https://acme-v02.api.letsencrypt.org/directory": dial tcp: i/o timeout`) +
				line(failed, "done.example.com", "HTTP 429 urn:ietf:params:acme:error:rateLimited - too many") +
				line("certificate obtained successfully", "done.example.com", "") +
				line(failed, "left.example.com", "[left.example.com] solving challenges: context canceled (ca=https://acme-v02.api.letsencrypt.org/directory)") +
				line(failed, "again.example.com", "HTTP 403 urn:ietf:params:acme:error:caa - CAA record prevents issuance") +
				line(failed, "again.example.com", "[again.example.com] finalizing order: context canceled")),
		}
	})
	for host, want := range map[string]Signed{
		"ready.example.com": {State: SignedValid},
		"dns.example.com":   {State: SignedFailed, Refused: RefusedDNS, Detail: "DNS problem: NXDOMAIN looking up A for dns.example.com"},
		"far.example.com":   {State: SignedFailed, Refused: RefusedUnreachable, Detail: `performing request: Get "https://acme-v02.api.letsencrypt.org/directory": dial tcp: i/o timeout`},
		"done.example.com":  {State: SignedPending},
		// Another change of the proxy ended its try. What the authority said before is still true.
		"left.example.com":  {State: SignedPending},
		"again.example.com": {State: SignedFailed, Refused: RefusedCAA, Detail: "CAA record prevents issuance"},
	} {
		d, err := f.SetDomain(ctx, 0, web(host), false)
		if err != nil {
			t.Fatal(err)
		}
		got := d.Signed
		if want.State == SignedValid {
			if got.EndsAt.IsZero() || got.Issuer != "Somebody" {
				t.Errorf("%s: %+v", host, got)
			}
			got = Signed{State: got.State}
		}
		if got != want {
			t.Errorf("%s: %+v", host, got)
		}
	}
	if got := folderOf("https://127.0.0.1:14000/dir"); got != "127.0.0.1-14000-dir" {
		t.Errorf("the folder of an authority with a port is %s", got)
	}
}
