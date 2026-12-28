package docker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// How long an answer of the engine is good for every page that asks for it.
const (
	infoTTL    = 2 * time.Second
	summaryTTL = 2 * time.Second
	usageTTL   = 3 * time.Second
)

// Shared prepares an engine for the many pages and users of the panel.
//
// Every open page asks again and again for the summary, the information and
// the disk usage, and the last one is slow, because Docker measures it each
// time. So the shared engine keeps each answer for a moment, and lets only
// one request ask for it at a time: the ones that arrive meanwhile wait, and
// get the same answer. Whoever can see the panel cannot make Docker work
// without rest. A prune forgets the answers. For the same reason, everybody who
// follows the use of the containers shares one series of measurements.
//
// It also writes to the log when the engine stops answering and when it
// answers again: once for each change, and not once for each request.
//
// The values that it returns are shared: a caller must not change their
// lists.
func Shared(engine Engine, log *slog.Logger) Engine {
	return &sharedEngine{
		Engine:  engine,
		log:     log,
		info:    newMemo[Info](infoTTL),
		summary: newMemo[Summary](summaryTTL),
		usage:   newMemo[DiskUsage](usageTTL),
		sizes:   newMemo[map[string]int64](usageTTL),
		running: &broadcast[ContainersUsage]{source: engine.ContainersUsage},
	}
}

type sharedEngine struct {
	Engine
	log *slog.Logger

	info    *memo[Info]
	summary *memo[Summary]
	usage   *memo[DiskUsage]
	sizes   *memo[map[string]int64]
	running *broadcast[ContainersUsage]

	mu   sync.Mutex
	down bool
}

// observe notes whether the engine answered, and writes each change to the
// log. A request that its client abandoned says nothing about the engine.
func (s *sharedEngine) observe(err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	down := errors.Is(err, ErrUnavailable)
	s.mu.Lock()
	changed := down != s.down
	s.down = down
	s.mu.Unlock()
	if !changed || s.log == nil {
		return
	}
	if down {
		s.log.Warn("Docker does not answer", "error", err)
	} else {
		s.log.Info("Docker answers again")
	}
}

func (s *sharedEngine) Ping(ctx context.Context) error {
	err := s.Engine.Ping(ctx)
	s.observe(err)
	return err
}

func (s *sharedEngine) Info(ctx context.Context) (Info, error) {
	value, err := s.info.get(ctx, s.Engine.Info)
	s.observe(err)
	return value, err
}

func (s *sharedEngine) Summary(ctx context.Context) (Summary, error) {
	value, err := s.summary.get(ctx, s.Engine.Summary)
	s.observe(err)
	return value, err
}

func (s *sharedEngine) DiskUsage(ctx context.Context) (DiskUsage, error) {
	value, err := s.usage.get(ctx, s.Engine.DiskUsage)
	s.observe(err)
	return value, err
}

func (s *sharedEngine) Prune(ctx context.Context, options PruneOptions) (PruneReport, error) {
	report, err := s.Engine.Prune(ctx, options)
	// Also after an error: a prune that failed can have deleted something.
	s.changed(err)
	return report, err
}

// changed forgets the answers that a change of the resources makes old.
func (s *sharedEngine) changed(err error) {
	s.summary.forget()
	s.usage.forget()
	s.sizes.forget()
	s.observe(err)
}

func (s *sharedEngine) CreateContainer(ctx context.Context, spec ContainerSpec, options ChangeOptions) (ContainerChange, error) {
	change, err := s.Engine.CreateContainer(ctx, spec, options)
	s.changed(err)
	return change, err
}

func (s *sharedEngine) ReplaceContainer(ctx context.Context, id string, spec ContainerSpec, options ChangeOptions) (ContainerChange, error) {
	change, err := s.Engine.ReplaceContainer(ctx, id, spec, options)
	s.changed(err)
	return change, err
}

func (s *sharedEngine) RemoveContainer(ctx context.Context, id string, options RemoveOptions) error {
	err := s.Engine.RemoveContainer(ctx, id, options)
	s.changed(err)
	return err
}

func (s *sharedEngine) ControlContainer(ctx context.Context, id string, action Action, options ChangeOptions) error {
	err := s.Engine.ControlContainer(ctx, id, action, options)
	s.changed(err)
	return err
}

func (s *sharedEngine) OpenSandbox(ctx context.Context, spec SandboxSpec) (Sandbox, error) {
	sandbox, err := s.Engine.OpenSandbox(ctx, spec)
	s.changed(err)
	return sandbox, err
}

func (s *sharedEngine) CloseSandbox(ctx context.Context, name string) error {
	err := s.Engine.CloseSandbox(ctx, name)
	s.changed(err)
	return err
}

