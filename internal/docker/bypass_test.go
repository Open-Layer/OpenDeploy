package docker

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

// The local driver gives the options to mount. The kernel does not look at
// the type of the file system when one of them is "bind".
func TestAVolumeThatIsNotKnownToBeSafe(t *testing.T) {
	for _, tc := range []struct {
		name    string
		driver  string
		options map[string]string
		want    bool
	}{
		{"none", "", nil, false},
		{"a limit of size", "local", map[string]string{"size": "10G"}, false},
		{"memory", "local", map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "size=100m,uid=1000,noexec"}, false},
		{"a folder of another server", "local", map[string]string{"type": "nfs", "device": ":/export", "o": "addr=10.0.0.9,rw,nfsvers=4,soft,nolock"}, false},
		{"a folder of another server, with its name", "", map[string]string{"type": "nfs4", "device": "nas.example.com:/export"}, false},
		{"a folder of Windows", "local", map[string]string{"type": "cifs", "device": "//nas/share", "o": "username=ana,password=x,vers=3.0,file_mode=0777"}, false},

		{"a path", "local", map[string]string{"type": "none", "device": "/", "o": "bind"}, true},
		{"a disk", "local", map[string]string{"type": "ext4", "device": "/dev/sda1"}, true},
		{"a path that says that it is memory", "local", map[string]string{"type": "tmpfs", "device": "/", "o": "bind"}, true},
		{"a path that says that it is memory, with more options", "local", map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "size=1m,rbind"}, true},
		{"a path that says that it is of another server", "local", map[string]string{"type": "nfs", "device": ":/export", "o": "addr=10.0.0.9,bind"}, true},
		{"a path in the place of a server", "local", map[string]string{"type": "nfs", "device": "/etc"}, true},
		{"a path in the place of a folder of Windows", "local", map[string]string{"type": "cifs", "device": "/etc"}, true},
		{"a path in the place of the memory", "local", map[string]string{"type": "tmpfs", "device": "/etc"}, true},
		{"something mounted again", "local", map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "remount"}, true},
		{"an option that nobody knows", "local", map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "new"}, true},
		{"a space next to an option", "local", map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "rw, bind"}, true},
		{"a type that nobody knows", "local", map[string]string{"type": "TMPFS", "device": "tmpfs"}, true},
		{"a device without a type", "local", map[string]string{"device": "tmpfs"}, true},
		{"only an option", "local", map[string]string{"o": "bind"}, true},
		{"a setting that nobody knows", "local", map[string]string{"new": "x"}, true},
		{"another driver", "local-persist", map[string]string{"mountpoint": "/"}, true},
		{"another driver without options", "cluster", nil, false},
	} {
		if got := onHost(tc.driver, tc.options); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Docker keeps the name of a container that another one shares something
// with, and looks for it at each start.
func TestTheNameOfAContainerCanChangeHands(t *testing.T) {
	quick(t)
	ctx := context.Background()
	d := newDaemon(t)
	apart := d.add("apart", "nginx:1", nil)
	exporter := d.add("exporter", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.NetworkMode = "host" })
	d.add("job", "nginx:1", nil)
	c := d.client("")
	refused := func(what string, err error, reason string) {
		t.Helper()
		var access *HostAccessError
		if !errors.As(err, &access) || !slices.Contains(access.Reasons, reason) {
			t.Errorf("%s: %v, want a refusal because of %s", what, err, reason)
		}
	}

	spec := specOf(t, c, "job")
	for name, reason := range map[string]string{"exporter": HostNetwork, "later": HostUnknown, exporter: HostNetwork, strings.Repeat("0", 64): HostUnknown} {
		spec.Networks = []string{"container:" + name}
		_, err := c.ReplaceContainer(ctx, "job", spec, ChangeOptions{})
		refused("share the network of "+name, err, reason)
		_, err = c.CreateContainer(ctx, ContainerSpec{Name: "new", Image: "nginx:1", Networks: spec.Networks}, ChangeOptions{})
		refused("a new container with the network of "+name, err, reason)
	}
	if len(d.steps) != 0 {
		t.Fatalf("a refused change reached Docker: %q", d.steps)
	}

	// What Docker receives is the identifier, which nobody else can have.
	for _, name := range []string{"apart", apart[:12], apart} {
		spec.Networks = []string{"container:" + name}
		if _, err := c.ReplaceContainer(ctx, "job", spec, ChangeOptions{}); err != nil {
			t.Fatalf("share the network of %s: %v", name, err)
		}
		if got := string(d.find("job").HostConfig.NetworkMode); got != "container:"+apart {
			t.Errorf("Docker received %s", got)
		}
	}

	// A container that another tool created with a name, or whose other one
	// is gone. Nobody knows which one it was when this one started.
	d.add("named", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.PidMode = "container:apart" })
	d.add("alone", "nginx:1", func(c *container.InspectResponse) {
		c.HostConfig.IpcMode = container.IpcMode("container:" + strings.Repeat("1", 64))
	})
	for _, name := range []string{"named", "alone"} {
		_, err := c.OpenTerminal(ctx, name, TerminalOptions{})
		refused("a terminal in "+name, err, HostUnknown)
	}
}

