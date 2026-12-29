package docker

import (
	"net/netip"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

func TestPorts(t *testing.T) {
	d := newDaemon(t)
	bind := func(port string, hosts ...network.PortBinding) func(*container.InspectResponse) {
		return func(c *container.InspectResponse) {
			c.HostConfig.PortBindings = network.PortMap{network.MustParsePort(port): hosts}
			c.Config.Labels = map[string]string{composeProject: "shop", composeService: "web"}
		}
	}
	stopped := func(change func(*container.InspectResponse)) func(*container.InspectResponse) {
		return func(c *container.InspectResponse) {
			change(c)
			c.State = &container.State{Status: container.StateExited}
		}
	}
	local := netip.MustParseAddr("127.0.0.1")
	d.add("web", "nginx:1", bind("80/tcp", network.PortBinding{HostPort: "8080"}))
	d.add("db", "nginx:1", bind("5432/tcp", network.PortBinding{HostIP: local, HostPort: "5432"}))
	d.add("old", "nginx:1", stopped(bind("80/tcp", network.PortBinding{HostIP: local, HostPort: "8080"})))
	// The engine chooses these when they start.
	d.add("any", "nginx:1", stopped(bind("80/tcp", network.PortBinding{})))
	d.add("range", "nginx:1", stopped(bind("80/tcp", network.PortBinding{HostPort: "9000-9010"})))
	d.add("none", "nginx:1", nil)

	ports, err := d.client("").Ports(t.Context())
	if err != nil || len(ports) != 3 {
		t.Fatalf("Ports() = %+v, %v", ports, err)
	}
	db, web, old := ports[0], ports[1], ports[2]
	if db.Container != "db" || db.Port != 5432 || db.Address != "127.0.0.1" || !db.InUse {
		t.Errorf("db: %+v", db)
	}
	if web.Container != "web" || web.Port != 8080 || web.Address != "" || web.ContainerPort != 80 || web.Protocol != "tcp" || !web.InUse || web.Project != "shop" || web.Service != "web" {
		t.Errorf("web: %+v", web)
	}
	if old.Container != "old" || old.Port != 8080 || old.Address != "127.0.0.1" || old.InUse {
		t.Errorf("old: %+v", old)
	}
	if !web.Clashes(old) || !old.Clashes(web) || web.Clashes(db) || web.Clashes(web) {
		t.Error("the clash is not the one of web and old")
	}
}

func TestClashes(t *testing.T) {
	on := func(change func(p *PortUse)) PortUse {
		p := PortUse{Port: 80, Protocol: "tcp", ContainerID: "a"}
		change(&p)
		return p
	}
	other := PortUse{Port: 80, Protocol: "tcp", ContainerID: "b", Pod: "pod"}
	for name, tc := range map[string]struct {
		port PortUse
		want bool
	}{
		"the same":              {on(func(*PortUse) {}), true},
		"one that runs":         {on(func(p *PortUse) { p.InUse = true }), true},
		"every address and one": {on(func(p *PortUse) { p.Address = "127.0.0.1" }), true},
		"another port":          {on(func(p *PortUse) { p.Port = 81 }), false},
		"another protocol":      {on(func(p *PortUse) { p.Protocol = "udp" }), false},
		"the same container":    {on(func(p *PortUse) { p.ContainerID = "b" }), false},
		"the same pod":          {on(func(p *PortUse) { p.Pod = "pod" }), false},
	} {
		if got := tc.port.Clashes(other); got != tc.want || other.Clashes(tc.port) != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	first, second := PortUse{Port: 80, ContainerID: "a", Address: "192.0.2.1"}, PortUse{Port: 80, ContainerID: "b", Address: "192.0.2.2"}
	if first.Clashes(second) {
		t.Error("two addresses of the server clash")
	}
	first, second = PortUse{Port: 80, ContainerID: "a", InUse: true}, PortUse{Port: 80, ContainerID: "b", InUse: true}
	if first.Clashes(second) {
		t.Error("two containers that run clash")
	}
}
