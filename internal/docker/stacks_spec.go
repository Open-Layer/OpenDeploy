package docker

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
)

// This file turns a service of a stack into the configuration of the engine,
// on top of what the panel does for a container that a person creates.

// The other labels of Docker Compose. With them, the command and other tools
// recognize what the panel creates, and the panel what the command created.
const (
	composePrefix     = "com.docker.compose."
	composeHash       = "com.docker.compose.config-hash"
	composeNumber     = "com.docker.compose.container-number"
	composeOneOff     = "com.docker.compose.oneoff"
	composeImage      = "com.docker.compose.image"
	composeDependsOn  = "com.docker.compose.depends_on"
	composeNetworkKey = "com.docker.compose.network"
	composeVolumeKey  = "com.docker.compose.volume"
)

// stackContainer is what a container of a service depends on, besides its
// service.
type stackContainer struct {
	number int
	image  imageDefaults
	// old is the container that it replaces, if any.
	old *container.InspectResponse
	// share returns the mode of a namespace that the service shares with
	// another one of the stack.
	share func(service string) (string, error)
}

// nameOf returns the name of a container of a service.
func (s StackSpec) nameOf(service StackService, number int) string {
	if service.Container.Name != "" {
		return service.Container.Name
	}
	return s.Name + "-" + service.Name + "-" + strconv.Itoa(number)
}

// blueprint returns what the engine needs to create a container of a service.
// It has no label with its configuration yet: see fingerprint.
func (s StackSpec) blueprint(service StackService, c stackContainer) (blueprint, error) {
	// mode resolves "service:NAME".
	mode := func(text string) (string, error) {
		if other, shared := strings.CutPrefix(text, sharedService); shared {
			return c.share(other)
		}
		return text, nil
	}

	spec := service.Container
	spec.Name = s.nameOf(service, c.number)
	spec.Mounts, spec.Networks = nil, nil
	spec.Labels = maps.Clone(spec.Labels)
	if spec.Labels == nil {
		spec.Labels = map[string]string{}
	}
	maps.DeleteFunc(spec.Labels, func(name, _ string) bool { return strings.HasPrefix(name, composePrefix) })
	spec.Labels[composeProject], spec.Labels[composeService] = s.Name, service.Name
	spec.Labels[composeNumber], spec.Labels[composeOneOff] = strconv.Itoa(c.number), "False"
	spec.Labels[composeDependsOn] = dependencyLabel(service.DependsOn)
	if _, written := spec.Labels[proxyLabel]; !written && c.image.labels[proxyLabel] != "" {
		// The panel tells its proxy by it, and an image can say anything.
		spec.Labels[proxyLabel] = ""
	}

	base := newBaseline()
	if service.NetworkMode != "" {
		main, err := mode(service.NetworkMode)
		if err != nil {
			return blueprint{}, err
		}
		if main == "default" {
			main = "bridge"
		}
		spec.Networks = []string{main}
	} else {
		for _, connection := range service.Networks {
			endpoint := &network.EndpointSettings{Aliases: slices.Clone(connection.Aliases)}
			if connection.IPv4 != "" || connection.IPv6 != "" {
				endpoint.IPAMConfig = &network.EndpointIPAMConfig{}
				var err error
				if endpoint.IPAMConfig.IPv4Address, err = fixedAddress(connection.IPv4); err != nil {
					return blueprint{}, err
				}
				if endpoint.IPAMConfig.IPv6Address, err = fixedAddress(connection.IPv6); err != nil {
					return blueprint{}, err
				}
			}
			base.networks[connection.Network] = endpoint
			spec.Networks = append(spec.Networks, connection.Network)
		}
		if len(spec.Networks) == 0 {
			spec.Networks = []string{"none"}
		}
	}

	plan, err := base.build(normal(spec))
	if err != nil {
		return blueprint{}, err
	}
	if err := service.configure(plan.config); err != nil {
		return blueprint{}, err
	}
	if err := service.limit(plan.host); err != nil {
		return blueprint{}, err
	}
	pid, err := mode(service.PIDMode)
	if err != nil {
		return blueprint{}, err
	}
	ipc, err := mode(service.IPCMode)
	if err != nil {
		return blueprint{}, err
	}
	plan.host.PidMode, plan.host.IpcMode = container.PidMode(pid), container.IpcMode(ipc)
	plan.host.Mounts = service.mounts(c.old, c.image)
	return plan, nil
}

