// Package outside opens connections to the addresses that people write, as the
// page that a health check visits. It refuses the ones that only the server of
// the panel has: whoever writes an address would look at them through the panel.
//
// See docs/adr/0015-monitoring-and-notifications.md.
package outside

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"syscall"
	"time"
)

var (
	// ErrForbidden says that nobody can visit an address through the panel.
	ErrForbidden = errors.New("outside: the panel does not visit this address")
	// ErrPrivate says that an address is of a private network, which needs an
	// administrator.
	ErrPrivate = errors.New("outside: the address is of a private network")
)

// The reasons why a visit fails.
const (
	ProblemForbidden   = "forbidden_address"
	ProblemPrivate     = "private_address"
	ProblemName        = "name"
	ProblemTimeout     = "timeout"
	ProblemCertificate = "certificate"
	ProblemConnection  = "connection"
)

// Network opens connections.
type Network struct {
	// Port is the one of the panel. Nothing visits it at its own addresses.
	Port uint16
	// Allow lets some addresses in. It is only for the tests, whose servers are
	// in the same computer.
	Allow func(address netip.AddrPort) bool
}

// metadata are the addresses where the providers of servers give credentials to
// whoever asks from the server, besides the ones that are link-local.
var metadata = []netip.Addr{
	netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("fd20:ce::254"),
	netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("168.63.129.16"),
}

// private are the networks that are not of the Internet, besides the ones that
// the standard library knows. Some of them carry an address of IPv4 inside.
var private = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("::/96"),
}

// Check says whether the panel visits an address. allowed lets it visit a
// private network.
func (n *Network) Check(address netip.AddrPort, allowed bool) error {
	if n != nil && n.Allow != nil && n.Allow(address) {
		return nil
	}
	ip := address.Addr().Unmap().WithZone("")
	switch {
	case !ip.IsValid(), ip.IsUnspecified(), ip.IsLoopback(), ip.IsLinkLocalUnicast(), ip.IsMulticast(), ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}),
		ip.Is4() && ip.As4()[0] == 0, slices.Contains(metadata, ip):
		return ErrForbidden
	case n != nil && address.Port() == n.Port && own(ip):
		return ErrForbidden
	case !allowed && (ip.IsPrivate() || slices.ContainsFunc(private, func(p netip.Prefix) bool { return p.Contains(ip) })):
		return ErrPrivate
	}
	return nil
}

// own says whether an address is one of the computer of the panel.
func own(ip netip.Addr) bool {
	all, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, one := range all {
		if network, ok := one.(*net.IPNet); ok {
			if mine, ok := netip.AddrFromSlice(network.IP); ok && mine.Unmap() == ip {
				return true
			}
		}
	}
	return false
}

// Dialer opens connections to what Check accepts. It looks at the address of
// each one when it opens it, so a name cannot be one thing for a check and
// another one for the connection.
func (n *Network) Dialer(allowed bool) *net.Dialer {
	return &net.Dialer{
		Timeout: 15 * time.Second,
		ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
			to, err := netip.ParseAddrPort(address)
			if err != nil {
				return ErrForbidden
			}
			return n.Check(to, allowed)
		},
	}
}

// Transport is the one of a client of HTTP that goes through Dialer. It opens a
// connection for each request, and ignores the proxies of the environment.
func (n *Network) Transport(allowed bool, config *tls.Config) *http.Transport {
	return &http.Transport{
		DialContext:            n.Dialer(allowed).DialContext,
		TLSClientConfig:        config,
		TLSHandshakeTimeout:    15 * time.Second,
		DisableKeepAlives:      true,
		ForceAttemptHTTP2:      true,
		MaxResponseHeaderBytes: 64 << 10,
	}
}

// Resolve says whether the panel would visit a name now. A name that nobody
// knows is not a reason to refuse it: it can exist later.
func (n *Network) Resolve(ctx context.Context, host string, port uint16, allowed bool) error {
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil
	}
	for _, address := range addresses {
		if err := n.Check(netip.AddrPortFrom(address, port), allowed); err != nil {
			return err
		}
	}
	return nil
}

// ProblemOf says why a visit failed.
func ProblemOf(err error) string {
	var (
		name      *net.DNSError
		unknown   x509.UnknownAuthorityError
		invalid   x509.CertificateInvalidError
		host      x509.HostnameError
		verify    *tls.CertificateVerificationError
		temporary net.Error
	)
	switch {
	case errors.Is(err, ErrForbidden):
		return ProblemForbidden
	case errors.Is(err, ErrPrivate):
		return ProblemPrivate
	case errors.As(err, &name):
		return ProblemName
	case errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &host), errors.As(err, &verify):
		return ProblemCertificate
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &temporary) && temporary.Timeout():
		return ProblemTimeout
	}
	return ProblemConnection
}

// Clean takes the address out of an error of a client of HTTP. It can have a
// token.
func Clean(err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		return wrapped.Err
	}
	return err
}
