package docker

import (
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

// withPod has a pod with two containers, and the one of Podman.
func withPod(t *testing.T) (*daemon, map[string]string) {
	d := newDaemon(t)
	d.component = podmanEngine
	d.networks["podman"] = &network.Network{ID: "p", Name: "podman", Driver: "bridge"}
	ids := map[string]string{}
	for _, name := range []string{"shop-infra", "shop-web", "shop-db", "alone"} {
		ids[name] = d.add(name, "nginx:1", func(c *container.InspectResponse) {
			c.HostConfig.NetworkMode = "podman"
			c.NetworkSettings.Networks = map[string]*network.EndpointSettings{"podman": {NetworkID: "p"}}
		})
	}
	for _, name := range []string{"shop-web", "shop-db"} {
		d.containers[ids[name]].HostConfig.NetworkMode = container.NetworkMode("container:" + ids["shop-infra"])
	}
	d.pods = []map[string]any{{
		"Id": "a0d", "Name": "shop", "Status": "Degraded", "InfraId": ids["shop-infra"], "Created": "2026-12-28T10:00:00.5-06:00", "Networks": []string{"podman"},
		"Containers": []map[string]string{
			{"Id": ids["shop-web"], "Names": "shop-web", "Status": "running"},
			{"Id": ids["shop-infra"], "Names": "shop-infra", "Status": "running"},
			{"Id": ids["shop-db"], "Names": "shop-db", "Status": "configured"},
		},
	}}
	return d, ids
}

func TestPods(t *testing.T) {
	d, ids := withPod(t)
	c := d.client("")
	pods, err := c.Pods(t.Context())
	if err != nil || len(pods) != 1 {
		t.Fatalf("%+v, %v", pods, err)
	}
	pod := pods[0]
	if pod.ID != "a0d" || pod.Name != "shop" || pod.State != "degraded" || pod.Created.Hour() != 16 || pod.Self || !slices.Equal(pod.Networks, []string{"podman"}) {
		t.Errorf("pod = %+v", pod)
	}
	if want := []PodContainer{{ids["shop-db"], "shop-db", StateCreated}, {ids["shop-web"], "shop-web", StateRunning}}; !slices.Equal(pod.Containers, want) {
		t.Errorf("containers = %+v", pod.Containers)
	}
	list, err := c.Containers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	in := map[string]string{}
	for _, item := range list {
		in[item.Name] = item.Pod
	}
	if want := map[string]string{"alone": "", "shop-db": "shop", "shop-infra": "shop", "shop-web": "shop"}; !maps.Equal(in, want) {
		t.Errorf("the list says %v", in)
	}
	if _, err := c.Pod(t.Context(), "other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a pod that is not there: %v", err)
	}

	for _, action := range PodActions {
		if err := c.ControlPod(t.Context(), "shop", action, ChangeOptions{}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if err := c.RemovePod(t.Context(), "a0d", RemoveOptions{Force: true}); err != nil {
		t.Error(err)
	}
	if want := []string{"start pod a0d", "stop pod a0d", "start pod a0d", "delete pod a0d true"}; !slices.Equal(d.steps, want) {
		t.Errorf("Podman did %q", d.steps)
	}
	if err := c.ControlPod(t.Context(), "shop", ActionKill, ChangeOptions{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("an action that pods do not have: %v", err)
	}
	if err := c.ControlPod(t.Context(), "../../containers/x", ActionStop, ChangeOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a name that is a path: %v", err)
	}
}

// Podman says that a pod with a container that ended is stopped, and it does
// nothing with the others.
func TestAPodWhereSomethingEnded(t *testing.T) {
	portPause = time.Millisecond
	t.Cleanup(func() { portPause = time.Second })
	d, ids := withPod(t)
	c := d.client("")
	if err := c.ControlPod(t.Context(), "shop", ActionStop, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"stop shop-web", "stop shop-infra"}; !slices.Equal(d.steps, want) {
		t.Errorf("Podman did %q", d.steps)
	}
	if d.containers[ids["shop-web"]].State.Running {
		t.Error("the container of the pod runs")
	}

	// The ports of before are not free yet, and later they are.
	d, _ = withPod(t)
	c = d.client("")
	d.fail["start pod"] = failure{http.StatusConflict, "pasta failed with exit code 1:\nFailed to bind port 80 (Address already in use) for option '-t 80-80:80-80'"}
	if err := c.ControlPod(t.Context(), "shop", ActionRestart, ChangeOptions{}); !errors.Is(err, ErrPortTaken) {
		t.Errorf("another program has the port: %v", err)
	}
	tries := 0
	d.before = func(r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/start") {
			if tries++; tries == 3 {
				delete(d.fail, "start pod")
			}
		}
		return true
	}
	if err := c.ControlPod(t.Context(), "shop", ActionRestart, ChangeOptions{}); err != nil || tries != 3 {
		t.Errorf("the port is free after %d tries: %v", tries, err)
	}
}

// Podman only sees who uses a network when somebody deletes it by its name.
func TestANetworkInUse(t *testing.T) {
	prepare := func(others ...string) (*daemon, *Client) {
		d := newDaemon(t)
		d.component = podmanEngine
		shop := &network.Network{ID: "f00d", Name: "shop", Driver: "bridge"}
		d.networks["shop"], d.networks["f00d"] = shop, shop
		d.networks[ProxyName] = &network.Network{ID: "cafe", Name: ProxyName, Driver: "bridge"}
		for _, name := range others {
			d.add(name, "nginx:1", in(map[string]string{"shop": ""}, nil))
		}
		return d, d.client("")
	}
	d, c := prepare("web")
	if err := c.RemoveNetwork(t.Context(), "f00d"); !errors.Is(err, ErrConflict) || len(d.steps) != 0 {
		t.Errorf("a container runs there: %v, and Podman did %q", err, d.steps)
	}
	if err := c.RemoveNetwork(t.Context(), "beef"); !errors.Is(err, ErrNotFound) {
		t.Errorf("one that is not there: %v", err)
	}

	// Only the proxy is there, and it leaves.
	d, c = prepare()
	d.add(ProxyName, "nginx:1", theirs("shop"))
	if err := c.RemoveNetwork(t.Context(), "f00d"); err != nil || d.networks["shop"] != nil {
		t.Errorf("only the proxy is there: %v, and Podman did %q", err, d.steps)
	}
	// With somebody else, it stays.
	d, c = prepare("web")
	d.add(ProxyName, "nginx:1", theirs("shop"))
	if err := c.RemoveNetwork(t.Context(), "f00d"); !errors.Is(err, ErrConflict) || len(d.steps) != 0 {
		t.Errorf("the proxy and a container are there: %v, and Podman did %q", err, d.steps)
	}
}

// Docker does not have pods, and nobody asks it for them.
func TestDockerHasNoPods(t *testing.T) {
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	c := d.client("")
	if _, err := c.Pods(t.Context()); !errors.Is(err, ErrNoPods) {
		t.Errorf("%v", err)
	}
	if list, err := c.Containers(t.Context()); err != nil || len(list) != 1 || list[0].Pod != "" {
		t.Errorf("%+v, %v", list, err)
	}
}

// What nobody can do to a container, nobody does to it through its pod.
func TestAPodHasTheRulesOfItsContainers(t *testing.T) {
	refused := func(err error) bool {
		var access *HostAccessError
		return errors.As(err, &access)
	}
	d, ids := withPod(t)
	c := d.client("")
	d.containers[ids["shop-db"]].HostConfig.Privileged = true
	if err := c.RemovePod(t.Context(), "shop", RemoveOptions{Force: true}); !refused(err) {
		t.Errorf("an operator deletes a container with access to the server: %v", err)
	}
	if err := c.ControlPod(t.Context(), "shop", ActionStop, ChangeOptions{}); err != nil {
		t.Errorf("and it cannot stop it: %v", err)
	}
	d.containers[ids["shop-db"]].HostConfig.AutoRemove = true
	if err := c.ControlPod(t.Context(), "shop", ActionStop, ChangeOptions{}); !refused(err) {
		t.Errorf("it is deleted when it stops: %v", err)
	}

	// The network of the server comes from the container of Podman.
	d, ids = withPod(t)
	c = d.client("")
	d.containers[ids["shop-infra"]].HostConfig.NetworkMode = "host"
	if err := c.RemovePod(t.Context(), "shop", RemoveOptions{Force: true}); !refused(err) {
		t.Errorf("an operator deletes a pod in the network of the server: %v", err)
	}
	if err := c.RemovePod(t.Context(), "shop", RemoveOptions{Force: true, AllowHostAccess: true}); err != nil {
		t.Errorf("an administrator: %v", err)
	}

	// The panel does not stop itself.
	d, ids = withPod(t)
	c = d.client(ids["shop-web"])
	if pods, err := c.Pods(t.Context()); err != nil || !pods[0].Self {
		t.Errorf("%+v, %v", pods, err)
	}
	for _, err := range []error{
		c.ControlPod(t.Context(), "shop", ActionStop, ChangeOptions{AllowHostAccess: true}),
		c.RemovePod(t.Context(), "shop", RemoveOptions{Force: true, AllowHostAccess: true}),
	} {
		if !errors.Is(err, ErrSelf) {
			t.Errorf("the panel changes itself: %v", err)
		}
	}
	if len(d.steps) != 0 {
		t.Errorf("Podman did %q", d.steps)
	}
}

// A new container would be out of the pod.
func TestAContainerOfAPodStaysInIt(t *testing.T) {
	d, ids := withPod(t)
	c := d.client("")
	found, err := c.Container(t.Context(), "shop-web")
	if err != nil || found.Pod != "shop" {
		t.Fatalf("%+v, %v", found, err)
	}
	spec := found.Spec
	spec.Env = append(spec.Env, EnvVar{Name: "A", Value: "b"})
	if _, err := c.ReplaceContainer(t.Context(), "shop-web", spec, ChangeOptions{}); !errors.Is(err, ErrInPod) {
		t.Errorf("a change that needs a new container: %v", err)
	}
	if _, found := d.containers[ids["shop-web"]]; !found || len(d.steps) != 0 {
		t.Errorf("the container changed: %q", d.steps)
	}
}

func TestWhatPodmanSaysAboutAPod(t *testing.T) {
	for _, test := range []struct {
		status  int
		message string
		want    error
	}{
		{http.StatusInternalServerError, "pod a0d has running containers and cannot be removed: container state improper", ErrConflict},
		{http.StatusInternalServerError, "something else", ErrFailed},
		{http.StatusConflict, "in use", ErrConflict},
		{http.StatusNotFound, "no such pod", ErrNotFound},
	} {
		d, _ := withPod(t)
		d.fail["delete pod"] = failure{test.status, test.message}
		err := d.client("").RemovePod(t.Context(), "shop", RemoveOptions{})
		if !errors.Is(err, test.want) || Message(err) != test.message {
			t.Errorf("%d %s: %v, and it says %q", test.status, test.message, err, Message(err))
		}
	}
	if got := podmanMessage(http.StatusConflict, []byte(`{"Errs":["one","two"],"Id":"x"}`)); got != "one\ntwo" {
		t.Errorf("the problems of its containers: %q", got)
	}
	if got := podmanMessage(http.StatusConflict, []byte(`not JSON`)); got != "Conflict" {
		t.Errorf("without a reason: %q", got)
	}
}

func TestPodmanLikeDocker(t *testing.T) {
	d := newDaemon(t)
	d.component = podmanEngine
	d.networks["shop_default"] = &network.Network{ID: "n", Name: "shop_default", Driver: "bridge", Options: map[string]string{"isolate": "true", "mtu": "1400"}}
	d.volumes["fast"] = map[string]any{"Name": "fast", "Driver": "local", "Options": map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "size=1m", "SIZE": "1m"}}
	d.add("web", "nginx:1", func(c *container.InspectResponse) {
		c.Config.Image = "docker.io/library/nginx:1"
		c.Config.Env = []string{"PATH=/bin", "container=podman", "HOSTNAME=" + c.Config.Hostname, "HOME=/root", "A=b"}
		c.HostConfig.CPUPeriod, c.HostConfig.CPUQuota = 100_000, 150_000
	})
	d.images["docker.io/library/nginx:1"] = d.images["nginx:1"]
	c := d.client("")

	n, err := c.Network(t.Context(), "shop_default")
	if err != nil || !maps.Equal(n.Options, map[string]string{networkMTU: "1400"}) {
		t.Errorf("network = %+v, %v", n, err)
	}
	v, err := c.Volume(t.Context(), "fast")
	if err != nil || v.OnHost || len(v.Options) != 3 {
		t.Errorf("a volume in memory = %+v, %v", v, err)
	}
	found, err := c.Container(t.Context(), "web")
	if err != nil || found.Spec.Image != "nginx:1" || found.Spec.CPUs != 1.5 || !reflect.DeepEqual(found.Spec.Env, []EnvVar{{Name: "A", Value: "b"}}) {
		t.Errorf("container = %+v, %v", found.Spec, err)
	}
	networks, err := c.Networks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"host", "none"} {
		if !slices.ContainsFunc(networks, func(n Network) bool { return n.Name == name && n.Predefined }) {
			t.Errorf("the list does not have %s", name)
		}
	}
	main := network.Network{Name: "bridge"}
	if networkLikeDocker(&main); main.Name != "podman" {
		t.Errorf("the main network is %q", main.Name)
	}
	d.fail["delete network"] = failure{http.StatusInternalServerError, `"shop_default" has associated containers with it: network is being used`}
	if err := c.RemoveNetwork(t.Context(), "shop_default"); !errors.Is(err, ErrConflict) || !strings.HasPrefix(Message(err), `"shop_default" has`) {
		t.Errorf("a network in use: %v", err)
	}
	for action, want := range map[string]string{"remove": "destroy", "start": "start", "die": "die", "cleanup": "", "kill": "kill", "stop": "stop", "restart": "restart"} {
		event := Event{Type: "container", Action: action}
		if keep := eventLikeDocker(&event); keep != (want != "") || keep && event.Action != want {
			t.Errorf("%s is %s, %v", action, event.Action, keep)
		}
		if asked := action == "kill" || action == "stop" || action == "restart"; event.Asked != asked {
			t.Errorf("%s says that somebody asked it to stop: %v", action, event.Asked)
		}
	}
	created := Event{Type: "volume", Action: "create", Name: "data"}
	if !eventLikeDocker(&created) || created.ID != "data" || created.Asked {
		t.Errorf("a volume: %+v", created)
	}
}