// configure adds what the forms of the panel do not have to the
// configuration.
func (s StackService) configure(config *container.Config) error {
	// Empty, and not absent, takes away the one of the image.
	if s.Container.Entrypoint != nil && len(s.Container.Entrypoint) == 0 {
		config.Entrypoint = []string{}
	}
	config.Domainname, config.StopSignal, config.StopTimeout = s.Domainname, s.StopSignal, s.StopTimeout
	if check := s.Health; check != nil {
		config.Healthcheck = &container.HealthConfig{
			Test: check.Test, Interval: check.Interval, Timeout: check.Timeout,
			StartPeriod: check.StartPeriod, StartInterval: check.StartInterval, Retries: check.Retries,
		}
	}
	for _, text := range s.Expose {
		port, err := network.ParsePort(text)
		if err != nil {
			return fmt.Errorf("%w: %q is not a port", ErrInvalid, text)
		}
		if config.ExposedPorts == nil {
			config.ExposedPorts = network.PortSet{}
		}
		config.ExposedPorts[port] = struct{}{}
	}
	return nil
}

func (s StackService) limit(host *container.HostConfig) error {
	host.UTSMode, host.UsernsMode, host.CgroupnsMode = container.UTSMode(s.UTSMode), container.UsernsMode(s.UsersMode), container.CgroupnsMode(s.CgroupMode)
	host.ExtraHosts, host.DNSSearch, host.DNSOptions = s.ExtraHosts, s.DNSSearch, s.DNSOptions
	host.GroupAdd, host.SecurityOpt, host.Sysctls = s.Groups, s.Security, s.Sysctls
	host.LogConfig = container.LogConfig{Type: s.LogDriver, Config: s.LogOptions}
	host.ShmSize, host.MemoryReservation, host.CPUShares, host.CpusetCpus = s.ShmBytes, s.MemoryReserveBytes, s.CPUShares, s.CPUSet
	if s.MemorySwapBytes != 0 {
		host.MemorySwap = s.MemorySwapBytes
	}
	if s.Processes != 0 {
		host.PidsLimit = &s.Processes
	}
	for _, text := range s.DNS {
		address, err := netip.ParseAddr(text)
		if err != nil {
			return fmt.Errorf("%w: %q is not an IP address", ErrInvalid, text)
		}
		host.DNS = append(host.DNS, address)
	}
	for _, limit := range s.Ulimits {
		host.Ulimits = append(host.Ulimits, &container.Ulimit{Name: limit.Name, Soft: limit.Soft, Hard: limit.Hard})
	}
	return nil
}

// mounts returns the mounts of a container. It keeps the volumes without a
// name of the container that it replaces: their data is of the service.
func (s StackService) mounts(old *container.InspectResponse, image imageDefaults) []mount.Mount {
	kept := map[string]string{}
	if old != nil {
		for _, m := range old.Mounts {
			if m.Type == mount.TypeVolume && longID.MatchString(m.Name) {
				kept[path.Clean(m.Destination)] = m.Name
			}
		}
	}
	var out []mount.Mount
	taken := map[string]bool{}
	for _, spec := range s.Mounts {
		taken[spec.Target] = true
		m := mount.Mount{Type: mount.Type(spec.Type), Source: spec.Source, Target: spec.Target, ReadOnly: spec.ReadOnly}
		switch spec.Type {
		case MountVolume:
			if m.Source == "" {
				m.Source = kept[spec.Target]
			}
			if spec.NoCopy || spec.Subpath != "" {
				m.VolumeOptions = &mount.VolumeOptions{NoCopy: spec.NoCopy, Subpath: spec.Subpath}
			}
		case MountBind:
			m.BindOptions = &mount.BindOptions{Propagation: mount.Propagation(spec.Propagation), CreateMountpoint: spec.CreatePath}
		case MountTmpfs:
			if spec.Size != 0 || spec.Mode != 0 {
				m.TmpfsOptions = &mount.TmpfsOptions{SizeBytes: spec.Size, Mode: os.FileMode(spec.Mode)}
			}
		}
		out = append(out, m)
	}
	// The ones that the image asks for.
	for _, target := range slices.Sorted(maps.Keys(image.volumes)) {
		target = path.Clean(target)
		if name := kept[target]; name != "" && !taken[target] {
			taken[target] = true
			out = append(out, mount.Mount{Type: mount.TypeVolume, Source: name, Target: target})
		}
	}
	return out
}

// fingerprint returns a text that changes when the configuration of a service
// does. host is the one of its container, with the containers that it shares
// something with: when one of them is another one, this container needs to be
// created again.
//
// What only says how to deploy the service is not in it.
func (s StackSpec) fingerprint(service StackService, host *container.HostConfig) string {
	service.Replicas, service.PullPolicy, service.DependsOn = 0, "", nil
	service.NetworkMode, service.PIDMode, service.IPCMode = string(host.NetworkMode), string(host.PidMode), string(host.IpcMode)
	stop := ""
	if service.StopTimeout != nil {
		stop = strconv.Itoa(*service.StopTimeout)
	}
	// It writes the maps in order.
	raw, _ := json.Marshal(service)
	var fields any
	_ = json.Unmarshal(raw, &fields)
	text, _ := json.Marshal([]any{1, stop, withoutEmpty(fields)})

	sum := hmac.New(sha256.New, s.Key)
	_, _ = sum.Write(text)
	return hex.EncodeToString(sum.Sum(nil))
}

