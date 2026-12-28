// Package stacks keeps the stacks of the panel and deploys them. A stack is
// the text of a Compose file and its variables: this package reads it, stores
// it, downloads its images and gives it to the engine.
//
// A deployment runs in the background, because it can take longer than any
// request. There is one at a time for each stack.
//
// See docs/adr/0009-docker-compose.md.
package stacks

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/compose"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/registries"
	"github.com/Open-Layer/OpenDeploy/internal/store"
)

// Options is what the service needs.
type Options struct {
	Store *store.Store
	// Server is the server of the stacks, and Engine its Docker.
	Server     int64
	Engine     docker.Engine
	Registries *registries.Service
	// Key is a secret of the panel, for the labels that say which
	// configuration a container has.
	Key []byte
	Log *slog.Logger
	// Explain turns an error of the engine into the one that a person sees.
	Explain func(err error) error
}

// Service keeps and deploys the stacks of one server.
type Service struct {
	Options
	// ctx ends when the panel stops, and with it the deployments.
	ctx context.Context

	mu     sync.Mutex
	closed bool
	// busy has the stacks that something is changing.
	busy map[string]bool
	// last has the last deployment of each stack since the panel started.
	last map[string]*deployment
	jobs sync.WaitGroup
	// abouts has what the text of each stack says about it.
	abouts compose.Memo[*compose.Installed]
}

// New creates the service. The deployments end when ctx does: call Wait then.
func New(ctx context.Context, options Options) (*Service, error) {
	count, err := options.Store.InterruptStacks(ctx, options.Server)
	if err != nil {
		return nil, err
	}
	if count > 0 {
		options.Log.Warn("the panel stopped while it deployed some stacks: deploy them again", "server", options.Server, "stacks", count)
	}
	return &Service{Options: options, ctx: ctx, busy: map[string]bool{}, last: map[string]*deployment{}}, nil
}

// Wait waits until the deployments end, after the context of the service did.
// Each one leaves what it was changing as it was before.
func (s *Service) Wait(limit time.Duration) {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.jobs.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
		s.Log.Warn("the panel stops before a deployment ends")
	}
}

// Summary is a stack in a list.
type Summary struct {
	Name string
	// Managed says that the panel has its file. The others are projects that
	// Docker Compose created outside of the panel.
	Managed bool
	// Self says that the panel itself is in it.
	Self bool
	// Containers, Running and Unhealthy count its containers.
	Containers int
	Running    int
	Unhealthy  int
	// State is the one of its last deployment. It is empty for a stack that
	// the panel does not have, as the moments are zero.
	State      string
	DeployedAt time.Time
	UpdatedAt  time.Time
}

// Detail describes a stack.
type Detail struct {
	Summary
	Containers []docker.ContainerSummary
	Networks   []string
	Volumes    []string
	// Deployment is the last one, or nil for a stack that the panel does not
	// have.
	Deployment *Deployment
	// About is what its file says about itself, or nil when it says nothing,
	// as for a stack that does not come from the catalog.
	About *compose.Installed
}

// Source is what a person writes for a stack.
type Source struct {
	Name      string
	File      string
	Variables string
}

// Check is what deploying a text would do.
type Check struct {
	Services []CheckedService
	// Removed are the services that the stack has now, and the text does not.
	Removed []string
	// Missing are the images that have to be downloaded.
	Missing []string
	// Unset are the variables that the file uses and nobody gives.
	Unset []string
	// Disabled are the services of a profile that is not active.
	Disabled []string
	// Access is what gives the stack access to the server.
	Access []docker.StackAccess
}

// CheckedService is a service of a text.
type CheckedService struct {
	Name     string
	Image    string
	Replicas int
}

func notFound() error {
	return spec.NotFound("stack.not_found", "there is no such stack")
}

func busy() error {
	return spec.Conflict("stack.busy", "another change of this stack is running")
}

// reserve makes sure that only one thing changes a stack at a time.
func (s *Service) reserve(name string) (release func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return nil, spec.NewError(http.StatusServiceUnavailable, "panel.stopping", "the panel is stopping")
	}
	if s.busy[name] {
		return nil, busy()
	}
	s.busy[name] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.busy, name)
	}, nil
}

// Busy says whether something is changing a stack.
func (s *Service) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.busy) > 0
}