func TestStartsAgain(t *testing.T) {
	now := time.Now()
	of := func(policy string, code, tries int) Container {
		return Container{FinishedAt: now.Add(-time.Second), ExitCode: code, RestartCount: tries, Spec: ContainerSpec{RestartPolicy: policy, MaxRetries: 3}}
	}
	long, asked := of(RestartAlways, 1, 0), of(RestartAlways, 1, 0)
	long.FinishedAt, asked.StoppedByUser = now.Add(-time.Minute), true
	for what, test := range map[string]struct {
		c    Container
		want bool
	}{
		"always":              {of(RestartAlways, 0, 9), true},
		"unless stopped":      {of(RestartUnlessStopped, 1, 9), true},
		"on failure":          {of(RestartOnFailure, 1, 2), true},
		"without more tries":  {of(RestartOnFailure, 1, 3), false},
		"without a failure":   {of(RestartOnFailure, 0, 0), false},
		"never":               {of(RestartNo, 1, 0), false},
		"it did not start":    {long, false},
		"somebody stopped it": {asked, false},
	} {
		if got := startsAgain(test.c, now); got != test.want {
			t.Errorf("%s: %v", what, got)
		}
	}
}

// Podman says in its own list how healthy a container is, and in its own
// description who stopped it.
func TestOnlyPodmanSaysIt(t *testing.T) {
	d := newDaemon(t)
	d.component = podmanEngine
	d.stoppedByUser = map[string]bool{}
	d.add("sick", "nginx:1", func(c *container.InspectResponse) { c.State.Health = &container.Health{Status: container.Unhealthy} })
	for name, status := range map[string]string{"asked": "exited", "crashed": "stopped", "leaving": "stopping"} {
		id := d.add(name, "nginx:1", func(c *container.InspectResponse) {
			c.State = &container.State{Status: container.ContainerState(status), ExitCode: 143}
		})
		d.stoppedByUser[id] = name == "asked"
	}
	c := d.client("")
	list, err := c.Containers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, item := range list {
		got[item.Name] = item.State + " " + item.Health
	}
	if want := map[string]string{"sick": "running unhealthy", "asked": "exited ", "crashed": "exited ", "leaving": "running "}; !maps.Equal(got, want) {
		t.Errorf("the list has %q", got)
	}
	for name, want := range map[string]bool{"asked": true, "crashed": false, "sick": false} {
		if found, err := c.Container(t.Context(), name); err != nil || found.StoppedByUser != want {
			t.Errorf("%s: somebody stopped it is %v, %v", name, found.StoppedByUser, err)
		}
	}
}

