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
// This decides who can create, replace or open a terminal in a container. What
// the panel does not know counts as access: a volume with options that are not
// in the list of the safe ones, or a container that it cannot find.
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
		if errors.Is(err, ErrNotFound) {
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
	if host == nil {
		return []string{HostUnknown}, nil, nil
	}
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
		reason, err := c.namespaceOf(ctx, host, space)
		if err != nil {
			return nil, nil, err
		}
		add(reason, reason != "")
	}

	slices.Sort(reasons)
	return reasons, volumes, nil
}

// namespace is something that a container can share with the server or with
// another container.
type namespace struct {
	// reason is what it means to share the one of the server.
	reason string
	// of says whether a container uses the one of the server, or the name of
	// the container that it shares it with.
	of func(host *container.HostConfig) (server bool, other string)
	// share makes a container use the one of another.
	share func(host *container.HostConfig, id string)
}

var namespaces = []namespace{
	{
		HostNetwork,
		func(host *container.HostConfig) (bool, string) {
			return host.NetworkMode.IsHost(), host.NetworkMode.ConnectedContainer()
		},
		func(host *container.HostConfig, id string) {
			host.NetworkMode = container.NetworkMode("container:" + id)
		},
	},
	{
		HostPID,
		func(host *container.HostConfig) (bool, string) {
			return host.PidMode.IsHost(), host.PidMode.Container()
		},
		func(host *container.HostConfig, id string) { host.PidMode = container.PidMode("container:" + id) },
	},
	{
		HostIPC,
		func(host *container.HostConfig) (bool, string) {
			return host.IpcMode.IsHost(), host.IpcMode.Container()
		},
		func(host *container.HostConfig, id string) { host.IpcMode = container.IpcMode("container:" + id) },
	},
}

// pin writes the identifier of a container in the place of its name, in what
// a new container shares with others.
//
// Some versions of Docker keep the name and look for it at each start. By then
// another container can have it, as one that uses the network of the server.
func (c *Client) pin(ctx context.Context, host *container.HostConfig) error {
	for _, space := range namespaces {
		_, other := space.of(host)
		if other == "" || longID.MatchString(other) {
			continue
		}
		result, err := c.api.ContainerInspect(ctx, other, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			// Docker says so to whoever can give access, and hostAccess to
			// the rest.
			continue
		}
		if err != nil {
			return err
		}
		space.share(host, result.Container.ID)
	}
	return nil
}

// maxShared is how many containers the panel goes through to find who has a
// namespace that they share.
const maxShared = 8

// namespaceOf says why the namespace that a container uses gives it access,
// also when it gets there through other containers. It is empty when the
// namespace is only of containers without that access.
func (c *Client) namespaceOf(ctx context.Context, host *container.HostConfig, space namespace) (string, error) {
	named := false
	for range maxShared {
		server, other := space.of(host)
		if server {
			return space.reason, nil
		}
		if other == "" {
			if named {
				// The container that has the name now is not always the one
				// that had it when this one started.
				return HostUnknown, nil
			}
			return "", nil
		}
		named = named || !longID.MatchString(other)
		result, err := c.api.ContainerInspect(ctx, other, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			// A container keeps what it shared with one that was deleted, and
			// nobody can tell now what that was.
			return HostUnknown, nil
		}
		if err != nil {
			return "", err
		}
		if c.isSelf(result.Container.ID) {
			return HostPanel, nil
		}
		if result.Container.HostConfig == nil {
			return HostUnknown, nil
		}
		host = result.Container.HostConfig
	}
	// Nobody needs this many. Not knowing where it ends counts as access.
	return space.reason, nil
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

// mountWords are the options of mount without a value that only change how a
// file system works. The rest, as "bind", can change what is mounted: with it,
// the kernel ignores the type, and mounts the path of the device.
var mountWords = strings.Fields(`
	defaults ro rw suid nosuid dev nodev exec noexec sync async dirsync
	atime noatime diratime nodiratime relatime norelatime strictatime nostrictatime
	soft hard softerr intr nointr lock nolock cto nocto ac noac acl noacl fg bg tcp udp
	resvport noresvport sharecache nosharecache rdirplus nordirplus fsc nofsc
	guest perm noperm unix nounix serverino noserverino mapchars nomapchars mapposix nomapposix
	mfsymlinks forceuid noforceuid forcegid noforcegid dynperm nodynperm brl nobrl seal sign
`)

// onHost says whether a volume can be something of the server. The local
// driver passes its options to mount, so a volume can be a path or a disk. It
// is not only when all of its options are known to be of something else.
func onHost(driver string, options map[string]string) bool {
	if driver != "" && driver != "local" {
		// Only its author knows what the options of another driver do.
		return len(options) > 0
	}
	for name := range options {
		if name != "type" && name != "device" && name != "o" && name != "size" {
			return true
		}
	}
	if options["o"] != "" {
		for option := range strings.SplitSeq(options["o"], ",") {
			// The ones with a value go to the file system as they are.
			if !strings.Contains(option, "=") && !slices.Contains(mountWords, option) {
				return true
			}
		}
	}
	device := options["device"]
	switch options["type"] {
	case "":
		return device != ""
	case "tmpfs":
		return device != "tmpfs" && device != "none"
	case "nfs", "nfs4":
		return strings.HasPrefix(device, "/") || !strings.Contains(device, ":")
	case "cifs", "smb3":
		return !strings.HasPrefix(device, "//")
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
