package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// The errors of the operations on containers.
var (
	// ErrSelf says that the request would change the container of the panel.
	ErrSelf = errors.New("docker: the panel does not change its own container")
	// ErrImageMissing says that the image is not in the engine. It has to be
	// pulled first.
	ErrImageMissing = errors.New("docker: the image is not in the engine")
	// ErrImageUnsure says that a container with access to the server would start
	// from an image that anybody could have put there with that name. It has to be
	// downloaded again, or named by its identifier.
	ErrImageUnsure = errors.New("docker: somebody could have given this name to another image of the server")
	// ErrNameTaken says that another container has the name.
	ErrNameTaken = errors.New("docker: another container has this name")
	// ErrNameReserved says that a container with access to the server uses
	// the name of an image, so only who can give that access changes it.
	ErrNameReserved = errors.New("docker: a container with access to the server uses this name")
	// ErrPortTaken says that something uses a port of the server.
	ErrPortTaken = errors.New("docker: a port of the server is in use")
	// ErrPortNeedsRoot says that the engine runs without root, and Linux keeps
	// the first ports of the server for it.
	ErrPortNeedsRoot = errors.New("docker: only root can use this port of the server")
	// ErrBusy says that another change of the same container is running.
	ErrBusy = errors.New("docker: another change of this container is running")
	// ErrAutoRemove says that a container deletes itself when it stops, so
	// it cannot be replaced without the risk of losing it.
	ErrAutoRemove = errors.New("docker: the container deletes itself when it stops")
	// ErrNotRunning says that the operation needs a container that runs.
	ErrNotRunning = errors.New("docker: the container is not running")
)

// HostAccessError says that a container would use options that give access
// to the server, and that the user is not allowed to do that.
type HostAccessError struct {
	// Reasons are values of the constants that start with Host.
	Reasons []string
}

func (e *HostAccessError) Error() string {
	return "docker: the container has access to the host: " + strings.Join(e.Reasons, ", ")
}

// StartError says that a new container did not stay up, so the change that
// needed it was undone.
type StartError struct {
	ExitCode int
	// Output is the end of what the container wrote.
	Output string
}

func (e *StartError) Error() string {
	return fmt.Sprintf("docker: the new container ended with the code %d", e.ExitCode)
}

// RollbackError says that a change failed and that the previous container did
// not come back by itself. Unwrap gives the reason of the change.
type RollbackError struct {
	Reason error
	// Container is the name that the previous container has now.
	Container string
	// Problem is why it did not come back.
	Problem string
}

func (e *RollbackError) Error() string {
	return fmt.Sprintf("docker: the change failed (%v) and the previous container, %s, did not come back: %s", e.Reason, e.Container, e.Problem)
}

func (e *RollbackError) Unwrap() error { return e.Reason }

// The options of a container that give access to the server. See the table of
// permissions in docs/adr/0006-security-model.md.
const (
	HostPrivileged   = "privileged"
	HostPaths        = "host_paths"
	HostNetwork      = "host_network"
	HostPID          = "host_pid"
	HostIPC          = "host_ipc"
	HostUTS          = "host_uts"
	HostUsers        = "host_users"
	HostCgroups      = "host_cgroups"
	HostDevices      = "devices"
	HostCapabilities = "capabilities"
	HostProfiles     = "security_profiles"
	// HostVolume is a volume that is a path or a device of the server, or
	// whose options the panel does not know.
	HostVolume = "host_volume"
	// HostPanel is a volume or a namespace of the panel. Whoever reads the
	// data of the panel can take control of it, and with it of the server.
	HostPanel = "panel"
	// HostShared is a volume that a container with access to the server uses
	// too. Whoever writes in it can decide what that one does.
	HostShared = "shared_volume"
	// HostProcesses are the processes, the memory or the network of a container
	// with access to the server. The first ones open the files that it has, and
	// in its network is what others tell it.
	HostProcesses = "shared_processes"
	// HostStack are the labels that say that something is of a stack. The next
	// deployment of the stack gives its volumes to the new containers, which
	// can have access to the server.
	HostStack = "stack_labels"
	// HostLabels are the ones that Podman obeys. They choose a unit of systemd,
	// which is any one of the server, and when it starts again.
	HostLabels = "podman_labels"
	// HostRange is a range of addresses that somebody chose for a network.
	// The server sends to it what it had for those addresses, as its DNS.
	HostRange = "address_range"
	// HostUnknown is a namespace that the panel cannot tell: the one of a
	// container that is gone, or whose name can change hands, or the one of any
	// process of the server.
	HostUnknown = "unknown_container"
	// HostProxyPort is a port of the proxy. Whoever takes it receives what
	// people send to the applications, and to the panel.
	HostProxyPort = "proxy_port"
)

