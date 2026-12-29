// Package docker is the only package that talks to Docker. The rest of the
// panel uses the Engine interface, with types of this package, and never the
// SDK.
//
// The tests of other packages replace the engine with dockertest.Fake. More
// servers and Podman can implement the interface later. See
// docs/adr/0004-architecture-and-repository-layout.md.
package docker

import (
	"context"
	"errors"
	"time"
)

// The errors that the panel tells apart. Any other error of Docker is
// unexpected.
var (
	// ErrUnavailable says that Docker does not answer: it is stopped, or the
	// panel cannot use its socket.
	ErrUnavailable = errors.New("docker: the engine does not answer")
	// ErrNotFound says that Docker has no such container, image, volume or
	// network.
	ErrNotFound = errors.New("docker: not found")
	// ErrConflict says that Docker refuses the request in the current state,
	// as deleting an image that a container uses.
	ErrConflict = errors.New("docker: conflict")
	// ErrInvalid says that Docker does not accept a value of the request.
	ErrInvalid = errors.New("docker: invalid request")
	// ErrDenied says that a registry did not let Docker in.
	ErrDenied = errors.New("docker: the registry refused the access")
	// ErrFailed says that Docker tried and could not do it. What Docker said
	// is in the error.
	ErrFailed = errors.New("docker: the engine could not do it")
)

// Engine is what the panel needs from a container engine.
type Engine interface {
	Containers
	Images
	Volumes
	Networks
	Ports
	Updates
	Registries
	Stacks
	Builds
	Proxy
	Copies
	Pods
	Sandboxes
	Restarts
	Host

	// Ping says whether the engine answers.
	Ping(ctx context.Context) error
	// Info describes the engine and the server that it runs on.
	Info(ctx context.Context) (Info, error)
	// Summary counts the resources of the engine.
	Summary(ctx context.Context) (Summary, error)
	// DiskUsage says how much space each kind of resource uses.
	DiskUsage(ctx context.Context) (DiskUsage, error)
	// Events follows what happens in the engine until the context ends. With
	// a moment, it sends first the events after it that the engine still
	// remembers. With the zero time, it only sends the new ones. The error
	// channel gets at most one error.
	Events(ctx context.Context, since time.Time) (<-chan Event, <-chan error)
	// Prune deletes unused resources.
	Prune(ctx context.Context, options PruneOptions) (PruneReport, error)
	// Close releases the connections to the engine.
	Close() error
}

// Component is a part of the engine and its version, as containerd or runc.
type Component struct {
	Name    string
	Version string
}

// Info describes the engine and the server that it runs on.
type Info struct {
	// ID is the one of the engine: another one is another engine, with other
	// data.
	ID string
	// Podman says that the engine is Podman and not Docker, and Rootless that it
	// runs as a user that is not root.
	Podman          bool
	Rootless        bool
	Name            string
	Version         string
	APIVersion      string
	MinAPIVersion   string
	Components      []Component
	OperatingSystem string
	OSType          string
	Architecture    string
	KernelVersion   string
	CPUs            int
	MemoryBytes     int64
	StorageDriver   string
	LoggingDriver   string
	CgroupDriver    string
	CgroupVersion   string
	DefaultRuntime  string
	Runtimes        []string
	FirewallBackend string
	RootDir         string
	SecurityOptions []string
	LiveRestore     bool
	Experimental    bool
	// Warnings are what the engine reports about its own configuration.
	Warnings []string
}

// Summary counts the resources of the engine.
type Summary struct {
	Containers        int
	ContainersRunning int
	ContainersPaused  int
	ContainersStopped int
	Images            int
	Volumes           int
	Networks          int
}

// Usage is the space that one kind of resource uses.
type Usage struct {
	// Count is how many there are, and Active how many are in use.
	Count  int64
	Active int64
	// Size is the space that they use, and Reclaimable what deleting the
	// unused ones would free.
	Size        int64
	Reclaimable int64
}

// DiskUsage is the space that each kind of resource uses.
type DiskUsage struct {
	Images     Usage
	Containers Usage
	Volumes    Usage
	BuildCache Usage
}

// Event is something that happened in the engine.
type Event struct {
	Time time.Time
	// Type is what it happened to: container, image, volume, network...
	Type string
	// Action is what happened: create, start, die, pull, destroy... The
	// action of an exec comes without its command.
	Action string
	// ID identifies what it happened to, and Name is its name when it has
	// one.
	ID   string
	Name string
	// Image is the image of a container.
	Image string
	// ExitCode is the exit code of a container that stopped, as text.
	ExitCode string
	// Asked says that somebody asks a container to stop. It does not say that
	// it did.
	Asked bool
}

// The images that a prune deletes.
const (
	// PruneImagesNone keeps every image.
	PruneImagesNone = ""
	// PruneImagesDangling deletes the images without a name that nothing
	// uses.
	PruneImagesDangling = "dangling"
	// PruneImagesUnused deletes every image that no container uses.
	PruneImagesUnused = "unused"
)

// PruneOptions says what a prune deletes.
type PruneOptions struct {
	// Containers deletes the stopped containers.
	Containers bool
	// Networks deletes the networks that no container uses.
	Networks bool
	// Volumes deletes the volumes that no container uses, with their data.
	Volumes bool
	// Images is PruneImagesNone, PruneImagesDangling or PruneImagesUnused.
	Images string
	// BuildCache deletes the cache of the image builds.
	BuildCache bool
}

// PruneReport says what a prune deleted.
type PruneReport struct {
	Containers     int
	Networks       int
	Volumes        int
	Images         int
	BuildCache     int
	SpaceReclaimed uint64
}
