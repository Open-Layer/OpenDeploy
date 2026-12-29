package docker

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// How long a deployment waits. The tests make them shorter.
var (
	// restartPatience is for a container that ends and that Docker starts
	// again: many applications do that until their database answers.
	restartPatience = time.Minute
	// healthyLimit and completedLimit are for a service that others wait for.
	healthyLimit   = 10 * time.Minute
	completedLimit = time.Hour
)

// anonymousVolume is the label that Docker gives to a volume without a name.
const anonymousVolume = "com.docker.volume.anonymous"

// servicesAtOnce is how many services a deployment changes at the same time.
const servicesAtOnce = 4

// stackContainers returns the containers of a project, and also the ones that
// somebody ran only once in it. It fails if one of them is the panel.
func (c *Client) stackContainers(ctx context.Context, project string) (services, once []container.InspectResponse, err error) {
	if project == "" {
		return nil, nil, fmt.Errorf("%w: a stack needs a name", ErrInvalid)
	}
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", composeProject+"="+project)})
	if err != nil {
		return nil, nil, translate(err)
	}
	for _, item := range list.Items {
		if c.isSelf(item.ID) {
			return nil, nil, ErrSelf
		}
		result, err := c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		found := result.Container
		if found.Config == nil {
			found.Config = &container.Config{}
		}
		if found.State == nil {
			found.State = &container.State{}
		}
		if strings.EqualFold(found.Config.Labels[composeOneOff], "true") {
			once = append(once, found)
		} else {
			services = append(services, found)
		}
	}
	return services, once, nil
}

// deployment is one deployment of a stack.
type deployment struct {
	c       *Client
	spec    StackSpec
	options ChangeOptions
	report  func(StackProgress)

	services map[string]StackService
	// goals is how far each service has to get for the ones that need it.
	goals map[string]string
	// images has what each service takes from its image, by its reference.
	images  map[string]imageDefaults
	missing []string
	// old has the containers that each service had, by their number, and
	// leftovers the ones that the stack does not need anymore.
	old       map[string]map[int]container.InspectResponse
	leftovers []container.InspectResponse
	networks  map[string]network.Network
	volumes   map[string]volume.Volume
	// around are the other containers, to know who has access to the server.
	around *neighbours
	// access is what has it in the stack, when somebody asks for it.
	access  []StackAccess
	explain bool

	mu sync.Mutex
	// first is the first container of each service that is done.
	first map[string]string
	// ends has the last step of each service that is done.
	ends map[string]string
}

// survey looks at what the engine has, and fails for what would make the
// deployment fail. It changes nothing.
func (c *Client) survey(ctx context.Context, spec StackSpec, options ChangeOptions, report func(StackProgress)) (*deployment, error) {
	d := &deployment{
		c: c, spec: spec, options: options, report: report, around: &neighbours{c: c},
		// A deployment does not need to know why something is allowed.
		explain:  report == nil,
		services: map[string]StackService{}, goals: map[string]string{}, images: map[string]imageDefaults{},
		old: map[string]map[int]container.InspectResponse{}, networks: map[string]network.Network{}, volumes: map[string]volume.Volume{},
		first: map[string]string{}, ends: map[string]string{},
	}
	if err := d.readServices(); err != nil {
		return nil, err
	}
	if err := d.readContainers(ctx); err != nil {
		return nil, err
	}
	// The services that the stack does not have anymore go with their access.
	if err := c.deletable(ctx, options, d.leftovers...); err != nil {
		return nil, err
	}
	if err := d.readResources(ctx); err != nil {
		return nil, err
	}
	if err := d.readImages(ctx); err != nil {
		return nil, err
	}
	for _, service := range spec.Services {
		if err := d.checkService(ctx, service); err != nil {
			return nil, &ServiceError{Service: service.Name, Reason: err}
		}
	}
	return d, nil
}

func (d *deployment) readServices() error {
	if len(d.spec.Key) == 0 {
		return fmt.Errorf("%w: a stack needs a key", ErrInvalid)
	}
	needs := map[string][]string{}
	for _, service := range d.spec.Services {
		if _, twice := d.services[service.Name]; twice || service.Name == "" {
			return fmt.Errorf("%w: the service %q is twice", ErrInvalid, service.Name)
		}
		d.services[service.Name] = service
		needs[service.Name] = nil
	}
	rank := map[string]int{WaitStarted: 0, WaitHealthy: 1, WaitCompleted: 2}
	for _, service := range d.spec.Services {
		for _, dependency := range service.DependsOn {
			if _, found := d.services[dependency.Service]; !found {
				return &ServiceError{Service: service.Name, Reason: fmt.Errorf("%w: it needs %q, which is not in the stack", ErrInvalid, dependency.Service)}
			}
			needs[service.Name] = append(needs[service.Name], dependency.Service)
			// Nobody has to wait for a service that is optional.
			if goal := d.goals[dependency.Service]; !dependency.Optional && rank[dependency.Condition] >= rank[goal] {
				d.goals[dependency.Service] = dependency.Condition
			}
		}
	}
	if _, ok := inLayers(needs); !ok {
		return fmt.Errorf("%w: the services depend on themselves", ErrInvalid)
	}
	return nil
}

