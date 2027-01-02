package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// PublishedPort is a port of a container, and where the server publishes it.
type PublishedPort struct {
	HostIP        string `json:"hostIp" doc:"Empty means every address of the server."`
	HostPort      int    `json:"hostPort" doc:"Zero means that the port is not published on the server."`
	ContainerPort int    `json:"containerPort"`
	Protocol      string `json:"protocol" doc:"tcp, udp or sctp."`
}

func publishedPorts(ports []docker.PublishedPort) []PublishedPort {
	out := make([]PublishedPort, 0, len(ports))
	for _, p := range ports {
		out = append(out, PublishedPort{HostIP: p.HostIP, HostPort: int(p.HostPort), ContainerPort: int(p.ContainerPort), Protocol: p.Protocol})
	}
	return out
}

// ContainerSummary is a container in a list.
type ContainerSummary struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Image    string          `json:"image"`
	ImageID  string          `json:"imageId"`
	State    string          `json:"state" enum:"created,running,paused,restarting,removing,exited,dead"`
	Status   string          `json:"status" doc:"What Docker says about the state, in English, as \"Up 3 hours\"."`
	Health   string          `json:"health" doc:"\"starting\", \"healthy\" or \"unhealthy\". Empty for a container without a health check."`
	Created  time.Time       `json:"createdAt"`
	Ports    []PublishedPort `json:"ports"`
	Networks []string        `json:"networks"`
	Stack    string          `json:"stack" doc:"The name of the stack that has the container, or nothing."`
	Service  string          `json:"service" doc:"The service of that stack."`
	Pod      string          `json:"pod" doc:"The name of its pod. Only Podman has them."`
	Self     bool            `json:"self" doc:"Whether it is the container of the panel. The panel does not change that one."`
}

func containerSummaryOf(c docker.ContainerSummary) ContainerSummary {
	return ContainerSummary{
		ID: c.ID, Name: c.Name, Image: c.Image, ImageID: c.ImageID, State: c.State, Status: c.Status, Health: c.Health,
		Created: c.Created, Ports: publishedPorts(c.Ports), Networks: append([]string{}, c.Networks...),
		Stack: c.Project, Service: c.Service, Pod: c.Pod, Self: c.Self,
	}
}

// EnvVar is an environment variable.
type EnvVar struct {
	Name  string  `json:"name" pattern:"^[^=\\x00]+$" maxLength:"512"`
	Value *string `json:"value" maxLength:"131072" doc:"Null when the role of the user does not let it see the values. It is required to create or change a container."`
}

// PortBinding publishes a port of a container on the server.
type PortBinding struct {
	HostIP        string `json:"hostIp,omitempty" maxLength:"45" doc:"An address of the server. Without it, every address."`
	HostPort      int    `json:"hostPort,omitempty" minimum:"0" maximum:"65535" doc:"Without it, Docker chooses one."`
	ContainerPort int    `json:"containerPort" minimum:"1" maximum:"65535"`
	Protocol      string `json:"protocol,omitempty" enum:"tcp,udp,sctp" doc:"Without it, tcp."`
}

