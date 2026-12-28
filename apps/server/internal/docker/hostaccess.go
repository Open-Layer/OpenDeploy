package docker

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
// This decides who can create, replace, delete or open a terminal in a
// container. What the panel does not know counts as access: a volume with
// options that are not in the list of the safe ones, or a container that it
// cannot find.
//
// The identifier is empty for a container that does not exist yet.
func (c *Client) hostAccess(ctx context.Context, id string, host *container.HostConfig) ([]string, error) {
	return (&neighbours{c: c}).accessOf(ctx, id, host)
}

// deletable fails if one of these containers has access to the server, and the
// change does not allow it.
//
// A container protects its volumes and the name of its image while it exists.
// Without it, whoever cannot have that access could change them, and wait for
// an administrator to create the container again.
func (c *Client) deletable(ctx context.Context, options ChangeOptions, containers ...container.InspectResponse) error {
	if options.AllowHostAccess {
		return nil
	}
	around := &neighbours{c: c}
	for _, item := range containers {
		reasons, err := around.accessOf(ctx, item.ID, item.HostConfig)
		if err != nil {
			return err
		}
		if len(reasons) == 0 {
			continue
		}
		err = &HostAccessError{Reasons: reasons}
		if item.Config != nil && item.Config.Labels[composeService] != "" {
			err = &ServiceError{Service: item.Config.Labels[composeService], Reason: err}
		}
		return err
	}
	return nil
}

// endsWithItself says whether the engine deletes a container when it stops.
func endsWithItself(c container.InspectResponse) bool {
	return c.HostConfig != nil && c.HostConfig.AutoRemove
}

// accessOf is hostAccess, for who asks about several containers.
func (n *neighbours) accessOf(ctx context.Context, id string, host *container.HostConfig) ([]string, error) {
	reasons, volumes, err := n.c.ownAccess(ctx, host)
	if err != nil || len(reasons) > 0 {
		return reasons, err
	}
	if shared, err := n.shareSpace(ctx, id, host, n.haveAccess); err != nil {
		return nil, err
	} else if shared {
		return []string{HostProcesses}, nil
	}
	if shared, err := n.shareVolume(ctx, volumes); err != nil {
		return nil, err
	} else if shared {
		return []string{HostShared}, nil
	}
	return nil, nil
}

// joinsStack fails when labels put something in a stack where it was not, and
// the change does not allow it. A deployment tells by these labels what is of
// its stack, so only the panel and an administrator write them. before are the
// ones that it had, if it existed.
func joinsStack(labels, before map[string]string, options ChangeOptions) error {
	if options.AllowHostAccess {
		return nil
	}
	for name, value := range labels {
		if had, found := before[name]; strings.HasPrefix(name, composePrefix) && (!found || had != value) {
			return &HostAccessError{Reasons: []string{HostStack}}
		}
	}
	return nil
}

// withoutStackOf returns the labels for a container whose image has labels of
// a stack, as the ones that Docker Compose builds. Docker would give them to
// the container, and the next deployment of that stack would take it as its
// own. The one of the proxy and the ones that Podman obeys do not come from an
// image either. before are the ones that the container had, if it existed.
func withoutStackOf(image, labels, before map[string]string) map[string]string {
	for name := range image {
		if _, written := labels[name]; written || !saysWhose(name) {
			continue
		}
		if labels = maps.Clone(labels); labels == nil {
			labels = map[string]string{}
		}
		labels[name] = before[name]
	}
	return labels
}

// saysWhose recognizes the labels that say whose a container is, or what the
// server has to do with it.
func saysWhose(name string) bool {
	return strings.HasPrefix(name, composePrefix) || name == proxyLabel || podmanObeys(name)
}

// onlyItsLabels fails when a new container has a label of these that its creation
// did not ask for. It comes from an image that got the name after the panel looked
// at the one that had it, and nobody started the container yet.
func onlyItsLabels(ctx context.Context, api steady, id string, labels map[string]string) error {
	result, err := api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return translate(err)
	}
	if result.Container.Config == nil {
		return fmt.Errorf("%w: the engine does not describe the new container", ErrFailed)
	}
	for name, value := range result.Container.Config.Labels {
		if asked, written := labels[name]; saysWhose(name) && (!written || asked != value) {
			return fmt.Errorf("%w: somebody gave the name of the image to another one", ErrBusy)
		}
	}
	return nil
}

