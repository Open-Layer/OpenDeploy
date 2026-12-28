package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/config"
)

// logBuffer collects the log of a server that writes from several goroutines.
type logBuffer struct {
	mu      sync.Mutex
	content bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.content.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.content.String()
}

// lines returns the lines of the log that have a message.
func (b *logBuffer) lines(t *testing.T, message string) []map[string]any {
	t.Helper()
	var found []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(b.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("the log has a line that is not JSON: %q", line)
		}
		if entry["msg"] == message {
			found = append(found, entry)
		}
	}
	return found
}

const healthPath = "/api/v1/health"

func newTestServer(t *testing.T, cfg config.Config) (*Server, *logBuffer) {
	t.Helper()
	done := func(context.Context, *struct{}) (spec.None, error) { return spec.None{}, nil }
	reg := spec.NewRegistry(spec.Info{Title: "Test", Version: "1"}, "/api/v1")
	spec.Handle(reg, spec.Operation{ID: "meta.health", Method: "GET", Path: "/health", Tag: "Meta", Summary: "Works.", Permission: spec.Public},
		func(context.Context, *struct{}) (map[string]string, error) {
			return map[string]string{"status": "ok"}, nil
		})
	spec.Handle(reg, spec.Operation{ID: "things.change", Method: "POST", Path: "/things", Tag: "Things", Summary: "Changes.", Permission: spec.Public}, done)
	spec.Handle(reg, spec.Operation{ID: "things.fail", Method: "GET", Path: "/fail", Tag: "Things", Summary: "Fails.", Permission: spec.Public},
		func(context.Context, *struct{}) (spec.None, error) {
			return spec.None{}, errors.New("the secret cause")
		})
	spec.Handle(reg, spec.Operation{ID: "things.panic", Method: "GET", Path: "/panic", Tag: "Things", Summary: "Panics.", Permission: spec.Public},
		func(context.Context, *struct{}) (spec.None, error) { panic("the secret panic") })

	logs := &logBuffer{}
	return New(Options{
		Config:     cfg,
		Logger:     slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Registry:   reg,
		UI:         http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("interface")) }),
		Agents:     http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }),
		AgentsPath: "/mcp",
		QuietPaths: []string{healthPath}, SecretPaths: []string{"/api/v1/hooks/"},
	}), logs
}

func send(s *Server, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func problem(t *testing.T, w *httptest.ResponseRecorder) spec.Problem {
	t.Helper()
	var p spec.Problem
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("the answer is not a problem: %v; body: %s", err, w.Body)
	}
	return p
}

func TestSecurityHeaders(t *testing.T) {
	s, _ := newTestServer(t, config.Config{})
	for _, target := range []string{"/", "/containers", healthPath, "/api/v1/nothing"} {
		w := send(s, "GET", target, nil)
		want := map[string]string{
			"Content-Security-Policy":      contentSecurityPolicy,
			"X-Content-Type-Options":       "nosniff",
			"X-Frame-Options":              "DENY",
			"Referrer-Policy":              "no-referrer",
			"Cross-Origin-Opener-Policy":   "same-origin",
			"Cross-Origin-Resource-Policy": "same-origin",
		}
		for name, value := range want {
			if got := w.Header().Get(name); got != value {
				t.Errorf("%s: %s = %q, want %q", target, name, got, value)
			}
		}
		if w.Header().Get("Permissions-Policy") == "" {
			t.Errorf("%s: no Permissions-Policy", target)
		}
	}
}

func TestThePolicyAllowsNothingFromOtherOrigins(t *testing.T) {
	for _, forbidden := range []string{"unsafe-inline", "unsafe-eval", "http:", "https:", "*"} {
		if strings.Contains(contentSecurityPolicy, forbidden) {
			t.Errorf("the content security policy has %q", forbidden)
		}
	}
}