func (s *sharedEngine) PullImage(ctx context.Context, reference string, credentials *Credentials, options ChangeOptions, send func(PullProgress) error) error {
	err := s.Engine.PullImage(ctx, reference, credentials, options, send)
	s.changed(err)
	return err
}

func (s *sharedEngine) TagImage(ctx context.Context, id, reference string, options ChangeOptions) error {
	err := s.Engine.TagImage(ctx, id, reference, options)
	s.changed(err)
	return err
}

func (s *sharedEngine) RemoveImage(ctx context.Context, id string, force bool) (ImageRemoval, error) {
	removal, err := s.Engine.RemoveImage(ctx, id, force)
	s.changed(err)
	return removal, err
}

func (s *sharedEngine) CreateVolume(ctx context.Context, spec VolumeSpec, options ChangeOptions) error {
	err := s.Engine.CreateVolume(ctx, spec, options)
	s.changed(err)
	return err
}

func (s *sharedEngine) RemoveVolume(ctx context.Context, name string, options ChangeOptions) error {
	err := s.Engine.RemoveVolume(ctx, name, options)
	s.changed(err)
	return err
}

func (s *sharedEngine) CreateNetwork(ctx context.Context, spec NetworkSpec, options ChangeOptions) (string, error) {
	id, err := s.Engine.CreateNetwork(ctx, spec, options)
	s.changed(err)
	return id, err
}

func (s *sharedEngine) RemoveNetwork(ctx context.Context, id string) error {
	err := s.Engine.RemoveNetwork(ctx, id)
	s.changed(err)
	return err
}

func (s *sharedEngine) DeployStack(ctx context.Context, spec StackSpec, options ChangeOptions, report func(StackProgress)) error {
	err := s.Engine.DeployStack(ctx, spec, options, report)
	s.changed(err)
	return err
}

func (s *sharedEngine) ControlStack(ctx context.Context, project string, action Action, options ChangeOptions) error {
	err := s.Engine.ControlStack(ctx, project, action, options)
	s.changed(err)
	return err
}

func (s *sharedEngine) RemoveStack(ctx context.Context, project string, volumes bool, options ChangeOptions) error {
	err := s.Engine.RemoveStack(ctx, project, volumes, options)
	s.changed(err)
	return err
}

func (s *sharedEngine) SetProxy(ctx context.Context, spec ProxySpec) error {
	err := s.Engine.SetProxy(ctx, spec)
	s.changed(err)
	return err
}

func (s *sharedEngine) RemoveProxy(ctx context.Context) error {
	err := s.Engine.RemoveProxy(ctx)
	s.changed(err)
	return err
}

func (s *sharedEngine) VolumeSizes(ctx context.Context) (map[string]int64, error) {
	sizes, err := s.sizes.get(ctx, s.Engine.VolumeSizes)
	s.observe(err)
	return sizes, err
}

func (s *sharedEngine) Containers(ctx context.Context) ([]ContainerSummary, error) {
	list, err := s.Engine.Containers(ctx)
	s.observe(err)
	return list, err
}

func (s *sharedEngine) ContainersUsage(ctx context.Context, send func(ContainersUsage) error) error {
	err := s.running.follow(ctx, send)
	s.observe(err)
	return err
}

// memo keeps the last answer of something for a moment.
type memo[T any] struct {
	ttl time.Duration
	// turn has room for one: who is in it is asking, and the rest wait.
	turn chan struct{}

	mu    sync.Mutex
	value T
	until time.Time
	// forgotten counts the calls to forget, so an answer that was on its way
	// when one came is not kept.
	forgotten int
}

func newMemo[T any](ttl time.Duration) *memo[T] {
	return &memo[T]{ttl: ttl, turn: make(chan struct{}, 1)}
}

func (m *memo[T]) fresh() (value T, ok bool, forgotten int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.value, time.Now().Before(m.until), m.forgotten
}

func (m *memo[T]) get(ctx context.Context, load func(context.Context) (T, error)) (T, error) {
	var none T
	if value, ok, _ := m.fresh(); ok {
		return value, nil
	}
	select {
	case m.turn <- struct{}{}:
	case <-ctx.Done():
		return none, ctx.Err()
	}
	defer func() { <-m.turn }()

	// Whoever was asking may have left a fresh answer.
	value, ok, forgotten := m.fresh()
	if ok {
		return value, nil
	}
	value, err := load(ctx)
	if err != nil {
		return none, err
	}
	m.mu.Lock()
	if m.forgotten == forgotten {
		m.value, m.until = value, time.Now().Add(m.ttl)
	}
	m.mu.Unlock()
	return value, nil
}

// forget makes the next caller ask again.
func (m *memo[T]) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.until = time.Time{}
	m.forgotten++
}
