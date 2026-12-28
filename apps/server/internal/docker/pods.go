package docker

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNoPods says that the engine has no pods: only Podman does.
	ErrNoPods = errors.New("docker: this engine has no pods")
	// ErrInPod says that a container is part of a pod. The panel would need a
	// new container for a change, and Podman only lets it in when it makes the
	// pod.
	ErrInPod = errors.New("docker: the container is part of a pod")
)

// Pods is what the panel does with the pods of Podman.
type Pods interface {
	// Pods lists every pod, also the stopped ones.
	Pods(ctx context.Context) ([]Pod, error)
	// Pod describes a pod, by its name or its identifier.
	Pod(ctx context.Context, name string) (Pod, error)
	// ControlPod starts, stops or restarts the containers of a pod. It follows
	// the rules of ControlContainer for each one.
	ControlPod(ctx context.Context, name string, action Action, options ChangeOptions) error
	// RemovePod deletes a pod with its containers. It follows the rules of
	// RemoveContainer for each one.
	RemovePod(ctx context.Context, name string, options RemoveOptions) error
}

// PodActions are the ones that a pod has.
var PodActions = []Action{ActionStart, ActionStop, ActionRestart}

// PodStates lists the states of a pod.
var PodStates = []string{StateCreated, StateRunning, PodDegraded, StatePaused, PodStopped, StateExited, PodError}

// The states that only a pod has.
const (
	PodDegraded = "degraded"
	PodStopped  = "stopped"
	PodError    = "error"
)

// Pod is a group of containers that share their network, and start and stop
// together.
type Pod struct {
	ID   string
	Name string
	// State is one of PodStates. It is PodDegraded when only some of its
	// containers run.
	State    string
	Created  time.Time
	Networks []string
	Ports    []PublishedPort
	// Containers are the ones of people. The one of Podman itself, which only
	// holds what the others share, is not there.
	Containers []PodContainer
	// Self says that the container of the panel is in it.
	Self bool
}

// PodContainer is a container of a pod.
type PodContainer struct {
	ID    string
	Name  string
	State string
}
