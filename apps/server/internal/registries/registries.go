// Package registries keeps the registries that the images come from, with
// their credentials. The passwords are encrypted before they are stored, and
// they only leave this package on their way to Docker.
//
// See docs/adr/0006-security-model.md.
package registries

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// Registry is a stored registry, without its password.
type Registry struct {
	ID      int64
	Name    string
	Address string
	// Server is the only server that uses it, or zero when all of them do.
	Server   int64
	Username string
	// Unreadable says that the key of the panel cannot read the password, as
	// after losing the key. Somebody has to write it again.
	Unreadable bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// New is what a new registry needs. Without a username, it is a registry
// without credentials.
type New struct {
	Name     string
	Address  string
	Server   int64
	Username string
	Password string
}

// Change is what can change in a registry. A nil field stays as it is.
type Change struct {
	Name    *string
	Address *string
	// Server is zero for a registry of every server.
	Server   *int64
	Username *string
	Password *string
}

// Check is what to try against a registry.
type Check struct {
	// ID is a stored registry, or zero. Its password is the one to try when
	// the request has none.
	ID      int64
	Address string
	// Server is the one that the registry is for, or zero.
	Server   int64
	Username string
	Password string
}

// Service keeps the registries.
type Service struct {
	store *store.Store
	box   *secrets.Box
}

// NewService creates the service.
func NewService(db *store.Store, box *secrets.Box) *Service {
	return &Service{store: db, box: box}
}

// addressPattern is a host with an optional port. Docker only takes the first
// part of the name of an image as a registry when it has a dot or a port, or
// when it is "localhost", so another address would never be used.
var addressPattern = regexp.MustCompile(`^(localhost|[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+|[a-z0-9]([a-z0-9-]*[a-z0-9])?:[0-9]{1,5}|\[[0-9a-f:]+\])(:[0-9]{1,5})?$`)

// ofOneServer says whether an address is another registry on each server, as
// "localhost". The one that somebody opens there on another server would
// receive the password.
func ofOneServer(address string) bool {
	host := address
	if at := strings.LastIndexByte(address, ':'); at >= 0 && !strings.HasSuffix(address, "]") {
		host = address[:at]
	}
	if localName.MatchString(host) {
		return true
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		// Systems read a number in many ways: "127.1" and "0" are the server
		// itself too.
		return localNumber.MatchString(host)
	}
	return ip.Unmap().IsLoopback() || ip.IsUnspecified()
}

var (
	// localName has the names that systems give to themselves in /etc/hosts.
	localName = regexp.MustCompile(`^(localhost[46]?(\.localdomain[46]?)?|ip6-(localhost|loopback)|.+\.localhost)$`)
	// localNumber is an address that is not written as the ones of people.
	localNumber = regexp.MustCompile(`^(.+\.)?(0x[0-9a-f]*|[0-9]+)$`)
)

// purpose binds a password to the place that it is for. The panel then cannot
// send it to another one, not even by mistake. An address that is another
// registry on each server is another place on each one.
func purpose(r store.Registry) string {
	if ofOneServer(r.Address) && r.Server != store.LocalServer {
		return "registry:" + r.Address + "@" + strconv.FormatInt(r.Server, 10)
	}
	return "registry:" + r.Address
}

func invalid(fields ...spec.FieldError) error {
	return &spec.Error{Status: 422, Code: "request.invalid", Detail: "the request is not valid", Fields: fields}
}

// unreadable is the answer when the password of a registry cannot be read.
func unreadable() error {
	return spec.Conflict("registry.unreadable", "the key of the panel cannot read the stored password, and it has to be written again")
}

func explain(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return spec.NotFound("registry.not_found", "there is no such registry")
	case errors.Is(err, store.ErrRegistryName):
		return spec.Conflict("registry.name_taken", "another registry has this name")
	case errors.Is(err, store.ErrRegistryAddress):
		return spec.Conflict("registry.address_taken", "another registry has this address")
	}
	if errors.Is(err, store.ErrNoServer) {
		return invalid(spec.FieldError{Field: "server", Code: "not_allowed", Detail: "there is no such server"})
	}
	return err
}

func (s *Service) from(r store.Registry) Registry {
	out := Registry{ID: r.ID, Name: r.Name, Address: r.Address, Server: r.Server, Username: r.Username, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.Secret != nil {
		_, err := s.box.Open(r.Secret, purpose(r))
		out.Unreadable = err != nil
	}
	return out
}

// List returns the registries, by name.
func (s *Service) List(ctx context.Context) ([]Registry, error) {
	stored, err := s.store.Registries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Registry, 0, len(stored))
	for _, r := range stored {
		out = append(out, s.from(r))
	}
	return out, nil
}

// checkNames cleans the name and the address of a registry, and says what is
// wrong in them.
func checkNames(r *store.Registry) []spec.FieldError {
	var problems []spec.FieldError
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		problems = append(problems, spec.FieldError{Field: "name", Code: "required", Detail: "it needs a name"})
	}
	r.Address = docker.RegistryAddress(r.Address)
	if !addressPattern.MatchString(r.Address) {
		problems = append(problems, spec.FieldError{Field: "address", Code: "invalid_format", Detail: "it is a host, with a port if it has one, as \"ghcr.io\" or \"registry.example.com:5000\""})
	}
	if r.Server == 0 && ofOneServer(r.Address) {
		problems = append(problems, spec.FieldError{Field: "server", Code: "required", Detail: "this address is another registry on each server, so it needs one"})
	}
	r.Username = strings.TrimSpace(r.Username)
	return problems
}

