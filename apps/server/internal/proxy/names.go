package proxy

import (
	"net/netip"
	"strings"
)

// The kinds of a domain.
const (
	KindService   = "service"
	KindContainer = "container"
	KindPanel     = "panel"
	KindRedirect  = "redirect"
)

// Kinds lists the kinds of a domain.
var Kinds = []string{KindService, KindContainer, KindPanel, KindRedirect}

// Where the certificate of a domain comes from.
const (
	// TLSAutomatic asks the authority for it, and renews it.
	TLSAutomatic = "automatic"
	// TLSOwn is one that a person brought.
	TLSOwn = "own"
	// TLSInternal is signed by the proxy itself, and the browsers warn about it.
	TLSInternal = "internal"
	// TLSNone is only HTTP.
	TLSNone = "none"
)

// Certificates lists where the certificate of a domain can come from.
var Certificates = []string{TLSAutomatic, TLSOwn, TLSInternal, TLSNone}

// cleanHost returns a domain as the panel stores it, or why it is not one. It
// has only the letters that a name has on the network: the interface turns the
// others into them.
func cleanHost(text string, wildcard bool) (host, problem string) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(text), "."))
	name, wild := strings.CutPrefix(host, "*.")
	if wild && !wildcard {
		return "", "wildcard"
	}
	if name == "" || len(host) > 253 {
		return "", "invalid_format"
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return "", "address"
	}
	labels := strings.Split(name, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", "invalid_format"
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return "", "invalid_format"
			}
		}
	}
	if last := labels[len(labels)-1]; strings.Trim(last, "0123456789") == "" {
		return "", "invalid_format"
	}
	if wild && len(labels) < 2 {
		return "", "invalid_format"
	}
	return host, ""
}

// private are the ends of the names that nobody outside can find, so no public
// authority signs them.
var private = []string{"localhost", "local", "internal", "lan", "home", "test", "example", "invalid", "home.arpa"}

// public says whether a public authority could sign a certificate for a name.
func public(host string) bool {
	if !strings.Contains(host, ".") {
		return false
	}
	for _, end := range private {
		if strings.HasSuffix(host, "."+end) {
			return false
		}
	}
	return true
}

// covers says whether a certificate for a name is good for a domain. One with
// "*" is good for only one more level, as the browsers say.
func covers(name, host string) bool {
	name, host = strings.ToLower(name), strings.ToLower(host)
	if name == host {
		return true
	}
	end, wild := strings.CutPrefix(name, "*.")
	_, rest, found := strings.Cut(host, ".")
	return wild && found && rest == end && !strings.HasPrefix(host, "*.")
}
