// Package proxy keeps the domains of the applications of a server, and the
// proxy that receives their requests. What is stored is the truth: the panel
// writes the whole configuration of the proxy each time, and puts it back when
// an application starts in another place.
//
// See docs/adr/0013-domains-and-certificates.md.
package proxy

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	keyPurpose = "key of a certificate"

	// calm is how long the panel waits after an event of Docker, because many
	// of them come together.
	calm = time.Second
	// maxCalm is how many times as long it waits when they do not end.
	maxCalm = 5
	// again is when it tries what failed, and always when it looks at
	// everything in case that an event got lost.
	again  = 30 * time.Second
	always = 5 * time.Minute
	// syncTime is how long it can take. The first time has a download.
	syncTime = 10 * time.Minute
)

// PanelAccess is how the proxy speaks with the panel. See Header.
type PanelAccess struct {
	Port   int
	Secret string
	// Certificate is the one that the panel shows, and Name one of its names.
	// Without one, the panel speaks HTTP.
	Certificate []byte
	Name        string
}

// Options is what the service of a server needs.
type Options struct {
	Store  *store.Store
	Box    *secrets.Box
	Server int64
	Engine docker.Engine
	Log    *slog.Logger
	// Panel is only for the server of the panel.
	Panel *PanelAccess
	// Explain turns an error of Docker about the proxy into the one that a
	// person sees.
	Explain func(err error) error
	// Calm is only for the tests, which cannot wait as much.
	Calm time.Duration
}

// Service keeps the proxy of a server.
type Service struct {
	Options

	// changing makes the changes of the proxy one at a time.
	changing sync.Mutex
	// wake says that somebody changed something.
	wake chan struct{}
	jobs sync.WaitGroup

	mu      sync.Mutex
	problem *spec.Error
	seen    map[string]seen
	// watched are the containers that the proxy calls by their address.
	watched map[string]bool
}

// Status is how the proxy of a server is.
type Status struct {
	// Settings is nil when the server has none.
	Settings *store.Proxy
	// State and Version are the ones of its container, or empty without one.
	State   string
	Version string
	// Problem is why the proxy is not as it has to be, or nil.
	Problem *spec.Error
}

// Domain is a domain as people see it.
type Domain struct {
	store.Domain
	// Problem is why nobody gets an answer: one of docker.ProxyPlaceProblems,
	// NotAllowed, or empty.
	Problem string
	// Access says that its application has access to the server.
	Access bool
	// Signed is how its certificate is.
	Signed Signed
}

// NotAllowed says that the application got access to the server after somebody
// who cannot give it wrote the domain.
const NotAllowed = "not_allowed"

// Problems lists why a domain does not answer.
var Problems = append(slices.Clone(docker.ProxyPlaceProblems), NotAllowed)

// New prepares the proxy of a server. It looks after it until ctx ends: call
// Wait then.
func New(ctx context.Context, options Options) *Service {
	options.Calm = cmp.Or(options.Calm, calm)
	s := &Service{Options: options, wake: make(chan struct{}, 1), seen: map[string]seen{}}
	s.reserve(ctx)
	s.jobs.Go(func() { s.run(ctx) })
	return s
}

// Wait waits until everything ends, after the context of the service did.
func (s *Service) Wait(limit time.Duration) {
	done := make(chan struct{})
	go func() {
		s.jobs.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// --- Looking after it ---

// run puts the proxy as it has to be, at the start and each time that something
// changes.
func (s *Service) run(ctx context.Context) {
	for ctx.Err() == nil {
		if _, err := s.Store.Proxy(ctx, s.Server); err != nil {
			if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
				s.Log.Error("the panel cannot read the proxy of a server", "error", err)
			}
			select {
			case <-ctx.Done():
			case <-s.wake:
			case <-time.After(always):
			}
			continue
		}
		s.follow(ctx)
	}
}

// follow looks after a proxy that is on, until somebody turns it off or the
// events of Docker end.
func (s *Service) follow(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events, failed := s.Engine.Events(ctx, time.Time{})
	next := time.NewTimer(0)
	defer next.Stop()
	// first is when the first event came that nobody attended yet.
	var first time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-failed:
			s.pause(ctx, again)
			return
		case event, open := <-events:
			if !open {
				s.pause(ctx, again)
				return
			}
			switch {
			case s.urgent(event):
				next.Reset(0)
			case matters(event):
				if first.IsZero() {
					first = time.Now()
				}
				next.Reset(max(0, min(s.Calm, time.Until(first.Add(maxCalm*s.Calm)))))
			}
		case <-s.wake:
			next.Reset(0)
		case <-next.C:
			first = time.Time{}
			on, err := s.sync(ctx)
			if !on {
				return
			}
			if err != nil {
				next.Reset(again)
			} else {
				next.Reset(always)
			}
		}
	}
}