// Mount gives a container a volume, a path of the server or a place in
// memory.
type Mount struct {
	Type     string `json:"type" enum:"volume,bind,tmpfs" doc:"\"bind\" is a path of the server, and it needs the permission host.access."`
	Source   string `json:"source,omitempty" maxLength:"4096" doc:"The name of the volume, or the path of the server. A tmpfs has none."`
	Target   string `json:"target" pattern:"^/" maxLength:"4096" doc:"The path inside the container."`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// Device gives a device of the server to a container.
type Device struct {
	HostPath      string `json:"hostPath" pattern:"^/" maxLength:"4096"`
	ContainerPath string `json:"containerPath,omitempty" pattern:"^/" maxLength:"4096" doc:"Without it, the same path."`
	Permissions   string `json:"permissions,omitempty" pattern:"^[rwm]{1,3}$" doc:"Some of r, w and m: read, write and create. Without it, all of them."`
}

// ContainerConfig is what a person decides about a container. What it does
// not say comes from the image or from Docker.
type ContainerConfig struct {
	Name       string            `json:"name" pattern:"^[a-zA-Z0-9][a-zA-Z0-9_.-]+$" maxLength:"128" example:"web"`
	Image      string            `json:"image" minLength:"1" maxLength:"512" example:"nginx:alpine" doc:"It has to be in the engine. Pull it first."`
	Entrypoint []string          `json:"entrypoint,omitempty" maxItems:"256" maxLength:"32768" doc:"Without it, the one of the image. A user without the permission secrets.read does not receive it."`
	Command    []string          `json:"command,omitempty" maxItems:"256" maxLength:"32768" doc:"Without it, the one of the image. A user without the permission secrets.read does not receive it."`
	WorkingDir string            `json:"workingDir,omitempty" pattern:"^/" maxLength:"4096"`
	User       string            `json:"user,omitempty" maxLength:"128" doc:"A name or a number, with a group after a colon if it needs one."`
	Hostname   string            `json:"hostname,omitempty" pattern:"^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$" maxLength:"253"`
	Env        []EnvVar          `json:"env,omitempty" maxItems:"1000"`
	Labels     map[string]string `json:"labels,omitempty" doc:"Their values are empty for a user without the permission secrets.read."`
	Ports      []PortBinding     `json:"ports,omitempty" maxItems:"500"`
	Mounts     []Mount           `json:"mounts,omitempty" maxItems:"200"`
	Networks   []string          `json:"networks,omitempty" maxItems:"50" minLength:"1" maxLength:"256" doc:"The names of the networks, the main one first. Without them, the default one of Docker. \"host\", which needs the permission host.access, \"none\" and \"container:NAME\" go alone."`

	RestartPolicy string  `json:"restartPolicy,omitempty" enum:"no,always,unless-stopped,on-failure" doc:"Without it, no."`
	MaxRetries    int     `json:"maxRetries,omitempty" minimum:"0" maximum:"1000000" doc:"How many times on-failure tries. Without it, there is no limit."`
	MemoryBytes   int64   `json:"memoryBytes,omitempty" minimum:"0" doc:"The limit of memory. Without it, there is none."`
	CPUs          float64 `json:"cpus,omitempty" minimum:"0" maximum:"4096" doc:"The limit of processors, as 1.5. Without it, there is none."`

	TTY            bool `json:"tty,omitempty" doc:"Gives the main process a terminal."`
	Interactive    bool `json:"interactive,omitempty" doc:"Keeps the input of the main process open."`
	Init           bool `json:"init,omitempty" doc:"Runs a small process first, which ends the ones that others leave behind."`
	ReadOnlyRootfs bool `json:"readOnlyRootfs,omitempty" doc:"The container can only write to its mounts."`

	Privileged bool     `json:"privileged,omitempty" doc:"It needs the permission host.access."`
	CapAdd     []string `json:"capAdd,omitempty" maxItems:"64" pattern:"^[A-Za-z_]+$" doc:"Capabilities of the kernel to add. It needs the permission host.access."`
	CapDrop    []string `json:"capDrop,omitempty" maxItems:"64" pattern:"^[A-Za-z_]+$" doc:"Capabilities of the kernel to take away."`
	Devices    []Device `json:"devices,omitempty" maxItems:"100" doc:"It needs the permission host.access."`
	HostPID    bool     `json:"hostPid,omitempty" doc:"Shares the processes of the server. It needs the permission host.access."`
	HostIPC    bool     `json:"hostIpc,omitempty" doc:"Shares the memory between processes of the server. It needs the permission host.access."`
}

// ContainerNetwork is the connection of a container to a network.
type ContainerNetwork struct {
	Name       string   `json:"name"`
	ID         string   `json:"id"`
	IPAddress  string   `json:"ipAddress" doc:"Empty while the container does not run."`
	IPv6       string   `json:"ipv6Address"`
	Gateway    string   `json:"gateway"`
	MACAddress string   `json:"macAddress"`
	Aliases    []string `json:"aliases" doc:"The names that other containers of the network can use for it."`
}

// ContainerMount is what a container sees at a path.
type ContainerMount struct {
	Type     string `json:"type" doc:"volume, bind, tmpfs or another one of Docker."`
	Name     string `json:"name" doc:"The name of the volume."`
	Source   string `json:"source" doc:"The path of the server."`
	Target   string `json:"target"`
	Driver   string `json:"driver"`
	ReadOnly bool   `json:"readOnly"`
}

// ContainerDetail describes a container.
type ContainerDetail struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	State        string     `json:"state" enum:"created,running,paused,restarting,removing,exited,dead"`
	Health       string     `json:"health" doc:"\"starting\", \"healthy\" or \"unhealthy\". Empty for a container without a health check."`
	ExitCode     int        `json:"exitCode" doc:"The code of the last time that it ended."`
	Error        string     `json:"error" doc:"Why Docker could not start it, in English. It can have the command, so it is empty for a user without the permission secrets.read."`
	OutOfMemory  bool       `json:"outOfMemory" doc:"Whether the system ended it because it used too much memory."`
	RestartCount int        `json:"restartCount"`
	Created      time.Time  `json:"createdAt"`
	StartedAt    *time.Time `json:"startedAt" doc:"Null when it never started."`
	FinishedAt   *time.Time `json:"finishedAt" doc:"Null when it never ended."`
	ImageID      string     `json:"imageId"`
	Platform     string     `json:"platform"`
	LogDriver    string     `json:"logDriver"`
	AutoRemove   bool       `json:"autoRemove" doc:"Whether it deletes itself when it stops."`

	Config   ContainerConfig    `json:"config" doc:"What a person decided about it. Changing the container starts from here."`
	ImageEnv []EnvVar           `json:"imageEnv" doc:"The environment variables that come from the image."`
	Ports    []PublishedPort    `json:"ports" doc:"The ports that are published now."`
	Networks []ContainerNetwork `json:"networks"`
	Mounts   []ContainerMount   `json:"mounts"`

	HostAccess []string `json:"hostAccess" doc:"The options that give it access to the server. With any of them, only a user with the permission host.access can change it, delete it or open a terminal in it."`
	Stack      string   `json:"stack" doc:"The name of the stack that has the container, or nothing."`
	Service    string   `json:"service"`
	InStack    bool     `json:"inStack" doc:"Whether a stack of the panel has it. Then its configuration changes with the stack, and not by itself."`
	Pod        string   `json:"pod" doc:"The name of its pod. Only Podman has them. Then the panel only changes what does not need a new container."`
	Self       bool     `json:"self" doc:"Whether it is the container of the panel. The panel does not change that one."`
}

