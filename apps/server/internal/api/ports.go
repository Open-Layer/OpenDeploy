package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// Port is a port of a server that a container publishes or asks for.
type Port struct {
	Port          uint16   `json:"port" example:"8080"`
	Protocol      string   `json:"protocol" example:"tcp"`
	Address       string   `json:"address" doc:"The address of the server that receives the connections. It is empty for all of them."`
	ContainerPort uint16   `json:"containerPort" example:"80"`
	ContainerID   string   `json:"containerId"`
	Container     string   `json:"container" doc:"The name of the container."`
	Stack         string   `json:"stack" doc:"The name of the stack that has the container, or nothing."`
	Service       string   `json:"service"`
	Self          bool     `json:"self" doc:"Whether it is the container of the panel."`
	State         string   `json:"state" enum:"in_use,reserved" doc:"A reserved one is of a container that does not run, and that needs it to start."`
	ClashesWith   []string `json:"clashesWith" doc:"The names of the containers that cannot run at the same time as this one, because they ask for the same port. Only the first 20."`
}

// maxClashes is how many names of other containers a port has.
const maxClashes = 20

func registerPorts(reg *spec.Registry) {
	spec.Handle(reg, spec.Operation{
		ID: "ports.list", Method: http.MethodGet, Path: onServer + "/ports", Tag: tagNetworks, Permission: string(rbac.ResourcesRead),
		Summary:     "Lists the ports of the server that the containers use.",
		Description: "They are the ones that the containers publish, and the ones that the containers that do not run ask for. The other programs of the server, and the containers in its own network, can use more.",
	}, func(ctx context.Context, _ *struct{}) ([]Port, error) {
		ports, err := on(ctx).Engine.Ports(ctx)
		if err != nil {
			return nil, dockerError(err, kindContainer)
		}
		// Only the ones of the same number can clash.
		same := map[uint16][]docker.PortUse{}
		for _, p := range ports {
			same[p.Port] = append(same[p.Port], p)
		}
		out := make([]Port, 0, len(ports))
		for _, p := range ports {
			port := Port{
				Port: p.Port, Protocol: p.Protocol, Address: p.Address, ContainerPort: p.ContainerPort, ContainerID: p.ContainerID, Container: p.Container,
				Stack: p.Project, Service: p.Service, Self: p.Self, State: "reserved", ClashesWith: []string{},
			}
			if p.InUse {
				port.State = "in_use"
			}
			for _, other := range same[p.Port] {
				if len(port.ClashesWith) == maxClashes {
					break
				}
				if p.Clashes(other) && !slices.Contains(port.ClashesWith, other.Container) {
					port.ClashesWith = append(port.ClashesWith, other.Container)
				}
			}
			out = append(out, port)
		}
		return out, nil
	})
}
