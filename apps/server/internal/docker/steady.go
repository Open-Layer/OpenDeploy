package docker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// steady is the SDK for the changes that must not stop in the middle.
//
// The connection to another server can be lost while Docker does something.
// Then nobody knows whether Docker did it: only the answer is missing. For who
// can wait, these methods ask again when the server is back, and take for good
// what Docker already did the first time. With the Docker of the server of the
// panel, that never happens.
type steady struct{ adapted }

// attempts is how many times something is asked again.
const attempts = 3

// again repeats something while the connection is lost, if the context can
// wait. repeated says that it was asked more than once.
func again[T any](ctx context.Context, ask func() (T, error)) (result T, repeated bool, err error) {
	result, err = ask()
	for range attempts {
		if remote.ProblemOf(err) == "" || !remote.Patient(ctx) || ctx.Err() != nil {
			break
		}
		repeated = true
		result, err = ask()
	}
	return result, repeated, err
}

// done says that an error only means that the first time already did it.
func done(repeated bool, err error, message string) bool {
	return repeated && err != nil && strings.Contains(err.Error(), message)
}

func (s steady) ContainerInspect(ctx context.Context, id string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	result, _, err := again(ctx, func() (client.ContainerInspectResult, error) { return s.adapted.ContainerInspect(ctx, id, options) })
	return result, err
}

func (s steady) ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	result, _, err := again(ctx, func() (client.ContainerListResult, error) { return s.adapted.ContainerList(ctx, options) })
	return result, err
}

func (s steady) ImageInspect(ctx context.Context, name string, options ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	result, _, err := again(ctx, func() (client.ImageInspectResult, error) { return s.adapted.ImageInspect(ctx, name, options...) })
	return result, err
}

func (s steady) NetworkList(ctx context.Context, options client.NetworkListOptions) (client.NetworkListResult, error) {
	result, _, err := again(ctx, func() (client.NetworkListResult, error) { return s.adapted.NetworkList(ctx, options) })
	return result, err
}

func (s steady) VolumeList(ctx context.Context, options client.VolumeListOptions) (client.VolumeListResult, error) {
	result, _, err := again(ctx, func() (client.VolumeListResult, error) { return s.adapted.VolumeList(ctx, options) })
	return result, err
}

func (s steady) VolumeInspect(ctx context.Context, name string, options client.VolumeInspectOptions) (client.VolumeInspectResult, error) {
	result, _, err := again(ctx, func() (client.VolumeInspectResult, error) { return s.adapted.VolumeInspect(ctx, name, options) })
	return result, err
}

func (s steady) NetworkInspect(ctx context.Context, name string, options client.NetworkInspectOptions) (client.NetworkInspectResult, error) {
	result, _, err := again(ctx, func() (client.NetworkInspectResult, error) { return s.adapted.NetworkInspect(ctx, name, options) })
	return result, err
}

func (s steady) Info(ctx context.Context, options client.InfoOptions) (client.SystemInfoResult, error) {
	result, _, err := again(ctx, func() (client.SystemInfoResult, error) { return s.adapted.Info(ctx, options) })
	return result, err
}

func (s steady) ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	result, repeated, err := again(ctx, func() (client.ContainerCreateResult, error) { return s.adapted.ContainerCreate(ctx, options) })
	if options.Name == "" || !repeated || err == nil || !nameTaken(err) {
		return result, err
	}
	found, failed := s.ContainerInspect(ctx, options.Name, client.ContainerInspectOptions{})
	if failed != nil || !sameCreation(found.Container, options.Config) {
		return result, err
	}
	return client.ContainerCreateResult{ID: found.Container.ID}, nil
}

// sameCreation says whether a container is the one that a request created: it
// never started, and it has what the request asked for.
func sameCreation(found container.InspectResponse, wanted *container.Config) bool {
	if found.State == nil || found.State.Status != container.StateCreated || found.Config == nil || wanted == nil || found.Config.Image != wanted.Image && found.Config.Image != shortName(wanted.Image) {
		return false
	}
	for name, value := range wanted.Labels {
		if found.Config.Labels[name] != value {
			return false
		}
	}
	return !slices.ContainsFunc(wanted.Env, func(variable string) bool { return !slices.Contains(found.Config.Env, variable) })
}

func (s steady) ContainerStart(ctx context.Context, id string, options client.ContainerStartOptions) (client.ContainerStartResult, error) {
	result, _, err := again(ctx, func() (client.ContainerStartResult, error) { return s.adapted.ContainerStart(ctx, id, options) })
	return result, err
}

func (s steady) ContainerStop(ctx context.Context, id string, options client.ContainerStopOptions) (client.ContainerStopResult, error) {
	result, _, err := again(ctx, func() (client.ContainerStopResult, error) { return s.adapted.ContainerStop(ctx, id, options) })
	return result, err
}