// pause waits, unless somebody changes something meanwhile.
func (s *Service) pause(ctx context.Context, limit time.Duration) {
	select {
	case <-ctx.Done():
	case <-s.wake:
	case <-time.After(limit):
	}
}

func (s *Service) awake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// matters says whether an event can change where the applications are.
func matters(event docker.Event) bool {
	switch event.Type {
	case "container":
		return slices.Contains([]string{"start", "die", "destroy", "rename"}, event.Action)
	case "network":
		return slices.Contains([]string{"connect", "disconnect", "destroy"}, event.Action)
	}
	return false
}

// urgent says whether a container ended that the proxy calls by its address.
// Another one can have it from then on, and it would receive what is for an
// application with access to the server.
func (s *Service) urgent(event docker.Event) bool {
	if event.Type != "container" || event.Action != "die" && event.Action != "destroy" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.watched[event.ID]
}

// reserve keeps the ports of the proxy for it. The ones where the panel was stay
// for the panel when the proxy is off: its name still goes to this server, and
// the browsers send its session to whoever answers there.
func (s *Service) reserve(ctx context.Context) {
	ports := []int{}
	settings, err := s.Store.Proxy(ctx, s.Server)
	switch {
	case err == nil:
		ports = append(ports, 80, 443, settings.HTTPPort, settings.HTTPSPort)
	case !errors.Is(err, store.ErrNotFound):
		ports = append(ports, 80, 443)
	}
	if s.Server == store.LocalServer {
		kept, err := s.Store.PanelPorts(ctx)
		if err != nil {
			kept = []int{80, 443}
		}
		if len(kept) > 0 {
			ports = append(append(ports, 80, 443), kept...)
		}
	}
	slices.Sort(ports)
	out := []uint16{}
	for _, port := range slices.Compact(ports) {
		out = append(out, uint16(port))
	}
	s.Engine.ReservePorts(out)
}

// sync puts the proxy as what is stored says. It says false when the server has
// none.
func (s *Service) sync(ctx context.Context) (on bool, err error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	ctx, cancel := context.WithTimeout(ctx, syncTime)
	defer cancel()
	settings, err := s.Store.Proxy(ctx, s.Server)
	if errors.Is(err, store.ErrNotFound) {
		s.note(nil)
		return false, nil
	}
	var domains []store.Domain
	if err == nil {
		domains, err = s.Store.Domains(ctx, s.Server)
	}
	if err == nil {
		err = s.apply(ctx, settings, domains, nil)
	}
	if ctx.Err() == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		s.note(err)
	}
	return true, err
}

// note remembers how the last change of the proxy ended, and writes in the log
// what is new.
func (s *Service) note(err error) {
	problem := visible(err)
	s.mu.Lock()
	before := s.problem
	s.problem = problem
	s.mu.Unlock()
	switch {
	case problem != nil && (before == nil || before.Code != problem.Code):
		s.Log.Warn("the proxy of a server is not as it has to be", "code", problem.Code, "error", err)
	case problem == nil && before != nil:
		s.Log.Info("the proxy of a server is as it has to be again")
	}
}

