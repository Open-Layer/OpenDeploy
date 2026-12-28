// Package sandboxes opens places to try code that nobody read, as the one that
// an agent of artificial intelligence writes: containers that end by themselves,
// with limits, and apart from the applications.
//
// See docs/adr/0022-sandboxes.md.
package sandboxes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

const (
	// MaxOpen is how many can run at once on a server, and maxRuns how many
	// programs can run at once in all of them.
	MaxOpen = 20
	maxRuns = 20
	// MinMemory is the least memory that one can have.
	MinMemory = 64 << 20
	// MaxOutput is how much of each output of a program comes back, and MaxFile
	// the longest file that somebody can read.
	MaxOutput = 128 << 10
	MaxFile   = 512 << 10
	// fileTime is how long writing or reading a file can take.
	fileTime = 30 * time.Second
)

// Template is an image that is good for a sandbox. It has a shell, and Debian
// installs what is missing.
type Template struct {
	ID    string
	Name  string
	Image string
}

// Templates are the images that whoever can only use sandboxes can choose. Any
// other one needs who can create containers.
var Templates = []Template{
	{ID: "python", Name: "Python 3.14", Image: "python:3.14-slim"},
	{ID: "node", Name: "Node.js 24", Image: "node:24-slim"},
	{ID: "go", Name: "Go 1.27", Image: "golang:1.27"},
	{ID: "debian", Name: "Debian 13", Image: "debian:13-slim"},
	{ID: "tools", Name: "Debian 13, Git and curl", Image: "buildpack-deps:trixie-scm"},
}

// The errors that a person can do something about.
var (
	ErrTooMany   = errors.New("sandboxes: too many are open on the server")
	ErrTooBusy   = errors.New("sandboxes: too many programs run at once")
	ErrTemplate  = errors.New("sandboxes: there is no such template")
	ErrRuntime   = errors.New("sandboxes: the engine does not have this runtime")
	ErrCPUs      = errors.New("sandboxes: the server does not have so many processors")
	ErrMemory    = errors.New("sandboxes: the server does not have so much memory")
	ErrNoFile    = errors.New("sandboxes: there is no such file")
	ErrFile      = errors.New("sandboxes: the sandbox could not use the file")
	ErrLongFile  = errors.New("sandboxes: the file is too long")
	ErrImageFree = errors.New("sandboxes: the image is not one of the templates")
)

// Engine is what the sandboxes need from a container engine.
type Engine interface {
	docker.Sandboxes
	Info(ctx context.Context) (docker.Info, error)
	Image(ctx context.Context, id string) (docker.Image, error)
	PullImage(ctx context.Context, reference string, credentials *docker.Credentials, options docker.ChangeOptions, send func(docker.PullProgress) error) error
}

// Registries gives the credentials of the registry of an image on a server.
type Registries interface {
	For(ctx context.Context, server int64, reference string) (*docker.Credentials, error)
}

// Service opens the sandboxes of every server.
type Service struct {
	registries Registries
	runs       chan struct{}

	mu sync.Mutex
	// opening counts the ones that are starting on each server.
	opening map[int64]int
}

// New returns the service.
func New(registries Registries) *Service {
	return &Service{registries: registries, runs: make(chan struct{}, maxRuns), opening: map[int64]int{}}
}

// Who is the user of a request.
type Who struct {
	ID int64
	// Everything says that it can create containers, so it also uses the
	// sandboxes of the others and any image. Without it, only its own ones and the
	// templates.
	Everything bool
}

func (w Who) sees(one docker.Sandbox) bool { return w.Everything || one.Owner == w.ID }

// Options is what a server offers.
type Options struct {
	CPUs     int
	Memory   int64
	Runtimes []string
}

