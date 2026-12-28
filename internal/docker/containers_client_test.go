package docker

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

var everything = ChangeOptions{AllowHostAccess: true}

// quick makes a new container prove itself in a moment.
func quick(t *testing.T) {
	t.Helper()
	oldTime, oldStep := settleTime, settleStep
	settleTime, settleStep = 60*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { settleTime, settleStep = oldTime, oldStep })
}

func specOf(t *testing.T, c *Client, id string) ContainerSpec {
	t.Helper()
	found, err := c.Container(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return found.Spec
}

func TestReplaceAContainer(t *testing.T) {
	quick(t)
	d := newDaemon(t)
	old := d.add("web", "nginx:1", nil)
	c := d.client("")

	spec := specOf(t, c, "web")
	spec.Image, spec.Networks = "nginx:2", []string{"bridge", "back"}
	change, err := c.ReplaceContainer(context.Background(), "web", spec, ChangeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !change.Recreated || change.ID == old || len(change.Warnings) != 0 {
		t.Errorf("unexpected change: %+v", change)
	}
	if want := []string{"web running nginx:2"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers = %q, want %q", d.names(), want)
	}
	// The old one stops before the new one starts, because they share ports,
	// and it is deleted last.
	order := strings.Join(d.steps, ", ")
	parked := strings.TrimPrefix(strings.Split(order, ", ")[len(d.steps)-1], "remove ")
	if want := "rename web, create web, connect back, stop " + parked + ", start web, remove " + parked; order != want || !strings.HasPrefix(parked, "web-previous-") {
		t.Errorf("steps = %q, want %q", order, want)
	}
	// The values of the old image did not follow.
	if fresh := d.find("web"); len(fresh.Config.Env) != 0 || fresh.Config.Cmd != nil {
		t.Errorf("unexpected configuration: %+v", fresh.Config)
	}
}

func TestAReplacementThatFailsLeavesTheOldContainer(t *testing.T) {
	quick(t)
	cases := []struct {
		name  string
		setup func(d *daemon)
		check func(err error) bool
	}{
		{"it cannot be created",
			func(d *daemon) { d.fail["create web"] = failure{http.StatusBadRequest, "invalid mount config"} },
			func(err error) bool { return errors.Is(err, ErrInvalid) && Message(err) == "invalid mount config" }},
		{"it cannot join a network",
			func(d *daemon) { d.fail["connect back"] = failure{http.StatusNotFound, "network back not found"} },
			func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"the old one does not stop",
			func(d *daemon) {
				d.fail["stop web-previous"] = failure{http.StatusInternalServerError, "cannot stop container"}
			},
			func(err error) bool { return errors.Is(err, ErrFailed) }},
		{"it cannot start",
			func(d *daemon) {
				d.fail["start nginx:2"] = failure{http.StatusInternalServerError, "Bind for 0.0.0.0:81 failed: port is already allocated"}
			},
			func(err error) bool { return errors.Is(err, ErrPortTaken) }},
		{"it ends at once",
			func(d *daemon) { d.exits["nginx:2"] = 3 },
			func(err error) bool {
				var start *StartError
				return errors.As(err, &start) && start.ExitCode == 3 && start.Output == "a line\nno configuration file"
			}},
	}
	for _, tc := range cases {
		d := newDaemon(t)
		old := d.add("web", "nginx:1", nil)
		d.logs = append(frame(1, "2026-12-27T10:00:00.000000001Z a line\n"), frame(2, "2026-12-27T10:00:01Z no configuration file\n")...)
		tc.setup(d)
		c := d.client("")

		spec := specOf(t, c, "web")
		spec.Image, spec.Networks = "nginx:2", []string{"bridge", "back"}
		if _, err := c.ReplaceContainer(context.Background(), "web", spec, ChangeOptions{}); err == nil || !tc.check(err) {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
		}
		if want := []string{"web running nginx:1"}; !slices.Equal(d.names(), want) {
			t.Errorf("%s: containers = %q, want %q (steps %q)", tc.name, d.names(), want, d.steps)
		}
		if again := d.find("web"); again == nil || again.ID != old {
			t.Errorf("%s: the container is not the one of before", tc.name)
		}
	}
}

func TestAReplacementThatCannotGoBackSaysSo(t *testing.T) {
	quick(t)
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	// Something took the port meanwhile, so neither of them starts.
	d.fail["start web"] = failure{http.StatusInternalServerError, "Bind for 0.0.0.0:80 failed: port is already allocated"}
	c := d.client("")

	spec := specOf(t, c, "web")
	spec.Image = "nginx:2"
	_, err := c.ReplaceContainer(context.Background(), "web", spec, ChangeOptions{})
	var rollback *RollbackError
	if !errors.As(err, &rollback) || rollback.Container != "web" || !strings.Contains(rollback.Problem, "port is already allocated") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !errors.Is(err, ErrPortTaken) {
		t.Errorf("the reason of the change is lost: %v", err)
	}
	// It has its name and its configuration. Only starting it is left.
	if want := []string{"web exited nginx:1"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers = %q, want %q", d.names(), want)
	}
}

func TestReplaceKeepsTheState(t *testing.T) {
	quick(t)
	stopped := func(c *container.InspectResponse) { c.State = &container.State{Status: container.StateExited} }
	paused := func(c *container.InspectResponse) {
		c.State = &container.State{Status: container.StatePaused, Running: true, Paused: true}
	}
	for name, tc := range map[string]struct {
		change func(c *container.InspectResponse)
		want   string
	}{
		"stopped": {stopped, "web created nginx:2"},
		"paused":  {paused, "web paused nginx:2"},
	} {
		d := newDaemon(t)
		d.add("web", "nginx:1", tc.change)
		c := d.client("")
		spec := specOf(t, c, "web")
		spec.Image = "nginx:2"
		if _, err := c.ReplaceContainer(context.Background(), "web", spec, ChangeOptions{}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(d.names(), []string{tc.want}) {
			t.Errorf("%s: containers = %q, want %q", name, d.names(), tc.want)
		}
	}
}

func TestSomeChangesNeedNoNewContainer(t *testing.T) {
	d := newDaemon(t)
	id := d.add("web", "nginx:1", func(c *container.InspectResponse) {
		c.HostConfig.Memory, c.HostConfig.MemorySwap = 100<<20, 200<<20
	})
	c := d.client("")
	ctx := context.Background()

	spec := specOf(t, c, "web")
	change, err := c.ReplaceContainer(ctx, "web", spec, ChangeOptions{})
	if err != nil || change.ID != id || change.Recreated || len(d.steps) != 0 {
		t.Errorf("no change at all: %+v, %v, steps %q", change, err, d.steps)
	}

	spec.Name, spec.RestartPolicy, spec.MemoryBytes, spec.CPUs = "site", "always", 150<<20, 0.5
	change, err = c.ReplaceContainer(ctx, "web", spec, ChangeOptions{})
	if err != nil || change.ID != id || change.Recreated {
		t.Fatalf("a new name and new limits: %+v, %v", change, err)
	}
	if want := []string{"update web", "rename web"}; !slices.Equal(d.steps, want) {
		t.Errorf("steps = %q, want %q", d.steps, want)
	}
	if got := specOf(t, c, "site"); !sameSpec(got, normal(spec)) {
		t.Errorf("the container is %+v, want %+v", got, spec)
	}

	// The same container again, as to use a newer image with the same name.
	quick(t)
	change, err = c.ReplaceContainer(ctx, "site", spec, ChangeOptions{Recreate: true})
	if err != nil || !change.Recreated || change.ID == id {
		t.Errorf("the same container again: %+v, %v", change, err)
	}

	// A limit cannot be taken away from a container that exists.
	spec.MemoryBytes = 0
	if change, err = c.ReplaceContainer(ctx, "site", spec, ChangeOptions{}); err != nil || !change.Recreated {
		t.Errorf("without a limit of memory: %+v, %v", change, err)
	}
}

func TestReplaceRefuses(t *testing.T) {
	quick(t)
	ctx := context.Background()
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	d.add("job", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.AutoRemove = true })
	d.add("other", "nginx:1", nil)
	c := d.client("")

	spec := specOf(t, c, "web")
	spec.Image = "nginx:3"
	if _, err := c.ReplaceContainer(ctx, "web", spec, ChangeOptions{}); !errors.Is(err, ErrImageMissing) {
		t.Errorf("an image that is not in the engine: %v", err)
	}
	spec.Image, spec.Name = "nginx:2", "other"
	if _, err := c.ReplaceContainer(ctx, "web", spec, ChangeOptions{}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the name of another container: %v", err)
	}
	job := specOf(t, c, "job")
	job.Image = "nginx:2"
	if _, err := c.ReplaceContainer(ctx, "job", job, ChangeOptions{}); !errors.Is(err, ErrAutoRemove) {
		t.Errorf("a container that deletes itself: %v", err)
	}
	if _, err := c.ReplaceContainer(ctx, "missing", spec, ChangeOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a container that does not exist: %v", err)
	}
	unlock, ok := c.lock(d.find("web").ID)
	if !ok {
		t.Fatal("the container is locked")
	}
	if _, err := c.ReplaceContainer(ctx, "web", spec, ChangeOptions{}); !errors.Is(err, ErrBusy) {
		t.Errorf("two changes at once: %v", err)
	}
	unlock()
	if want := []string{"job running nginx:1", "other running nginx:1", "web running nginx:1"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers = %q, want %q", d.names(), want)
	}
}

func TestAPersonThatLeavesDoesNotStopAReplacement(t *testing.T) {
	quick(t)
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	c := d.client("")
	spec := specOf(t, c, "web")
	spec.Image = "nginx:2"

	ctx, leave := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := c.ReplaceContainer(ctx, "web", spec, ChangeOptions{})
		done <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		d.mu.Lock()
		started := len(d.steps) > 0
		d.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the replacement did not start")
		}
	}
	leave()
	if err := <-done; err != nil {
		t.Errorf("the replacement stopped half way: %v", err)
	}
	if want := []string{"web running nginx:2"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers = %q, want %q", d.names(), want)
	}
}