// ContainerChange is the result of creating or changing a container.
type ContainerChange struct {
	ID        string   `json:"id"`
	Recreated bool     `json:"recreated" doc:"Whether the change needed a new container, with another identifier."`
	Warnings  []string `json:"warnings" doc:"What Docker said about the change, in English."`
}

func changeOf(change docker.ContainerChange) ContainerChange {
	return ContainerChange{ID: change.ID, Recreated: change.Recreated, Warnings: append([]string{}, change.Warnings...)}
}

// LogLine is a line that a container wrote.
type LogLine struct {
	Time   time.Time `json:"at"`
	Stream string    `json:"stream" enum:"stdout,stderr"`
	Text   string    `json:"text" doc:"It can have the codes that terminals use for colors."`
}

// LogBatch are some lines of the log of a container, in order.
type LogBatch struct {
	Lines []LogLine `json:"lines"`
}

// ContainerUsage is the use of resources of a container at one moment. The
// bytes of the network and of the disk are the ones since it started.
type ContainerUsage struct {
	Time            time.Time `json:"at"`
	CPUPercent      float64   `json:"cpuPercent" doc:"100 is one processor, so it can be more."`
	CPUs            int       `json:"cpus" doc:"The processors of the server."`
	MemoryBytes     int64     `json:"memoryBytes"`
	MemoryLimit     int64     `json:"memoryLimit" doc:"The limit of the container, or the memory of the server."`
	NetworkReceived int64     `json:"networkReceived"`
	NetworkSent     int64     `json:"networkSent"`
	BlockRead       int64     `json:"blockRead"`
	BlockWritten    int64     `json:"blockWritten"`
	Processes       int64     `json:"processes"`
}

// ContainersUsage is how much the containers that run use at one moment, for
// comparing them.
type ContainersUsage struct {
	MemoryTotal int64           `json:"memoryTotal" doc:"The memory of the server."`
	Containers  []ContainerLoad `json:"containers" doc:"The containers that run. One that just started is in the next sample."`
}

// ContainerLoad is how much one container uses.
type ContainerLoad struct {
	ID          string  `json:"id"`
	CPUPercent  float64 `json:"cpuPercent" doc:"100 is one processor, so it can be more."`
	MemoryBytes int64   `json:"memoryBytes"`
}

type containerInput struct {
	ID string `path:"id" doc:"The identifier or the name of the container."`
}

func moment(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}

// envVars writes environment variables. Their values are only for who can
// see them.
func envVars(vars []docker.EnvVar, visible bool) []EnvVar {
	out := make([]EnvVar, 0, len(vars))
	for _, v := range vars {
		entry := EnvVar{Name: v.Name}
		if visible {
			value := v.Value
			entry.Value = &value
		}
		out = append(out, entry)
	}
	return out
}