func (s steady) ContainerRestart(ctx context.Context, id string, options client.ContainerRestartOptions) (client.ContainerRestartResult, error) {
	result, _, err := again(ctx, func() (client.ContainerRestartResult, error) { return s.adapted.ContainerRestart(ctx, id, options) })
	return result, err
}

func (s steady) ContainerUnpause(ctx context.Context, id string, options client.ContainerUnpauseOptions) (client.ContainerUnpauseResult, error) {
	result, repeated, err := again(ctx, func() (client.ContainerUnpauseResult, error) { return s.adapted.ContainerUnpause(ctx, id, options) })
	if done(repeated, err, "is not paused") {
		return result, nil
	}
	return result, err
}

func (s steady) ContainerRename(ctx context.Context, id string, options client.ContainerRenameOptions) (client.ContainerRenameResult, error) {
	result, repeated, err := again(ctx, func() (client.ContainerRenameResult, error) { return s.adapted.ContainerRename(ctx, id, options) })
	if !repeated || err == nil {
		return result, err
	}
	// Docker refuses to give a container the name that it has.
	if found, failed := s.ContainerInspect(ctx, id, client.ContainerInspectOptions{}); failed == nil && strings.TrimPrefix(found.Container.Name, "/") == options.NewName {
		return result, nil
	}
	return result, err
}

func (s steady) ContainerRemove(ctx context.Context, id string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	result, repeated, err := again(ctx, func() (client.ContainerRemoveResult, error) { return s.adapted.ContainerRemove(ctx, id, options) })
	if repeated && errdefs.IsNotFound(err) {
		return result, nil
	}
	return result, err
}

func (s steady) ContainerUpdate(ctx context.Context, id string, options client.ContainerUpdateOptions) (client.ContainerUpdateResult, error) {
	result, _, err := again(ctx, func() (client.ContainerUpdateResult, error) { return s.adapted.ContainerUpdate(ctx, id, options) })
	return result, err
}

func (s steady) CopyToContainer(ctx context.Context, id string, options client.CopyToContainerOptions) (client.CopyToContainerResult, error) {
	content, err := io.ReadAll(options.Content)
	if err != nil {
		return client.CopyToContainerResult{}, fmt.Errorf("docker: read the files: %w", err)
	}
	result, _, err := again(ctx, func() (client.CopyToContainerResult, error) {
		options.Content = bytes.NewReader(content)
		return s.adapted.CopyToContainer(ctx, id, options)
	})
	return result, err
}

func (s steady) NetworkConnect(ctx context.Context, name string, options client.NetworkConnectOptions) (client.NetworkConnectResult, error) {
	result, repeated, err := again(ctx, func() (client.NetworkConnectResult, error) { return s.adapted.NetworkConnect(ctx, name, options) })
	if done(repeated, err, "already exists in network") {
		return result, nil
	}
	return result, err
}

func (s steady) NetworkCreate(ctx context.Context, name string, options client.NetworkCreateOptions) (client.NetworkCreateResult, error) {
	result, repeated, err := again(ctx, func() (client.NetworkCreateResult, error) { return s.adapted.NetworkCreate(ctx, name, options) })
	if !done(repeated, err, "already exists") {
		return result, err
	}
	list, failed := s.NetworkList(ctx, client.NetworkListOptions{Filters: make(client.Filters).Add("name", name)})
	if failed != nil {
		return result, err
	}
	for _, found := range list.Items {
		if found.Name != name || found.Driver != options.Driver {
			continue
		}
		for label, value := range options.Labels {
			if found.Labels[label] != value {
				return result, err
			}
		}
		return client.NetworkCreateResult{ID: found.ID}, nil
	}
	return result, err
}

func (s steady) NetworkRemove(ctx context.Context, name string, options client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	result, repeated, err := again(ctx, func() (client.NetworkRemoveResult, error) { return s.adapted.NetworkRemove(ctx, name, options) })
	if repeated && errdefs.IsNotFound(err) {
		return result, nil
	}
	return result, err
}

func (s steady) VolumeCreate(ctx context.Context, options client.VolumeCreateOptions) (client.VolumeCreateResult, error) {
	// Docker returns the volume that exists when it is the same one.
	result, _, err := again(ctx, func() (client.VolumeCreateResult, error) { return s.adapted.VolumeCreate(ctx, options) })
	return result, err
}

func (s steady) VolumeRemove(ctx context.Context, name string, options client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	result, repeated, err := again(ctx, func() (client.VolumeRemoveResult, error) { return s.adapted.VolumeRemove(ctx, name, options) })
	if repeated && errdefs.IsNotFound(err) {
		return result, nil
	}
	return result, err
}