// A deployment gives the volumes of the containers of a stack to the new ones,
// which can have access to the server. It tells them by their labels, so
// nobody else can put something of their own in a stack.
func TestNobodyJoinsAStackByHand(t *testing.T) {
	quick(t)
	ctx := context.Background()
	d := newDaemon(t)
	d.image("shop-web", map[string]any{"Cmd": []string{"web"}, "Labels": map[string]string{composeProject: "shop", composeService: "web", "team": "core"}})
	d.add("web", "nginx:1", nil)
	d.add("shop-db-1", "nginx:1", func(c *container.InspectResponse) {
		c.Config.Labels = map[string]string{composeProject: "shop", composeService: "db"}
	})
	c := d.client("")
	forged := map[string]string{composeProject: "shop", composeService: "web"}
	refused := func(what string, err error) {
		t.Helper()
		var access *HostAccessError
		if !errors.As(err, &access) || !slices.Contains(access.Reasons, HostStack) {
			t.Errorf("%s: %v", what, err)
		}
	}

	_, err := c.CreateContainer(ctx, ContainerSpec{Name: "x", Image: "nginx:1", Labels: forged}, ChangeOptions{})
	refused("a container", err)
	refused("a volume", c.CreateVolume(ctx, VolumeSpec{Name: "shop_data", Labels: forged}, ChangeOptions{}))
	_, err = c.CreateNetwork(ctx, NetworkSpec{Name: "shop_default", Labels: forged}, ChangeOptions{})
	refused("a network", err)
	spec := specOf(t, c, "web")
	spec.Labels = forged
	_, err = c.ReplaceContainer(ctx, "web", spec, ChangeOptions{})
	refused("a container that exists", err)
	spec = specOf(t, c, "shop-db-1")
	spec.Labels[composeService] = "web"
	_, err = c.ReplaceContainer(ctx, "shop-db-1", spec, ChangeOptions{})
	refused("another service", err)
	if len(d.steps) != 0 {
		t.Fatalf("a refused change reached Docker: %q", d.steps)
	}

	// One that is of a stack stays there when somebody changes it.
	spec = specOf(t, c, "shop-db-1")
	spec.Env = []EnvVar{{"A", "1"}}
	if _, err := c.ReplaceContainer(ctx, "shop-db-1", spec, ChangeOptions{}); err != nil {
		t.Errorf("change a container of a stack: %v", err)
	}
	if got := d.find("shop-db-1").Config.Labels; got[composeProject] != "shop" || got[composeService] != "db" {
		t.Errorf("it is not of its stack anymore: %v", got)
	}

	// The labels of an image do not put its containers in a stack either.
	if _, err := c.CreateContainer(ctx, ContainerSpec{Name: "by-hand", Image: "shop-web"}, everything); err != nil {
		t.Fatal(err)
	}
	spec = specOf(t, c, "web")
	spec.Image = "shop-web"
	if _, err := c.ReplaceContainer(ctx, "web", spec, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"by-hand", "web"} {
		if found, err := c.Container(ctx, name); err != nil || found.Project != "" || found.Service != "" {
			t.Errorf("%s is of the stack %q: %v", name, found.Project, err)
		}
		if got := d.find(name).Config.Labels; got[composeProject] != "" || got["team"] != "core" {
			t.Errorf("%s has the labels %v", name, got)
		}
		// Nor does the next change.
		spec := specOf(t, c, name)
		spec.Env = []EnvVar{{"A", "2"}}
		if _, err := c.ReplaceContainer(ctx, name, spec, ChangeOptions{}); err != nil {
			t.Errorf("change %s: %v", name, err)
		}
		if got := d.find(name).Config.Labels; got[composeProject] != "" {
			t.Errorf("after a change, %s has the labels %v", name, got)
		}
	}
	if own, _, err := c.stackContainers(ctx, "shop"); err != nil || len(own) != 1 {
		t.Errorf("the stack has %d containers: %v", len(own), err)
	}

	// An administrator can.
	if _, err := c.CreateContainer(ctx, ContainerSpec{Name: "x", Image: "nginx:1", Labels: forged}, everything); err != nil {
		t.Errorf("an administrator: %v", err)
	}
}

