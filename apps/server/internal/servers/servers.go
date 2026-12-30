// Package servers keeps the servers that the panel manages. Each one has its
// Docker, its stacks and what it says about itself. The first one is the server
// of the panel. The panel enters the others through SSH, with one key.
//
// See docs/adr/0011-several-servers.md.
package servers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/backups"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/files"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/proxy"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
)

const (
	// measureEvery and measureKeep are the samples of another server: five
	// minutes of them.
	measureEvery = 5 * time.Second
	measureKeep  = 60
	// checkEvery is how often the panel looks whether the Docker of a server
	// that is connected started or stopped.
	checkEvery = 30 * time.Second
	// settle is how long somebody waits for a server that the panel tries
	// again.
	settle = 20 * time.Second
	// checkTime is how long the whole test of a server can take.
	checkTime = 40 * time.Second

	maxName = 64
	maxTags = 10
	maxTag  = 32

	keyPurpose = "key of the servers"
	// maxPassword is the longest password of a user of SSH.
	maxPassword = 1024
)

// Access is how the panel enters a server.
type Access string

const (
	// ByKey is with the key of the panel, which is the same for all of them.
	ByKey Access = "key"
	// ByPassword is with the password of the user.
	ByPassword Access = "password"
)

// accessOf says how the panel enters a server.
func accessOf(stored store.Server) Access {
	if len(stored.Password) > 0 {
		return ByPassword
	}
	return ByKey
}

// passwordPurpose ties a password to its server and its user, so nobody can send
// it to another one, not even with the database.
func passwordPurpose(target remote.Target) string {
	return "password of " + target.User + " at " + target.Address()
}

// Options is what the service needs.
type Options struct {
	Store      *store.Store
	Box        *secrets.Box
	Registries *registries.Service
	// Repositories and Builds are for the stacks that come from Git: where
	// their code is, and a folder to keep it while it is built.
	Repositories *repositories.Service
	Builds       string
	// Uploads has the code of the stacks that somebody uploaded.
	Uploads *uploads.Folder
	Log     *slog.Logger
	// Engine and Host are the ones of the server of the panel.
	Engine docker.Engine
	Host   *hostinfo.Sampler
	// Open returns the engine of another server.
	Open func(door docker.Door) (docker.Engine, error)
	// StackKey and Explain are for the stacks.
	StackKey []byte
	Explain  func(err error) error
	// ExplainProxy is for the proxies. Panel is how the one of the server of
	// the panel speaks with the panel, or nil when it cannot.
	ExplainProxy func(err error) error
	Panel        *proxy.PanelAccess
	// Places are where the backups of every server go. PanelFiles is what a copy
	// of the panel has.
	Places        *backups.Places
	PanelFiles    *backups.PanelFiles
	ExplainBackup func(err error) error
	// Installer returns the script that installs an engine on another server.
	Installer func() ([]byte, error)
	// Timing is only for the tests, which cannot wait as much.
	Timing remote.Timing
}

// Service keeps the servers.
type Service struct {
	Options
	// ctx ends when the panel stops.
	ctx context.Context

	// changing makes the changes of the servers one at a time.
	changing sync.Mutex

	mu      sync.RWMutex
	servers map[int64]*Server
	key     *remote.Key
	public  Key
}

// Server is a server in use.
type Server struct {
	ID     int64
	Engine docker.Engine
	Stacks *stacks.Service
	Proxy  *proxy.Service
	// Backups are nil without places for them, as in some tests.
	Backups *backups.Service
	// Files reads the volumes, with the image of the backups.
	Files *files.Service
	Host  *hostinfo.Sampler

	log   *slog.Logger
	store *store.Store
	// link is nil for the server of the panel. unlink ends it.
	link   *remote.Link
	unlink context.CancelFunc
	// ctx ends when the server is deleted, when the panel enters it in another
	// way, or when the panel stops. The link ends later, so what is changing
	// can leave the server as it was.
	ctx  context.Context
	stop context.CancelFunc
	jobs sync.WaitGroup

	// changes counts what is changing something there, besides the stacks.
	// closed refuses more of them.
	changesMu sync.Mutex
	changes   int
	closed    bool

	mu     sync.Mutex
	stored store.Server
	system remote.System
	// detected is the connection that system is of.
	detected time.Time
	// installation is the last one of an engine, or nil.
	installation *Installation

	countsMu sync.Mutex
	counts   Counts
	countsAt time.Time
}

// View is a server as people see it.
type View struct {
	store.Server
	// Local says that it is the server of the panel.
	Local bool
	// Fingerprint is how people compare its key.
	Fingerprint string
	Access      Access
	Status      remote.Status
	// System is what the server said about itself the last time that it was
	// connected.
	System remote.System
	// Installation is the one of its engine that is running, or that did not work.
	Installation *Installation
}

// Key is the public half of the key of the panel.
type Key struct {
	// Line is what each server needs in ~/.ssh/authorized_keys.
	Line      string
	CreatedAt time.Time
}