func TestCreateAContainer(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	c := d.client("")
	spec := ContainerSpec{Name: "web", Image: "nginx:1", Networks: []string{"front", "back"}, Ports: []PublishedPort{{HostPort: 80, ContainerPort: 80}}}
	change, err := c.CreateContainer(ctx, spec, ChangeOptions{})
	if err != nil || change.ID == "" || !change.Recreated {
		t.Fatalf("create: %+v, %v", change, err)
	}
	if want := []string{"create web", "connect back", "start web"}; !slices.Equal(d.steps, want) {
		t.Errorf("steps = %q, want %q", d.steps, want)
	}
	if _, err := c.CreateContainer(ctx, spec, ChangeOptions{}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the same name twice: %v", err)
	}
	if _, err := c.CreateContainer(ctx, ContainerSpec{Name: "x", Image: "missing"}, ChangeOptions{}); !errors.Is(err, ErrImageMissing) {
		t.Errorf("an image that is not in the engine: %v", err)
	}

	// One that cannot start does not stay in the way of the next attempt.
	d.fail["start"] = failure{http.StatusInternalServerError, "driver failed: Bind for 0.0.0.0:80 failed: port is already allocated"}
	if _, err := c.CreateContainer(ctx, ContainerSpec{Name: "second", Image: "nginx:1"}, ChangeOptions{}); !errors.Is(err, ErrPortTaken) {
		t.Errorf("a port in use: %v", err)
	}
	for _, text := range []string{
		"rootlessport cannot expose privileged port 80, you can add 'net.ipv4.ip_unprivileged_port_start=80' to /etc/sysctl.conf (currently 1024), or choose a larger port number (>= 1024): listen tcp 0.0.0.0:80: bind: permission denied",
		"pasta failed with exit code 1:\nFailed to bind port 80 (Permission denied) for option '-t 80-80:80-80'",
	} {
		d.fail["start"] = failure{http.StatusInternalServerError, text}
		if _, err := c.CreateContainer(ctx, ContainerSpec{Name: "second", Image: "nginx:1"}, ChangeOptions{}); !errors.Is(err, ErrPortNeedsRoot) || Message(err) != text {
			t.Errorf("a port of root: %v", err)
		}
	}
	if want := []string{"web running nginx:1"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers = %q, want %q", d.names(), want)
	}
}

