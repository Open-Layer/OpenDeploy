package proxy

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// shape is the part of the configuration that these tests look at.
type shape struct {
	Admin struct{ Listen string }
	Apps  struct {
		HTTP struct {
			Servers map[string]struct {
				Listen    []string
				Protocols []string
				Routes    []struct {
					Match  []struct{ Host []string }
					Handle []struct {
						Handler    string
						StatusCode int `json:"status_code"`
						Headers    json.RawMessage
						Upstreams  []struct{ Dial string }
						Transport  json.RawMessage
						Checks     json.RawMessage `json:"health_checks"`
					}
				}
				Automatic struct {
					Disable bool
					Listed  bool `json:"disable_certificates"`
				} `json:"automatic_https"`
				Policies []struct {
					Match     struct{ SNI []string }
					Selection struct {
						AnyTag []string `json:"any_tag"`
					} `json:"certificate_selection"`
				} `json:"tls_connection_policies"`
			}
		}
		TLS struct {
			Certificates struct {
				Load []struct {
					Certificate, Key string
					Tags             []string
				} `json:"load_pem"`
				Automate []string
			}
			Automation struct {
				Policies []struct {
					Subjects []string
					Issuers  []struct{ Module, CA string }
				}
			}
		}
	}
}

func built(t *testing.T, settings store.Proxy, routes []route, certificates []brought, closed ...string) (shape, string) {
	t.Helper()
	text, err := build(settings, "", routes, certificates, closed)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := build(settings, "", routes, certificates, closed); !bytes.Equal(text, again) {
		t.Error("the same domains give another configuration")
	}
	var out shape
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatal(err)
	}
	return out, string(text)
}