func TestRoutes(t *testing.T) {
	s, _ := newTestServer(t, config.Config{})
	if w := send(s, "GET", "/containers", nil); w.Body.String() != "interface" {
		t.Errorf("a path of the interface answered %q", w.Body)
	}
	if w := send(s, "GET", healthPath, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Errorf("the API answered %d %s", w.Code, w.Body)
	}
	w := send(s, "GET", "/api/nothing", nil)
	if p := problem(t, w); w.Code != http.StatusNotFound || p.Code != "request.not_found" {
		t.Errorf("an unknown path of the API must be a problem and not the interface: %d %+v", w.Code, p)
	}
	if w := send(s, "POST", "/mcp", nil); w.Code != http.StatusAccepted {
		t.Errorf("the agents got %d %s", w.Code, w.Body)
	}
	// A program that looks for another way to log in would not understand the
	// page of the interface.
	if w := send(s, "GET", "/.well-known/oauth-protected-resource/mcp", nil); w.Code != http.StatusNotFound || problem(t, w).Code != "request.not_found" {
		t.Errorf("what the panel does not have: %d %s", w.Code, w.Body)
	}
}

func TestRequestID(t *testing.T) {
	s, _ := newTestServer(t, config.Config{})
	hex16 := regexp.MustCompile(`^[0-9a-f]{16}$`)

	first := send(s, "GET", "/api/v1/nothing", map[string]string{"X-Request-Id": "chosen-by-the-client"})
	second := send(s, "GET", "/api/v1/nothing", nil)
	a, b := first.Header().Get("X-Request-Id"), second.Header().Get("X-Request-Id")
	if !hex16.MatchString(a) || !hex16.MatchString(b) || a == b {
		t.Errorf("identifiers %q and %q", a, b)
	}
	if got := problem(t, first).RequestID; got != a {
		t.Errorf("the problem has the identifier %q and the header %q", got, a)
	}
}

func TestRequestsFromOtherSitesAreRefused(t *testing.T) {
	s, _ := newTestServer(t, config.Config{})
	cases := []struct {
		name    string
		method  string
		target  string
		headers map[string]string
		status  int
	}{
		{"same origin", "POST", "/api/v1/things", map[string]string{"Sec-Fetch-Site": "same-origin"}, 204},
		{"not a browser", "POST", "/api/v1/things", nil, 204},
		{"another site", "POST", "/api/v1/things", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"another subdomain", "POST", "/api/v1/things", map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"another origin without the modern header", "POST", "/api/v1/things", map[string]string{"Origin": "https://other.example"}, 403},
		{"an agent", "POST", "/mcp", nil, 202},
		{"the page of another site as an agent", "POST", "/mcp", map[string]string{"Origin": "https://other.example"}, 403},
		{"reading from another site", "GET", healthPath, map[string]string{"Sec-Fetch-Site": "cross-site"}, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := send(s, tc.method, tc.target, tc.headers)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d; body: %s", w.Code, tc.status, w.Body)
			}
			if tc.status == http.StatusForbidden {
				if p := problem(t, w); p.Code != "request.cross_origin" {
					t.Errorf("problem = %+v", p)
				}
			}
		})
	}
}

func TestInternalErrorsReachTheLogAndNotTheClient(t *testing.T) {
	s, logs := newTestServer(t, config.Config{})

	w := send(s, "GET", "/api/v1/fail", nil)
	p := problem(t, w)
	if w.Code != http.StatusInternalServerError || p.Code != "internal" || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("unexpected answer: %d %s", w.Code, w.Body)
	}
	failures := logs.lines(t, "request failed")
	if len(failures) != 1 || failures[0]["error"] != "the secret cause" || failures[0]["operation"] != "things.fail" || failures[0]["request_id"] != p.RequestID {
		t.Errorf("unexpected log: %v", failures)
	}
}

func TestAPanicBecomesAProblem(t *testing.T) {
	s, logs := newTestServer(t, config.Config{})

	w := send(s, "GET", "/api/v1/panic", nil)
	p := problem(t, w)
	if w.Code != http.StatusInternalServerError || p.Code != "internal" || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("unexpected answer: %d %s", w.Code, w.Body)
	}
	panics := logs.lines(t, "panic while answering a request")
	if len(panics) != 1 || panics[0]["panic"] != "the secret panic" || panics[0]["stack"] == "" {
		t.Errorf("unexpected log: %v", panics)
	}
	requests := logs.lines(t, "request")
	if len(requests) != 1 || requests[0]["status"] != float64(500) {
		t.Errorf("the request was not logged with its status: %v", requests)
	}
}

