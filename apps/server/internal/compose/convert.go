package compose

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// variablesFile is the only env_file that a stack can use: the panel has its
// variables, and no other file.
const variablesFile = ".env"

// The log drivers that keep the log on the server, where the panel can read
// it. The others send it somewhere else with the identity of the server.
var logDrivers = []string{"json-file", "local", "none"}

// logOptions are the ones of those drivers. Without a driver, the options go to
// the one that the server uses, and others would tell it where to send the
// logs.
var logOptions = []string{"max-size", "max-file", "compress", "mode", "max-buffer-size", "labels", "labels-regex", "env", "env-regex", "tag"}

var protocols = []string{"tcp", "udp", "sctp"}

// converter turns a project of the parser into what the panel asks from
// Docker, and collects what is wrong in it.
type converter struct {
	project  *types.Project
	problems []Problem
	// networks and volumes are the names in the engine, by their name in the
	// file.
	networks map[string]string
	volumes  map[string]string
	// exposed counts the ports of expose, of all the services.
	exposed int
	// folder is the one of the file in the repository, and builds the images
	// to build from it.
	folder string
	builds []Build
}

func (c *converter) fail(field, code, detail string) {
	c.problems = append(c.problems, Problem{Field: field, Code: code, Detail: detail})
}

func convert(project *types.Project, folder string) (docker.StackSpec, []Build, []Problem) {
	c := &converter{project: project, networks: map[string]string{}, volumes: map[string]string{}, folder: folder}
	out := docker.StackSpec{Name: project.Name}

	if len(project.Services) == 0 {
		c.fail("services", CodeRequired, "the stack needs at least one service")
		return out, nil, c.problems
	}
	if len(project.Services) > maxServices {
		c.fail("services", CodeTooMany, fmt.Sprintf("a stack can have %d services", maxServices))
		return out, nil, c.problems
	}

	for _, key := range slices.Sorted(maps.Keys(project.Networks)) {
		out.Networks = append(out.Networks, c.network(key, project.Networks[key]))
	}
	for _, key := range slices.Sorted(maps.Keys(project.Volumes)) {
		out.Volumes = append(out.Volumes, c.volume(key, project.Volumes[key]))
	}
	containers := 0
	for _, name := range slices.Sorted(maps.Keys(project.Services)) {
		service := c.service(name, project.Services[name])
		containers += service.Replicas
		out.Services = append(out.Services, service)
	}
	if containers > maxContainers {
		c.fail("services", CodeTooMany, fmt.Sprintf("a stack can have %d containers", maxContainers))
	}
	if len(c.builds) > maxBuilds {
		c.fail("services", CodeTooMany, fmt.Sprintf("a stack can build %d images", maxBuilds))
	}
	return out, c.builds, c.problems
}

// reservedLabels are the ones that say which stack something is of.
const reservedLabels = "com.docker.compose."

func (c *converter) labels(field string, labels types.Labels) map[string]string {
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		if strings.HasPrefix(name, reservedLabels) {
			c.fail(field, CodeUnsupportedValue, "the labels that start with "+reservedLabels+" are for the panel")
			break
		}
	}
	return maps.Clone(labels)
}

func (c *converter) network(key string, n types.NetworkConfig) docker.StackNetwork {
	out := docker.StackNetwork{
		Key: key,
		NetworkSpec: docker.NetworkSpec{
			Name: n.Name, Driver: n.Driver, Internal: n.Internal, Attachable: n.Attachable,
			IPv6: n.EnableIPv6 != nil && *n.EnableIPv6, Labels: c.labels("networks."+key+".labels", n.Labels),
		},
		Options:  maps.Clone(n.DriverOpts),
		External: bool(n.External),
	}
	c.networks[key] = n.Name
	for i, pool := range n.Ipam.Config {
		if pool == nil {
			continue
		}
		field := fmt.Sprintf("networks.%s.ipam.config[%d]", key, i)
		if _, err := netip.ParsePrefix(pool.Subnet); err != nil {
			c.fail(field+".subnet", CodeInvalid, "it is not a range of addresses, as 172.28.0.0/16")
		}
		if pool.IPRange != "" {
			if _, err := netip.ParsePrefix(pool.IPRange); err != nil {
				c.fail(field+".ip_range", CodeInvalid, "it is not a range of addresses, as 172.28.5.0/24")
			}
		}
		if pool.Gateway != "" {
			if _, err := netip.ParseAddr(pool.Gateway); err != nil {
				c.fail(field+".gateway", CodeInvalid, "it is not an IP address")
			}
		}
		out.Subnets = append(out.Subnets, docker.Subnet{Range: pool.Subnet, Gateway: pool.Gateway, IPRange: pool.IPRange})
	}
	return out
}

