package docker

import (
	"errors"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

// theirs is the container of the proxy, as the panel creates it.
func theirs(networks ...string) func(c *container.InspectResponse) {
	return func(c *container.InspectResponse) {
		c.Config.Labels = map[string]string{proxyLabel: "x"}
		c.HostConfig.CapAdd = []string{"CAP_NET_BIND_SERVICE"}
		c.NetworkSettings.Networks = map[string]*network.EndpointSettings{ProxyName: {}}
		for _, name := range networks {
			c.NetworkSettings.Networks[name] = &network.EndpointSettings{}
		}
	}
}

func in(networks map[string]string, labels map[string]string) func(c *container.InspectResponse) {
	return func(c *container.InspectResponse) {
		c.Config.Labels = labels
		c.NetworkSettings.Networks = map[string]*network.EndpointSettings{}
		for name, address := range networks {
			endpoint := &network.EndpointSettings{}
			if address != "" {
				endpoint.IPAddress = netip.MustParseAddr(address)
			}
			c.NetworkSettings.Networks[name] = endpoint
		}
	}
}

func of(stack, service string) map[string]string {
	return map[string]string{composeProject: stack, composeService: service}
}

func TestWhereTheApplicationsAre(t *testing.T) {
	d := newDaemon(t)
	for name, driver := range map[string]string{"bridge": "bridge", "host": "host", "shop_default": "bridge", "shop_z": "bridge", "swarm": "overlay", "card": "macvlan", ProxyName: "bridge"} {
		d.networks[name] = &network.Network{ID: name, Name: name, Driver: driver}
	}
	d.add("shop-web-1", "nginx:1", in(map[string]string{"shop_default": "172.18.0.2", "shop_z": "172.19.0.2"}, of("shop", "web")))
	d.add("shop-web-2", "nginx:1", in(map[string]string{"shop_default": "172.18.0.3", "shop_z": "172.19.0.3"}, of("shop", "web")))
	d.add("shop-web-3", "nginx:1", func(c *container.InspectResponse) {
		in(map[string]string{"shop_default": ""}, of("shop", "web"))(c)
		c.State = &container.State{Status: container.StateExited}
	})
	once := of("shop", "web")
	once[composeOneOff] = "True"
	d.add("shop-web-run", "nginx:1", in(map[string]string{"shop_default": "172.18.0.9"}, once))
	d.add("plain", "nginx:1", in(map[string]string{"bridge": "172.17.0.5"}, nil))
	d.add("both", "nginx:1", in(map[string]string{"bridge": "172.17.0.6", "swarm": "10.0.0.6"}, nil))
	d.add("localhost", "nginx:1", in(map[string]string{"shop_z": "172.19.0.7"}, nil))
	d.add("a.example.com", "nginx:1", in(map[string]string{"shop_z": "172.19.0.8"}, nil))
	d.add("stopped", "nginx:1", func(c *container.InspectResponse) {
		in(map[string]string{"shop_z": ""}, nil)(c)
		c.State = &container.State{Status: container.StateExited}
	})
	d.add("again", "nginx:1", func(c *container.InspectResponse) {
		in(map[string]string{"shop_z": ""}, nil)(c)
		c.State = &container.State{Status: container.StateRestarting}
	})
	d.add("server", "nginx:1", in(map[string]string{"host": ""}, nil))
	d.add("card", "nginx:1", in(map[string]string{"card": "192.168.1.9"}, nil))
	d.add("mate", "nginx:1", in(nil, nil))
	d.add("strong", "nginx:1", func(c *container.InspectResponse) {
		in(map[string]string{"shop_z": "172.19.0.10"}, nil)(c)
		c.HostConfig.Privileged = true
	})
	d.add(ProxyName, "nginx:1", theirs("shop_z"))
	self := d.add("panel", "nginx:1", in(map[string]string{"shop_z": "172.19.0.11"}, nil))

	service := func(stack, service string) ProxyTarget { return ProxyTarget{Stack: stack, Service: service} }
	one := func(name string) ProxyTarget { return ProxyTarget{Container: name} }
	tests := []struct {
		target ProxyTarget
		want   ProxyPlace
	}{
		{service("shop", "web"), ProxyPlace{Networks: []string{"shop_default"}, Hosts: []string{"shop-web-1", "shop-web-2"}}},
		{service("shop", "db"), ProxyPlace{Problem: PlaceMissing}},
		{service("", ""), ProxyPlace{Problem: PlaceMissing}},
		{one("nothing"), ProxyPlace{Problem: PlaceMissing}},
		// Without a name in that network, or with one that means something else.
		{one("plain"), ProxyPlace{Networks: []string{"bridge"}, Hosts: []string{"172.17.0.5"}}},
		{one("both"), ProxyPlace{Networks: []string{"swarm"}, Hosts: []string{"both"}}},
		{one("localhost"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{"172.19.0.7"}}},
		{one("a.example.com"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{"172.19.0.8"}}},
		{one("stopped"), ProxyPlace{Problem: PlaceStopped, Networks: []string{"shop_z"}}},
		{one("again"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{"again"}}},
		{one("server"), ProxyPlace{Problem: PlaceNoNetwork}},
		{one("card"), ProxyPlace{Problem: PlaceNoNetwork}},
		{one("mate"), ProxyPlace{Problem: PlaceNoNetwork}},
		{one("strong"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{"172.19.0.10"}, Access: []string{HostPrivileged}}},
		{ProxyTarget{Panel: true}, ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{"172.19.0.11"}, Self: true}},
		{one("panel"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{"172.19.0.11"}, Self: true}},
		{one(ProxyName), ProxyPlace{Problem: PlaceMissing}},
	}
	targets := make([]ProxyTarget, len(tests))
	for i, test := range tests {
		targets[i] = test.target
	}
	places, err := d.client(self).ProxyPlaces(t.Context(), targets)
	if err != nil || len(places) != len(tests) {
		t.Fatalf("%+v, %v", places, err)
	}
	for i, test := range tests {
		if !reflect.DeepEqual(places[i], test.want) {
			t.Errorf("%+v is at %+v, not %+v", test.target, places[i], test.want)
		}
	}
}

