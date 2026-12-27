package docker

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// hostAccess lists what gives a container access to the server. It looks at
// the final configuration, and not at what a person asked for, so it also sees
// the options that another tool set.
//
// This decides who can create, replace or open a terminal in a container. An
// option that is not known to be safe counts as one that gives access.
func (c *Client) hostAccess(ctx context.Context, host *container.HostConfig) ([]string, error) {
	reasons, volumes, err := c.ownAccess(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(reasons) == 0 && len(volumes) > 0 {
		shared, err := c.sharesVolume(ctx, volumes)
		if err != nil {
			return nil, err
		}
		if shared {
			reasons = []string{HostShared}
		}
	}
	return reasons, nil
}

// sharesVolume says whether a container with access to the server uses one of
// these volumes.
func (c *Client) sharesVolume(ctx context.Context, volumes []string) (bool, error) {
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return false, translate(err)
	}
	for _, item := range list.Items {
		if !slices.ContainsFunc(item.Mounts, func(m container.MountPoint) bool {
			return m.Type == mount.TypeVolume && slices.Contains(volumes, m.Name)
		}) {
			continue
		}
		result, err := c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) || (err == nil && result.Container.HostConfig == nil) {
			continue
		}
		if err != nil {
			return false, err
		}
		reasons, _, err := c.ownAccess(ctx, result.Container.HostConfig)
		if err != nil {
			return false, err
		}
		if len(reasons) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// ownAccess lists the options of a container that give it access to the
// server, and the names of its volumes.
func (c *Client) ownAccess(ctx context.Context, host *container.HostConfig) (reasons, volumes []string, err error) {
	add := func(reason string, found bool) {
		if found && !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}

	add(HostPrivileged, host.Privileged)
	add(HostUTS, host.UTSMode.IsHost())
	add(HostUsers, host.UsernsMode.IsHost())
	add(HostCgroups, host.CgroupnsMode.IsHost())
	add(HostDevices, len(host.Devices) > 0 || len(host.DeviceRequests) > 0 || len(host.DeviceCgroupRules) > 0)
	add(HostCapabilities, len(host.CapAdd) > 0)
	add(HostProfiles, changesProfiles(host))

	// The volumes and the paths of another container, whatever they are.
	add(HostPaths, len(host.VolumesFrom) > 0)

	for _, bind := range host.Binds {
		source, _, _ := strings.Cut(bind, ":")
		if isVolumeName(source) {
			volumes = append(volumes, source)
		} else {
			add(HostPaths, true)
		}
	}
	for _, m := range host.Mounts {
		switch m.Type {
		case mount.TypeVolume:
			if m.Source != "" {
				volumes = append(volumes, m.Source)
			}
			// The mount can create its volume, with options.
			if m.VolumeOptions != nil && m.VolumeOptions.DriverConfig != nil {
				add(HostVolume, onHost(m.VolumeOptions.DriverConfig.Name, m.VolumeOptions.DriverConfig.Options))
			}
		case mount.TypeTmpfs, mount.TypeImage:
			// They only hold what the container or an image has.
		default:
			add(HostPaths, true)
		}
	}

	for _, name := range volumes {
		result, err := c.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			// The engine creates it empty.
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		add(HostVolume, onHost(result.Volume.Driver, result.Volume.Options))
	}

	own, err := c.panelVolumes(ctx)
	if err != nil {
		return nil, nil, err
	}
	add(HostPanel, slices.ContainsFunc(volumes, func(name string) bool { return slices.Contains(own, name) }))

	for _, space := range namespaces {
		ofServer, ofPanel, err := c.namespaceOf(ctx, host, space.of)
		if err != nil {
			return nil, nil, err
		}
		add(space.reason, ofServer)
		add(HostPanel, ofPanel)
	}

	slices.Sort(reasons)
	return reasons, volumes, nil
}

// namespaces are the ones that a container can share with the server or with
// another container.
var namespaces = []struct {
	reason string
	// of says whether a container uses the one of the server, or the name of
	// the container that it shares it with.
	of func(host *container.HostConfig) (server bool, other string)
}{
	{HostNetwork, func(host *container.HostConfig) (bool, string) {
		return host.NetworkMode.IsHost(), host.NetworkMode.ConnectedContainer()
	}},
	{HostPID, func(host *container.HostConfig) (bool, string) {
		return host.PidMode.IsHost(), host.PidMode.Container()
	}},
	{HostIPC, func(host *container.HostConfig) (bool, string) {
		return host.IpcMode.IsHost(), host.IpcMode.Container()
	}},
}

// maxShared is how many containers the panel goes through to find who has a
// namespace that they share.
const maxShared = 8

// namespaceOf says whether the namespace that a container uses is the one of
// the server or the one of the panel, also when it gets there through other
// containers.
func (c *Client) namespaceOf(ctx context.Context, host *container.HostConfig, of func(*container.HostConfig) (bool, string)) (server, panel bool, err error) {
	for range maxShared {
		server, other := of(host)
		if server || other == "" {
			return server, false, nil
		}
		result, err := c.api.ContainerInspect(ctx, other, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			// Docker refuses to start a container without the other one.
			return false, false, nil
		}
		if err != nil {
			return false, false, err
		}
		if c.isSelf(result.Container.ID) {
			return false, true, nil
		}
		if result.Container.HostConfig == nil {
			return false, false, nil
		}
		host = result.Container.HostConfig
	}
	// Nobody needs this many. Not knowing where it ends counts as access.
	return true, false, nil
}

// isVolumeName tells the name of a volume from a path of the server.
func isVolumeName(source string) bool {
	return source != "" && !path.IsAbs(source) && !strings.HasPrefix(source, ".") && !strings.HasPrefix(source, "~")
}

// securityOptions returns the options that somebody chose. Docker adds one by
// itself to a container that shares the processes or the memory of the
// server, and the panel already counts that.
func securityOptions(host *container.HostConfig) []string {
	if !host.Privileged && !host.PidMode.IsHost() && !host.IpcMode.IsHost() {
		return host.SecurityOpt
	}
	var out []string
	for _, option := range host.SecurityOpt {
		if option != "label=disable" && option != "label:disable" {
			out = append(out, option)
		}
	}
	return out
}

// changesProfiles says whether a container changes the profiles that keep it
// apart from the kernel.
func changesProfiles(host *container.HostConfig) bool {
	for _, option := range securityOptions(host) {
		// This one only takes privileges away. Every other option changes a
		// profile, or could.
		if option != "no-new-privileges" && option != "no-new-privileges:true" && option != "no-new-privileges=true" {
			return true
		}
	}
	// The paths of /proc and /sys that the engine hides. Empty means that it
	// hides none, and nil that it hides the usual ones.
	return (host.MaskedPaths != nil && len(host.MaskedPaths) == 0) || (host.ReadonlyPaths != nil && len(host.ReadonlyPaths) == 0)
}

// onHost says whether the options of a volume make it something of the
// server. The local driver passes them to mount, so a volume can be a path or
// a disk of the server.
func onHost(driver string, options map[string]string) bool {
	if driver != "" && driver != "local" {
		return false
	}
	if options["device"] == "" && options["type"] == "" && !strings.Contains(options["o"], "bind") {
		// No options, or only a limit of size.
		return false
	}
	switch strings.ToLower(options["type"]) {
	case "nfs", "nfs4", "cifs", "smb3", "tmpfs":
		return false
	}
	return true
}

// panelVolumes returns the volumes of the container of the panel. It asks the
// engine once, because they do not change while the panel runs.
func (c *Client) panelVolumes(ctx context.Context) ([]string, error) {
	if c.self == "" {
		return nil, nil
	}
	c.ownMu.Lock()
	defer c.ownMu.Unlock()
	if c.own != nil {
		return c.own, nil
	}
	result, err := c.api.ContainerInspect(ctx, c.self, client.ContainerInspectOptions{})
	if err != nil {
		return nil, translate(err)
	}
	own := []string{}
	for _, m := range result.Container.Mounts {
		if m.Type == mount.TypeVolume {
			own = append(own, m.Name)
		}
	}
	c.own = own
	return own, nil
}

// isSelf says whether an identifier is the one of the container of the panel.
func (c *Client) isSelf(id string) bool {
	return c.self != "" && strings.HasPrefix(id, c.self)
}
