package docker

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// The proxy receives what people send to the applications, and also to the
// panel. Whoever takes its place receives the session of an administrator. So
// its ports and its network are only for it. The rules for its volume and its
// namespaces are the ones of any container of the panel: see hostAccess.

// ReservePorts says which ports of the server only somebody with access to it
// can give to a container.
func (c *Client) ReservePorts(ports []uint16) {
	c.changingMu.Lock()
	defer c.changingMu.Unlock()
	c.ports = slices.Clone(ports)
}

// takesPort says whether a container publishes a port that is reserved, in any
// address.
func (c *Client) takesPort(host *container.HostConfig) bool {
	c.changingMu.Lock()
	defer c.changingMu.Unlock()
	if host == nil || len(c.ports) == 0 {
		return false
	}
	for _, bindings := range host.PortBindings {
		for _, binding := range bindings {
			if binding.HostPort == "" || binding.HostPort == "0" {
				// Docker chooses one that nobody uses, over the ones of the proxy.
				continue
			}
			// It can be a range, and then Docker takes one of it.
			first, last, ranged := strings.Cut(binding.HostPort, "-")
			if !ranged {
				last = first
			}
			from, wrong := strconv.Atoi(first)
			to, wrongToo := strconv.Atoi(last)
			if wrong != nil || wrongToo != nil || slices.ContainsFunc(c.ports, func(port uint16) bool { return from <= int(port) && int(port) <= to }) {
				return true
			}
		}
	}
	return false
}

// startable fails when a container has a port that is reserved, and whoever
// starts it cannot give it one.
func (c *Client) startable(options ChangeOptions, containers ...container.InspectResponse) error {
	if !options.AllowHostAccess && slices.ContainsFunc(containers, func(item container.InspectResponse) bool { return c.takesPort(item.HostConfig) }) {
		return &HostAccessError{Reasons: []string{HostProxyPort}}
	}
	return nil
}

// nearProxy says why a new container would be in the way of the proxy or of the
// copies, or nothing.
func (c *Client) nearProxy(ctx context.Context, plan blueprint) ([]string, error) {
	var reasons []string
	if c.takesPort(plan.host) {
		reasons = append(reasons, HostProxyPort)
	}
	if IsTemporary(plan.name) || plan.config != nil && plan.config.Labels[proxyLabel] != "" {
		// The panel tells its copies and its sandboxes by their name, and its proxy
		// by its label.
		reasons = append(reasons, HostPanel)
	}
	if plan.config != nil && c.api.podman(ctx) {
		for name, value := range plan.config.Labels {
			// The empty ones are how the panel takes away the ones of an image.
			if value != "" && podmanObeys(name) {
				reasons = append(reasons, HostLabels)
				break
			}
		}
	}
	names := []string{string(plan.host.NetworkMode)}
	if plan.main != nil {
		for name := range plan.main.EndpointsConfig {
			names = append(names, name)
		}
	}
	for name := range plan.others {
		names = append(names, name)
	}
	inside, err := c.isPanelNetwork(ctx, names...)
	if err != nil {
		return nil, err
	}
	if inside && !slices.Contains(reasons, HostPanel) {
		reasons = append(reasons, HostPanel)
	}
	return reasons, nil
}

// awayFromProxy fails for whoever cannot have access to the server.
func (c *Client) awayFromProxy(ctx context.Context, plan blueprint, options ChangeOptions) error {
	if options.AllowHostAccess {
		return nil
	}
	reasons, err := c.nearProxy(ctx, plan)
	if err == nil && len(reasons) > 0 {
		err = &HostAccessError{Reasons: reasons}
	}
	return err
}

// isPanelNetwork says whether one of these is a network of the panel: the one of
// the proxy, the one of the copies or the one of the sandboxes.
func (c *Client) isPanelNetwork(ctx context.Context, names ...string) (bool, error) {
	for _, own := range []string{ProxyName, copierNetwork, sandboxNetwork} {
		if inside, err := c.isNetwork(ctx, own, names); err != nil || inside {
			return inside, err
		}
	}
	if !c.api.podman(ctx) {
		return false, nil
	}
	// There, each sandbox has its own.
	for _, name := range names {
		if name == "" || container.NetworkMode(name).IsContainer() {
			continue
		}
		found, err := c.api.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
		if err = translate(err); err != nil && !errors.Is(err, ErrNotFound) {
			return false, err
		}
		if IsSandbox(name) || err == nil && IsSandbox(found.Network.Name) {
			return true, nil
		}
	}
	return false, nil
}

// isProxyNetwork says whether one of these is the network of the proxy.
func (c *Client) isProxyNetwork(ctx context.Context, names ...string) (bool, error) {
	return c.isNetwork(ctx, ProxyName, names)
}

// isNetwork says whether one of these is a network. Docker also takes an
// identifier, or the start of it, as the name of one.
func (c *Client) isNetwork(ctx context.Context, wanted string, names []string) (bool, error) {
	if slices.Contains(names, wanted) {
		return true, nil
	}
	found, err := c.api.NetworkInspect(ctx, wanted, client.NetworkInspectOptions{})
	if err = translate(err); errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(names, func(name string) bool { return name != "" && strings.HasPrefix(found.Network.ID, name) }), nil
}

// atHome says whether the proxy is in its own network. Without it, nothing from
// outside reaches the proxy, and it does not start again.
func (c *Client) atHome(ctx context.Context, proxy container.InspectResponse) (bool, error) {
	if proxy.NetworkSettings == nil || proxy.NetworkSettings.Networks[ProxyName] == nil {
		return false, nil
	}
	found, err := c.api.NetworkInspect(ctx, ProxyName, client.NetworkInspectOptions{})
	if err = translate(err); errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	id := proxy.NetworkSettings.Networks[ProxyName].NetworkID
	return id == "" || id == found.Network.ID, nil
}