// neighbours are the containers of the engine, to know what one shares with the
// others. It asks for them once, and only when somebody needs them.
type neighbours struct {
	c *Client
	// all has their configurations by identifier, and names has their
	// identifiers by name.
	all   map[string]*container.HostConfig
	names map[string]string
}

func (n *neighbours) load(ctx context.Context) error {
	if n.all != nil {
		return nil
	}
	list, err := n.c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return translate(err)
	}
	all, names := map[string]*container.HostConfig{}, map[string]string{}
	for _, item := range list.Items {
		result, err := n.c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if result.Container.HostConfig != nil {
			all[result.Container.ID] = result.Container.HostConfig
			names[strings.TrimPrefix(result.Container.Name, "/")] = result.Container.ID
		}
	}
	n.all, n.names = all, names
	return nil
}

// find returns the identifier of a container. Other tools write its name, or
// the start of the identifier.
func (n *neighbours) find(other string) string {
	if id, found := n.names[other]; found {
		return id
	}
	for id := range n.all {
		if strings.HasPrefix(id, other) {
			return id
		}
	}
	return ""
}

// owner returns the container that the space of another one comes from. It is
// empty when that one is gone, or for a container that is new and has its own.
func (n *neighbours) owner(space namespace, id string, host *container.HostConfig) string {
	for range maxShared {
		_, other, _ := space.of(host)
		if other == "" {
			return id
		}
		if id = n.find(other); id == "" {
			return ""
		}
		host = n.all[id]
	}
	return id
}

// haveOwnAccess says whether the options of a container give it access to the
// server.
func (n *neighbours) haveOwnAccess(ctx context.Context, host *container.HostConfig) (bool, error) {
	reasons, _, err := n.c.ownAccess(ctx, host)
	return len(reasons) > 0, err
}

// haveAccess says the same, and looks at its volumes too.
func (n *neighbours) haveAccess(ctx context.Context, host *container.HostConfig) (bool, error) {
	reasons, volumes, err := n.c.ownAccess(ctx, host)
	if err != nil || len(reasons) > 0 {
		return len(reasons) > 0, err
	}
	return n.shareVolume(ctx, volumes)
}

// shareSpace says whether a container has its processes, its memory or its
// network together with one that has access to the server, as has tells.
//
// Whoever sees the processes of a container opens its files through /proc,
// also the paths of the server and the socket of Docker that it has. Whoever
// shares its memory can change what it reads there. And whoever shares its network
// reaches what it only shows to itself, and reads what others tell it.
func (n *neighbours) shareSpace(ctx context.Context, id string, host *container.HostConfig, has func(context.Context, *container.HostConfig) (bool, error)) (bool, error) {
	if id == "" && !slices.ContainsFunc(namespaces, func(space namespace) bool {
		_, other, _ := space.of(host)
		return space.inside && other != ""
	}) {
		// A new container that starts with its own ones.
		return false, nil
	}
	if err := n.load(ctx); err != nil {
		return false, err
	}
	for _, space := range namespaces {
		if !space.inside {
			continue
		}
		own := n.owner(space, id, host)
		if own == "" {
			continue
		}
		for otherID, other := range n.all {
			if otherID == id || n.owner(space, otherID, other) != own {
				continue
			}
			if found, err := has(ctx, other); err != nil || found {
				return found, err
			}
		}
	}
	return false, nil
}

