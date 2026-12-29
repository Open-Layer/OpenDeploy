package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/proxy"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// ProxyProblem is why the proxy is not as it has to be.
type ProxyProblem struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Proxy is the proxy of a server.
type Proxy struct {
	On            bool          `json:"on" doc:"Without it, the domains do not work. The other fields are empty."`
	State         string        `json:"state" doc:"The state of its container, or empty when there is none."`
	Version       string        `json:"version"`
	Address       string        `json:"address" doc:"The address of the server where it listens. Empty is all of them."`
	HTTPPort      int           `json:"httpPort"`
	HTTPSPort     int           `json:"httpsPort"`
	Authority     string        `json:"authority" doc:"Who signs the automatic certificates. Empty is Let's Encrypt."`
	AuthorityRoot string        `json:"authorityRoot" doc:"The certificate that proves who the authority is, in PEM. Empty when everybody knows it."`
	Problem       *ProxyProblem `json:"problem" doc:"Why it is not as it has to be, or nothing."`
	Panel         bool          `json:"panel" doc:"Whether this server is the one of the panel, so the panel can have a domain here."`
}

// ProxySettings is how somebody wants the proxy of a server.
type ProxySettings struct {
	Address       string `json:"address,omitempty" maxLength:"64" example:"192.0.2.10"`
	HTTPPort      int    `json:"httpPort,omitempty" minimum:"0" maximum:"65535" doc:"Without it, 80. Let's Encrypt enters by the ports 80 or 443, so with others something has to send those here."`
	HTTPSPort     int    `json:"httpsPort,omitempty" minimum:"0" maximum:"65535" doc:"Without it, 443."`
	Authority     string `json:"authority,omitempty" maxLength:"512" example:"https://acme.example.com/directory" doc:"The directory of another authority that speaks ACME. Without it, Let's Encrypt."`
	AuthorityRoot string `json:"authorityRoot,omitempty" maxLength:"65536" doc:"Its root certificate, in PEM, when the usual ones do not include it."`
}

// DomainCertificate is how the certificate of a domain is.
type DomainCertificate struct {
	State   string     `json:"state" enum:"none,valid,expired,pending,failed,unreadable,unknown" doc:"With failed, the proxy tries again. Unreadable is one that somebody brought, after the panel lost its key. Unknown is when the proxy is off, or does not answer."`
	Issuer  string     `json:"issuer"`
	EndsAt  *time.Time `json:"endsAt"`
	Refused string     `json:"refused" enum:",dns,connection,answer,limit,caa,name,unreachable,other" doc:"Why the authority did not sign it, when the state is failed."`
	Detail  string     `json:"detail" doc:"What the authority said."`
}