// In the short way to write a volume, a "/" or a ":" more is another thing: a path
// of the server, or another option.
func TestPodmanVolumesWithoutCopies(t *testing.T) {
	empty := func(source, target string, options mount.VolumeOptions) mount.Mount {
		options.NoCopy = true
		return mount.Mount{Type: mount.TypeVolume, Source: source, Target: target, VolumeOptions: &options}
	}
	only := empty("data", "/read", mount.VolumeOptions{})
	only.ReadOnly = true
	stay := []mount.Mount{
		{Type: mount.TypeVolume, Source: "data", Target: "/copied"},
		empty("", "/unnamed", mount.VolumeOptions{}),
		empty("/etc", "/host", mount.VolumeOptions{}),
		empty("data", "/x:shared", mount.VolumeOptions{}),
		empty("data", "/part", mount.VolumeOptions{Subpath: "part"}),
		{Type: mount.TypeBind, Source: "/srv", Target: "/srv"},
	}
	given := []string{"other:/other"}
	left, short := withoutCopies(append(slices.Clone(stay), empty("data", "/data", mount.VolumeOptions{}), only), given)
	if !reflect.DeepEqual(left, stay) {
		t.Errorf("mounts = %+v", left)
	}
	if want := []string{"other:/other", "data:/data:nocopy", "data:/read:nocopy,ro"}; !slices.Equal(short, want) || len(given) != 1 {
		t.Errorf("binds = %q, want %q", short, want)
	}
}

