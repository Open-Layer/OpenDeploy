package api

import (
	"context"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// Subnet is a range of addresses of a network.
type Subnet struct {
	Range   string `json:"range" maxLength:"64" example:"172.28.0.0/16"`
	Gateway string `json:"gateway,omitempty" maxLength:"64" doc:"Without it, Docker chooses the first address."`
	IPRange string `json:"ipRange,omitempty" maxLength:"64" doc:"The part of the range that Docker gives by itself. Without it, all of it."`
}

// NetworkSummary is a network in a list.
type NetworkSummary struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Driver     string    `json:"driver"`
	Scope      string    `json:"scope"`
	Internal   bool      `json:"internal" doc:"Whether its containers have no way out of the server."`
	IPv6       bool      `json:"ipv6"`
	Created    time.Time `json:"createdAt"`
	Subnets    []Subnet  `json:"subnets"`
	Stack      string    `json:"stack" doc:"The name of the stack that has the network, or nothing."`
	Predefined bool      `json:"predefined" doc:"Whether Docker created it by itself. Nobody can delete it."`
	UsedBy     []string  `json:"usedBy" doc:"The names of the containers that are in it."`
}

// NetworkMember is a container that runs in a network.
type NetworkMember struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IPv4       string `json:"ipv4Address"`
	IPv6       string `json:"ipv6Address"`
	MACAddress string `json:"macAddress"`
	Self       bool   `json:"self" doc:"Whether it is the container of the panel."`
}

// NetworkDetail describes a network.
type NetworkDetail struct {
	NetworkSummary
	Attachable bool              `json:"attachable"`
	Labels     map[string]string `json:"labels" doc:"Their values are empty for a user without the permission secrets.read."`
	Options    map[string]string `json:"options" doc:"The options of its driver. For a user without the permission secrets.read, only the ones of Docker have their values."`
	Members    []NetworkMember   `json:"members" doc:"The containers that run in it, with their addresses."`
}

// NewNetwork is what a person decides about a network.
type NewNetwork struct {
	Name     string            `json:"name" pattern:"^[a-zA-Z0-9][a-zA-Z0-9_.-]*$" maxLength:"255" example:"backend"`
	Driver   string            `json:"driver,omitempty" enum:"bridge,macvlan,ipvlan" doc:"Without it, bridge. The others put the containers in the network of the server, and need the permission host.access."`
	Parent   string            `json:"parent,omitempty" pattern:"^[a-zA-Z0-9_.@:-]+$" maxLength:"64" example:"eth0" doc:"The network card of the server, for macvlan and ipvlan."`
	Internal bool              `json:"internal,omitempty" doc:"Leaves its containers without a way out of the server."`
	IPv6     bool              `json:"ipv6,omitempty"`
	Subnets  []Subnet          `json:"subnets,omitempty" maxItems:"8" doc:"Without them, Docker chooses one that the server does not use. Choosing one needs the permission host.access, because the server sends to the network what it had for those addresses."`
	Labels   map[string]string `json:"labels,omitempty"`
}

// NetworkConnection puts a container in a network.
type NetworkConnection struct {
	Container string   `json:"container" minLength:"1" maxLength:"255" doc:"The identifier or the name of the container."`
	Aliases   []string `json:"aliases,omitempty" maxItems:"50" pattern:"^[a-zA-Z0-9]([a-zA-Z0-9_.-]*[a-zA-Z0-9])?$" maxLength:"253" doc:"More names for it in the network."`
	IPv4      string   `json:"ipv4Address,omitempty" maxLength:"45" doc:"A fixed address. The network needs a range that somebody chose."`
	IPv6      string   `json:"ipv6Address,omitempty" maxLength:"45"`
}

func networkFrom(n docker.Network) NetworkSummary {
	out := NetworkSummary{
		ID: n.ID, Name: n.Name, Driver: n.Driver, Scope: n.Scope, Internal: n.Internal, IPv6: n.IPv6, Created: n.Created,
		Subnets: []Subnet{}, Stack: n.Project, Predefined: n.Predefined, UsedBy: list(n.UsedBy),
	}
	for _, s := range n.Subnets {
		out.Subnets = append(out.Subnets, Subnet{Range: s.Range, Gateway: s.Gateway, IPRange: s.IPRange})
	}
	return out
}