// The states of a container.
const (
	StateCreated    = "created"
	StateRunning    = "running"
	StatePaused     = "paused"
	StateRestarting = "restarting"
	StateRemoving   = "removing"
	StateExited     = "exited"
	StateDead       = "dead"
)

// ContainerStates lists the states of a container.
var ContainerStates = []string{StateCreated, StateRunning, StatePaused, StateRestarting, StateRemoving, StateExited, StateDead}

// Containers is what the panel needs to manage containers. A container is
// named by its identifier or by its name.
type Containers interface {
	// Containers lists every container, also the stopped ones.
	Containers(ctx context.Context) ([]ContainerSummary, error)
	// Container describes a container.
	Container(ctx context.Context, id string) (Container, error)
	// InspectContainer returns the description of a container as the engine
	// writes it.
	InspectContainer(ctx context.Context, id string) (json.RawMessage, error)
	// CreateContainer creates a container and starts it.
	CreateContainer(ctx context.Context, spec ContainerSpec, options ChangeOptions) (ContainerChange, error)
	// ReplaceContainer changes a container. Most changes need a new one with
	// the same name: the old one comes back if the new one does not start.
	ReplaceContainer(ctx context.Context, id string, spec ContainerSpec, options ChangeOptions) (ContainerChange, error)
	// RemoveContainer deletes a container. One with access to the server needs
	// the option that allows it.
	RemoveContainer(ctx context.Context, id string, options RemoveOptions) error
	// ControlContainer starts, stops or pauses a container. Stopping one that
	// the engine deletes then is deleting it, and needs the same as that.
	ControlContainer(ctx context.Context, id string, action Action, options ChangeOptions) error
	// ContainerLogs sends what a container wrote and, if it runs, what it
	// writes from then on. It returns when the container stops or the
	// context ends.
	ContainerLogs(ctx context.Context, id string, options LogOptions, send func([]LogLine) error) error
	// ContainerStats sends the use of resources of a container about once
	// per second. It returns when the container stops or the context ends.
	ContainerStats(ctx context.Context, id string, send func(ContainerStats) error) error
	// ContainersUsage sends every few seconds how much each container that
	// runs uses, until the context ends.
	ContainersUsage(ctx context.Context, send func(ContainersUsage) error) error
	// MeasureContainers says how much each container that runs used since a
	// measure of before, or nothing about the processor without one. It is
	// for whoever asks from time to time, and does not need every moment.
	MeasureContainers(ctx context.Context, since *Measure) (*Measure, error)
	// OpenTerminal runs an interactive command inside a container.
	OpenTerminal(ctx context.Context, id string, options TerminalOptions) (Terminal, error)
}

// Action is something to do to a container that keeps its configuration.
type Action string

// The actions on a container.
const (
	ActionStart   Action = "start"
	ActionStop    Action = "stop"
	ActionRestart Action = "restart"
	ActionPause   Action = "pause"
	ActionUnpause Action = "unpause"
	// ActionKill ends a container that does not stop.
	ActionKill Action = "kill"
)

// PublishedPort is a port of a container.
type PublishedPort struct {
	// HostIP is empty for every address of the server.
	HostIP string
	// HostPort is zero when the port is not published on the server.
	HostPort      uint16
	ContainerPort uint16
	Protocol      string
}