// Create stores a registry.
func (s *Service) Create(ctx context.Context, in New) (Registry, error) {
	r := store.Registry{Name: in.Name, Address: in.Address, Server: in.Server, Username: in.Username}
	problems := checkNames(&r)
	switch {
	case r.Username != "" && in.Password == "":
		problems = append(problems, spec.FieldError{Field: "password", Code: "required", Detail: "a username needs its password"})
	case r.Username == "" && in.Password != "":
		problems = append(problems, spec.FieldError{Field: "username", Code: "required", Detail: "a password needs its username"})
	}
	if len(problems) > 0 {
		return Registry{}, invalid(problems...)
	}
	if err := s.close(&r, in.Password); err != nil {
		return Registry{}, err
	}
	stored, err := s.store.CreateRegistry(ctx, r)
	if err != nil {
		return Registry{}, explain(err)
	}
	return s.from(stored), nil
}

// close puts the password in a registry, encrypted for its address.
func (s *Service) close(r *store.Registry, password string) error {
	r.Secret = nil
	if r.Username == "" {
		return nil
	}
	var err error
	r.Secret, err = s.box.Close(password, purpose(*r))
	return err
}

// Update changes a registry. Its password stays while its address does. For
// another address it has to be written again: otherwise, who can edit a
// registry could send its password to a server of their own.
func (s *Service) Update(ctx context.Context, id int64, change Change) (Registry, error) {
	current, err := s.store.Registry(ctx, id)
	if err != nil {
		return Registry{}, explain(err)
	}
	next := current
	if change.Name != nil {
		next.Name = *change.Name
	}
	if change.Address != nil {
		next.Address = *change.Address
	}
	if change.Server != nil {
		next.Server = *change.Server
	}
	if change.Username != nil {
		next.Username = *change.Username
	}
	password := ""
	if change.Password != nil {
		password = *change.Password
	}

	problems := checkNames(&next)
	keeps := next.Username != "" && password == "" && purpose(next) == purpose(current) && current.Secret != nil
	switch {
	case next.Username == "" && password != "":
		problems = append(problems, spec.FieldError{Field: "username", Code: "required", Detail: "a password needs its username"})
	case next.Username != "" && password == "" && !keeps:
		problems = append(problems, spec.FieldError{Field: "password", Code: "required", Detail: "a new username or a new address needs the password again"})
	}
	if len(problems) > 0 {
		return Registry{}, invalid(problems...)
	}
	if !keeps {
		if err := s.close(&next, password); err != nil {
			return Registry{}, err
		}
	}
	stored, err := s.store.UpdateRegistry(ctx, next)
	if err != nil {
		return Registry{}, explain(err)
	}
	return s.from(stored), nil
}

// Delete deletes a registry and its credentials, and returns what it was.
func (s *Service) Delete(ctx context.Context, id int64) (Registry, error) {
	current, err := s.store.Registry(ctx, id)
	if err != nil {
		return Registry{}, explain(err)
	}
	if err := s.store.DeleteRegistry(ctx, id); err != nil {
		return Registry{}, explain(err)
	}
	return s.from(current), nil
}

// Check asks a registry whether it accepts some credentials, from the server of
// an engine. The stored password only goes to the place that it was stored for.
func (s *Service) Check(ctx context.Context, engine docker.Registries, in Check) error {
	r := store.Registry{Name: "check", Address: in.Address, Server: in.Server, Username: in.Username}
	problems := checkNames(&r)
	password := in.Password
	if r.Username != "" && password == "" && in.ID != 0 {
		stored, err := s.store.Registry(ctx, in.ID)
		if err != nil {
			return explain(err)
		}
		if purpose(stored) == purpose(r) && stored.Secret != nil {
			if password, err = s.box.Open(stored.Secret, purpose(stored)); err != nil {
				return unreadable()
			}
		}
	}
	if (r.Username == "") != (password == "") {
		field := "password"
		if r.Username == "" {
			field = "username"
		}
		problems = append(problems, spec.FieldError{Field: field, Code: "required", Detail: "the username and the password go together"})
	}
	if len(problems) > 0 {
		return invalid(problems...)
	}
	return engine.CheckRegistry(ctx, docker.Credentials{Address: r.Address, Username: r.Username, Password: password})
}

// For returns the credentials that a server uses for the registry of an image,
// or nil when it has none.
func (s *Service) For(ctx context.Context, server int64, reference string) (*docker.Credentials, error) {
	r, err := s.store.RegistryAt(ctx, server, docker.RegistryOf(reference))
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if r.Username == "" {
		return nil, nil
	}
	password, err := s.box.Open(r.Secret, purpose(r))
	if err != nil {
		return nil, unreadable()
	}
	return &docker.Credentials{Address: r.Address, Username: r.Username, Password: password}, nil
}