// Draft is a server that somebody wants to add, or to try.
type Draft struct {
	Name     string
	Address  string
	Port     int
	Username string
	Tags     []string
	// Access is how the panel enters it. Without one, it is with a password when
	// there is one.
	Access   Access
	Password string
	// Of is the server that somebody tries again, or zero. When it is the same
	// place and the same user, its password is the one of an empty one.
	Of int64
	// Fingerprint is the one that the server has to have, or empty when nobody
	// knows it yet.
	Fingerprint string
	// Engine is the one that the panel uses there. When it is empty, it is the
	// first one that the panel can use.
	Engine remote.Engine
}

// Change is what can change in a server. A nil field stays as it is.
type Change struct {
	Name     *string
	Address  *string
	Port     *int
	Username *string
	Tags     []string
	// Access and Password change how the panel enters it. The password of before is
	// only good for the same place and the same user.
	Access   Access
	Password string
	// Fingerprint accepts that the server has another one.
	Fingerprint string
	// Engine is the one that the panel uses there from now on, or empty.
	Engine remote.Engine
	// Force enters it in the new way also when something is changing there.
	Force bool
}

// Found is what the test of a server says.
type Found struct {
	Fingerprint string
	System      remote.System
	// Version is the one of its engine, when it answers.
	Version string

	hostKey string
}

// Counts are the containers of a server.
type Counts struct {
	Containers int
	Running    int
	// Problems are the ones that restart again and again, that Docker could not
	// delete, or that say that they do not work.
	Problems int
}

// New prepares the servers that the panel has, and starts to connect to them.
// Everything ends when ctx does: call Wait then.
func New(ctx context.Context, options Options) (*Service, error) {
	s := &Service{Options: options, ctx: ctx, servers: map[int64]*Server{}}
	stored, err := options.Store.Servers(ctx)
	if err != nil {
		return nil, err
	}
	if len(stored) > 1 {
		if err := s.loadKey(ctx); err != nil {
			return nil, err
		}
	}
	for _, server := range stored {
		if _, err := s.start(server); err != nil {
			s.Wait(0)
			return nil, err
		}
	}
	return s, nil
}

// start prepares a server and connects to it.
func (s *Service) start(stored store.Server) (*Server, error) {
	server := &Server{ID: stored.ID, stored: stored, store: s.Store, log: s.Log.With("server", stored.ID)}
	server.ctx, server.stop = context.WithCancel(s.ctx)
	var linked context.Context
	linked, server.unlink = context.WithCancel(context.WithoutCancel(s.ctx))
	if stored.ID == store.LocalServer {
		server.Engine, server.Host = s.Engine, s.Host
	} else {
		server.link = remote.NewLink(remote.LinkOptions{
			Target: targetOf(stored), Login: s.loginOf(stored), HostKey: stored.HostKey, Socket: stored.Socket, Log: server.log, Timing: s.Timing,
		})
		engine, err := s.Open(server.link)
		if err != nil {
			server.stop()
			server.unlink()
			return nil, err
		}
		server.Engine = docker.Shared(engine, server.log)
		server.Host = hostinfo.NewRemoteSampler(server.link.Measure, measureEvery, measureKeep)
	}
	var err error
	server.Stacks, err = stacks.New(server.ctx, stacks.Options{
		Store: s.Store, Server: stored.ID, Engine: server.Engine, Registries: s.Registries,
		Repositories: s.Repositories, Builds: s.Builds, Uploads: s.Uploads, Key: s.StackKey, Log: s.Log, Explain: s.Explain,
	})
	if err != nil {
		server.stop()
		server.unlink()
		return nil, err
	}
	options := proxy.Options{Store: s.Store, Box: s.Box, Server: stored.ID, Engine: server.Engine, Log: server.log, Explain: s.ExplainProxy}
	if stored.ID == store.LocalServer {
		options.Panel = s.Panel
	}
	server.Proxy = proxy.New(server.ctx, options)
	if s.Places != nil {
		options := backups.Options{
			Store: s.Store, Places: s.Places, Server: stored.ID, Engine: server.Engine, Stacks: server.Stacks, Log: server.log, Change: server.Change, Explain: s.ExplainBackup,
		}
		if stored.ID == store.LocalServer {
			options.Panel = s.PanelFiles
		}
		server.Backups = backups.New(server.ctx, options)
		server.Files = files.New(server.Backups.Reader)
	}
	if server.link != nil {
		server.jobs.Go(func() { server.link.Run(linked) })
		server.jobs.Go(func() { server.Host.Run(server.ctx) })
		server.jobs.Go(server.watch)
	} else {
		server.jobs.Go(server.recognise)
	}
	s.mu.Lock()
	s.servers[stored.ID] = server
	s.mu.Unlock()
	return server, nil
}

