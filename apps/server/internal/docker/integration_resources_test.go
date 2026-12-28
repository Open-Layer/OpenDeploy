//go:build integration

package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/client"
)

func TestIntegrationImages(t *testing.T) {
	c, ctx := engine(t)
	name := testName(t)
	id := testImage(ctx, t, c, name+":one")

	if err := c.TagImage(ctx, id, name+":two", ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	found, err := c.Image(ctx, name+":two")
	if err != nil {
		t.Fatal(err)
	}
	if found.ID != id || !slices.Equal(found.Tags, []string{name + ":one", name + ":two"}) || found.Size <= 0 || found.Created.IsZero() ||
		!strings.HasPrefix(found.Platform, "linux/") || !slices.Equal(found.Command, []string{"/hello"}) || found.Labels[testLabel] != "1" || len(found.Layers) == 0 {
		t.Errorf("image = %+v", found)
	}
	images, err := c.Images(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(images, func(i ImageSummary) bool { return i.ID == id })
	if at < 0 || !slices.Equal(images[at].Tags, found.Tags) || len(images[at].UsedBy) != 0 {
		t.Errorf("the list has %+v", images)
	}

	// With several names, one goes and the image stays.
	removal, err := c.RemoveImage(ctx, name+":one", false)
	if err != nil || removal.Deleted || !slices.Equal(removal.Untagged, []string{name + ":one"}) {
		t.Errorf("remove a name: %+v, %v", removal, err)
	}

	created, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: testName(t), Image: name + ":two"})
	if err != nil {
		t.Fatal(err)
	}
	remove := func(ctx context.Context) {
		_, _ = c.api.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
	}
	cleanup(t, remove)
	if used, err := c.Image(ctx, id); err != nil || len(used.UsedBy) != 1 {
		t.Errorf("the image is used by %v, %v", used.UsedBy, err)
	}
	if _, err := c.RemoveImage(ctx, name+":two", false); !errors.Is(err, ErrConflict) {
		t.Errorf("remove an image in use: %v", err)
	}
	remove(ctx)
	if removal, err := c.RemoveImage(ctx, name+":two", false); err != nil || !removal.Deleted {
		t.Errorf("remove the last name: %+v, %v", removal, err)
	}
	if _, err := c.Image(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("the image is still there: %v", err)
	}
	if err := c.TagImage(ctx, "opendeploy-test/missing", "x:1", ChangeOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("tag an image that does not exist: %v", err)
	}
}

func TestIntegrationVolumes(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	name := testName(t)
	if err := c.CreateVolume(ctx, VolumeSpec{Name: name, Labels: testLabels}, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _ = c.RemoveVolume(ctx, name, everything) })
	if err := c.CreateVolume(ctx, VolumeSpec{Name: name}, ChangeOptions{}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the same name twice: %v", err)
	}
	var access *HostAccessError
	path := VolumeSpec{Name: testName(t), Options: map[string]string{"type": "none", "o": "bind", "device": "/"}}
	if err := c.CreateVolume(ctx, path, ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("a volume that is a path of the server: %v", err)
	}

	box := testContainer(ctx, t, c, ContainerSpec{Mounts: []MountSpec{{Type: MountVolume, Source: name, Target: "/data"}}}, ChangeOptions{})
	run(ctx, t, c, box.Name, TerminalOptions{Command: []string{"dd", "if=/dev/zero", "of=/data/file", "bs=1024", "count=100"}})
	found, err := c.Volume(ctx, name)
	if err != nil || found.Driver != "local" || found.Created.IsZero() || found.Mountpoint == "" || found.Anonymous || found.OnHost || !slices.Equal(found.UsedBy, []string{box.Name}) {
		t.Errorf("volume = %+v, %v", found, err)
	}
	volumes, err := c.Volumes(ctx)
	if err != nil || !slices.ContainsFunc(volumes, func(v Volume) bool { return v.Name == name && slices.Equal(v.UsedBy, []string{box.Name}) }) {
		t.Errorf("the list has %+v, %v", volumes, err)
	}
	sizes, err := c.VolumeSizes(ctx)
	if err != nil || sizes[name] < 100<<10 {
		t.Errorf("sizes = %v, %v", sizes, err)
	}

	if err := c.RemoveVolume(ctx, name, everything); !errors.Is(err, ErrConflict) {
		t.Errorf("remove a volume in use: %v", err)
	}
	if err := c.RemoveContainer(ctx, box.Name, RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveVolume(ctx, name, everything); err != nil {
		t.Errorf("remove: %v", err)
	}
	if _, err := c.Volume(ctx, name); !errors.Is(err, ErrNotFound) {
		t.Errorf("the volume is still there: %v", err)
	}
}