// Whoever chooses a range of addresses receives what the server sends to it.
func TestTheAddressesOfANetwork(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	c := d.client("")
	for _, spec := range []NetworkSpec{
		{Name: "dns", Subnets: []Subnet{{Range: "8.8.8.0/24"}}},
		{Name: "private", Subnets: []Subnet{{Range: "10.20.0.0/16"}}},
		{Name: "card", Driver: "macvlan"},
		{Name: "other", Driver: "a-plugin"},
	} {
		var access *HostAccessError
		if _, err := c.CreateNetwork(ctx, spec, ChangeOptions{}); !errors.As(err, &access) {
			t.Errorf("%s: %v", spec.Name, err)
		}
		if _, err := c.CreateNetwork(ctx, spec, everything); err != nil {
			t.Errorf("an administrator cannot create %s: %v", spec.Name, err)
		}
	}
	if _, err := c.CreateNetwork(ctx, NetworkSpec{Name: "plain", Internal: true, IPv6: true}, ChangeOptions{}); err != nil {
		t.Errorf("a normal network: %v", err)
	}
	if want := []string{"create network dns", "create network private", "create network card", "create network other", "create network plain"}; !slices.Equal(d.steps, want) {
		t.Errorf("steps = %q, want %q", d.steps, want)
	}
}