// isolated are the runtimes that keep a container further from the kernel of the
// server than the usual one. The rest are not for a sandbox.
func isolated(all []string) []string {
	out := []string{}
	for _, name := range all {
		// "runsc", "runsc-kvm", "kata-qemu" or "io.containerd.kata.v2".
		if slices.ContainsFunc(strings.Split(name, "."), func(part string) bool { return strings.HasPrefix(part, "runsc") || strings.HasPrefix(part, "kata") }) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Offers says what a sandbox of a server can have.
func (s *Service) Offers(ctx context.Context, engine Engine) (Options, error) {
	info, err := engine.Info(ctx)
	if err != nil {
		return Options{}, err
	}
	return Options{CPUs: info.CPUs, Memory: info.MemoryBytes, Runtimes: isolated(info.Runtimes)}, nil
}

// Spec is a new sandbox. It has the identifier of a template or an image.
type Spec struct {
	docker.SandboxSpec
	Template string
}

// Open starts a sandbox. It downloads the image if the server does not have it.
func (s *Service) Open(ctx context.Context, server int64, engine Engine, who Who, in Spec) (docker.Sandbox, error) {
	if in.Image == "" {
		at := slices.IndexFunc(Templates, func(one Template) bool { return one.ID == in.Template })
		if at < 0 {
			return docker.Sandbox{}, ErrTemplate
		}
		in.Image = Templates[at].Image
	} else if !who.Everything {
		return docker.Sandbox{}, ErrImageFree
	}
	offers, err := s.Offers(ctx, engine)
	switch {
	case err != nil:
		return docker.Sandbox{}, err
	case in.Runtime != "" && !slices.Contains(offers.Runtimes, in.Runtime):
		return docker.Sandbox{}, ErrRuntime
	case in.CPUs > float64(offers.CPUs):
		return docker.Sandbox{}, ErrCPUs
	case in.Memory > offers.Memory:
		return docker.Sandbox{}, ErrMemory
	}
	if in.Name == "" {
		var random [4]byte
		_, _ = rand.Read(random[:])
		in.Name = hex.EncodeToString(random[:])
	}
	in.Owner = who.ID

	done, err := s.reserve(ctx, server, engine)
	if err != nil {
		return docker.Sandbox{}, err
	}
	defer done()
	if _, err := engine.Image(ctx, in.Image); errors.Is(err, docker.ErrNotFound) {
		credentials, err := s.registries.For(ctx, server, in.Image)
		if err != nil {
			return docker.Sandbox{}, err
		}
		if err := engine.PullImage(ctx, in.Image, credentials, docker.ChangeOptions{}, func(docker.PullProgress) error { return nil }); err != nil {
			return docker.Sandbox{}, err
		}
	} else if err != nil {
		return docker.Sandbox{}, err
	}
	return engine.OpenSandbox(ctx, in.SandboxSpec)
}

// reserve keeps a place for a new sandbox while it starts.
func (s *Service) reserve(ctx context.Context, server int64, engine Engine) (done func(), err error) {
	s.mu.Lock()
	s.opening[server]++
	starting := s.opening[server]
	s.mu.Unlock()
	done = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.opening[server]--
	}
	open, err := engine.Sandboxes(ctx)
	if err == nil && len(open)+starting > MaxOpen {
		err = ErrTooMany
	}
	if err != nil {
		done()
		return nil, err
	}
	return done, nil
}

// List lists the sandboxes that a user can use.
func (s *Service) List(ctx context.Context, engine Engine, who Who) ([]docker.Sandbox, error) {
	all, err := engine.Sandboxes(ctx)
	return slices.DeleteFunc(all, func(one docker.Sandbox) bool { return !who.sees(one) }), err
}

// Get returns one of them. The one of somebody else does not exist.
func (s *Service) Get(ctx context.Context, engine Engine, who Who, name string) (docker.Sandbox, error) {
	all, err := s.List(ctx, engine, who)
	if err != nil {
		return docker.Sandbox{}, err
	}
	for _, one := range all {
		if one.Name == name {
			return one, nil
		}
	}
	return docker.Sandbox{}, fmt.Errorf("%w: there is no sandbox %s", docker.ErrNotFound, name)
}

// Close deletes one.
func (s *Service) Close(ctx context.Context, engine Engine, who Who, name string) error {
	if _, err := s.Get(ctx, engine, who, name); err != nil {
		return err
	}
	return engine.CloseSandbox(ctx, name)
}

// Machine is a server that answers.
type Machine struct {
	ID     int64
	Engine Engine
}

// CloseOld deletes the sandboxes whose time ended, once a minute, until the
// context ends. They end by themselves, but the code that runs in one can stop
// its clock.
func (s *Service) CloseOld(ctx context.Context, log *slog.Logger, machines func() []Machine) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		var closing sync.WaitGroup
		for _, m := range machines() {
			closing.Go(func() {
				ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
				defer cancel()
				if err := closeOld(ctx, m.Engine, time.Now()); err != nil && ctx.Err() == nil {
					log.Warn("a sandbox whose time ended is still there", "server", m.ID, "error", err)
				}
			})
		}
		closing.Wait()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ownEnd is how long a sandbox has to end by itself.
const ownEnd = 15 * time.Second

func closeOld(ctx context.Context, engine Engine, now time.Time) error {
	all, err := engine.Sandboxes(ctx)
	if err != nil {
		// The alerts say it when a server does not answer.
		return nil
	}
	for _, one := range all {
		if now.Sub(one.Until) < ownEnd {
			continue
		}
		if failed := engine.CloseSandbox(ctx, one.Name); failed != nil && !errors.Is(failed, docker.ErrNotFound) {
			err = errors.Join(err, fmt.Errorf("%s: %w", one.Name, failed))
		}
	}
	return err
}

// Run runs a command in the shell of a sandbox.
func (s *Service) Run(ctx context.Context, engine Engine, who Who, name, command string, input []byte, limit time.Duration) (docker.SandboxResult, error) {
	return s.run(ctx, engine, who, name, docker.SandboxRun{Command: []string{"/bin/sh", "-c", command}, Input: input, Limit: limit, Output: MaxOutput})
}

func (s *Service) run(ctx context.Context, engine Engine, who Who, name string, options docker.SandboxRun) (docker.SandboxResult, error) {
	one, err := s.Get(ctx, engine, who, name)
	if err != nil {
		return docker.SandboxResult{}, err
	}
	if !time.Now().Before(one.Until) {
		return docker.SandboxResult{}, fmt.Errorf("%w: the time of the sandbox %s ended", docker.ErrNotFound, name)
	}
	select {
	case s.runs <- struct{}{}:
		defer func() { <-s.runs }()
	default:
		return docker.SandboxResult{}, ErrTooBusy
	}
	return engine.RunInSandbox(ctx, name, options)
}

// place writes the path of a file. A short one starts in the folder of the
// sandbox.
func place(file string) string {
	if !path.IsAbs(file) {
		file = path.Join(docker.SandboxFolder, file)
	}
	return path.Clean(file)
}

// These run inside the sandbox, and the path is never part of their text.
const (
	writeFile = `mkdir -p -- "$(dirname -- "$1")" && cat > "$1" && if [ "$2" = x ]; then chmod +x -- "$1"; fi`
	readFile  = `[ -e "$1" ] || exit 44; head -c "$2" -- "$1"`
	noFile    = 44
)

// Write writes a file of a sandbox, and creates its folder.
func (s *Service) Write(ctx context.Context, engine Engine, who Who, name, file string, content []byte, executable bool) error {
	mode := ""
	if executable {
		mode = "x"
	}
	result, err := s.run(ctx, engine, who, name, docker.SandboxRun{Command: []string{"/bin/sh", "-c", writeFile, "sh", place(file), mode}, Input: content, Limit: fileTime, Output: 4 << 10})
	if err == nil && (result.ExitCode != 0 || result.TimedOut) {
		err = fmt.Errorf("%w: %s", ErrFile, reason(result))
	}
	return err
}

// Read reads one.
func (s *Service) Read(ctx context.Context, engine Engine, who Who, name, file string) ([]byte, error) {
	// With twice the length, the output is never cut.
	result, err := s.run(ctx, engine, who, name, docker.SandboxRun{Command: []string{"/bin/sh", "-c", readFile, "sh", place(file), fmt.Sprint(MaxFile + 1)}, Limit: fileTime, Output: 2 * (MaxFile + 1)})
	switch {
	case err != nil:
		return nil, err
	case result.ExitCode == noFile:
		return nil, ErrNoFile
	case result.ExitCode != 0 || result.TimedOut:
		return nil, fmt.Errorf("%w: %s", ErrFile, reason(result))
	case len(result.Stdout) > MaxFile:
		return nil, ErrLongFile
	}
	return result.Stdout, nil
}

func reason(result docker.SandboxResult) string {
	if result.TimedOut {
		return "it took too long"
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(result.Stderr), ""))
}
