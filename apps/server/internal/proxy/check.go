package proxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func invalid(fields ...spec.FieldError) error {
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: fields}
}

func explainStore(err error, kind string) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return spec.NotFound(kind+".not_found", "there is no such "+kind)
	case errors.Is(err, store.ErrDomainTaken):
		return taken()
	case errors.Is(err, store.ErrCertificateUsed):
		return spec.Conflict("certificate.in_use", "a domain uses it")
	}
	return err
}

func taken() error {
	return spec.Conflict("domain.taken", "another application of this server has the domain")
}

// checkSettings cleans how somebody wants the proxy.
func checkSettings(wanted Settings) (store.Proxy, []spec.FieldError) {
	var problems []spec.FieldError
	wrong := func(field, code, detail string) {
		problems = append(problems, spec.FieldError{Field: field, Code: code, Detail: detail})
	}
	out := store.Proxy{HTTPPort: wanted.HTTPPort, HTTPSPort: wanted.HTTPSPort}
	if text := strings.Trim(strings.TrimSpace(wanted.Address), "[]"); text != "" {
		address, err := netip.ParseAddr(text)
		if err != nil || address.Zone() != "" {
			wrong("address", "invalid_format", "it is an address of the server, as 192.0.2.10")
		} else if !address.IsUnspecified() {
			out.Address = address.String()
		}
	}
	for field, port := range map[string]int{"httpPort": out.HTTPPort, "httpsPort": out.HTTPSPort} {
		if port < 1 {
			wrong(field, "too_small", "it is a number from 1 to 65535")
		} else if port > 65535 {
			wrong(field, "too_large", "it is a number from 1 to 65535")
		}
	}
	if out.HTTPPort == out.HTTPSPort {
		wrong("httpsPort", "duplicate", "each one needs its own port")
	}
	if text := strings.TrimSpace(wanted.Authority); text != "" && text != letsEncrypt {
		address, err := url.Parse(text)
		if err != nil || address.Scheme != "https" || address.Host == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" || !plainText(text) {
			wrong("authority", "invalid_format", "it is the address of the directory of the authority, and starts with https://")
		} else {
			out.Authority = text
		}
	}
	if text := strings.TrimSpace(wanted.Root); text != "" {
		chain, _, err := readPEM(text)
		switch {
		case err != nil || len(chain) != 1:
			wrong("authorityRoot", "invalid_format", "it is one certificate, in PEM")
		case wanted.Authority == "":
			wrong("authorityRoot", "not_allowed", "it is only for another authority")
		default:
			out.Root = writePEM(chain)
		}
	}
	return out, problems
}