func visible(err error) *spec.Error {
	var problem *spec.Error
	if err == nil || errors.As(err, &problem) {
		return problem
	}
	return &spec.Error{Code: "internal", Err: err}
}

// apply makes the proxy be as some settings and some domains say. replaced is a
// certificate that is not stored yet, or nil.
func (s *Service) apply(ctx context.Context, settings store.Proxy, domains []store.Domain, replaced *store.Certificate) error {
	names, err := s.Store.PanelNames(ctx)
	if err != nil {
		return err
	}
	places, err := s.places(ctx, domains, names)
	if err != nil {
		return err
	}
	watched := map[string]bool{}
	for _, place := range places {
		if place.Self || len(place.Access) > 0 {
			for _, id := range place.Containers {
				watched[id] = true
			}
		}
	}
	s.mu.Lock()
	s.watched = watched
	s.mu.Unlock()
	certificates, err := s.keys(ctx, domains, places, names, replaced)
	if err != nil {
		return err
	}
	routes, networks := s.routes(settings, domains, places)
	wanted := docker.ProxySpec{
		Address: settings.Address, HTTPPort: uint16(settings.HTTPPort), HTTPSPort: uint16(settings.HTTPSPort),
		Networks: networks, Files: map[string][]byte{},
	}
	root := ""
	if settings.Root != "" {
		sum := sha256.Sum256([]byte(settings.Root))
		root = "authority-" + hex.EncodeToString(sum[:8]) + ".pem"
		wanted.Files[root] = []byte(settings.Root)
	}
	if wanted.Config, err = build(settings, root, routes, certificates, closedNames(names, routes)); err != nil {
		return err
	}
	return s.Explain(s.Engine.SetProxy(ctx, wanted))
}

func targetOf(d store.Domain) docker.ProxyTarget {
	return docker.ProxyTarget{Stack: d.Stack, Service: d.Service, Container: d.Container, Panel: d.Kind == KindPanel}
}

// closedNames are the names of the panel that a domain with "*" would take: the
// panel does not use them now, and the browsers still have its session. An
// administrator can give them to somebody.
func closedNames(names []string, routes []route) []string {
	var out []string
	for _, name := range names {
		taken, open := false, false
		for _, r := range routes {
			taken = taken || r.Host == name
			if r.Host != name && covers(r.Host, name) {
				taken, open = taken || r.HostAccess, true
			}
		}
		if open && !taken {
			out = append(out, name)
		}
	}
	return out
}

// places finds the applications of some domains. A redirection has none. names
// are the ones of the panel, which nobody else gives to an application.
func (s *Service) places(ctx context.Context, domains []store.Domain, names []string) ([]docker.ProxyPlace, error) {
	out := make([]docker.ProxyPlace, len(domains))
	var targets []docker.ProxyTarget
	var which []int
	for i, d := range domains {
		if !d.HostAccess && slices.Contains(names, d.Host) {
			out[i] = docker.ProxyPlace{Problem: NotAllowed}
			continue
		}
		if d.Kind != KindRedirect {
			targets, which = append(targets, targetOf(d)), append(which, i)
		}
	}
	if len(targets) == 0 {
		return out, nil
	}
	found, err := s.Engine.ProxyPlaces(ctx, targets)
	if err != nil {
		return nil, s.Explain(err)
	}
	for i, place := range found {
		d := domains[which[i]]
		if !d.HostAccess && (place.Self || len(place.Access) > 0) {
			// Nobody who can do it gave it a name.
			place = docker.ProxyPlace{Problem: NotAllowed, Access: place.Access, Self: place.Self}
		}
		out[which[i]] = place
	}
	return out, nil
}