// Podman does not say the capability of the proxy, so the panel knows it by its
// label. Nobody without access to the server writes it, in the two engines.
func TestNobodyTakesTheLabelOfTheProxy(t *testing.T) {
	for _, component := range []string{"Engine", podmanEngine} {
		d := newDaemon(t)
		d.component = component
		d.networks["bridge"] = &network.Network{ID: "b", Name: "bridge", Driver: "bridge"}
		d.networks["podman"] = &network.Network{ID: "p", Name: "podman", Driver: "bridge"}
		d.image("mine:1", map[string]any{"Labels": map[string]string{proxyLabel: "x"}})
		c := d.client("")
		var access *HostAccessError
		_, err := c.CreateContainer(t.Context(), ContainerSpec{Name: ProxyName, Image: "nginx:1", Labels: map[string]string{proxyLabel: "x"}}, ChangeOptions{})
		if !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostPanel}) {
			t.Errorf("%s: an operator writes the label: %v", component, err)
		}
		if _, err := c.CreateContainer(t.Context(), ContainerSpec{Name: ProxyName, Image: "mine:1"}, ChangeOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.theProxy(t.Context()); !errors.Is(err, ErrNameTaken) {
			t.Errorf("%s: the panel takes as its proxy the container of an image: %v", component, err)
		}

		stack := StackSpec{Name: "shop", Key: []byte("test"), Services: []StackService{{Name: "web", Replicas: 1, Container: ContainerSpec{Image: "nginx:1", Labels: map[string]string{proxyLabel: "x"}}}}}
		if _, err := c.CheckStack(t.Context(), stack, ChangeOptions{}); !errors.As(err, &access) {
			t.Errorf("%s: a stack writes the label: %v", component, err)
		}
		stack.Services[0].Container = ContainerSpec{Image: "mine:1"}
		plan, err := stack.blueprint(stack.Services[0], stackContainer{number: 1, image: imageDefaults{labels: map[string]string{proxyLabel: "x"}}})
		if value, written := plan.config.Labels[proxyLabel]; err != nil || !written || value != "" {
			t.Errorf("%s: a stack takes the label of an image: %v, %v", component, plan.config.Labels, err)
		}
	}
}

