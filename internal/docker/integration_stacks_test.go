//go:build integration

package docker

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// testStack returns a stack with a database, a job, an application with two
// containers, and one that shares the network of the database. It deletes
// everything at the end.
func testStack(ctx context.Context, t *testing.T, c *Client) StackSpec {
	t.Helper()
	needImage(ctx, t, c)
	name := testName(t)
	removeStackAtTheEnd(t, c, name)

	shell := func(command string) ContainerSpec {
		return ContainerSpec{Image: shellImage, Command: []string{"sh", "-c", command}, Init: true, Labels: testLabels}
	}
	in := func(alias string) []StackConnection {
		return []StackConnection{{Network: name + "_default", Aliases: []string{alias}}}
	}
	return StackSpec{
		Name: name, Key: []byte("only for the tests"),
		Networks: []StackNetwork{{Key: "default", NetworkSpec: NetworkSpec{Name: name + "_default", Labels: testLabels}}},
		Volumes:  []StackVolume{{Key: "data", VolumeSpec: VolumeSpec{Name: name + "_data", Labels: testLabels}}},
		Services: []StackService{
			{
				Name: "app", Replicas: 2, Networks: in("app"),
				Container: shell("cat /data/ready && exec sleep 600"),
				Mounts:    []StackMount{{MountSpec: MountSpec{Type: MountVolume, Source: name + "_data", Target: "/data", ReadOnly: true}}},
				DependsOn: []StackDependency{{Service: "db", Condition: WaitHealthy}, {Service: "job", Condition: WaitCompleted}},
			},
			{
				Name: "db", Replicas: 1, Networks: in("db"),
				Container: withUser("1000", shell("httpd -p 8000 -h /tmp; sleep 1; echo up > /tmp/up; exec sleep 600")),
				Mounts:    []StackMount{{MountSpec: MountSpec{Type: MountVolume, Target: "/cache"}}},
				Health:    &HealthCheck{Test: []string{"CMD", "test", "-e", "/tmp/up"}, Interval: 1e9, Retries: 10},
				Files: []StackFile{
					{Path: "/run/secrets/password", Content: "a word\n", UID: 65534, GID: 65534, Mode: 0o400},
					{Path: "/etc/db/db.conf", Content: "size = 1\n", Mode: 0o444},
				},
			},
			{
				Name: "job", Replicas: 1, Networks: in("job"),
				Container: shell("wget -q -T 5 -O /dev/null http://db:8000/up && date +%s%N > /data/ready"),
				Mounts:    []StackMount{{MountSpec: MountSpec{Type: MountVolume, Source: name + "_data", Target: "/data"}}},
				DependsOn: []StackDependency{{Service: "db", Condition: WaitHealthy}},
			},
			{
				Name: "side", Replicas: 1, NetworkMode: "service:db", PIDMode: "service:db",
				Container: shell("exec sleep 600"),
				DependsOn: []StackDependency{{Service: "db", Condition: WaitStarted}},
			},
		},
	}
}

func withUser(user string, spec ContainerSpec) ContainerSpec {
	spec.User = user
	return spec
}

func removeStackAtTheEnd(t *testing.T, c *Client, name string) {
	cleanup(t, func(ctx context.Context) {
		own := make(client.Filters).Add("label", composeProject+"="+name)
		if list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: own}); err == nil {
			for _, item := range list.Items {
				_, _ = c.api.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
			}
		}
		if list, err := c.api.NetworkList(ctx, client.NetworkListOptions{Filters: own}); err == nil {
			for _, item := range list.Items {
				_, _ = c.api.NetworkRemove(ctx, item.ID, client.NetworkRemoveOptions{})
			}
		}
		if list, err := c.api.VolumeList(ctx, client.VolumeListOptions{Filters: own}); err == nil {
			for _, item := range list.Items {
				_, _ = c.api.VolumeRemove(ctx, item.Name, client.VolumeRemoveOptions{Force: true})
			}
		}
	})
}

// stackState returns the containers of a stack, by their name without the one
// of the stack.
func stackState(ctx context.Context, t *testing.T, c *Client, name string) map[string]container.InspectResponse {
	t.Helper()
	list, _, err := c.stackContainers(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]container.InspectResponse{}
	for _, item := range list {
		out[strings.TrimPrefix(item.Name, "/"+name+"-")] = item
	}
	return out
}