// routes says what the proxy does with each domain, and in which networks it
// has to be.
func (s *Service) routes(settings store.Proxy, domains []store.Domain, places []docker.ProxyPlace) (out []route, networks []string) {
	plain := map[string]bool{}
	known := map[string]bool{}
	for _, d := range domains {
		known[d.Host], plain[d.Host] = true, d.TLS == TLSNone
	}
	for i, d := range domains {
		r := route{Domain: d, hosts: places[i].Hosts, refused: places[i].Problem == NotAllowed}
		networks = append(networks, places[i].Networks...)
		switch d.Kind {
		case KindRedirect:
			switch {
			case plain[d.Redirect]:
				r.to = "http://" + d.Redirect + suffix(settings.HTTPPort, 80)
			case known[d.Redirect]:
				r.to = "https://" + d.Redirect + suffix(settings.HTTPSPort, 443)
			default:
				r.to = "https://" + d.Redirect
			}
		case KindPanel:
			if s.Panel == nil || s.Panel.Certificate == nil {
				continue
			}
			r.panel = s.Panel
		}
		out = append(out, r)
	}
	slices.Sort(networks)
	return out, slices.Compact(networks)
}

// keys opens the certificates that some domains use. One that the panel cannot
// read is left out, and its domain says it.
func (s *Service) keys(ctx context.Context, domains []store.Domain, places []docker.ProxyPlace, names []string, replaced *store.Certificate) ([]brought, error) {
	stored, err := s.Store.Certificates(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	var out []brought
	for _, c := range stored {
		if !slices.ContainsFunc(domains, func(d store.Domain) bool { return d.Certificate == c.ID }) {
			continue
		}
		if replaced != nil && replaced.ID == c.ID {
			c = *replaced
		}
		if host := protected(c, domains, places, names); host != "" {
			s.Log.Warn("a certificate is also for a name that only an administrator can bring one for", "certificate", c.ID, "host", host)
			continue
		}
		key, err := s.Box.Open(c.Secret, keyPurpose)
		if err != nil {
			s.Log.Warn("the panel cannot read the key of a certificate: somebody has to bring it again", "certificate", c.ID)
			continue
		}
		out = append(out, brought{id: c.ID, chain: c.Chain, key: key})
	}
	slices.SortFunc(out, func(a, b brought) int { return cmp.Compare(a.id, b.id) })
	return out, nil
}

// --- The proxy ---

// Settings is how somebody wants the proxy.
type Settings struct {
	Address   string
	HTTPPort  int
	HTTPSPort int
	Authority string
	Root      string
}

// Status describes the proxy of the server.
func (s *Service) Status(ctx context.Context) (Status, error) {
	settings, err := s.Store.Proxy(ctx, s.Server)
	if errors.Is(err, store.ErrNotFound) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	out := Status{Settings: &settings}
	s.mu.Lock()
	out.Problem = s.problem
	s.mu.Unlock()
	found, err := s.Engine.Proxy(ctx)
	if errors.Is(err, docker.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		if out.Problem == nil {
			out.Problem = visible(s.Explain(err))
		}
		return out, nil
	}
	out.State, out.Version = found.State, found.Version
	return out, nil
}

// Turn turns the proxy on, or changes how it is.
func (s *Service) Turn(ctx context.Context, wanted Settings) (Status, error) {
	next, problems := checkSettings(wanted)
	if len(problems) > 0 {
		return Status{}, invalid(problems...)
	}
	next.Server = s.Server
	s.changing.Lock()
	defer s.changing.Unlock()
	domains, err := s.Store.Domains(ctx, s.Server)
	if err != nil {
		return Status{}, err
	}
	if next.Authority == "" {
		// Let's Encrypt signs only the names that everybody can find.
		for _, d := range domains {
			if d.TLS == TLSAutomatic && !public(d.Host) {
				return Status{}, spec.Conflict("proxy.needs_authority", d.Host)
			}
		}
	}
	if err := s.apply(ctx, next, domains, nil); err != nil {
		return Status{}, err
	}
	if slices.ContainsFunc(domains, func(d store.Domain) bool { return d.Kind == KindPanel }) {
		if err := s.Store.KeepPanelPorts(ctx, next.HTTPPort, next.HTTPSPort); err != nil {
			s.awake()
			return Status{}, err
		}
	}
	if _, err := s.Store.SetProxy(ctx, next); err != nil {
		s.awake()
		return Status{}, err
	}
	s.done(ctx)
	return s.Status(ctx)
}

// Off deletes the proxy. The domains and the certificates stay.
func (s *Service) Off(ctx context.Context) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	if _, err := s.Store.Proxy(ctx, s.Server); errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if err := s.Explain(s.Engine.RemoveProxy(ctx)); err != nil {
		return err
	}
	if err := s.Store.DeleteProxy(ctx, s.Server); err != nil {
		return err
	}
	s.done(ctx)
	return nil
}

