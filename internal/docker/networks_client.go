package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// predefined says whether a network is one that the engine creates by itself.
func predefined(name string, podman bool) bool {
	return slices.Contains([]string{"bridge", "host", "none"}, name) || podman && name == podmanNetwork
}

func networkOf(n network.Network, usedBy []string) Network {
	out := Network{
		ID:         n.ID,
		Name:       n.Name,
		Driver:     n.Driver,
		Scope:      n.Scope,
		Internal:   n.Internal,
		Attachable: n.Attachable,
		IPv6:       n.EnableIPv6,
		Created:    time.Time(n.Created).UTC(),
		Labels:     n.Labels,
		Options:    n.Options,
		Project:    n.Labels[composeProject],
		Predefined: predefined(n.Name, false),
		UsedBy:     usedBy,
	}
	for _, config := range n.IPAM.Config {
		subnet := Subnet{Gateway: addressOf(config.Gateway)}
		if config.Subnet.IsValid() {
			subnet.Range = config.Subnet.String()
		}
		if config.IPRange.IsValid() {
			subnet.IPRange = config.IPRange.String()
		}
		out.Subnets = append(out.Subnets, subnet)
	}
	return out
}

func networksIn(item container.Summary) []string {
	if item.NetworkSettings == nil {
		return nil
	}
	return slices.Collect(maps.Keys(item.NetworkSettings.Networks))
}