func ids(state map[string]container.InspectResponse) map[string]string {
	out := map[string]string{}
	for name, item := range state {
		out[name] = item.ID
	}
	return out
}

func TestIntegrationStack(t *testing.T) {
	c, ctx := engine(t)
	spec := testStack(ctx, t, c)

	// Nothing of this needs access to the server.
	if plan, err := c.CheckStack(ctx, spec, ChangeOptions{}); err != nil || len(plan.Missing)+len(plan.Removed) != 0 {
		t.Fatalf("check: %+v, %v", plan, err)
	}
	steps, err := deploy(t, c, spec, ChangeOptions{})
	if err != nil {
		var start *StartError
		if errors.As(err, &start) {
			t.Logf("it wrote %q", start.Output)
		}
		t.Fatalf("%v (%v)", err, steps)
	}
	if want := map[string]string{"app": StepCreated, "db": StepCreated, "job": StepCreated, "side": StepCreated}; !maps.Equal(steps, want) {
		t.Errorf("steps %v", steps)
	}
	state := stackState(ctx, t, c, spec.Name)
	if names := slices.Sorted(maps.Keys(state)); !slices.Equal(names, []string{"app-1", "app-2", "db-1", "job-1", "side-1"}) {
		t.Fatalf("containers %q", names)
	}
	for name, item := range state {
		if running := name != "job-1"; item.State.Running != running || item.State.ExitCode != 0 {
			t.Errorf("%s: %+v", name, item.State)
		}
	}

	db := spec.Name + "-db-1"
	output, _ := run(ctx, t, c, db, TerminalOptions{User: "0", Command: []string{"sh", "-c", "stat -c '%a %u:%g %n' /run/secrets/password /etc/db/db.conf /run /etc /etc/db /; cat /run/secrets/password /etc/db/db.conf; ls -ld /tmp"}})
	top := "755 0:0 /\n"
	if isPodman(ctx, t, c) {
		top = "555 0:0 /\n"
	}
	for _, want := range []string{"400 65534:65534 /run/secrets/password", "444 0:0 /etc/db/db.conf", "755 0:0 /etc/db", "755 0:0 /etc\n", "755 0:0 /run\n", top, "a word", "size = 1", "drwxrwxrwt"} {
		if !strings.Contains(output, want) {
			t.Errorf("the files are not right, %q is missing in:\n%s", want, output)
		}
	}
	// The one that shares the network and the processes of the database.
	output, _ = run(ctx, t, c, spec.Name+"-side-1", TerminalOptions{Command: []string{"sh", "-c", "wget -q -O - http://127.0.0.1:8000/up; ps"}})
	if !strings.HasPrefix(output, "up") || strings.Count(output, "sleep 600") < 2 {
		t.Errorf("side sees %q", output)
	}

	// Again: nothing changes, and the job does not run again.
	before := ids(state)
	if steps, err = deploy(t, c, spec, ChangeOptions{}); err != nil || steps["app"] != StepUnchanged || steps["side"] != StepUnchanged || steps["job"] != StepUnchanged {
		t.Errorf("again: %v, %v", err, steps)
	}
	if again := stackState(ctx, t, c, spec.Name); !maps.Equal(ids(again), before) || again["job-1"].State.StartedAt != state["job-1"].State.StartedAt {
		t.Error("something changed the second time")
	}

	// The database changes. Its data without a name goes to the new one, and
	// what shares its network is made again.
	// A new volume belongs to root in Docker, and to the user of the container in
	// Podman.
	if said, code := run(ctx, t, c, db, TerminalOptions{User: "0", Command: []string{"sh", "-c", "echo precious > /cache/file"}}); code != 0 {
		t.Fatalf("cannot write in the volume: %d, %q", code, said)
	}
	spec.Services[1].Files[1].Content = "size = 2\n"
	if steps, err = deploy(t, c, spec, ChangeOptions{}); err != nil || steps["db"] != StepReplaced || steps["side"] != StepReplaced || steps["app"] != StepUnchanged {
		t.Errorf("another file: %v, %v", err, steps)
	}
	if output, _ = run(ctx, t, c, db, TerminalOptions{Command: []string{"cat", "/cache/file", "/etc/db/db.conf"}}); output != "precious\nsize = 2\n" {
		t.Errorf("the new database has %q", output)
	}

	// Something that does not work: everything is as before.
	before = ids(stackState(ctx, t, c, spec.Name))
	broken := spec
	broken.Services = slices.Clone(spec.Services)
	broken.Services[1].Container.Command = []string{"sh", "-c", "echo the disk is wrong; exit 9"}
	_, err = deploy(t, c, broken, ChangeOptions{})
	var service *ServiceError
	var start *StartError
	if !errors.As(err, &service) || service.Service != "db" || !service.Restored || !errors.As(err, &start) || start.ExitCode != 9 || !strings.Contains(start.Output, "the disk is wrong") {
		t.Errorf("a database that does not start: %v", err)
	}
	broken.Services[1].Container.Command = []string{"sleep", "600"}
	broken.Services[1].Health = &HealthCheck{Test: []string{"CMD-SHELL", "echo no answer; false"}, Interval: 5e8, Retries: 2}
	_, err = deploy(t, c, broken, ChangeOptions{})
	var dependency *DependencyError
	if !errors.As(err, &service) || !service.Restored || !errors.As(err, &dependency) || dependency.Problem != DependencyUnhealthy || !strings.Contains(dependency.Output, "no answer") {
		t.Errorf("a database that is not well: %v", err)
	}
	state = stackState(ctx, t, c, spec.Name)
	if !maps.Equal(ids(state), before) || !state["db-1"].State.Running {
		t.Errorf("containers %v, want %v", ids(state), before)
	}

	// Fewer services, fewer containers.
	smaller := spec
	smaller.Services = slices.Clone(spec.Services[:3])
	smaller.Services[0].Replicas = 1
	if plan, err := c.CheckStack(ctx, smaller, ChangeOptions{}); err != nil || !slices.Equal(plan.Removed, []string{"side"}) {
		t.Errorf("check: %+v, %v", plan, err)
	}
	if steps, err = deploy(t, c, smaller, ChangeOptions{}); err != nil || steps["side"] != StepRemoved {
		t.Errorf("a smaller one: %v, %v", err, steps)
	}
	state = stackState(ctx, t, c, spec.Name)
	if names := slices.Sorted(maps.Keys(state)); !slices.Equal(names, []string{"app-1", "db-1", "job-1"}) {
		t.Errorf("containers %q", names)
	}

	// Stop, start and restart.
	for _, action := range []Action{ActionStop, ActionStart, ActionRestart} {
		if err := c.ControlStack(ctx, spec.Name, action, ChangeOptions{}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		after := stackState(ctx, t, c, spec.Name)
		if running := action != ActionStop; after["app-1"].State.Running != running || after["db-1"].State.Running != running {
			t.Errorf("%s: %+v, %+v", action, after["app-1"].State, after["db-1"].State)
		}
		if after["job-1"].State.StartedAt != state["job-1"].State.StartedAt {
			t.Errorf("%s: the job ran again", action)
		}
	}

	// Its network is in use by somebody else: nothing is deleted.
	outsider := testContainer(ctx, t, c, ContainerSpec{Networks: []string{spec.Name + "_default"}}, ChangeOptions{})
	var resource *ResourceError
	if err := c.RemoveStack(ctx, spec.Name, false, ChangeOptions{}); !errors.As(err, &resource) || !errors.Is(err, ErrResourceUsed) || !slices.Equal(resource.UsedBy, []string{outsider.Name}) {
		t.Errorf("a network in use: %v", err)
	}
	if len(stackState(ctx, t, c, spec.Name)) != 3 {
		t.Error("it deleted containers before it failed")
	}
	if err := c.RemoveContainer(ctx, outsider.Name, RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}

	volume, unnamed := spec.Name+"_data", ""
	for _, m := range stackState(ctx, t, c, spec.Name)["db-1"].Mounts {
		if m.Destination == "/cache" {
			unnamed = m.Name
		}
	}
	if err := c.RemoveStack(ctx, spec.Name, false, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if left := stackState(ctx, t, c, spec.Name); len(left) != 0 {
		t.Errorf("containers left: %v", ids(left))
	}
	if _, err := c.api.VolumeInspect(ctx, volume, client.VolumeInspectOptions{}); err != nil {
		t.Errorf("the volume is gone: %v", err)
	}
	if _, err := c.api.VolumeInspect(ctx, unnamed, client.VolumeInspectOptions{}); err != nil {
		t.Errorf("the volume without a name is gone: %v", err)
	}
	// With the volumes, the one without a name goes too, also when it comes
	// from a container of before.
	if _, err := deploy(t, c, smaller, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := deploy(t, c, smaller, ChangeOptions{Recreate: true}); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.VolumeRemove(ctx, unnamed, client.VolumeRemoveOptions{Force: true})
	})
	second := ""
	for _, m := range stackState(ctx, t, c, spec.Name)["db-1"].Mounts {
		if m.Destination == "/cache" {
			second = m.Name
		}
	}
	if err := c.RemoveStack(ctx, spec.Name, true, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.api.VolumeInspect(ctx, second, client.VolumeInspectOptions{}); second == "" || !errors.Is(translate(err), ErrNotFound) {
		t.Errorf("the volume %q without a name is still there: %v", second, err)
	}
	if _, err := c.api.VolumeInspect(ctx, volume, client.VolumeInspectOptions{}); !errors.Is(translate(err), ErrNotFound) {
		t.Errorf("the volume is still there: %v", err)
	}
}

// What Docker does with the options that the forms of the panel do not have.
func TestIntegrationStackOptions(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	name := testName(t)
	removeStackAtTheEnd(t, c, name)
	stop := 1
	spec := StackSpec{
		Name: name, Key: []byte("only for the tests"),
		Networks: []StackNetwork{{Key: "default", NetworkSpec: NetworkSpec{Name: name + "_default", Internal: true, Labels: testLabels}, Options: map[string]string{"com.docker.network.driver.mtu": "1400"}}},
		Volumes:  []StackVolume{{Key: "data", VolumeSpec: VolumeSpec{Name: name + "_data", Labels: testLabels}}},
		Services: []StackService{{
			Name: "web", Replicas: 1, Networks: []StackConnection{{Network: name + "_default", Aliases: []string{"web", "other"}}},
			Container: ContainerSpec{Image: shellImage, Command: []string{"sleep", "600"}, Labels: testLabels, MemoryBytes: 64 << 20, CPUs: 0.5},
			Mounts: []StackMount{
				{MountSpec: MountSpec{Type: MountTmpfs, Target: "/scratch"}, Size: 1 << 20, Mode: 0o1777},
				{MountSpec: MountSpec{Type: MountVolume, Source: name + "_data", Target: "/usr"}, NoCopy: true},
			},
			StopSignal: "SIGKILL", StopTimeout: &stop, Domainname: "example.test", Expose: []string{"80/tcp"},
			ExtraHosts: []string{"db.test:192.0.2.7"}, DNS: []string{"192.0.2.53"}, DNSSearch: []string{"example.test"}, DNSOptions: []string{"ndots:2"},
			Groups: []string{"1234"}, Security: []string{"no-new-privileges:true"}, Sysctls: map[string]string{"net.ipv4.ip_unprivileged_port_start": "0"},
			Ulimits: []Ulimit{{Name: "nofile", Soft: 1000, Hard: 2000}}, LogDriver: "json-file", LogOptions: map[string]string{"max-size": "1m"},
			ShmBytes: 32 << 20, MemoryReserveBytes: 32 << 20, MemorySwapBytes: 96 << 20, Processes: 50, CPUShares: 512, CPUSet: "0",
			UTSMode: "", IPCMode: "private", CgroupMode: "private",
		}},
	}
	info, err := c.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Rootless {
		// Linux does not let a user choose the processors, unless an
		// administrator of the server says it.
		if _, err := deploy(t, c, spec, ChangeOptions{}); err == nil || !strings.Contains(err.Error(), "cpuset") {
			t.Errorf("choosing a processor without root: %v", err)
		}
		spec.Services[0].CPUSet = ""
	}
	files := "1000\n2000\n"
	if info.Rootless {
		// Podman does not say that it leaves this one out.
		files = "/scratch"
	}
	if _, err := deploy(t, c, spec, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	output, code := run(ctx, t, c, name+"-web-1", TerminalOptions{Command: []string{"sh", "-c",
		"id -G; cat /proc/sys/net/ipv4/ip_unprivileged_port_start; ulimit -n; ulimit -Hn; stat -c '%a %n' /scratch; df -k /dev/shm | tail -1 | awk '{print $2}'; ls /usr/bin; grep db.test /etc/hosts; cat /etc/resolv.conf; cat /sys/class/net/eth0/mtu; cat /sys/fs/cgroup/pids.max"}})
	for _, want := range []string{"1234", "\n0\n", files, "1777 /scratch", "32768", "No such file", "192.0.2.7", "ndots:2", "1400", "50"} {
		if !strings.Contains(output, want) {
			t.Errorf("%q is missing in what the container sees (%d):\n%s", want, code, output)
		}
	}
	// Docker gives back what it received, so nothing changes the second time.
	for range 2 {
		if steps, err := deploy(t, c, spec, ChangeOptions{}); err != nil || steps["web"] != StepUnchanged {
			t.Errorf("again: %v, %v", err, steps)
		}
	}
	// The network is another one, and somebody decides what to do with it.
	spec.Networks[0].Internal = false
	if _, err := deploy(t, c, spec, ChangeOptions{}); !errors.Is(err, ErrResourceChanged) {
		t.Errorf("a network that changed: %v", err)
	}
}

// A container that the panel would refuse one by one is refused in a stack
// too, with what the real Docker says.
func TestIntegrationStackHostAccess(t *testing.T) {
	c, ctx := engine(t)
	hosts, err := c.api.NetworkInspect(ctx, "host", client.NetworkInspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*StackSpec){
		"the network of the server":           func(s *StackSpec) { s.Services[3].NetworkMode = "host" },
		"the network of the server by its id": func(s *StackSpec) { s.Services[3].NetworkMode = hosts.Network.ID },
		"a path": func(s *StackSpec) {
			s.Services[3].Mounts = []StackMount{{MountSpec: MountSpec{Type: MountBind, Source: "/etc", Target: "/host"}}}
		},
		"the processes": func(s *StackSpec) { s.Services[3].PIDMode = "host" },
	} {
		spec := testStack(ctx, t, c)
		change(&spec)
		_, err := deploy(t, c, spec, ChangeOptions{})
		var access *HostAccessError
		// Docker looks for a network by its name here, so an id is a network
		// that does not exist.
		if !errors.As(err, &access) && !errors.Is(err, ErrResourceMissing) {
			t.Errorf("%s: %v", name, err)
		}
		if left := stackState(ctx, t, c, spec.Name); len(left) != 0 {
			t.Errorf("%s: it created %v", name, ids(left))
		}
	}
}

// A network with a range of its own, and a container with an address in it.
func TestIntegrationStackAddresses(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	name := testName(t)
	removeStackAtTheEnd(t, c, name)
	spec := StackSpec{
		Name: name, Key: []byte("only for the tests"),
		Networks: []StackNetwork{{Key: "default", NetworkSpec: NetworkSpec{
			Name: name + "_default", Labels: testLabels, IPv6: true,
			Subnets: []Subnet{{Range: "10.213.7.0/24", Gateway: "10.213.7.1", IPRange: "10.213.7.128/25"}, {Range: "fd00:213:7::/64"}},
		}}},
		Services: []StackService{{
			Name: "web", Replicas: 1, Container: ContainerSpec{Image: shellImage, Command: []string{"sleep", "600"}, Init: true, Labels: testLabels},
			Networks: []StackConnection{{Network: name + "_default", IPv4: "10.213.7.9", IPv6: "fd00:213:7::9"}},
		}},
	}
	var access *HostAccessError
	if _, err := deploy(t, c, spec, ChangeOptions{}); !errors.As(err, &access) || !slices.Contains(access.Reasons, HostRange) {
		t.Errorf("a range without the permission: %v", err)
	}
	if _, err := deploy(t, c, spec, everything); err != nil {
		t.Fatal(err)
	}
	output, _ := run(ctx, t, c, name+"-web-1", TerminalOptions{Command: []string{"ip", "address", "show", "eth0"}})
	if !strings.Contains(output, "10.213.7.9/24") || !strings.Contains(output, "fd00:213:7::9/64") {
		t.Errorf("the container has %s", output)
	}
	if steps, err := deploy(t, c, spec, everything); err != nil || steps["web"] != StepUnchanged {
		t.Errorf("again: %v, %v", err, steps)
	}
	// The new container has the address of the old one.
	spec.Services[0].Container.User = "nobody"
	if steps, err := deploy(t, c, spec, everything); err != nil || steps["web"] != StepReplaced {
		t.Errorf("a replacement: %v, %v", err, steps)
	}
	spec.Networks[0].Subnets[0].Gateway = "10.213.7.2"
	if _, err := deploy(t, c, spec, everything); !errors.Is(err, ErrResourceChanged) {
		t.Errorf("another gateway: %v", err)
	}
}

// The images that Docker Compose builds have the labels of their project, and
// Docker gives the labels of an image to its containers.
func TestIntegrationNobodyJoinsAStackByHand(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	stack := testName(t)
	forged := map[string]string{composeProject: stack, composeService: "web"}

	base := testContainer(ctx, t, c, ContainerSpec{Name: stack + "-base"}, ChangeOptions{})
	reference := stack + ":test"
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.ImageRemove(ctx, reference, client.ImageRemoveOptions{Force: true})
	})
	if _, err := c.api.ContainerCommit(ctx, base.Name, client.ContainerCommitOptions{
		Reference: reference, NoPause: true, Config: &container.Config{Cmd: []string{"sleep", "600"}, Labels: forged},
	}); err != nil {
		t.Fatal(err)
	}
	if image, err := c.imageDefaults(ctx, reference); err != nil || image.labels[composeProject] != stack {
		t.Fatalf("the image has the labels %v: %v", image.labels, err)
	}

	job := testContainer(ctx, t, c, ContainerSpec{Name: stack + "-job", Image: reference}, ChangeOptions{})
	other := testContainer(ctx, t, c, ContainerSpec{Name: stack + "-other"}, ChangeOptions{})
	changed := specOf(t, c, other.Name)
	changed.Image = reference
	if _, err := c.ReplaceContainer(ctx, other.Name, changed, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{job.Name, other.Name} {
		if found, err := c.Container(ctx, name); err != nil || found.Project != "" {
			t.Errorf("%s is of the stack %q: %v", name, found.Project, err)
		}
	}
	if own, _, err := c.stackContainers(ctx, stack); err != nil || len(own) != 0 {
		t.Errorf("the stack took %d containers: %v", len(own), err)
	}

	var access *HostAccessError
	if _, err := c.CreateContainer(ctx, ContainerSpec{Name: stack + "-refused", Image: shellImage, Labels: forged}, ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("a container with the labels of a stack: %v", err)
	}
	if err := c.CreateVolume(ctx, VolumeSpec{Name: stack + "_refused", Labels: forged}, ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("a volume with the labels of a stack: %v", err)
	}
}

// Whoever sees the processes of a container opens its files.
func TestIntegrationTheProcessesOfAContainerWithAccess(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	name, conf := testName(t), testVolume(ctx, t, c, nil)
	agent := testContainer(ctx, t, c, ContainerSpec{Name: name + "-agent", Mounts: []MountSpec{{Type: MountBind, Source: "/etc/hostname", Target: "/of-the-server", ReadOnly: true}}}, everything)
	found, err := c.Container(ctx, agent.Name)
	if err != nil {
		t.Fatal(err)
	}

	// An administrator puts one beside it, with a volume.
	stack := StackSpec{Name: name, Key: []byte("only for the tests"), Services: []StackService{{
		Name: "side", Replicas: 1, NetworkMode: "none", PIDMode: "container:" + found.ID,
		Container: ContainerSpec{Image: shellImage, Command: []string{"sleep", "600"}, Labels: testLabels},
		Mounts:    []StackMount{{MountSpec: MountSpec{Type: MountVolume, Source: conf, Target: "/conf"}}},
	}}}
	removeStackAtTheEnd(t, c, name)
	var access *HostAccessError
	if err := c.DeployStack(ctx, stack, ChangeOptions{}, func(StackProgress) {}); !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostProcesses}) {
		t.Errorf("the processes of a container with a path of the server: %v", err)
	}
	if err := c.DeployStack(ctx, stack, everything, func(StackProgress) {}); err != nil {
		t.Fatal(err)
	}
	side := name + "-side-1"
	read := []string{"sh", "-c", "test -s /proc/1/root/of-the-server && echo it reads it"}
	if output, _ := run(ctx, t, c, side, TerminalOptions{Command: read, AllowHostAccess: true}); !strings.Contains(output, "it reads it") {
		t.Errorf("the rule protects from nothing: %q", output)
	}

	// Nobody else opens it, or writes in its volume.
	if _, err := c.OpenTerminal(ctx, side, TerminalOptions{Command: read}); !errors.As(err, &access) {
		t.Errorf("a terminal in it: %v", err)
	}
	refused := ContainerSpec{Name: name + "-refused", Image: shellImage, Labels: testLabels, Mounts: []MountSpec{{Type: MountVolume, Source: conf, Target: "/conf"}}}
	if _, err := c.CreateContainer(ctx, refused, ChangeOptions{}); !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostShared}) {
		t.Errorf("its volume: %v", err)
	}
}