// numberOf returns the number of a container in its service.
func numberOf(c container.InspectResponse) int {
	number, err := strconv.Atoi(c.Config.Labels[composeNumber])
	if err != nil || number < 1 {
		return 1
	}
	return number
}

func (d *deployment) readContainers(ctx context.Context) error {
	own, _, err := d.c.stackContainers(ctx, d.spec.Name)
	if err != nil {
		return err
	}
	// A change that was interrupted can leave two with the same number. The
	// one that runs is the good one, or the newest.
	slices.SortFunc(own, func(a, b container.InspectResponse) int {
		return cmp.Or(-boolCompare(a.State.Running, b.State.Running), -cmp.Compare(a.Created, b.Created), cmp.Compare(a.ID, b.ID))
	})
	ours := map[string]bool{}
	for _, found := range own {
		ours[found.ID] = true
		name, number := found.Config.Labels[composeService], numberOf(found)
		service, wanted := d.services[name]
		if _, taken := d.old[name][number]; !wanted || taken || number > service.Replicas {
			d.leftovers = append(d.leftovers, found)
			continue
		}
		if d.old[name] == nil {
			d.old[name] = map[int]container.InspectResponse{}
		}
		d.old[name][number] = found
	}

	list, err := d.c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return translate(err)
	}
	taken := map[string]bool{}
	for _, item := range list.Items {
		if !ours[item.ID] {
			taken[d.c.summaryOf(item).Name] = true
		}
	}
	for _, service := range d.spec.Services {
		for number := range service.Replicas {
			name := d.spec.nameOf(service, number+1)
			if taken[name] {
				return &ServiceError{Service: service.Name, Reason: fmt.Errorf("%w: %s", ErrNameTaken, name)}
			}
			// Two services with the same name.
			taken[name] = true
		}
	}
	return nil
}

func boolCompare(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// readResources looks for the networks and the volumes of the stack.
func (d *deployment) readResources(ctx context.Context) error {
	networks, err := d.c.api.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return translate(err)
	}
	for _, item := range networks.Items {
		d.networks[item.Name] = item.Network
	}
	for _, wanted := range d.spec.Networks {
		fail := func(reason error) error {
			return &ResourceError{Kind: ResourceNetwork, Name: wanted.Name, Reason: reason}
		}
		found, exists := d.networks[wanted.Name]
		if wanted.External {
			if !exists {
				return fail(ErrResourceMissing)
			}
			continue
		}
		if err := d.grant(ResourceNetwork, wanted.Key, networkAccess(wanted.NetworkSpec, wanted.Options)); err != nil {
			return fail(err)
		}
		switch {
		case !exists:
		case found.Labels[composeProject] != d.spec.Name:
			return fail(ErrNameTaken)
		case !sameNetwork(found, wanted, d.c.api.podman(ctx)):
			return fail(ErrResourceChanged)
		}
	}
	for _, service := range d.spec.Services {
		// It can also be the name of a network.
		mode := container.NetworkMode(service.NetworkMode)
		if mode != "" && mode.IsUserDefined() && !strings.HasPrefix(service.NetworkMode, sharedService) {
			if _, exists := d.networks[service.NetworkMode]; !exists {
				return &ResourceError{Kind: ResourceNetwork, Name: service.NetworkMode, Reason: ErrResourceMissing}
			}
		}
	}

	volumes, err := d.c.api.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return translate(err)
	}
	for _, item := range volumes.Items {
		d.volumes[item.Name] = item
	}
	for _, wanted := range d.spec.Volumes {
		fail := func(reason error) error {
			return &ResourceError{Kind: ResourceVolume, Name: wanted.Name, Reason: reason}
		}
		found, exists := d.volumes[wanted.Name]
		if wanted.External {
			if !exists {
				return fail(ErrResourceMissing)
			}
			continue
		}
		if onHost(wanted.Driver, wanted.VolumeSpec.Options) {
			if err := d.grant(ResourceVolume, wanted.Key, []string{HostVolume}); err != nil {
				return fail(err)
			}
		}
		switch {
		case !exists:
		case found.Labels[composeProject] != d.spec.Name:
			return fail(ErrNameTaken)
		case !sameVolume(found, wanted):
			return fail(ErrResourceChanged)
		}
	}
	return nil
}

func (d *deployment) readImages(ctx context.Context) error {
	for _, service := range d.spec.Services {
		reference := service.Container.Image
		if _, known := d.images[reference]; known || slices.Contains(d.missing, reference) {
			continue
		}
		image, err := d.c.imageDefaults(ctx, reference)
		switch {
		case errors.Is(err, ErrImageMissing):
			d.missing = append(d.missing, reference)
		case err != nil:
			return &ServiceError{Service: service.Name, Reason: err}
		default:
			d.images[reference] = image
		}
	}
	return nil
}

