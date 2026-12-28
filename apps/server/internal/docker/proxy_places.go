package docker

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// proxyDrivers are the networks where the proxy can enter. The others put it on
// a network card of the server.
var proxyDrivers = []string{"bridge", "overlay"}

// ProxyPlaces finds the containers of some applications, and the networks where
// the proxy meets them.
func (c *Client) ProxyPlaces(ctx context.Context, targets []ProxyTarget) ([]ProxyPlace, error) {
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, translate(err)
	}
	networks, err := c.api.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, translate(err)
	}
	useful := map[string]bool{}
	for _, item := range networks.Items {
		useful[item.Name] = slices.Contains(proxyDrivers, item.Driver) && item.Name != ProxyName
	}
	around := &neighbours{c: c}
	out := make([]ProxyPlace, 0, len(targets))
	for _, target := range targets {
		var found []container.Summary
		for _, item := range list.Items {
			if c.isTarget(item, target) {
				found = append(found, item)
			}
		}
		slices.SortFunc(found, func(a, b container.Summary) int { return cmp.Compare(c.summaryOf(a).Name, c.summaryOf(b).Name) })
		place, err := c.placeOf(ctx, around, found, useful)
		if err != nil {
			return nil, err
		}
		out = append(out, place)
	}
	return out, nil
}

func (c *Client) isTarget(item container.Summary, target ProxyTarget) bool {
	switch {
	case target.Panel:
		return c.isSelf(item.ID)
	case target.Container != "":
		// The proxy is not an application.
		return target.Container != ProxyName && c.summaryOf(item).Name == target.Container
	default:
		return target.Stack != "" && item.Labels[composeProject] == target.Stack && item.Labels[composeService] == target.Service &&
			!strings.EqualFold(item.Labels[composeOneOff], "true")
	}
}

// placeOf says where the containers of an application are. All of them are the
// same one, so what one of them can do counts for the rest.
func (c *Client) placeOf(ctx context.Context, around *neighbours, found []container.Summary, useful map[string]bool) (ProxyPlace, error) {
	if len(found) == 0 {
		return ProxyPlace{Problem: PlaceMissing}, nil
	}
	var place ProxyPlace
	for _, item := range found {
		place.Containers = append(place.Containers, item.ID)
		result, err := c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		if err = translate(err); errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return ProxyPlace{}, err
		}
		reasons, err := around.accessOf(ctx, item.ID, result.Container.HostConfig)
		if err != nil {
			return ProxyPlace{}, err
		}
		for _, reason := range reasons {
			if !slices.Contains(place.Access, reason) {
				place.Access = append(place.Access, reason)
			}
		}
	}
	reachable, main := false, c.api.mainNetwork(ctx)
	for _, item := range found {
		name, address, ok := meeting(item, useful, main)
		if !ok {
			continue
		}
		reachable = true
		if !slices.Contains(place.Networks, name) {
			place.Networks = append(place.Networks, name)
		}
		// One that starts again and again keeps its place. Otherwise the proxy
		// would have another configuration each time, and with each one it asks
		// again for the certificates that it does not have.
		if item.State != container.StateRunning && item.State != container.StateRestarting {
			continue
		}
		// Docker looks for a name in all the networks of the proxy, where
		// another container can answer to it: a service of a stack also has a
		// short name. The one of a container of a service is still good when it
		// is created again, and nobody else has one like that. The others go by
		// their identifier, which is good until then.
		//
		// Somebody can still choose any of them for another container, and
		// nobody can take the address of one that runs: so the ones with access
		// to the server go by their address.
		own := c.summaryOf(item).Name
		if stack := item.Labels[composeProject]; stack == "" || !strings.HasPrefix(own, stack+"-"+item.Labels[composeService]+"-") || strings.Contains(own, ".") {
			own = item.ID[:min(12, len(item.ID))]
		}
		if len(place.Access) > 0 || c.isSelf(item.ID) || name == main {
			own = address
		}
		if own != "" {
			place.Hosts = append(place.Hosts, own)
		}
	}
	place.Self = slices.ContainsFunc(found, func(item container.Summary) bool { return c.isSelf(item.ID) })
	slices.Sort(place.Networks)
	switch {
	case !reachable:
		place.Problem = PlaceNoNetwork
	case len(place.Hosts) == 0:
		place.Problem = PlaceStopped
	}
	return place, nil
}

// meeting returns the network where the proxy meets a container, and its
// address there. The one that the engine creates for everybody goes last: it is
// main.
func meeting(item container.Summary, useful map[string]bool, main string) (name, address string, ok bool) {
	if item.NetworkSettings == nil {
		return "", "", false
	}
	names := slices.SortedFunc(maps.Keys(item.NetworkSettings.Networks), func(a, b string) int {
		return cmp.Or(boolCompare(a == main, b == main), cmp.Compare(a, b))
	})
	for _, name := range names {
		if !useful[name] {
			continue
		}
		endpoint := item.NetworkSettings.Networks[name]
		switch {
		case endpoint != nil && endpoint.IPAddress.IsValid():
			address = endpoint.IPAddress.String()
		case endpoint != nil && endpoint.GlobalIPv6Address.IsValid():
			address = "[" + endpoint.GlobalIPv6Address.String() + "]"
		}
		return name, address, true
	}
	return "", "", false
}