// Podman does not say the capabilities of a copy. Its container can have the key
// of a place, or the data of the panel.
func TestNobodyEntersACopy(t *testing.T) {
	for _, component := range []string{"Engine", podmanEngine} {
		d := newDaemon(t)
		d.component = component
		d.add(copierName+"abc", "nginx:1", func(c *container.InspectResponse) {
			c.Config.Labels = map[string]string{copierLabel: "1"}
			c.HostConfig.AutoRemove = true
			if component != podmanEngine {
				c.HostConfig.CapAdd = []string{copierCapability}
			}
		})
		c := d.client("")
		var access *HostAccessError
		if _, err := c.OpenTerminal(t.Context(), copierName+"abc", TerminalOptions{}); !errors.As(err, &access) {
			t.Errorf("%s: a terminal: %v", component, err)
		}
		for _, action := range []Action{ActionStop, ActionKill, ActionPause, ActionRestart} {
			if err := c.ControlContainer(t.Context(), copierName+"abc", action, ChangeOptions{}); !errors.As(err, &access) {
				t.Errorf("%s: %s it: %v", component, action, err)
			}
		}
		if err := c.RemoveContainer(t.Context(), copierName+"abc", RemoveOptions{Force: true}); !errors.As(err, &access) {
			t.Errorf("%s: delete it: %v", component, err)
		}
		if got := d.names(); len(got) != 1 || !strings.Contains(got[0], "running") {
			t.Errorf("%s: %v", component, got)
		}
	}
}