// Manages says whether the panel has a stack.
func (s *Service) Manages(ctx context.Context, name string) (bool, error) {
	if name == "" {
		return false, nil
	}
	_, err := s.Store.Stack(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// summarize adds what the engine says about a stack to its summary.
func summarize(summary *Summary, containers []docker.ContainerSummary) {
	for _, c := range containers {
		summary.Containers++
		summary.Self = summary.Self || c.Self
		if c.State != docker.StateRunning {
			// Docker calls unhealthy also a container that someone stopped.
			continue
		}
		summary.Running++
		if c.Health == "unhealthy" {
			summary.Unhealthy++
		}
	}
}

func summaryOf(stored store.Stack) Summary {
	return Summary{Name: stored.Name, Managed: true, State: stored.State, DeployedAt: stored.DeployedAt, UpdatedAt: stored.UpdatedAt}
}

// List returns the stacks of the panel and the projects of Docker Compose that
// it does not have, by name.
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	stored, err := s.Store.Stacks(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	containers, err := s.Engine.Containers(ctx)
	if err != nil {
		return nil, s.Explain(err)
	}
	projects := map[string][]docker.ContainerSummary{}
	for _, c := range containers {
		if c.Project != "" {
			projects[c.Project] = append(projects[c.Project], c)
		}
	}
	out := make([]Summary, 0, len(stored)+len(projects))
	for _, stack := range stored {
		summary := summaryOf(stack)
		summarize(&summary, projects[stack.Name])
		delete(projects, stack.Name)
		out = append(out, summary)
	}
	for name, containers := range projects {
		summary := Summary{Name: name}
		summarize(&summary, containers)
		out = append(out, summary)
	}
	slices.SortFunc(out, func(a, b Summary) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// project returns the containers of a project.
func (s *Service) project(ctx context.Context, name string) ([]docker.ContainerSummary, error) {
	containers, err := s.Engine.Containers(ctx)
	if err != nil {
		return nil, s.Explain(err)
	}
	// The list can be shared.
	var out []docker.ContainerSummary
	for _, c := range containers {
		if c.Project == name {
			out = append(out, c)
		}
	}
	return out, nil
}

// Get describes a stack.
func (s *Service) Get(ctx context.Context, name string) (Detail, error) {
	stored, deployment, err := s.current(ctx, name)
	managed := !errors.Is(err, store.ErrNotFound)
	if managed && err != nil {
		return Detail{}, err
	}
	containers, err := s.project(ctx, name)
	if err != nil {
		return Detail{}, err
	}
	if !managed && len(containers) == 0 {
		return Detail{}, notFound()
	}
	out := Detail{Summary: Summary{Name: name}, Containers: containers}
	if managed {
		out.Summary = summaryOf(stored)
		out.State, out.Deployment = deployment.State, &deployment
		if out.About, err = s.about(ctx, name); err != nil {
			return Detail{}, err
		}
	}
	summarize(&out.Summary, containers)

	networks, err := s.Engine.Networks(ctx)
	if err != nil {
		return Detail{}, s.Explain(err)
	}
	for _, n := range networks {
		if n.Project == name {
			out.Networks = append(out.Networks, n.Name)
		}
	}
	volumes, err := s.Engine.Volumes(ctx)
	if err != nil {
		return Detail{}, s.Explain(err)
	}
	for _, v := range volumes {
		if v.Project == name {
			out.Volumes = append(out.Volumes, v.Name)
		}
	}
	return out, nil
}

// about reads what the file of a stack says about itself. The one that is
// deployed says it: another one that failed is not what runs.
func (s *Service) about(ctx context.Context, name string) (*compose.Installed, error) {
	texts, err := s.Store.StackTexts(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, err
	}
	text := texts.Last
	if texts.Deployed != nil {
		text = *texts.Deployed
	}
	return s.abouts.Get(name, text.File+"\x00"+text.Variables, func() *compose.Installed {
		if about, found := compose.About(compose.Source{Name: name, File: text.File, Variables: text.Variables}); found {
			return &about
		}
		return nil
	}), nil
}

// Texts returns what people wrote for a stack.
func (s *Service) Texts(ctx context.Context, name string) (store.StackTexts, error) {
	texts, err := s.Store.StackTexts(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return store.StackTexts{}, s.unmanaged(ctx, name)
	}
	return texts, err
}

// Require fails if the panel does not have a stack.
func (s *Service) Require(ctx context.Context, name string) error {
	exists, err := s.Manages(ctx, name)
	if err != nil || exists {
		return err
	}
	return s.unmanaged(ctx, name)
}

// unmanaged says why the panel cannot do something with a stack that it does
// not have.
func (s *Service) unmanaged(ctx context.Context, name string) error {
	containers, err := s.project(ctx, name)
	if err != nil {
		return err
	}
	if len(containers) == 0 {
		return notFound()
	}
	return spec.Conflict("stack.not_managed", "the panel does not have the file of this stack: import it first")
}

// Unusable turns what the reader of Compose files says about a file into the
// error that a person sees. Another error stays as it is.
func Unusable(err error) error {
	var invalid *compose.Error
	if !errors.As(err, &invalid) {
		return err
	}
	out := &spec.Error{Status: http.StatusUnprocessableEntity, Code: "stack.invalid_file", Detail: invalid.Detail}
	if invalid.InVariables {
		out.Code = "stack.invalid_variables"
	}
	if out.Detail == "" {
		out.Detail = "the panel cannot use this file"
	}
	for _, problem := range invalid.Problems {
		out.Fields = append(out.Fields, spec.FieldError{Field: problem.Field, Code: problem.Code, Detail: problem.Detail})
	}
	return out
}

// read turns a text into what the engine needs.
func (s *Service) read(ctx context.Context, source Source) (compose.Stack, error) {
	stack, err := compose.Load(ctx, compose.Source{Name: source.Name, File: source.File, Variables: source.Variables})
	if err != nil {
		return compose.Stack{}, Unusable(err)
	}
	stack.Spec.Key = s.Key
	return stack, nil
}

// Check says what deploying a text would do, and changes nothing.
func (s *Service) Check(ctx context.Context, source Source, options docker.ChangeOptions) (Check, error) {
	stack, err := s.read(ctx, source)
	if err != nil {
		return Check{}, err
	}
	plan, err := s.Engine.CheckStack(ctx, stack.Spec, options)
	if err != nil {
		return Check{}, s.Explain(err)
	}
	out := Check{Removed: plan.Removed, Missing: plan.Missing, Access: plan.Access, Unset: stack.Unset, Disabled: stack.Disabled}
	for _, service := range stack.Spec.Services {
		out.Services = append(out.Services, CheckedService{Name: service.Name, Image: service.Container.Image, Replicas: service.Replicas})
	}
	return out, nil
}

// Request is what to deploy.
type Request struct {
	Source
	// New says that the panel must not have the stack yet.
	New bool
	// Import accepts that a new stack takes the containers that a project of
	// Docker Compose with its name has.
	Import bool
	// Pull downloads also the images that the engine already has.
	Pull bool
}

// Deploy stores the text of a stack and starts to deploy it. It returns when
// the deployment starts: Follow says how it goes. A text that cannot be
// deployed is not stored.
func (s *Service) Deploy(ctx context.Context, request Request, options docker.ChangeOptions) error {
	release, err := s.reserve(request.Name)
	if err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()

	exists, err := s.Manages(ctx, request.Name)
	switch {
	case err != nil:
		return err
	case request.New && exists:
		return spec.Conflict("stack.name_taken", "the panel has another stack with this name")
	case !request.New && !exists:
		return s.unmanaged(ctx, request.Name)
	}
	if request.New && !request.Import {
		outside, err := s.project(ctx, request.Name)
		if err != nil {
			return err
		}
		if len(outside) > 0 {
			return spec.Conflict("stack.exists_outside", "a project of Docker Compose has this name, and the stack would take its containers")
		}
	}
	stack, err := s.read(ctx, request.Source)
	if err != nil {
		return err
	}
	plan, err := s.Engine.CheckStack(ctx, stack.Spec, options)
	if err != nil {
		return s.Explain(err)
	}

	var stored store.Stack
	if request.New {
		stored, err = s.Store.CreateStack(ctx, s.Server, request.Name, request.File, request.Variables)
	} else {
		stored, err = s.Store.UpdateStack(ctx, s.Server, request.Name, request.File, request.Variables)
	}
	switch {
	case errors.Is(err, store.ErrStackName):
		return spec.Conflict("stack.name_taken", "the panel has another stack with this name")
	case errors.Is(err, store.ErrNotFound):
		return notFound()
	case err != nil:
		return err
	}

	d := newDeployment(stored, stack.Spec)
	s.mu.Lock()
	s.last[request.Name] = d
	s.mu.Unlock()
	started = true
	s.jobs.Go(func() {
		defer release()
		s.finish(d, request.Name, s.run(d, stack.Spec, plan, request.Pull, options))
	})
	return nil
}

// Control starts, stops or restarts the containers of a stack, also of one
// that the panel does not have.
func (s *Service) Control(ctx context.Context, name string, action docker.Action, options docker.ChangeOptions) error {
	release, err := s.reserve(name)
	if err != nil {
		return err
	}
	defer release()
	return s.Explain(s.Engine.ControlStack(ctx, name, action, options))
}

// Remove deletes a stack: its containers, its networks and its text, and its
// volumes if volumes says so.
func (s *Service) Remove(ctx context.Context, name string, volumes bool, options docker.ChangeOptions) error {
	release, err := s.reserve(name)
	if err != nil {
		return err
	}
	defer release()
	if err := s.Require(ctx, name); err != nil {
		return err
	}
	if err := s.Engine.RemoveStack(ctx, name, volumes, options); err != nil {
		return s.Explain(err)
	}
	// It is gone: the panel must not keep it because somebody closed the page.
	if err := s.Store.DeleteStack(context.WithoutCancel(ctx), s.Server, name); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	s.mu.Lock()
	delete(s.last, name)
	s.mu.Unlock()
	s.abouts.Forget(name)
	return nil
}
