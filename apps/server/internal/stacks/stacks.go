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
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/compose"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
)

// Options is what the service needs.
type Options struct {
	Store *store.Store
	// Server is the server of the stacks, and Engine its Docker.
	Server     int64
	Engine     docker.Engine
	Registries *registries.Service
	// Repositories finds the code of the stacks that have a repository.
	Repositories *repositories.Service
	// Builds is a folder for the code, while the panel builds it.
	Builds string
	// Uploads has the code of the stacks that have no repository.
	Uploads *uploads.Folder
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
	// busy has the stacks that something is changing. freed closes, and is
	// another one, when that ends for any of them.
	busy  map[string]bool
	freed chan struct{}
	// noticing has the stacks with notices of pushes to deal with, and pushed
	// the commit of the last one of each.
	noticing map[string]bool
	pushed   map[string]string
	// waits is noticeWaits, except in the tests.
	waits []time.Duration
	// last has the last deployment of each stack since the panel started.
	last map[string]*deployment
	jobs sync.WaitGroup
	// abouts has what the text of each stack says about it.
	abouts compose.Memo[*compose.Installed]

	// building is full while an image is built. Whoever fills it can use
	// cleaned, which says that nothing of the builds of before is left.
	building chan struct{}
	cleaned  bool
	// hooks makes the changes of the webhooks one at a time.
	hooks sync.Mutex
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
	return &Service{
		Options: options, ctx: ctx, busy: map[string]bool{}, freed: make(chan struct{}), noticing: map[string]bool{}, pushed: map[string]string{}, waits: noticeWaits,
		last: map[string]*deployment{}, building: make(chan struct{}, 1),
	}, nil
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
	// Repository is where its code is, or nil.
	Repository *store.StackRepository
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
	// Release is what works now, or nil for a stack without a repository, or
	// when nothing worked yet.
	Release *store.Release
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
	// Ports are the ones of the server that the text publishes, and that a
	// container of outside of the stack uses now.
	Ports []TakenPort
	// Commit is the one that it would deploy. Its hash is empty for a stack
	// without a repository.
	Commit git.Commit
}

// TakenPort is a port that a service asks for and that somebody else uses.
type TakenPort struct {
	Service   string
	Port      uint16
	Protocol  string
	Container string
}

// CheckedService is a service of a text.
type CheckedService struct {
	Name string
	// Image is empty for the ones that the panel builds.
	Image    string
	Built    bool
	Replicas int
	// Ports are the TCP ones of its containers that the text names.
	Ports []uint16
}

func notFound() error {
	return spec.NotFound("stack.not_found", "there is no such stack")
}

const codeBusy = "stack.busy"

func busy() error {
	return spec.Conflict(codeBusy, "another change of this stack is running")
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
	return s.freeing(name), nil
}

// freeing returns what ends the change of a stack.
func (s *Service) freeing(name string) func() {
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.busy, name)
		close(s.freed)
		s.freed = make(chan struct{})
	})
}

// await is reserve for who can wait until nothing else changes the stack.
func (s *Service) await(ctx context.Context, name string) (release func(), err error) {
	for {
		// The channel is of before asking, so nothing ends unseen.
		s.mu.Lock()
		freed := s.freed
		s.mu.Unlock()
		release, err := s.reserve(name)
		var visible *spec.Error
		if err == nil || !errors.As(err, &visible) || visible.Code != codeBusy {
			return release, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-freed:
		}
	}
}