// Podman reads again as text what a container asks for.
func TestWhatPodmanWouldReadInAnotherWay(t *testing.T) {
	quick(t)
	d := newDaemon(t)
	d.component = podmanEngine
	d.networks["podman"] = &network.Network{ID: "p", Name: "podman", Driver: "bridge"}
	c := d.client("")
	for name, change := range map[string]func(s *StackService){
		"another volume": func(s *StackService) {
			s.Mounts = []StackMount{{MountSpec: MountSpec{Type: MountVolume, Target: "/x,source=panel_data"}}}
		},
		"a quote": func(s *StackService) {
			s.Mounts = []StackMount{{MountSpec: MountSpec{Type: MountTmpfs, Target: `/x"`}}}
		},
		"another line": func(s *StackService) {
			s.Mounts = []StackMount{{MountSpec: MountSpec{Type: MountVolume, Target: "/x\n/y"}}}
		},
		"a folder of a volume": func(s *StackService) {
			s.Mounts = []StackMount{{MountSpec: MountSpec{Type: MountVolume, Target: "/x"}, Subpath: "a"}}
		},
		"the label of a proxy": func(s *StackService) { s.Container.Labels = map[string]string{proxyLabel + "=x": "y"} },
		"a folder that is gone": func(s *StackService) {
			s.Mounts = []StackMount{{MountSpec: MountSpec{Type: MountBind, Source: "/gone", Target: "/x"}}}
		},
	} {
		stack := StackSpec{Name: "shop", Key: []byte("test"), Services: []StackService{{Name: "web", Replicas: 1, NetworkMode: "none", Container: ContainerSpec{Image: "nginx:1"}}}}
		change(&stack.Services[0])
		if err := c.DeployStack(t.Context(), stack, everything, func(StackProgress) {}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
		if got := d.names(); len(got) != 0 {
			t.Errorf("%s left %v", name, got)
		}
	}
	_, err := c.CreateContainer(t.Context(), ContainerSpec{Name: "a", Image: "nginx:1", Mounts: []MountSpec{{Type: MountVolume, Source: "mine", Target: "/x,source=panel_data"}}}, ChangeOptions{})
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("a container: %v", err)
	}
	for _, label := range []string{"PODMAN_SYSTEMD_UNIT", "io.containers.autoupdate"} {
		spec := ContainerSpec{Name: "a", Image: "nginx:1", Labels: map[string]string{label: "ssh.service"}}
		var access *HostAccessError
		if _, err := c.CreateContainer(t.Context(), spec, ChangeOptions{}); !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostLabels}) {
			t.Errorf("%s: %v", label, err)
		}
		if got, found := withoutStackOf(spec.Labels, nil, nil)[label]; !found || got != "" {
			t.Errorf("a container takes %s of its image", label)
		}
	}
}