// The SDK puts the names in the path of its requests, and resolves "..", so a
// name could be another operation of Docker.
func TestANameIsNotAPath(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	id := d.add("panel", "nginx:1", nil)
	d.volumes["data"] = map[string]any{"Name": "data", "Driver": "local"}
	c := d.client(id)
	d.unexpected = func(r *http.Request) { t.Errorf("Docker received %s %s", r.Method, r.URL) }

	for _, name := range []string{
		"../containers/panel", "../containers/" + id, "..", ".", "", "x/../../containers/panel", "/../containers/panel", "../plugins/x",
		"nginx/..//../containers/panel", "nginx:1/", "a//b", "./nginx:1", "nginx:1\nx", "\x00",
	} {
		for what, do := range map[string]func() error{
			"describe a container": func() error { _, err := c.Container(ctx, name); return err },
			"inspect a container":  func() error { _, err := c.InspectContainer(ctx, name); return err },
			"stop a container":     func() error { return c.ControlContainer(ctx, name, ActionStop, ChangeOptions{}) },
			"delete a container":   func() error { return c.RemoveContainer(ctx, name, RemoveOptions{Force: true}) },
			"change a container": func() error {
				_, err := c.ReplaceContainer(ctx, name, ContainerSpec{Name: "x", Image: "nginx:1"}, everything)
				return err
			},
			"open a terminal": func() error { _, err := c.OpenTerminal(ctx, name, TerminalOptions{}); return err },
			"read a log": func() error {
				return c.ContainerLogs(ctx, name, LogOptions{}, func([]LogLine) error { return nil })
			},
			"read the statistics": func() error { return c.ContainerStats(ctx, name, func(ContainerStats) error { return nil }) },
			"create from an image": func() error {
				_, err := c.CreateContainer(ctx, ContainerSpec{Name: "x", Image: name}, everything)
				return err
			},
			"describe an image": func() error { _, err := c.Image(ctx, name); return err },
			"tag an image":      func() error { return c.TagImage(ctx, name, "good:1", everything) },
			"delete an image":   func() error { _, err := c.RemoveImage(ctx, name, true); return err },
			"describe a volume": func() error { _, err := c.Volume(ctx, name); return err },
			"delete a volume":   func() error { return c.RemoveVolume(ctx, name, everything) },
			"describe a network": func() error {
				_, err := c.Network(ctx, name)
				return err
			},
			"delete a network": func() error { return c.RemoveNetwork(ctx, name) },
			"connect": func() error {
				return c.ConnectNetwork(ctx, name, NetworkConnection{Container: id}, everything)
			},
			"connect a container":    func() error { return c.ConnectNetwork(ctx, "back", NetworkConnection{Container: name}, everything) },
			"disconnect a container": func() error { return c.DisconnectNetwork(ctx, "back", name, everything) },
		} {
			err := do()
			if what == "connect" && errors.Is(err, ErrSelf) {
				continue
			}
			if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrImageMissing) {
				t.Errorf("%s with the name %q: %v", what, name, err)
			}
		}
	}
	if len(d.steps) != 0 {
		t.Errorf("a name was another operation: %q", d.steps)
	}
	if found := d.find("panel"); found == nil {
		t.Error("the panel is gone")
	}

	// The names that people use still work.
	for _, name := range []string{"nginx:1", "sha256:nginx:1"} {
		if _, err := c.imageDefaults(ctx, name); err != nil {
			t.Errorf("the image %s: %v", name, err)
		}
	}
	d.image("ghcr.io/team/web:1", map[string]any{})
	if _, err := c.imageDefaults(ctx, "ghcr.io/team/web:1"); err != nil {
		t.Errorf("an image with a path: %v", err)
	}
}

