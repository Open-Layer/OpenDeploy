package proxy

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// How the certificate of a domain is.
const (
	SignedNone    = "none"
	SignedValid   = "valid"
	SignedExpired = "expired"
	// SignedPending says that the proxy is asking for it.
	SignedPending = "pending"
	// SignedFailed says that who signs refused it. The proxy tries again.
	SignedFailed = "failed"
	// SignedUnreadable says that the panel lost what opens its key.
	SignedUnreadable = "unreadable"
	// SignedUnknown says that the proxy is off, or does not answer.
	SignedUnknown = "unknown"
)

// SignedStates lists how the certificate of a domain can be.
var SignedStates = []string{SignedNone, SignedValid, SignedExpired, SignedPending, SignedFailed, SignedUnreadable, SignedUnknown}

// Why nobody signs a certificate.
const (
	// RefusedDNS says that the name has no address.
	RefusedDNS = "dns"
	// RefusedConnection says that nobody answers at the address of the name.
	RefusedConnection = "connection"
	// RefusedAnswer says that somebody else answers there.
	RefusedAnswer = "answer"
	// RefusedLimit says that there are too many certificates, or tries.
	RefusedLimit = "limit"
	// RefusedCAA says that the name only accepts other authorities.
	RefusedCAA = "caa"
	// RefusedName says that the authority does not sign this name.
	RefusedName = "name"
	// RefusedUnreachable says that the proxy does not reach the authority.
	RefusedUnreachable = "unreachable"
	RefusedOther       = "other"
)

// Refusals lists why nobody signs a certificate.
var Refusals = []string{RefusedDNS, RefusedConnection, RefusedAnswer, RefusedLimit, RefusedCAA, RefusedName, RefusedUnreachable, RefusedOther}

// Signed is how the certificate of a domain is.
type Signed struct {
	State  string
	Issuer string
	EndsAt time.Time
	// Refused is one of Refusals when it failed, and Detail what the authority
	// said.
	Refused string
	Detail  string
}

// seen is what the panel read in the volume of the proxy.
type seen struct {
	Signed
	at time.Time
}

const (
	// fresh is how long the panel believes that a certificate is there, and
	// recent the same for one that is not.
	fresh  = 10 * time.Minute
	recent = 3 * time.Second
)

// signed says how the certificates of some domains are.
func (s *Service) signed(ctx context.Context, domains []store.Domain) ([]Signed, error) {
	settings, err := s.Store.Proxy(ctx, s.Server)
	off := errors.Is(err, store.ErrNotFound)
	if err != nil && !off {
		return nil, err
	}
	var brought []store.Certificate
	if slices.ContainsFunc(domains, func(d store.Domain) bool { return d.TLS == TLSOwn }) {
		if brought, err = s.Store.Certificates(ctx, s.Server); err != nil {
			return nil, err
		}
	}
	out := make([]Signed, len(domains))
	var refused map[string]Signed
	for i, d := range domains {
		switch d.TLS {
		case TLSNone:
			out[i].State = SignedNone
			continue
		case TLSOwn:
			for _, c := range brought {
				if c.ID == d.Certificate {
					out[i] = s.stateOf(c)
				}
			}
			continue
		}
		if off {
			out[i].State = SignedUnknown
			continue
		}
		s.mu.Lock()
		known, found := s.seen[d.Host]
		s.mu.Unlock()
		if limit := recent; found {
			if known.State == SignedValid {
				limit = fresh
			}
			if time.Since(known.at) < limit && (known.EndsAt.IsZero() || time.Now().Before(known.EndsAt)) {
				out[i] = known.Signed
				continue
			}
		}
		out[i] = s.readSigned(ctx, settings, d)
		if out[i].State == SignedPending {
			if refused == nil {
				refused = s.refused(ctx)
			}
			// What it said before the last change of the domain is old.
			if failure, found := refused[d.Host]; found && failure.EndsAt.After(d.UpdatedAt) {
				failure.EndsAt = time.Time{}
				out[i] = failure
			}
		}
		if out[i].State != SignedUnknown {
			s.mu.Lock()
			s.seen[d.Host] = seen{Signed: out[i], at: time.Now()}
			s.mu.Unlock()
		}
	}
	return out, nil
}

func (s *Service) stateOf(c store.Certificate) Signed {
	out := Signed{State: SignedValid, Issuer: c.Issuer, EndsAt: c.EndsAt}
	if _, err := s.Box.Open(c.Secret, keyPurpose); err != nil {
		out.State = SignedUnreadable
	} else if time.Now().After(c.EndsAt) {
		out.State = SignedExpired
	}
	return out
}