// Busy says whether something is changing a stack, or is about to.
func (s *Service) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.busy) > 0 || len(s.noticing) > 0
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
	code, err := s.Store.StackRepositories(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(stored)+len(projects))
	for _, stack := range stored {
		summary := summaryOf(stack)
		if repository, found := code[stack.ID]; found {
			summary.Repository = &repository
		}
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
		if _, out.Repository, err = s.repositoryOf(ctx, name); err != nil {
			return Detail{}, err
		}
		if out.Repository != nil {
			releases, err := s.Store.Releases(ctx, stored.ID)
			if err != nil {
				return Detail{}, err
			}
			if now, found := deployedRelease(releases); found {
				out.Release = &now
			}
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

// Check says what deploying a request would do, and changes nothing.
func (s *Service) Check(ctx context.Context, request Request, options docker.ChangeOptions) (Check, error) {
	if request.Latest {
		texts, err := s.Texts(ctx, request.Name)
		if err != nil {
			return Check{}, err
		}
		request.File, request.Variables = texts.Last.File, texts.Last.Variables
	}
	w, err := s.resolve(ctx, request)
	if err != nil {
		return Check{}, err
	}
	plan, err := s.Engine.CheckStack(ctx, w.stack.Spec, options)
	if err != nil {
		return Check{}, s.Explain(err)
	}
	out := Check{Removed: plan.Removed, Access: plan.Access, Unset: w.stack.Unset, Disabled: w.stack.Disabled}
	out.Commit = git.Commit{Hash: w.release.Hash, Message: w.release.Message, Author: w.release.Author, At: w.release.CommitAt}
	for _, service := range w.stack.Spec.Services {
		checked := CheckedService{Name: service.Name, Image: service.Container.Image, Replicas: service.Replicas}
		if checked.Built = w.builds(service.Name); checked.Built {
			checked.Image = ""
		}
		checked.Ports = innerPorts(service)
		out.Services = append(out.Services, checked)
	}
	for _, image := range plan.Missing {
		if slices.ContainsFunc(out.Services, func(c CheckedService) bool { return c.Image == image }) {
			out.Missing = append(out.Missing, image)
		}
	}
	used, err := s.Engine.Ports(ctx)
	if err != nil {
		return Check{}, s.Explain(err)
	}
	out.Ports = takenPorts(w.stack.Spec, used)
	return out, nil
}

// innerPorts returns the TCP ports of the containers of a service that its text
// names, in order: the ones that it publishes, and then the others.
func innerPorts(service docker.StackService) []uint16 {
	var out []uint16
	add := func(port uint16, protocol string) {
		if (protocol == "" || protocol == "tcp") && !slices.Contains(out, port) {
			out = append(out, port)
		}
	}
	for _, port := range service.Container.Ports {
		add(port.ContainerPort, port.Protocol)
	}
	for _, text := range service.Expose {
		number, protocol, _ := strings.Cut(text, "/")
		if port, err := strconv.ParseUint(number, 10, 16); err == nil {
			add(uint16(port), protocol)
		}
	}
	return out
}

// takenPorts returns the ports of the services that somebody else uses now. The
// containers of the stack leave theirs when they change.
func takenPorts(spec docker.StackSpec, used []docker.PortUse) []TakenPort {
	var out []TakenPort
	for _, service := range spec.Services {
		for _, port := range service.Container.Ports {
			wanted := docker.PortUse{Port: port.HostPort, Protocol: port.Protocol, Address: port.HostIP}
			if address, err := netip.ParseAddr(port.HostIP); err == nil && address.IsUnspecified() {
				// It is every address, as when the file has none.
				wanted.Address = ""
			}
			if i := slices.IndexFunc(used, func(u docker.PortUse) bool { return u.InUse && u.Project != spec.Name && wanted.Clashes(u) }); port.HostPort != 0 && i >= 0 {
				out = append(out, TakenPort{Service: service.Name, Port: port.HostPort, Protocol: port.Protocol, Container: used[i].Container})
			}
		}
	}
	return out
}

// Request is what to deploy.
type Request struct {
	Source
	// New says that the panel must not have the stack yet.
	New bool
	// Import accepts that a new stack takes the containers that a project of
	// Docker Compose with its name has.
	Import bool
	// Pull downloads also the images that the engine already has, and builds
	// again the ones of the repository.
	Pull bool

	// By is who asks for it.
	By string
	// Repository is where the code is, for a new stack or to change it. Without
	// it, a stack keeps the one that it has.
	Repository *Repository
	// Commit is the hash of the one to deploy. Without it, another text deploys
	// the commit that works now, and Latest the last one of the branch.
	Commit string
	Latest bool
	// Accept says that whoever asks knows that the stack will have access to
	// the server, for a text that they did not write themselves. It only counts
	// with the commit that they saw.
	Accept bool
	// pushed says that nobody asked for it: somebody pushed to the branch.
	pushed bool
}

func (r Request) origin() string {
	if r.pushed {
		return store.OriginPush
	}
	return store.OriginPerson
}

// Deploy stores the text of a stack and starts to deploy it. It returns when
// the deployment starts: Follow says how it goes. A text that cannot be
// deployed is not stored.
func (s *Service) Deploy(ctx context.Context, request Request, options docker.ChangeOptions) error {
	free, err := s.reserve(request.Name)
	if err != nil {
		return err
	}
	if err := s.deploy(ctx, request, options, free); err != nil {
		free()
		return err
	}
	return nil
}

func (s *Service) deploy(ctx context.Context, request Request, options docker.ChangeOptions, free func()) error {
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
	w, err := s.resolve(ctx, request)
	if err != nil {
		return err
	}
	w.options = options
	return s.begin(ctx, w, free)
}

// begin stores what is going to be deployed, and starts. From then on, free is
// of the deployment.
func (s *Service) begin(ctx context.Context, w *work, free func()) error {
	name := w.request.Name
	if w.refused == nil {
		plan, err := s.Engine.CheckStack(ctx, w.stack.Spec, w.options)
		if err != nil {
			return s.Explain(err)
		}
		w.plan = plan
		if err := s.approve(ctx, w); err != nil {
			return err
		}
	}

	var (
		stored store.Stack
		err    error
	)
	last := w.request.Source
	if w.refused != nil && !w.request.New {
		// The text of a push that the panel refuses is only in its release.
		// Otherwise it would be the next one that somebody deploys.
		texts, err := s.Store.StackTexts(ctx, s.Server, name)
		if err != nil {
			return err
		}
		last.File, last.Variables = texts.Last.File, texts.Last.Variables
	}
	if w.request.New {
		stored, err = s.Store.CreateStack(ctx, s.Server, name, w.request.File, w.request.Variables)
	} else {
		stored, err = s.Store.UpdateStack(ctx, s.Server, name, last.File, last.Variables)
	}
	switch {
	case errors.Is(err, store.ErrStackName):
		return spec.Conflict("stack.name_taken", "the panel has another stack with this name")
	case errors.Is(err, store.ErrNotFound):
		return notFound()
	case err != nil:
		return err
	}
	if w.repository != nil {
		if err := s.beginRelease(ctx, w, stored.ID); err != nil {
			// The stack says that it is being deployed, and it is not.
			ctx := context.WithoutCancel(ctx)
			if w.request.New {
				err = errors.Join(err, s.Store.DeleteStack(ctx, s.Server, name))
			} else {
				_, failed := s.Store.FinishStack(ctx, s.Server, name, store.StackInterrupted, "")
				err = errors.Join(err, failed)
			}
			return err
		}
	}

	d := newDeployment(s.ctx, stored, w.stack.Spec, w.release.Number)
	s.mu.Lock()
	s.last[name] = d
	s.mu.Unlock()
	s.jobs.Go(func() {
		defer free()
		defer d.stop(nil)
		s.finish(d, w, stored.ID, s.work(d, w, stored.ID))
		if w.moved && w.before != nil {
			s.moveHook(s.ctx, name, *w.before)
		}
	})
	return nil
}

// approve fails when a stack would have access to the server because of a text
// that whoever asks may not have seen: the one of a repository, or the one of
// another release. They have to say that they know, for one commit.
func (s *Service) approve(ctx context.Context, w *work) error {
	if w.repository == nil || len(w.plan.Access) == 0 || w.written {
		return nil
	}
	if !w.request.New {
		texts, err := s.Store.StackTexts(ctx, s.Server, w.request.Name)
		if err != nil {
			return err
		}
		if now := texts.Deployed; now != nil && now.File == w.request.File && now.Variables == w.request.Variables {
			return nil
		}
	}
	if w.request.Accept && (w.request.Commit != "" || w.repository.File == "" || w.release.Origin == store.OriginRollback) {
		return nil
	}
	problem := &spec.Error{
		Status: http.StatusConflict, Code: "stack.needs_approval",
		Detail: "the stack would have access to the server, and its file is not the one that works now: look at it, and accept it for this commit",
	}
	for _, access := range w.plan.Access {
		for _, reason := range access.Reasons {
			problem.Fields = append(problem.Fields, spec.FieldError{Field: access.Kind + "s." + access.Name, Code: reason})
		}
	}
	return problem
}

func (s *Service) beginRelease(ctx context.Context, w *work, id int64) error {
	if w.moved {
		err := s.Store.SetStackRepository(ctx, id, *w.repository)
		if errors.Is(err, store.ErrNoGitAccount) {
			return spec.NotFound("git.no_account", "there is no such account of Git")
		}
		if err != nil {
			return err
		}
	}
	if w.head && w.release.Hash != "" {
		if err := s.Store.SetStackSeen(ctx, id, w.release.Hash); err != nil {
			return err
		}
	}
	w.release.File, w.release.Variables = w.request.File, w.request.Variables
	created, err := s.Store.CreateRelease(ctx, id, w.release)
	if err != nil {
		return err
	}
	w.release.Number = created.Number
	return nil
}

// work does a deployment.
func (s *Service) work(d *deployment, w *work, id int64) error {
	if w.refused != nil {
		return w.refused
	}
	if w.repository != nil {
		release, err := s.build(d, w, id)
		defer release()
		if err != nil {
			return err
		}
	}
	return s.run(d, w.stack.Spec, w.plan, w.request.Pull, w.options)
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
	id, repository, err := s.repositoryOf(ctx, name)
	if err != nil {
		return err
	}
	if err := s.Engine.RemoveStack(ctx, name, volumes, options); err != nil {
		return s.Explain(err)
	}
	// It is gone: the panel must not keep it because somebody closed the page.
	if repository != nil {
		s.forget(context.WithoutCancel(ctx), name, id, *repository)
	}
	if err := s.Store.DeleteStack(context.WithoutCancel(ctx), s.Server, name); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if repository != nil {
		s.CleanUploads(context.WithoutCancel(ctx))
	}
	s.mu.Lock()
	delete(s.last, name)
	s.mu.Unlock()
	s.abouts.Forget(name)
	return nil
}
