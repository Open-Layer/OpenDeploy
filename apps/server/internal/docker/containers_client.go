package docker

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// The labels that Docker Compose gives to its containers.
const (
	composeProject = "com.docker.compose.project"
	composeService = "com.docker.compose.service"
)

// Containers lists every container, also the stopped ones.
func (c *Client) Containers(ctx context.Context) ([]ContainerSummary, error) {
	result, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, translate(err)
	}
	more, err := c.onlyPodman(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ContainerSummary, 0, len(result.Items))
	for _, item := range result.Items {
		summary := c.summaryOf(item)
		if own, found := more[item.ID]; found {
			summary.Pod, summary.Health = own.PodName, own.Status
		}
		out = append(out, summary)
	}
	slices.SortFunc(out, func(a, b ContainerSummary) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func (c *Client) summaryOf(item container.Summary) ContainerSummary {
	summary := ContainerSummary{
		ID:      item.ID,
		Image:   item.Image,
		ImageID: item.ImageID,
		State:   string(item.State),
		Status:  item.Status,
		Created: time.Unix(item.Created, 0).UTC(),
		Project: item.Labels[composeProject],
		Service: item.Labels[composeService],
		Self:    c.isSelf(item.ID),
		Name:    ownName(item.Names),
	}
	if code := exitCode.FindStringSubmatch(item.Status); code != nil {
		summary.ExitCode, _ = strconv.Atoi(code[1])
	}
	if item.Health != nil {
		summary.Health = healthOf(item.Health.Status)
	}
	for _, port := range item.Ports {
		summary.Ports = append(summary.Ports, PublishedPort{
			HostIP: hostIP(port.IP), HostPort: port.PublicPort, ContainerPort: port.PrivatePort, Protocol: port.Type,
		})
	}
	summary.Ports = sortedPorts(summary.Ports)
	if item.NetworkSettings != nil {
		summary.Networks = slices.Sorted(maps.Keys(item.NetworkSettings.Networks))
	}
	return summary
}

// exitCode is the one in the text about a container that ended, as "Exited (137)
// 3 minutes ago". The list has it nowhere else.
var exitCode = regexp.MustCompile(`^Exited \((-?\d{1,9})\)`)

// ownName is the name of a container. One that others link to has more, as
// "/web/db": the one without another slash is its own.
func ownName(names []string) string {
	for _, name := range names {
		if own := strings.TrimPrefix(name, "/"); !strings.Contains(own, "/") {
			return own
		}
	}
	return ""
}

func healthOf(status container.HealthStatus) string {
	if status == container.NoHealthcheck {
		return ""
	}
	return string(status)
}

// Container describes a container.
func (c *Client) Container(ctx context.Context, id string) (Container, error) {
	result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return Container{}, translate(err)
	}
	inspected := result.Container
	image, err := c.imageDefaults(ctx, inspected.Image)
	if err != nil && !errors.Is(err, ErrImageMissing) {
		return Container{}, err
	}
	base := baselineOf(inspected, image)

	out := Container{
		ID:           inspected.ID,
		Name:         base.spec.Name,
		RestartCount: inspected.RestartCount,
		Created:      parseTime(inspected.Created),
		ImageID:      inspected.Image,
		Platform:     inspected.Platform,
		LogDriver:    base.host.LogConfig.Type,
		AutoRemove:   base.host.AutoRemove,
		Spec:         base.spec,
		Project:      base.config.Labels[composeProject],
		Service:      base.config.Labels[composeService],
		Self:         c.isSelf(inspected.ID),
	}
	_, out.OfBuild = base.config.Labels[buildLabel]
	if state := inspected.State; state != nil {
		out.State = string(state.Status)
		out.ExitCode = state.ExitCode
		out.Error = state.Error
		out.OutOfMemory = state.OOMKilled
		out.StartedAt = parseTime(state.StartedAt)
		out.FinishedAt = parseTime(state.FinishedAt)
		if state.Health != nil {
			out.Health = healthOf(state.Health.Status)
		}
	}
	for _, entry := range image.env {
		name, value, _ := strings.Cut(entry, "=")
		out.ImageEnv = append(out.ImageEnv, EnvVar{Name: name, Value: value})
	}
	if settings := inspected.NetworkSettings; settings != nil {
		out.Ports = boundPorts(settings.Ports)
		for _, name := range slices.Sorted(maps.Keys(settings.Networks)) {
			endpoint := settings.Networks[name]
			if endpoint == nil {
				continue
			}
			out.Networks = append(out.Networks, ContainerNetwork{
				Name:       name,
				ID:         endpoint.NetworkID,
				IPAddress:  addressOf(endpoint.IPAddress),
				IPv6:       addressOf(endpoint.GlobalIPv6Address),
				Gateway:    addressOf(endpoint.Gateway),
				MACAddress: endpoint.MacAddress.String(),
				Aliases:    endpointOf(endpoint, inspected.ID).Aliases,
			})
		}
	}
	for _, m := range inspected.Mounts {
		out.Mounts = append(out.Mounts, ContainerMount{
			Type: string(m.Type), Name: m.Name, Source: m.Source, Target: m.Destination, Driver: m.Driver, ReadOnly: !m.RW,
		})
	}
	slices.SortFunc(out.Mounts, func(a, b ContainerMount) int { return cmp.Compare(a.Target, b.Target) })

	if out.HostAccess, err = c.hostAccess(ctx, inspected.ID, &base.host); err != nil {
		return Container{}, err
	}
	more, err := c.onlyPodman(ctx)
	if err != nil {
		return Container{}, err
	}
	out.Pod = more[inspected.ID].PodName
	if out.State == StateExited {
		if out.StoppedByUser, err = c.stoppedByUser(ctx, inspected.ID); err != nil {
			return Container{}, err
		}
		if c.api.podman(ctx) && startsAgain(out, time.Now()) {
			out.State = StateRestarting
		}
	}
	return out, nil
}