// password matches the option of mount that has a password, up to the next
// comma. Two commas together are one inside the password.
var password = regexp.MustCompile(`(?i)\b(pass|password2?|credentials)=(?:,,|[^,])*`)

func hidePassword(options string) string { return password.ReplaceAllString(options, "$1=***") }

// networkSpec checks the addresses of a new network.
func networkSpec(in NewNetwork) (docker.NetworkSpec, error) {
	out := docker.NetworkSpec{Name: in.Name, Driver: in.Driver, Parent: in.Parent, Internal: in.Internal, IPv6: in.IPv6, Labels: in.Labels}
	var problems []spec.FieldError
	fail := func(i int, field, detail string) {
		problems = append(problems, spec.FieldError{Field: indexed("subnets", i, field), Code: "invalid_format", Detail: detail})
	}
	if in.Parent != "" && (in.Driver == "" || in.Driver == "bridge") {
		problems = append(problems, spec.FieldError{Field: "parent", Code: "not_allowed", Detail: "a bridge has no network card"})
	}
	for i, s := range in.Subnets {
		subnet, err := netip.ParsePrefix(s.Range)
		if err != nil {
			fail(i, "range", "it is not a range of addresses, as 172.28.0.0/16")
			continue
		}
		if s.Gateway != "" {
			if gateway, err := netip.ParseAddr(s.Gateway); err != nil || !subnet.Contains(gateway) {
				fail(i, "gateway", "it is not an address of the range")
			}
		}
		if s.IPRange != "" {
			if inner, err := netip.ParsePrefix(s.IPRange); err != nil || !subnet.Contains(inner.Addr()) || inner.Bits() < subnet.Bits() {
				fail(i, "ipRange", "it is not a part of the range")
			}
		}
		out.Subnets = append(out.Subnets, docker.Subnet{Range: s.Range, Gateway: s.Gateway, IPRange: s.IPRange})
	}
	if len(problems) > 0 {
		return docker.NetworkSpec{}, invalidFields(problems)
	}
	return out, nil
}

type networkInput struct {
	ID string `path:"id" doc:"The identifier or the name of the network."`
}