// grant fails when a part of the stack has access to the server and the
// options do not allow it. When they do, it writes it down.
func (d *deployment) grant(kind, name string, reasons []string) error {
	switch {
	case len(reasons) == 0:
	case !d.options.AllowHostAccess:
		return &HostAccessError{Reasons: reasons}
	case !slices.ContainsFunc(d.access, func(a StackAccess) bool { return a.Kind == kind && a.Name == name }):
		d.access = append(d.access, StackAccess{Kind: kind, Name: name, Reasons: reasons})
	}
	return nil
}

// oldOf returns the container that has a number in a service, if any.
func (d *deployment) oldOf(service string, number int) *container.InspectResponse {
	if found, exists := d.old[service][number]; exists {
		return &found
	}
	return nil
}

// checkService fails if the engine or the panel would refuse the containers
// of a service.
func (d *deployment) checkService(ctx context.Context, service StackService) error {
	image, here := d.images[service.Container.Image]
	for number := range service.Replicas {
		old := d.oldOf(service.Name, number+1)
		plan, err := d.spec.blueprint(service, stackContainer{
			number: number + 1, image: image, old: old,
			// The other service is checked by itself, and what this one gets
			// from it is only known later.
			share: func(string) (string, error) { return "none", nil },
		})
		if err != nil {
			return err
		}
		if strings.HasPrefix(service.PIDMode, sharedService) {
			plan.host.PidMode = ""
		}
		if err := d.c.pin(ctx, plan.host); err != nil {
			return err
		}
		if d.explain || !d.options.AllowHostAccess {
			reasons, err := d.around.accessOf(ctx, "", plan.host)
			if err != nil {
				return err
			}
			if err := d.grant(KindService, service.Name, reasons); err != nil {
				return err
			}
			if err := d.c.awayFromProxy(ctx, plan, d.options); err != nil {
				return err
			}
		}
		// Whoever cannot give a container access to the server cannot replace
		// one that has it.
		if old != nil {
			if err := d.c.allowed(ctx, old.ID, old.HostConfig, d.options); err != nil {
				return err
			}
		}
	}
	for _, dependency := range service.DependsOn {
		other := d.services[dependency.Service]
		if dependency.Optional {
			continue
		}
		if other.Replicas == 0 {
			return &DependencyError{Service: other.Name, Problem: DependencyStopped}
		}
		image, here = d.images[other.Container.Image]
		if dependency.Condition == WaitHealthy && here && !hasHealthCheck(other.Health, image.health) {
			return &DependencyError{Service: other.Name, Problem: DependencyNoHealthCheck}
		}
	}
	return nil
}

func hasHealthCheck(own *HealthCheck, image *container.HealthConfig) bool {
	if own != nil && len(own.Test) > 0 {
		return own.Test[0] != "NONE"
	}
	return image != nil && len(image.Test) > 0 && image.Test[0] != "NONE"
}

// CheckStack says what deploying a stack would do.
func (c *Client) CheckStack(ctx context.Context, spec StackSpec, options ChangeOptions) (StackPlan, error) {
	d, err := c.survey(ctx, spec, options, nil)
	if err != nil {
		return StackPlan{}, err
	}
	unsure, err := d.unsure(ctx)
	return StackPlan{Removed: d.removed(), Missing: d.missing, Unsure: unsure, Access: d.access}, err
}

// unsure lists the images that a service with access to the server would start
// from, and that somebody without that access could have left there.
func (d *deployment) unsure(ctx context.Context) (list []string, err error) {
	for _, access := range d.access {
		if access.Kind != KindService {
			continue
		}
		reference := d.services[access.Name].Container.Image
		image, here := d.images[reference]
		if !here || slices.Contains(list, reference) {
			continue
		}
		sure, err := d.c.isSure(ctx, reference, image.id)
		if err != nil {
			return nil, err
		}
		if !sure {
			list = append(list, reference)
		}
	}
	return list, nil
}

