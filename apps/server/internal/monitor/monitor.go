// Package monitor looks at every server each minute. It keeps how much each one
// used, visits the health checks, and says when something is wrong.
//
// See docs/adr/0015-monitoring-and-notifications.md.
package monitor

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// keepMinutes is how long the points of each minute stay, and keepQuarters
	// the ones of each quarter of an hour. keepAlerts is for the alerts that
	// ended.
	keepMinutes  = 24 * time.Hour
	keepQuarters = 30 * 24 * time.Hour
	keepAlerts   = 90 * 24 * time.Hour
	// lookTime is how long looking at everything can take. The next look starts
	// one minute after this one.
	lookTime = 40 * time.Second
	// maxSubject is how long the name of a container can be to have a history and
	// alerts, and maxOpen and maxPast how many alerts of a server are open and stay after
	// their end. A server that somebody else controls could invent them without an
	// end.
	maxSubject = 255
	maxOpen    = 200
	maxPast    = 10_000
	// askTime is how long a server has to answer.
	askTime = 20 * time.Second
)

// Engine is what the monitoring needs from a container engine.
type Engine interface {
	Ping(ctx context.Context) error
	Containers(ctx context.Context) ([]docker.ContainerSummary, error)
	Container(ctx context.Context, id string) (docker.Container, error)
	MeasureContainers(ctx context.Context, since *docker.Measure) (*docker.Measure, error)
	Events(ctx context.Context, since time.Time) (<-chan docker.Event, <-chan error)
}

// Machine is a server to look at.
type Machine struct {
	ID   int64
	Name string
	// Problem is why the panel is not in it, or empty.
	Problem string
	Engine  Engine
	// Samples returns the last measures of the server.
	Samples func() []hostinfo.Sample
	// Changing says that the panel is deploying something there.
	Changing func() bool
	// Moved says that its backups wait for a person. It can be nil.
	Moved func(ctx context.Context) (bool, error)
	// Gone closes when the panel leaves the server.
	Gone <-chan struct{}
}

// Machines returns the servers of the panel.
func Machines(all *servers.Service) func() []Machine {
	return func() []Machine {
		var out []Machine
		for _, server := range all.List() {
			view := server.View()
			m := Machine{ID: server.ID, Name: NameOf(view), Engine: server.Engine, Samples: server.Host.History, Changing: server.Stacks.Busy, Gone: server.Gone()}
			switch {
			case view.Status.State != remote.Connected:
				m.Problem = string(view.Status.State)
				if view.Status.Problem != "" {
					m.Problem = string(view.Status.Problem)
				}
			case view.System.Docker != remote.DockerReady:
				m.Problem = problemDocker
			}
			if server.Backups != nil {
				m.Moved = server.Backups.Moved
			}
			out = append(out, m)
		}
		return out
	}
}

// NameOf is how a message calls a server. The one of the panel can have no name.
func NameOf(view servers.View) string {
	if view.Name == "" {
		return "OpenDeploy"
	}
	return view.Name
}

// Options is what the service needs.
type Options struct {
	Store    *store.Store
	Log      *slog.Logger
	Machines func() []Machine
	Network  *outside.Network
	// Notify tells people about what changed.
	Notify func(ctx context.Context, notices []notify.Notice) error
	// Old returns the images of a server that have a newer one. It can be nil.
	Old       func(ctx context.Context, m Machine) ([]string, error)
	UserAgent string

	// The others are only for the tests.
	Now   func() time.Time
	Roots *x509.CertPool
}

// Service looks at the servers.
type Service struct {
	Options
	// changing makes the changes of the health checks and of the rules one at a
	// time.
	changing sync.Mutex
	tries    tries

	// looking lets one look run at a time. What follows is of it.
	looking  sync.Mutex
	watched  map[int64]*watched
	better   map[int64]time.Time
	cleaned  time.Time
	summed   time.Time
	watchers sync.WaitGroup
}

// watched is what the panel remembers of a server between two looks.
type watched struct {
	engine  Engine
	stop    context.CancelFunc
	endings *endings
	// before is the last measure of its containers.
	before *docker.Measure
	// lastLook is when the panel saw its containers for the last time, and
	// away since when it does not answer.
	lastLook time.Time
	away     time.Time
	// starting are the containers that were about to start again in the last
	// look, by their identifier.
	starting map[string]bool
}

// New returns the monitoring of a panel. It does nothing until Run.
func New(options Options) *Service {
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Service{Options: options, watched: map[int64]*watched{}, better: map[int64]time.Time{}}
}