func TestTheLogHasNoQueryAndKeepsHealthChecksQuiet(t *testing.T) {
	s, logs := newTestServer(t, config.Config{})
	send(s, "GET", "/api/v1/nothing?token=do-not-log-me", map[string]string{"Authorization": "Bearer do-not-log-me", "Cookie": "session=do-not-log-me"})
	send(s, "GET", healthPath, nil)
	send(s, "POST", "/api/v1/hooks/do-not-log-me", nil)

	if strings.Contains(logs.String(), "do-not-log-me") {
		t.Errorf("the log has a secret of the request: %s", logs.String())
	}
	requests := logs.lines(t, "request")
	if len(requests) != 3 || requests[2]["path"] != "/api/v1/hooks/…" {
		t.Fatalf("requests in the log: %v", requests)
	}
	if requests[0]["path"] != "/api/v1/nothing" || requests[0]["level"] != "INFO" || requests[0]["status"] != float64(404) {
		t.Errorf("unexpected line: %v", requests[0])
	}
	if requests[1]["path"] != healthPath || requests[1]["level"] != "DEBUG" {
		t.Errorf("a health check that works must be quiet: %v", requests[1])
	}
	for _, field := range []string{"method", "bytes", "ms", "remote", "request_id"} {
		if _, ok := requests[0][field]; !ok {
			t.Errorf("the line has no %q: %v", field, requests[0])
		}
	}
}

func autoConfig(t *testing.T, hosts ...string) config.Config {
	t.Helper()
	return config.Config{Listen: "127.0.0.1:0", DataDir: t.TempDir(), TLS: config.TLSAuto, TLSHosts: hosts}
}

func TestSelfSignedCertificate(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cfg := autoConfig(t, "panel.example.test", "192.0.2.10")

	cert, created, err := loadCertificate(cfg, now)
	if err != nil || !created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	leaf, err := leafOf(cert)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"localhost", "panel.example.test"} {
		if !slices.Contains(leaf.DNSNames, name) {
			t.Errorf("the certificate is not valid for %s: %v", name, leaf.DNSNames)
		}
	}
	for _, address := range []string{"127.0.0.1", "::1", "192.0.2.10"} {
		if !slices.ContainsFunc(leaf.IPAddresses, net.ParseIP(address).Equal) {
			t.Errorf("the certificate is not valid for %s: %v", address, leaf.IPAddresses)
		}
	}
	if leaf.IsCA {
		t.Error("the certificate can sign other certificates")
	}
	if got := leaf.NotAfter.Sub(now); got != certLifetime {
		t.Errorf("lifetime = %v", got)
	}

	certPath, keyPath := certificatePaths(cfg)
	for path, limit := range map[string]os.FileMode{keyPath: 0o077, filepath.Dir(keyPath): 0o077, certPath: 0o022} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode&limit != 0 {
			t.Errorf("%s has the permissions %v", path, mode)
		}
	}

	again, created, err := loadCertificate(cfg, now.Add(24*time.Hour))
	if err != nil || created || !bytes.Equal(again.Certificate[0], cert.Certificate[0]) {
		t.Errorf("a valid certificate was replaced: created = %v, err = %v", created, err)
	}

	// A new container has another name. The certificate must not depend on
	// it, or every upgrade would change it.
	if hostname, _ := os.Hostname(); hostname != "" && hostname != "localhost" && slices.Contains(leaf.DNSNames, hostname) {
		t.Errorf("the certificate has the name of the host, %q, which changes with every container", hostname)
	}

	if _, created, err = loadCertificate(cfg, now.Add(certLifetime-renewBefore+time.Hour)); err != nil || !created {
		t.Errorf("a certificate that is about to end was kept: created = %v, err = %v", created, err)
	}

	cfg.TLSHosts = append(cfg.TLSHosts, "other.example.test")
	if _, created, err = loadCertificate(cfg, now.Add(certLifetime)); err != nil || !created {
		t.Errorf("a certificate without a configured name was kept: created = %v, err = %v", created, err)
	}
}