func addressOf(address netip.Addr) string {
	if !address.IsValid() {
		return ""
	}
	return address.String()
}

// parseTime reads a moment of the engine. It writes the year 1 for something
// that never happened.
func parseTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.Year() <= 1 {
		return time.Time{}
	}
	return parsed.UTC()
}

// imageDefaults returns what containers take from an image. The error is
// ErrImageMissing when the engine does not have the image.
func (c *Client) imageDefaults(ctx context.Context, reference string) (imageDefaults, error) {
	result, err := c.api.ImageInspect(ctx, reference)
	if err != nil {
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			return imageDefaults{}, fmt.Errorf("%w: %s", ErrImageMissing, reference)
		}
		return imageDefaults{}, err
	}
	config := result.Config
	if config == nil {
		return imageDefaults{id: result.ID}, nil
	}
	return imageDefaults{
		id:         result.ID,
		entrypoint: config.Entrypoint,
		command:    config.Cmd,
		env:        config.Env,
		labels:     config.Labels,
		workingDir: config.WorkingDir,
		user:       config.User,
		stopSignal: config.StopSignal,
		volumes:    config.Volumes,
		ports:      config.ExposedPorts,
		health:     config.Healthcheck,
		shell:      config.Shell,
		onBuild:    config.OnBuild,
	}, nil
}

// InspectContainer returns the description of a container as Docker writes
// it.
func (c *Client) InspectContainer(ctx context.Context, id string) (json.RawMessage, error) {
	result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return nil, translate(err)
	}
	return bytes.Clone(result.Raw), nil
}

// ours finds a container that a request wants to change. It refuses the one
// of the panel.
func (c *Client) ours(ctx context.Context, id string) (container.InspectResponse, error) {
	result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return container.InspectResponse{}, translate(err)
	}
	if c.isSelf(result.Container.ID) {
		return container.InspectResponse{}, ErrSelf
	}
	return result.Container, nil
}