// Run looks at the servers each minute until the context ends.
func (s *Service) Run(ctx context.Context) {
	defer s.watchers.Wait()
	for {
		// At the start of each minute, so the points of all the servers have the
		// same moments.
		now := s.Now()
		select {
		case <-ctx.Done():
			return
		case <-time.After(now.Truncate(time.Minute).Add(time.Minute).Sub(now)):
		}
		if err := s.Look(ctx); err != nil && ctx.Err() == nil {
			s.Log.Error("could not look at the servers", "error", err)
		}
	}
}

func (s *Service) running(ctx context.Context) bool {
	return !errors.Is(ctx.Err(), context.Canceled)
}

// Look looks at everything once.
func (s *Service) Look(ctx context.Context) error {
	s.looking.Lock()
	defer s.looking.Unlock()
	now := s.Now().UTC()
	machines := s.Machines()
	s.follow(ctx, machines, now)

	limited, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	var (
		asking sync.WaitGroup
		seen   = make([]view, len(machines))
		errs   = make([]error, len(machines)+1)
	)
	asking.Go(func() { errs[len(machines)] = s.visitAll(limited, now) })
	for i, m := range machines {
		asking.Go(func() { seen[i], errs[i] = s.see(limited, m, s.watched[m.ID], now) })
	}
	asking.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	errs = append(errs, s.judge(ctx, machines, seen, now), s.clean(ctx, now))
	return errors.Join(errs...)
}

// follow starts to follow the events of the servers that are new, and leaves the
// ones that are gone.
func (s *Service) follow(ctx context.Context, machines []Machine, now time.Time) {
	present := map[int64]bool{}
	for _, m := range machines {
		present[m.ID] = true
		old, found := s.watched[m.ID]
		if found && old.engine == m.Engine {
			continue
		}
		w := &watched{engine: m.Engine, endings: newEndings(), lastLook: now}
		if found {
			// The panel enters it in another way. It is the same server.
			old.stop()
			w.lastLook, w.away = old.lastLook, old.away
		} else if at, err := s.Store.LastUsage(ctx, m.ID); err != nil {
			s.Log.Error("could not read when the panel looked at a server", "server", m.ID, "error", err)
		} else if !at.IsZero() && now.Sub(at) < keepMinutes {
			// What stopped while the panel was off is new too.
			w.lastLook = at
		}
		var following context.Context
		following, w.stop = context.WithCancel(ctx)
		s.watchers.Go(func() { w.endings.follow(following, m, now.Add(-loopTime)) })
		s.watched[m.ID] = w
	}
	for id, w := range s.watched {
		if !present[id] {
			w.stop()
			delete(s.watched, id)
		}
	}
}

// view is what a look says about a server.
type view struct {
	// away is why it does not answer, or empty.
	away string
	// containers is nil when nobody could see them.
	containers []docker.ContainerSummary
	// stopped has the reason of the containers that ended by themselves, by
	// their name.
	stopped map[string]map[string]string
	// disk is the one where Docker keeps its data, or nil.
	disk *hostinfo.Storage
}

// see measures a server and looks at its containers.
func (s *Service) see(ctx context.Context, m Machine, w *watched, now time.Time) (view, error) {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	records, disk := s.measureHost(m, now)
	out := view{away: m.Problem, disk: disk}
	if out.away == "" {
		if err := m.Engine.Ping(ctx); err != nil {
			out.away = problemDocker
		}
	}
	if out.away == "" {
		measure, err := m.Engine.MeasureContainers(ctx, w.before)
		if err == nil {
			w.before = measure
			for _, c := range measure.Containers[:min(len(measure.Containers), store.MaxUsageSeries)] {
				if docker.IsTemporary(c.Name) || len(c.Name) > maxSubject {
					continue
				}
				memory := int64(min(c.MemoryBytes, math.MaxInt64))
				records = append(records, store.UsageRecord{
					UsageSeries: store.UsageSeries{Server: m.ID, Container: c.Name},
					Point:       store.UsagePoint{At: now.Truncate(time.Minute), CPU: c.CPUPercent, CPUMax: c.CPUPercent, Memory: &memory, MemoryMax: &memory},
				})
			}
			out.containers, err = m.Engine.Containers(ctx)
		}
		if err == nil {
			out.stopped, err = w.stopped(ctx, m.Engine, out.containers, m.Changing(), now)
		}
		if err != nil {
			// It can answer in the next minute. Until then, nothing changes.
			out.containers, out.stopped = nil, nil
			s.Log.Debug("a server did not say how its containers are", "server", m.ID, "error", err)
		}
	}
	return out, s.Store.AddUsage(context.WithoutCancel(ctx), records)
}

