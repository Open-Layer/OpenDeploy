package docker

import (
	"context"
	"fmt"
	"path"
	"strings"
	"unicode"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// guarded is the SDK, with the names that come from people checked.
//
// The SDK puts them in the path of its requests, and resolves the ".." that
// they have. So "../containers/web" in the place of an image would delete a
// container, without any of the rules of the panel about containers. These
// methods are the ones that receive a name. The rest of the package gives to
// the others the identifiers that Docker answered.
type guarded struct{ *client.Client }

// checkName refuses a name that would leave its place in a path. For the
// caller it is something that Docker does not have.
func checkName(name string) error {
	const place = "/place/"
	if name == "" || strings.ContainsFunc(name, unicode.IsControl) || path.Join(place, name) != place+name {
		return fmt.Errorf("there is nothing with the name %q: %w", name, errdefs.ErrNotFound)
	}
	return nil
}

func (g guarded) ContainerInspect(ctx context.Context, name string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	if err := checkName(name); err != nil {
		return client.ContainerInspectResult{}, err
	}
	result, err := g.Client.ContainerInspect(ctx, name, options)
	if found := result.Container; err == nil && (found.ID == "" || found.Config == nil || found.HostConfig == nil || found.State == nil || found.NetworkSettings == nil) {
		// Docker always answers the four. The rest of the package counts on it.
		return client.ContainerInspectResult{}, fmt.Errorf("the description of the container %q is not complete", name)
	}
	return result, err
}

func (g guarded) ImageInspect(ctx context.Context, name string, options ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	if err := checkName(name); err != nil {
		return client.ImageInspectResult{}, err
	}
	return g.Client.ImageInspect(ctx, name, options...)
}

func (g guarded) ImageHistory(ctx context.Context, name string, options ...client.ImageHistoryOption) (client.ImageHistoryResult, error) {
	if err := checkName(name); err != nil {
		return client.ImageHistoryResult{}, err
	}
	return g.Client.ImageHistory(ctx, name, options...)
}

func (g guarded) ImageTag(ctx context.Context, options client.ImageTagOptions) (client.ImageTagResult, error) {
	if err := checkName(options.Source); err != nil {
		return client.ImageTagResult{}, err
	}
	return g.Client.ImageTag(ctx, options)
}

func (g guarded) ImageRemove(ctx context.Context, name string, options client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	if err := checkName(name); err != nil {
		return client.ImageRemoveResult{}, err
	}
	return g.Client.ImageRemove(ctx, name, options)
}

func (g guarded) VolumeInspect(ctx context.Context, name string, options client.VolumeInspectOptions) (client.VolumeInspectResult, error) {
	if err := checkName(name); err != nil {
		return client.VolumeInspectResult{}, err
	}
	return g.Client.VolumeInspect(ctx, name, options)
}

func (g guarded) VolumeRemove(ctx context.Context, name string, options client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	if err := checkName(name); err != nil {
		return client.VolumeRemoveResult{}, err
	}
	return g.Client.VolumeRemove(ctx, name, options)
}

func (g guarded) NetworkInspect(ctx context.Context, name string, options client.NetworkInspectOptions) (client.NetworkInspectResult, error) {
	if err := checkName(name); err != nil {
		return client.NetworkInspectResult{}, err
	}
	return g.Client.NetworkInspect(ctx, name, options)
}

func (g guarded) NetworkRemove(ctx context.Context, name string, options client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	if err := checkName(name); err != nil {
		return client.NetworkRemoveResult{}, err
	}
	return g.Client.NetworkRemove(ctx, name, options)
}

func (g guarded) NetworkConnect(ctx context.Context, name string, options client.NetworkConnectOptions) (client.NetworkConnectResult, error) {
	if err := checkName(name); err != nil {
		return client.NetworkConnectResult{}, err
	}
	return g.Client.NetworkConnect(ctx, name, options)
}

func (g guarded) NetworkDisconnect(ctx context.Context, name string, options client.NetworkDisconnectOptions) (client.NetworkDisconnectResult, error) {
	if err := checkName(name); err != nil {
		return client.NetworkDisconnectResult{}, err
	}
	return g.Client.NetworkDisconnect(ctx, name, options)
}