// TestHostAccess goes through the ways in which a container can reach the
// server. A new option of Docker that does so has to be added here.
func TestHostAccess(t *testing.T) {
	d := newDaemon(t)
	own := d.add("panel", "nginx:1", func(c *container.InspectResponse) {
		c.Mounts = []container.MountPoint{
			{Type: mount.TypeVolume, Name: "panel-data", Destination: "/data"},
			{Type: mount.TypeBind, Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock"},
		}
	})
	// Containers whose namespaces others use. The last ones go through more
	// than one container.
	apart := d.add("apart", "nginx:1", nil)
	beside := d.add("beside-apart", "nginx:1", func(c *container.InspectResponse) {
		c.HostConfig.NetworkMode = container.NetworkMode("container:" + apart)
	})
	d.add("exporter", "nginx:1", func(c *container.InspectResponse) {
		c.HostConfig.NetworkMode, c.HostConfig.PidMode, c.HostConfig.IpcMode = "host", "host", "host"
		c.HostConfig.UTSMode = "host"
	})
	d.add("beside", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.NetworkMode = "container:exporter" })
	d.add("beside-panel", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.NetworkMode = "container:panel" })
	d.add("round", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.NetworkMode = "container:round" })
	// Containers whose processes and memory others use. One with a path of the
	// server has them of its own, and another one is with one that has nothing.
	shares := func(with, bind string) func(c *container.InspectResponse) {
		return func(c *container.InspectResponse) {
			c.HostConfig.PidMode, c.HostConfig.IpcMode = container.PidMode(with), container.IpcMode(with)
			if bind != "" {
				c.HostConfig.Binds = []string{bind}
			}
		}
	}
	backup := d.add("backup", "nginx:1", shares("", "/srv:/srv:ro"))
	besideBackup := d.add("beside-backup", "nginx:1", shares("container:"+backup, ""))
	watched := d.add("watched", "nginx:1", nil)
	d.add("watcher", "nginx:1", shares("container:watched", "/var/run/docker.sock:/s"))
	reader := d.add("reader", "nginx:1", shares("", "manager-data:/data"))
	pair := d.add("pair", "nginx:1", nil)
	d.add("other-of-the-pair", "nginx:1", shares("container:"+pair, ""))
	// Containers whose volumes others use.
	uses := func(volume string, privileged bool) func(c *container.InspectResponse) {
		return func(c *container.InspectResponse) {
			c.HostConfig.Privileged = privileged
			c.HostConfig.Binds = []string{volume + ":/data"}
			c.Mounts = []container.MountPoint{{Type: mount.TypeVolume, Name: volume, Destination: "/data"}}
		}
	}
	d.add("manager", "nginx:1", uses("manager-data", true))
	d.add("shop", "nginx:1", uses("shop-data", false))
	d.add("helper", "nginx:1", func(c *container.InspectResponse) {
		uses("helper-conf", false)(c)
		c.HostConfig.PidMode = container.PidMode("container:" + backup)
	})
	d.volumes["plain"] = map[string]any{"Name": "plain", "Driver": "local"}
	d.volumes["limited"] = map[string]any{"Name": "limited", "Driver": "local", "Options": map[string]string{"o": "size=10G"}}
	d.volumes["panel-data"] = map[string]any{"Name": "panel-data", "Driver": "local"}
	d.volumes["remote"] = map[string]any{"Name": "remote", "Driver": "local", "Options": map[string]string{"type": "nfs", "o": "addr=10.0.0.9,rw", "device": ":/export"}}
	d.volumes["root"] = map[string]any{"Name": "root", "Driver": "local", "Options": map[string]string{"type": "none", "o": "bind", "device": "/"}}
	d.volumes["disk"] = map[string]any{"Name": "disk", "Driver": "local", "Options": map[string]string{"type": "ext4", "device": "/dev/sda1"}}
	c := d.client(own)

	cases := []struct {
		name string
		host container.HostConfig
		want string
	}{
		{"nothing", container.HostConfig{NetworkMode: "bridge"}, ""},
		{"what a normal container has", container.HostConfig{
			NetworkMode: "front", IpcMode: "private", CgroupnsMode: "private", Binds: []string{"plain:/data:ro", "new:/new"},
			Mounts:      []mount.Mount{{Type: mount.TypeVolume, Source: "limited", Target: "/l"}, {Type: mount.TypeVolume, Target: "/anonymous"}, {Type: mount.TypeTmpfs, Target: "/t"}},
			SecurityOpt: []string{"no-new-privileges:true"}, CapDrop: []string{"ALL"}, MaskedPaths: []string{"/proc/kcore"}, ReadonlyPaths: []string{"/proc/sys"},
		}, ""},
		{"a volume of another server", container.HostConfig{Binds: []string{"remote:/data"}}, ""},
		{"privileged", container.HostConfig{Privileged: true}, HostPrivileged},
		{"a path", container.HostConfig{Binds: []string{"/etc:/etc:ro"}}, HostPaths},
		{"the socket of Docker", container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeBind, Source: "/var/run/docker.sock", Target: "/s"}}}, HostPaths},
		{"the mounts of another container", container.HostConfig{VolumesFrom: []string{"other"}}, HostPaths},
		{"a volume that is a path", container.HostConfig{Binds: []string{"root:/host"}}, HostVolume},
		{"a volume that is a disk", container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: "disk", Target: "/d"}}}, HostVolume},
		{"a volume that the mount makes a path", container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: "new", Target: "/d", VolumeOptions: &mount.VolumeOptions{
			DriverConfig: &mount.Driver{Name: "local", Options: map[string]string{"type": "none", "o": "bind", "device": "/etc"}},
		}}}}, HostVolume},
		{"the network of the server", container.HostConfig{NetworkMode: "host"}, HostNetwork},
		{"the processes of the server", container.HostConfig{PidMode: "host"}, HostPID},
		{"the memory of the server", container.HostConfig{IpcMode: "host"}, HostIPC},
		{"the name of the server", container.HostConfig{UTSMode: "host"}, HostUTS},
		{"the users of the server", container.HostConfig{UsernsMode: "host"}, HostUsers},
		{"the groups of the server", container.HostConfig{CgroupnsMode: "host"}, HostCgroups},
		{"the processes of a process of the server", container.HostConfig{PidMode: "ns:/proc/1/ns/pid"}, HostUnknown},
		{"the memory of a process of the server", container.HostConfig{IpcMode: "ns:/proc/1/ns/ipc"}, HostUnknown},
		{"the name of a process of the server", container.HostConfig{UTSMode: "ns:/proc/1/ns/uts"}, HostUnknown},
		{"the users of a process of the server", container.HostConfig{UsernsMode: "ns:/proc/1/ns/user"}, HostUnknown},
		{"the network of a process of the server", container.HostConfig{NetworkMode: "ns:/proc/1/ns/net"}, HostUnknown},
		{"a network with options", container.HostConfig{NetworkMode: "slirp4netns:allow_host_loopback=true"}, HostUnknown},
		{"the network of the proxy with options", container.HostConfig{NetworkMode: "opendeploy-proxy:alias=x"}, HostUnknown},
		{"the processes of nothing", container.HostConfig{PidMode: "container:"}, HostUnknown},
		{"everything of its own", container.HostConfig{NetworkMode: "shop", PidMode: "private", IpcMode: "shareable", UTSMode: "private", UsernsMode: "private", CgroupnsMode: "private"}, ""},
		{"the name of another container", container.HostConfig{UTSMode: container.UTSMode("container:" + apart)}, ""},
		{"the name of a container that has the one of the server", container.HostConfig{UTSMode: "container:exporter"}, HostUTS},
		{"a device", container.HostConfig{Resources: container.Resources{Devices: []container.DeviceMapping{{PathOnHost: "/dev/sda"}}}}, HostDevices},
		{"a rule for devices", container.HostConfig{Resources: container.Resources{DeviceCgroupRules: []string{"b 8:* rmw"}}}, HostDevices},
		{"a capability", container.HostConfig{CapAdd: []string{"SYS_ADMIN"}}, HostCapabilities},
		{"no seccomp", container.HostConfig{SecurityOpt: []string{"seccomp=unconfined"}}, HostProfiles},
		{"no labels", container.HostConfig{SecurityOpt: []string{"label=disable"}}, HostProfiles},
		{"no labels, because Docker takes them away from this one", container.HostConfig{PidMode: "host", SecurityOpt: []string{"label=disable"}}, HostPID},
		{"paths that are not hidden", container.HostConfig{MaskedPaths: []string{}}, HostProfiles},
		{"new privileges allowed", container.HostConfig{SecurityOpt: []string{"no-new-privileges:false"}}, HostProfiles},
		{"the data of the panel", container.HostConfig{Binds: []string{"panel-data:/stolen"}}, HostPanel},
		{"the network of the panel", container.HostConfig{NetworkMode: "container:panel"}, HostPanel},
		{"the processes of the panel", container.HostConfig{PidMode: container.PidMode("container:" + own[:20])}, HostPanel},
		{"the memory of the panel", container.HostConfig{IpcMode: container.IpcMode("container:" + own)}, HostPanel},
		{"the network of another container", container.HostConfig{NetworkMode: container.NetworkMode("container:" + apart)}, ""},
		{"the network of another container, through a third one", container.HostConfig{NetworkMode: container.NetworkMode("container:" + beside)}, ""},
		{"the network of a container with only its name", container.HostConfig{NetworkMode: "container:apart"}, HostUnknown},
		{"the network of a container that does not exist", container.HostConfig{NetworkMode: "container:nobody"}, HostUnknown},
		{"the network of a container that uses the one of the server", container.HostConfig{NetworkMode: "container:exporter"}, HostNetwork},
		{"the processes of a container that sees the ones of the server", container.HostConfig{PidMode: "container:exporter"}, HostPID},
		{"the memory of a container that shares the one of the server", container.HostConfig{IpcMode: "container:exporter"}, HostIPC},
		{"the network of the server, through two containers", container.HostConfig{NetworkMode: "container:beside"}, HostNetwork},
		{"the network of the panel, through another container", container.HostConfig{NetworkMode: "container:beside-panel"}, HostPanel},
		{"a network that goes around", container.HostConfig{NetworkMode: "container:round"}, HostNetwork},
		{"the processes of a container with a path of the server", container.HostConfig{PidMode: container.PidMode("container:" + backup)}, HostProcesses},
		{"the memory of a container with a path of the server", container.HostConfig{IpcMode: container.IpcMode("container:" + backup)}, HostProcesses},
		{"the processes of that one, through another container", container.HostConfig{PidMode: container.PidMode("container:" + besideBackup)}, HostProcesses},
		{"the processes of a container that one with the socket of Docker joined", container.HostConfig{PidMode: container.PidMode("container:" + watched)}, HostProcesses},
		{"the processes of a container with the volume of one with access", container.HostConfig{PidMode: container.PidMode("container:" + reader)}, HostProcesses},
		{"the processes and the memory of a container without access", container.HostConfig{PidMode: container.PidMode("container:" + pair), IpcMode: container.IpcMode("container:" + pair)}, ""},
		{"the network of a container with a path of the server", container.HostConfig{NetworkMode: container.NetworkMode("container:" + backup)}, HostProcesses},
		{"the network of a container without access", container.HostConfig{NetworkMode: container.NetworkMode("container:" + pair)}, ""},
		{"the volume of a container with access to the server", container.HostConfig{Binds: []string{"plain:/a", "manager-data:/b:ro"}}, HostShared},
		{"the volume of a container with the processes of one with access", container.HostConfig{Binds: []string{"helper-conf:/conf"}}, HostShared},
		{"the volume of a container without it", container.HostConfig{Binds: []string{"shop-data:/data"}}, ""},
		{"a container with access of its own, and a volume", container.HostConfig{Privileged: true, Binds: []string{"manager-data:/data"}}, HostPrivileged},
		{"two at once", container.HostConfig{Privileged: true, PidMode: "host"}, HostPID + " " + HostPrivileged},
	}
	for _, tc := range cases {
		got, err := c.hostAccess(context.Background(), "", &tc.host)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}

	// A container that exists, by who joined it later.
	for name, want := range map[string]string{"watched": HostProcesses, "beside-backup": HostProcesses, "helper": HostProcesses, "shop": "", "pair": "", "other-of-the-pair": "", "apart": ""} {
		if found, err := c.Container(context.Background(), name); err != nil || strings.Join(found.HostAccess, " ") != want {
			t.Errorf("%s: %q, %v, want %q", name, found.HostAccess, err, want)
		}
	}
	var access *HostAccessError
	if _, err := c.OpenTerminal(context.Background(), "watched", TerminalOptions{}); !errors.As(err, &access) {
		t.Errorf("a terminal next to the processes of a container with access: %v", err)
	}
}