func TestIntegrationNetworks(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	name := testName(t)
	id, err := c.CreateNetwork(ctx, NetworkSpec{Name: name, Internal: true, Labels: testLabels, Subnets: []Subnet{{Range: "10.213.77.0/24", Gateway: "10.213.77.1", IPRange: "10.213.77.128/25"}}}, everything)
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _ = c.RemoveNetwork(ctx, id) })
	if _, err := c.CreateNetwork(ctx, NetworkSpec{Name: name}, ChangeOptions{}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the same name twice: %v", err)
	}
	var access *HostAccessError
	if _, err := c.CreateNetwork(ctx, NetworkSpec{Name: testName(t), Driver: "macvlan", Parent: "eth0"}, ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("a network on a card of the server: %v", err)
	}

	box := testContainer(ctx, t, c, ContainerSpec{}, ChangeOptions{})
	connection := NetworkConnection{Container: box.Name, Aliases: []string{"store"}, IPv4: "10.213.77.9"}
	if err := c.ConnectNetwork(ctx, name, connection, ChangeOptions{}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := c.ConnectNetwork(ctx, name, connection, ChangeOptions{}); !errors.Is(err, ErrConflict) {
		t.Errorf("connect it again: %v", err)
	}
	found, err := c.Network(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	// Podman does not say which part of a range it uses for the containers.
	main, part := "bridge", "10.213.77.128/25"
	if isPodman(ctx, t, c) {
		main, part = "podman", ""
	}
	if found.ID != id || found.Driver != "bridge" || !found.Internal || found.Predefined || found.Created.IsZero() || !slices.Equal(found.UsedBy, []string{box.Name}) ||
		!slices.Equal(found.Subnets, []Subnet{{Range: "10.213.77.0/24", Gateway: "10.213.77.1", IPRange: part}}) ||
		len(found.Members) != 1 || found.Members[0].Name != box.Name || found.Members[0].IPv4 != "10.213.77.9" {
		t.Errorf("network = %+v", found)
	}
	inside, err := c.Container(ctx, box.Name)
	if err != nil || !slices.Equal(slices.Sorted(slices.Values(inside.Spec.Networks)), slices.Sorted(slices.Values([]string{main, name}))) || !slices.Equal(inside.Networks[slices.IndexFunc(inside.Networks, func(n ContainerNetwork) bool { return n.Name == name })].Aliases, []string{"store"}) {
		t.Errorf("the container is in %+v, %v", inside.Networks, err)
	}

	for _, asked := range []string{name, id} {
		if err := c.RemoveNetwork(ctx, asked); !errors.Is(err, ErrConflict) {
			t.Errorf("remove a network in use, as %s: %v", asked, err)
		}
	}
	if err := c.DisconnectNetwork(ctx, name, box.Name, ChangeOptions{}); err != nil {
		t.Errorf("disconnect: %v", err)
	}
	if err := c.RemoveNetwork(ctx, name); err != nil {
		t.Errorf("remove: %v", err)
	}
	if err := c.RemoveNetwork(ctx, main); !errors.Is(err, ErrPredefined) {
		t.Errorf("remove a network of Docker: %v", err)
	}
	networks, err := c.Networks(ctx)
	if err != nil || !slices.ContainsFunc(networks, func(n Network) bool { return n.Name == main && n.Predefined }) {
		t.Errorf("the list has %+v, %v", networks, err)
	}
}

func TestIntegrationPorts(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	first := testContainer(ctx, t, c, ContainerSpec{Command: []string{"sleep", "600"}, Ports: []PublishedPort{{HostIP: "127.0.0.1", ContainerPort: 8080}, {ContainerPort: 9000, Protocol: "udp"}}}, ChangeOptions{})
	found, err := c.Container(ctx, first.Name)
	if err != nil {
		t.Fatal(err)
	}
	taken := found.Ports[0].HostPort
	of := func(name string) []PortUse {
		t.Helper()
		ports, err := c.Ports(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(ports, func(p PortUse) bool { return p.Container != name })
	}
	ports := of(first.Name)
	if len(ports) != 2 || !ports[0].InUse || !ports[1].InUse {
		t.Fatalf("the ports of one that runs are %+v", ports)
	}
	tcp := ports[slices.IndexFunc(ports, func(p PortUse) bool { return p.Protocol == "tcp" })]
	if tcp.Port != taken || tcp.Address != "127.0.0.1" || tcp.ContainerPort != 8080 {
		t.Errorf("the port of one that runs is %+v, want %d", tcp, taken)
	}

	// One that stopped still asks for the port that somebody chose for it.
	second := testContainer(ctx, t, c, ContainerSpec{Command: []string{"sleep", "600"}, Ports: []PublishedPort{{HostIP: "127.0.0.1", HostPort: found.Ports[1].HostPort, ContainerPort: 80}}}, ChangeOptions{})
	if err := c.ControlContainer(ctx, second.Name, ActionStop, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	ports = of(second.Name)
	if len(ports) != 1 || ports[0].InUse || ports[0].Port != found.Ports[1].HostPort || ports[0].Protocol != "tcp" || ports[0].Address != "127.0.0.1" {
		t.Errorf("the ports of one that stopped are %+v", ports)
	}
}