// A download gives a name to an image, as a tag does.
func TestADownloadDoesNotTakeAReservedName(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	d.add("agent", "registry.local/agent", func(c *container.InspectResponse) { c.HostConfig.Privileged = true })
	c := d.client("")
	ignore := func(PullProgress) error { return nil }
	for _, name := range []string{"registry.local/agent", "registry.local/agent:latest", "REGISTRY.local/agent"} {
		if err := c.PullImage(ctx, name, nil, ChangeOptions{}, ignore); !errors.Is(err, ErrNameReserved) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(d.steps) != 0 {
		t.Errorf("a refused download reached Docker: %q", d.steps)
	}
	if err := c.PullImage(ctx, "registry.local/agent:2", nil, ChangeOptions{}, ignore); err != nil {
		t.Errorf("another tag: %v", err)
	}
	if err := c.PullImage(ctx, "registry.local/agent", nil, everything, ignore); err != nil {
		t.Errorf("an administrator cannot: %v", err)
	}
}

// Between the download of an image and its container, no container protects
// the name yet.
func TestTheImagesOfADeploymentAreReserved(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	d.image("registry.local/other:1", map[string]any{})
	c := d.client("")
	tag := func(options ChangeOptions) error {
		return c.TagImage(ctx, "registry.local/other:1", "REGISTRY.local/agent", options)
	}
	first := c.ReserveImages([]string{"registry.local/agent:latest", "nginx"})
	second := c.ReserveImages([]string{"registry.local/agent"})
	if err := tag(ChangeOptions{}); !errors.Is(err, ErrNameReserved) {
		t.Errorf("while two deployments use it: %v", err)
	}
	if err := tag(everything); err != nil {
		t.Errorf("an administrator cannot: %v", err)
	}
	first()
	first()
	if err := tag(ChangeOptions{}); !errors.Is(err, ErrNameReserved) {
		t.Errorf("while one deployment uses it: %v", err)
	}
	second()
	if err := tag(ChangeOptions{}); err != nil {
		t.Errorf("when nobody uses it: %v", err)
	}
	if len(c.reserved) != 0 {
		t.Errorf("it still reserves %v", c.reserved)
	}
}

// A container with access to the server protects its volumes and the name of
// its image while it exists. Whoever could delete it could change them, and
// wait for an administrator to create it again.
func TestOnlyWhoCanDeletesWhatHasAccessToTheServer(t *testing.T) {
	quick(t)
	ctx := context.Background()
	d := newDaemon(t)
	uses := func(volume string, change func(host *container.HostConfig)) func(c *container.InspectResponse) {
		return func(c *container.InspectResponse) {
			c.HostConfig.Binds = []string{volume + ":/data"}
			c.Mounts = []container.MountPoint{{Type: mount.TypeVolume, Name: volume, Destination: "/data"}}
			if change != nil {
				change(c.HostConfig)
			}
		}
	}
	agent := d.add("agent", "nginx:1", uses("agent-data", func(host *container.HostConfig) { host.Privileged = true }))
	d.add("beside", "nginx:1", uses("agent-data", nil))
	d.add("inside", "nginx:1", func(c *container.InspectResponse) {
		c.HostConfig.PidMode = container.PidMode("container:" + agent)
	})
	d.add("once", "nginx:1", uses("once-data", func(host *container.HostConfig) { host.NetworkMode, host.AutoRemove = "host", true }))
	d.add("web", "nginx:1", uses("web-data", nil))
	d.add("job", "nginx:1", uses("job-data", func(host *container.HostConfig) { host.AutoRemove = true }))
	c := d.client("")
	refused := func(what string, err error, reason string) {
		t.Helper()
		var access *HostAccessError
		if !errors.As(err, &access) || !slices.Contains(access.Reasons, reason) {
			t.Errorf("%s: %v, want a refusal because of %s", what, err, reason)
		}
	}

	for name, reason := range map[string]string{"agent": HostPrivileged, agent[:12]: HostPrivileged, "beside": HostShared, "inside": HostProcesses, "once": HostNetwork} {
		refused("delete "+name, c.RemoveContainer(ctx, name, RemoveOptions{Force: true, Volumes: true}), reason)
	}
	// Docker deletes this one when it stops.
	refused("stop it", c.ControlContainer(ctx, "once", ActionStop, ChangeOptions{}), HostNetwork)
	refused("kill it", c.ControlContainer(ctx, "once", ActionKill, ChangeOptions{}), HostNetwork)
	if len(d.steps) != 0 {
		t.Errorf("a refused change reached Docker: %q", d.steps)
	}

	// The rest is as before.
	for name, action := range map[string]Action{"agent": ActionStop, "once": ActionRestart, "job": ActionStop} {
		if err := c.ControlContainer(ctx, name, action, ChangeOptions{}); err != nil {
			t.Errorf("%s %s: %v", action, name, err)
		}
	}
	for _, name := range []string{"web", "job"} {
		if err := c.RemoveContainer(ctx, name, RemoveOptions{Force: true}); err != nil {
			t.Errorf("delete %s: %v", name, err)
		}
	}
	if err := c.ControlContainer(ctx, "once", ActionStop, everything); err != nil {
		t.Errorf("an administrator cannot stop it: %v", err)
	}
	for _, name := range []string{"inside", "beside", "once", "agent"} {
		if err := c.RemoveContainer(ctx, name, RemoveOptions{Force: true, AllowHostAccess: true}); err != nil {
			t.Errorf("an administrator cannot delete %s: %v", name, err)
		}
	}
	if len(d.names()) != 0 {
		t.Errorf("containers %q", d.names())
	}
}
