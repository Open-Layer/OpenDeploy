package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// signedFor creates a certificate for a name, with its key.
func signedFor(t *testing.T, name string) CertificateFiles {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(0, 1, 0), DNSNames: []string{name}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return CertificateFiles{
		Chain: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		Key:   string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})),
	}
}

func TestDomains(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "oscar", rbac.Operator)
	_, viewer := p.member(admin, "vera", rbac.Viewer)
	p.engine.Add(docker.Container{Name: "shop-web-1", Project: "shop", Service: "web", Networks: []docker.ContainerNetwork{{Name: "shop_default"}}})
	p.engine.Add(docker.Container{Name: "strong", HostAccess: []string{docker.HostPrivileged}, Networks: []docker.ContainerNetwork{{Name: "strong"}}})

	wanted := DomainFields{Host: "shop.example.com", Kind: "service", Stack: "shop", Service: "web", Port: 3000, TLS: "automatic"}
	if got := p.do("POST", here+"/domains", wanted, operator); got.Code != http.StatusConflict || got.code(t) != "proxy.off" {
		t.Errorf("a domain without a proxy: %d %s", got.Code, got.Body)
	}
	if got := p.do("PUT", here+"/proxy", ProxySettings{}, operator); got.Code != http.StatusForbidden {
		t.Errorf("an operator turned the proxy on: %d %s", got.Code, got.Body)
	}
	var proxy Proxy
	got := p.do("PUT", here+"/proxy", ProxySettings{}, admin)
	got.decode(t, &proxy)
	if got.Code != http.StatusOK || !proxy.On || proxy.HTTPPort != 80 || proxy.HTTPSPort != 443 || proxy.State != docker.StateRunning || proxy.Problem != nil {
		t.Fatalf("turning it on: %d %s", got.Code, got.Body)
	}

	var d Domain
	got = p.do("POST", here+"/domains", wanted, operator)
	got.decode(t, &d)
	if got.Code != http.StatusCreated || d.Host != "shop.example.com" || d.Certificate.State != "pending" || d.Problem != "" || d.Protected {
		t.Fatalf("a domain: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/domains", DomainFields{Host: "strong.example.com", Kind: "container", Container: "strong", Port: 80, TLS: "none"}, operator); got.Code != http.StatusForbidden || got.code(t) != "container.host_access" {
		t.Errorf("an application with access: %d %s", got.Code, got.Body)
	}
	// The panel of these tests does not run in a container.
	if got := p.do("POST", here+"/domains", DomainFields{Host: "panel.example.com", Kind: "panel", TLS: "internal"}, admin); got.Code != http.StatusConflict || got.code(t) != "proxy.panel_outside" {
		t.Errorf("the panel: %d %s", got.Code, got.Body)
	}

	files := signedFor(t, "shop.example.com")
	var c Certificate
	got = p.do("POST", here+"/certificates", files, operator)
	got.decode(t, &c)
	if got.Code != http.StatusCreated || !slices.Equal(c.Names, []string{"shop.example.com"}) || strings.Contains(got.Body.String(), "PRIVATE") {
		t.Fatalf("a certificate: %d %s", got.Code, got.Body)
	}
	path := here + "/domains/" + itoa(d.ID)
	wanted.TLS, wanted.CertificateID = "own", c.ID
	if got := p.do("PUT", path, wanted, operator); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"state":"valid"`) {
		t.Errorf("another certificate: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", here+"/certificates/"+itoa(c.ID), nil, operator); got.Code != http.StatusConflict || got.code(t) != "certificate.in_use" {
		t.Errorf("a certificate in use: %d %s", got.Code, got.Body)
	}
	for _, path := range []string{"/proxy", "/domains", "/certificates"} {
		if got := p.do("GET", here+path, nil, viewer); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "PRIVATE") {
			t.Errorf("a viewer reads %s: %d %s", path, got.Code, got.Body)
		}
	}

	if got := p.do("DELETE", path, nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("deleting: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", path, nil, operator); got.Code != http.StatusNotFound || got.code(t) != "domain.not_found" {
		t.Errorf("deleting it again: %d %s", got.Code, got.Body)
	}
	for _, zero := range []answer{p.do("PUT", here+"/domains/0", wanted, admin), p.do("PUT", here+"/certificates/0", files, admin)} {
		if zero.Code != http.StatusNotFound {
			t.Errorf("changing what does not exist created it: %d %s", zero.Code, zero.Body)
		}
	}
	if got := p.do("DELETE", here+"/proxy", nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("turning it off: %d %s", got.Code, got.Body)
	}
	if log := p.logs.String(); strings.Contains(log, "PRIVATE KEY") || !strings.Contains(log, "domain.create") || !strings.Contains(log, "proxy.delete") {
		t.Errorf("the log has %s", log)
	}
}

func TestWhyTheProxyDoesNotStart(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	for err, want := range map[error]string{
		docker.ErrPortTaken: "409 proxy.port_taken", docker.ErrPortNeedsRoot: "409 proxy.port_needs_root", docker.ErrNameTaken: "409 proxy.name_taken", docker.ErrProxyConfig: "409 proxy.refused",
		docker.ErrBusy: "409 proxy.busy", docker.ErrUnavailable: "503 engine.unavailable",
	} {
		p.engine.Set(func(f *fakeEngine) { f.ProxyErr = err })
		got := p.do("PUT", here+"/proxy", ProxySettings{}, admin)
		if text := itoa(int64(got.Code)) + " " + got.code(t); text != want {
			t.Errorf("%v: %s, want %s", err, text, want)
		}
	}
	var proxy Proxy
	got := p.do("GET", here+"/proxy", nil, admin)
	got.decode(t, &proxy)
	if proxy.On {
		t.Errorf("the proxy is on: %s", got.Body)
	}
}

// The domain of a container goes with it when somebody changes its name.
func TestAContainerKeepsItsDomains(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "oscar", rbac.Operator)
	p.engine.Pulled = []string{"nginx:1"}
	p.engine.Add(docker.Container{Name: "web", State: docker.StateRunning, Spec: docker.ContainerSpec{Image: "nginx:1", Networks: []string{"web"}}, Networks: []docker.ContainerNetwork{{Name: "web"}}})
	if got := p.do("PUT", here+"/proxy", ProxySettings{}, admin); got.Code != http.StatusOK {
		t.Fatalf("%d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/domains", DomainFields{Host: "web.example.com", Kind: "container", Container: "web", Port: 80, TLS: "none"}, operator); got.Code != http.StatusCreated {
		t.Fatalf("%d %s", got.Code, got.Body)
	}
	if got := p.do("PUT", here+"/containers/web", ContainerConfig{Name: "front", Image: "nginx:1", Networks: []string{"web"}}, operator); got.Code != http.StatusOK {
		t.Fatalf("another name: %d %s", got.Code, got.Body)
	}
	var list []Domain
	p.do("GET", here+"/domains", nil, operator).decode(t, &list)
	if len(list) != 1 || list[0].Container != "front" || list[0].Problem != "" {
		t.Errorf("the domains are %+v", list)
	}
}

// Another stack with the same name is not the application that had the domain.
func TestAStackTakesItsDomainsWithIt(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	const file = "services:\n  web:\n    image: nginx:1\n"
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: StackDraft{Name: "shop", File: file}}, admin); got.Code >= 300 {
		t.Fatalf("a stack: %d %s", got.Code, got.Body)
	}
	p.settled("shop", admin)
	if got := p.do("PUT", here+"/proxy", ProxySettings{}, admin); got.Code != http.StatusOK {
		t.Fatalf("%d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/domains", DomainFields{Host: "shop.example.com", Kind: "service", Stack: "shop", Service: "web", Port: 80, TLS: "none"}, admin); got.Code != http.StatusCreated {
		t.Fatalf("%d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", here+"/stacks/shop", nil, admin); got.Code != http.StatusNoContent {
		t.Fatalf("%d %s", got.Code, got.Body)
	}
	if got := p.do("GET", here+"/domains", nil, admin); strings.TrimSpace(got.Body.String()) != "[]" {
		t.Errorf("the domains are %s", got.Body)
	}
}