// done says that the proxy is as it has to be, after a change of a person.
func (s *Service) done(ctx context.Context) {
	s.reserve(context.WithoutCancel(ctx))
	s.note(nil)
	s.mu.Lock()
	clear(s.seen)
	s.mu.Unlock()
	s.awake()
}

// --- The domains ---

// Domains lists the domains of the server, with how each one is.
func (s *Service) Domains(ctx context.Context) ([]Domain, error) {
	stored, err := s.Store.Domains(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	return s.describe(ctx, stored)
}

func (s *Service) describe(ctx context.Context, stored []store.Domain) ([]Domain, error) {
	names, err := s.Store.PanelNames(ctx)
	if err != nil {
		return nil, err
	}
	places, err := s.places(ctx, stored, names)
	if err != nil {
		return nil, err
	}
	signed, err := s.signed(ctx, stored)
	if err != nil {
		return nil, err
	}
	certificates, err := s.Store.Certificates(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	for i, d := range stored {
		if slices.ContainsFunc(certificates, func(c store.Certificate) bool {
			return c.ID == d.Certificate && protected(c, stored, places, names) != ""
		}) {
			places[i].Problem = NotAllowed
		}
	}
	out := make([]Domain, len(stored))
	for i, d := range stored {
		out[i] = Domain{Domain: d, Problem: places[i].Problem, Access: places[i].Self || len(places[i].Access) > 0, Signed: signed[i]}
	}
	return out, nil
}

// Draft is a domain that somebody writes.
type Draft struct {
	Host        string
	Kind        string
	Stack       string
	Service     string
	Container   string
	Port        int
	Redirect    string
	TLS         string
	Certificate int64
}

// SetDomain creates a domain, or changes the one with an identifier. access
// says that whoever asks can give a name to an application with access to the
// server.
func (s *Service) SetDomain(ctx context.Context, id int64, draft Draft, access bool) (Domain, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	settings, err := s.Store.Proxy(ctx, s.Server)
	if errors.Is(err, store.ErrNotFound) {
		return Domain{}, spec.Conflict("proxy.off", "the server has no proxy: an administrator turns it on")
	}
	if err != nil {
		return Domain{}, err
	}
	domains, err := s.Store.Domains(ctx, s.Server)
	if err != nil {
		return Domain{}, err
	}
	next, err := s.check(ctx, settings, domains, id, draft)
	if err != nil {
		return Domain{}, err
	}
	if id != 0 {
		if domains, err = s.without(ctx, domains, id, access); err != nil {
			return Domain{}, err
		}
	}
	if err := s.allowed(ctx, next, access); err != nil {
		return Domain{}, err
	}
	next.HostAccess = access
	if err := s.apply(ctx, settings, append(slices.Clone(domains), next), nil); err != nil {
		return Domain{}, err
	}
	if next.Kind == KindPanel {
		if err := s.Store.KeepPanelPorts(ctx, settings.HTTPPort, settings.HTTPSPort); err != nil {
			s.awake()
			return Domain{}, err
		}
	}
	stored, err := s.Store.SetDomain(ctx, next)
	if err != nil {
		s.awake()
		return Domain{}, explainStore(err, "domain")
	}
	s.done(ctx)
	described, err := s.describe(ctx, []store.Domain{stored})
	if err != nil {
		return Domain{}, err
	}
	return described[0], nil
}

// without returns the other domains, after looking whether somebody can change
// this one.
func (s *Service) without(ctx context.Context, domains []store.Domain, id int64, access bool) ([]store.Domain, error) {
	i := slices.IndexFunc(domains, func(d store.Domain) bool { return d.ID == id })
	if i < 0 {
		return nil, spec.NotFound("domain.not_found", "there is no such domain")
	}
	if !access {
		if domains[i].Kind == KindPanel {
			return nil, noAccess(docker.HostPanel)
		}
		places, err := s.places(ctx, []store.Domain{{Kind: domains[i].Kind, Stack: domains[i].Stack, Service: domains[i].Service, Container: domains[i].Container, HostAccess: true}}, nil)
		if err != nil {
			return nil, err
		}
		if len(places[0].Access) > 0 {
			return nil, noAccess(places[0].Access...)
		}
		if strong(domains[i], places[0]) {
			return nil, noAccess(docker.HostUnknown)
		}
	}
	return slices.Delete(slices.Clone(domains), i, i+1), nil
}

func noAccess(reasons ...string) error {
	return spec.Forbidden("container.host_access", strings.Join(reasons, ", "))
}

// allowed says whether somebody can give a name to an application, and whether
// the proxy can reach it.
func (s *Service) allowed(ctx context.Context, d store.Domain, access bool) error {
	if !access {
		if d.Kind == KindPanel {
			return noAccess(docker.HostPanel)
		}
		names, err := s.Store.PanelNames(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(names, func(name string) bool { return covers(d.Host, name) }) {
			return spec.Forbidden("domain.panel_name", "the panel has, or had, this name")
		}
	}
	if d.Kind == KindRedirect {
		return nil
	}
	d.HostAccess = true
	places, err := s.places(ctx, []store.Domain{d}, nil)
	if err != nil {
		return err
	}
	place := places[0]
	switch {
	case d.Kind == KindPanel && place.Problem != "":
		return spec.Conflict("proxy.panel_outside", "the panel does not run in a container of this server")
	case d.Kind != KindPanel && place.Self:
		return spec.Conflict("domain.is_panel", "it is the panel, which has its own kind of domain")
	case place.Problem == docker.PlaceMissing:
		if d.Kind == KindService {
			// A stack gets its containers some time after somebody creates it.
			// The proxy finds them when they start, and looks at their access
			// then.
			if _, err := s.Store.Stack(ctx, s.Server, d.Stack); !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		return spec.Conflict("domain.target_missing", "there is no such application")
	case place.Problem == docker.PlaceNoNetwork:
		return spec.Conflict("domain.target_no_network", "the application is in no network where the proxy can enter")
	case !access && len(place.Access) > 0:
		return noAccess(place.Access...)
	}
	return nil
}

// DeleteDomain deletes a domain, and says which one it was.
func (s *Service) DeleteDomain(ctx context.Context, id int64, access bool) (string, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	domains, err := s.Store.Domains(ctx, s.Server)
	if err != nil {
		return "", err
	}
	rest, err := s.without(ctx, domains, id, access)
	if err != nil {
		return "", err
	}
	host := ""
	for _, d := range domains {
		if d.ID == id {
			host = d.Host
		}
	}
	settings, err := s.Store.Proxy(ctx, s.Server)
	if err == nil {
		err = s.apply(ctx, settings, rest, nil)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	if err := s.Store.DeleteDomain(ctx, s.Server, id); err != nil {
		s.awake()
		return "", explainStore(err, "domain")
	}
	s.done(ctx)
	return host, nil
}

// RenameContainer says that a container has another name, so it keeps its
// domains.
func (s *Service) RenameContainer(ctx context.Context, from, to string) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	renamed, err := s.Store.RenameDomainContainer(ctx, s.Server, from, to)
	if renamed > 0 {
		s.awake()
	}
	return err
}

// ForgetStack deletes the domains of a stack that is gone, and says how many.
func (s *Service) ForgetStack(ctx context.Context, stack string) (int, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	deleted, err := s.Store.DeleteStackDomains(ctx, s.Server, stack)
	if deleted > 0 {
		s.awake()
	}
	return deleted, err
}