// removed lists the services that the project has and the stack does not.
func (d *deployment) removed() []string {
	var out []string
	for _, item := range d.leftovers {
		if name := item.Config.Labels[composeService]; d.services[name].Name == "" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// DeployStack makes the engine have what a stack says.
func (c *Client) DeployStack(ctx context.Context, spec StackSpec, options ChangeOptions, report func(StackProgress)) error {
	unlock, ok := c.lock("stack " + spec.Name)
	if !ok {
		return ErrBusy
	}
	defer unlock()
	ctx = remote.WithPatience(ctx, serverPatience)
	d, err := c.survey(ctx, spec, options, report)
	if err != nil {
		return err
	}
	for _, service := range spec.Services {
		if slices.Contains(d.missing, service.Container.Image) {
			return &ServiceError{Service: service.Name, Reason: fmt.Errorf("%w: %s", ErrImageMissing, service.Container.Image)}
		}
	}
	for _, service := range spec.Services {
		report(StackProgress{Service: service.Name, Step: StepWaiting})
	}
	if err := d.createResources(ctx); err != nil {
		return err
	}
	back, err := d.stopLeftovers(ctx)
	if err != nil {
		back()
		return err
	}
	if err := d.run(ctx); err != nil {
		back()
		return err
	}
	return d.removeLeftovers(ctx)
}

// createResources creates the networks and the volumes that are missing.
func (d *deployment) createResources(ctx context.Context) error {
	labels := func(own map[string]string, key, name string) map[string]string {
		out := map[string]string{}
		for name, value := range own {
			if !strings.HasPrefix(name, composePrefix) {
				out[name] = value
			}
		}
		out[composeProject], out[key] = d.spec.Name, name
		return out
	}
	for _, wanted := range d.spec.Networks {
		if _, exists := d.networks[wanted.Name]; exists {
			continue
		}
		spec := wanted.NetworkSpec
		spec.Labels = labels(spec.Labels, composeNetworkKey, wanted.Key)
		id, err := d.c.createNetwork(ctx, spec, wanted.Options, d.options)
		if err != nil {
			return &ResourceError{Kind: ResourceNetwork, Name: wanted.Name, Reason: err}
		}
		d.networks[wanted.Name] = network.Network{ID: id, Name: wanted.Name}
	}
	for _, wanted := range d.spec.Volumes {
		if _, exists := d.volumes[wanted.Name]; exists {
			continue
		}
		spec := wanted.VolumeSpec
		spec.Labels = labels(spec.Labels, composeVolumeKey, wanted.Key)
		if err := d.c.createVolume(ctx, spec, d.options); err != nil {
			return &ResourceError{Kind: ResourceVolume, Name: wanted.Name, Reason: err}
		}
	}
	return nil
}

// stopLeftovers stops the containers that the stack does not need anymore, so
// the new ones can have their ports and their names. The function that it
// returns starts them again.
func (d *deployment) stopLeftovers(ctx context.Context) (back func(), err error) {
	wanted := map[string]bool{}
	for _, service := range d.spec.Services {
		for number := range service.Replicas {
			wanted[d.spec.nameOf(service, number+1)] = true
		}
	}
	var undo []func(context.Context)
	back = func() {
		ctx, cancel := detached(ctx, 2*time.Minute)
		defer cancel()
		for _, step := range slices.Backward(undo) {
			step(ctx)
		}
	}
	for _, item := range d.leftovers {
		service := item.Config.Labels[composeService]
		if _, stays := d.services[service]; !stays {
			d.report(StackProgress{Service: service, Step: StepRemoving})
		}
		if item.State.Running {
			undo = append(undo, func(ctx context.Context) {
				_, _ = d.c.api.ContainerStart(ctx, item.ID, client.ContainerStartOptions{})
			})
			if err := d.c.halt(ctx, item); err != nil {
				return back, &ServiceError{Service: service, Reason: err}
			}
		}
		if name := strings.TrimPrefix(item.Name, "/"); wanted[name] {
			if _, err := d.c.api.ContainerRename(ctx, item.ID, client.ContainerRenameOptions{NewName: name + "-previous-" + randomSuffix()}); err != nil {
				return back, &ServiceError{Service: service, Reason: translate(err)}
			}
			undo = append(undo, func(ctx context.Context) {
				_, _ = d.c.api.ContainerRename(ctx, item.ID, client.ContainerRenameOptions{NewName: name})
			})
		}
	}
	return back, nil
}

// halt stops a container, with the time that it asks for.
func (c *Client) halt(ctx context.Context, target container.InspectResponse) error {
	limit := 10 * time.Second
	if target.Config != nil && target.Config.StopTimeout != nil && *target.Config.StopTimeout > 0 {
		limit = time.Duration(*target.Config.StopTimeout) * time.Second
	}
	ctx, cancel := detached(ctx, limit+30*time.Second)
	defer cancel()
	if target.State != nil && target.State.Paused {
		// A paused container cannot end by itself.
		_, _ = c.api.ContainerUnpause(ctx, target.ID, client.ContainerUnpauseOptions{})
	}
	_, err := c.api.ContainerStop(ctx, target.ID, client.ContainerStopOptions{})
	return translate(err)
}

// removeLeftovers deletes what the stack does not need anymore. Its volumes
// stay.
func (d *deployment) removeLeftovers(ctx context.Context) error {
	ctx, cancel := detached(ctx, 2*time.Minute)
	defer cancel()
	for _, item := range d.leftovers {
		service := item.Config.Labels[composeService]
		_, err := d.c.api.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{Force: true})
		if err = translate(err); err != nil && !errors.Is(err, ErrNotFound) {
			d.report(StackProgress{Service: service, Step: StepFailed})
			return &ServiceError{Service: service, Reason: err}
		}
	}
	for _, name := range d.removed() {
		d.report(StackProgress{Service: name, Step: StepRemoved})
	}
	for name, found := range d.networks {
		if found.Labels[composeProject] == d.spec.Name && !slices.ContainsFunc(d.spec.Networks, func(n StackNetwork) bool { return n.Name == name }) {
			// Docker refuses to delete one that somebody else uses, and then
			// it stays.
			_ = d.c.removeNetwork(ctx, found.ID)
		}
	}
	return nil
}

// run deploys the services, each one after the ones that it depends on.
func (d *deployment) run(ctx context.Context) error {
	done := map[string]chan struct{}{}
	for name := range d.services {
		done[name] = make(chan struct{})
	}
	errs := make([]error, len(d.spec.Services))
	room := make(chan struct{}, servicesAtOnce)
	var all sync.WaitGroup
	for i, service := range d.spec.Services {
		all.Go(func() {
			defer close(done[service.Name])
			for _, dependency := range service.DependsOn {
				select {
				case <-done[dependency.Service]:
				case <-ctx.Done():
				}
			}
			room <- struct{}{}
			defer func() { <-room }()
			if ctx.Err() != nil {
				errs[i] = ctx.Err()
				return
			}
			step, err := d.service(ctx, service)
			if err != nil {
				errs[i] = err
				step = StepFailed
			}
			if step != "" {
				d.report(StackProgress{Service: service.Name, Step: step})
			}
			d.mu.Lock()
			d.ends[service.Name] = step
			d.mu.Unlock()
		})
	}
	all.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (d *deployment) endOf(service string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ends[service]
}

// service deploys one service. It returns its last step, or nothing when the
// service did not start because another one failed.
func (d *deployment) service(ctx context.Context, service StackService) (string, error) {
	restart := false
	for _, dependency := range service.DependsOn {
		switch end := d.endOf(dependency.Service); end {
		case StepFailed, "":
			if !dependency.Optional {
				return "", nil
			}
		case StepReplaced, StepCreated:
			restart = restart || dependency.Restart
		}
		if dependency.Optional && dependency.Condition != WaitStarted {
			// It is better to start after it, but it is not necessary.
			d.mu.Lock()
			id := d.first[dependency.Service]
			d.mu.Unlock()
			if id != "" {
				_ = d.c.reach(ctx, dependency.Service, id, dependency.Condition)
			}
		}
	}

	end := StepUnchanged
	for number := range service.Replicas {
		id, step, err := d.container(ctx, service, number+1, restart)
		if err != nil {
			return StepFailed, err
		}
		if number == 0 {
			d.mu.Lock()
			d.first[service.Name] = id
			d.mu.Unlock()
		}
		if step == StepReplaced || (step == StepCreated && end == StepUnchanged) {
			end = step
		}
	}
	return end, nil
}

// container makes one container of a service be what the stack says.
func (d *deployment) container(ctx context.Context, service StackService, number int, restart bool) (id, step string, err error) {
	restored := false
	defer func() {
		if err != nil {
			err = &ServiceError{Service: service.Name, Restored: restored, Reason: err}
		}
	}()
	say := func(step string) { d.report(StackProgress{Service: service.Name, Step: step}) }

	old, image := d.oldOf(service.Name, number), d.images[service.Container.Image]
	plan, err := d.spec.blueprint(service, stackContainer{number: number, image: image, old: old, share: func(other string) (string, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		id := d.first[other]
		if id == "" {
			return "", &DependencyError{Service: other, Problem: DependencyStopped}
		}
		return "container:" + id, nil
	}})
	if err != nil {
		return "", "", err
	}
	if err := d.c.pin(ctx, plan.host); err != nil {
		return "", "", err
	}
	plan.config.Labels[composeHash], plan.config.Labels[composeImage] = d.spec.fingerprint(service, plan.host), image.id

	goal := d.goals[service.Name]
	ready := func(ctx context.Context, id string) error {
		say(StepChecking)
		return d.c.reach(ctx, service.Name, id, goal)
	}

	if old != nil && !d.options.Recreate && d.current(*old, plan) {
		return old.ID, StepUnchanged, d.keep(ctx, *old, goal, restart, say, ready)
	}

	// What the engine has can have changed since the first look.
	if err := d.c.allowed(ctx, "", plan.host, d.options); err != nil {
		return "", "", err
	}
	if err := d.c.awayFromProxy(ctx, plan, d.options); err != nil {
		return "", "", err
	}
	prepare := func(ctx context.Context, id string) error { return d.c.putFiles(ctx, id, service.Files) }

	if old == nil {
		say(StepCreating)
		id, err := d.createContainer(ctx, plan, prepare, ready, say)
		return id, StepCreated, err
	}

	unlock, ok := d.c.lock(old.ID)
	if !ok {
		return "", "", ErrBusy
	}
	defer unlock()
	say(StepReplacing)
	change, err := d.c.swap(ctx, *old, plan, swapping{start: true, prepare: prepare, wait: waitFor(goal), ready: func(waiting context.Context, id string) error {
		// The change goes on when the request ends, but the wait does not: it
		// can be long.
		waiting, cancel := context.WithCancel(waiting)
		defer cancel()
		defer context.AfterFunc(ctx, cancel)()
		return ready(waiting, id)
	}})
	if err != nil {
		var failed *RollbackError
		restored = !errors.As(err, &failed)
		return "", "", err
	}
	return change.ID, StepReplaced, nil
}

// current says whether a container is the one that a stack wants.
func (d *deployment) current(old container.InspectResponse, plan blueprint) bool {
	if old.State.Status == container.StateCreated {
		// It never started. If the panel stopped in the middle of a change, it
		// can be without its files.
		return false
	}
	labels := old.Config.Labels
	if labels[composeHash] != plan.config.Labels[composeHash] || labels[composeImage] != plan.config.Labels[composeImage] ||
		labels[composeImage] == "" || strings.TrimPrefix(old.Name, "/") != plan.name {
		return false
	}
	// Somebody can have taken it out of a network, or have deleted a network
	// and created it again. Then the container would look for the one of
	// before.
	connected := map[string]*network.EndpointSettings{}
	if old.NetworkSettings != nil {
		connected = old.NetworkSettings.Networks
	}
	in := func(name string) bool {
		endpoint := connected[name]
		return endpoint != nil && (endpoint.NetworkID == "" || d.networks[name].ID == "" || d.networks[name].ID == endpoint.NetworkID)
	}
	if plan.main != nil {
		for name := range plan.main.EndpointsConfig {
			if !in(name) {
				return false
			}
		}
	}
	for name := range plan.others {
		if !in(name) {
			return false
		}
	}
	return true
}

// keep makes sure that a container that did not change works.
func (d *deployment) keep(ctx context.Context, old container.InspectResponse, goal string, restart bool, step func(string), ready func(context.Context, string) error) error {
	switch {
	case old.State.Paused:
		if _, err := d.c.api.ContainerUnpause(ctx, old.ID, client.ContainerUnpauseOptions{}); err != nil {
			return translate(err)
		}
	case old.State.Running && restart:
		step(StepStarting)
		if _, err := d.c.api.ContainerRestart(ctx, old.ID, client.ContainerRestartOptions{}); err != nil {
			return translate(err)
		}
	case old.State.Running && !old.State.Restarting && (goal == "" || goal == WaitStarted):
		return nil
	case old.State.Running:
	case goal == WaitCompleted && old.State.Status == container.StateExited && old.State.ExitCode == 0:
		// It did its work, and it is the same work.
		return nil
	default:
		step(StepStarting)
		if _, err := d.c.api.ContainerStart(ctx, old.ID, client.ContainerStartOptions{}); err != nil {
			return translate(err)
		}
	}
	return ready(ctx, old.ID)
}

// createContainer creates a container of a service that has none. One that
// does not work stays, so a person can see why.
func (d *deployment) createContainer(ctx context.Context, plan blueprint, prepare, ready func(context.Context, string) error, step func(string)) (string, error) {
	starting, cancel := detached(ctx, 2*time.Minute)
	defer cancel()
	change, err := d.c.create(starting, plan)
	if err != nil {
		return "", err
	}
	if err := prepare(starting, change.ID); err != nil {
		d.c.discard(starting, change.ID)
		return "", err
	}
	step(StepStarting)
	if _, err := d.c.api.ContainerStart(starting, change.ID, client.ContainerStartOptions{}); err != nil {
		return "", translate(err)
	}
	return change.ID, ready(ctx, change.ID)
}

// putFiles writes the configs and the secrets of a service in a container
// that did not start yet.
func (c *Client) putFiles(ctx context.Context, id string, files []StackFile) error {
	for _, file := range files {
		var archive bytes.Buffer
		w := tar.NewWriter(&archive)
		header := &tar.Header{
			Name: strings.TrimPrefix(file.Path, "/"), Mode: int64(file.Mode), Size: int64(len(file.Content)),
			Uid: file.UID, Gid: file.GID, ModTime: time.Now(),
		}
		if err := w.WriteHeader(header); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrInvalid, file.Path, err)
		}
		_, _ = w.Write([]byte(file.Content))
		_ = w.Close()
		// With CopyUIDGID the file would be of the user of the container.
		if _, err := c.api.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: &archive}); err != nil {
			return translate(err)
		}
	}
	return nil
}

