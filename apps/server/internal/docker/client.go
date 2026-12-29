package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// Client is the Engine of a Docker daemon, through the official SDK.
type Client struct {
	api steady
	// self is the identifier of the container of the panel, or empty when
	// the panel does not run in one.
	self string
	// door is how the panel reaches the engine of another server, or nil for the
	// one of its own. The panel does not run there, unless somebody adds its own
	// server again.
	door Door

	// own has the volumes of the panel, or nil until somebody asks.
	ownMu sync.Mutex
	own   []string

	// changing has the containers that a request is replacing.
	changingMu sync.Mutex
	// sandboxesMu is for the networks of the sandboxes of Podman.
	sandboxesMu sync.Mutex
	changing    map[string]bool
	// reserved counts who needs that the name of an image stays as it is.
	reserved map[string]int
	// downloaded has the identifiers of the images that somebody who can give
	// access to the server downloaded, by their name.
	downloaded map[string]string
	// ports are the ones of ReservePorts.
	ports []uint16
	// copierTried is when it built the image of the copies again.
	copierTried time.Time
}

var _ Engine = (*Client)(nil)

// New connects to a Docker daemon. The host is an address such as
// "unix:///var/run/docker.sock". The connection is made on the first
// request, so this works while Docker is stopped.
//
// self is the identifier of the container of the panel, as SelfID returns
// it. The client refuses to change that container.
//
// It does not read the environment: the panel has its own setting for the
// address, and a stray DOCKER_HOST must not change where it connects.
func New(host, userAgent, self string) (*Client, error) {
	api, err := client.New(client.WithHost(host), client.WithUserAgent(userAgent))
	if err != nil {
		return nil, fmt.Errorf("docker: %w", err)
	}
	return newClient(api, self), nil
}

// Door is how the panel reaches the engine of another server. The package remote
// has them.
type Door interface {
	// DialDocker opens a connection to the socket of the engine, and Socket says
	// where it is in that server.
	DialDocker(ctx context.Context) (net.Conn, error)
	Socket() string
}

// NewRemote returns the Engine of another server.
func NewRemote(door Door, userAgent, self string) (*Client, error) {
	dialer, hook := limited(door.DialDocker)
	api, err := client.New(client.WithHost("unix://"+remote.Socket), dialer, hook, client.WithUserAgent(userAgent))
	if err != nil {
		return nil, fmt.Errorf("docker: %w", err)
	}
	c := newClient(api, self)
	c.door, c.api.kind.door = door, door
	return c, nil
}

func newClient(api *client.Client, self string) *Client {
	return &Client{api: steady{adapted{guarded{api}, &kind{}}}, self: self, changing: map[string]bool{}, reserved: map[string]int{}, downloaded: map[string]string{}}
}

// Close releases the connections to the daemon.
func (c *Client) Close() error { return c.api.Close() }

// translate turns an error of the SDK into one of the errors that the panel
// tells apart. The message of Docker stays in the error, for the log and for
// the user.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case remote.ProblemOf(err) != "":
		// Who shows it needs to know what happened to the server.
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	case client.IsErrConnectionFailed(err), errdefs.IsUnavailable(err), isSocketError(err):
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	text := err.Error()
	switch {
	// Docker reports these two as errors of different kinds, depending on
	// where it finds them.
	case nameTaken(err):
		return fmt.Errorf("%w: %v", ErrNameTaken, err)
	case strings.Contains(text, "port is already allocated"), strings.Contains(strings.ToLower(text), "address already in use"):
		return fmt.Errorf("%w: %v", ErrPortTaken, err)
	// The two ways that Podman has to publish a port without root.
	case strings.Contains(text, "cannot expose privileged port"), strings.Contains(text, "Failed to bind port") && strings.Contains(text, "Permission denied"):
		return fmt.Errorf("%w: %v", ErrPortNeedsRoot, err)
	// Podman says it as a failure of its own when the container goes away while it
	// looks at it.
	case errdefs.IsNotFound(err), strings.HasSuffix(text, ": no such container"), strings.HasSuffix(text, "container has already been removed"):
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	case errdefs.IsConflict(err), errdefs.IsAlreadyExists(err), errdefs.IsFailedPrecondition(err):
		return fmt.Errorf("%w: %v", ErrConflict, err)
	case errdefs.IsInvalidArgument(err):
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	case errdefs.IsUnauthorized(err):
		return fmt.Errorf("%w: %v", ErrDenied, err)
	case strings.HasPrefix(text, daemonPrefix):
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	return fmt.Errorf("docker: %w", err)
}

// nameTaken says whether an error is about a name that another container has, with
// the words of Docker or the ones of Podman.
func nameTaken(err error) bool {
	text := err.Error()
	return strings.Contains(text, "is already in use by container") || strings.Contains(text, "the container name ") && strings.Contains(text, "is already in use by ")
}

// daemonPrefix is what the SDK writes before what the daemon said.
const daemonPrefix = "Error response from daemon: "