// ContainerSummary is a container in a list.
type ContainerSummary struct {
	ID      string
	Name    string
	Image   string
	ImageID string
	State   string
	// Status is the text of the engine about the state, in English, as "Up 3
	// hours (healthy)".
	Status string
	// Health is "starting", "healthy" or "unhealthy", or empty for a
	// container without a health check.
	Health string
	// ExitCode is how it ended, when its state is exited.
	ExitCode int
	Created  time.Time
	Ports    []PublishedPort
	Networks []string
	// Project and Service are the ones of Docker Compose, if it created the
	// container.
	Project string
	Service string
	// Pod is the name of its pod. Only Podman has them.
	Pod string
	// Self says that it is the container of the panel.
	Self bool
}

// Container describes a container.
type Container struct {
	ID    string
	Name  string
	State string
	// Health is as in ContainerSummary.
	Health string
	// ExitCode and Error are about the last time that it ran.
	ExitCode     int
	Error        string
	OutOfMemory  bool
	RestartCount int
	Created      time.Time
	// StartedAt and FinishedAt are zero when it never happened.
	StartedAt  time.Time
	FinishedAt time.Time
	// StoppedByUser says that somebody stopped it. Only Podman says it here:
	// with Docker it is always false, and the events say it.
	StoppedByUser bool

	ImageID    string
	Platform   string
	LogDriver  string
	AutoRemove bool

	// Spec is what a person decided about the container, without what it has
	// from its image.
	Spec ContainerSpec
	// ImageEnv are the environment variables that come from the image.
	ImageEnv []EnvVar

	Ports    []PublishedPort
	Networks []ContainerNetwork
	Mounts   []ContainerMount

	// HostAccess are the options that give it access to the server.
	HostAccess []string
	Project    string
	Service    string
	// Pod is as in ContainerSummary.
	Pod  string
	Self bool
	// OfBuild says that it is a step of a build, which can write a password in
	// its log.
	OfBuild bool
}

// ContainerNetwork is the connection of a container to a network.
type ContainerNetwork struct {
	Name       string
	ID         string
	IPAddress  string
	IPv6       string
	Gateway    string
	MACAddress string
	Aliases    []string
}

// ContainerMount is a volume or a path that a container sees.
type ContainerMount struct {
	// Type is "volume", "bind" or "tmpfs", or another one of the engine.
	Type string
	// Name is the one of a volume.
	Name     string
	Source   string
	Target   string
	Driver   string
	ReadOnly bool
}

// EnvVar is an environment variable.
type EnvVar struct {
	Name  string
	Value string
}

// The types of the mounts that the panel creates.
const (
	MountVolume = "volume"
	MountBind   = "bind"
	MountTmpfs  = "tmpfs"
)

// MountSpec asks for a volume or a path inside a container.
type MountSpec struct {
	Type string
	// Source is the name of a volume or a path of the server. A tmpfs has
	// none.
	Source   string
	Target   string
	ReadOnly bool
}

// DeviceSpec gives a device of the server to a container.
type DeviceSpec struct {
	HostPath      string
	ContainerPath string
	// Permissions are some of "rwm": read, write and create.
	Permissions string
}

// The restart policies.
const (
	RestartNo            = "no"
	RestartAlways        = "always"
	RestartUnlessStopped = "unless-stopped"
	RestartOnFailure     = "on-failure"
)

// RestartPolicies lists the restart policies.
var RestartPolicies = []string{RestartNo, RestartAlways, RestartUnlessStopped, RestartOnFailure}