func waitFor(goal string) time.Duration {
	switch goal {
	case WaitHealthy:
		return healthyLimit
	case WaitCompleted:
		return completedLimit
	}
	return restartPatience
}

// reach waits until a container gets to a condition. Without one, it only has
// to stay up for a moment.
func (c *Client) reach(ctx context.Context, service, id, goal string) error {
	start := time.Now()
	limit := start.Add(waitFor(goal))
	// steady is the last moment when it was up for long enough, and since is
	// when it started this time.
	steady, since, started := start, start, ""
	for {
		result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return translate(err)
		}
		state := result.Container.State
		if state == nil {
			return fmt.Errorf("%w: it does not say how the container is", ErrFailed)
		}
		now := time.Now()
		switch {
		case state.Running && !state.Restarting:
			if state.StartedAt != started {
				since, started = now, state.StartedAt
			}
			up := now.Sub(since) >= settleTime
			if up {
				steady = now
			}
			switch goal {
			case WaitCompleted:
			case WaitHealthy:
				if state.Health == nil || state.Health.Status == container.NoHealthcheck {
					return &DependencyError{Service: service, Problem: DependencyNoHealthCheck}
				}
				if state.Health.Status == container.Healthy {
					return nil
				}
				if state.Health.Status == container.Unhealthy {
					return &DependencyError{Service: service, Problem: DependencyUnhealthy, Output: lastCheck(state.Health)}
				}
			default:
				if up {
					return nil
				}
			}
		case !state.Restarting && state.ExitCode == 0 && goal != WaitHealthy:
			// It did its work and ended well.
			return nil
		case !state.Restarting && state.ExitCode == 0:
			return &DependencyError{Service: service, Problem: DependencyStopped}
		case !state.Restarting || now.Sub(steady) > restartPatience:
			return &StartError{ExitCode: state.ExitCode, Output: c.lastOutput(ctx, id)}
		}
		if goal != "" && goal != WaitStarted && now.After(limit) {
			return &DependencyError{Service: service, Problem: DependencySlow}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(settleStep):
		}
	}
}