// close ends what a server does. What is changing there has some time to end,
// or to leave things as they were.
func (s *Server) close(limit time.Duration) {
	started := time.Now()
	s.changesMu.Lock()
	s.closed = true
	s.changesMu.Unlock()
	s.stop()
	s.wait(limit)
	for s.changing() && time.Since(started) < limit {
		time.Sleep(20 * time.Millisecond)
	}
	s.unlink()
	s.jobs.Wait()
	if s.link != nil {
		// Without the link, what did not end fails at once.
		s.wait(limit)
		_ = s.Engine.Close()
	}
}

func (s *Server) wait(limit time.Duration) {
	s.Stacks.Wait(limit)
	s.Proxy.Wait(limit)
	if s.Backups != nil {
		s.Backups.Wait(limit)
	}
}

// Change says that something is going to change on the server. Until it calls
// done, the panel does not enter the server in another way, unless an
// administrator insists.
func (s *Server) Change() (done func(), err error) {
	s.changesMu.Lock()
	defer s.changesMu.Unlock()
	if s.closed {
		return nil, spec.Conflict("server.moving", "somebody is changing how the panel enters this server")
	}
	s.changes++
	return sync.OnceFunc(func() {
		s.changesMu.Lock()
		defer s.changesMu.Unlock()
		s.changes--
	}), nil
}

func (s *Server) changing() bool {
	s.changesMu.Lock()
	defer s.changesMu.Unlock()
	return s.changes > 0
}

// hold refuses more changes on the server, before the panel enters it in
// another way. It says false when something is changing there now, and nobody
// insists. free takes them again.
func (s *Server) hold(force bool) bool {
	s.changesMu.Lock()
	defer s.changesMu.Unlock()
	// Every change of a stack starts inside of one of those, so none can start
	// after this.
	if !force && (s.changes > 0 || s.Stacks.Busy()) {
		return false
	}
	s.closed = true
	return true
}

func (s *Server) free() {
	s.changesMu.Lock()
	defer s.changesMu.Unlock()
	s.closed = false
}

// closeTime is how long what is changing on a server has to end when an
// administrator insists, or deletes the server.
const closeTime = 10 * time.Second

// enter begins again with a server that is held: with another address, another
// user or another key. What was open ends, and nothing of it goes on in the new
// connection.
func (s *Service) enter(server *Server, stored store.Server) (*Server, error) {
	server.close(closeTime)
	return s.start(stored)
}

// Wait waits until everything ends, after the context of the service did.
func (s *Service) Wait(limit time.Duration) {
	var all sync.WaitGroup
	for _, server := range s.all() {
		all.Go(func() { server.close(limit) })
	}
	all.Wait()
}

func targetOf(stored store.Server) remote.Target {
	return remote.Target{Host: stored.Address, Port: stored.Port, User: stored.Username}
}

// loginOf is how the panel enters a server that it has. Without what opens its
// password, as after restoring a copy without the key of the panel, it has none.
func (s *Service) loginOf(stored store.Server) remote.Login {
	if accessOf(stored) == ByKey {
		return remote.Login{Key: s.currentKey()}
	}
	password, err := s.Box.Open(stored.Password, passwordPurpose(targetOf(stored)))
	if err != nil {
		s.Log.Warn("the panel cannot read the password of a server: write it again", "server", stored.ID)
	}
	return remote.Login{Password: password}
}

// protect stores in a server how the panel enters it. current is the server of
// before, or nil. It returns whether that changes, and the problem of the password.
func (s *Service) protect(server *store.Server, current *store.Server, access Access, password string) (bool, error) {
	if access == "" {
		switch {
		case password != "":
			access = ByPassword
		case current != nil:
			access = accessOf(*current)
		default:
			access = ByKey
		}
	}
	target := targetOf(*server)
	switch {
	case access == ByKey:
		changed := len(server.Password) > 0
		server.Password = nil
		return changed, nil
	case len(password) > maxPassword:
		return false, invalid(spec.FieldError{Field: "password", Code: "too_long", Detail: fmt.Sprintf("it accepts at most %d characters", maxPassword)})
	case password == "" && current != nil && accessOf(*current) == ByPassword && targetOf(*current) == target:
		server.Password = current.Password
		return false, nil
	case password == "":
		return false, invalid(spec.FieldError{Field: "password", Code: "required", Detail: "it needs the password of the user"})
	}
	closed, err := s.Box.Close(password, passwordPurpose(target))
	if err != nil {
		return false, err
	}
	server.Password = closed
	return true, nil
}

// --- The key ---

// loadKey reads the key of the panel, and creates it when there is none. One
// that cannot be read, because the panel lost what opens it, is of no use: the
// servers need the line of the new one.
func (s *Service) loadKey(ctx context.Context) error {
	s.mu.RLock()
	ready := s.key != nil
	s.mu.RUnlock()
	if ready {
		return nil
	}
	stored, err := s.Store.ServerKey(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return s.createKey(ctx)
	}
	if err != nil {
		return err
	}
	text, err := s.Box.Open(stored.Secret, keyPurpose)
	if err != nil {
		s.Log.Warn("the panel cannot read its key for the servers, and creates another one: each server needs its line")
		return s.createKey(ctx)
	}
	key, err := remote.ParseKey(text)
	if err != nil {
		return err
	}
	s.setKey(key, stored)
	return nil
}

