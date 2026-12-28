package docker

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

// This file turns what a person decides about a container into the
// configuration of the engine, and back.
//
// A container has many more settings than the panel shows, and other tools
// create containers too. So replacing a container starts from the
// configuration that it has, and only changes what the person changed: the
// rest reaches the new container as it was.

// imageDefaults is what a container takes from its image when nobody decides
// something else.
type imageDefaults struct {
	id         string
	entrypoint []string
	command    []string
	env        []string
	labels     map[string]string
	workingDir string
	user       string
	stopSignal string
	volumes    map[string]struct{}
	ports      map[string]struct{}
	health     *container.HealthConfig
	shell      []string
	onBuild    []string
}

// withoutImage returns the configuration of a container without what it has
// from its image. With another image, the new one gives those values.
func withoutImage(config container.Config, image imageDefaults) container.Config {
	out := config
	if slices.Equal(config.Entrypoint, image.entrypoint) {
		out.Entrypoint = nil
		// The command of the image only counts with its entrypoint.
		if slices.Equal(config.Cmd, image.command) {
			out.Cmd = nil
		}
	}
	out.Env = nil
	for _, entry := range config.Env {
		if !slices.Contains(image.env, entry) {
			out.Env = append(out.Env, entry)
		}
	}
	out.Labels = map[string]string{}
	for name, value := range config.Labels {
		if own, found := image.labels[name]; !found || own != value {
			out.Labels[name] = value
		}
	}
	if config.WorkingDir == image.workingDir || (image.workingDir == "" && config.WorkingDir == "/") {
		out.WorkingDir = ""
	}
	if config.User == image.user {
		out.User = ""
	}
	if config.StopSignal == image.stopSignal {
		out.StopSignal = ""
	}
	if sameHealthCheck(config.Healthcheck, image.health) {
		out.Healthcheck = nil
	}
	if slices.Equal(config.Shell, image.shell) {
		out.Shell = nil
	}
	if slices.Equal(config.OnBuild, image.onBuild) {
		out.OnBuild = nil
	}
	out.Volumes = nil
	for target := range config.Volumes {
		if _, found := image.volumes[target]; !found {
			if out.Volumes == nil {
				out.Volumes = map[string]struct{}{}
			}
			out.Volumes[target] = struct{}{}
		}
	}
	out.ExposedPorts = nil
	for port := range config.ExposedPorts {
		if _, found := image.ports[port.String()]; !found {
			if out.ExposedPorts == nil {
				out.ExposedPorts = network.PortSet{}
			}
			out.ExposedPorts[port] = struct{}{}
		}
	}
	return out
}

func sameHealthCheck(a, b *container.HealthConfig) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return slices.Equal(a.Test, b.Test) && a.Interval == b.Interval && a.Timeout == b.Timeout &&
		a.StartPeriod == b.StartPeriod && a.StartInterval == b.StartInterval && a.Retries == b.Retries
}

// baseline is the configuration that a change starts from.
type baseline struct {
	config   container.Config
	host     container.HostConfig
	networks map[string]*network.EndpointSettings
	// mounts has the original form of each mount, by its target, so the ones
	// that nobody changed keep all their options.
	mounts map[string]rawMount
	spec   ContainerSpec
}

// rawMount is a mount as the configuration of the container has it. Only one
// of its fields is set.
type rawMount struct {
	bind  string
	mount *mount.Mount
	tmpfs *string
}