func detailOf(c docker.Container, secrets bool) ContainerDetail {
	s := c.Spec
	config := ContainerConfig{
		Name: s.Name, Image: s.Image, WorkingDir: s.WorkingDir, User: s.User,
		Hostname: s.Hostname, Env: envVars(s.Env, secrets), Labels: labels(s.Labels, secrets), Networks: s.Networks,
		RestartPolicy: s.RestartPolicy, MaxRetries: s.MaxRetries, MemoryBytes: s.MemoryBytes, CPUs: s.CPUs,
		TTY: s.TTY, Interactive: s.Interactive, Init: s.Init, ReadOnlyRootfs: s.ReadOnlyRootfs,
		Privileged: s.Privileged, CapAdd: s.CapAdd, CapDrop: s.CapDrop, HostPID: s.HostPID, HostIPC: s.HostIPC,
	}
	if secrets {
		// Many programs take their passwords as arguments.
		config.Entrypoint, config.Command = s.Entrypoint, s.Command
	}
	for _, p := range s.Ports {
		config.Ports = append(config.Ports, PortBinding{HostIP: p.HostIP, HostPort: int(p.HostPort), ContainerPort: int(p.ContainerPort), Protocol: p.Protocol})
	}
	for _, m := range s.Mounts {
		config.Mounts = append(config.Mounts, Mount{Type: m.Type, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly})
	}
	for _, d := range s.Devices {
		config.Devices = append(config.Devices, Device{HostPath: d.HostPath, ContainerPath: d.ContainerPath, Permissions: d.Permissions})
	}

	out := ContainerDetail{
		ID: c.ID, Name: c.Name, State: c.State, Health: c.Health, ExitCode: c.ExitCode, OutOfMemory: c.OutOfMemory,
		RestartCount: c.RestartCount, Created: c.Created, StartedAt: moment(c.StartedAt), FinishedAt: moment(c.FinishedAt),
		ImageID: c.ImageID, Platform: c.Platform, LogDriver: c.LogDriver, AutoRemove: c.AutoRemove,
		Config: config, ImageEnv: envVars(c.ImageEnv, secrets), Ports: publishedPorts(c.Ports),
		Networks: []ContainerNetwork{}, Mounts: []ContainerMount{},
		HostAccess: append([]string{}, c.HostAccess...), Stack: c.Project, Service: c.Service, Pod: c.Pod, Self: c.Self,
	}
	if secrets {
		// Docker repeats here the command that it could not run.
		out.Error = c.Error
	}
	for _, n := range c.Networks {
		out.Networks = append(out.Networks, ContainerNetwork{
			Name: n.Name, ID: n.ID, IPAddress: n.IPAddress, IPv6: n.IPv6, Gateway: n.Gateway, MACAddress: n.MACAddress,
			Aliases: append([]string{}, n.Aliases...),
		})
	}
	for _, m := range c.Mounts {
		out.Mounts = append(out.Mounts, ContainerMount{Type: m.Type, Name: m.Name, Source: m.Source, Target: m.Target, Driver: m.Driver, ReadOnly: m.ReadOnly})
	}
	return out
}

// indexed names a field of an element of a list, as "ports[0].hostPort".
func indexed(list string, i int, field string) string {
	return list + "[" + strconv.Itoa(i) + "]." + field
}

// invalidFields refuses a request because of some of its fields.
func invalidFields(problems []spec.FieldError) error {
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: problems}
}

// minMemory is the least memory that Docker accepts as a limit.
const minMemory = 6 << 20

var volumeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// specFrom checks a configuration and turns it into the one of the engine.
// The rules of the fields were checked before: these are the ones between
// fields. Docker would refuse the same mistakes, with worse explanations.
func specFrom(config ContainerConfig) (docker.ContainerSpec, error) {
	var problems []spec.FieldError
	fail := func(field, code, detail string) {
		problems = append(problems, spec.FieldError{Field: field, Code: code, Detail: detail})
	}

	out := docker.ContainerSpec{
		Name: config.Name, Image: config.Image, Entrypoint: config.Entrypoint, Command: config.Command, WorkingDir: config.WorkingDir,
		User: config.User, Hostname: config.Hostname, Labels: config.Labels, Networks: config.Networks,
		RestartPolicy: config.RestartPolicy, MaxRetries: config.MaxRetries, MemoryBytes: config.MemoryBytes, CPUs: config.CPUs,
		TTY: config.TTY, Interactive: config.Interactive, Init: config.Init, ReadOnlyRootfs: config.ReadOnlyRootfs,
		Privileged: config.Privileged, CapAdd: config.CapAdd, CapDrop: config.CapDrop, HostPID: config.HostPID, HostIPC: config.HostIPC,
	}

	names := map[string]bool{}
	for i, v := range config.Env {
		if names[v.Name] {
			fail(indexed("env", i, "name"), "duplicate", "another variable has this name")
		}
		names[v.Name] = true
		out.Env = append(out.Env, docker.EnvVar{Name: v.Name, Value: *v.Value})
	}

	published := map[PortBinding]bool{}
	for i, p := range config.Ports {
		if p.Protocol == "" {
			p.Protocol = "tcp"
		}
		if p.HostIP != "" {
			if _, err := netip.ParseAddr(p.HostIP); err != nil {
				fail(indexed("ports", i, "hostIp"), "invalid_format", "it is not an IP address")
			}
		}
		// The same port of the server cannot go to two places. When Docker
		// chooses it, only the port of the container counts.
		key := PortBinding{HostIP: p.HostIP, HostPort: p.HostPort, Protocol: p.Protocol}
		if p.HostPort == 0 {
			key.ContainerPort = p.ContainerPort
		}
		if published[key] {
			field := "hostPort"
			if p.HostPort == 0 {
				field = "containerPort"
			}
			fail(indexed("ports", i, field), "duplicate", "another line uses this port")
		}
		published[key] = true
		out.Ports = append(out.Ports, docker.PublishedPort{
			HostIP: p.HostIP, HostPort: uint16(p.HostPort), ContainerPort: uint16(p.ContainerPort), Protocol: p.Protocol, //nolint:gosec // the rules limit both
		})
	}

	targets := map[string]bool{}
	for i, m := range config.Mounts {
		source := indexed("mounts", i, "source")
		switch {
		case m.Type == docker.MountTmpfs && m.Source != "":
			fail(source, "not_allowed", "a tmpfs has no source")
		case m.Type != docker.MountTmpfs && m.Source == "":
			fail(source, "required", "the field is required")
		case m.Type == docker.MountVolume && !volumeName.MatchString(m.Source):
			fail(source, "invalid_volume", "it is not the name of a volume")
		case m.Type == docker.MountBind && !strings.HasPrefix(m.Source, "/"):
			fail(source, "invalid_path", "it is not an absolute path")
		}
		if targets[m.Target] {
			fail(indexed("mounts", i, "target"), "duplicate", "another line uses this path")
		}
		targets[m.Target] = true
		out.Mounts = append(out.Mounts, docker.MountSpec{Type: m.Type, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly})
	}

	for _, name := range config.Networks {
		alone := name == "host" || name == "none" || strings.HasPrefix(name, "container:")
		if alone && len(config.Networks) > 1 {
			fail("networks", "exclusive", name+" cannot go with other networks")
			break
		}
	}
	if config.MemoryBytes > 0 && config.MemoryBytes < minMemory {
		fail("memoryBytes", "too_small", "Docker needs at least 6 MiB")
	}
	for _, d := range config.Devices {
		out.Devices = append(out.Devices, docker.DeviceSpec{HostPath: d.HostPath, ContainerPath: d.ContainerPath, Permissions: d.Permissions})
	}
	if len(problems) > 0 {
		return docker.ContainerSpec{}, invalidFields(problems)
	}
	return out, nil
}

// changeTime is how long creating or changing a container can take. Most of
// it is the time that a container has to stop.
const changeTime = 5 * time.Minute