// shareVolume says whether a container with access to the server uses one of
// these volumes. It can have that access by its options, or by the processes
// or the memory that it shares.
func (n *neighbours) shareVolume(ctx context.Context, volumes []string) (bool, error) {
	if len(volumes) == 0 {
		return false, nil
	}
	list, err := n.c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return false, translate(err)
	}
	for _, item := range list.Items {
		// A copy only moves the files of the volume. They do not decide what it
		// does, and the volume is as free as before while it runs.
		if isCopier(item) || !slices.ContainsFunc(item.Mounts, func(m container.MountPoint) bool {
			return m.Type == mount.TypeVolume && slices.Contains(volumes, m.Name)
		}) {
			continue
		}
		result, err := n.c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		user := result.Container
		if found, err := n.haveOwnAccess(ctx, user.HostConfig); err != nil || found {
			return found, err
		}
		if found, err := n.shareSpace(ctx, user.ID, user.HostConfig, n.haveOwnAccess); err != nil || found {
			return found, err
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
	add(HostPanel, slices.ContainsFunc(volumes, func(name string) bool { return slices.Contains(own, name) || ofThePanel(name) }))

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
	// mode is what the configuration of a container says about it.
	mode func(host *container.HostConfig) string
	// share makes a container use the one of another.
	share func(host *container.HostConfig, id string)
	// own are the words for one that the container does not share, over none. The
	// network has the names of the networks too.
	own []string
	// inside says whether sharing it opens what the other container has.
	inside bool
}

const withContainer = "container:"

// of says whether a container uses the one of the server, or the name of the
// container that it shares it with. known is false for what the panel cannot
// tell, as "ns:/proc/1/ns/pid" of Podman, which is the one of any process.
func (n namespace) of(host *container.HostConfig) (server bool, other string, known bool) {
	mode := n.mode(host)
	if name, found := strings.CutPrefix(mode, withContainer); found {
		return false, name, name != ""
	}
	return mode == "host", "", mode == "host" || mode == "" || slices.Contains(n.own, mode) || n.reason == HostNetwork && !strings.Contains(mode, ":")
}

var namespaces = []namespace{
	{
		reason: HostNetwork,
		mode:   func(host *container.HostConfig) string { return string(host.NetworkMode) },
		share: func(host *container.HostConfig, id string) {
			host.NetworkMode = container.NetworkMode(withContainer + id)
		},
		inside: true,
	},
	{
		reason: HostPID,
		mode:   func(host *container.HostConfig) string { return string(host.PidMode) },
		share:  func(host *container.HostConfig, id string) { host.PidMode = container.PidMode(withContainer + id) },
		own:    []string{"private"},
		inside: true,
	},
	{
		reason: HostIPC,
		mode:   func(host *container.HostConfig) string { return string(host.IpcMode) },
		share:  func(host *container.HostConfig, id string) { host.IpcMode = container.IpcMode(withContainer + id) },
		own:    []string{"none", "private", "shareable"},
		inside: true,
	},
	// Only the containers of a pod of Podman share these with another one.
	{
		reason: HostUTS,
		mode:   func(host *container.HostConfig) string { return string(host.UTSMode) },
		share:  func(host *container.HostConfig, id string) { host.UTSMode = container.UTSMode(withContainer + id) },
		own:    []string{"private"},
	},
	{
		reason: HostUsers,
		mode:   func(host *container.HostConfig) string { return string(host.UsernsMode) },
		share: func(host *container.HostConfig, id string) {
			host.UsernsMode = container.UsernsMode(withContainer + id)
		},
		own: []string{"private"},
	},
	{
		reason: HostCgroups,
		mode:   func(host *container.HostConfig) string { return string(host.CgroupnsMode) },
		share: func(host *container.HostConfig, id string) {
			host.CgroupnsMode = container.CgroupnsMode(withContainer + id)
		},
		own: []string{"private"},
	},
}

// pin writes the identifier of a container in the place of its name, in what
// a new container shares with others.
//
// Some versions of Docker keep the name and look for it at each start. By then
// another container can have it, as one that uses the network of the server.
func (c *Client) pin(ctx context.Context, host *container.HostConfig) error {
	for _, space := range namespaces {
		_, other, _ := space.of(host)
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
		server, other, known := space.of(host)
		if server {
			return space.reason, nil
		}
		if !known {
			return HostUnknown, nil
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
		// What the proxy sends to the applications has no HTTPS, and a copy can go
		// to a place without it. Whoever shares their network sees it.
		if c.isSelf(result.Container.ID) || isProxy(result.Container) || result.Container.Config != nil && isCopierNamed(result.Container.Name, result.Container.Config.Labels) {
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

// The names of the volumes of the builds: the ones that end with a build, and
// the ones where a stack keeps something for the next one.
const (
	buildVolumes = "opendeploy-build-"
	cacheVolumes = "opendeploy-cache-"
)

// ofThePanel says whether the panel keeps something of its own in a volume or a
// network with this name, also while no container uses it. What a build leaves
// there is part of the next image, and the proxy keeps its private keys there.
func ofThePanel(name string) bool {
	return name == ProxyName || name == copierNetwork || name == sandboxNetwork || IsSandbox(name) || strings.HasPrefix(name, buildVolumes) || strings.HasPrefix(name, cacheVolumes)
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
	if err = translate(err); err != nil && (c.door == nil || !errors.Is(err, ErrNotFound)) {
		return nil, err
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