// lastCheck returns what the last health check wrote.
func lastCheck(health *container.Health) string {
	if len(health.Log) == 0 || health.Log[len(health.Log)-1] == nil {
		return ""
	}
	return strings.TrimSpace(health.Log[len(health.Log)-1].Output)
}

// inOrder returns the containers of a project in groups: each one goes after
// the ones that it depends on, as their labels say.
func inOrder(list []container.InspectResponse) [][]container.InspectResponse {
	needs, byService := map[string][]string{}, map[string][]container.InspectResponse{}
	for _, item := range list {
		name := item.Config.Labels[composeService]
		byService[name] = append(byService[name], item)
		needs[name] = nil
	}
	for _, item := range list {
		name := item.Config.Labels[composeService]
		for _, dependency := range dependenciesOf(item.Config.Labels[composeDependsOn]) {
			if _, found := needs[dependency.Service]; found {
				needs[name] = append(needs[name], dependency.Service)
			}
		}
	}
	layers, _ := inLayers(needs)
	var out [][]container.InspectResponse
	for _, layer := range layers {
		var group []container.InspectResponse
		for _, name := range layer {
			group = append(group, byService[name]...)
		}
		out = append(out, group)
	}
	return out
}

// together does something to several containers at once, and returns the first
// error.
func together(group []container.InspectResponse, do func(container.InspectResponse) error) error {
	errs := make([]error, len(group))
	room := make(chan struct{}, servicesAtOnce)
	var all sync.WaitGroup
	for i, item := range group {
		all.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			if err := do(item); err != nil {
				errs[i] = &ServiceError{Service: item.Config.Labels[composeService], Reason: err}
			}
		})
	}
	all.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// ControlStack starts, stops or restarts the containers of a project.