// isSocketError recognizes the failures to reach the socket that the SDK
// does not classify, as a socket that the panel is not allowed to use. The
// same words in an answer of the daemon are about something else, as a
// registry that is down.
func isSocketError(err error) bool {
	text := err.Error()
	if strings.HasPrefix(text, daemonPrefix) {
		return false
	}
	return strings.Contains(text, "permission denied while trying to connect") ||
		strings.Contains(text, "connect: permission denied") ||
		strings.Contains(text, "connect: no such file or directory") ||
		strings.Contains(text, "connect: connection refused")
}

// Message returns what Docker said in an error, without the prefixes that
// the panel and the SDK add. The interface shows it next to its own text.
func Message(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	for _, known := range []error{ErrUnavailable, ErrNotFound, ErrConflict, ErrInvalid, ErrDenied, ErrFailed, ErrNameTaken, ErrPortTaken, ErrPortNeedsRoot, ErrImageMissing, ErrImageUnsure, ErrResourceChanged, ErrResourceMissing, ErrResourceUsed, ErrProxyConfig} {
		text = strings.TrimPrefix(text, known.Error()+": ")
	}
	text = strings.TrimPrefix(text, "docker: ")
	text = strings.TrimPrefix(text, daemonPrefix)
	return text
}

// Ping says whether the daemon answers.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.api.Ping(ctx, client.PingOptions{})
	return translate(err)
}

// Info describes the daemon and the server that it runs on.
func (c *Client) Info(ctx context.Context) (Info, error) {
	result, err := c.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return Info{}, translate(err)
	}
	version, err := c.api.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return Info{}, translate(err)
	}
	daemon := result.Info

	info := Info{
		ID:              daemon.ID,
		Name:            daemon.Name,
		Version:         version.Version,
		APIVersion:      version.APIVersion,
		MinAPIVersion:   version.MinAPIVersion,
		OperatingSystem: daemon.OperatingSystem,
		OSType:          daemon.OSType,
		Architecture:    daemon.Architecture,
		KernelVersion:   daemon.KernelVersion,
		CPUs:            daemon.NCPU,
		MemoryBytes:     daemon.MemTotal,
		StorageDriver:   daemon.Driver,
		LoggingDriver:   daemon.LoggingDriver,
		CgroupDriver:    daemon.CgroupDriver,
		CgroupVersion:   daemon.CgroupVersion,
		DefaultRuntime:  daemon.DefaultRuntime,
		RootDir:         daemon.DockerRootDir,
		SecurityOptions: slices.Clone(daemon.SecurityOptions),
		LiveRestore:     daemon.LiveRestoreEnabled,
		Experimental:    version.Experimental,
		Warnings:        slices.Clone(daemon.Warnings),
	}
	info.Rootless = slices.ContainsFunc(daemon.SecurityOptions, func(option string) bool {
		return option == "rootless" || strings.HasPrefix(option, "name=rootless")
	})
	if engineOf(version) == remote.EnginePodman {
		// Podman says another identifier each time that somebody asks.
		info.Podman, info.ID = true, "podman:"+daemon.Name+":"+daemon.DockerRootDir
	}
	if daemon.FirewallBackend != nil {
		info.FirewallBackend = daemon.FirewallBackend.Driver
	}
	for name := range daemon.Runtimes {
		info.Runtimes = append(info.Runtimes, name)
	}
	slices.Sort(info.Runtimes)
	for _, component := range version.Components {
		info.Components = append(info.Components, Component{Name: component.Name, Version: component.Version})
	}
	return info, nil
}

// Summary counts the resources of the daemon.
func (c *Client) Summary(ctx context.Context) (Summary, error) {
	result, err := c.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return Summary{}, translate(err)
	}
	images, err := c.api.images(ctx, result.Info.Images)
	if err != nil {
		return Summary{}, translate(err)
	}
	volumes, err := c.api.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return Summary{}, translate(err)
	}
	networks, err := c.api.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return Summary{}, translate(err)
	}
	return Summary{
		Containers:        result.Info.Containers,
		ContainersRunning: result.Info.ContainersRunning,
		ContainersPaused:  result.Info.ContainersPaused,
		ContainersStopped: result.Info.ContainersStopped,
		Images:            images,
		Volumes:           len(volumes.Items),
		Networks:          len(networks.Items),
	}, nil
}

// DiskUsage says how much space each kind of resource uses.
func (c *Client) DiskUsage(ctx context.Context) (DiskUsage, error) {
	result, err := c.api.DiskUsage(ctx, client.DiskUsageOptions{Containers: true, Images: true, BuildCache: true, Volumes: true})
	if err != nil {
		return DiskUsage{}, translate(err)
	}
	images, err := c.api.images(ctx, int(result.Images.TotalCount))
	if err != nil {
		return DiskUsage{}, translate(err)
	}
	return DiskUsage{
		// Podman counts there several times what the images share.
		Images:     Usage{Count: int64(images), Active: min(result.Images.ActiveCount, int64(images)), Size: result.Images.TotalSize, Reclaimable: min(result.Images.Reclaimable, result.Images.TotalSize)},
		Containers: Usage{Count: result.Containers.TotalCount, Active: result.Containers.ActiveCount, Size: result.Containers.TotalSize, Reclaimable: result.Containers.Reclaimable},
		Volumes:    Usage{Count: result.Volumes.TotalCount, Active: result.Volumes.ActiveCount, Size: result.Volumes.TotalSize, Reclaimable: result.Volumes.Reclaimable},
		BuildCache: Usage{Count: result.BuildCache.TotalCount, Active: result.BuildCache.ActiveCount, Size: result.BuildCache.TotalSize, Reclaimable: result.BuildCache.Reclaimable},
	}, nil
}