// withoutEmpty takes away the values that say nothing. So a new version of the
// panel, with more fields, does not create every container again.
func withoutEmpty(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for name, inner := range value {
			inner = withoutEmpty(inner)
			if inner == nil {
				delete(value, name)
			} else {
				value[name] = inner
			}
		}
		if len(value) == 0 {
			return nil
		}
	case string:
		if value == "" {
			return nil
		}
	case float64:
		if value == 0 {
			return nil
		}
	case bool:
		if !value {
			return nil
		}
	case []any:
		for i := range value {
			value[i] = withoutEmpty(value[i])
		}
	}
	return value
}

// dependencyLabel writes the dependencies of a service as Docker Compose
// does, as "db:service_healthy:false".
func dependencyLabel(dependencies []StackDependency) string {
	var out []string
	for _, d := range dependencies {
		out = append(out, fmt.Sprintf("%s:%s:%t", d.Service, cmp.Or(d.Condition, WaitStarted), d.Restart))
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// dependenciesOf reads what dependencyLabel writes.
func dependenciesOf(label string) []StackDependency {
	var out []StackDependency
	for entry := range strings.SplitSeq(label, ",") {
		parts := strings.Split(entry, ":")
		if parts[0] == "" {
			continue
		}
		d := StackDependency{Service: parts[0], Condition: WaitStarted}
		if len(parts) > 1 {
			d.Condition = parts[1]
		}
		if len(parts) > 2 {
			d.Restart = parts[2] == "true"
		}
		out = append(out, d)
	}
	return out
}

// sameLabels says whether something has the labels that a person wrote, and
// no other of a person.
func sameLabels(found, wanted map[string]string) bool {
	own := func(labels map[string]string) map[string]string {
		out := map[string]string{}
		for name, value := range labels {
			if !strings.HasPrefix(name, composePrefix) {
				out[name] = value
			}
		}
		return out
	}
	return maps.Equal(own(found), own(wanted))
}

// sameNetwork says whether a network that exists is the one that a stack
// wants. Podman never says whether containers can enter by themselves, because
// they always can, nor the part of a range where it takes the addresses.
func sameNetwork(found network.Network, wanted StackNetwork, podman bool) bool {
	if found.Driver != cmp.Or(wanted.Driver, "bridge") || found.Internal != wanted.Internal ||
		found.Attachable != wanted.Attachable && !podman || found.EnableIPv6 != wanted.IPv6 || !sameLabels(found.Labels, wanted.Labels) {
		return false
	}
	options := maps.Clone(found.Options)
	// Some versions of Docker write here what it already says in other place.
	delete(options, "com.docker.network.enable_ipv4")
	delete(options, "com.docker.network.enable_ipv6")
	if !maps.Equal(options, wanted.Options) && len(options)+len(wanted.Options) > 0 {
		return false
	}
	for _, subnet := range wanted.Subnets {
		if !slices.ContainsFunc(networkOf(found, nil).Subnets, func(have Subnet) bool {
			return sameRange(have.Range, subnet.Range) && (subnet.Gateway == "" || sameAddress(have.Gateway, subnet.Gateway)) &&
				(subnet.IPRange == "" || podman || sameRange(have.IPRange, subnet.IPRange))
		}) {
			return false
		}
	}
	return true
}

func sameRange(a, b string) bool {
	first, err := netip.ParsePrefix(a)
	second, err2 := netip.ParsePrefix(b)
	return err == nil && err2 == nil && first.Masked() == second.Masked()
}

func sameAddress(a, b string) bool {
	first, err := netip.ParseAddr(a)
	second, err2 := netip.ParseAddr(b)
	return err == nil && err2 == nil && first == second
}

// sameVolume says whether a volume that exists is the one that a stack wants.
func sameVolume(found volume.Volume, wanted StackVolume) bool {
	return found.Driver == cmp.Or(wanted.Driver, "local") && sameLabels(found.Labels, wanted.Labels) &&
		(maps.Equal(found.Options, wanted.Options) || len(found.Options)+len(wanted.Options) == 0)
}

// inLayers orders services so that each one comes after the ones that it
// depends on. The ones of a layer do not depend on each other. It is false
// when they depend on themselves.
func inLayers(dependencies map[string][]string) (layers [][]string, ok bool) {
	left := maps.Clone(dependencies)
	for len(left) > 0 {
		var layer []string
		for name, needs := range left {
			if !slices.ContainsFunc(needs, func(other string) bool { _, waits := left[other]; return waits }) {
				layer = append(layer, name)
			}
		}
		if len(layer) == 0 {
			// The rest goes together, for whoever does not care.
			return append(layers, slices.Sorted(maps.Keys(left))), false
		}
		slices.Sort(layer)
		for _, name := range layer {
			delete(left, name)
		}
		layers = append(layers, layer)
	}
	return layers, true
}