// The proxy receives the private keys of the domains. So the panel does not
// take a container as it because of its name and its labels, which an operator
// can write.
func TestAProxyOfSomebodyElse(t *testing.T) {
	d := newDaemon(t)
	d.add(ProxyName, "nginx:1", func(c *container.InspectResponse) { c.Config.Labels = map[string]string{proxyLabel: "x"} })
	c := d.client("")
	if _, err := c.Proxy(t.Context()); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the panel uses it: %v", err)
	}
	if err := c.SetProxy(t.Context(), ProxySpec{HTTPPort: 80, HTTPSPort: 443, Config: []byte("secret")}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the panel gives it the configuration: %v", err)
	}
	if err := c.RemoveProxy(t.Context()); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the panel deletes it: %v", err)
	}
	if len(d.steps) != 0 || len(d.files) != 0 {
		t.Errorf("the panel did %q and wrote %v", d.steps, slices.Collect(maps.Keys(d.files)))
	}
}

func TestWhoCanReachTheProxy(t *testing.T) {
	d := newDaemon(t)
	id := d.add(ProxyName, "nginx:1", theirs())
	c := d.client("")
	ctx := t.Context()
	var access *HostAccessError
	reasons := func(err error) []string {
		if errors.As(err, &access) {
			return access.Reasons
		}
		return nil
	}
	for name, spec := range map[string]ContainerSpec{
		"its volume":  {Name: "new", Image: "nginx:1", Mounts: []MountSpec{{Type: MountVolume, Source: ProxyName, Target: "/x"}}},
		"its network": {Name: "new", Image: "nginx:1", Networks: []string{"container:" + id}},
	} {
		if _, err := c.CreateContainer(ctx, spec, ChangeOptions{}); !slices.Contains(reasons(err), HostPanel) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Also before there is one, or after somebody turned it off.
	delete(d.containers, id)
	if err := c.CreateVolume(ctx, VolumeSpec{Name: ProxyName}, ChangeOptions{}); !slices.Contains(reasons(err), HostPanel) {
		t.Errorf("a volume with its name: %v", err)
	}
}

func TestTheProxyLeavesANetworkThatGoesAway(t *testing.T) {
	d := newDaemon(t)
	d.networks["shop_default"] = &network.Network{ID: "shop_default", Name: "shop_default", Driver: "bridge", Labels: map[string]string{composeProject: "shop"}}
	d.networks["used"] = &network.Network{ID: "used", Name: "used", Driver: "bridge"}
	d.add(ProxyName, "nginx:1", theirs("shop_default", "used"))
	d.add("shop-web-1", "nginx:1", in(map[string]string{"shop_default": "172.18.0.2"}, of("shop", "web")))
	d.add("other", "nginx:1", in(map[string]string{"used": "172.18.0.2"}, nil))
	c := d.client("")
	if err := c.RemoveStack(t.Context(), "shop", false, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.networks["shop_default"] != nil {
		t.Error("the network of the stack is still there")
	}
	// It stays where somebody else is.
	if err := c.RemoveNetwork(t.Context(), "used"); !errors.Is(err, ErrConflict) {
		t.Errorf("a network in use: %v", err)
	}
	if proxy, err := c.Proxy(t.Context()); err != nil || !slices.Equal(proxy.Networks, []string{"used"}) {
		t.Errorf("the proxy is in %v, %v", proxy.Networks, err)
	}
}