// The errors of the proxy have the request, with the session of the panel. And a
// certificate is only for the domains that say so.
func TestWhatTheProxyKeepsApart(t *testing.T) {
	routes := []route{
		{Domain: store.Domain{Host: "*.example.com", Kind: KindContainer, Port: 80, TLS: TLSOwn, Certificate: 7}, hosts: []string{"all"}},
		{Domain: store.Domain{Host: "a.example.com", Kind: KindContainer, Port: 80, TLS: TLSAutomatic}, hosts: []string{"a"}},
		{Domain: store.Domain{Host: "b.lan", Kind: KindContainer, Port: 80, TLS: TLSInternal}, hosts: []string{"b"}},
		{Domain: store.Domain{Host: "taken.example.com", Kind: KindRedirect, TLS: TLSAutomatic}, to: "https://elsewhere.example.org", refused: true},
	}
	config, text := built(t, usual, routes, []brought{{id: 7, chain: "CHAIN", key: "KEY"}}, "panel.example.com")
	if !config.Apps.HTTP.Servers["https"].Automatic.Listed || !slices.Equal(config.Apps.TLS.Certificates.Automate, []string{"a.example.com", "taken.example.com", "b.lan"}) {
		t.Errorf("the certificates: %+v, %q", config.Apps.HTTP.Servers["https"].Automatic, config.Apps.TLS.Certificates.Automate)
	}
	for name, server := range config.Apps.HTTP.Servers {
		if first := server.Routes[0]; !slices.Equal(first.Match[0].Host, []string{"panel.example.com"}) || first.Handle[0].StatusCode != 404 {
			t.Errorf("%s answers a name that is closed with %+v", name, first)
		}
	}
	if strings.Contains(text, "elsewhere") {
		t.Error("the proxy sends to where somebody who cannot says")
	}
	var logging struct {
		Logging struct {
			Logs map[string]struct {
				Encoder struct {
					Format string
					Fields map[string]struct{ Filter string }
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(text), &logging); err != nil {
		t.Fatal(err)
	}
	if e := logging.Logging.Logs["default"].Encoder; e.Format != "filter" || e.Fields["request>headers"].Filter != "delete" {
		t.Errorf("the log has the headers: %+v", e)
	}
}

func TestClosedNames(t *testing.T) {
	at := func(host string, access bool) route {
		return route{Domain: store.Domain{Host: host, HostAccess: access}}
	}
	names := []string{"panel.example.com", "old.example.com", "panel.example.org"}
	for name, test := range map[string]struct {
		routes []route
		want   []string
	}{
		"nothing covers them":        {[]route{at("shop.example.com", false)}, nil},
		"an operator has all":        {[]route{at("*.example.com", false)}, []string{"panel.example.com", "old.example.com"}},
		"the panel has its own":      {[]route{at("*.example.com", false), at("panel.example.com", true)}, []string{"old.example.com"}},
		"an administrator gave them": {[]route{at("*.example.com", true)}, nil},
	} {
		if got := closedNames(names, test.routes); !slices.Equal(got, test.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

var usual = store.Proxy{HTTPPort: 80, HTTPSPort: 443}

func TestTheConfigurationOfTheProxy(t *testing.T) {
	routes := []route{
		{Domain: store.Domain{Host: "*.example.com", Kind: KindContainer, Port: 80, TLS: TLSOwn, Certificate: 7}, hosts: []string{"all"}},
		{Domain: store.Domain{Host: "a.example.com", Kind: KindService, Port: 3000, TLS: TLSAutomatic}, hosts: []string{"a-1", "[fd00::2]"}},
		{Domain: store.Domain{Host: "b.lan", Kind: KindService, Port: 3000, TLS: TLSInternal}, hosts: []string{"b-1"}},
		{Domain: store.Domain{Host: "plain.example.com", Kind: KindService, Port: 80, TLS: TLSNone}, hosts: []string{"c-1"}},
		{Domain: store.Domain{Host: "stopped.example.com", Kind: KindService, Port: 80, TLS: TLSNone}},
		{Domain: store.Domain{Host: "www.example.com", Kind: KindRedirect, TLS: TLSAutomatic}, to: "https://a.example.com"},
	}
	config, text := built(t, usual, routes, []brought{{id: 7, chain: "CHAIN", key: "KEY"}})

	secure, plain := config.Apps.HTTP.Servers["https"], config.Apps.HTTP.Servers["http"]
	hosts := func(name string) (out []string) {
		for _, r := range config.Apps.HTTP.Servers[name].Routes {
			if len(r.Match) == 0 {
				out = append(out, "")
				continue
			}
			out = append(out, r.Match[0].Host...)
		}
		return out
	}
	// The ones with * go after the names, and what nobody has goes last.
	if got := hosts("https"); !slices.Equal(got, []string{"a.example.com", "b.lan", "www.example.com", "*.example.com", ""}) {
		t.Errorf("HTTPS has %q", got)
	}
	if got := hosts("http"); !slices.Equal(got, []string{"a.example.com", "b.lan", "plain.example.com", "stopped.example.com", "www.example.com", "*.example.com", ""}) {
		t.Errorf("HTTP has %q", got)
	}
	a := secure.Routes[0].Handle[0]
	if len(a.Upstreams) != 2 || a.Upstreams[0].Dial != "a-1:3000" || a.Upstreams[1].Dial != "[fd00::2]:3000" || a.Checks == nil {
		t.Errorf("a.example.com goes to %+v", a)
	}
	if b := secure.Routes[1].Handle[0]; b.Checks != nil {
		t.Error("the proxy forgets the only container of an application after an error")
	}
	if got := string(secure.Routes[2].Handle[0].Headers); !strings.Contains(got, "https://a.example.com{http.request.uri}") {
		t.Errorf("www sends to %s", got)
	}
	if got := plain.Routes[3].Handle[0]; got.StatusCode != 503 {
		t.Errorf("an application that is stopped answers %+v", got)
	}
	if got := plain.Routes[0].Handle[0]; got.StatusCode != 308 || !strings.Contains(string(got.Headers), "https://{http.request.host}{http.request.uri}") {
		t.Errorf("HTTP does not go to HTTPS: %+v", got)
	}
	if !plain.Automatic.Disable || !secure.Automatic.Listed || slices.Contains(config.Apps.TLS.Certificates.Automate, "*.example.com") || secure.Protocols != nil {
		t.Errorf("%+v, %+v, %v", plain.Automatic, secure.Automatic, secure.Protocols)
	}
	// The names go before the certificate that somebody brought for all of them.
	if p := secure.Policies; len(p) != 3 || !slices.Equal(p[0].Match.SNI, []string{"a.example.com", "www.example.com", "b.lan"}) || p[0].Selection.AnyTag != nil ||
		p[1].Match.SNI[0] != "*.example.com" || p[1].Selection.AnyTag[0] != "certificate-7" || p[2].Match.SNI != nil {
		t.Errorf("the certificates are chosen with %+v", p)
	}
	if load := config.Apps.TLS.Certificates.Load; len(load) != 1 || load[0].Key != "KEY" || load[0].Tags[0] != "certificate-7" {
		t.Errorf("the proxy has %+v", load)
	}
	policies := config.Apps.TLS.Automation.Policies
	if len(policies) != 2 || !slices.Equal(policies[0].Subjects, []string{"a.example.com", "www.example.com"}) || policies[0].Issuers[0].CA != letsEncrypt ||
		!slices.Equal(policies[1].Subjects, []string{"b.lan"}) || policies[1].Issuers[0].Module != "internal" {
		t.Errorf("the certificates come from %+v", policies)
	}
	if strings.Contains(text, Header) {
		t.Error("an application receives the secret of the panel")
	}
}

func TestOtherPorts(t *testing.T) {
	routes := []route{{Domain: store.Domain{Host: "a.example.com", Kind: KindService, Port: 80, TLS: TLSInternal}, hosts: []string{"a"}}}
	config, _ := built(t, store.Proxy{HTTPPort: 8080, HTTPSPort: 8443}, routes, nil)
	if got := string(config.Apps.HTTP.Servers["http"].Routes[0].Handle[0].Headers); !strings.Contains(got, "https://{http.request.host}:8443{http.request.uri}") {
		t.Errorf("HTTP sends to %s", got)
	}
	if got := config.Apps.HTTP.Servers["https"].Protocols; !slices.Equal(got, []string{"h1", "h2"}) {
		t.Errorf("HTTPS speaks %v", got)
	}
	// Without a domain, nothing listens with TLS.
	if config, _ := built(t, usual, nil, nil); len(config.Apps.HTTP.Servers) != 1 {
		t.Errorf("an empty proxy has %d servers", len(config.Apps.HTTP.Servers))
	}
}

func TestTheRouteOfThePanel(t *testing.T) {
	r := route{Domain: store.Domain{Host: "panel.example.com", Kind: KindPanel, TLS: TLSAutomatic}, hosts: []string{"172.18.0.2"}}
	r.panel = &PanelAccess{Port: 9700, Secret: "between-us", Certificate: []byte("der"), Name: "localhost"}
	config, text := built(t, usual, []route{r}, nil)
	got := config.Apps.HTTP.Servers["https"].Routes[0].Handle[0]
	if got.Upstreams[0].Dial != "172.18.0.2:9700" || !strings.Contains(string(got.Transport), `"trusted_ca_certs"`) || !strings.Contains(string(got.Transport), `"localhost"`) {
		t.Errorf("the proxy enters the panel with %+v", got)
	}
	for _, want := range []string{"between-us", "{http.request.hostport}"} {
		if !strings.Contains(string(got.Headers), want) {
			t.Errorf("the headers do not have %s: %s", want, got.Headers)
		}
	}
	if strings.Contains(text, "insecure_skip_verify") {
		t.Error("the proxy believes whoever answers in the place of the panel")
	}
	r.panel.Certificate = nil
	config, _ = built(t, usual, []route{r}, nil)
	if got := string(config.Apps.HTTP.Servers["https"].Routes[0].Handle[0].Transport); strings.Contains(got, "tls") {
		t.Errorf("a panel without HTTPS: %s", got)
	}
}

func TestNames(t *testing.T) {
	for _, test := range []struct {
		name, host string
		want       bool
	}{
		{"example.com", "example.com", true}, {"*.example.com", "a.example.com", true}, {"*.example.com", "*.example.com", true},
		{"*.example.com", "example.com", false}, {"*.example.com", "a.b.example.com", false}, {"a.example.com", "*.example.com", false},
		{"*.b.example.com", "*.example.com", false}, {"*.example.com", "*.b.example.com", false},
	} {
		if got := covers(test.name, test.host); got != test.want {
			t.Errorf("%s covers %s: %v", test.name, test.host, got)
		}
	}
	for host, want := range map[string]bool{"example.com": true, "localhost": false, "nas.local": false, "a.home.arpa": false, "nas": false, "locals.com": true} {
		if got := public(host); got != want {
			t.Errorf("%s is public: %v", host, got)
		}
	}
	for _, host := range []string{"", ".", "a..b", "-a.com", "a-.com", "a_b.com", "*", "*.", "*.com", "1.2.3", strings.Repeat("a", 64) + ".com", strings.Repeat("a.", 130) + "com"} {
		_, problem := cleanHost(host, true)
		if problem == "" {
			t.Errorf("%q is a domain", host)
		}
	}
}
