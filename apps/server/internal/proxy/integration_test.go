//go:build integration

package proxy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/compose"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func TestMain(m *testing.M) { os.Exit(dockertest.Run(m)) }

// authority is Pebble, the one that Let's Encrypt has for tests. It asks the
// server of each name for the answer of the challenge, as the real one does.
const authority = "ghcr.io/letsencrypt/pebble:2.10.3@sha256:0c81f05db371f436c97fb894bd6d2ab8fc9c8e2ce40f8bef8a8e15941bcd75ef"

// certificateOf creates a certificate for a name, which is its own root too.
func certificateOf(t *testing.T, name string) (certificate, key string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "The authority of the tests"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(0, 0, 2),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, DNSNames: []string{name},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret}))
}

func indented(text string) string {
	return strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n      ")
}

func deploy(ctx context.Context, t *testing.T, engine docker.Engine, name, file string) {
	t.Helper()
	stack, err := compose.Load(ctx, compose.Source{Name: name, File: file})
	if err != nil {
		t.Fatal(err)
	}
	stack.Spec.Key = []byte("a key of the tests")
	for _, service := range stack.Spec.Services {
		if err := engine.PullImage(ctx, service.Container.Image, nil, docker.ChangeOptions{AllowHostAccess: true}, func(docker.PullProgress) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := engine.DeployStack(ctx, stack.Spec, docker.ChangeOptions{}, func(docker.StackProgress) {}); err != nil {
		t.Fatal(err)
	}
}

// run runs a command in a container, and returns what it wrote.
func run(ctx context.Context, t *testing.T, engine docker.Engine, container string, command ...string) string {
	t.Helper()
	terminal, err := engine.OpenTerminal(ctx, container, docker.TerminalOptions{Command: command, Cols: 400, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	content, _ := io.ReadAll(terminal)
	return strings.TrimSpace(string(content))
}

const labels = "labels: {io.opendeploy.test: '1'}"

func newName() string {
	var random [4]byte
	_, _ = rand.Read(random[:])
	return "opendeploy-test-" + hex.EncodeToString(random[:])
}

// prepare creates the service of a server, and deletes at the end its proxy and
// the stacks of the test, from the last one.
func prepare(t *testing.T, engine docker.Engine, panel *PanelAccess, stacks ...string) (context.Context, *Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(ctx, dir, log)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	background, stop := context.WithCancel(ctx)
	s := New(background, Options{Store: db, Box: box, Server: store.LocalServer, Engine: engine, Log: log, Panel: panel, Explain: func(err error) error { return err }})
	t.Cleanup(func() {
		stop()
		s.Wait(10 * time.Second)
		cancel()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		// As the panel itself, the engine would not delete its own container.
		outside := dockertest.Real(t)
		defer func() { _ = outside.Close() }()
		for _, stack := range slices.Backward(stacks) {
			if err := outside.RemoveStack(ctx, stack, true, docker.ChangeOptions{AllowHostAccess: true}); err != nil && !errors.Is(err, docker.ErrNotFound) {
				t.Errorf("clean up: %v", err)
			}
		}
		if err := outside.RemoveProxy(ctx); err != nil {
			t.Errorf("clean up: %v", err)
		}
		if err := outside.RemoveVolume(ctx, docker.ProxyName, docker.ChangeOptions{AllowHostAccess: true}); err != nil && !errors.Is(err, docker.ErrNotFound) {
			t.Errorf("clean up: %v", err)
		}
		_ = db.Close()
		_ = engine.Close()
	})
	return ctx, s
}

func needsNoProxy(t *testing.T, engine docker.Engine) {
	t.Helper()
	if _, err := engine.Proxy(context.Background()); !errors.Is(err, docker.ErrNotFound) {
		t.Skipf("this Docker already has a proxy: %v", err)
	}
}

// addressIn returns the address of the proxy in a network.
func addressIn(ctx context.Context, t *testing.T, engine docker.Engine, network string) string {
	t.Helper()
	proxy, err := engine.Container(ctx, docker.ProxyName)
	if err != nil {
		t.Fatal(err)
	}
	for _, place := range proxy.Networks {
		if place.Name == network {
			return place.IPAddress
		}
	}
	t.Fatalf("the proxy is not in %s", network)
	return ""
}

// The panel speaks HTTPS with a certificate that nobody signed. The proxy only
// trusts that one, says who asks, and gives the secret to nobody else.
func TestIntegrationPanelDomain(t *testing.T) {
	outside := dockertest.Real(t)
	needsNoProxy(t, outside)
	name := newName()
	certificate, key := certificateOf(t, "localhost")
	block, _ := pem.Decode([]byte(certificate))
	access := &PanelAccess{Port: 9700, Secret: "the secret of the tests", Certificate: block.Bytes, Name: "localhost"}

	// A program in the place of the panel, which answers with what it receives.
	file := func(certificate, key string) string {
		return `
services:
  panel:
    image: '` + docker.ProxyImage + `'
    init: true
    command: caddy run --adapter caddyfile --config /etc/caddy/Caddyfile
    configs: [{source: config, target: /etc/caddy/Caddyfile}, {source: certificate, target: /certificate.pem}, {source: key, target: /key.pem}]
    ` + labels + `
  client: {image: 'curlimages/curl:8.17.0', init: true, command: sleep 900, ` + labels + `}
networks: {default: {name: '` + name + `', ` + labels + `}}
configs:
  config:
    content: |
      {
        admin off
        auto_https off
      }
      :9700 {
        tls /certificate.pem /key.pem
        respond "{http.request.host} {http.request.header.OpenDeploy-Proxy} {http.request.header.X-Forwarded-For} {http.request.header.X-Forwarded-Proto}"
      }
  certificate:
    content: |
      ` + indented(certificate) + `
  key:
    content: |
      ` + indented(key) + "\n"
	}
	ctx := context.Background()
	deploy(ctx, t, outside, name, file(certificate, key))
	self, err := outside.Container(ctx, name+"-panel-1")
	if err != nil {
		t.Fatal(err)
	}
	engine := dockertest.RealAs(t, self.ID)
	ctx, s := prepare(t, engine, access, name)
	if _, err := s.Turn(ctx, Settings{Address: "127.0.0.1", HTTPPort: 19880, HTTPSPort: 19843}); err != nil {
		t.Fatal(err)
	}
	host := name + ".example.com"
	if _, err := s.SetDomain(ctx, 0, Draft{Host: host, Kind: KindPanel, TLS: TLSInternal}, true); err != nil {
		t.Fatal(err)
	}
	client := name + "-client-1"
	from := ""
	if found, err := engine.Container(ctx, client); err != nil {
		t.Fatal(err)
	} else if len(found.Networks) == 1 {
		from = found.Networks[0].IPAddress
	}
	ask := func(options ...string) string {
		address := addressIn(ctx, t, engine, name)
		return run(ctx, t, engine, client, append([]string{"curl", "-sk", "-m", "20", "--resolve", "*:443:" + address}, options...)...)
	}
	// What the client writes about itself does not reach the panel.
	want := host + " " + access.Secret + " " + from + " https"
	if got := ask("-H", "OpenDeploy-Proxy: forged", "-H", "X-Forwarded-For: 192.0.2.1", "https://"+host+"/"); got != want {
		t.Errorf("the panel received %q, want %q", got, want)
	}

	// Another program with another certificate, as one that takes the address of the panel.
	forged, forgedKey := certificateOf(t, "localhost")
	deploy(ctx, t, outside, name, file(forged, forgedKey))
	if self, err = outside.Container(ctx, name+"-panel-1"); err != nil {
		t.Fatal(err)
	}
	other := dockertest.RealAs(t, self.ID)
	defer func() { _ = other.Close() }()
	s.changing.Lock()
	s.Engine = other
	s.changing.Unlock()
	if _, err := s.sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ask("-H", "OpenDeploy-Session-Key: half of a session", "-o", "/dev/null", "-w", "%{http_code}", "https://"+host+"/"); got != "502" && got != "503" {
		t.Errorf("the proxy spoke with a program that is not the panel: %q", got)
	}
	// Everybody who sees the containers reads what the proxy writes about it.
	var log strings.Builder
	proxy, err := engine.Container(ctx, docker.ProxyName)
	if err != nil {
		t.Fatal(err)
	}
	reading, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	_ = engine.ContainerLogs(reading, proxy.ID, docker.LogOptions{Tail: 1000}, func(lines []docker.LogLine) error {
		for _, line := range lines {
			log.WriteString(line.Text + "\n")
		}
		return nil
	})
	if text := log.String(); !strings.Contains(text, host) || strings.Contains(text, "half of a session") || strings.Contains(text, access.Secret) {
		t.Errorf("the log of the proxy has no error, or it has a secret:\n%s", text)
	}
}

// The whole way of a domain: the proxy enters the network of the application,
// an authority checks the name through it and signs the certificate, and a
// client that only trusts that authority gets the answer of the application.
func TestIntegrationDomains(t *testing.T) {
	engine := dockertest.Real(t)
	needsNoProxy(t, engine)
	name := newName()
	ctx, s := prepare(t, engine, nil, name, name+"-ca")

	deploy(ctx, t, engine, name, `
services:
  web: {image: 'busybox:stable', init: true, command: 'sh -c "mkdir /www; echo this is $$HOSTNAME > /www/index.html; exec httpd -f -p 3000 -h /www"', hostname: web, `+labels+`}
  client: {image: 'curlimages/curl:8.17.0', init: true, command: sleep 900, `+labels+`}
networks: {default: {name: '`+name+`', `+labels+`}}
`)
	settings := Settings{Address: "127.0.0.1", HTTPPort: 19880, HTTPSPort: 19843}
	if _, err := s.Turn(ctx, settings); err != nil {
		t.Fatal(err)
	}
	host := name + ".example.com"
	draft := Draft{Host: host, Kind: KindService, Stack: name, Service: "web", Port: 3000, TLS: TLSNone}
	d, err := s.SetDomain(ctx, 0, draft, false)
	if err != nil {
		t.Fatal(err)
	}
	address := addressIn(ctx, t, engine, name)
	client := name + "-client-1"
	ask := func(options ...string) string {
		return run(ctx, t, engine, client, append([]string{"curl", "-s", "-m", "20", "--resolve", "*:80:" + address, "--resolve", "*:443:" + address}, options...)...)
	}
	if got := ask("http://" + host + "/"); got != "this is web" {
		t.Fatalf("only HTTP: %q", got)
	}
	if got := ask("-o", "/dev/null", "-w", "%{http_code}", "http://other.example.com/"); got != "404" {
		t.Errorf("a name that nobody has: %q", got)
	}

	// The authority. It reaches the names through the proxy.
	certificate, key := certificateOf(t, "pebble")
	deploy(ctx, t, engine, name+"-ca", `
services:
  pebble:
    image: '`+authority+`'
    container_name: `+name+`-pebble
    command: -config /config.json
    environment: {PEBBLE_VA_NOSLEEP: '1', PEBBLE_WFE_NONCEREJECT: '0'}
    extra_hosts: ['`+host+`:`+address+`', 'www.`+host+`:`+address+`', 'closed.`+host+`:127.0.0.1']
    networks: {default: {aliases: [pebble]}}
    configs: [{source: config, target: /config.json}, {source: certificate, target: /certificate.pem}, {source: key, target: /key.pem}]
    `+labels+`
networks: {default: {name: '`+name+`', external: true}}
configs:
  config:
    content: '{"pebble": {"listenAddress": "0.0.0.0:14000", "managementListenAddress": "0.0.0.0:15000", "certificate": "/certificate.pem", "privateKey": "/key.pem", "httpPort": 80, "tlsPort": 443}}'
  certificate:
    content: |
      `+indented(certificate)+`
  key:
    content: |
      `+indented(key)+`
`)
	settings.Authority, settings.Root = "https://pebble:14000/dir", certificate
	if _, err := s.Turn(ctx, settings); err != nil {
		t.Fatal(err)
	}
	// Somebody has all the names under this one, with another kind of certificate.
	// Each name still gets its own.
	star := draft
	star.Host, star.TLS = "*."+host, TLSInternal
	all, err := s.SetDomain(ctx, 0, star, false)
	if err != nil {
		t.Fatal(err)
	}
	draft.TLS = TLSAutomatic
	if _, err := s.SetDomain(ctx, d.ID, draft, false); err != nil {
		t.Fatal(err)
	}
	www := Draft{Host: "www." + host, Kind: KindRedirect, Redirect: host, TLS: TLSAutomatic}
	if _, err := s.SetDomain(ctx, 0, www, false); err != nil {
		t.Fatal(err)
	}
	closed := draft
	closed.Host = "closed." + host
	if _, err := s.SetDomain(ctx, 0, closed, false); err != nil {
		t.Fatal(err)
	}
	inside := draft
	inside.Host, inside.TLS = "inside."+host, TLSInternal
	if _, err := s.SetDomain(ctx, 0, inside, false); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"*." + host: SignedValid, host: SignedValid, "www." + host: SignedValid, "closed." + host: SignedFailed, "inside." + host: SignedValid}
	states := map[string]Signed{}
	for range 40 {
		list, err := s.Domains(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ready := true
		for _, d := range list {
			states[d.Host] = d.Signed
			ready = ready && d.Signed.State == want[d.Host]
		}
		if ready {
			break
		}
		time.Sleep(2 * time.Second)
	}
	for name, state := range want {
		if states[name].State != state {
			t.Errorf("the certificate of %s is %+v, not %s", name, states[name], state)
		}
	}
	// Caddy chooses in which way it is checked. In one of them, Let's Encrypt says
	// "connection" and Pebble another word.
	if got := states["closed."+host]; (got.Refused != RefusedConnection || !strings.Contains(got.Detail, "connection refused")) &&
		(got.Refused != RefusedAnswer || !strings.Contains(got.Detail, "Failed to connect")) {
		t.Errorf("a name whose server does not answer: %+v", got)
	}
	if t.Failed() {
		content, err := engine.ProxyFile(ctx, tlsLog)
		t.Fatalf("the log of the certificates (%v):\n%s", err, content)
	}

	run(ctx, t, engine, client, "sh", "-c", "curl -sk https://pebble:15000/roots/0 > /tmp/root.pem")
	if got := ask("--cacert", "/tmp/root.pem", "https://"+host+"/"); got != "this is web" {
		t.Errorf("HTTPS: %q", got)
	}
	if got := ask("-o", "/dev/null", "-w", "%{http_code} %{redirect_url}", "http://"+host+"/a?b=c"); got != "308 https://"+host+":19843/a?b=c" {
		t.Errorf("HTTP sends to %q", got)
	}
	if got := ask("--cacert", "/tmp/root.pem", "-o", "/dev/null", "-w", "%{http_code} %{redirect_url}", "https://www."+host+"/a"); got != "308 https://"+host+":19843/a" {
		t.Errorf("www sends to %q", got)
	}
	if got := ask("--cacert", "/tmp/root.pem", "-w", "%{http_code} %{ssl_verify_result}", "https://inside."+host+"/"); !strings.HasPrefix(got, "000") {
		t.Errorf("a client trusts the certificate of the proxy itself: %q", got)
	}

	// A certificate of a person, with a star.
	chain, secret := signedFor(t, time.Now().AddDate(0, 1, 0), "*."+host)
	brought, err := s.SetCertificate(ctx, 0, chain, secret, false)
	if err != nil {
		t.Fatal(err)
	}
	star.TLS, star.Certificate = TLSOwn, brought.ID
	if _, err := s.SetDomain(ctx, all.ID, star, false); err != nil {
		t.Fatal(err)
	}
	if got := ask("-kv", "https://any."+host+"/"); !strings.Contains(got, "issuer: CN=Somebody") || !strings.Contains(got, "this is web") {
		t.Errorf("a certificate of a person: %s", got)
	}
	if got := ask("--cacert", "/tmp/root.pem", "https://"+host+"/"); got != "this is web" {
		t.Errorf("the other domain, after that: %q", got)
	}
	if got := ask("--cacert", "/tmp/root.pem", "-o", "/dev/null", "-w", "%{http_code}", "https://www."+host+"/a"); got != "308" {
		t.Errorf("a name that the certificate is also for, after that: %q", got)
	}

	// The containers of the application are others, and the domain goes on.
	if err := engine.ControlContainer(ctx, name+"-web-1", docker.ActionStop, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return ask("--cacert", "/tmp/root.pem", "-o", "/dev/null", "-w", "%{http_code}", "https://"+host+"/") == "503"
	})
	if err := engine.ControlContainer(ctx, name+"-web-1", docker.ActionStart, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return ask("--cacert", "/tmp/root.pem", "https://"+host+"/") == "this is web" })
}

func waitFor(t *testing.T, ready func() bool) {
	t.Helper()
	for range 20 {
		if ready() {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Error("the proxy did not follow the application")
}
