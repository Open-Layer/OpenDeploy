package stacks

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/remote"
	"github.com/Open-Layer/OpenDeploy/internal/store"
)

// Deployment is how a deployment goes, or how it ended.
type Deployment struct {
	// State is one of the states of the store.
	State      string
	StartedAt  time.Time
	FinishedAt time.Time
	// Services is empty for a deployment of before the last start of the
	// panel.
	Services []Progress
	Problem  *Problem
}

// Progress is where a service is.
type Progress struct {
	Service string
	// Step is one of docker.StackSteps.
	Step string
	// Current and Total are the bytes of the download of its image, while it
	// lasts. Total grows until Docker knows every layer.
	Current int64
	Total   int64
}

// Problem is why a deployment failed.
type Problem struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	// Field is what it is about, as "services.web". It can be empty.
	Field string `json:"field,omitempty"`
	// Restored says that the previous container of the service is back.
	Restored bool `json:"restored,omitempty"`
}

// deployment is a deployment that runs, or that ended since the panel
// started. Several requests can follow it.
type deployment struct {
	mu      sync.Mutex
	value   Deployment
	changed chan struct{}
}

func newDeployment(stored store.Stack, stack docker.StackSpec) *deployment {
	d := &deployment{value: from(stored), changed: make(chan struct{})}
	for _, service := range stack.Services {
		d.value.Services = append(d.value.Services, Progress{Service: service.Name, Step: docker.StepWaiting})
	}
	return d
}

// from returns what the database knows about the last deployment of a stack.
func from(stored store.Stack) Deployment {
	out := Deployment{State: stored.State, StartedAt: stored.StartedAt, FinishedAt: stored.FinishedAt}
	if stored.Problem != "" {
		var problem Problem
		if json.Unmarshal([]byte(stored.Problem), &problem) == nil {
			out.Problem = &problem
		}
	}
	return out
}

// look returns how the deployment is now, and a channel that closes when that
// changes.
func (d *deployment) look() (Deployment, <-chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.value
	out.Services = slices.Clone(out.Services)
	return out, d.changed
}

func (d *deployment) change(apply func(value *Deployment)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	apply(&d.value)
	close(d.changed)
	d.changed = make(chan struct{})
}

// step moves some services.
func (d *deployment) step(progress Progress, services ...string) {
	d.change(func(value *Deployment) {
		for _, name := range services {
			progress.Service = name
			at := slices.IndexFunc(value.Services, func(p Progress) bool { return p.Service == name })
			if at < 0 {
				// A service that the text does not have anymore.
				value.Services = append(value.Services, progress)
			} else {
				value.Services[at] = progress
			}
		}
	})
}

// current returns a stack and how its last deployment is. Both are of the same
// moment: finish changes them together, so nobody sees a stack that failed
// with a deployment that still runs.
func (s *Service) current(ctx context.Context, name string) (store.Stack, Deployment, error) {
	s.mu.Lock()
	d := s.last[name]
	s.mu.Unlock()
	if d != nil {
		d.mu.Lock()
		defer d.mu.Unlock()
	}
	stored, err := s.Store.Stack(ctx, s.Server, name)
	if err != nil {
		return store.Stack{}, Deployment{}, err
	}
	if d == nil || !d.value.StartedAt.Equal(stored.StartedAt) {
		// It is of before the last start of the panel, or another one just
		// started.
		return stored, from(stored), nil
	}
	value := d.value
	value.Services = slices.Clone(value.Services)
	return stored, value, nil
}

// followEvery is the least time between two updates for who follows a
// deployment. A download changes many times each second.
const followEvery = 200 * time.Millisecond