// ContainerSpec is what a person decides about a container. An empty value
// leaves the one of the image or of the engine.
type ContainerSpec struct {
	Name  string
	Image string

	Entrypoint []string
	Command    []string
	WorkingDir string
	User       string
	Hostname   string
	Env        []EnvVar
	Labels     map[string]string

	Ports  []PublishedPort
	Mounts []MountSpec
	// Networks are the names of the networks, the main one first. "host",
	// "none" and "container:NAME" go alone.
	Networks []string

	RestartPolicy string
	// MaxRetries is how many times "on-failure" tries. Zero has no limit.
	MaxRetries int
	// MemoryBytes and CPUs are limits. Zero has no limit.
	MemoryBytes int64
	CPUs        float64

	TTY            bool
	Interactive    bool
	Init           bool
	ReadOnlyRootfs bool

	// The options from here on give access to the server.

	Privileged bool
	CapAdd     []string
	CapDrop    []string
	Devices    []DeviceSpec
	HostPID    bool
	HostIPC    bool
}

// ChangeOptions says how to change what the engine has.
type ChangeOptions struct {
	// AllowHostAccess lets a container use options that give access to the
	// server, and lets one that has them go. Without it, the change fails with
	// a HostAccessError.
	AllowHostAccess bool
	// Recreate makes a new container also when nothing changed, as to use a
	// newer image with the same name.
	Recreate bool
}

// ContainerChange is the result of creating or replacing a container.
type ContainerChange struct {
	ID string
	// Recreated says whether the change needed a new container.
	Recreated bool
	// Warnings are what the engine said about the change.
	Warnings []string
}

// RemoveOptions says how to delete a container.
type RemoveOptions struct {
	// AllowHostAccess lets a container with access to the server go. Without
	// it, deleting one fails with a HostAccessError.
	AllowHostAccess bool
	// Force deletes a container that runs.
	Force bool
	// Volumes deletes also its volumes without a name.
	Volumes bool
}

// LogOptions says which lines of the log of a container to send.
type LogOptions struct {
	// Tail is how many of the last lines to send first. Zero sends none.
	Tail int
	// Since, when it is set, sends the lines after a moment, and Tail has no
	// effect.
	Since time.Time
}

// LogLine is a line that a container wrote.
type LogLine struct {
	Time time.Time
	// Stream is "stdout" or "stderr". A container with a terminal only has
	// the first one.
	Stream string
	Text   string
}

// ContainerStats is the use of resources of a container at one moment. The
// bytes of the network and of the disk are the ones since it started.
type ContainerStats struct {
	Time time.Time
	// CPUPercent is 100 for each processor that it uses completely.
	CPUPercent      float64
	CPUs            int
	MemoryBytes     uint64
	MemoryLimit     uint64
	NetworkReceived uint64
	NetworkSent     uint64
	BlockRead       uint64
	BlockWritten    uint64
	Processes       uint64
}

// ContainersUsage is how much the containers that run use at one moment, for
// comparing them.
type ContainersUsage struct {
	// MemoryTotal is the memory of the server.
	MemoryTotal int64
	Containers  []ContainerLoad
}

// ContainerLoad is how much one container uses.
type ContainerLoad struct {
	ID string
	// CPUPercent is 100 for each processor that it uses completely.
	CPUPercent  float64
	MemoryBytes uint64
}

// Measure is how much the containers used until one moment.
type Measure struct {
	Containers []ContainerMeasure

	// samples are what the next measure compares with.
	samples map[string]sampled
}

// ContainerMeasure is how much one container used.
type ContainerMeasure struct {
	ID   string
	Name string
	// CPUPercent is the average since the measure of before, as in
	// ContainerLoad, or nil when the container was not there.
	CPUPercent  *float64
	MemoryBytes uint64
}

// TerminalOptions says what to run in a terminal.
type TerminalOptions struct {
	// Command is what to run. Empty runs the best shell that the container
	// has.
	Command []string
	// User is the user inside the container. Empty is the one of the
	// container.
	User string
	Cols uint
	Rows uint
	// AllowHostAccess lets the terminal open in a container with access to
	// the server.
	AllowHostAccess bool
}

// Terminal is an interactive command inside a container. Reading returns
// io.EOF when the command ends.
type Terminal interface {
	io.ReadWriteCloser
	// Resize changes the size of the terminal, in characters.
	Resize(ctx context.Context, cols, rows uint) error
	// ExitCode returns the code of a command that ended.
	ExitCode(ctx context.Context) (int, error)
}