func TestCustomCertificate(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "panel.crt"), filepath.Join(dir, "panel.key")
	if err := createCertificate(certPath, keyPath, []string{"panel.example.test"}, nil, now); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: t.TempDir(), TLS: config.TLSCustom, TLSCert: certPath, TLSKey: keyPath}

	cert, created, err := loadCertificate(cfg, now)
	if err != nil || created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	if leaf, _ := leafOf(cert); leaf == nil || leaf.DNSNames[0] != "panel.example.test" {
		t.Errorf("unexpected certificate: %+v", leaf)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, tlsDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the panel created its own certificate although the operator gave one")
	}

	cfg.TLSKey = filepath.Join(dir, "missing.key")
	if _, _, err := loadCertificate(cfg, now); err == nil {
		t.Error("a missing key did not fail")
	}
}

// start runs a server and returns its configuration with the real address.
func start(t *testing.T, cfg config.Config) (config.Config, func() error) {
	t.Helper()
	s, _ := newTestServer(t, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- s.Run(ctx) }()

	wait, giveUp := context.WithTimeout(context.Background(), 10*time.Second)
	defer giveUp()
	addr := s.Addr(wait)
	if addr == nil {
		cancel()
		t.Fatalf("the server did not start: %v", <-stopped)
	}
	cfg.Listen = addr.String()

	// The test can stop the server, and the cleanup stops it if the test did
	// not. Both get the same result.
	var once sync.Once
	var result error
	stop := func() error {
		once.Do(func() {
			cancel()
			select {
			case result = <-stopped:
			case <-time.After(15 * time.Second):
				result = errors.New("the server did not stop")
			}
		})
		return result
	}
	t.Cleanup(func() { _ = stop() })
	return cfg, stop
}

func TestRunServesHTTPSAndStops(t *testing.T) {
	cfg, stop := start(t, autoConfig(t))

	certPath, _ := certificatePaths(cfg)
	trust, err := pinned(certPath)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: trust}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()

	response, err := client.Get("https://" + cfg.Listen + "/containers")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != "interface" {
		t.Errorf("status %d, body %q", response.StatusCode, body)
	}
	if response.TLS == nil || response.TLS.Version < tls.VersionTLS12 {
		t.Errorf("unexpected TLS state: %+v", response.TLS)
	}
	// A browser applies it to every port of the server, and there it would
	// stop the applications that answer over plain HTTP.
	if got := response.Header.Get("Strict-Transport-Security"); got != "" {
		t.Errorf("the panel asks for HTTPS in the other ports of the server: %q", got)
	}

	if err := Probe(context.Background(), cfg, healthPath); err != nil {
		t.Errorf("the health check fails against a panel that works: %v", err)
	}
	if err := Probe(context.Background(), cfg, "/api/v1/nothing"); err == nil {
		t.Error("the health check accepts an answer that is not 200")
	}

	plain := &http.Client{Timeout: 5 * time.Second}
	defer plain.CloseIdleConnections()
	if response, err := plain.Get("http://" + cfg.Listen + "/"); err == nil {
		_ = response.Body.Close()
		if response.StatusCode == http.StatusOK {
			t.Error("the panel answered a plain HTTP request on its HTTPS port")
		}
	}

	if err := stop(); err != nil {
		t.Errorf("Run returned %v after a normal stop", err)
	}
	if err := Probe(context.Background(), cfg, healthPath); err == nil {
		t.Error("the health check passes against a panel that stopped")
	}
}

func TestTheHealthCheckOnlyTrustsTheCertificateOfThePanel(t *testing.T) {
	cfg, _ := start(t, autoConfig(t))

	// Another data directory has another certificate.
	other := autoConfig(t)
	other.Listen = cfg.Listen
	if _, _, err := loadCertificate(other, time.Now()); err != nil {
		t.Fatal(err)
	}
	err := Probe(context.Background(), other, healthPath)
	if err == nil || !strings.Contains(err.Error(), "did not present the certificate of the panel") {
		t.Errorf("err = %v, want a refusal of the certificate", err)
	}
}