// ControlContainer starts, stops or pauses a container.
func (c *Client) ControlContainer(ctx context.Context, id string, action Action, options ChangeOptions) error {
	target, err := c.ours(ctx, id)
	if err != nil {
		return err
	}
	if (action == ActionStop || action == ActionKill) && endsWithItself(target) {
		if err := c.deletable(ctx, options, target); err != nil {
			return err
		}
	}
	switch {
	case !options.AllowHostAccess && isCopierNamed(target.Name, target.Config.Labels):
		// A restoration that somebody cuts leaves its applications stopped.
		return &HostAccessError{Reasons: []string{HostPanel}}
	case action == ActionStart || action == ActionRestart:
		if err := c.startable(options, target); err != nil {
			return err
		}
	case action != ActionUnpause && !options.AllowHostAccess && isProxy(target):
		// Without the proxy, its ports are for whoever is first.
		return &HostAccessError{Reasons: []string{HostPanel}}
	}
	// From here on use the identifier: the name can change hands.
	id = target.ID
	switch action {
	case ActionStart:
		_, err = c.api.ContainerStart(ctx, id, client.ContainerStartOptions{})
	case ActionStop:
		_, err = c.api.ContainerStop(ctx, id, client.ContainerStopOptions{})
	case ActionRestart:
		_, err = c.api.ContainerRestart(ctx, id, client.ContainerRestartOptions{})
	case ActionPause:
		_, err = c.api.ContainerPause(ctx, id, client.ContainerPauseOptions{})
	case ActionUnpause:
		_, err = c.api.ContainerUnpause(ctx, id, client.ContainerUnpauseOptions{})
	case ActionKill:
		_, err = c.api.ContainerKill(ctx, id, client.ContainerKillOptions{})
	default:
		return fmt.Errorf("%w: unknown action %q", ErrInvalid, action)
	}
	return translate(err)
}

// RemoveContainer deletes a container.
func (c *Client) RemoveContainer(ctx context.Context, id string, options RemoveOptions) error {
	target, err := c.ours(ctx, id)
	if err != nil {
		return err
	}
	if err := c.deletable(ctx, ChangeOptions{AllowHostAccess: options.AllowHostAccess}, target); err != nil {
		return err
	}
	_, err = c.api.ContainerRemove(ctx, target.ID, client.ContainerRemoveOptions{Force: options.Force, RemoveVolumes: options.Volumes})
	return translate(err)
}

// allowed fails when a configuration gives access to the server and the
// change does not allow it. The identifier is empty for a new container.
func (c *Client) allowed(ctx context.Context, id string, host *container.HostConfig, options ChangeOptions) error {
	if options.AllowHostAccess {
		return nil
	}
	reasons, err := c.hostAccess(ctx, id, host)
	if err != nil {
		return err
	}
	if len(reasons) > 0 {
		return &HostAccessError{Reasons: reasons}
	}
	return nil
}

// startsFrom returns the image of a new container. One with access to the server
// cannot start from what somebody without that access left there with its name.
// release ends the protection of the name.
func (c *Client) startsFrom(ctx context.Context, reference string, host *container.HostConfig) (image imageDefaults, release func(), err error) {
	reasons, err := c.hostAccess(ctx, "", host)
	if err != nil {
		return imageDefaults{}, nil, err
	}
	release = c.ReserveImages([]string{reference})
	image, err = c.imageDefaults(ctx, reference)
	if err == nil && len(reasons) > 0 {
		sure := false
		if sure, err = c.isSure(ctx, reference, image.id); err == nil && !sure {
			err = fmt.Errorf("%w: %s", ErrImageUnsure, reference)
		}
	}
	if err != nil {
		release()
		return imageDefaults{}, nil, err
	}
	return image, release, nil
}

// CreateContainer creates a container and starts it. A container that cannot
// start is deleted again, so the person can correct it and use the same name.
func (c *Client) CreateContainer(ctx context.Context, spec ContainerSpec, options ChangeOptions) (ContainerChange, error) {
	spec = normal(spec)
	plan, err := newBaseline().build(spec)
	if err != nil {
		return ContainerChange{}, err
	}
	if err := c.pin(ctx, plan.host); err != nil {
		return ContainerChange{}, err
	}
	if err := c.allowed(ctx, "", plan.host, options); err != nil {
		return ContainerChange{}, err
	}
	if err := c.awayFromProxy(ctx, plan, options); err != nil {
		return ContainerChange{}, err
	}
	if err := joinsStack(spec.Labels, nil, options); err != nil {
		return ContainerChange{}, err
	}
	image, release, err := c.startsFrom(ctx, spec.Image, plan.host)
	if err != nil {
		return ContainerChange{}, err
	}
	defer release()
	plan.config.Labels = withoutStackOf(image.labels, plan.config.Labels, nil)

	// From here on a person that closes the page must not leave the work
	// half done.
	ctx, cancel := detached(ctx, time.Minute)
	defer cancel()
	change, err := c.create(ctx, plan)
	if err != nil {
		return ContainerChange{}, err
	}
	if _, err := c.api.ContainerStart(ctx, change.ID, client.ContainerStartOptions{}); err != nil {
		c.discard(ctx, change.ID)
		return ContainerChange{}, translate(err)
	}
	return change, nil
}

