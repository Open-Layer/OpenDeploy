// Package updates says which images of a server are old: the registry has another
// one with the same name. It only asks. Nobody but a person updates something.
//
// See docs/adr/0021-image-updates.md.
package updates

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// every is how old an answer can be before the panel asks again. Some
	// registries count each question as a download, and limit them.
	every = 24 * time.Hour
	// roundTime is how often the panel looks for old answers, and firstRound how
	// long it waits after it starts.
	roundTime  = 10 * time.Minute
	firstRound = time.Minute
	// askTime is how long a registry has to answer.
	askTime = 30 * time.Second
	// again is how long an answer is good for a person who asks to check now.
	again = time.Minute
	// maxImages is how many names of a server the panel checks, and together how
	// many at once.
	maxImages = 300
	together  = 4
	// maxName is how long the name of an image can be.
	maxName = 512
)

// The states of an image.
const (
	Current  = "current"
	Outdated = "outdated"
	// Unknown is one whose registry never answered, and Waiting one that the
	// panel did not check yet.
	Unknown = "unknown"
	Waiting = "waiting"
)

// The problems of a question.
const (
	NotFound    = "not_found"
	Denied      = "denied"
	Unsupported = "unsupported"
	Failed      = "failed"
)

// Engine is what the checks need from a container engine.
type Engine interface {
	Containers(ctx context.Context) ([]docker.ContainerSummary, error)
	Container(ctx context.Context, id string) (docker.Container, error)
	Images(ctx context.Context) ([]docker.ImageSummary, error)
	NewestDigests(ctx context.Context, reference string, credentials *docker.Credentials) ([]string, error)
}

// Registries gives the credentials of the registry of an image on a server.
type Registries interface {
	For(ctx context.Context, server int64, reference string) (*docker.Credentials, error)
}

// Machine is a server that answers.
type Machine struct {
	ID     int64
	Engine Engine
}

// Machines returns the servers of the panel that answer.
func Machines(all *servers.Service) func() []Machine {
	return func() []Machine {
		var out []Machine
		for _, server := range all.Ready() {
			out = append(out, Machine{ID: server.ID, Engine: server.Engine})
		}
		return out
	}
}

// Container is one that uses an image.
type Container struct {
	docker.ContainerSummary
	Outdated bool
}

// Image is a name of an image of a server.
type Image struct {
	// Name has its tag, as "nginx:latest".
	Name      string
	State     string
	Problem   string
	CheckedAt time.Time
	// ID is the image of the server that has the name now, or empty.
	ID string
	// Downloaded says that it is the newest one: its containers only have to be
	// created again.
	Downloaded bool
	Containers []Container
}

// Options is what the service needs.
type Options struct {
	Store      *store.Store
	Registries Registries
	Log        *slog.Logger
	Machines   func() []Machine
	// Now is only for the tests.
	Now func() time.Time
}

// Service checks the images.
type Service struct {
	Options
	mu sync.Mutex
	// checking has the servers with a check that runs.
	checking map[int64]*sync.Mutex
}

// New returns the checks of a panel. They only run by themselves with Run.
func New(options Options) *Service {
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Service{Options: options, checking: map[int64]*sync.Mutex{}}
}

// Run checks the images of every server once a day until the context ends.
func (s *Service) Run(ctx context.Context) {
	wait := firstRound
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = roundTime
		s.Round(ctx)
	}
}

// Round checks what nobody checked in the last day.
func (s *Service) Round(ctx context.Context) {
	var asking sync.WaitGroup
	for _, m := range s.Machines() {
		asking.Go(func() {
			if err := s.check(ctx, m.ID, m.Engine, every, Only{}); err != nil && ctx.Err() == nil {
				s.Log.Warn("could not check the images of a server", "server", m.ID, "error", err)
			}
		})
	}
	asking.Wait()
}

// Only says which images a person asks about: the one of a container, by its
// identifier, or the ones of a stack. Without any, all of them.
type Only struct {
	Container string
	Stack     string
}

func (o Only) has(image Image) bool {
	return o == Only{} || slices.ContainsFunc(image.Containers, func(c Container) bool {
		return (o.Container == "" || c.ID == o.Container) && (o.Stack == "" || c.Project == o.Stack)
	})
}

// Check asks about some images of a server now, and returns what List says of
// them.
func (s *Service) Check(ctx context.Context, server int64, engine Engine, only Only) ([]Image, error) {
	if err := s.check(ctx, server, engine, again, only); err != nil {
		return nil, err
	}
	images, err := s.List(ctx, server, engine)
	return slices.DeleteFunc(images, func(image Image) bool { return !only.has(image) }), err
}

func (s *Service) lock(server int64) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checking[server] == nil {
		s.checking[server] = &sync.Mutex{}
	}
	return s.checking[server]
}