// The whole way that a person without access to the server could take: delete
// a container that has it, change its volume, and wait.
func TestIntegrationDeletingWhatHasAccessToTheServer(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	name, conf := testName(t), testVolume(ctx, t, c, nil)
	var access *HostAccessError
	refused := func(what string, err error) {
		t.Helper()
		if !errors.As(err, &access) {
			t.Errorf("%s: %v, want a refusal", what, err)
		}
	}
	runs := func(container string) bool {
		t.Helper()
		found, err := c.Container(ctx, container)
		return err == nil && found.State == StateRunning
	}

	agent := testContainer(ctx, t, c, ContainerSpec{Name: name + "-agent", Mounts: []MountSpec{
		{Type: MountBind, Source: "/etc/hostname", Target: "/of-the-server", ReadOnly: true}, {Type: MountVolume, Source: conf, Target: "/conf"},
	}}, everything)
	refused("delete the container", c.RemoveContainer(ctx, agent.Name, RemoveOptions{Force: true}))
	refused("write in its volume", func() error {
		_, err := c.CreateContainer(ctx, ContainerSpec{Name: name + "-refused", Image: shellImage, Labels: testLabels, Mounts: []MountSpec{{Type: MountVolume, Source: conf, Target: "/conf"}}}, ChangeOptions{})
		return err
	}())
	if !runs(agent.Name) {
		t.Error("the container is gone")
	}

	// The same as docker run --rm.
	once := name + "-once"
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.ContainerRemove(ctx, once, client.ContainerRemoveOptions{Force: true})
	})
	if _, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       once,
		Config:     &container.Config{Image: shellImage, Cmd: []string{"sleep", "600"}, Labels: testLabels},
		HostConfig: &container.HostConfig{AutoRemove: true, Init: new(true), Binds: []string{"/etc/hostname:/of-the-server:ro"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.ControlContainer(ctx, once, ActionStart, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	refused("stop one that Docker deletes then", c.ControlContainer(ctx, once, ActionStop, ChangeOptions{}))
	refused("kill it", c.ControlContainer(ctx, once, ActionKill, ChangeOptions{}))
	if !runs(once) {
		t.Error("the container that Docker deletes is gone")
	}

	// A stack that an administrator deployed.
	stack := testStack(ctx, t, c)
	side := len(stack.Services) - 1
	stack.Services[side].Mounts = []StackMount{{MountSpec: MountSpec{Type: MountBind, Source: "/etc/hostname", Target: "/of-the-server", ReadOnly: true}}}
	if _, err := deploy(t, c, stack, everything); err != nil {
		t.Fatal(err)
	}
	before := ids(stackState(ctx, t, c, stack.Name))
	smaller := stack
	smaller.Services = slices.Clone(stack.Services[:side])
	refused("delete the stack", c.RemoveStack(ctx, stack.Name, true, ChangeOptions{}))
	_, err := deploy(t, c, smaller, ChangeOptions{})
	refused("deploy it without the service", err)
	if after := ids(stackState(ctx, t, c, stack.Name)); !maps.Equal(before, after) {
		t.Errorf("the containers changed: %v, and before %v", after, before)
	}

	// An administrator does all of it, and then nothing is left to protect.
	if _, err := deploy(t, c, smaller, everything); err != nil {
		t.Errorf("deploy it without the service, by an administrator: %v", err)
	}
	if err := c.RemoveStack(ctx, stack.Name, true, ChangeOptions{}); err != nil {
		t.Errorf("delete a stack without access: %v", err)
	}
	if err := c.ControlContainer(ctx, once, ActionStop, everything); err != nil {
		t.Errorf("stop it, by an administrator: %v", err)
	}
	if err := c.RemoveContainer(ctx, agent.Name, RemoveOptions{Force: true, AllowHostAccess: true}); err != nil {
		t.Errorf("delete the container, by an administrator: %v", err)
	}
	if runs(agent.Name) || runs(once) {
		t.Error("the containers are still there")
	}
}
