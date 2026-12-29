package dockertest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// Call is a change that somebody asked the fake for.
type Call struct {
	// Method is the name of the method, as "RemoveContainer".
	Method string
	// Target is the container or the image.
	Target string
	// Detail is the rest: the options, the action or the specification.
	Detail any
}

// record notes a change. The caller holds the lock.
func (f *Fake) record(method, target string, detail any) {
	f.Changes = append(f.Changes, Call{Method: method, Target: target, Detail: detail})
}

// LastChange returns the last change that somebody asked for.
func (f *Fake) LastChange() Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.Changes) == 0 {
		return Call{}
	}
	return f.Changes[len(f.Changes)-1]
}

// Add puts a container in the engine. It gets an identifier if it has none.
func (f *Fake) Add(c docker.Container) docker.Container {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.add(c)
}

func (f *Fake) add(c docker.Container) docker.Container {
	f.sequence++
	if c.ID == "" {
		c.ID = fmt.Sprintf("%064x", 0xabc000+f.sequence)
	}
	c.Spec.Name = c.Name
	if c.State == "" {
		c.State = docker.StateRunning
	}
	f.stored = append(f.stored, &c)
	return c
}

// find returns a container by its identifier or its name.
func (f *Fake) find(id string) (*docker.Container, error) {
	for _, c := range f.stored {
		if c.ID == id || c.Name == id {
			return c, nil
		}
	}
	return nil, fmt.Errorf("%w: No such container: %s", docker.ErrNotFound, id)
}

func (f *Fake) ours(id string) (*docker.Container, error) {
	c, err := f.find(id)
	if err == nil && c.Self {
		return nil, docker.ErrSelf
	}
	return c, err
}

// Containers lists the containers that the test added.
func (f *Fake) Containers(ctx context.Context) ([]docker.ContainerSummary, error) {
	if err := f.call(ctx, "Containers"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.ContainerSummary
	for _, c := range f.stored {
		out = append(out, docker.ContainerSummary{
			ID: c.ID, Name: c.Name, Image: c.Spec.Image, ImageID: c.ImageID, State: c.State, Health: c.Health, ExitCode: c.ExitCode,
			Created: c.Created, Ports: c.Ports, Networks: c.Spec.Networks, Project: c.Project, Service: c.Service, Self: c.Self,
		})
	}
	return out, nil
}

// Ports lists the ports of the containers that the test added.
func (f *Fake) Ports(ctx context.Context) ([]docker.PortUse, error) {
	if err := f.call(ctx, "Ports"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.PortUse
	for _, c := range f.stored {
		running := c.State == docker.StateRunning || c.State == docker.StatePaused
		ports := c.Ports
		if !running {
			ports = c.Spec.Ports
		}
		for _, port := range ports {
			if port.HostPort != 0 {
				out = append(out, docker.PortUse{
					Port: port.HostPort, Protocol: port.Protocol, Address: port.HostIP, ContainerPort: port.ContainerPort,
					ContainerID: c.ID, Container: c.Name, Project: c.Project, Service: c.Service, Self: c.Self, InUse: running,
				})
			}
		}
	}
	docker.SortPorts(out)
	return out, nil
}

// Container returns a container that the test added.
func (f *Fake) Container(_ context.Context, id string) (docker.Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return docker.Container{}, f.Err
	}
	c, err := f.find(id)
	if err != nil {
		return docker.Container{}, err
	}
	return *c, nil
}

// InspectContainer returns a small part of what Docker writes.
func (f *Fake) InspectContainer(ctx context.Context, id string) (json.RawMessage, error) {
	c, err := f.Container(ctx, id)
	if err != nil {
		return nil, err
	}
	var env []string
	for _, v := range c.Spec.Env {
		env = append(env, v.Name+"="+v.Value)
	}
	return json.Marshal(map[string]any{
		"Id": c.ID, "Name": "/" + c.Name,
		"Config":     map[string]any{"Image": c.Spec.Image, "Env": env},
		"HostConfig": map[string]any{"Memory": c.Spec.MemoryBytes},
	})
}

// hostAccess is a simple version of the rule of the real client: the options
// that are enough to test who can use them.
func hostAccess(spec docker.ContainerSpec) []string {
	var reasons []string
	if spec.Privileged {
		reasons = append(reasons, docker.HostPrivileged)
	}
	if slices.ContainsFunc(spec.Mounts, func(m docker.MountSpec) bool { return m.Type == docker.MountBind }) {
		reasons = append(reasons, docker.HostPaths)
	}
	if slices.Contains(spec.Networks, "host") {
		reasons = append(reasons, docker.HostNetwork)
	}
	return reasons
}

// deletable fails if one of these containers has access to the server and that
// is not allowed.
func deletable(allowed bool, containers ...*docker.Container) error {
	for _, c := range containers {
		if len(c.HostAccess) == 0 || allowed {
			continue
		}
		err := error(&docker.HostAccessError{Reasons: c.HostAccess})
		if c.Service != "" {
			err = &docker.ServiceError{Service: c.Service, Reason: err}
		}
		return err
	}
	return nil
}

func (f *Fake) check(spec docker.ContainerSpec, options docker.ChangeOptions, except string) error {
	if reasons := hostAccess(spec); len(reasons) > 0 && !options.AllowHostAccess {
		return &docker.HostAccessError{Reasons: reasons}
	}
	if !slices.Contains(f.Pulled, spec.Image) {
		return fmt.Errorf("%w: %s", docker.ErrImageMissing, spec.Image)
	}
	for _, c := range f.stored {
		if c.Name == spec.Name && c.ID != except {
			return fmt.Errorf("%w: Conflict. The container name %q is already in use", docker.ErrNameTaken, "/"+spec.Name)
		}
	}
	return f.ChangeErr
}

// CreateContainer adds a container.
func (f *Fake) CreateContainer(_ context.Context, spec docker.ContainerSpec, options docker.ChangeOptions) (docker.ContainerChange, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return docker.ContainerChange{}, f.Err
	}
	f.record("CreateContainer", spec.Name, spec)
	if err := f.check(spec, options, ""); err != nil {
		return docker.ContainerChange{}, err
	}
	c := f.add(docker.Container{Name: spec.Name, Spec: spec, HostAccess: hostAccess(spec), Created: time.Now().UTC(), StartedAt: time.Now().UTC()})
	return docker.ContainerChange{ID: c.ID, Recreated: true}, nil
}