// serverPatience is how long a change waits for a server whose connection was
// lost in the middle, to finish or to leave things as they were.
var serverPatience = time.Minute

// detached returns a context that does not end when the request does, with a
// limit of its own. It is for a change that must not stop in the middle, so it
// also waits for a server that is not connected for a moment.
func detached(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(remote.WithPatience(context.WithoutCancel(ctx), serverPatience), limit)
}

// create creates a container with all its networks, and does not start it. If
// something fails, nothing of it stays.
func (c *Client) create(ctx context.Context, plan blueprint) (ContainerChange, error) {
	created, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: plan.name, Config: plan.config, HostConfig: plan.host, NetworkingConfig: plan.main,
	})
	if err != nil {
		err = translate(err)
		if errors.Is(err, ErrNotFound) && strings.Contains(strings.ToLower(err.Error()), "no such image") {
			err = fmt.Errorf("%w: %s", ErrImageMissing, plan.config.Image)
		}
		return ContainerChange{}, err
	}
	if err := onlyItsLabels(ctx, c.api, created.ID, plan.config.Labels); err != nil {
		c.discard(ctx, created.ID)
		return ContainerChange{}, err
	}
	for _, name := range slices.Sorted(maps.Keys(plan.others)) {
		_, err := c.api.NetworkConnect(ctx, name, client.NetworkConnectOptions{Container: created.ID, EndpointConfig: plan.others[name]})
		if err != nil {
			c.discard(ctx, created.ID)
			return ContainerChange{}, translate(err)
		}
	}
	return ContainerChange{ID: created.ID, Recreated: true, Warnings: created.Warnings}, nil
}

// discard deletes a container that a change created and does not need. Its
// volumes without a name go with it: they are as new as the container.
func (c *Client) discard(ctx context.Context, id string) {
	_, _ = c.api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
}

// lock reserves a container for a change, so two changes never replace the
// same one at once.
func (c *Client) lock(id string) (unlock func(), ok bool) {
	c.changingMu.Lock()
	defer c.changingMu.Unlock()
	if c.changing[id] {
		return nil, false
	}
	c.changing[id] = true
	return func() {
		c.changingMu.Lock()
		defer c.changingMu.Unlock()
		delete(c.changing, id)
	}, true
}

// ReplaceContainer changes a container. The engine can rename one and change
// its limits and its restart policy. Everything else needs a new container.
func (c *Client) ReplaceContainer(ctx context.Context, id string, spec ContainerSpec, options ChangeOptions) (ContainerChange, error) {
	old, err := c.ours(ctx, id)
	if err != nil {
		return ContainerChange{}, err
	}
	unlock, ok := c.lock(old.ID)
	if !ok {
		return ContainerChange{}, ErrBusy
	}
	defer unlock()
	// With another name it would be a container as any other, and the code that
	// somebody tries in it would be next to the applications.
	if !options.AllowHostAccess && IsSandbox(strings.TrimPrefix(old.Name, "/")) {
		return ContainerChange{}, &HostAccessError{Reasons: []string{HostPanel}}
	}

	image, err := c.imageDefaults(ctx, old.Image)
	if err != nil && !errors.Is(err, ErrImageMissing) {
		return ContainerChange{}, err
	}
	base := baselineOf(old, image)
	spec = normal(spec)
	plan, err := base.build(spec)
	if err != nil {
		return ContainerChange{}, err
	}
	if err := c.pin(ctx, plan.host); err != nil {
		return ContainerChange{}, err
	}
	// Whoever cannot give a container access to the server cannot change one
	// that has it either, whatever the change is.
	if err := c.allowed(ctx, old.ID, &base.host, options); err != nil {
		return ContainerChange{}, err
	}
	if err := c.allowed(ctx, "", plan.host, options); err != nil {
		return ContainerChange{}, err
	}
	if err := c.awayFromProxy(ctx, plan, options); err != nil {
		return ContainerChange{}, err
	}
	if err := joinsStack(spec.Labels, old.Config.Labels, options); err != nil {
		return ContainerChange{}, err
	}

	if !options.Recreate {
		if sameSpec(base.spec, spec) {
			return ContainerChange{ID: old.ID}, nil
		}
		if update, ok := updateInPlace(base, spec); ok {
			return c.updateContainer(ctx, old, base.spec, spec, update)
		}
	}
	more, err := c.onlyPodman(ctx)
	if err != nil {
		return ContainerChange{}, err
	}
	if pod := more[old.ID].PodName; pod != "" {
		return ContainerChange{}, fmt.Errorf("%w: %s", ErrInPod, pod)
	}
	next, release, err := c.startsFrom(ctx, spec.Image, plan.host)
	if err != nil {
		return ContainerChange{}, err
	}
	defer release()
	plan.config.Labels = withoutStackOf(next.labels, plan.config.Labels, old.Config.Labels)
	return c.recreate(ctx, old, plan)
}