// readSigned reads the certificate that the proxy got for a domain. The key
// stays there.
func (s *Service) readSigned(ctx context.Context, settings store.Proxy, d store.Domain) Signed {
	issuer := "local"
	if d.TLS == TLSAutomatic {
		issuer = folderOf(settings.Authority)
	}
	name := strings.ReplaceAll(d.Host, "*", "wildcard_")
	content, err := s.Engine.ProxyFile(ctx, storage+"/certificates/"+issuer+"/"+name+"/"+name+".crt")
	if errors.Is(err, docker.ErrNotFound) {
		return Signed{State: SignedPending}
	}
	if err != nil {
		return Signed{State: SignedUnknown}
	}
	block, _ := pem.Decode(content)
	if block == nil {
		return Signed{State: SignedPending}
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil || time.Now().After(leaf.NotAfter) {
		return Signed{State: SignedPending}
	}
	return Signed{State: SignedValid, Issuer: issuerOf(leaf), EndsAt: leaf.NotAfter.UTC()}
}

var unsafe = regexp.MustCompile(`[^\w@.-]`)

// folderOf is where Caddy keeps the certificates of an authority.
func folderOf(authority string) string {
	if authority == "" {
		authority = letsEncrypt
	}
	address, err := url.Parse(authority)
	if err != nil {
		return "none"
	}
	out := address.Host
	if path := strings.Trim(strings.NewReplacer("/", "-", `\`, "-").Replace(address.Path), "-"); path != "" {
		out += "-" + path
	}
	out = strings.NewReplacer(" ", "_", "+", "_plus_", "*", "wildcard_", ":", "-", "..", "").Replace(strings.ToLower(out))
	return unsafe.ReplaceAllLiteralString(out, "")
}

var acmeProblem = regexp.MustCompile(`urn:ietf:params:acme:error:(\w+)(?: - (.*))?`)

// refused reads what the authority said about each domain, the last time. The
// moment goes in EndsAt.
func (s *Service) refused(ctx context.Context) map[string]Signed {
	out := map[string]Signed{}
	content, err := s.Engine.ProxyFile(ctx, tlsLog)
	if err != nil {
		return out
	}
	for line := range bytes.Lines(content) {
		var entry struct {
			TS         float64 `json:"ts"`
			Message    string  `json:"msg"`
			Identifier string  `json:"identifier"`
			Error      string  `json:"error"`
		}
		if json.Unmarshal(line, &entry) != nil || entry.Identifier == "" {
			continue
		}
		switch entry.Message {
		case "certificate obtained successfully":
			delete(out, entry.Identifier)
		case "could not get certificate from issuer":
			if canceled(entry.Error) {
				continue
			}
			failure := explainRefusal(entry.Error)
			failure.EndsAt = time.Unix(int64(entry.TS), 0)
			out[entry.Identifier] = failure
		}
	}
	return out
}

// canceled says that the proxy itself left a try, as it does with every change of
// its configuration. It starts again at once, and nobody refused anything.
func canceled(text string) bool {
	return strings.Contains(text, context.Canceled.Error()) && !acmeProblem.MatchString(text)
}

// maxDetail is how much of what the authority said the panel shows.
const maxDetail = 500

func explainRefusal(text string) Signed {
	out := Signed{State: SignedFailed, Refused: RefusedUnreachable, Detail: text}
	if found := acmeProblem.FindStringSubmatch(text); found != nil {
		out.Refused, out.Detail = RefusedOther, found[2]
		switch found[1] {
		case "dns":
			out.Refused = RefusedDNS
		case "connection", "tls":
			out.Refused = RefusedConnection
		case "unauthorized", "incorrectResponse":
			out.Refused = RefusedAnswer
		case "rateLimited":
			out.Refused = RefusedLimit
		case "caa":
			out.Refused = RefusedCAA
		case "rejectedIdentifier", "unsupportedIdentifier":
			out.Refused = RefusedName
		}
	}
	if len(out.Detail) > maxDetail {
		out.Detail = strings.ToValidUTF8(out.Detail[:maxDetail], "") + "…"
	}
	return out
}

// --- The ones that people bring ---

// Certificate is one that a person brought, without its key.
type Certificate struct {
	store.Certificate
	// State is SignedValid, SignedExpired or SignedUnreadable.
	State string
	// Domains are the ones that use it.
	Domains []string
}

// Certificates lists the certificates that people brought to the server.
func (s *Service) Certificates(ctx context.Context) ([]Certificate, error) {
	stored, err := s.Store.Certificates(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	domains, err := s.Store.Domains(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	out := make([]Certificate, len(stored))
	for i, c := range stored {
		out[i] = Certificate{Certificate: c, State: s.stateOf(c).State, Domains: usedBy(domains, c.ID)}
	}
	return out, nil
}

func usedBy(domains []store.Domain, id int64) []string {
	out := []string{}
	for _, d := range domains {
		if d.Certificate == id {
			out = append(out, d.Host)
		}
	}
	return out
}

// SetCertificate adds a certificate, or puts another one in the place of the
// one with an identifier. access is the one of SetDomain.
func (s *Service) SetCertificate(ctx context.Context, id int64, chain, key string, access bool) (Certificate, error) {
	next, key, err := checkCertificate(chain, key, time.Now())
	if err != nil {
		return Certificate{}, err
	}
	next.ID, next.Server, next.HostAccess = id, s.Server, access
	if next.Secret, err = s.Box.Close(key, keyPurpose); err != nil {
		return Certificate{}, err
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	domains, err := s.Store.Domains(ctx, s.Server)
	if err != nil {
		return Certificate{}, err
	}
	if !access {
		names, err := s.Store.PanelNames(ctx)
		if err != nil {
			return Certificate{}, err
		}
		for _, name := range names {
			if coversAny(next.Names, name) {
				return Certificate{}, spec.Forbidden("certificate.protected_name", name)
			}
		}
		places, err := s.places(ctx, sameNames(next, domains), names)
		if err != nil {
			return Certificate{}, err
		}
		if host := protected(next, sameNames(next, domains), places, names); host != "" {
			return Certificate{}, spec.Forbidden("certificate.protected_name", host)
		}
	}
	used := []string{}
	if id != 0 {
		if used, err = s.replaceable(ctx, domains, id, access); err != nil {
			return Certificate{}, err
		}
		for _, host := range used {
			if !coversAny(next.Names, host) {
				return Certificate{}, spec.Conflict("certificate.other_name", host)
			}
		}
	}
	settings, err := s.Store.Proxy(ctx, s.Server)
	if err == nil && len(used) > 0 {
		err = s.apply(ctx, settings, domains, &next)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Certificate{}, err
	}
	stored, err := s.Store.SetCertificate(ctx, next)
	if err != nil {
		s.awake()
		return Certificate{}, explainStore(err, "certificate")
	}
	s.done(ctx)
	return Certificate{Certificate: stored, State: s.stateOf(stored).State, Domains: used}, nil
}

// sameNames returns the domains that a certificate names, one by one.
func sameNames(c store.Certificate, domains []store.Domain) []store.Domain {
	return slices.DeleteFunc(slices.Clone(domains), func(d store.Domain) bool { return !slices.Contains(c.Names, d.Host) })
}

// protected returns a name of a certificate that only an administrator can
// bring one for, or nothing: the one of the panel, or of an application with
// access to the server. The proxy has the certificates of all the domains
// together, and could show this one for a domain of somebody else. One with "*"
// goes after the one of the name.
func protected(c store.Certificate, domains []store.Domain, places []docker.ProxyPlace, panel []string) string {
	if c.HostAccess {
		return ""
	}
	for _, name := range c.Names {
		if slices.Contains(panel, name) {
			return name
		}
		for i, d := range domains {
			if d.Host == name && d.Certificate != c.ID && strong(d, places[i]) {
				return name
			}
		}
	}
	return ""
}

// strong says whether only an administrator can change a domain. Without its
// containers nobody knows what they could do, and somebody can be creating them
// again.
func strong(d store.Domain, place docker.ProxyPlace) bool {
	return d.HostAccess && (place.Self || len(place.Access) > 0 || place.Problem == docker.PlaceMissing)
}

// replaceable says which domains use a certificate, when somebody can change
// all of them.
func (s *Service) replaceable(ctx context.Context, domains []store.Domain, id int64, access bool) ([]string, error) {
	stored, err := s.Store.Certificates(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(stored, func(c store.Certificate) bool { return c.ID == id }) {
		return nil, explainStore(store.ErrNotFound, "certificate")
	}
	for _, d := range domains {
		if d.Certificate == id {
			if _, err := s.without(ctx, domains, d.ID, access); err != nil {
				return nil, err
			}
		}
	}
	return usedBy(domains, id), nil
}

// DeleteCertificate deletes a certificate that no domain uses.
func (s *Service) DeleteCertificate(ctx context.Context, id int64) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	return explainStore(s.Store.DeleteCertificate(ctx, s.Server, id), "certificate")
}