func (c *converter) volume(key string, v types.VolumeConfig) docker.StackVolume {
	c.volumes[key] = v.Name
	return docker.StackVolume{
		Key:        key,
		VolumeSpec: docker.VolumeSpec{Name: v.Name, Driver: v.Driver, Options: maps.Clone(v.DriverOpts), Labels: c.labels("volumes."+key+".labels", v.Labels)},
		External:   bool(v.External),
	}
}

// serviceConverter converts one service.
type serviceConverter struct {
	*converter
	at  string
	in  types.ServiceConfig
	out docker.StackService
}

func (s *serviceConverter) fail(field, code, detail string) {
	s.converter.fail(s.at+"."+field, code, detail)
}

func (c *converter) service(name string, in types.ServiceConfig) docker.StackService {
	s := &serviceConverter{converter: c, at: "services." + name, in: in}
	s.out = docker.StackService{
		Name: name,
		Container: docker.ContainerSpec{
			Name: in.ContainerName, Image: strings.TrimSpace(in.Image), Entrypoint: in.Entrypoint, Command: in.Command,
			WorkingDir: in.WorkingDir, User: in.User, Hostname: in.Hostname, Labels: c.labels("services."+name+".labels", in.Labels),
			TTY: in.Tty, Interactive: in.StdinOpen, Init: in.Init != nil && *in.Init, ReadOnlyRootfs: in.ReadOnly,
			Privileged: in.Privileged, CapAdd: in.CapAdd, CapDrop: in.CapDrop,
		},
		NetworkMode: in.NetworkMode, PIDMode: in.Pid, IPCMode: in.Ipc, UTSMode: in.Uts, UsersMode: in.UserNSMode, CgroupMode: in.Cgroup,
		StopSignal: in.StopSignal, Domainname: in.DomainName, ExtraHosts: in.ExtraHosts.AsList(":"),
		DNS: in.DNS, DNSSearch: in.DNSSearch, DNSOptions: in.DNSOpts, Groups: in.GroupAdd, Security: in.SecurityOpt,
		Sysctls: maps.Clone(in.Sysctls), ShmBytes: int64(in.ShmSize), CPUShares: in.CPUShares, CPUSet: in.CPUSet,
	}
	if in.Build != nil {
		s.build(in.Build)
	} else if s.out.Container.Image == "" {
		s.fail("image", CodeRequired, "a service needs an image")
	}
	slices.Sort(s.out.ExtraHosts)
	if in.StopGracePeriod != nil {
		seconds := int(math.Ceil(time.Duration(*in.StopGracePeriod).Seconds()))
		s.out.StopTimeout = &seconds
	}
	for _, address := range in.DNS {
		if _, err := netip.ParseAddr(address); err != nil {
			s.fail("dns", CodeInvalid, address+" is not an IP address")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(in.Sysctls)) {
		if !ownSysctl(name) {
			s.fail("sysctls."+name, CodeUnsupportedValue, "it is a setting of the whole server, and a container cannot change it")
		}
	}

	s.environment()
	s.scale()
	s.limits()
	s.restart()
	s.pullPolicy()
	s.dependencies()
	s.connections()
	s.ports()
	s.mounts()
	s.files()
	s.health()
	s.logging()
	s.devices()
	s.ulimits()
	return s.out
}

// ownSysctls are the settings of the kernel that each container has apart.
var ownSysctls = strings.Fields(`
	kernel.domainname kernel.msgmax kernel.msgmnb kernel.msgmni kernel.sem
	kernel.shmall kernel.shmmax kernel.shmmni kernel.shm_rmid_forced
`)

// ownSysctl says whether a setting of the kernel only changes the container.
// Docker refuses the others too, but only when the container starts.
func ownSysctl(name string) bool {
	name = strings.ReplaceAll(name, "/", ".")
	return strings.HasPrefix(name, "net.") || strings.HasPrefix(name, "fs.mqueue.") || slices.Contains(ownSysctls, name)
}

// environment joins the variables of the stack, if the service asks for them
// with env_file, and the ones of the service, which win.
func (s *serviceConverter) environment() {
	values := map[string]string{}
	for i, file := range s.in.EnvFiles {
		if path.Clean(file.Path) != variablesFile {
			s.fail(fmt.Sprintf("env_file[%d]", i), CodeUnsupportedValue, "only .env works here, which are the variables of the stack")
			continue
		}
		for name, value := range s.project.Environment {
			// These two are of Docker Compose, and not of the application.
			if name != "COMPOSE_PROJECT_NAME" && name != "COMPOSE_PROFILES" {
				values[name] = value
			}
		}
	}
	for name, value := range s.in.Environment {
		if value != nil {
			values[name] = *value
			continue
		}
		// A name without a value takes the one of the stack, or none.
		if own, found := s.project.Environment[name]; found {
			values[name] = own
		} else {
			delete(values, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		s.out.Container.Env = append(s.out.Container.Env, docker.EnvVar{Name: name, Value: values[name]})
	}
}

func (s *serviceConverter) scale() {
	s.out.Replicas = 1
	if deploy := s.in.Deploy; deploy != nil {
		if deploy.Mode != "" && deploy.Mode != "replicated" {
			s.fail("deploy.mode", CodeUnsupportedValue, "only replicated works on one server")
		}
		if deploy.Replicas != nil {
			s.out.Replicas = *deploy.Replicas
		}
	}
	if s.in.Scale != nil {
		s.out.Replicas = *s.in.Scale
	}
	if s.out.Replicas < 0 {
		s.fail("scale", CodeInvalid, "it cannot be negative")
		s.out.Replicas = 0
	}
	if s.out.Replicas > 1 && s.in.ContainerName != "" {
		s.fail("container_name", CodeInvalid, "several containers cannot have the same name")
	}
}

func (s *serviceConverter) limits() {
	out := &s.out
	out.Container.MemoryBytes, out.Container.CPUs = int64(s.in.MemLimit), float64(s.in.CPUS)
	out.MemoryReserveBytes, out.MemorySwapBytes, out.Processes = int64(s.in.MemReservation), int64(s.in.MemSwapLimit), s.in.PidsLimit
	if deploy := s.in.Deploy; deploy != nil {
		if limits := deploy.Resources.Limits; limits != nil {
			out.Container.MemoryBytes = cmp.Or(int64(limits.MemoryBytes), out.Container.MemoryBytes)
			out.Container.CPUs = cmp.Or(float64(limits.NanoCPUs), out.Container.CPUs)
			out.Processes = cmp.Or(limits.Pids, out.Processes)
		}
		if reserved := deploy.Resources.Reservations; reserved != nil {
			out.MemoryReserveBytes = cmp.Or(int64(reserved.MemoryBytes), out.MemoryReserveBytes)
		}
	}
	// The parser has the number with fewer decimals, so 0.1 arrives as
	// 0.10000000149.
	out.Container.CPUs = math.Round(out.Container.CPUs*1e4) / 1e4
}

func (s *serviceConverter) restart() {
	container := &s.out.Container
	policy, retries, limited := strings.Cut(s.in.Restart, ":")
	switch policy {
	case "":
		if s.in.Deploy != nil && s.in.Deploy.RestartPolicy != nil {
			s.deployRestart(s.in.Deploy.RestartPolicy)
		}
	case docker.RestartNo, docker.RestartAlways, docker.RestartUnlessStopped:
		container.RestartPolicy = policy
		if limited {
			s.fail("restart", CodeInvalid, "only on-failure has a number of tries")
		}
	case docker.RestartOnFailure:
		container.RestartPolicy = policy
		if limited {
			tries, err := strconv.Atoi(retries)
			if err != nil || tries < 0 {
				s.fail("restart", CodeInvalid, "the number of tries is not valid")
			}
			container.MaxRetries = tries
		}
	default:
		s.fail("restart", CodeUnsupportedValue, "it is no, always, on-failure or unless-stopped")
	}
}

func (s *serviceConverter) deployRestart(policy *types.RestartPolicy) {
	container := &s.out.Container
	switch policy.Condition {
	case "none":
		container.RestartPolicy = docker.RestartNo
	case "", "any":
		container.RestartPolicy = docker.RestartAlways
	case "on-failure":
		container.RestartPolicy = docker.RestartOnFailure
		if policy.MaxAttempts != nil {
			container.MaxRetries = int(min(*policy.MaxAttempts, math.MaxInt32))
		}
	default:
		s.fail("deploy.restart_policy.condition", CodeUnsupportedValue, "it is none, on-failure or any")
	}
}

func (s *serviceConverter) pullPolicy() {
	if s.in.Build != nil {
		// The panel always builds it, and nobody else has it.
		s.out.PullPolicy = docker.PullNever
		return
	}
	switch s.in.PullPolicy {
	case "", "missing", "if_not_present":
		s.out.PullPolicy = docker.PullMissing
	case "always":
		s.out.PullPolicy = docker.PullAlways
	case "never":
		s.out.PullPolicy = docker.PullNever
	default:
		s.fail("pull_policy", CodeUnsupportedValue, "it is always, missing or never")
	}
}

func (s *serviceConverter) dependencies() {
	for _, name := range slices.Sorted(maps.Keys(s.in.DependsOn)) {
		dependency := s.in.DependsOn[name]
		if _, found := s.project.Services[name]; !found {
			// The parser checks the required ones, so this one is optional,
			// or its profile is not active.
			if dependency.Required {
				s.fail("depends_on."+name, CodeInvalid, "the service is not in the stack, or its profile is not active")
			}
			continue
		}
		condition := cmp.Or(dependency.Condition, docker.WaitStarted)
		if condition != docker.WaitStarted && condition != docker.WaitHealthy && condition != docker.WaitCompleted {
			s.fail("depends_on."+name+".condition", CodeUnsupportedValue, "it is service_started, service_healthy or service_completed_successfully")
		}
		s.out.DependsOn = append(s.out.DependsOn, docker.StackDependency{
			Service: name, Condition: condition, Optional: !dependency.Required, Restart: dependency.Restart,
		})
	}
}

func (s *serviceConverter) connections() {
	if s.in.NetworkMode != "" {
		return
	}
	names := slices.SortedFunc(maps.Keys(s.in.Networks), func(a, b string) int {
		return cmp.Or(cmp.Compare(priorityOf(s.in.Networks[b]), priorityOf(s.in.Networks[a])), cmp.Compare(a, b))
	})
	for _, name := range names {
		connection := docker.StackConnection{Network: s.networks[name], Aliases: []string{s.out.Name}}
		if own := s.in.Networks[name]; own != nil {
			for _, alias := range own.Aliases {
				if !slices.Contains(connection.Aliases, alias) {
					connection.Aliases = append(connection.Aliases, alias)
				}
			}
			connection.IPv4, connection.IPv6 = own.Ipv4Address, own.Ipv6Address
			for field, address := range map[string]string{"ipv4_address": own.Ipv4Address, "ipv6_address": own.Ipv6Address} {
				if _, err := netip.ParseAddr(address); address != "" && err != nil {
					s.fail("networks."+name+"."+field, CodeInvalid, "it is not an IP address")
				}
			}
		}
		s.out.Networks = append(s.out.Networks, connection)
	}
}

func priorityOf(n *types.ServiceNetworkConfig) int {
	if n == nil {
		return 0
	}
	return n.Priority
}

func (s *serviceConverter) ports() {
	for i, text := range s.in.Expose {
		field := fmt.Sprintf("expose[%d]", i)
		number, protocol, _ := strings.Cut(text, "/")
		protocol = strings.ToLower(cmp.Or(protocol, "tcp"))
		first, last, isRange := strings.Cut(number, "-")
		if !isRange {
			last = first
		}
		from, err := strconv.ParseUint(first, 10, 16)
		to, err2 := strconv.ParseUint(last, 10, 16)
		if err != nil || err2 != nil || from == 0 || to < from || !slices.Contains(protocols, protocol) {
			s.fail(field, CodeInvalid, "it is a port, as 80 or 53/udp")
			continue
		}
		if s.exposed += int(to-from) + 1; s.exposed > maxPorts {
			s.fail(field, CodeTooMany, errTooManyPorts.Error())
			return
		}
		for port := from; port <= to; port++ {
			s.out.Expose = append(s.out.Expose, fmt.Sprintf("%d/%s", port, protocol))
		}
	}
	for i, port := range s.in.Ports {
		field := fmt.Sprintf("ports[%d]", i)
		out := docker.PublishedPort{HostIP: port.HostIP, Protocol: strings.ToLower(cmp.Or(port.Protocol, "tcp"))}
		if port.HostIP != "" {
			if _, err := netip.ParseAddr(port.HostIP); err != nil {
				s.fail(field, CodeInvalid, port.HostIP+" is not an IP address")
			}
		}
		if !slices.Contains(protocols, out.Protocol) {
			s.fail(field, CodeUnsupportedValue, "the protocol is tcp, udp or sctp")
		}
		if port.Target == 0 || port.Target > math.MaxUint16 {
			s.fail(field, CodeInvalid, "a port is a number from 1 to 65535")
			continue
		}
		out.ContainerPort = uint16(port.Target)
		if port.Published != "" {
			number, err := strconv.ParseUint(port.Published, 10, 16)
			if err != nil {
				// A range lets Docker choose one of it, and the panel could
				// not say which.
				s.fail(field, CodeUnsupportedValue, "the port of the server is one number, or none")
				continue
			}
			out.HostPort = uint16(number)
		}
		if out.HostPort != 0 && s.out.Replicas > 1 {
			s.fail(field, CodeInvalid, "several containers cannot use the same port of the server")
		}
		s.out.Container.Ports = append(s.out.Container.Ports, out)
	}
}

func (s *serviceConverter) mounts() {
	used := map[string]bool{}
	add := func(field string, m docker.StackMount) {
		m.Target = path.Clean(m.Target)
		if !path.IsAbs(m.Target) {
			s.fail(field, CodeInvalid, "the path inside the container starts with /")
			return
		}
		if used[m.Target] {
			s.fail(field, CodeInvalid, "another line uses the path "+m.Target)
			return
		}
		used[m.Target] = true
		s.out.Mounts = append(s.out.Mounts, m)
	}

	for i, v := range s.in.Volumes {
		field := fmt.Sprintf("volumes[%d]", i)
		m := docker.StackMount{MountSpec: docker.MountSpec{Type: v.Type, Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly}}
		switch v.Type {
		case types.VolumeTypeVolume:
			if v.Source != "" {
				name, found := s.volumes[v.Source]
				if !found {
					s.fail(field, CodeInvalid, "the volume "+v.Source+" is not in the volumes of the file")
					continue
				}
				m.Source = name
			}
			if v.Volume != nil {
				m.NoCopy, m.Subpath = v.Volume.NoCopy, v.Volume.Subpath
			}
		case types.VolumeTypeBind:
			if !path.IsAbs(v.Source) {
				s.fail(field, CodeRelativePath, v.Source+" is not a complete path of the server")
				continue
			}
			m.CreatePath = v.Bind == nil || bool(v.Bind.CreateHostPath)
			if v.Bind != nil {
				m.Propagation = v.Bind.Propagation
			}
		case types.VolumeTypeTmpfs:
			m.Source = ""
			if v.Tmpfs != nil {
				m.Size, m.Mode = int64(v.Tmpfs.Size), v.Tmpfs.Mode
			}
		default:
			s.fail(field+".type", CodeUnsupportedValue, "it is volume, bind or tmpfs")
			continue
		}
		add(field, m)
	}
	for i, text := range s.in.Tmpfs {
		field := fmt.Sprintf("tmpfs[%d]", i)
		target, options, _ := strings.Cut(text, ":")
		m := docker.StackMount{MountSpec: docker.MountSpec{Type: docker.MountTmpfs, Target: target}}
		if !s.tmpfsOptions(&m, options) {
			s.fail(field, CodeUnsupportedValue, "the options of a tmpfs are size, mode, ro and rw")
			continue
		}
		add(field, m)
	}
}

// tmpfsOptions reads the options of the short form of a tmpfs, as
// "size=64m,mode=1777".
func (s *serviceConverter) tmpfsOptions(m *docker.StackMount, text string) bool {
	for _, option := range splitList(text) {
		name, value, _ := strings.Cut(option, "=")
		switch name {
		case "rw":
		case "ro":
			m.ReadOnly = true
		case "size":
			var size types.UnitBytes
			if err := size.DecodeMapstructure(value); err != nil {
				return false
			}
			m.Size = int64(size)
		case "mode":
			mode, err := strconv.ParseUint(value, 8, 32)
			if err != nil {
				return false
			}
			m.Mode = uint32(mode)
		default:
			return false
		}
	}
	return true
}

// files gives the service its configs and secrets. Their content is in the
// file or in the variables.
func (s *serviceConverter) files() {
	for i, reference := range s.in.Configs {
		field := fmt.Sprintf("configs[%d]", i)
		source := s.project.Configs[reference.Source]
		target := cmp.Or(reference.Target, "/"+reference.Source)
		s.file(field, types.FileReferenceConfig(reference), types.FileObjectConfig(source), target)
	}
	for i, reference := range s.in.Secrets {
		field := fmt.Sprintf("secrets[%d]", i)
		source := s.project.Secrets[reference.Source]
		target := cmp.Or(reference.Target, reference.Source)
		if !path.IsAbs(target) {
			target = "/run/secrets/" + target
		}
		s.file(field, types.FileReferenceConfig(reference), types.FileObjectConfig(source), target)
	}
}

func (s *serviceConverter) file(field string, reference types.FileReferenceConfig, source types.FileObjectConfig, target string) {
	out := docker.StackFile{Path: path.Clean(target), Content: source.Content, Mode: 0o444}
	if source.Content == "" && source.Environment != "" {
		out.Content = s.project.Environment[source.Environment]
	}
	if !path.IsAbs(out.Path) || out.Path == "/" {
		s.fail(field, CodeInvalid, "the path inside the container starts with /")
		return
	}
	for _, m := range s.out.Mounts {
		if m.Type == docker.MountTmpfs && strings.HasPrefix(out.Path, strings.TrimSuffix(m.Target, "/")+"/") {
			s.fail(field, CodeInvalid, "the container cannot see it: "+m.Target+" is a tmpfs, which starts empty")
			return
		}
	}
	if s.out.Container.ReadOnlyRootfs {
		s.fail(field, CodeUnsupportedValue, "Docker cannot put a file in a container with read_only")
		return
	}
	if reference.Mode != nil {
		out.Mode = uint32(*reference.Mode)
	}
	for id, text := range map[*int]string{&out.UID: reference.UID, &out.GID: reference.GID} {
		if text == "" {
			continue
		}
		number, err := strconv.Atoi(text)
		if err != nil || number < 0 {
			s.fail(field, CodeUnsupportedValue, "uid and gid are numbers")
			return
		}
		*id = number
	}
	s.out.Files = append(s.out.Files, out)
}

func (s *serviceConverter) health() {
	in := s.in.HealthCheck
	if in == nil {
		return
	}
	if in.Disable {
		s.out.Health = &docker.HealthCheck{Test: []string{"NONE"}}
		return
	}
	out := &docker.HealthCheck{Test: slices.Clone(in.Test)}
	for target, value := range map[*time.Duration]*types.Duration{
		&out.Interval: in.Interval, &out.Timeout: in.Timeout, &out.StartPeriod: in.StartPeriod, &out.StartInterval: in.StartInterval,
	} {
		if value != nil {
			*target = time.Duration(*value)
		}
	}
	if in.Retries != nil {
		out.Retries = int(min(*in.Retries, math.MaxInt32))
	}
	s.out.Health = out
}

func (s *serviceConverter) logging() {
	if s.in.Logging == nil {
		return
	}
	if driver := s.in.Logging.Driver; driver != "" && !slices.Contains(logDrivers, driver) {
		s.fail("logging.driver", CodeUnsupportedValue, "it is "+strings.Join(logDrivers, ", "))
		return
	}
	for _, name := range slices.Sorted(maps.Keys(s.in.Logging.Options)) {
		if !slices.Contains(logOptions, name) {
			s.fail("logging.options."+name, CodeUnsupportedValue, "the options are "+strings.Join(logOptions, ", "))
		}
	}
	s.out.LogDriver, s.out.LogOptions = s.in.Logging.Driver, maps.Clone(s.in.Logging.Options)
}

func (s *serviceConverter) devices() {
	for _, device := range s.in.Devices {
		s.out.Container.Devices = append(s.out.Container.Devices, docker.DeviceSpec{
			HostPath: device.Source, ContainerPath: device.Target, Permissions: device.Permissions,
		})
	}
}

var ulimitName = regexp.MustCompile(`^[a-z]+$`)

func (s *serviceConverter) ulimits() {
	for _, name := range slices.Sorted(maps.Keys(s.in.Ulimits)) {
		limit := s.in.Ulimits[name]
		if limit == nil || !ulimitName.MatchString(name) {
			s.fail("ulimits."+name, CodeInvalid, "it is not a limit")
			continue
		}
		out := docker.Ulimit{Name: name, Soft: int64(limit.Soft), Hard: int64(limit.Hard)}
		if limit.Single != 0 {
			out.Soft, out.Hard = int64(limit.Single), int64(limit.Single)
		}
		s.out.Ulimits = append(s.out.Ulimits, out)
	}
}