// Events follows what happens in the daemon until the context ends. Docker
// remembers its last events, so a moment in the past brings them back.
func (c *Client) Events(ctx context.Context, since time.Time) (<-chan Event, <-chan error) {
	options := client.EventsListOptions{}
	if !since.IsZero() {
		// Docker sends the events from a moment on, that moment included. Podman
		// is not that exact: it can leave out the first ones, or send again some
		// that are older. So it gets a moment before, and the loop leaves out
		// what is not new.
		from := since.Add(time.Nanosecond)
		if c.api.podman(ctx) {
			from = since.Add(-time.Second)
		}
		options.Since = from.UTC().Format(time.RFC3339Nano)
	}
	ctx, again := perMessage(ctx)
	result := c.api.Events(ctx, options)
	out := make(chan Event)
	failed := make(chan error, 1)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case err := <-result.Err:
				if err != nil && ctx.Err() == nil {
					failed <- translate(err)
				}
				return
			case message := <-result.Messages:
				again()
				event := eventOf(message)
				if c.api.podman(ctx) && (!eventLikeDocker(&event) || !event.Time.After(since)) {
					continue
				}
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

// eventOf keeps what the panel shows of an event. The other attributes of a
// container are its labels, which the panel does not need here.
func eventOf(message events.Message) Event {
	when := time.Unix(message.Time, 0)
	if message.TimeNano != 0 {
		when = time.Unix(0, message.TimeNano)
	}
	// Docker writes the command of an exec after its action, as
	// "exec_start: mysql -pSECRET". A command can hold a secret, and whoever
	// can see the events is not always allowed to see it.
	action := string(message.Action)
	if name, _, found := strings.Cut(action, ": "); found && strings.HasPrefix(name, "exec_") {
		action = name
	}
	return Event{
		Time:     when.UTC(),
		Type:     string(message.Type),
		Action:   action,
		ID:       message.Actor.ID,
		Name:     message.Actor.Attributes["name"],
		Image:    message.Actor.Attributes["image"],
		ExitCode: message.Actor.Attributes["exitCode"],
		Asked:    message.Type == events.ContainerEventType && action == "kill",
	}
}

// Prune deletes unused resources, in the order that frees the most: the
// stopped containers first, because they keep networks, volumes and images
// in use.
func (c *Client) Prune(ctx context.Context, options PruneOptions) (PruneReport, error) {
	var report PruneReport
	if options.Containers {
		result, err := c.api.ContainerPrune(ctx, client.ContainerPruneOptions{})
		if err != nil {
			return report, translate(err)
		}
		report.Containers = len(result.Report.ContainersDeleted)
		report.SpaceReclaimed += result.Report.SpaceReclaimed
	}
	if options.Networks {
		result, err := c.api.NetworkPrune(ctx, client.NetworkPruneOptions{})
		if err != nil {
			return report, translate(err)
		}
		report.Networks = len(result.Report.NetworksDeleted)
	}
	if options.Volumes {
		// Without All, Docker only deletes the volumes without a name.
		result, err := c.api.VolumePrune(ctx, client.VolumePruneOptions{All: true})
		if err != nil {
			return report, translate(err)
		}
		report.Volumes = len(result.Report.VolumesDeleted)
		report.SpaceReclaimed += result.Report.SpaceReclaimed
	}
	if options.Images != PruneImagesNone {
		// Docker deletes only the dangling images unless the filter says no.
		dangling := "true"
		if options.Images == PruneImagesUnused {
			dangling = "false"
		}
		// The report of Docker lists each name that it removed and each
		// layer that it deleted, and not always the images. So count the ones
		// of before that are not there anymore.
		before, err := c.api.ImageList(ctx, client.ImageListOptions{})
		if err != nil {
			return report, translate(err)
		}
		result, err := c.api.ImagePrune(ctx, client.ImagePruneOptions{Filters: make(client.Filters).Add("dangling", dangling)})
		if err != nil {
			return report, translate(err)
		}
		after, err := c.api.ImageList(ctx, client.ImageListOptions{})
		if err != nil {
			return report, translate(err)
		}
		left := map[string]bool{}
		for _, image := range after.Items {
			left[image.ID] = true
		}
		for _, image := range before.Items {
			if !left[image.ID] {
				report.Images++
			}
		}
		report.SpaceReclaimed += result.Report.SpaceReclaimed
	}
	if options.BuildCache {
		result, err := c.api.BuildCachePrune(ctx, client.BuildCachePruneOptions{All: true})
		if err != nil {
			return report, translate(err)
		}
		report.BuildCache = len(result.Report.CachesDeleted)
		report.SpaceReclaimed += result.Report.SpaceReclaimed
	}
	return report, nil
}
