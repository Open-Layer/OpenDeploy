// Package dockertest has an engine for the tests of the packages that use
// Docker. It answers what a test tells it to, without a real Docker.
package dockertest

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// Fake is an engine that a test controls.
type Fake struct {
	mu sync.Mutex

	// Err, when it is set, is the answer of every call, as
	// docker.ErrUnavailable for an engine that is stopped.
	Err error

	// RestartErr is why the server does not restart.
	RestartErr error

	InfoValue    docker.Info
	SummaryValue docker.Summary
	UsageValue   docker.DiskUsage
	PruneValue   docker.PruneReport

	// Remembered are the events of the past, for a caller that asks for
	// the events since a moment.
	Remembered []docker.Event

	// Pruned records the options of each prune.
	Pruned []docker.PruneOptions

	// Delay makes Info, Summary, DiskUsage and Containers take this long, as
	// a slow engine.
	Delay time.Duration

	// Pulled are the names of the images that containers can use.
	Pulled []string
	// Unsure are the ones of them that anybody could have put there.
	Unsure []string
	// StoredImages, StoredVolumes and StoredNetworks are what the engine
	// has. Creating and deleting changes them.
	StoredImages   []docker.Image
	StoredVolumes  []docker.Volume
	StoredNetworks []docker.Network
	// StoredPods are the ones of an engine whose InfoValue says that it is
	// Podman.
	StoredPods []docker.Pod
	// Sizes are the sizes of the volumes.
	Sizes map[string]int64
	// LogLines, StatsValue and PullProgress are what the streams send.
	LogLines     []docker.LogLine
	StatsValue   docker.ContainerStats
	PullProgress []docker.PullProgress
	// Newest are the digests of the images that the registries have, by their
	// name with a tag. NewestErr makes a question about one fail.
	Newest    map[string][]string
	NewestErr map[string]error

	// ChangeErr, when it is set, is the answer of every change that the
	// engine would accept.
	ChangeErr error
	// Changes are the changes that somebody asked for, in order.
	Changes []Call
	// StackGate, when it is set, stops each deployment of a stack until the
	// test closes it.
	StackGate chan struct{}
	// BuildGate stops each build in the same way, and BuildErr makes it fail.
	BuildGate chan struct{}
	BuildErr  error
	// Built has the code that each build received.
	Built [][]byte
	// ProxyWanted is how somebody asked the proxy to be, or nil without one.
	// ProxyErr makes the next ones fail, and ProxyFiles is what its volume has.
	ProxyWanted *docker.ProxySpec
	// ReservedPorts are the ones of the last ReservePorts.
	ReservedPorts []uint16
	ProxyErr      error
	ProxyFiles    map[string][]byte
	// OpenSandboxes are the ones that run, and SandboxRun says what a program does
	// in one.
	OpenSandboxes []docker.Sandbox
	SandboxRun    func(ctx context.Context, name string, options docker.SandboxRun) (docker.SandboxResult, error)
	// Copiers are the containers of the copies that somebody opened. CopierRun
	// says what one of their programs writes, and how it ends. CopierOwner is
	// the owner of the files that they archive.
	Copiers   []*Copier
	CopierRun func(ctx context.Context, c *Copier, command []string) (lines []string, code int, problems string)
	// CopierStream is CopierRun for a program that reads or writes data.
	CopierStream func(ctx context.Context, c *Copier, command []string, input io.Reader, output io.Writer) (code int, problems string, err error)
	CopierOwner  int
	// Terminals are the terminals that somebody opened.
	Terminals []*Terminal
	// Panel is the container of the panel, or nil outside of one. HostErr is what
	// the engine says when it cannot work on its server, and Upgrades are the ones
	// that started.
	Panel    *docker.PanelContainer
	HostErr  error
	Upgrades []docker.UpgradeJob

	stored    []*docker.Container
	sequence  int
	calls     map[string]int
	followers []chan docker.Event
}

var _ docker.Engine = (*Fake)(nil)

func (f *Fake) failure() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Err
}

// call counts a call, takes the time of a slow engine, and returns the error
// of the engine, if it has one.
func (f *Fake) call(ctx context.Context, name string) error {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[name]++
	delay, err := f.Delay, f.Err
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

// Calls says how many times a method of the engine was called, by its name,
// as "DiskUsage".
func (f *Fake) Calls(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[name]
}

// Fail makes every later call fail with an error, or work again with nil.
func (f *Fake) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Err = err
}

// Ping says whether the engine answers.
func (f *Fake) Ping(context.Context) error { return f.failure() }

// Set changes what the engine answers, while other goroutines use it.
func (f *Fake) Set(change func(f *Fake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// Info returns InfoValue.
func (f *Fake) Info(ctx context.Context) (docker.Info, error) {
	if err := f.call(ctx, "Info"); err != nil {
		return docker.Info{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.InfoValue, nil
}

// Summary returns SummaryValue.
func (f *Fake) Summary(ctx context.Context) (docker.Summary, error) {
	if err := f.call(ctx, "Summary"); err != nil {
		return docker.Summary{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.SummaryValue, nil
}

// DiskUsage returns UsageValue.
func (f *Fake) DiskUsage(ctx context.Context) (docker.DiskUsage, error) {
	if err := f.call(ctx, "DiskUsage"); err != nil {
		return docker.DiskUsage{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.UsageValue, nil
}

// Events follows the events that the test sends with Emit. With a moment,
// it sends first the remembered events after it.
func (f *Fake) Events(ctx context.Context, since time.Time) (<-chan docker.Event, <-chan error) {
	out := make(chan docker.Event)
	failed := make(chan error, 1)
	if err := f.failure(); err != nil {
		failed <- err
		close(out)
		return out, failed
	}
	source := make(chan docker.Event, 16)
	f.mu.Lock()
	var past []docker.Event
	if !since.IsZero() {
		for _, event := range f.Remembered {
			if event.Time.After(since) {
				past = append(past, event)
			}
		}
	}
	f.followers = append(f.followers, source)
	f.mu.Unlock()
	go func() {
		defer close(out)
		for _, event := range past {
			select {
			case out <- event:
			case <-ctx.Done():
				return
			}
		}
		for {
			select {
			case <-ctx.Done():
				return
			case event := <-source:
				select {
				case out <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, failed
}

// Emit sends an event to everybody that follows the engine.
func (f *Fake) Emit(event docker.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, follower := range f.followers {
		follower <- event
	}
}

// Followers says how many callers follow the events.
func (f *Fake) Followers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.followers)
}

// Prune records its options and returns PruneValue.
func (f *Fake) Prune(_ context.Context, options docker.PruneOptions) (docker.PruneReport, error) {
	if err := f.failure(); err != nil {
		return docker.PruneReport{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Pruned = append(f.Pruned, options)
	return f.PruneValue, nil
}

// Close does nothing.
func (f *Fake) Close() error { return nil }
