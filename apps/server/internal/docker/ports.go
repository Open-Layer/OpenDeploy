package docker

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/moby/moby/client"
)

// PortUse is a port of the server that a container publishes, or that it takes
// again when it starts.
type PortUse struct {
	Port     uint16
	Protocol string
	// Address is empty for every address of the server.
	Address       string
	ContainerPort uint16
	ContainerID   string
	Container     string
	// Project and Service are the ones of Docker Compose.
	Project string
	Service string
	// Pod is the name of its pod, whose containers have the same ports.
	Pod string
	// Self says that the container is the one of the panel.
	Self bool
	// InUse is false for a container that does not run.
	InUse bool
}

// Clashes says whether two containers cannot run at the same time because of
// a port.
func (p PortUse) Clashes(other PortUse) bool {
	switch {
	case p.ContainerID == other.ContainerID, p.Pod != "" && p.Pod == other.Pod:
		return false
	case p.InUse && other.InUse:
		// The server already let the two of them have it.
		return false
	}
	return p.Port == other.Port && p.Protocol == other.Protocol && (p.Address == "" || other.Address == "" || p.Address == other.Address)
}

// Ports is what the panel needs to know about the ports of the server.
type Ports interface {
	// Ports lists the ports that the containers publish, and the ones that the
	// containers that do not run ask for. The engine does not know what the rest
	// of the server uses, nor the containers in the network of the server.
	Ports(ctx context.Context) ([]PortUse, error)
}

// inspectionsAtOnce is how many containers the panel asks about at once.
const inspectionsAtOnce = 8

// Ports lists the ports that the containers publish or ask for.
func (c *Client) Ports(ctx context.Context) ([]PortUse, error) {
	list, err := c.Containers(ctx)
	if err != nil {
		return nil, err
	}
	var (
		found = make([][]PublishedPort, len(list))
		errs  = make([]error, len(list))
		room  = make(chan struct{}, inspectionsAtOnce)
		all   sync.WaitGroup
	)
	for i, item := range list {
		if runs(item.State) {
			found[i] = item.Ports
			continue
		}
		// The list only has the ports of the ones that run.
		all.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			result, err := c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
			if err = translate(err); err != nil {
				if !errors.Is(err, ErrNotFound) {
					errs[i] = err
				}
				return
			}
			if host := result.Container.HostConfig; host != nil {
				found[i] = boundPorts(host.PortBindings)
			}
		})
	}
	all.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	var out []PortUse
	for i, item := range list {
		for _, port := range found[i] {
			// Without a number, the engine chooses one when it starts.
			if port.HostPort != 0 {
				out = append(out, PortUse{
					Port: port.HostPort, Protocol: port.Protocol, Address: port.HostIP, ContainerPort: port.ContainerPort,
					ContainerID: item.ID, Container: item.Name, Project: item.Project, Service: item.Service, Pod: item.Pod, Self: item.Self,
					InUse: runs(item.State),
				})
			}
		}
	}
	SortPorts(out)
	return out, nil
}

// runs says whether a container has its ports now.
func runs(state string) bool { return state == StateRunning || state == StatePaused }

// SortPorts puts first the lowest ones.
func SortPorts(ports []PortUse) {
	slices.SortFunc(ports, func(a, b PortUse) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), cmp.Compare(a.Protocol, b.Protocol), cmp.Compare(a.Address, b.Address), cmp.Compare(a.Container, b.Container))
	})
}