// baselineOf prepares the replacement of a container: it takes away what the
// image gave, and what the engine filled in by itself.
func baselineOf(c container.InspectResponse, image imageDefaults) baseline {
	b := baseline{config: container.Config{}, networks: map[string]*network.EndpointSettings{}, mounts: map[string]rawMount{}}
	if c.Config != nil {
		b.config = withoutImage(*c.Config, image)
	}
	if c.HostConfig != nil {
		b.host = *c.HostConfig
	}

	// A container without a name on the network gets the start of its
	// identifier. The new one gets its own.
	if b.config.Hostname == shortOf(c.ID) || b.host.NetworkMode.IsContainer() || b.host.UTSMode.IsHost() {
		b.config.Hostname = ""
	}
	if b.host.NetworkMode.IsContainer() || b.host.UTSMode.IsHost() {
		b.config.Domainname = ""
	}
	b.host.ContainerIDFile = ""
	b.host.ConsoleSize = [2]uint{}
	// The engine fills these in with the paths that it hides. Leaving them
	// out gives the new container the ones of the engine of today. Empty,
	// and not nil, means that somebody asked to hide none.
	if len(b.host.MaskedPaths) > 0 {
		b.host.MaskedPaths = nil
	}
	if len(b.host.ReadonlyPaths) > 0 {
		b.host.ReadonlyPaths = nil
	}
	b.host.Links = linksOf(b.host.Links)
	// The engine adds its own again, if the new container needs it.
	b.host.SecurityOpt = securityOptions(&b.host)

	b.spec = normal(b.describe(c))

	if c.NetworkSettings != nil {
		for name, endpoint := range c.NetworkSettings.Networks {
			b.networks[name] = endpointOf(endpoint, c.ID)
		}
	}
	return b
}

// shortOf is the start of an identifier, as the engine shortens it.
func shortOf(id string) string { return id[:min(len(id), 12)] }

// linksOf writes the links of a container as the engine accepts them. It
// describes them as "/database:/web/db", and it wants "database:db".
func linksOf(links []string) []string {
	var out []string
	for _, link := range links {
		from, alias, found := strings.Cut(link, ":")
		if !found {
			out = append(out, link)
			continue
		}
		out = append(out, strings.TrimPrefix(from, "/")+":"+path.Base(alias))
	}
	return out
}

// endpointOf keeps what a person decided about the connection to a network,
// without the addresses that the engine gave.
func endpointOf(endpoint *network.EndpointSettings, containerID string) *network.EndpointSettings {
	if endpoint == nil {
		return &network.EndpointSettings{}
	}
	out := &network.EndpointSettings{
		IPAMConfig: endpoint.IPAMConfig.Copy(),
		Links:      slices.Clone(endpoint.Links),
		DriverOpts: maps.Clone(endpoint.DriverOpts),
		GwPriority: endpoint.GwPriority,
	}
	for _, alias := range endpoint.Aliases {
		// Some versions of the engine add the start of the identifier.
		if alias != shortOf(containerID) {
			out.Aliases = append(out.Aliases, alias)
		}
	}
	return out
}

// describe returns what a person sees of the configuration, and remembers the
// original form of the mounts.
func (b *baseline) describe(c container.InspectResponse) ContainerSpec {
	spec := ContainerSpec{
		Name:           strings.TrimPrefix(c.Name, "/"),
		Image:          b.config.Image,
		Entrypoint:     slices.Clone(b.config.Entrypoint),
		Command:        slices.Clone(b.config.Cmd),
		WorkingDir:     b.config.WorkingDir,
		User:           b.config.User,
		Hostname:       b.config.Hostname,
		Labels:         maps.Clone(b.config.Labels),
		RestartPolicy:  string(b.host.RestartPolicy.Name),
		MaxRetries:     b.host.RestartPolicy.MaximumRetryCount,
		MemoryBytes:    b.host.Memory,
		CPUs:           cpusOf(b.host.Resources),
		TTY:            b.config.Tty,
		Interactive:    b.config.OpenStdin,
		Init:           b.host.Init != nil && *b.host.Init,
		ReadOnlyRootfs: b.host.ReadonlyRootfs,
		Privileged:     b.host.Privileged,
		CapAdd:         capabilities(b.host.CapAdd),
		CapDrop:        capabilities(b.host.CapDrop),
		HostPID:        b.host.PidMode.IsHost(),
		HostIPC:        b.host.IpcMode.IsHost(),
	}
	if spec.RestartPolicy == "" {
		spec.RestartPolicy = RestartNo
	}
	for _, entry := range b.config.Env {
		// An entry without a value takes a variable of the image away.
		if name, value, found := strings.Cut(entry, "="); found {
			spec.Env = append(spec.Env, EnvVar{Name: name, Value: value})
		}
	}
	for _, device := range b.host.Devices {
		spec.Devices = append(spec.Devices, DeviceSpec{
			HostPath: device.PathOnHost, ContainerPath: device.PathInContainer, Permissions: device.CgroupPermissions,
		})
	}
	spec.Ports = boundPorts(b.host.PortBindings)
	spec.Mounts = b.describeMounts(c)
	spec.Networks = networksOf(c)
	return spec
}

