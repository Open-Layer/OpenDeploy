package docker

import (
	"context"
	"errors"
	"time"
)

// ErrPredefined says that a network is one of the engine, which nobody can
// delete.
var ErrPredefined = errors.New("docker: the network is one of the engine")

// Networks is what the panel needs to manage networks. A network is named by
// its identifier or by its name.
type Networks interface {
	// Networks lists the networks.
	Networks(ctx context.Context) ([]Network, error)
	// Network describes a network, with the containers that are in it.
	Network(ctx context.Context, id string) (Network, error)
	// CreateNetwork creates a network and returns its identifier.
	CreateNetwork(ctx context.Context, spec NetworkSpec, options ChangeOptions) (string, error)
	// RemoveNetwork deletes a network that no container uses.
	RemoveNetwork(ctx context.Context, id string) error
	// ConnectNetwork puts a container in a network.
	ConnectNetwork(ctx context.Context, id string, connection NetworkConnection, options ChangeOptions) error
	// DisconnectNetwork takes a container out of a network.
	DisconnectNetwork(ctx context.Context, id, container string, options ChangeOptions) error
}

// Network is a network of the engine.
type Network struct {
	ID       string
	Name     string
	Driver   string
	Scope    string
	Internal bool
	// Attachable says that containers can join it by themselves, for a
	// network of a swarm.
	Attachable bool
	IPv6       bool
	Created    time.Time
	Subnets    []Subnet
	Labels     map[string]string
	Options    map[string]string
	Project    string
	// Predefined says that it is one of the engine: bridge, host or none.
	Predefined bool
	// UsedBy are the names of the containers that are in it.
	UsedBy []string
	// Members are the containers that run in it, with their addresses. Only
	// the description of one network has them.
	Members []NetworkMember
}

// Subnet is a range of addresses of a network.
type Subnet struct {
	Range   string
	Gateway string
	// IPRange is the part of the range that the engine gives by itself.
	IPRange string
}

// NetworkMember is a container that runs in a network.
type NetworkMember struct {
	ID         string
	Name       string
	IPv4       string
	IPv6       string
	MACAddress string
	// Self says that it is the container of the panel.
	Self bool
}

// NetworkSpec is what a person decides about a network.
type NetworkSpec struct {
	Name string
	// Driver is "bridge" when it is empty.
	Driver string
	// Internal networks have no way out of the server.
	Internal   bool
	Attachable bool
	IPv6       bool
	Subnets    []Subnet
	Labels     map[string]string
	// Parent is the network card of the server, for the drivers that need
	// one.
	Parent string
}

// NetworkConnection puts a container in a network.
type NetworkConnection struct {
	Container string
	// Aliases are more names for it in the network.
	Aliases []string
	// IPv4 and IPv6 are fixed addresses. The engine chooses the ones that
	// are empty.
	IPv4 string
	IPv6 string
}