// Domain is a name of a server, and the application where it goes.
type Domain struct {
	ID            int64             `json:"id"`
	Host          string            `json:"host" example:"shop.example.com"`
	Kind          string            `json:"kind" enum:"service,container,panel,redirect"`
	Stack         string            `json:"stack"`
	Service       string            `json:"service"`
	Container     string            `json:"container"`
	Port          int               `json:"port" doc:"The one of the application, inside of its container. Zero for a domain of the panel and for a redirection."`
	Redirect      string            `json:"redirect" doc:"The domain where it sends."`
	TLS           string            `json:"tls" enum:"automatic,own,internal,none"`
	CertificateID int64             `json:"certificateId" doc:"The certificate that somebody brought. Zero for the others."`
	Certificate   DomainCertificate `json:"certificate"`
	Problem       string            `json:"problem" enum:",missing,stopped,no_network,not_allowed" doc:"Why the application does not answer. With not_allowed, it got access to the server after somebody without the permission host.access wrote the domain."`
	Protected     bool              `json:"protected" doc:"Whether it is the panel, or an application with access to the server. Then only who has the permission host.access can change it."`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`
}

// DomainFields is a domain that somebody writes.
type DomainFields struct {
	Host          string `json:"host" minLength:"1" maxLength:"253" example:"shop.example.com" doc:"A name with ASCII letters. One with others goes in its form with xn--. A name as *.example.com needs a certificate of yours."`
	Kind          string `json:"kind" enum:"service,container,panel,redirect" doc:"A service of a stack, a container, the panel itself, or only a redirection to another domain."`
	Stack         string `json:"stack,omitempty" maxLength:"63"`
	Service       string `json:"service,omitempty" maxLength:"128"`
	Container     string `json:"container,omitempty" maxLength:"128"`
	Port          int    `json:"port,omitempty" minimum:"0" maximum:"65535" doc:"The port where the application listens, inside of its container. It does not need to be published."`
	Redirect      string `json:"redirect,omitempty" maxLength:"253" example:"example.com"`
	TLS           string `json:"tls" enum:"automatic,own,internal,none" doc:"Automatic asks Let's Encrypt for it. Internal is signed by the proxy itself, and the browsers warn about it. None is only HTTP."`
	CertificateID int64  `json:"certificateId,omitempty" minimum:"0" doc:"Only for own."`
}

// Certificate is one that a person brought.
type Certificate struct {
	ID        int64     `json:"id"`
	Names     []string  `json:"names" doc:"The domains that it is good for."`
	Issuer    string    `json:"issuer"`
	State     string    `json:"state" enum:"valid,expired,unreadable"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
	Domains   []string  `json:"domains" doc:"The domains of the server that use it."`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CertificateFiles are the two files of a certificate.
type CertificateFiles struct {
	Chain string `json:"chain" minLength:"1" maxLength:"65536" doc:"The certificate, and after it the ones of who signed it, in PEM."`
	Key   string `json:"key" minLength:"1" maxLength:"65536" format:"password" doc:"Its private key, in PEM and without a password. The panel encrypts it, and the API never returns it."`
}

type domainInput struct {
	ID int64 `path:"id" doc:"The identifier of the domain."`
}

type certificateInput struct {
	ID int64 `path:"id" doc:"The identifier of the certificate."`
}

func proxyOf(s proxy.Status, panel bool) Proxy {
	out := Proxy{State: s.State, Version: s.Version, Panel: panel}
	if s.Settings != nil {
		out.On = true
		out.Address, out.HTTPPort, out.HTTPSPort = s.Settings.Address, s.Settings.HTTPPort, s.Settings.HTTPSPort
		out.Authority, out.AuthorityRoot = s.Settings.Authority, s.Settings.Root
	}
	if s.Problem != nil {
		out.Problem = &ProxyProblem{Code: s.Problem.Code, Detail: s.Problem.Detail}
	}
	return out
}

func domainOf(d proxy.Domain) Domain {
	return Domain{
		ID: d.ID, Host: d.Host, Kind: d.Kind, Stack: d.Stack, Service: d.Service, Container: d.Container, Port: d.Port, Redirect: d.Redirect,
		TLS: d.TLS, CertificateID: d.Domain.Certificate, Problem: d.Problem, Protected: d.Access,
		Certificate: DomainCertificate{State: d.Signed.State, Issuer: d.Signed.Issuer, EndsAt: moment(d.Signed.EndsAt), Refused: d.Signed.Refused, Detail: d.Signed.Detail},
		CreatedAt:   d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

func draftOf(f DomainFields) proxy.Draft {
	return proxy.Draft{
		Host: f.Host, Kind: f.Kind, Stack: f.Stack, Service: f.Service, Container: f.Container, Port: f.Port,
		Redirect: f.Redirect, TLS: f.TLS, Certificate: f.CertificateID,
	}
}

func certificateOf(c proxy.Certificate) Certificate {
	return Certificate{
		ID: c.ID, Names: c.Names, Issuer: c.Issuer, State: c.State, StartsAt: c.StartsAt, EndsAt: c.EndsAt, Domains: c.Domains,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

const (
	// proxyTime is how long turning the proxy on can take, with the download of
	// its image.
	proxyTime = 10 * time.Minute
	// domainTime is how long a change of a domain can take.
	domainTime = 2 * time.Minute
)

func registerDomains(reg *spec.Registry, deps Dependencies) {
	read, manage, access := string(rbac.ResourcesRead), string(rbac.DomainsManage), string(rbac.HostAccess)

	spec.Handle(reg, spec.Operation{
		ID: "proxy.get", Method: http.MethodGet, Path: onServer + "/proxy", Tag: tagDomains, Permission: read,
		Summary: "Describes the proxy of the server.",
	}, func(ctx context.Context, _ *struct{}) (Proxy, error) {
		status, err := on(ctx).Proxy.Status(ctx)
		return proxyOf(status, on(ctx).Proxy.Panel != nil), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "proxy.set", Method: http.MethodPut, Path: onServer + "/proxy", Tag: tagDomains, Permission: access, Timeout: proxyTime,
		Summary: "Turns the proxy of the server on, or changes how it is.",
		Description: "The panel installs Caddy in a container. It takes the ports 80 and 443 of the server, or others. " +
			"If it does not start, nothing changes.",
	}, func(ctx context.Context, in *struct{ Body ProxySettings }) (Proxy, error) {
		wanted := proxy.Settings{Address: in.Body.Address, HTTPPort: in.Body.HTTPPort, HTTPSPort: in.Body.HTTPSPort, Authority: in.Body.Authority, Root: in.Body.AuthorityRoot}
		if wanted.HTTPPort == 0 {
			wanted.HTTPPort = 80
		}
		if wanted.HTTPSPort == 0 {
			wanted.HTTPSPort = 443
		}
		note(ctx, "http", wanted.HTTPPort, "https", wanted.HTTPSPort, "authority", wanted.Authority)
		status, err := on(ctx).Proxy.Turn(ctx, wanted)
		if err != nil {
			return Proxy{}, err
		}
		deps.audit(ctx, "proxy.set", "address", wanted.Address, "http", wanted.HTTPPort, "https", wanted.HTTPSPort, "authority", wanted.Authority)
		return proxyOf(status, on(ctx).Proxy.Panel != nil), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "proxy.delete", Method: http.MethodDelete, Path: onServer + "/proxy", Tag: tagDomains, Permission: access, Timeout: domainTime,
		Summary:     "Turns the proxy of the server off.",
		Description: "No domain of the server works until it is on again. The domains and their certificates stay.",
	}, func(ctx context.Context, _ *struct{}) (spec.None, error) {
		if err := on(ctx).Proxy.Off(ctx); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "proxy.delete")
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "domains.list", Method: http.MethodGet, Path: onServer + "/domains", Tag: tagDomains, Permission: read,
		Summary: "Lists the domains of the server, with the state of each certificate.",
	}, func(ctx context.Context, _ *struct{}) ([]Domain, error) {
		found, err := on(ctx).Proxy.Domains(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Domain, 0, len(found))
		for _, d := range found {
			out = append(out, domainOf(d))
		}
		return out, nil
	})

	const rules = "The answer comes when the proxy uses it. A certificate from Let's Encrypt takes some seconds more, and `domains.list` says how it goes. " +
		"The panel, and an application with access to the server, need the permission `host.access` too. So does a name that the panel had before."

	spec.Handle(reg, spec.Operation{
		ID: "domains.create", Method: http.MethodPost, Path: onServer + "/domains", Tag: tagDomains, Permission: manage, Status: http.StatusCreated, Timeout: domainTime,
		Summary:     "Gives a domain to an application.",
		Description: rules,
	}, func(ctx context.Context, in *struct{ Body DomainFields }) (Domain, error) {
		note(ctx, "domain", in.Body.Host)
		d, err := on(ctx).Proxy.SetDomain(ctx, 0, draftOf(in.Body), can(ctx, rbac.HostAccess))
		if err != nil {
			return Domain{}, err
		}
		deps.audit(ctx, "domain.create", "domain", d.Host, "kind", d.Kind)
		return domainOf(d), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "domains.update", Method: http.MethodPut, Path: onServer + "/domains/{id}", Tag: tagDomains, Permission: manage, Timeout: domainTime,
		Summary:     "Changes a domain.",
		Description: rules,
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the domain."`
		Body DomainFields
	}) (Domain, error) {
		if in.ID < 1 {
			return Domain{}, spec.NotFound("domain.not_found", "there is no such domain")
		}
		note(ctx, "domain", in.Body.Host)
		d, err := on(ctx).Proxy.SetDomain(ctx, in.ID, draftOf(in.Body), can(ctx, rbac.HostAccess))
		if err != nil {
			return Domain{}, err
		}
		deps.audit(ctx, "domain.update", "domain", d.Host, "kind", d.Kind)
		return domainOf(d), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "domains.delete", Method: http.MethodDelete, Path: onServer + "/domains/{id}", Tag: tagDomains, Permission: manage, Timeout: domainTime,
		Summary: "Deletes a domain. Its application goes on.",
	}, func(ctx context.Context, in *domainInput) (spec.None, error) {
		host, err := on(ctx).Proxy.DeleteDomain(ctx, in.ID, can(ctx, rbac.HostAccess))
		if err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "domain.delete", "domain", host)
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "certificates.list", Method: http.MethodGet, Path: onServer + "/certificates", Tag: tagDomains, Permission: read,
		Summary: "Lists the certificates that people brought to the server.",
	}, func(ctx context.Context, _ *struct{}) ([]Certificate, error) {
		found, err := on(ctx).Proxy.Certificates(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Certificate, 0, len(found))
		for _, c := range found {
			out = append(out, certificateOf(c))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "certificates.create", Method: http.MethodPost, Path: onServer + "/certificates", Tag: tagDomains, Permission: manage, Status: http.StatusCreated,
		Summary: "Adds a certificate with its key, for the domains of the server.",
	}, func(ctx context.Context, in *struct{ Body CertificateFiles }) (Certificate, error) {
		c, err := on(ctx).Proxy.SetCertificate(ctx, 0, in.Body.Chain, in.Body.Key, can(ctx, rbac.HostAccess))
		if err != nil {
			return Certificate{}, err
		}
		deps.audit(ctx, "certificate.create", "names", c.Names)
		return certificateOf(c), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "certificates.update", Method: http.MethodPut, Path: onServer + "/certificates/{id}", Tag: tagDomains, Permission: manage, Timeout: domainTime,
		Summary:     "Puts another certificate in the place of one, as before it ends.",
		Description: "The domains that use it go on with the new one, which has to be good for all of them.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the certificate."`
		Body CertificateFiles
	}) (Certificate, error) {
		if in.ID < 1 {
			return Certificate{}, spec.NotFound("certificate.not_found", "there is no such certificate")
		}
		c, err := on(ctx).Proxy.SetCertificate(ctx, in.ID, in.Body.Chain, in.Body.Key, can(ctx, rbac.HostAccess))
		if err != nil {
			return Certificate{}, err
		}
		deps.audit(ctx, "certificate.update", "names", c.Names)
		return certificateOf(c), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "certificates.delete", Method: http.MethodDelete, Path: onServer + "/certificates/{id}", Tag: tagDomains, Permission: manage,
		Summary: "Deletes a certificate that no domain uses.",
	}, func(ctx context.Context, in *certificateInput) (spec.None, error) {
		names := in.names(ctx)
		if err := on(ctx).Proxy.DeleteCertificate(ctx, in.ID); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "certificate.delete", "names", names)
		return spec.None{}, nil
	})
}
