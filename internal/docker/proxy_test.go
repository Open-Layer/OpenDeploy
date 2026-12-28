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
	d.add("cache", "nginx:1", in(map[string]string{"shop_default": "172.18.0.10"}, of("shop", "cache")))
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

	short := func(name string) string { return d.find(name).ID[:12] }
	service := func(stack, service string) ProxyTarget { return ProxyTarget{Stack: stack, Service: service} }
	one := func(name string) ProxyTarget { return ProxyTarget{Container: name} }
	tests := []struct {
		target ProxyTarget
		want   ProxyPlace
	}{
		{service("shop", "web"), ProxyPlace{Networks: []string{"shop_default"}, Hosts: []string{"shop-web-1", "shop-web-2"}}},
		// Its name is the short one of a service in another network.
		{service("shop", "cache"), ProxyPlace{Networks: []string{"shop_default"}, Hosts: []string{short("cache")}}},
		{service("shop", "db"), ProxyPlace{Problem: PlaceMissing}},
		{service("", ""), ProxyPlace{Problem: PlaceMissing}},
		{one("nothing"), ProxyPlace{Problem: PlaceMissing}},
		// Without a name in that network, or with one that means something else.
		{one("plain"), ProxyPlace{Networks: []string{"bridge"}, Hosts: []string{"172.17.0.5"}}},
		{one("both"), ProxyPlace{Networks: []string{"swarm"}, Hosts: []string{short("both")}}},
		{one("localhost"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{short("localhost")}}},
		{one("a.example.com"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{short("a.example.com")}}},
		{one("stopped"), ProxyPlace{Problem: PlaceStopped, Networks: []string{"shop_z"}}},
		{one("again"), ProxyPlace{Networks: []string{"shop_z"}, Hosts: []string{short("again")}}},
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
		// They are the ones that the rest is about.
		if (len(places[i].Containers) == 0) != (test.want.Problem == PlaceMissing) {
			t.Errorf("%+v has the containers %q", test.target, places[i].Containers)
		}
		places[i].Containers = nil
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
	d.image("nginx:1", map[string]any{})
	d.networks["bridge"] = &network.Network{ID: "b", Name: "bridge", Driver: "bridge"}
	d.networks[ProxyName] = &network.Network{ID: "f00dcafe", Name: ProxyName, Driver: "bridge"}
	id := d.add(ProxyName, "nginx:1", theirs())
	other := d.add("other", "nginx:1", nil)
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
		"its volume":     {Name: "new", Image: "nginx:1", Mounts: []MountSpec{{Type: MountVolume, Source: ProxyName, Target: "/x"}}},
		"what it hears":  {Name: "new", Image: "nginx:1", Networks: []string{"container:" + id}},
		"its network":    {Name: "new", Image: "nginx:1", Networks: []string{ProxyName}},
		"a second one":   {Name: "new", Image: "nginx:1", Networks: []string{"bridge", ProxyName}},
		"its identifier": {Name: "new", Image: "nginx:1", Networks: []string{"f00d"}},
	} {
		if _, err := c.CreateContainer(ctx, spec, ChangeOptions{}); !slices.Contains(reasons(err), HostPanel) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{ProxyName, "f00dcafe"} {
		if err := c.ConnectNetwork(ctx, name, NetworkConnection{Container: other}, ChangeOptions{}); !slices.Contains(reasons(err), HostPanel) {
			t.Errorf("entering its network as %s: %v", name, err)
		}
	}
	// Without the proxy, somebody else can have its ports.
	for _, action := range []Action{ActionStop, ActionKill, ActionPause} {
		if err := c.ControlContainer(ctx, ProxyName, action, ChangeOptions{}); !slices.Contains(reasons(err), HostPanel) {
			t.Errorf("%s: %v", action, err)
		}
	}
	d.find(ProxyName).State = &container.State{Status: container.StateExited}
	if err := c.RemoveNetwork(ctx, ProxyName); !errors.Is(err, ErrConflict) {
		t.Errorf("deleting its network while it is stopped: %v", err)
	}
	if len(d.steps) != 0 {
		t.Errorf("the panel did %q", d.steps)
	}
	// Also before there is one, or after somebody turned it off.
	delete(d.containers, id)
	if err := c.CreateVolume(ctx, VolumeSpec{Name: ProxyName}, ChangeOptions{}); !slices.Contains(reasons(err), HostPanel) {
		t.Errorf("a volume with its name: %v", err)
	}
	if _, err := c.CreateNetwork(ctx, NetworkSpec{Name: ProxyName, Internal: true}, ChangeOptions{}); !slices.Contains(reasons(err), HostPanel) {
		t.Errorf("a network with its name: %v", err)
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

// Whoever has the ports of the proxy receives what people send to it.
func TestThePortsOfTheProxy(t *testing.T) {
	d := newDaemon(t)
	d.image("nginx:1", map[string]any{})
	published := func(port string) func(c *container.InspectResponse) {
		return func(c *container.InspectResponse) {
			c.HostConfig.PortBindings = network.PortMap{network.MustParsePort("80/tcp"): {{HostIP: netip.MustParseAddr("192.0.2.1"), HostPort: port}}}
			c.State = &container.State{Status: container.StateExited}
		}
	}
	old := d.add("old", "nginx:1", published("443"))
	free := d.add("free", "nginx:1", published("8080"))
	d.add("shop-web-1", "nginx:1", func(c *container.InspectResponse) {
		published("443")(c)
		c.Config.Labels = of("shop", "web")
	})
	c := d.client("")
	ctx := t.Context()
	taken := func(err error) bool {
		var access *HostAccessError
		return errors.As(err, &access) && slices.Contains(access.Reasons, HostProxyPort)
	}
	with := func(host uint16) ContainerSpec {
		return ContainerSpec{Name: "new", Image: "nginx:1", Ports: []PublishedPort{{HostIP: "127.0.0.1", HostPort: host, ContainerPort: 80, Protocol: "tcp"}}}
	}
	c.ReservePorts([]uint16{80, 443})
	for _, port := range []uint16{80, 443} {
		if _, err := c.CreateContainer(ctx, with(port), ChangeOptions{}); !taken(err) {
			t.Errorf("a new container with the port %d: %v", port, err)
		}
	}
	// Other programs write a range, and Docker takes one of it.
	for port, want := range map[string]bool{"400-500": true, "444-500": false, "443-443": true, "x": true, "": false, "0": false} {
		host := &container.HostConfig{PortBindings: network.PortMap{network.MustParsePort("80/tcp"): {{HostPort: port}}}}
		if got := c.takesPort(host); got != want {
			t.Errorf("%q takes a port of the proxy: %v", port, got)
		}
	}
	if err := c.ControlContainer(ctx, old, ActionStart, ChangeOptions{}); !taken(err) {
		t.Errorf("starting one that had it: %v", err)
	}
	if err := c.ControlStack(ctx, "shop", ActionStart, ChangeOptions{}); !taken(err) {
		t.Errorf("starting a stack that had it: %v", err)
	}
	if len(d.steps) != 0 {
		t.Errorf("the panel did %q", d.steps)
	}
	if err := c.ControlContainer(ctx, free, ActionStart, ChangeOptions{}); err != nil {
		t.Errorf("another port: %v", err)
	}
	if err := c.ControlContainer(ctx, old, ActionStart, ChangeOptions{AllowHostAccess: true}); err != nil {
		t.Errorf("an administrator: %v", err)
	}
	c.ReservePorts(nil)
	if err := c.ControlContainer(ctx, old, ActionRestart, ChangeOptions{}); err != nil {
		t.Errorf("without a proxy: %v", err)
	}
}

// Without its network nothing reaches the proxy, whatever its configuration is.
func TestAProxyWithoutItsNetwork(t *testing.T) {
	ctx := t.Context()
	for name, change := range map[string]func(d *daemon, proxy *container.InspectResponse){
		"somebody took it out": func(_ *daemon, proxy *container.InspectResponse) { delete(proxy.NetworkSettings.Networks, ProxyName) },
		"it is gone":           func(d *daemon, _ *container.InspectResponse) { delete(d.networks, ProxyName) },
		"it is another one": func(_ *daemon, proxy *container.InspectResponse) {
			proxy.NetworkSettings.Networks[ProxyName].NetworkID = "of before"
		},
	} {
		d := newDaemon(t)
		d.networks[ProxyName] = &network.Network{ID: "now", Name: ProxyName, Driver: "bridge"}
		proxy := d.find(d.add(ProxyName, "nginx:1", theirs()))
		c := d.client("")
		if home, err := c.atHome(ctx, *proxy); err != nil || !home {
			t.Fatalf("%s, before: %v, %v", name, home, err)
		}
		change(d, proxy)
		if home, err := c.atHome(ctx, *proxy); err != nil || home {
			t.Errorf("%s: %v, %v", name, home, err)
		}
	}
}
