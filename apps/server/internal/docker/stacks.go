package docker

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// The errors of the operations on stacks.
var (
	// ErrResourceChanged says that a network or a volume of a stack exists
	// with other options. The engine cannot change them, and creating a
	// volume again would delete its data.
	ErrResourceChanged = errors.New("docker: it exists with other options, and the engine cannot change them")
	// ErrResourceMissing says that a stack uses a network or a volume of
	// somebody else, and that it does not exist.
	ErrResourceMissing = errors.New("docker: the stack needs it, and it does not exist")
	// ErrResourceUsed says that a container that is not of the stack uses its
	// network or its volume.
	ErrResourceUsed = errors.New("docker: a container that is not of the stack uses it")
)

// The kinds of a ResourceError.
const (
	ResourceNetwork = "network"
	ResourceVolume  = "volume"
)

// ResourceError says which network or volume of a stack a problem is about.
type ResourceError struct {
	Kind string
	Name string
	// UsedBy are the containers that use it, with ErrResourceUsed.
	UsedBy []string
	Reason error
}

func (e *ResourceError) Error() string { return e.Kind + " " + e.Name + ": " + e.Reason.Error() }
func (e *ResourceError) Unwrap() error { return e.Reason }

// ServiceError says which service of a stack a problem is about.
type ServiceError struct {
	Service string
	// Restored says that the previous container of the service is back.
	Restored bool
	Reason   error
}

func (e *ServiceError) Error() string { return "service " + e.Service + ": " + e.Reason.Error() }
func (e *ServiceError) Unwrap() error { return e.Reason }

// DependencyError says that a service waits for another one that did not get
// where it had to.
type DependencyError struct {
	// Service is the one that others wait for.
	Service string
	// Problem is one of the constants that start with Dependency.
	Problem string
	// Output is what its health check wrote, when that is the problem.
	Output string
}

func (e *DependencyError) Error() string {
	return fmt.Sprintf("docker: the service %s did not get ready: %s", e.Service, e.Problem)
}

// The reasons why a service that others wait for is not ready.
const (
	DependencyUnhealthy     = "unhealthy"
	DependencyStopped       = "stopped"
	DependencyNoHealthCheck = "no_healthcheck"
	DependencySlow          = "timeout"
)

// Stacks is what the panel needs to run applications of several containers.
// A stack is a project of Docker Compose: its resources have the same labels.
type Stacks interface {
	// CheckStack says what deploying a stack would do. It fails as the
	// deployment would, for what can be known before, and changes nothing.
	CheckStack(ctx context.Context, spec StackSpec, options ChangeOptions) (StackPlan, error)
	// DeployStack makes the engine have what a stack says. It creates what is
	// missing, replaces what changed and deletes the services that the stack
	// does not have anymore. The images have to be in the engine. It calls
	// report from several goroutines.
	DeployStack(ctx context.Context, spec StackSpec, options ChangeOptions, report func(StackProgress)) error
	// ControlStack starts, stops or restarts the containers of a project, in
	// the order that they depend on each other.
	ControlStack(ctx context.Context, project string, action Action, options ChangeOptions) error
	// RemoveStack deletes the containers and the networks of a project, and
	// its volumes with their data if volumes says so. It deletes nothing if one
	// of the containers has access to the server and the options do not allow
	// it.
	RemoveStack(ctx context.Context, project string, volumes bool, options ChangeOptions) error
}

// The steps of a service while its stack is deployed.
const (
	StepWaiting   = "waiting"
	StepPulling   = "pulling"
	StepBuilding  = "building"
	StepCreating  = "creating"
	StepReplacing = "replacing"
	StepStarting  = "starting"
	StepChecking  = "checking"
	StepRemoving  = "removing"
	// The rest are the ends of a service.
	StepUnchanged = "unchanged"
	StepCreated   = "created"
	StepReplaced  = "replaced"
	StepRemoved   = "removed"
	StepFailed    = "failed"
)

// StackSteps lists the steps of a service.
var StackSteps = []string{
	StepWaiting, StepPulling, StepBuilding, StepCreating, StepReplacing, StepStarting, StepChecking, StepRemoving,
	StepUnchanged, StepCreated, StepReplaced, StepRemoved, StepFailed,
}

// StackProgress says where a service is.
type StackProgress struct {
	Service string
	Step    string
}

// StackPlan is what deploying a stack would do.
type StackPlan struct {
	// Removed are the services that the project has and the stack does not.
	Removed []string
	// Missing are the images that the engine does not have.
	Missing []string
	// Unsure are the images of the services with access to the server that are
	// there with a name that anybody could have given them. They have to be
	// downloaded again.
	Unsure []string
	// Access is what gives the stack access to the server. The options allow
	// it: without them, the check fails with a HostAccessError.
	Access []StackAccess
}