func TestOnlyWhoCanGivesAccessToTheServer(t *testing.T) {
	quick(t)
	ctx := context.Background()
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	d.add("agent", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.Binds = []string{"/:/host:ro"} })
	c := d.client("")
	refused := func(what string, err error, reason string) {
		t.Helper()
		var access *HostAccessError
		if !errors.As(err, &access) || !slices.Contains(access.Reasons, reason) {
			t.Errorf("%s: %v, want a refusal because of %s", what, err, reason)
		}
	}

	_, err := c.CreateContainer(ctx, ContainerSpec{Name: "x", Image: "nginx:1", Privileged: true}, ChangeOptions{})
	refused("create a privileged container", err, HostPrivileged)

	spec := specOf(t, c, "web")
	spec.Mounts = []MountSpec{{Type: "bind", Source: "/etc", Target: "/etc"}}
	_, err = c.ReplaceContainer(ctx, "web", spec, ChangeOptions{})
	refused("give a path to a container", err, HostPaths)

	// Changing one that has the access is refused too, also when the change
	// takes it away, and so is a terminal in it.
	agent := specOf(t, c, "agent")
	agent.Mounts = nil
	_, err = c.ReplaceContainer(ctx, "agent", agent, ChangeOptions{})
	refused("change a container with a path", err, HostPaths)
	_, err = c.OpenTerminal(ctx, "agent", TerminalOptions{})
	refused("open a terminal in a container with a path", err, HostPaths)
	if len(d.steps) != 0 {
		t.Errorf("a refused change reached Docker: %q", d.steps)
	}

	if _, err := c.ReplaceContainer(ctx, "agent", agent, everything); err != nil {
		t.Errorf("an administrator cannot change it: %v", err)
	}
	if found, err := c.Container(ctx, "agent"); err != nil || len(found.HostAccess) != 0 {
		t.Errorf("the container still has access: %v, %v", found.HostAccess, err)
	}
}