// ReplaceContainer changes the specification of a container.
func (f *Fake) ReplaceContainer(_ context.Context, id string, spec docker.ContainerSpec, options docker.ChangeOptions) (docker.ContainerChange, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.ours(id)
	if err != nil {
		return docker.ContainerChange{}, err
	}
	f.record("ReplaceContainer", id, spec)
	if len(c.HostAccess) > 0 && !options.AllowHostAccess {
		return docker.ContainerChange{}, &docker.HostAccessError{Reasons: c.HostAccess}
	}
	if err := f.check(spec, options, c.ID); err != nil {
		return docker.ContainerChange{}, err
	}
	c.Name, c.Spec, c.HostAccess = spec.Name, spec, hostAccess(spec)
	return docker.ContainerChange{ID: c.ID, Recreated: true}, nil
}

// RemoveContainer takes a container away.
func (f *Fake) RemoveContainer(_ context.Context, id string, options docker.RemoveOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.ours(id)
	if err != nil {
		return err
	}
	if err := deletable(options.AllowHostAccess, c); err != nil {
		return err
	}
	f.record("RemoveContainer", id, options)
	if c.State == docker.StateRunning && !options.Force {
		return fmt.Errorf("%w: cannot remove container %q: container is running", docker.ErrConflict, "/"+c.Name)
	}
	f.stored = slices.DeleteFunc(f.stored, func(other *docker.Container) bool { return other == c })
	return nil
}

// ControlContainer changes the state of a container.
func (f *Fake) ControlContainer(_ context.Context, id string, action docker.Action, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.ours(id)
	if err != nil {
		return err
	}
	if c.AutoRemove && (action == docker.ActionStop || action == docker.ActionKill) {
		if err := deletable(options.AllowHostAccess, c); err != nil {
			return err
		}
	}
	f.record("ControlContainer", id, action)
	if f.ChangeErr != nil {
		return f.ChangeErr
	}
	switch action {
	case docker.ActionStop, docker.ActionKill:
		c.State = docker.StateExited
	case docker.ActionPause:
		c.State = docker.StatePaused
	default:
		c.State = docker.StateRunning
	}
	return nil
}

