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

// hostAccess lists the options of a container that give it access to the
// server. It looks at the final configuration, and not at what a person asked
// for, so it also sees the options that another tool set.
//
// This decides who can create, replace or open a terminal in a container. An
// option that is not known to be safe counts as one that gives access.
func (c *Client) hostAccess(ctx context.Context, host *container.HostConfig) ([]string, error) {
	var reasons []string
	add := func(reason string, found bool) {
		if found && !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}

	add(HostPrivileged, host.Privileged)
	add(HostNetwork, host.NetworkMode.IsHost())
	add(HostPID, host.PidMode.IsHost())
	add(HostIPC, host.IpcMode.IsHost())
	add(HostUTS, host.UTSMode.IsHost())
	add(HostUsers, host.UsernsMode.IsHost())
	add(HostCgroups, host.CgroupnsMode.IsHost())
	add(HostDevices, len(host.Devices) > 0 || len(host.DeviceRequests) > 0 || len(host.DeviceCgroupRules) > 0)
	add(HostCapabilities, len(host.CapAdd) > 0)
	add(HostProfiles, changesProfiles(host))

	// The volumes and the paths of another container, whatever they are.
	add(HostPaths, len(host.VolumesFrom) > 0)

	var volumes []string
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
			return nil, err
		}
		add(HostVolume, onHost(result.Volume.Driver, result.Volume.Options))
	}

	usesPanel, err := c.usesPanel(ctx, host, volumes)
	if err != nil {
		return nil, err
	}
	add(HostPanel, usesPanel)

	slices.Sort(reasons)
	return reasons, nil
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

// usesPanel says whether a container would see the data of the panel or
// share a namespace with it.
func (c *Client) usesPanel(ctx context.Context, host *container.HostConfig, volumes []string) (bool, error) {
	if c.self == "" {
		return false, nil
	}
	own, err := c.panel(ctx)
	if err != nil {
		return false, err
	}
	for _, name := range volumes {
		if slices.Contains(own.volumes, name) {
			return true, nil
		}
	}
	shared := []string{host.NetworkMode.ConnectedContainer(), host.PidMode.Container(), host.IpcMode.Container()}
	for _, from := range host.VolumesFrom {
		name, _, _ := strings.Cut(from, ":")
		shared = append(shared, name)
	}
	for _, name := range shared {
		if name == "" {
			continue
		}
		if name == own.name || strings.HasPrefix(own.id, name) {
			return true, nil
		}
		result, err := c.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		if result.Container.ID == own.id {
			return true, nil
		}
	}
	return false, nil
}

// ownContainer is the container that runs the panel.
type ownContainer struct {
	id      string
	name    string
	volumes []string
}

// panel describes the container of the panel. It asks the engine once,
// because its volumes do not change while it runs.
func (c *Client) panel(ctx context.Context) (ownContainer, error) {
	c.ownMu.Lock()
	defer c.ownMu.Unlock()
	if c.own != nil {
		return *c.own, nil
	}
	result, err := c.api.ContainerInspect(ctx, c.self, client.ContainerInspectOptions{})
	if err != nil {
		return ownContainer{}, translate(err)
	}
	own := ownContainer{id: result.Container.ID, name: strings.TrimPrefix(result.Container.Name, "/")}
	for _, m := range result.Container.Mounts {
		if m.Type == mount.TypeVolume {
			own.volumes = append(own.volumes, m.Name)
		}
	}
	c.own = &own
	return own, nil
}

// isSelf says whether an identifier is the one of the container of the panel.
func (c *Client) isSelf(id string) bool {
	return c.self != "" && strings.HasPrefix(id, c.self)
}
