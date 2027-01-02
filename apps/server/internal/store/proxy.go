package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrDomainTaken says that the server already has a domain with the name.
	ErrDomainTaken = errors.New("store: the server already has the domain")
	// ErrCertificateUsed says that a domain uses the certificate.
	ErrCertificateUsed = errors.New("store: a domain uses the certificate")
)

// Proxy is how the proxy of a server is. A server without one has none.
type Proxy struct {
	Server int64
	// Address is the one of the server where it listens, or empty for all.
	Address   string
	HTTPPort  int
	HTTPSPort int
	// Authority signs the certificates, or empty for Let's Encrypt. Root is the
	// certificate that proves who it is, as PEM, when nobody else knows it.
	Authority string
	Root      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Domain is a name of a server, and where it goes.
type Domain struct {
	ID     int64
	Server int64
	Host   string
	// Kind is "service", "container", "panel" or "redirect". The other fields
	// are the ones of that kind.
	Kind      string
	Stack     string
	Service   string
	Container string
	Port      int
	Redirect  string
	// TLS is "automatic", "own", "internal" or "none". Certificate is the one
	// of "own", and zero for the others.
	TLS         string
	Certificate int64
	// HostAccess says that whoever wrote it could give a name to an application
	// with access to the server.
	HostAccess bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Certificate is one that a person brought.
type Certificate struct {
	ID     int64
	Server int64
	Names  []string
	Issuer string
	// Chain is the certificate and the ones of who signed it, as PEM. Secret is
	// its key, encrypted.
	Chain    string
	Secret   []byte
	StartsAt time.Time
	EndsAt   time.Time
	// HostAccess is as the one of a Domain.
	HostAccess bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// parseTimes reads the dates of a row, into the places of the same order.
func parseTimes(texts []string, out ...*time.Time) error {
	for i, text := range texts {
		value, err := parseTime(text)
		if err != nil {
			return fmt.Errorf("store: a date cannot be read: %w", err)
		}
		*out[i] = value
	}
	return nil
}

// Proxy returns the proxy of a server, or ErrNotFound.
func (s *Store) Proxy(ctx context.Context, server int64) (Proxy, error) {
	p := Proxy{Server: server}
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT address, http_port, https_port, authority, authority_root, created_at, updated_at FROM proxies WHERE server_id = ?`, server).
		Scan(&p.Address, &p.HTTPPort, &p.HTTPSPort, &p.Authority, &p.Root, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Proxy{}, ErrNotFound
	}
	if err != nil {
		return Proxy{}, fmt.Errorf("store: read the proxy of the server %d: %w", server, err)
	}
	return p, parseTimes([]string{created, updated}, &p.CreatedAt, &p.UpdatedAt)
}

// SetProxy stores how the proxy of a server is.
func (s *Store) SetProxy(ctx context.Context, p Proxy) (Proxy, error) {
	now := formatTime(s.now())
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO proxies (server_id, address, http_port, https_port, authority, authority_root, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (server_id) DO UPDATE SET address = excluded.address, http_port = excluded.http_port, https_port = excluded.https_port,
			authority = excluded.authority, authority_root = excluded.authority_root, updated_at = excluded.updated_at`,
		p.Server, p.Address, p.HTTPPort, p.HTTPSPort, p.Authority, p.Root, now, now)
	if isForeign(err) {
		return Proxy{}, ErrNoServer
	}
	if err != nil {
		return Proxy{}, fmt.Errorf("store: store the proxy of the server %d: %w", p.Server, err)
	}
	return s.Proxy(ctx, p.Server)
}

// DeleteProxy forgets the proxy of a server. Its domains stay.
func (s *Store) DeleteProxy(ctx context.Context, server int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM proxies WHERE server_id = ?`, server); err != nil {
		return fmt.Errorf("store: delete the proxy of the server %d: %w", server, err)
	}
	return nil
}

const domainColumns = `id, server_id, host, kind, stack, service, container, port, redirect, tls, IFNULL(certificate_id, 0), host_access, created_at, updated_at`

func scanDomain(row scanner) (Domain, error) {
	var (
		d                Domain
		created, updated string
	)
	err := row.Scan(&d.ID, &d.Server, &d.Host, &d.Kind, &d.Stack, &d.Service, &d.Container, &d.Port, &d.Redirect, &d.TLS, &d.Certificate, &d.HostAccess, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Domain{}, ErrNotFound
	}
	if err != nil {
		return Domain{}, err
	}
	return d, parseTimes([]string{created, updated}, &d.CreatedAt, &d.UpdatedAt)
}

// Domains lists the domains of a server, by name.
func (s *Store) Domains(ctx context.Context, server int64) ([]Domain, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+domainColumns+` FROM domains WHERE server_id = ? ORDER BY host`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the domains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Domain{}
	for rows.Next() {
		d, err := scanDomain(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the domains: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the domains: %w", err)
	}
	return out, nil
}

// SetDomain stores a domain: a new one without an identifier, or all the
// fields of one that exists. The name of the panel is only for administrators
// from then on.
func (s *Store) SetDomain(ctx context.Context, d Domain) (Domain, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Domain{}, fmt.Errorf("store: store the domain: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := formatTime(s.now())
	stored, err := scanDomain(tx.QueryRowContext(ctx, `
		INSERT INTO domains (id, server_id, host, kind, stack, service, container, port, redirect, tls, certificate_id, host_access, created_at, updated_at)
		VALUES (NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, 0), ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET host = excluded.host, kind = excluded.kind, stack = excluded.stack, service = excluded.service, container = excluded.container,
			port = excluded.port, redirect = excluded.redirect, tls = excluded.tls, certificate_id = excluded.certificate_id,
			host_access = excluded.host_access, updated_at = excluded.updated_at
			WHERE server_id = excluded.server_id
		RETURNING `+domainColumns,
		d.ID, d.Server, d.Host, d.Kind, d.Stack, d.Service, d.Container, d.Port, d.Redirect, d.TLS, d.Certificate, d.HostAccess, now, now))
	switch {
	case isUnique(err):
		return Domain{}, ErrDomainTaken
	case isForeign(err):
		return Domain{}, ErrNoServer
	case errors.Is(err, ErrNotFound):
		return Domain{}, err
	case err != nil:
		return Domain{}, fmt.Errorf("store: store the domain: %w", err)
	}
	if d.Kind == "panel" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO panel_names (host, created_at) VALUES (?, ?) ON CONFLICT DO NOTHING`, d.Host, now); err != nil {
			return Domain{}, fmt.Errorf("store: store the name of the panel: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Domain{}, fmt.Errorf("store: store the domain: %w", err)
	}
	return stored, nil
}

// DeleteDomain deletes a domain of a server.
func (s *Store) DeleteDomain(ctx context.Context, server, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM domains WHERE id = ? AND server_id = ?`, id, server)
	if err != nil {
		return fmt.Errorf("store: delete the domain %d: %w", id, err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteStackDomains deletes the domains of a stack, and says how many.
func (s *Store) DeleteStackDomains(ctx context.Context, server int64, stack string) (int, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM domains WHERE server_id = ? AND kind = 'service' AND stack = ?`, server, stack)
	if err != nil {
		return 0, fmt.Errorf("store: delete the domains of a stack: %w", err)
	}
	deleted, err := result.RowsAffected()
	return int(deleted), err
}

// RenameDomainContainer says that a container has another name, and how many
// domains go to it.
func (s *Store) RenameDomainContainer(ctx context.Context, server int64, from, to string) (int, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE domains SET container = ? WHERE server_id = ? AND kind = 'container' AND container = ?`, to, server, from)
	if err != nil {
		return 0, fmt.Errorf("store: rename the container of a domain: %w", err)
	}
	renamed, err := result.RowsAffected()
	return int(renamed), err
}

// PanelNames lists the names that the panel has, or had.
func (s *Store) PanelNames(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT host FROM panel_names ORDER BY host`)
	if err != nil {
		return nil, fmt.Errorf("store: list the names of the panel: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var host string
		if err := rows.Scan(&host); err != nil {
			return nil, fmt.Errorf("store: list the names of the panel: %w", err)
		}
		out = append(out, host)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the names of the panel: %w", err)
	}
	return out, nil
}

// KeepPanelPorts writes down where the proxy receives what is for the panel.
func (s *Store) KeepPanelPorts(ctx context.Context, ports ...int) error {
	for _, port := range ports {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO panel_ports (port) VALUES (?) ON CONFLICT DO NOTHING`, port); err != nil {
			return fmt.Errorf("store: store a port of the panel: %w", err)
		}
	}
	return nil
}

// PanelPorts lists the ports of KeepPanelPorts.
func (s *Store) PanelPorts(ctx context.Context) ([]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT port FROM panel_ports ORDER BY port`)
	if err != nil {
		return nil, fmt.Errorf("store: list the ports of the panel: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int
	for rows.Next() {
		var port int
		if err := rows.Scan(&port); err != nil {
			return nil, fmt.Errorf("store: list the ports of the panel: %w", err)
		}
		out = append(out, port)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the ports of the panel: %w", err)
	}
	return out, nil
}

const certificateColumns = `id, server_id, names, issuer, chain, secret, starts_at, ends_at, host_access, created_at, updated_at`

func scanCertificate(row scanner) (Certificate, error) {
	var (
		c                                    Certificate
		names, starts, ends, created, update string
	)
	err := row.Scan(&c.ID, &c.Server, &names, &c.Issuer, &c.Chain, &c.Secret, &starts, &ends, &c.HostAccess, &created, &update)
	if errors.Is(err, sql.ErrNoRows) {
		return Certificate{}, ErrNotFound
	}
	if err != nil {
		return Certificate{}, err
	}
	if err := json.Unmarshal([]byte(names), &c.Names); err != nil {
		return Certificate{}, fmt.Errorf("store: the names of the certificate %d cannot be read: %w", c.ID, err)
	}
	return c, parseTimes([]string{starts, ends, created, update}, &c.StartsAt, &c.EndsAt, &c.CreatedAt, &c.UpdatedAt)
}

// Certificates lists the certificates that people brought to a server.
func (s *Store) Certificates(ctx context.Context, server int64) ([]Certificate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+certificateColumns+` FROM certificates WHERE server_id = ? ORDER BY names, id`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the certificates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Certificate{}
	for rows.Next() {
		c, err := scanCertificate(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the certificates: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the certificates: %w", err)
	}
	return out, nil
}

// SetCertificate stores a certificate: a new one without an identifier, or all
// the fields of one that exists.
func (s *Store) SetCertificate(ctx context.Context, c Certificate) (Certificate, error) {
	names, err := json.Marshal(c.Names)
	if err != nil {
		return Certificate{}, fmt.Errorf("store: store the certificate: %w", err)
	}
	now := formatTime(s.now())
	stored, err := scanCertificate(s.db.QueryRowContext(ctx, `
		INSERT INTO certificates (id, server_id, names, issuer, chain, secret, starts_at, ends_at, host_access, created_at, updated_at) VALUES (NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET names = excluded.names, issuer = excluded.issuer, chain = excluded.chain, secret = excluded.secret,
			starts_at = excluded.starts_at, ends_at = excluded.ends_at, host_access = excluded.host_access, updated_at = excluded.updated_at
			WHERE server_id = excluded.server_id
		RETURNING `+certificateColumns,
		c.ID, c.Server, string(names), c.Issuer, c.Chain, c.Secret, formatTime(c.StartsAt), formatTime(c.EndsAt), c.HostAccess, now, now))
	switch {
	case isForeign(err):
		return Certificate{}, ErrNoServer
	case errors.Is(err, ErrNotFound):
		return Certificate{}, err
	case err != nil:
		return Certificate{}, fmt.Errorf("store: store the certificate: %w", err)
	}
	return stored, nil
}

// DeleteCertificate deletes a certificate that no domain uses.
func (s *Store) DeleteCertificate(ctx context.Context, server, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM certificates WHERE id = ? AND server_id = ?`, id, server)
	if isForeign(err) {
		return ErrCertificateUsed
	}
	if err != nil {
		return fmt.Errorf("store: delete the certificate %d: %w", id, err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted == 0 {
		return ErrNotFound
	}
	return nil
}

// CountCertificates returns how many certificates have a key of the panel.
func (s *Store) CountCertificates(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM certificates`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the certificates: %w", err)
	}
	return count, nil
}