func registerContainers(reg *spec.Registry, deps Dependencies) {
	read, write, run := string(rbac.ResourcesRead), string(rbac.ResourcesWrite), string(rbac.ContainersRun)

	spec.Handle(reg, spec.Operation{
		ID: "containers.list", Method: http.MethodGet, Path: onServer + "/containers", Tag: tagContainers, Permission: read,
		Summary: "Lists the containers, also the stopped ones.",
	}, func(ctx context.Context, _ *struct{}) ([]ContainerSummary, error) {
		list, err := on(ctx).Engine.Containers(ctx)
		if err != nil {
			return nil, dockerError(err, kindContainer)
		}
		out := make([]ContainerSummary, 0, len(list))
		for _, c := range list {
			out = append(out, containerSummaryOf(c))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "containers.create", Method: http.MethodPost, Path: onServer + "/containers", Tag: tagContainers, Permission: write,
		Status: http.StatusCreated, Timeout: changeTime,
		Summary: "Creates a container and starts it.",
		Description: "The image has to be in the engine: without it, the answer has the code `image.missing`. " +
			"A container that cannot start is deleted again. The options that give access to the server need the permission `host.access` too.",
	}, func(ctx context.Context, in *struct {
		Project int64 `query:"project" minimum:"0" doc:"The project where the container goes. It does not change the name, nor the networks."`
		Body    ContainerConfig
	}) (ContainerChange, error) {
		wanted, err := specFrom(in.Body)
		if err != nil {
			return ContainerChange{}, err
		}
		if err := deps.forProject(ctx, in.Project); err != nil {
			return ContainerChange{}, err
		}
		change, err := on(ctx).Engine.CreateContainer(ctx, wanted, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "container.create", "container", wanted.Name, "image", wanted.Image, "failed", err != nil)
		if err != nil {
			return ContainerChange{}, dockerError(err, kindContainer)
		}
		deps.putNew(ctx, in.Project, store.ProjectContainer, wanted.Name)
		return changeOf(change), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "containers.get", Method: http.MethodGet, Path: onServer + "/containers/{id}", Tag: tagContainers, Permission: read,
		Summary:     "Describes a container.",
		Description: "The values of the environment variables are only there for users with the permission `secrets.read`.",
	}, func(ctx context.Context, in *containerInput) (ContainerDetail, error) {
		c, err := on(ctx).Engine.Container(ctx, in.ID)
		if err != nil {
			return ContainerDetail{}, dockerError(err, kindContainer)
		}
		out := detailOf(c, can(ctx, rbac.SecretsRead))
		if out.InStack, err = on(ctx).Stacks.Manages(ctx, c.Project); err != nil {
			return ContainerDetail{}, err
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "containers.update", Method: http.MethodPut, Path: onServer + "/containers/{id}", Tag: tagContainers, Permission: write,
		Timeout: changeTime,
		Summary: "Changes a container.",
		Description: "The body is the whole configuration, as `config` in the description of the container. " +
			"A new name, new limits or another restart policy apply to the container that exists. Any other change needs a new one: " +
			"it takes the name, the networks and the volumes of the old one, which is deleted when the new one works. " +
			"If the new one does not start, or ends with an error in its first seconds, the old one comes back. " +
			"The containers of a stack of the panel change with their stack: here the answer has the code `container.in_stack`.",
	}, func(ctx context.Context, in *struct {
		ID       string `path:"id" doc:"The identifier or the name of the container."`
		Recreate bool   `query:"recreate" doc:"Makes a new container also when nothing changed, as to use a newer image with the same name."`
		Body     ContainerConfig
	}) (ContainerChange, error) {
		// Whoever cannot see the values would take them away.
		if !can(ctx, rbac.SecretsRead) {
			return ContainerChange{}, spec.Forbidden("auth.forbidden", "changing a container needs the permission secrets.read")
		}
		wanted, err := specFrom(in.Body)
		if err != nil {
			return ContainerChange{}, err
		}
		current, err := on(ctx).Engine.Container(ctx, in.ID)
		if err != nil {
			return ContainerChange{}, dockerError(err, kindContainer)
		}
		// The stack would not know about the change, and the next deployment
		// could keep it or undo it.
		if inStack, err := on(ctx).Stacks.Manages(ctx, current.Project); err != nil {
			return ContainerChange{}, err
		} else if inStack {
			return ContainerChange{}, spec.Conflict("container.in_stack", "the stack "+current.Project+" has this container: change the stack")
		}
		note(ctx, "container", current.Name)
		change, err := on(ctx).Engine.ReplaceContainer(ctx, in.ID, wanted, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess), Recreate: in.Recreate})
		deps.audit(ctx, "container.update", "container", current.Name, "image", wanted.Image, "recreated", change.Recreated, "failed", err != nil)
		if err != nil {
			return ContainerChange{}, dockerError(err, kindContainer)
		}
		if wanted.Name != "" && wanted.Name != current.Name {
			ctx := context.WithoutCancel(ctx)
			err = errors.Join(
				deps.Projects.RenameInProjects(ctx, on(ctx).ID, store.ProjectContainer, current.Name, wanted.Name),
				on(ctx).Proxy.RenameContainer(ctx, current.Name, wanted.Name),
			)
		}
		return changeOf(change), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "containers.delete", Method: http.MethodDelete, Path: onServer + "/containers/{id}", Tag: tagContainers, Permission: write,
		Timeout:     time.Minute,
		Summary:     "Deletes a container.",
		Description: "One that has access to the server needs the permission `host.access` too.",
	}, func(ctx context.Context, in *struct {
		ID      string `path:"id" doc:"The identifier or the name of the container."`
		Force   bool   `query:"force" doc:"Deletes it also if it runs."`
		Volumes bool   `query:"volumes" doc:"Deletes also its volumes without a name."`
	}) (spec.None, error) {
		name := noteContainer(ctx, in.ID)
		err := on(ctx).Engine.RemoveContainer(ctx, in.ID, docker.RemoveOptions{Force: in.Force, Volumes: in.Volumes, AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "container.delete", "container", name, "failed", err != nil)
		if err != nil {
			return spec.None{}, dockerError(err, kindContainer)
		}
		return spec.None{}, deps.Projects.ForgetInProjects(context.WithoutCancel(ctx), on(ctx).ID, store.ProjectContainer, name)
	})

	spec.Handle(reg, spec.Operation{
		ID: "containers.inspect", Method: http.MethodGet, Path: onServer + "/containers/{id}/inspect", Tag: tagContainers, Permission: string(rbac.SecretsRead),
		Summary:     "Returns the description of a container as Docker writes it.",
		Description: "It has the values of the environment variables, so it needs the permission to see them.",
	}, func(ctx context.Context, in *containerInput) (json.RawMessage, error) {
		raw, err := on(ctx).Engine.InspectContainer(ctx, in.ID)
		return raw, dockerError(err, kindContainer)
	})

	const ends = "If Docker deletes the container when it stops, and the container has access to the server, this needs the permission `host.access` too."
	for _, action := range []struct {
		name        docker.Action
		summary     string
		description string
	}{
		{docker.ActionStart, "Starts a container.", ""},
		{docker.ActionStop, "Stops a container, and gives it time to end.", ends},
		{docker.ActionRestart, "Stops a container and starts it again.", ""},
		{docker.ActionPause, "Freezes the processes of a container.", ""},
		{docker.ActionUnpause, "Lets the processes of a paused container go on.", ""},
		{docker.ActionKill, "Ends a container at once, without time to finish.", ends},
	} {
		spec.Handle(reg, spec.Operation{
			ID: "containers." + string(action.name), Method: http.MethodPost, Path: onServer + "/containers/{id}/" + string(action.name),
			Tag: tagContainers, Permission: run, Timeout: changeTime, Summary: action.summary, Description: action.description,
		}, func(ctx context.Context, in *containerInput) (spec.None, error) {
			noteContainer(ctx, in.ID)
			err := on(ctx).Engine.ControlContainer(ctx, in.ID, action.name, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
			return spec.None{}, dockerError(err, kindContainer)
		})
	}

	stream(reg, deps, spec.Operation{
		ID: "containers.logs", Method: http.MethodGet, Path: onServer + "/containers/{id}/logs", Tag: tagContainers, Permission: read,
		Summary: "Follows the log of a container.",
		Description: "It sends the last lines first, and then the new ones while the container runs. The stream ends when the container stops. " +
			"A client that connects again sends the time of the last line that it has. " +
			"The log of the panel itself says who logs in, so it needs the permission `users.manage` too. The one of the proxy says who visits the applications, and needs `domains.manage`. " +
			"What a build says can have a password, and needs `secrets.read`.",
	}, func(ctx context.Context, in *struct {
		ID    string `path:"id" doc:"The identifier or the name of the container."`
		Tail  int    `query:"tail" minimum:"0" maximum:"10000" example:"500" doc:"How many of the last lines to send first. Zero, or nothing, sends only the new ones."`
		Since string `query:"since" format:"date-time" doc:"Sends the lines after this moment. tail has no effect then."`
	}) (func(context.Context, func(LogBatch) error) error, error) {
		options := docker.LogOptions{Tail: in.Tail}
		var err error
		if options.Since, err = sinceFrom(in.Since); err != nil {
			return nil, err
		}
		// Fail with a normal answer when the container does not exist.
		c, err := on(ctx).Engine.Container(ctx, in.ID)
		if err != nil {
			return nil, dockerError(err, kindContainer)
		}
		if c.Self && !can(ctx, rbac.UsersManage) {
			return nil, spec.Forbidden("auth.forbidden", "the log of the panel needs the permission users.manage")
		}
		if c.Name == docker.ProxyName && !can(ctx, rbac.DomainsManage) {
			return nil, spec.Forbidden("auth.forbidden", "the log of the proxy needs the permission domains.manage")
		}
		if c.OfBuild && !can(ctx, rbac.SecretsRead) {
			return nil, spec.Forbidden("auth.forbidden", "what a build says needs the permission secrets.read")
		}
		return func(ctx context.Context, send func(LogBatch) error) error {
			err := on(ctx).Engine.ContainerLogs(ctx, c.ID, options, func(lines []docker.LogLine) error {
				batch := LogBatch{Lines: make([]LogLine, 0, len(lines))}
				for _, line := range lines {
					batch.Lines = append(batch.Lines, LogLine{Time: line.Time, Stream: line.Stream, Text: line.Text})
				}
				return send(batch)
			})
			return dockerError(err, kindContainer)
		}, nil
	})

	stream(reg, deps, spec.Operation{
		ID: "containers.stats", Method: http.MethodGet, Path: onServer + "/containers/{id}/stats", Tag: tagContainers, Permission: read,
		Summary:     "Follows the use of resources of a container.",
		Description: "It sends about one sample per second. The stream ends when the container stops.",
	}, func(ctx context.Context, in *containerInput) (func(context.Context, func(ContainerUsage) error) error, error) {
		c, err := on(ctx).Engine.Container(ctx, in.ID)
		if err != nil {
			return nil, dockerError(err, kindContainer)
		}
		if c.State != docker.StateRunning && c.State != docker.StatePaused {
			return nil, dockerError(docker.ErrNotRunning, kindContainer)
		}
		return func(ctx context.Context, send func(ContainerUsage) error) error {
			err := on(ctx).Engine.ContainerStats(ctx, c.ID, func(s docker.ContainerStats) error {
				return send(ContainerUsage{
					Time: s.Time, CPUPercent: s.CPUPercent, CPUs: s.CPUs, MemoryBytes: int64(s.MemoryBytes), MemoryLimit: int64(s.MemoryLimit),
					NetworkReceived: int64(s.NetworkReceived), NetworkSent: int64(s.NetworkSent),
					BlockRead: int64(s.BlockRead), BlockWritten: int64(s.BlockWritten), Processes: int64(s.Processes),
				})
			})
			if errors.Is(err, docker.ErrNotRunning) {
				// It stopped between the two questions.
				return nil
			}
			return dockerError(err, kindContainer)
		}, nil
	})

	// It is not under /containers: a container can have any name there, also
	// "usage".
	stream(reg, deps, spec.Operation{
		ID: "containers.usage", Method: http.MethodGet, Path: onServer + "/system/container-usage", Tag: tagContainers, Permission: read,
		Summary: "Follows how much processor and memory each container uses.",
		Description: "It sends one sample of all the containers that run every few seconds, for comparing them. " +
			"The stream of one container has more details.",
	}, func(ctx context.Context, _ *struct{}) (func(context.Context, func(ContainersUsage) error) error, error) {
		// Fail with a normal answer when Docker does not answer at all.
		if err := on(ctx).Engine.Ping(ctx); err != nil {
			return nil, dockerError(err, kindEngine)
		}
		return func(ctx context.Context, send func(ContainersUsage) error) error {
			err := on(ctx).Engine.ContainersUsage(ctx, func(usage docker.ContainersUsage) error {
				out := ContainersUsage{MemoryTotal: usage.MemoryTotal, Containers: make([]ContainerLoad, 0, len(usage.Containers))}
				for _, c := range usage.Containers {
					out.Containers = append(out.Containers, ContainerLoad{ID: c.ID, CPUPercent: c.CPUPercent, MemoryBytes: int64(c.MemoryBytes)})
				}
				return send(out)
			})
			return dockerError(err, kindEngine)
		}, nil
	})
}

// can says whether the user of a request has a permission, for the options
// of an operation that need more than the operation itself.
func can(ctx context.Context, permission rbac.Permission) bool {
	allowed := auth.PrincipalFrom(ctx).Can(permission)
	if used, ok := ctx.Value(usedKey{}).(*usedPermissions); ok && allowed {
		used.add(string(permission))
	}
	return allowed
}

// sinceFrom reads the moment that a client of a stream sends when it
// connects again. Nothing is the zero time.
func sinceFrom(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, spec.Invalid("since", "invalid_format", "it must be a moment, as 2026-12-26T12:00:00Z")
	}
	return parsed, nil
}