// check asks about some images, if their last answer is older than an age.
func (s *Service) check(ctx context.Context, server int64, engine Engine, age time.Duration, only Only) error {
	lock := s.lock(server)
	lock.Lock()
	defer lock.Unlock()
	images, _, err := s.images(ctx, engine)
	if err != nil {
		return err
	}
	known, err := s.Store.ImageChecks(ctx, server)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(images))
	for _, image := range images {
		names = append(names, image.Name)
	}
	if err := s.Store.KeepImageChecks(ctx, server, names); err != nil {
		return err
	}
	var (
		asking sync.WaitGroup
		free   = make(chan struct{}, together)
		errs   = make([]error, len(names))
	)
	for i, name := range names {
		if last := known[name]; !only.has(images[i]) || !last.CheckedAt.IsZero() && s.Now().Sub(last.CheckedAt) < age {
			continue
		}
		asking.Go(func() {
			free <- struct{}{}
			defer func() { <-free }()
			if ctx.Err() == nil {
				errs[i] = s.ask(ctx, server, engine, name)
			}
		})
	}
	asking.Wait()
	return errors.Join(errs...)
}

// ask asks for one image, and stores the answer.
func (s *Service) ask(ctx context.Context, server int64, engine Engine, name string) error {
	limited, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	credentials, err := s.Registries.For(limited, server, name)
	var found []string
	if err == nil {
		found, err = engine.NewestDigests(limited, name, credentials)
	}
	if ctx.Err() != nil {
		// Whoever asked is gone. It says nothing about the image.
		return nil
	}
	check := store.ImageCheck{Image: name, Digests: found, CheckedAt: s.Now()}
	switch {
	case err == nil:
	case errors.Is(err, docker.ErrNoDigest):
		check.Problem = Unsupported
	case errors.Is(err, docker.ErrNotFound):
		check.Problem = NotFound
	case errors.Is(err, docker.ErrDenied):
		check.Problem = Denied
	default:
		check.Problem = Failed
		s.Log.Debug("a registry did not say which image is the newest", "server", server, "image", name, "error", err)
	}
	return s.Store.SetImageCheck(ctx, server, check)
}

// images returns the names of the images of a server that can have a newer one,
// with the containers that use them, and the digests of every image by its
// identifier.
func (s *Service) images(ctx context.Context, engine Engine) ([]Image, map[string][]string, error) {
	stored, err := engine.Images(ctx)
	if err != nil {
		return nil, nil, err
	}
	containers, err := engine.Containers(ctx)
	if err != nil {
		return nil, nil, err
	}
	places, out := map[string]int{}, []Image{}
	at := func(name string) *Image {
		i, found := places[name]
		if !found {
			i = len(out)
			places[name] = i
			out = append(out, Image{Name: name})
		}
		return &out[i]
	}
	digests := map[string][]string{}
	for _, image := range stored {
		// Docker can name an image by the digest that it has in its registry.
		digests[image.ID] = append(docker.DigestsOf(image.Digests), image.ID)
		if len(image.Digests) == 0 {
			// Somebody built it in the server, and it comes from no registry.
			continue
		}
		for _, tag := range image.Tags {
			if name, ok := docker.TaggedName(tag); ok && len(name) <= maxName {
				at(name).ID = image.ID
			}
		}
	}
	for _, c := range containers {
		if docker.IsTemporary(c.Name) {
			continue
		}
		reference := c.Image
		if strings.HasPrefix(reference, "sha256:") {
			// Another image has its name now. Only its description says which one.
			found, err := engine.Container(ctx, c.ID)
			if errors.Is(err, docker.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			reference = found.Spec.Image
		}
		name, ok := docker.TaggedName(reference)
		// An image that lost its name can have lost its digests with it. Its
		// containers are old when another image has the name now.
		if _, found := places[name]; ok && len(name) <= maxName && (found || len(digests[c.ImageID]) > 1) {
			image := at(name)
			image.Containers = append(image.Containers, Container{ContainerSummary: c})
		}
	}
	slices.SortFunc(out, func(a, b Image) int { return strings.Compare(a.Name, b.Name) })
	return out[:min(len(out), maxImages)], digests, nil
}

// List says which images of a server are old, by their name. It asks no
// registry.
func (s *Service) List(ctx context.Context, server int64, engine Engine) ([]Image, error) {
	images, digests, err := s.images(ctx, engine)
	if err != nil {
		return nil, err
	}
	known, err := s.Store.ImageChecks(ctx, server)
	if err != nil {
		return nil, err
	}
	for i := range images {
		image := &images[i]
		check, found := known[image.Name]
		image.State, image.Problem, image.CheckedAt = Waiting, check.Problem, check.CheckedAt
		if !found {
			continue
		}
		if len(check.Digests) == 0 {
			image.State = Unknown
			continue
		}
		newest := func(id string) bool {
			return slices.ContainsFunc(digests[id], func(one string) bool { return slices.Contains(check.Digests, one) })
		}
		image.State, image.Downloaded = Current, newest(image.ID)
		if !image.Downloaded && image.ID != "" {
			image.State = Outdated
		}
		for j := range image.Containers {
			if c := &image.Containers[j]; !newest(c.ImageID) {
				c.Outdated, image.State = true, Outdated
			}
		}
	}
	return images, nil
}

// Old returns the names of the images of a server that are old and that a
// container uses.
func (s *Service) Old(ctx context.Context, server int64, engine Engine) ([]string, error) {
	images, err := s.List(ctx, server, engine)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, image := range images {
		if slices.ContainsFunc(image.Containers, func(c Container) bool { return c.Outdated && !c.Self }) {
			out = append(out, image.Name)
		}
	}
	return out, nil
}