func cpusOf(r container.Resources) float64 {
	if r.NanoCPUs > 0 {
		return float64(r.NanoCPUs) / 1e9
	}
	if r.CPUQuota > 0 {
		period := r.CPUPeriod
		if period <= 0 {
			period = 100_000
		}
		return float64(r.CPUQuota) / float64(period)
	}
	return 0
}

// capabilities writes them as people do, as "NET_ADMIN".
func capabilities(names []string) []string {
	var out []string
	for _, name := range names {
		out = append(out, strings.TrimPrefix(strings.ToUpper(name), "CAP_"))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func boundPorts(bindings network.PortMap) []PublishedPort {
	var out []PublishedPort
	for port, hosts := range bindings {
		if len(hosts) == 0 {
			out = append(out, PublishedPort{ContainerPort: port.Num(), Protocol: string(port.Proto())})
		}
		for _, host := range hosts {
			// A range of ports, or none, means that the engine chooses.
			number, _ := strconv.ParseUint(host.HostPort, 10, 16)
			out = append(out, PublishedPort{
				HostIP: hostIP(host.HostIP), HostPort: uint16(number), ContainerPort: port.Num(), Protocol: string(port.Proto()),
			})
		}
	}
	return sortedPorts(out)
}

// hostIP is empty for every address of the server.
func hostIP(address netip.Addr) string {
	if !address.IsValid() || address.IsUnspecified() {
		return ""
	}
	return address.String()
}

// sortedPorts orders the ports and joins the ones that are the same. The
// engine lists a port twice when it publishes it on IPv4 and on IPv6.
func sortedPorts(ports []PublishedPort) []PublishedPort {
	slices.SortFunc(ports, func(a, b PublishedPort) int {
		return cmp.Or(cmp.Compare(a.ContainerPort, b.ContainerPort), cmp.Compare(a.Protocol, b.Protocol),
			cmp.Compare(a.HostPort, b.HostPort), cmp.Compare(a.HostIP, b.HostIP))
	})
	return slices.Compact(ports)
}

// describeMounts lists the volumes and the paths of a container. A volume
// without a name is in the list with its long identifier: the new container
// must keep its data.
func (b *baseline) describeMounts(c container.InspectResponse) []MountSpec {
	var out []MountSpec
	add := func(spec MountSpec, raw rawMount) {
		if _, found := b.mounts[spec.Target]; found {
			return
		}
		b.mounts[spec.Target] = raw
		out = append(out, spec)
	}

	for _, bind := range b.host.Binds {
		parts := strings.Split(bind, ":")
		if len(parts) < 2 {
			continue
		}
		spec := MountSpec{Type: MountBind, Source: parts[0], Target: path.Clean(parts[1])}
		if isVolumeName(parts[0]) {
			spec.Type = MountVolume
		}
		if len(parts) > 2 {
			spec.ReadOnly = slices.Contains(strings.Split(parts[2], ","), "ro")
		}
		add(spec, rawMount{bind: bind})
	}
	for _, m := range b.host.Mounts {
		add(MountSpec{Type: string(m.Type), Source: m.Source, Target: path.Clean(m.Target), ReadOnly: m.ReadOnly}, rawMount{mount: &m})
	}
	for target, options := range b.host.Tmpfs {
		add(MountSpec{
			Type: MountTmpfs, Target: path.Clean(target), ReadOnly: slices.Contains(strings.Split(options, ","), "ro"),
		}, rawMount{tmpfs: &options})
	}
	// What is left are the volumes that the image or the engine created, and
	// the mounts of another container.
	for _, m := range c.Mounts {
		switch m.Type {
		case mount.TypeVolume:
			add(MountSpec{Type: MountVolume, Source: m.Name, Target: path.Clean(m.Destination), ReadOnly: !m.RW}, rawMount{})
		case mount.TypeBind:
			add(MountSpec{Type: MountBind, Source: m.Source, Target: path.Clean(m.Destination), ReadOnly: !m.RW}, rawMount{})
		}
	}
	slices.SortFunc(out, func(a, b MountSpec) int { return cmp.Compare(a.Target, b.Target) })
	return out
}

// networksOf lists the networks of a container, the main one first.
func networksOf(c container.InspectResponse) []string {
	mode := container.NetworkMode("")
	if c.HostConfig != nil {
		mode = c.HostConfig.NetworkMode
	}
	if mode.IsHost() || mode.IsNone() || mode.IsContainer() {
		return []string{string(mode)}
	}
	connected := map[string]*network.EndpointSettings{}
	if c.NetworkSettings != nil {
		connected = c.NetworkSettings.Networks
	}
	if len(connected) == 0 {
		return []string{"none"}
	}
	main := string(mode)
	if mode.IsDefault() || main == "" {
		main = "bridge"
	}
	for name, endpoint := range connected {
		// The main network can be written with its identifier.
		if endpoint != nil && endpoint.NetworkID != "" && endpoint.NetworkID == main {
			main = name
		}
	}
	names := slices.Sorted(maps.Keys(connected))
	if at := slices.Index(names, main); at > 0 {
		names = append([]string{main}, slices.Delete(names, at, at+1)...)
	}
	return names
}

// normal writes a specification in one way, so two that mean the same are
// equal.
func normal(spec ContainerSpec) ContainerSpec {
	empty := func(values []string) []string {
		if len(values) == 0 {
			return nil
		}
		return values
	}
	spec.Name = strings.TrimPrefix(strings.TrimSpace(spec.Name), "/")
	spec.Image = strings.TrimSpace(spec.Image)
	spec.Entrypoint, spec.Command = empty(spec.Entrypoint), empty(spec.Command)
	if spec.RestartPolicy == "" {
		spec.RestartPolicy = RestartNo
	}
	if spec.RestartPolicy != RestartOnFailure {
		spec.MaxRetries = 0
	}
	if len(spec.Networks) == 0 {
		spec.Networks = []string{"bridge"}
	}
	rest := slices.Clone(spec.Networks[1:])
	slices.Sort(rest)
	spec.Networks = slices.Compact(append([]string{spec.Networks[0]}, rest...))

	spec.CapAdd, spec.CapDrop = capabilities(spec.CapAdd), capabilities(spec.CapDrop)
	ports := slices.Clone(spec.Ports)
	for i := range ports {
		if ports[i].Protocol == "" {
			ports[i].Protocol = "tcp"
		}
		if address, err := netip.ParseAddr(ports[i].HostIP); err == nil {
			ports[i].HostIP = hostIP(address)
		}
	}
	spec.Ports = sortedPorts(ports)
	mounts := slices.Clone(spec.Mounts)
	for i := range mounts {
		mounts[i].Target = path.Clean(mounts[i].Target)
	}
	slices.SortFunc(mounts, func(a, b MountSpec) int { return cmp.Compare(a.Target, b.Target) })
	spec.Mounts = mounts
	devices := slices.Clone(spec.Devices)
	for i := range devices {
		if devices[i].ContainerPath == "" {
			devices[i].ContainerPath = devices[i].HostPath
		}
		if devices[i].Permissions == "" {
			devices[i].Permissions = "rwm"
		}
	}
	spec.Devices = devices
	// The engine keeps this number of decimals.
	spec.CPUs = math.Round(spec.CPUs*1e9) / 1e9
	return spec
}

// sameSpec compares two specifications in their normal form.
func sameSpec(a, b ContainerSpec) bool {
	return a.Name == b.Name && a.Image == b.Image &&
		slices.Equal(a.Entrypoint, b.Entrypoint) && slices.Equal(a.Command, b.Command) &&
		a.WorkingDir == b.WorkingDir && a.User == b.User && a.Hostname == b.Hostname &&
		slices.Equal(a.Env, b.Env) && maps.Equal(a.Labels, b.Labels) &&
		slices.Equal(a.Ports, b.Ports) && slices.Equal(a.Mounts, b.Mounts) && slices.Equal(a.Networks, b.Networks) &&
		a.RestartPolicy == b.RestartPolicy && a.MaxRetries == b.MaxRetries &&
		a.MemoryBytes == b.MemoryBytes && a.CPUs == b.CPUs &&
		a.TTY == b.TTY && a.Interactive == b.Interactive && a.Init == b.Init && a.ReadOnlyRootfs == b.ReadOnlyRootfs &&
		a.Privileged == b.Privileged && slices.Equal(a.CapAdd, b.CapAdd) && slices.Equal(a.CapDrop, b.CapDrop) &&
		slices.Equal(a.Devices, b.Devices) && a.HostPID == b.HostPID && a.HostIPC == b.HostIPC
}

// blueprint is what the engine needs to create a container.
type blueprint struct {
	name   string
	config *container.Config
	host   *container.HostConfig
	// main is the connection to the main network. The others are made after
	// the container exists, because older engines only accept one.
	main   *network.NetworkingConfig
	others map[string]*network.EndpointSettings
}

// newBaseline is the start of a container that does not exist yet.
func newBaseline() baseline {
	return baseline{
		networks: map[string]*network.EndpointSettings{},
		mounts:   map[string]rawMount{},
		spec:     normal(ContainerSpec{}),
	}
}

// build applies a specification to the configuration that a change starts
// from. Both specifications are in their normal form.
func (b baseline) build(spec ContainerSpec) (blueprint, error) {
	old := b.spec
	config, host := b.config, b.host

	config.Image = spec.Image
	config.WorkingDir, config.User, config.Hostname = spec.WorkingDir, spec.User, spec.Hostname
	config.Entrypoint, config.Cmd = spec.Entrypoint, spec.Command
	config.Tty, config.OpenStdin = spec.TTY, spec.Interactive
	config.Labels = maps.Clone(spec.Labels)
	if !slices.Equal(old.Env, spec.Env) {
		var env []string
		for _, entry := range config.Env {
			// Keep the ones that take a variable of the image away.
			if !strings.Contains(entry, "=") {
				env = append(env, entry)
			}
		}
		for _, v := range spec.Env {
			env = append(env, v.Name+"="+v.Value)
		}
		config.Env = env
	}

	host.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyMode(spec.RestartPolicy), MaximumRetryCount: spec.MaxRetries}
	if old.MemoryBytes != spec.MemoryBytes {
		host.MemorySwap = swapLimit(host.Resources, spec.MemoryBytes)
		host.Memory = spec.MemoryBytes
	}
	if old.CPUs != spec.CPUs {
		host.NanoCPUs = nanoCPUs(spec.CPUs)
		host.CPUQuota, host.CPUPeriod = 0, 0
	}
	if old.Init != spec.Init {
		host.Init = &spec.Init
	}
	host.ReadonlyRootfs = spec.ReadOnlyRootfs
	host.Privileged = spec.Privileged
	if !slices.Equal(old.CapAdd, spec.CapAdd) {
		host.CapAdd = spec.CapAdd
	}
	if !slices.Equal(old.CapDrop, spec.CapDrop) {
		host.CapDrop = spec.CapDrop
	}
	if !slices.Equal(old.Devices, spec.Devices) {
		host.Devices = nil
		for _, device := range spec.Devices {
			host.Devices = append(host.Devices, container.DeviceMapping{
				PathOnHost: device.HostPath, PathInContainer: device.ContainerPath, CgroupPermissions: device.Permissions,
			})
		}
	}
	if old.HostPID != spec.HostPID {
		host.PidMode = ""
		if spec.HostPID {
			host.PidMode = "host"
		}
	}
	if old.HostIPC != spec.HostIPC {
		host.IpcMode = ""
		if spec.HostIPC {
			host.IpcMode = "host"
		}
	}

	if err := buildPorts(&config, &host, old.Ports, spec.Ports); err != nil {
		return blueprint{}, err
	}
	b.buildMounts(&config, &host, spec.Mounts)

	out := blueprint{name: spec.Name, config: &config, host: &host, others: map[string]*network.EndpointSettings{}}
	b.buildNetworks(&out, spec.Networks)
	return out, nil
}

func nanoCPUs(cpus float64) int64 { return int64(math.Round(cpus * 1e9)) }

// swapLimit returns the limit of memory and swap together that goes with a
// new limit of memory. It leaves the container as much swap as it had.
func swapLimit(before container.Resources, memory int64) int64 {
	switch {
	case memory == 0:
		return 0
	case before.MemorySwap == -1:
		return -1
	case before.Memory > 0 && before.MemorySwap >= before.Memory && before.MemorySwap != 2*before.Memory:
		return memory + before.MemorySwap - before.Memory
	}
	// What the engine chooses by itself.
	return 2 * memory
}

func buildPorts(config *container.Config, host *container.HostConfig, old, wanted []PublishedPort) error {
	if slices.Equal(old, wanted) {
		return nil
	}
	exposed := maps.Clone(config.ExposedPorts)
	if exposed == nil {
		exposed = network.PortSet{}
	}
	for port := range host.PortBindings {
		delete(exposed, port)
	}
	bindings := network.PortMap{}
	for _, p := range wanted {
		port, ok := network.PortFrom(p.ContainerPort, network.IPProtocol(p.Protocol))
		if !ok {
			return fmt.Errorf("%w: the port %d/%s is not valid", ErrInvalid, p.ContainerPort, p.Protocol)
		}
		binding := network.PortBinding{}
		if p.HostPort != 0 {
			binding.HostPort = strconv.Itoa(int(p.HostPort))
		}
		if p.HostIP != "" {
			address, err := netip.ParseAddr(p.HostIP)
			if err != nil {
				return fmt.Errorf("%w: %q is not an IP address", ErrInvalid, p.HostIP)
			}
			binding.HostIP = address
		}
		exposed[port] = struct{}{}
		bindings[port] = append(bindings[port], binding)
	}
	config.ExposedPorts, host.PortBindings = exposed, bindings
	return nil
}

func (b baseline) buildMounts(config *container.Config, host *container.HostConfig, wanted []MountSpec) {
	host.Binds, host.Mounts, host.Tmpfs = nil, nil, nil
	// The volumes without a name and the mounts of other containers are in
	// the list with their source, so these must not create them again.
	config.Volumes, host.VolumesFrom = nil, nil

	unchanged := map[string]MountSpec{}
	for _, spec := range b.spec.Mounts {
		unchanged[spec.Target] = spec
	}
	for _, spec := range wanted {
		raw, known := b.mounts[spec.Target]
		if known && unchanged[spec.Target] == spec {
			switch {
			case raw.bind != "":
				host.Binds = append(host.Binds, raw.bind)
				continue
			case raw.mount != nil:
				host.Mounts = append(host.Mounts, *raw.mount)
				continue
			case raw.tmpfs != nil:
				if host.Tmpfs == nil {
					host.Tmpfs = map[string]string{}
				}
				host.Tmpfs[spec.Target] = *raw.tmpfs
				continue
			}
		}
		host.Mounts = append(host.Mounts, mount.Mount{
			Type: mount.Type(spec.Type), Source: spec.Source, Target: spec.Target, ReadOnly: spec.ReadOnly,
		})
	}
}

func (b baseline) buildNetworks(out *blueprint, wanted []string) {
	main := wanted[0]
	if !slices.Equal(b.spec.Networks, wanted) || out.host.NetworkMode == "" {
		out.host.NetworkMode = container.NetworkMode(main)
	}
	if mode := out.host.NetworkMode; mode.IsHost() || mode.IsNone() || mode.IsContainer() {
		if mode.IsContainer() {
			// The container has the name on the network of the other one.
			out.config.Hostname = ""
		}
		return
	}
	endpoint := func(name string) *network.EndpointSettings {
		if known := b.networks[name]; known != nil {
			return known
		}
		return &network.EndpointSettings{}
	}
	out.main = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{main: endpoint(main)}}
	for _, name := range wanted[1:] {
		out.others[name] = endpoint(name)
	}
}