func registerNetworks(reg *spec.Registry, deps Dependencies) {
	read, write := string(rbac.ResourcesRead), string(rbac.ResourcesWrite)

	spec.Handle(reg, spec.Operation{
		ID: "networks.list", Method: http.MethodGet, Path: onServer + "/networks", Tag: tagNetworks, Permission: read,
		Summary: "Lists the networks.",
	}, func(ctx context.Context, _ *struct{}) ([]NetworkSummary, error) {
		networks, err := on(ctx).Engine.Networks(ctx)
		if err != nil {
			return nil, dockerError(err, kindNetwork)
		}
		out := make([]NetworkSummary, 0, len(networks))
		for _, n := range networks {
			out = append(out, networkFrom(n))
		}
		return out, nil
	})

	describe := func(ctx context.Context, id string) (NetworkDetail, error) {
		n, err := on(ctx).Engine.Network(ctx, id)
		if err != nil {
			return NetworkDetail{}, dockerError(err, kindNetwork)
		}
		secrets := can(ctx, rbac.SecretsRead)
		out := NetworkDetail{
			NetworkSummary: networkFrom(n), Attachable: n.Attachable, Labels: labels(n.Labels, secrets), Members: []NetworkMember{},
			Options: pairs(n.Options, func(name string) bool { return secrets || strings.HasPrefix(name, "com.docker.network.") }),
		}
		for _, m := range n.Members {
			out.Members = append(out.Members, NetworkMember{ID: m.ID, Name: m.Name, IPv4: m.IPv4, IPv6: m.IPv6, MACAddress: m.MACAddress, Self: m.Self})
		}
		return out, nil
	}

	spec.Handle(reg, spec.Operation{
		ID: "networks.get", Method: http.MethodGet, Path: onServer + "/networks/{id}", Tag: tagNetworks, Permission: read,
		Summary: "Describes a network, with the containers that are in it.",
	}, func(ctx context.Context, in *networkInput) (NetworkDetail, error) { return describe(ctx, in.ID) })

	spec.Handle(reg, spec.Operation{
		ID: "networks.create", Method: http.MethodPost, Path: onServer + "/networks", Tag: tagNetworks, Permission: write, Status: http.StatusCreated,
		Summary: "Creates a network.",
	}, func(ctx context.Context, in *struct{ Body NewNetwork }) (NetworkDetail, error) {
		wanted, err := networkSpec(in.Body)
		if err != nil {
			return NetworkDetail{}, err
		}
		id, err := on(ctx).Engine.CreateNetwork(ctx, wanted, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "network.create", "network", wanted.Name, "failed", err != nil)
		if err != nil {
			return NetworkDetail{}, dockerError(err, kindNetwork)
		}
		return describe(ctx, id)
	})

	spec.Handle(reg, spec.Operation{
		ID: "networks.delete", Method: http.MethodDelete, Path: onServer + "/networks/{id}", Tag: tagNetworks, Permission: write,
		Summary:     "Deletes a network.",
		Description: "Docker refuses to delete a network that a container uses.",
	}, func(ctx context.Context, in *networkInput) (spec.None, error) {
		name := noteNetwork(ctx, in.ID)
		err := on(ctx).Engine.RemoveNetwork(ctx, in.ID)
		deps.audit(ctx, "network.delete", "network", name, "failed", err != nil)
		return spec.None{}, dockerError(err, kindNetwork)
	})

	spec.Handle(reg, spec.Operation{
		ID: "networks.connect", Method: http.MethodPost, Path: onServer + "/networks/{id}/containers", Tag: tagNetworks, Permission: write,
		Summary:     "Puts a container in a network.",
		Description: "A container with access to the server needs the permission `host.access` too.",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" doc:"The identifier or the name of the network."`
		Body NetworkConnection
	}) (spec.None, error) {
		var problems []spec.FieldError
		for field, address := range map[string]string{"ipv4Address": in.Body.IPv4, "ipv6Address": in.Body.IPv6} {
			if address == "" {
				continue
			}
			if parsed, err := netip.ParseAddr(address); err != nil || parsed.Is4() != strings.HasPrefix(field, "ipv4") {
				problems = append(problems, spec.FieldError{Field: field, Code: "invalid_format", Detail: "it is not an address of this kind"})
			}
		}
		if len(problems) > 0 {
			return spec.None{}, invalidFields(problems)
		}
		name, container := noteNetwork(ctx, in.ID), noteContainer(ctx, in.Body.Container)
		err := on(ctx).Engine.ConnectNetwork(ctx, in.ID, docker.NetworkConnection{
			Container: in.Body.Container, Aliases: in.Body.Aliases, IPv4: in.Body.IPv4, IPv6: in.Body.IPv6,
		}, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "network.connect", "network", name, "container", container, "failed", err != nil)
		return spec.None{}, dockerError(err, kindNetwork)
	})

	spec.Handle(reg, spec.Operation{
		ID: "networks.disconnect", Method: http.MethodDelete, Path: onServer + "/networks/{id}/containers/{container}", Tag: tagNetworks, Permission: write,
		Summary:     "Takes a container out of a network.",
		Description: "A container with access to the server needs the permission `host.access` too.",
	}, func(ctx context.Context, in *struct {
		ID        string `path:"id" doc:"The identifier or the name of the network."`
		Container string `path:"container" doc:"The identifier or the name of the container."`
	}) (spec.None, error) {
		name, container := noteNetwork(ctx, in.ID), noteContainer(ctx, in.Container)
		err := on(ctx).Engine.DisconnectNetwork(ctx, in.ID, in.Container, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "network.disconnect", "network", name, "container", container, "failed", err != nil)
		return spec.None{}, dockerError(err, kindNetwork)
	})
}