func TestRunServesPlainHTTPWhenAsked(t *testing.T) {
	cfg, stop := start(t, config.Config{Listen: "127.0.0.1:0", DataDir: t.TempDir(), TLS: config.TLSOff})

	if err := Probe(context.Background(), cfg, healthPath); err != nil {
		t.Errorf("the health check fails: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, tlsDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the panel created a certificate that it does not use")
	}
	if err := stop(); err != nil {
		t.Errorf("Run returned %v after a normal stop", err)
	}
}

func TestRunFailsWhenTheAddressIsTaken(t *testing.T) {
	cfg, _ := start(t, config.Config{Listen: "127.0.0.1:0", DataDir: t.TempDir(), TLS: config.TLSOff})

	second, _ := newTestServer(t, cfg)
	err := second.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "listen on") {
		t.Errorf("err = %v, want a failure to listen", err)
	}
}

// Only the proxy that has the secret says who the client is. Otherwise whoever
// tries passwords would write another address in each request.
func TestTheAddressBehindTheProxy(t *testing.T) {
	seen, leaked := "", ""
	h := forwarding{header: "OpenDeploy-Proxy", secret: "between-us"}.handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen, leaked = r.RemoteAddr, r.Header.Get("OpenDeploy-Proxy")
	}))
	const direct = "172.18.0.5:4711"
	for name, test := range map[string]struct {
		secrets, forwarded []string
		want               string
	}{
		"nobody says it":           {nil, nil, direct},
		"a client writes it":       {nil, []string{"198.51.100.7"}, direct},
		"with another secret":      {[]string{"guess"}, []string{"198.51.100.7"}, direct},
		"with an empty one":        {[]string{""}, []string{"198.51.100.7"}, direct},
		"with two":                 {[]string{"between-us", "guess"}, []string{"198.51.100.7"}, direct},
		"the proxy":                {[]string{"between-us"}, []string{"198.51.100.7"}, "198.51.100.7:0"},
		"the proxy, after another": {[]string{"between-us"}, []string{"203.0.113.1", "203.0.113.2, 198.51.100.7"}, "198.51.100.7:0"},
		"the proxy, with IPv6":     {[]string{"between-us"}, []string{"2001:db8::7"}, "[2001:db8::7]:0"},
		"the proxy, without one":   {[]string{"between-us"}, nil, direct},
		"the proxy, with a name":   {[]string{"between-us"}, []string{"example.com"}, direct},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = direct
		r.Header["Opendeploy-Proxy"], r.Header["X-Forwarded-For"] = test.secrets, test.forwarded
		h.ServeHTTP(httptest.NewRecorder(), r)
		if seen != test.want {
			t.Errorf("%s: %s", name, seen)
		}
		if leaked != "" {
			t.Errorf("%s: the secret goes on", name)
		}
	}
	// Without a secret, nobody has it.
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = direct
	r.Header.Set("OpenDeploy-Proxy", "")
	r.Header.Set("X-Forwarded-For", "198.51.100.7")
	forwarding{header: "OpenDeploy-Proxy"}.handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r.RemoteAddr })).ServeHTTP(httptest.NewRecorder(), r)
	if seen != direct {
		t.Errorf("a panel without a secret believes %s", seen)
	}
}

func TestTheCertificateThatTheProxyKnows(t *testing.T) {
	cfg := config.Config{Listen: "127.0.0.1:0", DataDir: t.TempDir(), TLS: config.TLSAuto}
	der, name, err := Shown(cfg)
	if err != nil || name != "localhost" {
		t.Fatalf("%q, %v", name, err)
	}
	// It is the one that the server shows.
	cert, created, err := loadCertificate(cfg, time.Now())
	if err != nil || created || !bytes.Equal(cert.Certificate[0], der) {
		t.Errorf("the server shows another one: %v, %v", created, err)
	}
	cfg.TLS = config.TLSOff
	if der, _, err := Shown(cfg); der != nil || err != nil {
		t.Errorf("a panel without HTTPS shows %d bytes, %v", len(der), err)
	}
}