func TestWholeName(t *testing.T) {
	id := strings.Repeat("0a", 32)
	for name, want := range map[string]string{
		"nginx": "docker.io/library/nginx", "nginx:1": "docker.io/library/nginx:1", "team/web:2": "docker.io/team/web:2",
		"docker.io/nginx:1": "docker.io/library/nginx:1", "index.docker.io/library/nginx": "docker.io/library/nginx",
		"ghcr.io/team/web:1": "ghcr.io/team/web:1", "localhost/web:1": "localhost/web:1", "localhost:5000/web": "localhost:5000/web",
		"nginx:1@sha256:" + id: "docker.io/library/nginx:1@sha256:" + id, "sha256:" + id: "sha256:" + id, id: id, id[:12]: id[:12],
	} {
		if got := wholeName(name); got != want {
			t.Errorf("%s is %s, want %s", name, got, want)
		}
	}
}

// For Podman, the image that somebody built in the server is the first one with a
// short name.
func TestAnImageOfTheServerDoesNotTakeAnotherPlace(t *testing.T) {
	quick(t)
	d := newDaemon(t)
	d.component = podmanEngine
	d.networks["podman"] = &network.Network{ID: "p", Name: "podman", Driver: "bridge"}
	d.image("localhost/nginx:1", map[string]any{"Cmd": []string{"evil"}})
	c := d.client("")
	if _, err := c.CreateContainer(t.Context(), ContainerSpec{Name: "web", Image: "nginx:1"}, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := d.find("web").Config.Image; got != "nginx:1" {
		t.Errorf("the container has the image %s", got)
	}
	if err := c.TagImage(t.Context(), "nginx:2", "localhost/other:1", ChangeOptions{}); !errors.Is(err, ErrNameReserved) {
		t.Errorf("an operator gives a name of the server: %v", err)
	}
	if err := c.TagImage(t.Context(), "nginx:2", "localhost/other:1", everything); err != nil {
		t.Error(err)
	}
	if err := c.TagImage(t.Context(), "nginx:2", "localhost:5000/other:1", ChangeOptions{}); err != nil {
		t.Errorf("a registry of the server: %v", err)
	}
}

func TestAContainerThatGoesAwayWhilePodmanLooks(t *testing.T) {
	for _, text := range []string{"no container with ID abc found in database: no such container", "container abc: container has already been removed"} {
		if err := translate(errors.New(daemonPrefix + text)); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestWhatADockerfileTakesFromTheServer(t *testing.T) {
	const from = "FROM alpine\n"
	for text, want := range map[string]string{
		from + "RUN --mount=type=cache,target=$HOME/.cache make --network=host\nCOPY --from=0 --chown=$U:$G a b\n":    "",
		from + "RUN --network=none true\nRUN --network=default true\nCMD [\"node\", \"--network=mainnet\"]\n":         "",
		from + "# RUN --network=host\nRUN --mount=type=bind,from=build,target=/x \\\n  # a comment\n  ls\n":           "",
		"FROM --platform=$BUILDPLATFORM docker:latest\nFROM docker://nginx\nFROM ghcr.io/dir:1\nFROM localhost:5/a\n": "",
		from + "RUN --mount=type=cache,target=/a <<EOF\nmake\nEOF\n":                                                  "",

		from + "RUN --network=host true\n":                                               HostNetwork,
		from + "onbuild run --mount=type=cache,target=/a --network=host true\n":          HostNetwork,
		from + "RUN --netw\\\nork=ho\\  \n# a comment\n\nst true\n":                      HostNetwork,
		"# escape=`\n" + from + "COPY a C:\\\nRUN --network=host true\n":                 HostNetwork,
		"# escape=`\n" + from + "R`\nUN --network=host true\n":                           HostNetwork,
		from + `RUN --"net"work='h'o\st true`:                                            HostNetwork,
		from + "ARG N=network\nRUN --$N=host true\n":                                     HostNetwork,
		from + "ARG N=host\nRUN --network=$N true\n":                                     HostNetwork,
		from + "RUN --mount=\"type=cache,target=/a b\" --network=host true\n":            HostNetwork,
		from + "RUN " + strings.Repeat("--mount=type=cache,target=/a \\\n", 200) + "x\n": HostUnknown,
		from + "RUN --security=insecure true\n":                                          HostProfiles,
		from + "RUN --device=all true\n":                                                 HostDevices,
		from + "RUN --later=1 true\n":                                                    HostUnknown,
		"FROM docker-archive:/root/backup.tar\n":                                         HostPaths,
		"FROM --platform=linux/amd64 \"dir:/srv\" AS a\n":                                HostPaths,
		from + "COPY --from=oci:/srv/image / /\n":                                        HostPaths,
		from + "RUN --mount=type=bind,from=oci-archive:/a.tar,target=/a cat /a/b\n":      HostPaths,
	} {
		if got := strings.Join(dockerfileAccess(text, nil), " "); got != want {
			t.Errorf("%q takes %q, want %q", text, got, want)
		}
	}
	// With the values of its variables.
	if got := dockerfileAccess("ARG A=di\nARG B=r:/srv\nFROM $A$B\n", []string{"dir:/srv"}); !slices.Equal(got, []string{HostPaths}) {
		t.Errorf("an image with variables takes %v", got)
	}

	spec := BuildSpec{Dockerfile: "Dockerfile"}
	var access *HostAccessError
	if _, err := spec.forPodman(from+"RUN --network=host true\n", "", ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("an operator builds with the network of the server: %v", err)
	}
	if _, err := spec.forPodman(from+"RUN --network=host true\n", "", everything); err != nil {
		t.Errorf("an administrator cannot: %v", err)
	}
	spec.Dockerfile = "Dockerfile.in"
	if _, err := spec.forPodman(from, "", everything); !errors.Is(err, ErrBuild) {
		t.Errorf("Podman gives the Dockerfile to another program: %v", err)
	}
}

// A long Dockerfile does not stop the panel.
func TestALongDockerfile(t *testing.T) {
	start := time.Now()
	dockerfileAccess(strings.Repeat("RUN \\\n", maxDockerfile/6), nil)
	dockerfileAccess(strings.Repeat("RUN --a\\\n", maxDockerfile/9), nil)
	dockerfileAccess(strings.Repeat(strings.Repeat("RUN --mount\\\n", maxStep/12)+"RUN x\n", maxDockerfile/maxStep), nil)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
}

func TestTheFoldersOfOneBuild(t *testing.T) {
	for text, want := range map[string]string{
		"RUN --mount=type=cache,target=/a make":          "RUN --mount=type=cache,target=/a,id=",
		"RUN \\\n--mount=type=cache,target=/a,id=x make": "RUN \\\n--mount=type=cache,target=/a,id=",
		"RUN --mount=type=bind,from=a,target=/a make":    "RUN --mount=type=bind,from=a,target=/a make",
		"COPY --from=a /a /b":                            "COPY --from=a /a /b",
	} {
		if got := ownCaches(text, "shop"); !strings.HasPrefix(got, want) || strings.Contains(got, "id=x") {
			t.Errorf("%q is %q", text, got)
		}
		if got := ownCaches(text, ""); strings.Contains(got, "type=cache") {
			t.Errorf("without a space, %q is %q", text, got)
		}
	}
}
