package dockertest

import (
	"context"
	"fmt"
	"slices"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// Proxy describes the last one that somebody asked for.
func (f *Fake) Proxy(context.Context) (docker.ProxyStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return docker.ProxyStatus{}, f.Err
	}
	if f.ProxyWanted == nil {
		return docker.ProxyStatus{}, fmt.Errorf("%w: %s", docker.ErrNotFound, docker.ProxyName)
	}
	return docker.ProxyStatus{ID: "proxy", State: docker.StateRunning, Version: "1.0", Networks: f.ProxyWanted.Networks}, nil
}

// SetProxy keeps what the proxy has to be. With ProxyErr it fails.
func (f *Fake) SetProxy(_ context.Context, spec docker.ProxySpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if f.ProxyErr != nil {
		return f.ProxyErr
	}
	f.record("SetProxy", spec.Address, spec)
	f.ProxyWanted = &spec
	return nil
}

// RemoveProxy forgets it.
func (f *Fake) RemoveProxy(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	f.record("RemoveProxy", "", nil)
	f.ProxyWanted = nil
	return nil
}

// ReservePorts writes them down.
func (f *Fake) ReservePorts(ports []uint16) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ReservedPorts = slices.Clone(ports)
}

// ProxyFile returns one of ProxyFiles.
func (f *Fake) ProxyFile(_ context.Context, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	content, found := f.ProxyFiles[path]
	if !found {
		return nil, fmt.Errorf("%w: %s", docker.ErrNotFound, path)
	}
	return slices.Clone(content), nil
}

// ProxyPlaces finds the containers of the engine. Each one is called by its
// name in its first network.
func (f *Fake) ProxyPlaces(_ context.Context, targets []docker.ProxyTarget) ([]docker.ProxyPlace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	out := make([]docker.ProxyPlace, 0, len(targets))
	for _, target := range targets {
		place := docker.ProxyPlace{Problem: docker.PlaceMissing}
		for _, c := range f.stored {
			switch {
			case target.Panel && !c.Self, target.Container != "" && c.Name != target.Container:
				continue
			case !target.Panel && target.Container == "" && (c.Project != target.Stack || c.Service != target.Service):
				continue
			}
			place.Access = append(place.Access, c.HostAccess...)
			place.Self = place.Self || c.Self
			place.Containers = append(place.Containers, c.ID)
			if len(c.Networks) == 0 || c.Networks[0].Name == "host" {
				place.Problem = docker.PlaceNoNetwork
				continue
			}
			place.Networks = append(place.Networks, c.Networks[0].Name)
			if c.State != docker.StateRunning {
				place.Problem = docker.PlaceStopped
				continue
			}
			place.Problem = ""
			place.Hosts = append(place.Hosts, c.Name)
		}
		slices.Sort(place.Networks)
		place.Networks = slices.Compact(place.Networks)
		out = append(out, place)
	}
	return out, nil
}