// ContainerLogs sends LogLines, and then waits while the container runs.
func (f *Fake) ContainerLogs(ctx context.Context, id string, options docker.LogOptions, send func([]docker.LogLine) error) error {
	c, err := f.Container(ctx, id)
	if err != nil {
		return err
	}
	f.mu.Lock()
	lines := slices.Clone(f.LogLines)
	f.mu.Unlock()
	if options.Since.IsZero() {
		lines = lines[max(len(lines)-options.Tail, 0):]
	} else {
		lines = slices.DeleteFunc(lines, func(line docker.LogLine) bool { return !line.Time.After(options.Since) })
	}
	if len(lines) > 0 {
		if err := send(lines); err != nil {
			return err
		}
	}
	if c.State != docker.StateRunning {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

// ContainerStats sends StatsValue again and again.
func (f *Fake) ContainerStats(ctx context.Context, id string, send func(docker.ContainerStats) error) error {
	c, err := f.Container(ctx, id)
	if err != nil {
		return err
	}
	if c.State != docker.StateRunning {
		return docker.ErrNotRunning
	}
	for {
		f.mu.Lock()
		stats := f.StatsValue
		f.mu.Unlock()
		if err := send(stats); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// ContainersUsage sends StatsValue for each container that runs, again and
// again.
func (f *Fake) ContainersUsage(ctx context.Context, send func(docker.ContainersUsage) error) error {
	if err := f.call(ctx, "ContainersUsage"); err != nil {
		return err
	}
	for {
		f.mu.Lock()
		usage := docker.ContainersUsage{MemoryTotal: f.InfoValue.MemoryBytes, Containers: []docker.ContainerLoad{}}
		for _, c := range f.stored {
			if c.State == docker.StateRunning || c.State == docker.StatePaused {
				usage.Containers = append(usage.Containers, docker.ContainerLoad{ID: c.ID, CPUPercent: f.StatsValue.CPUPercent, MemoryBytes: f.StatsValue.MemoryBytes})
			}
		}
		err := f.Err
		f.mu.Unlock()
		if err != nil {
			return err
		}
		if err := send(usage); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// MeasureContainers says that each container that runs used StatsValue.
func (f *Fake) MeasureContainers(ctx context.Context, since *docker.Measure) (*docker.Measure, error) {
	if err := f.call(ctx, "MeasureContainers"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := &docker.Measure{Containers: []docker.ContainerMeasure{}}
	for _, c := range f.stored {
		if c.State != docker.StateRunning && c.State != docker.StatePaused {
			continue
		}
		one := docker.ContainerMeasure{ID: c.ID, Name: c.Name, MemoryBytes: f.StatsValue.MemoryBytes}
		if since != nil {
			one.CPUPercent = &f.StatsValue.CPUPercent
		}
		out.Containers = append(out.Containers, one)
	}
	return out, nil
}

// OpenTerminal opens a terminal that answers what somebody writes in it, and
// that ends when it receives "exit" and a return.
func (f *Fake) OpenTerminal(ctx context.Context, id string, options docker.TerminalOptions) (docker.Terminal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.ours(id)
	if err != nil {
		return nil, err
	}
	f.record("OpenTerminal", id, options)
	if c.State != docker.StateRunning {
		return nil, docker.ErrNotRunning
	}
	if len(c.HostAccess) > 0 && !options.AllowHostAccess {
		return nil, &docker.HostAccessError{Reasons: c.HostAccess}
	}
	return f.openTerminal(options.Cols, options.Rows), nil
}

func (f *Fake) openTerminal(cols, rows uint) *Terminal {
	reader, writer := io.Pipe()
	t := &Terminal{reader: reader, writer: writer, Cols: cols, Rows: rows}
	f.Terminals = append(f.Terminals, t)
	return t
}

// Terminal is the terminal of a fake container.
type Terminal struct {
	reader *io.PipeReader
	writer *io.PipeWriter

	mu         sync.Mutex
	typed      strings.Builder
	Cols, Rows uint
	Closed     bool
}

func (t *Terminal) Read(p []byte) (int, error) { return t.reader.Read(p) }

func (t *Terminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.typed.Write(p)
	ended := strings.HasSuffix(t.typed.String(), "exit\r")
	t.mu.Unlock()
	if _, err := t.writer.Write(p); err != nil {
		return 0, err
	}
	if ended {
		_ = t.writer.Close()
	}
	return len(p), nil
}

// Resize remembers the size.
func (t *Terminal) Resize(_ context.Context, cols, rows uint) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Cols, t.Rows = cols, rows
	return nil
}

// ExitCode says that the command ended with the code 7.
func (t *Terminal) ExitCode(context.Context) (int, error) { return 7, nil }

// Close ends the terminal.
func (t *Terminal) Close() error {
	t.mu.Lock()
	t.Closed = true
	t.mu.Unlock()
	_ = t.reader.Close()
	return t.writer.Close()
}

// State returns the size of the terminal and whether it was closed.
func (t *Terminal) State() (cols, rows uint, closed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Cols, t.Rows, t.Closed
}

// PullImage sends PullSteps and then has the image.
func (f *Fake) PullImage(ctx context.Context, reference string, credentials *docker.Credentials, options docker.ChangeOptions, send func(docker.PullProgress) error) error {
	f.mu.Lock()
	err, steps := f.Err, slices.Clone(f.PullProgress)
	if err == nil {
		err = f.ChangeErr
	}
	f.record("PullImage", reference, credentials)
	f.mu.Unlock()
	if err != nil {
		return err
	}
	for _, step := range steps {
		if err := send(step); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Pulled = append(f.Pulled, reference)
	return ctx.Err()
}