// Whoever chooses the image of a container with access to the server chooses
// what runs with that access.
func TestTheNamesOfTheImagesWithAccessToTheServer(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	d.add("agent", "team/agent", func(c *container.InspectResponse) { c.HostConfig.Privileged = true })
	d.add("moved", "ghcr.io/team/moved:2", func(c *container.InspectResponse) { c.HostConfig.PidMode = "host" })
	// Another image has its name now, so the list shows an identifier.
	d.shown["moved"] = "sha256:0123"
	own := d.add("panel", "opendeploy:local", func(c *container.InspectResponse) {
		c.HostConfig.Binds = []string{"/var/run/docker.sock:/var/run/docker.sock"}
	})
	c := d.client(own)

	for _, name := range []string{
		"opendeploy:local", "docker.io/library/opendeploy:local", "index.docker.io/opendeploy:local",
		"team/agent", "team/agent:latest", "docker.io/team/agent:latest", "ghcr.io/team/moved:2",
	} {
		if err := c.TagImage(ctx, "evil", name, ChangeOptions{}); !errors.Is(err, ErrNameReserved) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(d.steps) != 0 {
		t.Errorf("a refused name reached Docker: %q", d.steps)
	}
	for _, name := range []string{"nginx:1", "opendeploy:other", "team/agent:2", "ghcr.io/team/moved", "localhost:5000/opendeploy:local"} {
		if err := c.TagImage(ctx, "good", name, ChangeOptions{}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := c.TagImage(ctx, "new", "opendeploy:local", everything); err != nil {
		t.Errorf("an administrator cannot: %v", err)
	}
}

func TestCanonicalName(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":                            "docker.io/library/nginx:latest",
		"nginx:alpine":                     "docker.io/library/nginx:alpine",
		"team/web":                         "docker.io/team/web:latest",
		"docker.io/nginx":                  "docker.io/library/nginx:latest",
		"index.docker.io/library/nginx:1":  "docker.io/library/nginx:1",
		"ghcr.io/team/web:1@sha256:0123":   "ghcr.io/team/web:1",
		"GHCR.io/team/web":                 "ghcr.io/team/web:latest",
		"localhost/web":                    "localhost/web:latest",
		"registry.example.com:5000/a/b/c":  "registry.example.com:5000/a/b/c:latest",
		"registry.example.com:5000/web:v2": "registry.example.com:5000/web:v2",
	} {
		if got := canonicalName(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestTheNetworksOfAContainerWithAccessToTheServer(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	d.add("agent", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.Privileged = true })
	c := d.client("")

	var access *HostAccessError
	if err := c.ConnectNetwork(ctx, "back", NetworkConnection{Container: "agent"}, ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("connect: %v", err)
	}
	if err := c.DisconnectNetwork(ctx, "bridge", "agent", ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("disconnect: %v", err)
	}
	if len(d.steps) != 0 {
		t.Errorf("a refused change reached Docker: %q", d.steps)
	}
	for name, options := range map[string]ChangeOptions{"web": {}, "agent": everything} {
		if err := c.ConnectNetwork(ctx, "back", NetworkConnection{Container: name}, options); err != nil {
			t.Errorf("connect %s: %v", name, err)
		}
		if err := c.DisconnectNetwork(ctx, "back", name, options); err != nil {
			t.Errorf("disconnect %s: %v", name, err)
		}
	}
}

func TestThePanelDoesNotChangeItself(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	id := d.add("panel", "nginx:1", nil)
	c := d.client(id)
	for _, name := range []string{"panel", id, id[:12]} {
		for _, action := range []Action{ActionStart, ActionStop, ActionRestart, ActionPause, ActionUnpause, ActionKill} {
			if err := c.ControlContainer(ctx, name, action, everything); !errors.Is(err, ErrSelf) {
				t.Errorf("%s %s: %v", action, name, err)
			}
		}
		if err := c.RemoveContainer(ctx, name, RemoveOptions{Force: true}); !errors.Is(err, ErrSelf) {
			t.Errorf("remove %s: %v", name, err)
		}
		if _, err := c.ReplaceContainer(ctx, name, ContainerSpec{Name: "x", Image: "nginx:2"}, everything); !errors.Is(err, ErrSelf) {
			t.Errorf("replace %s: %v", name, err)
		}
		if _, err := c.OpenTerminal(ctx, name, TerminalOptions{AllowHostAccess: true}); !errors.Is(err, ErrSelf) {
			t.Errorf("terminal %s: %v", name, err)
		}
	}
	if len(d.steps) != 0 {
		t.Errorf("a refused change reached Docker: %q", d.steps)
	}
	if found, err := c.Container(ctx, "panel"); err != nil || !found.Self {
		t.Errorf("the panel does not recognize itself: %+v, %v", found, err)
	}
}

func TestControlAndRemove(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	c := d.client("")
	for _, step := range []struct {
		action Action
		want   string
	}{
		{ActionPause, "web paused nginx:1"}, {ActionUnpause, "web running nginx:1"}, {ActionStop, "web exited nginx:1"},
		{ActionStart, "web running nginx:1"}, {ActionKill, "web exited nginx:1"}, {ActionRestart, "web running nginx:1"},
	} {
		if err := c.ControlContainer(ctx, "web", step.action, ChangeOptions{}); err != nil || !slices.Equal(d.names(), []string{step.want}) {
			t.Errorf("%s: %v, containers %q", step.action, err, d.names())
		}
	}
	if err := c.ControlContainer(ctx, "web", "explode", ChangeOptions{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown action: %v", err)
	}
	if err := c.RemoveContainer(ctx, "web", RemoveOptions{}); !errors.Is(err, ErrConflict) {
		t.Errorf("delete a container that runs: %v", err)
	}
	if err := c.RemoveContainer(ctx, "web", RemoveOptions{Force: true}); err != nil || len(d.names()) != 0 {
		t.Errorf("force: %v, containers %q", err, d.names())
	}
	if err := c.RemoveContainer(ctx, "web", RemoveOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete it again: %v", err)
	}
}

func TestSummaryOfAContainer(t *testing.T) {
	c := &Client{self: oldID}
	got := c.summaryOf(container.Summary{
		ID: oldID, Names: []string{"/other/db", "/db"}, Image: "postgres:18", State: container.StateRunning, Status: "Up 3 hours (healthy)",
		Created: 1798340000, Labels: map[string]string{composeProject: "shop", composeService: "db"},
		Health: &container.HealthSummary{Status: container.Healthy},
		NetworkSettings: &container.NetworkSettingsSummary{Networks: map[string]*network.EndpointSettings{
			"shop_default": {}, "back": {},
		}},
	})
	if got.Name != "db" || got.Health != "healthy" || got.Project != "shop" || got.Service != "db" || !got.Self || !slices.Equal(got.Networks, []string{"back", "shop_default"}) {
		t.Errorf("unexpected summary: %+v", got)
	}
}
