package store

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestProxyOfAServer(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	if _, err := s.Proxy(ctx, LocalServer); !errors.Is(err, ErrNotFound) {
		t.Errorf("a server without one: %v", err)
	}
	p, err := s.SetProxy(ctx, Proxy{Server: LocalServer, HTTPPort: 80, HTTPSPort: 443})
	if err != nil || p.HTTPSPort != 443 || p.CreatedAt.IsZero() {
		t.Fatalf("%+v, %v", p, err)
	}
	p, err = s.SetProxy(ctx, Proxy{Server: LocalServer, Address: "127.0.0.1", HTTPPort: 8080, HTTPSPort: 8443, Authority: "https://ca.example.com", Root: "x"})
	if err != nil || p.Address != "127.0.0.1" || p.Root != "x" {
		t.Errorf("%+v, %v", p, err)
	}
	if _, err := s.SetProxy(ctx, Proxy{Server: 9, HTTPPort: 80, HTTPSPort: 443}); !errors.Is(err, ErrNoServer) {
		t.Errorf("a server that does not exist: %v", err)
	}
	if err := s.DeleteProxy(ctx, LocalServer); err != nil {
		t.Error(err)
	}
	if _, err := s.Proxy(ctx, LocalServer); !errors.Is(err, ErrNotFound) {
		t.Errorf("after deleting it: %v", err)
	}
}

func TestDomains(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	other, err := s.CreateServer(ctx, Server{Name: "other", Address: "a.example.com", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	starts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c, err := s.SetCertificate(ctx, Certificate{Server: LocalServer, Names: []string{"*.example.com", "example.com"}, Issuer: "Me", Chain: "c", Secret: []byte("k"), StartsAt: starts, EndsAt: starts.AddDate(1, 0, 0)})
	if err != nil || c.ID == 0 || !slices.Equal(c.Names, []string{"*.example.com", "example.com"}) || !c.StartsAt.Equal(starts) {
		t.Fatalf("%+v, %v", c, err)
	}
	web := Domain{Server: LocalServer, Host: "shop.example.com", Kind: "service", Stack: "shop", Service: "web", Port: 3000, TLS: "own", Certificate: c.ID}
	d, err := s.SetDomain(ctx, web)
	if err != nil || d.ID == 0 || d.Certificate != c.ID || d.Port != 3000 {
		t.Fatalf("%+v, %v", d, err)
	}
	if _, err := s.SetDomain(ctx, web); !errors.Is(err, ErrDomainTaken) {
		t.Errorf("the same name again: %v", err)
	}
	web.Server, web.TLS, web.Certificate = other.ID, "automatic", 0
	if _, err := s.SetDomain(ctx, web); err != nil {
		t.Errorf("the same name on another server: %v", err)
	}
	if err := s.DeleteCertificate(ctx, LocalServer, c.ID); !errors.Is(err, ErrCertificateUsed) {
		t.Errorf("a certificate in use: %v", err)
	}

	d.Host, d.Kind, d.Stack, d.Service, d.Port, d.Redirect, d.TLS, d.Certificate = "www.example.com", "redirect", "", "", 0, "shop.example.com", "none", 0
	if changed, err := s.SetDomain(ctx, d); err != nil || changed.ID != d.ID || changed.Redirect != "shop.example.com" || changed.Certificate != 0 {
		t.Errorf("%+v, %v", changed, err)
	}
	// Whoever is on one server does not change the ones of another.
	stolen := d
	stolen.Server = other.ID
	if _, err := s.SetDomain(ctx, stolen); !errors.Is(err, ErrNotFound) {
		t.Errorf("a domain of another server: %v", err)
	}
	if err := s.DeleteDomain(ctx, other.ID, d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting one of another server: %v", err)
	}
	if err := s.DeleteCertificate(ctx, other.ID, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting a certificate of another server: %v", err)
	}
	if err := s.DeleteCertificate(ctx, LocalServer, c.ID); err != nil {
		t.Error(err)
	}

	for _, wrong := range []Domain{
		{Server: LocalServer, Host: "a.example.com", Kind: "service", Stack: "shop", Port: 1, TLS: "none"},
		{Server: LocalServer, Host: "a.example.com", Kind: "container", Container: "a", TLS: "none"},
		{Server: LocalServer, Host: "a.example.com", Kind: "container", Container: "a", Port: 1, TLS: "own"},
		{Server: LocalServer, Host: "a.example.com", Kind: "panel", TLS: "none"},
		{Server: other.ID, Host: "a.example.com", Kind: "panel", TLS: "automatic"},
	} {
		if _, err := s.SetDomain(ctx, wrong); err == nil {
			t.Errorf("%+v is stored", wrong)
		}
	}

	for server, host := range map[int64]string{LocalServer: "blog.example.com", other.ID: "blog.example.com"} {
		if _, err := s.SetDomain(ctx, Domain{Server: server, Host: host, Kind: "container", Container: "blog", Port: 80, TLS: "none"}); err != nil {
			t.Fatal(err)
		}
	}
	if renamed, err := s.RenameDomainContainer(ctx, other.ID, "blog", "news"); err != nil || renamed != 1 {
		t.Errorf("renamed %d, %v", renamed, err)
	}
	if list, err := s.Domains(ctx, LocalServer); err != nil || len(list) != 2 || list[0].Container != "blog" {
		t.Errorf("the container of another server has another name: %+v, %v", list, err)
	} else if err := s.DeleteDomain(ctx, LocalServer, list[0].ID); err != nil {
		t.Error(err)
	}

	if deleted, err := s.DeleteStackDomains(ctx, other.ID, "shop"); err != nil || deleted != 1 {
		t.Errorf("deleted %d, %v", deleted, err)
	}
	if list, err := s.Domains(ctx, LocalServer); err != nil || len(list) != 1 || list[0].Host != "www.example.com" {
		t.Errorf("%+v, %v", list, err)
	}
}

func TestTheNamesOfThePanelStay(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	d, err := s.SetDomain(ctx, Domain{Server: LocalServer, Host: "panel.example.com", Kind: "panel", TLS: "automatic", HostAccess: true})
	if err != nil || !d.HostAccess {
		t.Fatal(err)
	}
	d.Host = "admin.example.com"
	if _, err := s.SetDomain(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDomain(ctx, LocalServer, d.ID); err != nil {
		t.Fatal(err)
	}
	if names, err := s.PanelNames(ctx); err != nil || !slices.Equal(names, []string{"admin.example.com", "panel.example.com"}) {
		t.Errorf("%v, %v", names, err)
	}
}