// KindService is what a StackAccess calls a service.
const KindService = "service"

// StackAccess is a part of a stack that has access to the server.
type StackAccess struct {
	// Kind is KindService, ResourceNetwork or ResourceVolume.
	Kind string
	// Name is the one that it has in the file.
	Name string
	// Reasons are as the ones of a HostAccessError.
	Reasons []string
}

// StackSpec is what a stack needs from the engine, with the names that its
// resources have there.
type StackSpec struct {
	Name string
	// Key is a secret of the panel. A container has a label that says which
	// configuration it has, to know later whether that changed. With the key,
	// who can see the label cannot use it to guess a password. A stack without
	// one is not deployed.
	Key      []byte
	Services []StackService
	Networks []StackNetwork
	Volumes  []StackVolume
}

// StackNetwork is a network of a stack.
type StackNetwork struct {
	// Key is its name inside the stack.
	Key string
	NetworkSpec
	// Options are the ones of the driver.
	Options map[string]string
	// External networks are of somebody else. The stack only uses them.
	External bool
}

// StackVolume is a volume of a stack.
type StackVolume struct {
	Key string
	VolumeSpec
	External bool
}

// When a service can start after another one.
const (
	// WaitStarted waits until the other one starts.
	WaitStarted = "service_started"
	// WaitHealthy waits until its health check says that it works.
	WaitHealthy = "service_healthy"
	// WaitCompleted waits until it ends without an error.
	WaitCompleted = "service_completed_successfully"
)

// StackDependency says that a service starts after another one.
type StackDependency struct {
	Service   string
	Condition string
	// Optional lets the service start also when the other one fails.
	Optional bool
	// Restart restarts the service when the other one is replaced.
	Restart bool
}

// StackConnection puts the containers of a service in a network.
type StackConnection struct {
	// Network is the name of the network in the engine.
	Network string
	Aliases []string
	IPv4    string
	IPv6    string
}

// StackMount is a mount with the options that only stacks have.
type StackMount struct {
	MountSpec
	// CreatePath creates a path of the server that does not exist.
	CreatePath bool
	// Propagation is how the mounts inside a path of the server spread.
	Propagation string
	// NoCopy leaves a new volume empty, and does not copy into it what the
	// image has there.
	NoCopy bool
	// Subpath is a folder inside the volume.
	Subpath string
	// Size, in bytes, and Mode are of a tmpfs.
	Size int64
	Mode uint32
}

// StackFile is a file that a container has from its creation.
type StackFile struct {
	Path    string
	Content string
	UID     int
	GID     int
	Mode    uint32
}

// HealthCheck is how the engine asks a container whether it works.
type HealthCheck struct {
	Test          []string
	Interval      time.Duration
	Timeout       time.Duration
	StartPeriod   time.Duration
	StartInterval time.Duration
	Retries       int
}

// Ulimit is a limit of the kernel for the processes of a container.
type Ulimit struct {
	Name string
	Soft int64
	Hard int64
}

// The prefix of a namespace that a service shares with another one of its
// stack.
const sharedService = "service:"

// When to download the image of a service.
const (
	PullMissing = "missing"
	PullAlways  = "always"
	PullNever   = "never"
)

// StackService is a service of a stack: one or more equal containers.
type StackService struct {
	Name string
	// Replicas is how many containers it has.
	Replicas   int
	DependsOn  []StackDependency
	PullPolicy string

	// Container is what a stack has in common with the containers that a
	// person creates one by one. Its name is empty when the stack chooses it.
	// It has no mounts and no networks: they are below, with more options.
	Container ContainerSpec
	Mounts    []StackMount
	Networks  []StackConnection
	Files     []StackFile

	// These are "host", "container:NAME" or "service:NAME", or what else the
	// engine accepts. NetworkMode takes the place of the networks.
	NetworkMode string
	PIDMode     string
	IPCMode     string
	UTSMode     string
	UsersMode   string
	CgroupMode  string

	Health      *HealthCheck
	StopSignal  string
	StopTimeout *int
	Domainname  string
	// Expose are the ports that it says that it uses, as "80/tcp".
	Expose     []string
	ExtraHosts []string
	DNS        []string
	DNSSearch  []string
	DNSOptions []string
	Groups     []string
	Security   []string
	Sysctls    map[string]string
	Ulimits    []Ulimit
	LogDriver  string
	LogOptions map[string]string

	ShmBytes           int64
	MemoryReserveBytes int64
	// MemorySwapBytes is the limit of memory and swap together. -1 has no
	// limit of swap.
	MemorySwapBytes int64
	Processes       int64
	CPUShares       int64
	CPUSet          string
}