func (s *Service) currentKey() *remote.Key {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.key
}

func (s *Service) setKey(key *remote.Key, stored store.ServerKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key, s.public = key, Key{Line: stored.Public, CreatedAt: stored.CreatedAt}
}

func (s *Service) createKey(ctx context.Context) error {
	text, err := remote.NewKey()
	if err != nil {
		return err
	}
	key, err := remote.ParseKey(text)
	if err != nil {
		return err
	}
	secret, err := s.Box.Close(text, keyPurpose)
	if err != nil {
		return err
	}
	stored, err := s.Store.SetServerKey(ctx, key.Public(), secret)
	if err != nil {
		return err
	}
	s.setKey(key, stored)
	return nil
}

// Key returns the public half of the key of the panel, and creates the key the
// first time.
func (s *Service) Key(ctx context.Context) (Key, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	if err := s.loadKey(ctx); err != nil {
		return Key{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.public, nil
}

// RenewKey creates another key in the place of the one of now. The servers are
// not connected until each one has the new line. force does it also when
// something is changing on them, which has a moment to end.
func (s *Service) RenewKey(ctx context.Context, force bool) (Key, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	var held []*Server
	free := func() {
		for _, server := range held {
			server.free()
		}
	}
	for _, server := range s.all() {
		if server.link == nil || accessOf(server.record()) != ByKey {
			continue
		}
		if !server.hold(force) {
			free()
			return Key{}, busy()
		}
		held = append(held, server)
	}
	if err := s.createKey(ctx); err != nil {
		free()
		return Key{}, err
	}
	var entering sync.WaitGroup
	errs := make([]error, len(held))
	for i, server := range held {
		entering.Go(func() { _, errs[i] = s.enter(server, server.record()) })
	}
	entering.Wait()
	if err := errors.Join(errs...); err != nil {
		return Key{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.public, nil
}

// --- Looking at the servers ---

func (s *Service) all() []*Server {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Server, 0, len(s.servers))
	for _, server := range s.servers {
		out = append(out, server)
	}
	return out
}

// Get returns a server, or false.
func (s *Service) Get(id int64) (*Server, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	server, found := s.servers[id]
	return server, found
}

// Ready returns the servers whose engine answers.
func (s *Service) Ready() []*Server {
	return slices.DeleteFunc(s.List(), func(one *Server) bool {
		view := one.View()
		return view.Status.State != remote.Connected || view.System.Docker != remote.DockerReady
	})
}

// List returns the servers: the one of the panel first, and then the others by
// name.
func (s *Service) List() []*Server {
	out := s.all()
	slices.SortFunc(out, func(a, b *Server) int {
		switch {
		case a.ID == store.LocalServer:
			return -1
		case b.ID == store.LocalServer:
			return 1
		}
		return strings.Compare(strings.ToLower(a.record().Name), strings.ToLower(b.record().Name))
	})
	return out
}

func (s *Server) record() store.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stored
}

// Gone returns a channel that closes when the server is deleted.
func (s *Server) Gone() <-chan struct{} { return s.ctx.Done() }

// View describes the server as it is now.
func (s *Server) View() View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := View{Server: s.stored, System: s.system, Access: accessOf(s.stored)}
	// Nobody who looks at a server needs it.
	out.Password = nil
	if s.link == nil {
		out.Local = true
		out.Status = remote.Status{State: remote.Connected, Since: s.stored.CreatedAt}
		out.System.Docker = remote.DockerReady
		return out
	}
	out.Fingerprint = remote.Fingerprint(s.stored.HostKey)
	out.Status = s.link.Status()
	if out.Status.State == remote.Connected && !s.detected.Equal(out.Status.Since) {
		// It is there, and the panel is asking what it has.
		out.Status.State = remote.Connecting
	}
	if out.System.Docker == "" {
		out.System.Docker = remote.DockerUnknown
	}
	// An engine that appeared in another way makes an old problem of no use.
	if s.installation != nil && (s.installation.Running || out.System.Docker == remote.DockerMissing) {
		installation := *s.installation
		out.Installation = &installation
	}
	return out
}

// Counts counts the containers of the server. Everybody who asks for them at
// the same time gets one answer of Docker.
func (s *Server) Counts(ctx context.Context) (Counts, error) {
	s.countsMu.Lock()
	defer s.countsMu.Unlock()
	if time.Since(s.countsAt) < 3*time.Second {
		return s.counts, nil
	}
	containers, err := s.Engine.Containers(ctx)
	if err != nil {
		return Counts{}, err
	}
	out := Counts{Containers: len(containers)}
	for _, c := range containers {
		running := c.State == docker.StateRunning
		if running {
			out.Running++
		}
		if c.State == docker.StateRestarting || c.State == docker.StateDead || running && c.Health == "unhealthy" {
			out.Problems++
		}
	}
	s.counts, s.countsAt = out, time.Now()
	return out, nil
}

// recognise asks the engine of the panel which one it is, until it says it.
func (s *Server) recognise() {
	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		ctx, cancel := context.WithTimeout(s.ctx, settle)
		info, err := s.Engine.Info(ctx)
		cancel()
		if err == nil {
			s.mu.Lock()
			s.system.Engine, s.system.Rootless = remote.EngineDocker, info.Rootless
			if info.Podman {
				s.system.Engine = remote.EnginePodman
			}
			s.mu.Unlock()
			return
		}
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// watch asks the server what it has each time that it connects, when its Docker
// starts or stops, and from time to time while it has none that works.
func (s *Server) watch() {
	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		status, changed := s.link.Look()
		s.mu.Lock()
		pending := status.State == remote.Connected && !s.detected.Equal(status.Since)
		s.mu.Unlock()
		if pending {
			s.detect(status)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-changed:
			continue
		case <-ticker.C:
		}
		if status, _ = s.link.Look(); status.State != remote.Connected {
			continue
		}
		s.look(status)
	}
}

// look asks a server that is connected whether it still has what the panel knows.
// One without an engine can have it now, and still not let its user in.
func (s *Server) look(status remote.Status) {
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	if err := s.Engine.Ping(ctx); err == nil && s.View().System.Docker == remote.DockerReady {
		return
	}
	s.detect(status)
	if s.entersAgain() {
		s.link.Reconnect()
	}
}

// detect asks the server what it has, on the connection of a status.
func (s *Server) detect(status remote.Status) {
	ctx, cancel := context.WithTimeout(s.ctx, settle)
	defer cancel()
	system, err := s.link.Detect(ctx)
	if err != nil {
		if s.ctx.Err() != nil || remote.ProblemOf(err) != "" {
			// The link says it.
			return
		}
		s.log.Warn("a server does not say what it has", "error", err)
		system = remote.System{Docker: remote.DockerUnknown}
	}
	if system.Docker == remote.DockerReady && s.record().Socket == "" {
		// The first engine that works is the one of the server from now on.
		s.link.Use(system.Socket)
		if _, err := s.store.SetServerSocket(s.ctx, s.ID, system.Socket); err != nil {
			s.log.Warn("could not store the engine of a server", "error", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.system.Docker != system.Docker {
		s.log.Info("the panel looked for the engine of a server", "engine", system.Engine, "state", system.Docker)
	}
	if system.Docker == remote.DockerReady {
		s.stored.Socket = system.Socket
	}
	s.system, s.detected = system, status.Since
}

// Refresh connects again to a server that is not, or asks one that is what it
// has now. It returns when it knows it.
func (s *Server) Refresh(ctx context.Context) View {
	if s.link == nil {
		return s.View()
	}
	ctx, cancel := context.WithTimeout(ctx, settle)
	defer cancel()
	switch view := s.View(); {
	case view.Status.State == remote.Connected && view.System.Docker == remote.DockerReady:
		if status, _ := s.link.Look(); status.State == remote.Connected {
			s.detect(status)
		}
		return s.View()
	case view.Status.State == remote.Connected:
		// A user that just got a group only has it in the next connection.
		s.link.Reconnect()
	default:
		s.link.Retry()
	}
	return s.Settle(ctx)
}

// Settle waits for a moment until the server is connected, or is known not to
// be.
func (s *Server) Settle(ctx context.Context) View {
	ctx, cancel := context.WithTimeout(ctx, settle)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		view := s.View()
		if view.Status.State != remote.Connecting {
			return view
		}
		select {
		case <-ctx.Done():
			return view
		case <-ticker.C:
		}
	}
}

// --- Changing them ---

func invalid(fields ...spec.FieldError) error {
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: fields}
}

func busy() error {
	return spec.Conflict("server.busy", "something is changing on the server")
}

func notFound() error { return spec.NotFound("server.not_found", "there is no such server") }

// Explain turns a problem of the connection into the error that a person sees.
func Explain(problem remote.Problem, err error) error {
	details := map[remote.Problem]string{
		remote.Unreachable:     "nobody answers at the address",
		remote.NotSSH:          "what answers at the address is not a server of SSH that the panel understands",
		remote.Refused:         "the server does not accept the key of the panel",
		remote.RefusedPassword: "the server does not accept the user with this password",
		remote.Changed:         "the server has another fingerprint than the one that it had",
		remote.Lost:            "the connection with the server ended",
	}
	return &spec.Error{Status: http.StatusBadGateway, Code: "server." + string(problem), Detail: details[problem], Err: err, Quiet: true}
}

func explainStore(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return notFound()
	case errors.Is(err, store.ErrServerName):
		return spec.Conflict("server.name_taken", "another server has this name")
	case errors.Is(err, store.ErrServerAddress):
		return spec.Conflict("server.address_taken", "another server has this address and this port")
	case errors.Is(err, store.ErrLocalServer):
		return spec.Conflict("server.is_panel", "the server of the panel is always there")
	}
	return err
}

// printable cleans a short text that a person wrote. It returns false when it
// has something that cannot be shown in one line, or is too long.
func printable(text string, limit int) (string, bool) {
	text = strings.TrimSpace(text)
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > limit {
		return text, false
	}
	return text, !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

// checkNames cleans the name and the tags of a server.
func checkNames(server *store.Server) []spec.FieldError {
	var problems []spec.FieldError
	name, ok := printable(server.Name, maxName)
	server.Name = name
	switch {
	case !ok:
		problems = append(problems, spec.FieldError{Field: "name", Code: "invalid_format", Detail: fmt.Sprintf("it accepts at most %d characters", maxName)})
	case name == "" && server.ID != store.LocalServer:
		problems = append(problems, spec.FieldError{Field: "name", Code: "required", Detail: "it needs a name"})
	}
	tags := []string{}
	for _, tag := range server.Tags {
		tag, ok := printable(tag, maxTag)
		if !ok {
			problems = append(problems, spec.FieldError{Field: "tags", Code: "invalid_format", Detail: fmt.Sprintf("each tag accepts at most %d characters", maxTag)})
			break
		}
		if tag != "" && !slices.ContainsFunc(tags, func(other string) bool { return strings.EqualFold(other, tag) }) {
			tags = append(tags, tag)
		}
	}
	if len(tags) > maxTags {
		problems = append(problems, spec.FieldError{Field: "tags", Code: "too_many", Detail: fmt.Sprintf("a server accepts at most %d tags", maxTags)})
	}
	server.Tags = tags
	return problems
}

// checkTarget cleans where a server is.
func checkTarget(server *store.Server) []spec.FieldError {
	var problems []spec.FieldError
	server.Address = strings.ToLower(strings.Trim(strings.TrimSpace(server.Address), "[]"))
	if !remote.ValidHost(server.Address) {
		problems = append(problems, spec.FieldError{Field: "address", Code: "invalid_format", Detail: "it is a name or an IP address, without a protocol or a port"})
	}
	if server.Port < 1 || server.Port > 65535 {
		code := "too_large"
		if server.Port < 1 {
			code = "too_small"
		}
		problems = append(problems, spec.FieldError{Field: "port", Code: code, Detail: "it is a number from 1 to 65535"})
	}
	server.Username = strings.TrimSpace(server.Username)
	if !remote.ValidUser(server.Username) {
		problems = append(problems, spec.FieldError{Field: "username", Code: "invalid_format", Detail: "it is not the name of a user"})
	}
	return problems
}

// wanted is which engine of a server somebody looks for.
type wanted struct {
	// socket is the one of now, and engine the one that somebody chose. Without
	// any, it is the first one that the panel can use.
	socket string
	engine remote.Engine
}

// of says which socket it is, for a server that has some.
func (w wanted) of(system remote.System) string {
	switch {
	case w.engine != "" && remote.EngineOf(w.socket) != w.engine:
		return system.SocketOf(w.engine)
	case w.socket == "" || slices.Contains(system.Ready, w.socket):
		return w.socket
	}
	// Another user has another socket.
	return system.SocketOf(remote.EngineOf(w.socket))
}

// try enters a server, as it would be stored, and asks what it has. known is what
// it has to be.
func (s *Service) try(ctx context.Context, record store.Server, known remote.Known, want wanted) (Found, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()
	if _, err := s.Key(ctx); err != nil {
		return Found{}, err
	}
	target := targetOf(record)
	fail := func(err error) (Found, error) {
		if problem := remote.ProblemOf(err); problem != "" {
			return Found{}, Explain(problem, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return Found{}, Explain(remote.Unreachable, err)
		}
		return Found{}, err
	}
	conn, err := remote.Open(ctx, target, s.loginOf(record), known)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = conn.Close() }()
	found := Found{Fingerprint: remote.Fingerprint(conn.HostKey()), hostKey: conn.HostKey()}
	if found.System, err = conn.Detect(ctx, ""); err != nil {
		return fail(err)
	}
	if socket := want.of(found.System); socket != "" && socket != found.System.Socket {
		if found.System, err = conn.Detect(ctx, socket); err != nil {
			return fail(err)
		}
	}
	if found.System.Docker != remote.DockerReady {
		if want.engine != "" {
			return Found{}, invalid(spec.FieldError{Field: "engine", Code: "not_ready", Detail: "the panel cannot use this engine on the server"})
		}
		return found, nil
	}
	engine, err := s.Open(conn.Door(found.System.Socket))
	if err != nil {
		return Found{}, err
	}
	defer func() { _ = engine.Close() }()
	info, err := engine.Info(ctx)
	if err != nil {
		// There is something in the socket, and the panel does not understand
		// it.
		s.Log.Warn("a server has an engine that the panel cannot use", "address", target.Address(), "error", err)
		found.System.Docker = remote.DockerUnknown
	}
	found.Version = info.Version
	return found, nil
}

// Check tries a server that the panel does not have, or another address of one,
// and changes nothing.
func (s *Service) Check(ctx context.Context, draft Draft) (Found, error) {
	record := store.Server{Address: draft.Address, Port: draft.Port, Username: draft.Username}
	if problems := checkTarget(&record); len(problems) > 0 {
		return Found{}, invalid(problems...)
	}
	known := remote.Known{Fingerprint: draft.Fingerprint}
	var current *store.Server
	if server, found := s.Get(draft.Of); found && server.link != nil {
		stored := server.record()
		current = &stored
	}
	changed, err := s.protect(&record, current, draft.Access, draft.Password)
	if err != nil {
		return Found{}, err
	}
	if !changed && len(record.Password) > 0 {
		// The password that the panel has only goes to its own server.
		known.HostKey = current.HostKey
	}
	return s.try(ctx, record, known, wanted{engine: draft.Engine})
}

// FingerprintOf returns the fingerprint that a server has now, without entering it.
func (s *Service) FingerprintOf(ctx context.Context, id int64) (string, error) {
	server, found := s.Get(id)
	if !found {
		return "", notFound()
	}
	if server.link == nil {
		return "", explainStore(store.ErrLocalServer)
	}
	key, err := remote.HostKeyOf(ctx, targetOf(server.record()))
	if problem := remote.ProblemOf(err); problem != "" {
		return "", Explain(problem, err)
	}
	return remote.Fingerprint(key), err
}

// Add adds a server that the panel can enter, whether it has an engine or not.
func (s *Service) Add(ctx context.Context, draft Draft) (*Server, error) {
	record := store.Server{Name: draft.Name, Address: draft.Address, Port: draft.Port, Username: draft.Username, Tags: draft.Tags}
	if problems := append(checkNames(&record), checkTarget(&record)...); len(problems) > 0 {
		return nil, invalid(problems...)
	}
	if _, err := s.protect(&record, nil, draft.Access, draft.Password); err != nil {
		return nil, err
	}
	found, err := s.try(ctx, record, remote.Known{Fingerprint: draft.Fingerprint}, wanted{engine: draft.Engine})
	if err != nil {
		return nil, err
	}
	record.HostKey = found.hostKey
	if found.System.Docker == remote.DockerReady {
		record.Socket = found.System.Socket
	}

	s.changing.Lock()
	defer s.changing.Unlock()
	stored, err := s.Store.CreateServer(ctx, record)
	if err != nil {
		return nil, explainStore(err)
	}
	return s.start(stored)
}

// Update changes a server. For another address, another user, another engine or
// another fingerprint, it has to be one that the panel can enter. It returns another
// Server then, and the one of before is gone.
func (s *Service) Update(ctx context.Context, id int64, change Change) (*Server, error) {
	server, found := s.Get(id)
	if !found {
		return nil, notFound()
	}
	current := server.record()
	next, err := change.on(current, server.link == nil)
	if err != nil {
		return nil, err
	}
	enters := false
	if server.link != nil {
		if enters, err = s.protect(&next, &current, change.Access, change.Password); err != nil {
			return nil, err
		}
	}
	accepts := change.Fingerprint != "" && change.Fingerprint != remote.Fingerprint(current.HostKey)
	moves := enters || targetOf(next) != targetOf(current) || accepts || change.Engine != "" && change.Engine != remote.EngineOf(current.Socket)
	if moves {
		// It has to be the same server, unless somebody says that they know
		// that it is not.
		known := current.HostKey
		if accepts {
			known = ""
		}
		tried, err := s.try(ctx, next, remote.Known{HostKey: known, Fingerprint: change.Fingerprint}, wanted{socket: current.Socket, engine: change.Engine})
		if err != nil {
			return nil, err
		}
		next.HostKey = tried.hostKey
		if tried.System.Docker == remote.DockerReady {
			next.Socket = tried.System.Socket
		}
	}

	s.changing.Lock()
	defer s.changing.Unlock()
	// Somebody else can have changed it meanwhile.
	if server, found = s.Get(id); !found {
		return nil, notFound()
	}
	latest := server.record()
	if targetOf(latest) != targetOf(current) || latest.HostKey != current.HostKey || !bytes.Equal(latest.Password, current.Password) || current.Socket != "" && latest.Socket != current.Socket {
		if moves {
			return nil, busy()
		}
		// This change is not about where the server is.
		next.Address, next.Port, next.Username, next.HostKey, next.Password = latest.Address, latest.Port, latest.Username, latest.HostKey, latest.Password
	}
	if !moves {
		next.Socket = latest.Socket
	}
	if change.Name == nil {
		next.Name = latest.Name
	}
	if change.Tags == nil {
		next.Tags = latest.Tags
	}
	if moves && !server.hold(change.Force) {
		return nil, busy()
	}
	stored, err := s.Store.UpdateServer(ctx, next)
	if err != nil {
		if moves {
			server.free()
		}
		return nil, explainStore(err)
	}
	if moves {
		return s.enter(server, stored)
	}
	server.mu.Lock()
	server.stored = stored
	server.mu.Unlock()
	return server, nil
}

// on returns a server with the change.
func (change Change) on(server store.Server, local bool) (store.Server, error) {
	if change.Name != nil {
		server.Name = *change.Name
	}
	if change.Tags != nil {
		server.Tags = change.Tags
	}
	problems := checkNames(&server)
	if change.Address != nil || change.Port != nil || change.Username != nil || change.Fingerprint != "" || change.Engine != "" || change.Access != "" || change.Password != "" {
		if local {
			return server, spec.Conflict("server.is_panel", "the panel reaches its own server without a connection")
		}
		if change.Address != nil {
			server.Address = *change.Address
		}
		if change.Port != nil {
			server.Port = *change.Port
		}
		if change.Username != nil {
			server.Username = *change.Username
		}
		problems = append(problems, checkTarget(&server)...)
	}
	if len(problems) > 0 {
		return server, invalid(problems...)
	}
	return server, nil
}

// Restart restarts a whole server. The panel goes with it when it is its own. It
// returns when the system of the server accepted it. force does it also when
// something is changing there, which is left in the middle.
func (s *Service) Restart(ctx context.Context, id int64, force bool) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	server, found := s.Get(id)
	if !found {
		return notFound()
	}
	if !server.hold(force) {
		return busy()
	}
	defer server.free()
	return s.WithImage(ctx, "restart.image."+strconv.FormatInt(id, 10), func(known string) (string, error) {
		return server.Engine.RestartServer(ctx, known)
	})
}

// HostImage is where the panel keeps the image that works on its own server.
const HostImage = "host.image"

// WithImage uses an image that the panel builds for itself, and keeps the one that
// it returns for the next time.
func (s *Service) WithImage(ctx context.Context, key string, use func(known string) (string, error)) error {
	known, _, err := s.Store.Setting(ctx, key)
	if err != nil {
		return err
	}
	image, err := use(known)
	if image != known {
		// Without it, the server only builds the image again the next time.
		if err := s.Store.SetSetting(context.WithoutCancel(ctx), key, image); err != nil {
			s.Log.Warn("could not store the image that the panel built for itself", "for", key, "error", err)
		}
	}
	return err
}

// OpenTerminal opens a shell on a server. In the one of the panel it is the one of
// root, and in the others the one of the user of SSH.
func (s *Service) OpenTerminal(ctx context.Context, server *Server, cols, rows uint) (docker.Terminal, error) {
	if server.link != nil {
		shell, err := server.link.Shell(ctx, cols, rows)
		if err != nil {
			return nil, explainShell(err)
		}
		return shell, nil
	}
	var opened docker.Terminal
	err := s.WithImage(ctx, HostImage, func(known string) (string, error) {
		terminal, image, err := server.Engine.OpenServerTerminal(ctx, known, cols, rows)
		opened = terminal
		return image, err
	})
	if err != nil {
		return nil, err
	}
	return opened, nil
}

func explainShell(err error) error {
	if errors.Is(err, remote.ErrNoShell) {
		return spec.Conflict("server.no_shell", "the server does not give a shell to its user of SSH")
	}
	if problem := remote.ProblemOf(err); problem != "" {
		return Explain(problem, err)
	}
	return err
}

// HoldPanel refuses more changes on the server of the panel, before the panel
// ends. It fails when something is changing there now, and nobody insists. The
// function takes them again.
func (s *Service) HoldPanel(force bool) (func(), error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	server, found := s.Get(store.LocalServer)
	if !found {
		return nil, notFound()
	}
	if !server.hold(force) {
		return nil, busy()
	}
	return server.free, nil
}

// Delete forgets a server. Nothing changes on it: its containers stay as they
// are, and so does the line of the key of the panel. force does it also when
// something is changing there, which has a moment to end.
func (s *Service) Delete(ctx context.Context, id int64, force bool) (View, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	server, found := s.Get(id)
	if !found {
		return View{}, notFound()
	}
	if server.link == nil {
		return View{}, explainStore(store.ErrLocalServer)
	}
	if !server.hold(force) {
		return View{}, busy()
	}
	view := server.View()
	if err := s.Store.DeleteServer(ctx, id); err != nil {
		server.free()
		return View{}, explainStore(err)
	}
	s.mu.Lock()
	delete(s.servers, id)
	s.mu.Unlock()
	server.close(closeTime)
	if err := s.Uploads.Forget(id); err != nil {
		s.Log.Warn("the code of the stacks of a deleted server stays in the disk of the panel", "server", id, "error", err)
	}
	return view, nil
}