// updateInPlace says whether the engine can apply a change to the container
// that exists, and with which options.
func updateInPlace(base baseline, spec ContainerSpec) (client.ContainerUpdateOptions, bool) {
	same := spec
	same.Name, same.RestartPolicy, same.MaxRetries = base.spec.Name, base.spec.RestartPolicy, base.spec.MaxRetries
	same.MemoryBytes, same.CPUs = base.spec.MemoryBytes, base.spec.CPUs
	if !sameSpec(base.spec, same) {
		return client.ContainerUpdateOptions{}, false
	}

	var update client.ContainerUpdateOptions
	if spec.RestartPolicy != base.spec.RestartPolicy || spec.MaxRetries != base.spec.MaxRetries {
		if base.host.AutoRemove {
			// The engine only says no to this one.
			return client.ContainerUpdateOptions{}, false
		}
		update.RestartPolicy = &container.RestartPolicy{Name: container.RestartPolicyMode(spec.RestartPolicy), MaximumRetryCount: spec.MaxRetries}
	}
	resources := container.Resources{}
	if spec.MemoryBytes != base.spec.MemoryBytes {
		if spec.MemoryBytes == 0 {
			// Zero means "as it was" here, so a limit cannot be taken away.
			return client.ContainerUpdateOptions{}, false
		}
		resources.Memory = spec.MemoryBytes
		resources.MemorySwap = swapLimit(base.host.Resources, spec.MemoryBytes)
		update.Resources = &resources
	}
	if spec.CPUs != base.spec.CPUs {
		if spec.CPUs == 0 || base.host.CPUQuota != 0 || base.host.CPUPeriod != 0 {
			return client.ContainerUpdateOptions{}, false
		}
		resources.NanoCPUs = nanoCPUs(spec.CPUs)
		update.Resources = &resources
	}
	return update, true
}

func (c *Client) updateContainer(ctx context.Context, old container.InspectResponse, before, after ContainerSpec, update client.ContainerUpdateOptions) (ContainerChange, error) {
	ctx, cancel := detached(ctx, time.Minute)
	defer cancel()
	change := ContainerChange{ID: old.ID}
	if update.Resources != nil || update.RestartPolicy != nil {
		result, err := c.api.ContainerUpdate(ctx, old.ID, update)
		if err != nil {
			return ContainerChange{}, translate(err)
		}
		change.Warnings = result.Warnings
	}
	if before.Name != after.Name {
		if _, err := c.api.ContainerRename(ctx, old.ID, client.ContainerRenameOptions{NewName: after.Name}); err != nil {
			return ContainerChange{}, translate(err)
		}
	}
	return change, nil
}

// How long a new container has to stay up before the old one is deleted. The
// tests make it shorter.
var (
	settleTime = 4 * time.Second
	settleStep = 250 * time.Millisecond
)

// swapping says how to put a container in the place of another. Its zero value
// is for a container that a person edits.
type swapping struct {
	// start starts the new container also when the old one did not run.
	start bool
	// prepare does something to the new container before it starts.
	prepare func(ctx context.Context, id string) error
	// ready says whether the new container works. Without it, the container
	// only has to stay up for a moment.
	ready func(ctx context.Context, id string) error
	// wait is how long ready can take.
	wait time.Duration
}

// recreate replaces a container that a person edits.
func (c *Client) recreate(ctx context.Context, old container.InspectResponse, plan blueprint) (ContainerChange, error) {
	return c.swap(ctx, old, plan, swapping{})
}