// measureHost joins the samples of the last minute of a server.
func (s *Service) measureHost(m Machine, now time.Time) ([]store.UsageRecord, *hostinfo.Storage) {
	var (
		point       = store.UsagePoint{At: now.Truncate(time.Minute)}
		series      = store.UsageSeries{Server: m.ID}
		cpu, memory average
		disk        *hostinfo.Storage
	)
	for _, sample := range m.Samples() {
		if age := now.Sub(sample.Time); age < 0 || age >= time.Minute {
			continue
		}
		if sample.CPU != nil {
			cpu.add(sample.CPU.Percent)
		}
		if sample.Memory != nil {
			memory.add(float64(sample.Memory.Used))
			series.MemoryTotal = int64(min(sample.Memory.Total, math.MaxInt64))
		}
		if sample.Storage != nil {
			disk = sample.Storage
		}
	}
	if cpu.count == 0 && memory.count == 0 && disk == nil {
		return nil, nil
	}
	if cpu.count > 0 {
		middle, highest := cpu.of()
		point.CPU, point.CPUMax = &middle, &highest
	}
	if memory.count > 0 {
		middle, highest := memory.of()
		a, b := int64(middle), int64(highest)
		point.Memory, point.MemoryMax = &a, &b
	}
	if disk != nil {
		used := int64(min(disk.Used, math.MaxInt64))
		point.Disk, series.DiskTotal = &used, int64(min(disk.Total, math.MaxInt64))
	}
	return []store.UsageRecord{{UsageSeries: series, Point: point}}, disk
}

type average struct {
	sum, highest float64
	count        int
}

func (a *average) add(value float64) {
	a.sum, a.highest, a.count = a.sum+value, max(a.highest, value), a.count+1
}

func (a *average) of() (middle, highest float64) { return a.sum / float64(a.count), a.highest }

// clean sums the minutes of each quarter of an hour that ended, and forgets what
// is too old.
func (s *Service) clean(ctx context.Context, now time.Time) error {
	quarter := now.Truncate(store.UsageQuarter * time.Minute)
	if !quarter.Equal(s.summed) {
		from := s.summed
		if from.IsZero() {
			// The panel could have stopped before it summed some of them. The
			// first one of the day can have lost some of its minutes.
			from = now.Add(store.UsageQuarter*time.Minute - keepMinutes)
		}
		if err := s.Store.SumUsage(ctx, from, quarter); err != nil {
			return err
		}
		s.summed = quarter
	}
	if now.Sub(s.cleaned) < time.Hour {
		return nil
	}
	s.cleaned = now
	return errors.Join(
		s.Store.ForgetUsage(ctx, store.UsageMinute, now.Add(-keepMinutes)),
		s.Store.ForgetUsage(ctx, store.UsageQuarter, now.Add(-keepQuarters)),
		s.Store.ForgetHealth(ctx, 1, now.Add(-keepMinutes)),
		s.Store.ForgetHealth(ctx, 60, now.Add(-keepQuarters)),
		s.Store.ForgetAlerts(ctx, now.Add(-keepAlerts), maxPast),
	)
}

// The parts of the history that people see.
const (
	LastHour  = "hour"
	LastDay   = "day"
	LastMonth = "month"
)

// Length is how long a part of the history is.
func Length(last string) time.Duration {
	switch last {
	case LastHour:
		return time.Hour
	case LastMonth:
		return keepQuarters
	}
	return keepMinutes
}

// Usage reads the history of a server, or of one of its containers by its name.
func (s *Service) Usage(ctx context.Context, server int64, container, last string) (store.UsageSeries, time.Duration, []store.UsagePoint, error) {
	span, step := store.UsageMinute, time.Minute
	switch last {
	case LastDay:
		step = 10 * time.Minute
	case LastMonth:
		span, step = store.UsageQuarter, 6*time.Hour
	}
	series, points, err := s.Store.Usage(ctx, server, container, span, step, s.Now().Add(-Length(last)).Truncate(step))
	if errors.Is(err, store.ErrNotFound) {
		// Nobody measured it yet.
		return series, step, nil, nil
	}
	return series, step, points, err
}