func (c *Client) ControlStack(ctx context.Context, project string, action Action, options ChangeOptions) error {
	unlock, ok := c.lock("stack " + project)
	if !ok {
		return ErrBusy
	}
	defer unlock()
	list, _, err := c.stackContainers(ctx, project)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return fmt.Errorf("%w: the stack %s has no containers", ErrNotFound, project)
	}
	if action != ActionStart {
		var ending []container.InspectResponse
		for _, item := range list {
			if endsWithItself(item) {
				ending = append(ending, item)
			}
		}
		if err := c.deletable(ctx, options, ending...); err != nil {
			return err
		}
	}
	if action != ActionStop {
		if err := c.startable(options, list...); err != nil {
			return err
		}
	}
	groups := inOrder(list)
	ctx, cancel := detached(ctx, 15*time.Minute)
	defer cancel()

	switch action {
	case ActionStop:
		for _, group := range slices.Backward(groups) {
			err := together(group, func(item container.InspectResponse) error {
				if !item.State.Running && !item.State.Restarting {
					return nil
				}
				return c.halt(ctx, item)
			})
			if err != nil {
				return err
			}
		}
		return nil
	case ActionStart, ActionRestart:
	default:
		return fmt.Errorf("%w: unknown action %q", ErrInvalid, action)
	}

	// How far each service has to get before the ones that need it.
	goals := map[string]string{}
	for _, item := range list {
		for _, dependency := range dependenciesOf(item.Config.Labels[composeDependsOn]) {
			if dependency.Condition != WaitStarted {
				goals[dependency.Service] = dependency.Condition
			}
		}
	}
	for i, group := range groups {
		err := together(group, func(item container.InspectResponse) error {
			goal := goals[item.Config.Labels[composeService]]
			var err error
			switch {
			case goal == WaitCompleted && item.State.Status == container.StateExited && item.State.ExitCode == 0:
				return nil
			case action == ActionRestart && item.State.Paused:
				// Docker cannot restart it while it is paused.
				if err = c.halt(ctx, item); err == nil {
					_, err = c.api.ContainerStart(ctx, item.ID, client.ContainerStartOptions{})
				}
			case action == ActionRestart:
				_, err = c.api.ContainerRestart(ctx, item.ID, client.ContainerRestartOptions{})
			case item.State.Paused:
				_, err = c.api.ContainerUnpause(ctx, item.ID, client.ContainerUnpauseOptions{})
			case !item.State.Running:
				_, err = c.api.ContainerStart(ctx, item.ID, client.ContainerStartOptions{})
			}
			if err != nil {
				return translate(err)
			}
			if goal != "" && i < len(groups)-1 {
				// The ones after it start in any case: a person asked for it.
				waiting, cancel := context.WithTimeout(ctx, time.Minute)
				defer cancel()
				_ = c.reach(waiting, item.Config.Labels[composeService], item.ID, goal)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// RemoveStack deletes the containers and the networks of a project.
func (c *Client) RemoveStack(ctx context.Context, project string, volumes bool, options ChangeOptions) error {
	unlock, ok := c.lock("stack " + project)
	if !ok {
		return ErrBusy
	}
	defer unlock()
	services, once, err := c.stackContainers(ctx, project)
	if err != nil {
		return err
	}
	if err := c.deletable(ctx, options, slices.Concat(services, once)...); err != nil {
		return err
	}
	own := make(client.Filters).Add("label", composeProject+"="+project)
	networks, err := c.api.NetworkList(ctx, client.NetworkListOptions{Filters: own})
	if err != nil {
		return translate(err)
	}
	var data client.VolumeListResult
	if volumes {
		if data, err = c.api.VolumeList(ctx, client.VolumeListOptions{Filters: own}); err != nil {
			return translate(err)
		}
	}
	if err := c.onlyOf(ctx, project, networks.Items, data.Items); err != nil {
		return err
	}

	// The volumes without a name have no label of the project. Docker only
	// deletes with a container the ones that it created for it, and not the
	// ones that came from the container of before.
	var unnamed []string
	for _, item := range slices.Concat(services, once) {
		for _, m := range item.Mounts {
			if volumes && m.Type == mount.TypeVolume && longID.MatchString(m.Name) {
				unnamed = append(unnamed, m.Name)
			}
		}
	}

	ctx, cancel := detached(ctx, 15*time.Minute)
	defer cancel()
	groups := append(inOrder(services), once)
	for _, group := range slices.Backward(groups) {
		err := together(group, func(item container.InspectResponse) error {
			if item.State.Running {
				// Deleting it goes on also if it does not stop well.
				_ = c.halt(ctx, item)
			}
			// The ones without a name go with the others.
			_, err := c.api.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: volumes})
			if err = translate(err); errors.Is(err, ErrNotFound) {
				return nil
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	for _, item := range networks.Items {
		if err := c.RemoveNetwork(ctx, item.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return &ResourceError{Kind: ResourceNetwork, Name: item.Name, Reason: err}
		}
	}
	for _, item := range data.Items {
		if err := c.RemoveVolume(ctx, item.Name, options); err != nil && !errors.Is(err, ErrNotFound) {
			return &ResourceError{Kind: ResourceVolume, Name: item.Name, Reason: err}
		}
	}
	for _, name := range unnamed {
		// A person can have given a volume a name like these. Docker marks the
		// ones that have none.
		if found, err := c.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{}); err == nil {
			if _, marked := found.Volume.Labels[anonymousVolume]; marked {
				// It stays if a container of somebody else uses it.
				_ = c.RemoveVolume(ctx, name, options)
			}
		}
	}
	return nil
}

// onlyOf fails if a container that is not of a project uses its networks or
// its volumes. Docker would refuse to delete them, after the containers are
// gone. The proxy of the panel is there for the project, and leaves with it.
func (c *Client) onlyOf(ctx context.Context, project string, networks []network.Summary, volumes []volume.Volume) error {
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return translate(err)
	}
	usedBy := func(names func(container.Summary) []string, name string) []string {
		var out []string
		for _, item := range list.Items {
			who := c.summaryOf(item).Name
			if item.Labels[composeProject] != project && slices.Contains(names(item), name) && (who != ProxyName || item.Labels[proxyLabel] == "") {
				out = append(out, who)
			}
		}
		slices.Sort(out)
		return out
	}
	for _, item := range networks {
		if users := usedBy(networksIn, item.Name); len(users) > 0 {
			return &ResourceError{Kind: ResourceNetwork, Name: item.Name, UsedBy: users, Reason: ErrResourceUsed}
		}
	}
	for _, item := range volumes {
		if users := usedBy(volumesIn, item.Name); len(users) > 0 {
			return &ResourceError{Kind: ResourceVolume, Name: item.Name, UsedBy: users, Reason: ErrResourceUsed}
		}
	}
	return nil
}