// Networks lists the networks.
func (c *Client) Networks(ctx context.Context) ([]Network, error) {
	result, err := c.api.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, translate(err)
	}
	usedBy, err := c.usage(ctx, networksIn)
	if err != nil {
		return nil, err
	}
	out := make([]Network, 0, len(result.Items))
	podman := c.api.podman(ctx)
	for _, item := range result.Items {
		one := networkOf(item.Network, usedBy[item.Name])
		one.Predefined = predefined(item.Name, podman)
		out = append(out, one)
	}
	slices.SortFunc(out, func(a, b Network) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// Network describes a network.
func (c *Client) Network(ctx context.Context, id string) (Network, error) {
	result, err := c.api.NetworkInspect(ctx, id, client.NetworkInspectOptions{})
	if err != nil {
		return Network{}, translate(err)
	}
	usedBy, err := c.usage(ctx, networksIn)
	if err != nil {
		return Network{}, err
	}
	out := networkOf(result.Network.Network, usedBy[result.Network.Name])
	out.Predefined = predefined(out.Name, c.api.podman(ctx))
	for id, member := range result.Network.Containers {
		out.Members = append(out.Members, NetworkMember{
			ID: id, Name: member.Name, IPv4: prefixAddress(member.IPv4Address), IPv6: prefixAddress(member.IPv6Address),
			MACAddress: member.MacAddress.String(), Self: c.isSelf(id),
		})
	}
	slices.SortFunc(out.Members, func(a, b NetworkMember) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func prefixAddress(prefix netip.Prefix) string {
	if !prefix.IsValid() {
		return ""
	}
	return prefix.Addr().String()
}

// safeNetworkOptions are the options of the driver that only change how a
// network works inside. The others can take a network card of the server, or
// open the containers to the networks around it.
var safeNetworkOptions = []string{
	"com.docker.network.driver.mtu",
	"com.docker.network.bridge.enable_icc",
	"com.docker.network.bridge.enable_ip_masquerade",
}

// networkAccess lists what gives a network access to the server.
func networkAccess(spec NetworkSpec, driver map[string]string) []string {
	var reasons []string
	unknown := false
	for name := range driver {
		unknown = unknown || !slices.Contains(safeNetworkOptions, name)
	}
	// The other drivers put the containers on a network card of the server.
	if cmp.Or(spec.Driver, "bridge") != "bridge" || spec.Parent != "" || unknown {
		reasons = append(reasons, HostNetwork)
	}
	// The server sends to the network what it had for the addresses of its
	// range, as the ones of its DNS. When Docker chooses the range, it takes
	// one that the server does not use.
	if len(spec.Subnets) > 0 {
		reasons = append(reasons, HostRange)
	}
	return reasons
}

// CreateNetwork creates a network.
func (c *Client) CreateNetwork(ctx context.Context, spec NetworkSpec, options ChangeOptions) (string, error) {
	if err := joinsStack(spec.Labels, nil, options); err != nil {
		return "", err
	}
	return c.createNetwork(ctx, spec, nil, options)
}

func (c *Client) createNetwork(ctx context.Context, spec NetworkSpec, driver map[string]string, options ChangeOptions) (string, error) {
	if reasons := networkAccess(spec, driver); len(reasons) > 0 && !options.AllowHostAccess {
		return "", &HostAccessError{Reasons: reasons}
	}
	if ofThePanel(spec.Name) && !options.AllowHostAccess {
		return "", &HostAccessError{Reasons: []string{HostPanel}}
	}
	request := client.NetworkCreateOptions{
		Driver: cmp.Or(spec.Driver, "bridge"), Internal: spec.Internal, Attachable: spec.Attachable, Labels: spec.Labels,
	}
	if spec.IPv6 {
		request.EnableIPv6 = &spec.IPv6
	}
	request.Options = maps.Clone(driver)
	if spec.Parent != "" {
		if request.Options == nil {
			request.Options = map[string]string{}
		}
		request.Options["parent"] = spec.Parent
	}
	if len(spec.Subnets) > 0 {
		request.IPAM = &network.IPAM{}
		for _, subnet := range spec.Subnets {
			config, err := ipamOf(subnet)
			if err != nil {
				return "", err
			}
			request.IPAM.Config = append(request.IPAM.Config, config)
		}
	}
	created, err := c.api.NetworkCreate(ctx, spec.Name, request)
	if err != nil {
		err = translate(err)
		if strings.Contains(err.Error(), "already exists") {
			err = fmt.Errorf("%w: a network with the name %s exists", ErrNameTaken, spec.Name)
		}
		return "", err
	}
	return created.ID, nil
}

func ipamOf(subnet Subnet) (network.IPAMConfig, error) {
	var out network.IPAMConfig
	var err error
	if out.Subnet, err = netip.ParsePrefix(subnet.Range); err != nil {
		return out, fmt.Errorf("%w: %q is not a range of addresses", ErrInvalid, subnet.Range)
	}
	if subnet.IPRange != "" {
		if out.IPRange, err = netip.ParsePrefix(subnet.IPRange); err != nil {
			return out, fmt.Errorf("%w: %q is not a range of addresses", ErrInvalid, subnet.IPRange)
		}
	}
	if subnet.Gateway != "" {
		if out.Gateway, err = netip.ParseAddr(subnet.Gateway); err != nil {
			return out, fmt.Errorf("%w: %q is not an address", ErrInvalid, subnet.Gateway)
		}
	}
	return out, nil
}

// RemoveNetwork deletes a network.
func (c *Client) RemoveNetwork(ctx context.Context, id string) error {
	// Docker lets it go while the proxy is stopped, and then it does not start.
	if home, err := c.isProxyNetwork(ctx, id); err != nil {
		return err
	} else if home {
		if _, err := c.theProxy(ctx); !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: the proxy of the server uses it", ErrConflict)
		}
	}
	err := c.removeNetwork(ctx, id)
	if errdefs.IsPermissionDenied(err) {
		// Docker answers this for its own networks, and for the ones that
		// containers use.
		if found, failed := c.api.NetworkInspect(ctx, id, client.NetworkInspectOptions{}); failed == nil && predefined(found.Network.Name, c.api.podman(ctx)) {
			return ErrPredefined
		}
		return fmt.Errorf("%w: %v", ErrConflict, err)
	}
	return translate(err)
}

// ConnectNetwork puts a container in a network.
func (c *Client) ConnectNetwork(ctx context.Context, id string, connection NetworkConnection, options ChangeOptions) error {
	target, err := c.ours(ctx, connection.Container)
	if err != nil {
		return err
	}
	if err := c.allowed(ctx, target.ID, target.HostConfig, options); err != nil {
		return err
	}
	if !options.AllowHostAccess {
		if IsSandbox(strings.TrimPrefix(target.Name, "/")) {
			// It is always apart from the applications.
			return &HostAccessError{Reasons: []string{HostPanel}}
		}
		// Whoever shares a network with the proxy or with a copy can take what
		// comes to it.
		if home, err := c.isPanelNetwork(ctx, id); err != nil {
			return err
		} else if home {
			return &HostAccessError{Reasons: []string{HostPanel}}
		}
	}
	endpoint := &network.EndpointSettings{Aliases: connection.Aliases}
	if connection.IPv4 != "" || connection.IPv6 != "" {
		endpoint.IPAMConfig = &network.EndpointIPAMConfig{}
		if endpoint.IPAMConfig.IPv4Address, err = fixedAddress(connection.IPv4); err != nil {
			return err
		}
		if endpoint.IPAMConfig.IPv6Address, err = fixedAddress(connection.IPv6); err != nil {
			return err
		}
	}
	_, err = c.api.NetworkConnect(ctx, id, client.NetworkConnectOptions{Container: target.ID, EndpointConfig: endpoint})
	return networkError(err)
}

// fixedAddress reads an address. Nothing is no address.
func fixedAddress(text string) (netip.Addr, error) {
	if text == "" {
		return netip.Addr{}, nil
	}
	address, err := netip.ParseAddr(text)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%w: %q is not an address", ErrInvalid, text)
	}
	return address, nil
}

// DisconnectNetwork takes a container out of a network.
func (c *Client) DisconnectNetwork(ctx context.Context, id, containerID string, options ChangeOptions) error {
	target, err := c.ours(ctx, containerID)
	if err != nil {
		return err
	}
	if err := c.allowed(ctx, target.ID, target.HostConfig, options); err != nil {
		return err
	}
	_, err = c.api.NetworkDisconnect(ctx, id, client.NetworkDisconnectOptions{Container: target.ID})
	return networkError(err)
}

// networkError translates an error about a network and a container. Docker
// uses the one of a missing permission for what the state does not allow, as
// a container that is already there.
func networkError(err error) error {
	if errdefs.IsPermissionDenied(err) {
		return fmt.Errorf("%w: %v", ErrConflict, err)
	}
	return translate(err)
}
