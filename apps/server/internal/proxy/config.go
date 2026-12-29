package proxy

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// letsEncrypt is who signs the certificates when nobody says another one.
	letsEncrypt = "https://acme-v02.api.letsencrypt.org/directory"

	// storage is where the proxy keeps the certificates that it gets, and
	// tlsLog where it writes what happens with them. Both are in its volume.
	storage = "caddy"
	tlsLog  = "opendeploy/tls.log"

	// Header is what the proxy adds to the requests for the panel, with a
	// secret that only both have. With it, the panel believes the address of
	// the client that the proxy says.
	Header = "OpenDeploy-Proxy"
)

// route is a domain, with what the proxy needs to send its requests.
type route struct {
	store.Domain
	// hosts are the containers, by their name or their address.
	hosts []string
	// panel is only for the domain of the panel.
	panel *PanelAccess
	// to is the address where a redirection sends.
	to string
	// refused says that nobody who can do it wrote the domain.
	refused bool
}

// brought is a certificate of a person, with its key.
type brought struct {
	id         int64
	chain, key string
}

// object is a part of the JSON of Caddy. Its fields are always in the same
// order, so the same domains give the same text.
type object = map[string]any

// build writes the whole configuration of the proxy. root is the file with the
// certificate of the authority, if it needs one. closed are the names that get
// no answer, whatever the domains with "*" say.
func build(settings store.Proxy, root string, routes []route, certificates []brought, closed []string) ([]byte, error) {
	routes = slices.Clone(routes)
	// Caddy takes the first route that matches, and "*.example.com" matches the
	// names that have their own.
	slices.SortStableFunc(routes, func(a, b route) int {
		return boolOrder(strings.HasPrefix(a.Host, "*."), strings.HasPrefix(b.Host, "*."))
	})
	var (
		plain, secure       []object
		automatic, internal []string
		policies, stars     []object
	)
	for _, r := range routes {
		match := []object{{"host": []string{r.Host}}}
		answer := object{"match": match, "handle": []object{handle(r)}, "terminal": true}
		if r.TLS == TLSNone {
			plain = append(plain, answer)
			continue
		}
		secure = append(secure, answer)
		plain = append(plain, object{"match": match, "handle": []object{redirect("https://{http.request.host}" + suffix(settings.HTTPSPort, 443))}, "terminal": true})
		switch r.TLS {
		case TLSAutomatic:
			automatic = append(automatic, r.Host)
		case TLSInternal:
			internal = append(internal, r.Host)
		case TLSOwn:
			policy := object{
				"match":                 object{"sni": []string{r.Host}},
				"certificate_selection": object{"any_tag": []string{tag(r.Certificate)}},
			}
			if strings.HasPrefix(r.Host, "*.") {
				stars = append(stars, policy)
			} else {
				policies = append(policies, policy)
			}
		}
	}
	// Caddy takes the first of these too. Without the one in the middle, the
	// certificate that a person brought for "*.example.com" is also the one of
	// the names that chose another.
	if others := slices.Concat(automatic, internal); len(stars) > 0 && len(others) > 0 {
		policies = append(policies, object{"match": object{"sni": others}})
	}
	policies = append(policies, stars...)
	nobody := []object{{"handler": "static_response", "status_code": 404}}
	https := len(secure) > 0
	if len(closed) > 0 {
		first := object{"match": []object{{"host": closed}}, "handle": nobody, "terminal": true}
		plain, secure = slices.Insert(plain, 0, first), slices.Insert(secure, 0, first)
	}
	plain, secure = append(plain, object{"handle": nobody}), append(secure, object{"handle": nobody})

	servers := object{
		"http": object{"listen": []string{":80"}, "routes": plain, "automatic_https": object{"disable": true}},
	}
	automation := []object{}
	if len(automatic) > 0 {
		issuer := object{"module": "acme", "ca": letsEncrypt}
		if settings.Authority != "" {
			issuer["ca"] = settings.Authority
		}
		if root != "" {
			issuer["trusted_roots_pem_files"] = []string{docker.ProxyFiles + "/" + root}
		}
		automation = append(automation, object{"subjects": automatic, "issuers": []object{issuer}})
	}
	if len(internal) > 0 {
		automation = append(automation, object{"subjects": internal, "issuers": []object{{"module": "internal"}}})
	}
	if https {
		secured := object{
			"listen": []string{":443"}, "routes": secure,
			// The panel writes its own redirections, for any port, and the list
			// of the certificates that Caddy has to get.
			"automatic_https":         object{"disable_redirects": true, "disable_certificates": true},
			"tls_connection_policies": append(policies, object{}),
		}
		if settings.HTTPSPort != 443 {
			// With HTTP/3, the proxy tells the browsers to go to the port that it
			// knows, which is the one inside of its container.
			secured["protocols"] = []string{"h1", "h2"}
		}
		servers["https"] = secured
	}

	loaded := []object{}
	for _, c := range certificates {
		loaded = append(loaded, object{"certificate": c.chain, "key": c.key, "tags": []string{tag(c.id)}})
	}
	tls, managed := object{"automation": object{"policies": automation}}, object{}
	if len(loaded) > 0 {
		managed["load_pem"] = loaded
	}
	if names := slices.Concat(automatic, internal); len(names) > 0 {
		// Without this list, Caddy does not get the certificate of a name when it
		// has another one for it, as one with "*" or one that a person brought for
		// another domain.
		managed["automate"] = names
	}
	if len(managed) > 0 {
		tls["certificates"] = managed
	}
	config := object{
		"admin":   object{"listen": docker.ProxyAdmin, "config": object{"persist": false}},
		"storage": object{"module": "file_system", "root": docker.ProxyData + "/" + storage},
		"logging": object{"logs": object{
			// Its errors have the request, and any of its headers can be a
			// secret, as the session of the panel. Everybody who sees the
			// containers reads this.
			"default": object{"encoder": object{
				"format": "filter", "wrap": object{"format": "json"}, "fields": object{"request>headers": object{"filter": "delete"}},
			}},
			// The state of the certificates has its own file. The errors of the
			// applications would push it out of any other place.
			"tls": object{
				"include": []string{"tls"}, "encoder": object{"format": "json"},
				"writer": object{"output": "file", "filename": docker.ProxyData + "/" + tlsLog, "roll_size_mb": 1, "roll_keep": 1, "roll_gzip": false},
			},
		}},
		"apps": object{
			"http": object{"servers": servers},
			"tls":  tls,
			// Its own authority is only for this container.
			"pki": object{"certificate_authorities": object{"local": object{"install_trust": false}}},
		},
	}
	out, err := json.MarshalIndent(config, "", " ")
	if err != nil {
		return nil, fmt.Errorf("proxy: write the configuration: %w", err)
	}
	return append(out, '\n'), nil
}