// plainText says that a text has only the characters of an address. Caddy
// changes what is between { and }.
func plainText(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`{}"\`, r) })
}

// check cleans a domain that somebody wrote. It says every problem at once.
func (s *Service) check(ctx context.Context, settings store.Proxy, domains []store.Domain, id int64, draft Draft) (store.Domain, error) {
	var problems []spec.FieldError
	wrong := func(field, code, detail string) {
		problems = append(problems, spec.FieldError{Field: field, Code: code, Detail: detail})
	}
	out := store.Domain{ID: id, Server: s.Server, Kind: draft.Kind, TLS: draft.TLS}
	host, problem := cleanHost(draft.Host, true)
	if problem != "" {
		wrong("host", problem, "it is a name, as shop.example.com")
	}
	out.Host = host
	needs := func(field, value string) string {
		if value == "" {
			wrong(field, "required", "this kind of domain needs it")
		}
		return value
	}
	switch draft.Kind {
	case KindService:
		out.Stack, out.Service = needs("stack", draft.Stack), needs("service", draft.Service)
	case KindContainer:
		out.Container = needs("container", draft.Container)
	case KindRedirect:
		target, problem := cleanHost(draft.Redirect, false)
		switch {
		case problem != "":
			wrong("redirect", problem, "it is a name, as example.com")
		case target == host || covers(host, target) && !slices.ContainsFunc(domains, func(d store.Domain) bool { return d.Host == target }):
			wrong("redirect", "same", "it sends to itself")
		}
		out.Redirect = target
	case KindPanel:
		switch {
		case s.Panel == nil:
			return out, spec.Conflict("proxy.panel_outside", "the panel is on another server")
		case s.Panel.Certificate == nil:
			// The proxy could not tell it from another program that has its
			// address while it does not run.
			return out, spec.Conflict("proxy.panel_plain", "the panel speaks HTTP")
		}
		if problem == "" && strings.HasPrefix(host, "*.") {
			// Its other names would be of whoever writes them.
			wrong("host", "panel_wildcard", "the panel has one name, without *")
		}
	default:
		wrong("kind", "not_allowed", "it is service, container, panel or redirect")
	}
	if draft.Kind == KindService || draft.Kind == KindContainer {
		out.Port = draft.Port
		if draft.Port < 1 {
			wrong("port", "too_small", "it is a number from 1 to 65535")
		} else if draft.Port > 65535 {
			wrong("port", "too_large", "it is a number from 1 to 65535")
		}
	}

	wild := strings.HasPrefix(host, "*.")
	switch draft.TLS {
	case TLSAutomatic:
		if problem == "" && wild {
			wrong("tls", "wildcard", "a domain with * needs a certificate of yours")
		} else if problem == "" && settings.Authority == "" && !public(host) {
			wrong("tls", "not_public", "Let's Encrypt only signs the names that everybody can find")
		}
	case TLSOwn:
		certificates, err := s.Store.Certificates(ctx, s.Server)
		if err != nil {
			return out, err
		}
		i := slices.IndexFunc(certificates, func(c store.Certificate) bool { return c.ID == draft.Certificate })
		switch {
		case draft.Certificate == 0:
			wrong("certificateId", "required", "it needs a certificate")
		case i < 0:
			wrong("certificateId", "not_found", "there is no such certificate")
		case problem == "" && !coversAny(certificates[i].Names, host):
			wrong("certificateId", "other_name", "the certificate is not for this domain")
		}
		out.Certificate = draft.Certificate
	case TLSInternal:
	case TLSNone:
		if draft.Kind == KindPanel {
			wrong("tls", "not_allowed", "the panel needs HTTPS")
		}
	default:
		wrong("tls", "not_allowed", "it is automatic, own, internal or none")
	}
	if len(problems) > 0 {
		return out, invalid(problems...)
	}
	if slices.ContainsFunc(domains, func(d store.Domain) bool { return d.Host == host && d.ID != id }) {
		return out, taken()
	}
	return out, nil
}

func coversAny(names []string, host string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return covers(name, host) })
}

// maxPEM is the longest certificate, with its chain and its key, that the panel
// reads.
const maxPEM = 64 << 10

// readPEM reads the certificates and the key of a text. What else it has, as
// the comments that some programs write, is left out.
func readPEM(text string) (chain [][]byte, key *pem.Block, err error) {
	if len(text) > maxPEM {
		return nil, nil, errors.New("proxy: the text is too long")
	}
	rest := []byte(text)
	for {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		switch {
		case block.Type == "CERTIFICATE":
			if _, err := x509.ParseCertificate(block.Bytes); err != nil {
				return nil, nil, err
			}
			chain = append(chain, block.Bytes)
		case strings.HasSuffix(block.Type, "PRIVATE KEY"):
			key = &pem.Block{Type: block.Type, Bytes: block.Bytes}
			if block.Type == "ENCRYPTED PRIVATE KEY" || block.Headers["Proc-Type"] != "" {
				return nil, nil, errEncrypted
			}
		}
	}
	if len(chain) == 0 && key == nil {
		return nil, nil, errors.New("proxy: the text has nothing in PEM")
	}
	return chain, key, nil
}

var errEncrypted = errors.New("proxy: the key has a password")

func writePEM(chain [][]byte) string {
	var out strings.Builder
	for _, der := range chain {
		out.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	return out.String()
}

// checkCertificate reads a certificate that somebody brought, with its key.
func checkCertificate(chainText, keyText string, now time.Time) (out store.Certificate, key string, err error) {
	chain, _, err := readPEM(chainText)
	if err != nil || len(chain) == 0 {
		return out, "", invalid(spec.FieldError{Field: "chain", Code: "invalid_format", Detail: "it is a certificate in PEM, and the ones of who signed it"})
	}
	_, block, err := readPEM(keyText)
	switch {
	case errors.Is(err, errEncrypted):
		return out, "", invalid(spec.FieldError{Field: "key", Code: "encrypted", Detail: "the key has a password, and the proxy cannot open it"})
	case err != nil || block == nil:
		return out, "", invalid(spec.FieldError{Field: "key", Code: "invalid_format", Detail: "it is a private key in PEM"})
	}
	out.Chain = writePEM(chain)
	pair, err := tls.X509KeyPair([]byte(out.Chain), pem.EncodeToMemory(block))
	if err != nil {
		return out, "", invalid(spec.FieldError{Field: "key", Code: "other_certificate", Detail: "the key is not the one of the first certificate"})
	}
	der, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		return out, "", err
	}
	key = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return out, "", err
	}
	out.StartsAt, out.EndsAt, out.Issuer = leaf.NotBefore.UTC(), leaf.NotAfter.UTC(), issuerOf(leaf)
	for _, name := range leaf.DNSNames {
		if name, problem := cleanHost(name, true); problem == "" && !slices.Contains(out.Names, name) {
			out.Names = append(out.Names, name)
		}
	}
	switch {
	case len(out.Names) == 0:
		return out, "", invalid(spec.FieldError{Field: "chain", Code: "no_names", Detail: "the certificate is for no domain"})
	case now.After(leaf.NotAfter):
		return out, "", invalid(spec.FieldError{Field: "chain", Code: "expired", Detail: "the certificate ended"})
	}
	return out, key, nil
}

// issuerOf is who signed a certificate, as people call them.
func issuerOf(leaf *x509.Certificate) string {
	name := leaf.Issuer.CommonName
	if len(leaf.Issuer.Organization) > 0 && leaf.Issuer.Organization[0] != "" {
		if name != "" {
			return leaf.Issuer.Organization[0] + " (" + name + ")"
		}
		return leaf.Issuer.Organization[0]
	}
	return name
}