// swap puts a new container in the place of another. The old one waits with
// another name until the new one works. If it does not, the old one comes back
// as it was.
func (c *Client) swap(ctx context.Context, old container.InspectResponse, plan blueprint, how swapping) (change ContainerChange, err error) {
	ready := how.ready
	if ready == nil {
		ready = c.settle
	}
	wasRunning, wasPaused := false, false
	stopLimit := 10 * time.Second
	if old.State != nil {
		wasRunning = old.State.Running || old.State.Restarting
		wasPaused = old.State.Paused
	}
	if old.HostConfig != nil && old.HostConfig.AutoRemove && wasRunning {
		return ContainerChange{}, ErrAutoRemove
	}
	if old.Config != nil && old.Config.StopTimeout != nil && *old.Config.StopTimeout > 0 {
		stopLimit = time.Duration(*old.Config.StopTimeout) * time.Second
	}

	ctx, cancel := detached(ctx, stopLimit+how.wait+90*time.Second)
	defer cancel()

	name := strings.TrimPrefix(old.Name, "/")
	parked := name + "-previous-" + randomSuffix()
	if _, err := c.api.ContainerRename(ctx, old.ID, client.ContainerRenameOptions{NewName: parked}); err != nil {
		return ContainerChange{}, translate(err)
	}

	// back returns to the old container.
	back := func(created string, reason error) error {
		if created != "" {
			c.discard(ctx, created)
		}
		if _, err := c.api.ContainerRename(ctx, old.ID, client.ContainerRenameOptions{NewName: name}); err != nil {
			return &RollbackError{Reason: reason, Container: parked, Problem: Message(translate(err))}
		}
		if !wasRunning {
			return reason
		}
		// It may still run, if the change failed before stopping it. Then
		// this does nothing.
		if _, err := c.api.ContainerStart(ctx, old.ID, client.ContainerStartOptions{}); err != nil {
			return &RollbackError{Reason: reason, Container: name, Problem: Message(translate(err))}
		}
		if wasPaused {
			_, _ = c.api.ContainerPause(ctx, old.ID, client.ContainerPauseOptions{})
		}
		return reason
	}

	change, err = c.create(ctx, plan)
	if err != nil {
		return ContainerChange{}, back("", err)
	}
	if how.prepare != nil {
		if err := how.prepare(ctx, change.ID); err != nil {
			return ContainerChange{}, back(change.ID, err)
		}
	}
	if wasRunning {
		if wasPaused {
			// A paused container cannot end by itself.
			if _, err := c.api.ContainerUnpause(ctx, old.ID, client.ContainerUnpauseOptions{}); err != nil {
				return ContainerChange{}, back(change.ID, translate(err))
			}
		}
		// The old one frees its ports, its addresses and its volumes first.
		if _, err := c.api.ContainerStop(ctx, old.ID, client.ContainerStopOptions{}); err != nil {
			return ContainerChange{}, back(change.ID, translate(err))
		}
	}
	if wasRunning || how.start {
		if _, err := c.api.ContainerStart(ctx, change.ID, client.ContainerStartOptions{}); err != nil {
			return ContainerChange{}, back(change.ID, translate(err))
		}
		if err := ready(ctx, change.ID); err != nil {
			return ContainerChange{}, back(change.ID, err)
		}
		if wasPaused && !how.start {
			_, _ = c.api.ContainerPause(ctx, change.ID, client.ContainerPauseOptions{})
		}
	}

	// The volumes stay: the new container uses them.
	if _, err := c.api.ContainerRemove(ctx, old.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
		change.Warnings = append(change.Warnings, fmt.Sprintf("the previous container is still there, with the name %s: %s", parked, Message(translate(err))))
	}
	return change, nil
}

// settle waits for a moment and fails if a container that just started ends
// with an error meanwhile.
func (c *Client) settle(ctx context.Context, id string) error {
	deadline := time.Now().Add(settleTime)
	for {
		result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return translate(err)
		}
		if state := result.Container.State; state != nil {
			switch {
			case state.Restarting, !state.Running && state.ExitCode != 0:
				return &StartError{ExitCode: state.ExitCode, Output: c.lastOutput(ctx, id)}
			case !state.Running:
				// It did its work and ended well.
				return nil
			}
		}
		if !time.Now().Before(deadline) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(settleStep):
		}
	}
}

// lastOutput returns the end of what a container wrote.
func (c *Client) lastOutput(ctx context.Context, id string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var lines []string
	_ = c.readLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Tail: "20"}, func(batch []LogLine) error {
		for _, line := range batch {
			lines = append(lines, line.Text)
		}
		return nil
	})
	return strings.Join(lines, "\n")
}

// shortHash makes a short name out of a text.
func shortHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6])
}

func randomSuffix() string {
	var random [3]byte
	_, _ = rand.Read(random[:])
	return hex.EncodeToString(random[:])
}