func boolOrder(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func tag(id int64) string { return "certificate-" + strconv.FormatInt(id, 10) }

// suffix is the port at the end of an address, if it is not the usual one.
func suffix(port, usual int) string {
	if port == usual {
		return ""
	}
	return ":" + strconv.Itoa(port)
}

func redirect(to string) object {
	return object{"handler": "static_response", "status_code": 308, "headers": object{"Location": []string{to + "{http.request.uri}"}}}
}

// handle is what the proxy does with the requests of a domain.
func handle(r route) object {
	if r.Kind == KindRedirect && !r.refused {
		return redirect(r.to)
	}
	if r.refused || len(r.hosts) == 0 {
		return object{"handler": "static_response", "status_code": 503}
	}
	port, transport := r.Port, object{"protocol": "http", "dial_timeout": "3s"}
	if r.panel != nil {
		port = r.panel.Port
	}
	upstreams := []object{}
	for _, host := range r.hosts {
		// The addresses of IPv6 come with their brackets.
		upstreams = append(upstreams, object{"dial": net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))})
	}
	out := object{
		"handler": "reverse_proxy", "upstreams": upstreams, "transport": transport,
		// A container that starts again takes a moment, and nobody has to see it.
		"load_balancing": object{"selection_policy": object{"policy": "round_robin"}, "try_duration": "5s", "try_interval": "250ms"},
	}
	if len(upstreams) > 1 {
		out["health_checks"] = object{"passive": object{"fail_duration": "10s", "max_fails": 1}}
	}
	if r.panel != nil {
		headers := object{Header: []string{r.panel.Secret}}
		if r.panel.Certificate != nil {
			transport["tls"] = object{
				"server_name": r.panel.Name,
				"ca":          object{"provider": "inline", "trusted_ca_certs": []string{base64.StdEncoding.EncodeToString(r.panel.Certificate)}},
			}
			// With HTTPS, Caddy writes the address of the container there. The
			// panel compares it with the one of the page.
			headers["Host"] = []string{"{http.request.hostport}"}
		}
		out["headers"] = object{"request": object{"set": headers}}
	}
	return out
}