// Follow sends how the last deployment of a stack is, now and each time that
// it changes, until it ends.
func (s *Service) Follow(ctx context.Context, name string, send func(Deployment) error) error {
	stored, err := s.Store.Stack(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return s.unmanaged(ctx, name)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	d := s.last[name]
	s.mu.Unlock()
	if d == nil {
		return send(from(stored))
	}
	for {
		value, changed := d.look()
		if err := send(value); err != nil {
			return err
		}
		if value.State != store.StackDeploying {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(followEvery):
		}
	}
}

// run downloads the images of a stack and deploys it.
func (s *Service) run(d *deployment, stack docker.StackSpec, plan docker.StackPlan, pull bool, options docker.ChangeOptions) error {
	// Nobody can put another image in the place of one that will have access
	// to the server, between its download and its container.
	if len(plan.Access) > 0 {
		var images []string
		for _, service := range stack.Services {
			images = append(images, service.Container.Image)
		}
		defer s.Engine.ReserveImages(images)()
	}
	users, order := map[string][]string{}, []string{}
	for _, service := range stack.Services {
		image := service.Container.Image
		if service.PullPolicy == docker.PullNever {
			continue
		}
		// An identifier is not the name of something to download.
		again := (pull || service.PullPolicy == docker.PullAlways) && !strings.HasPrefix(image, "sha256:")
		if !again && !slices.Contains(plan.Missing, image) {
			continue
		}
		if users[image] == nil {
			order = append(order, image)
		}
		users[image] = append(users[image], service.Name)
	}
	// Everything is here before anything changes. Docker already downloads
	// the layers of an image at once.
	for _, image := range order {
		if err := s.pull(d, image, users[image], options); err != nil {
			return &docker.ServiceError{Service: users[image][0], Reason: err}
		}
	}
	return s.Engine.DeployStack(s.ctx, stack, options, func(p docker.StackProgress) {
		d.step(Progress{Step: p.Step}, p.Service)
	})
}

// pull downloads an image that some services use.
func (s *Service) pull(d *deployment, image string, services []string, options docker.ChangeOptions) error {
	d.step(Progress{Step: docker.StepPulling}, services...)
	credentials, err := s.Registries.For(s.ctx, s.Server, image)
	if err != nil {
		return err
	}
	sizes, done := map[string]int64{}, map[string]int64{}
	err = s.Engine.PullImage(s.ctx, image, credentials, options, func(p docker.PullProgress) error {
		switch p.Step {
		case docker.PullDownloading:
			sizes[p.Layer], done[p.Layer] = max(p.Total, p.Current), p.Current
		case docker.PullVerifying, docker.PullExtracting, docker.PullDone:
			done[p.Layer] = sizes[p.Layer]
		}
		progress := Progress{Step: docker.StepPulling}
		for layer, size := range sizes {
			progress.Total += size
			progress.Current += done[layer]
		}
		d.step(progress, services...)
		return nil
	})
	if err != nil {
		d.step(Progress{Step: docker.StepFailed}, services...)
		return err
	}
	d.step(Progress{Step: docker.StepWaiting}, services...)
	return nil
}

// finish stores how a deployment ended.
func (s *Service) finish(d *deployment, name string, err error) {
	state, text := store.StackDeployed, ""
	var problem *Problem
	switch {
	case err == nil:
		s.Log.Info("a stack was deployed", "server", s.Server, "stack", name)
	case s.ctx.Err() != nil:
		state = store.StackInterrupted
		s.Log.Warn("the deployment of a stack did not end, because the panel stops, or somebody changed its server", "server", s.Server, "stack", name)
	default:
		state, problem = store.StackFailed, s.problem(err)
		if lost := remote.ProblemOf(err); lost != "" && lost != remote.NoSocket && !problem.Restored {
			// The panel lost the server in the middle, and nobody knows what
			// it has now. Deploying it again finishes the work.
			state = store.StackInterrupted
		}
		content, _ := json.Marshal(problem)
		text = string(content)
		// Only the code: the detail can have what a container wrote.
		s.Log.Warn("a stack could not be deployed", "server", s.Server, "stack", name, "state", state, "code", problem.Code, "about", problem.Field, "restored", problem.Restored)
	}

	d.change(func(value *Deployment) {
		value.State, value.Problem, value.FinishedAt = state, problem, time.Now().UTC()
		stored, err := s.Store.FinishStack(context.WithoutCancel(s.ctx), s.Server, name, state, text)
		if err != nil {
			s.Log.Error("could not store how a deployment ended", "stack", name, "error", err)
			return
		}
		value.FinishedAt = stored.FinishedAt
	})
}

// problem explains why a deployment failed.
func (s *Service) problem(err error) *Problem {
	out := &Problem{Code: "internal", Detail: "the server could not complete the deployment"}
	var visible *spec.Error
	if errors.As(s.Explain(err), &visible) {
		out.Code, out.Detail = visible.Code, visible.Detail
		if len(visible.Fields) > 0 {
			out.Field = visible.Fields[0].Field
		}
	} else {
		s.Log.Error("a deployment failed for a reason that the panel does not know", "error", err)
	}
	var service *docker.ServiceError
	if errors.As(err, &service) {
		out.Restored = service.Restored
	}
	return out
}
