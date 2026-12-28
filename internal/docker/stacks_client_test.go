package docker

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

// shop is a stack with an application, its database and something apart.
func shop() StackSpec {
	connected := func(name string) []StackConnection {
		return []StackConnection{{Network: "shop_default", Aliases: []string{name}}}
	}
	return StackSpec{
		Name: "shop", Key: []byte("a key"),
		Services: []StackService{
			{Name: "cron", Replicas: 1, Container: ContainerSpec{Image: "nginx:1"}, Networks: connected("cron")},
			{Name: "db", Replicas: 1, Container: ContainerSpec{Image: "nginx:1", Env: []EnvVar{{"PASSWORD", "word"}}}, Networks: connected("db"),
				Mounts: []StackMount{{MountSpec: MountSpec{Type: MountVolume, Source: "shop_data", Target: "/data"}}}},
			{Name: "web", Replicas: 1, Container: ContainerSpec{Image: "nginx:1"}, Networks: connected("web"),
				DependsOn: []StackDependency{{Service: "db", Condition: WaitStarted}}},
		},
		Networks: []StackNetwork{{Key: "default", NetworkSpec: NetworkSpec{Name: "shop_default"}}},
		Volumes:  []StackVolume{{Key: "data", VolumeSpec: VolumeSpec{Name: "shop_data"}}},
	}
}

// progress remembers the steps of a deployment, as "web created".
type progress struct {
	mu    sync.Mutex
	steps []string
}

func (p *progress) report(step StackProgress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.steps = append(p.steps, step.Service+" "+step.Step)
}

// last returns the last step of each service.
func (p *progress) last() map[string]string {
	out := map[string]string{}
	for _, step := range p.steps {
		service, name, _ := strings.Cut(step, " ")
		out[service] = name
	}
	return out
}

func deploy(t *testing.T, c *Client, spec StackSpec, options ChangeOptions) (map[string]string, error) {
	t.Helper()
	var p progress
	err := c.DeployStack(context.Background(), spec, options, p.report)
	return p.last(), err
}

// ready deploys the stack and forgets the steps, for a test that starts from
// there.
func (d *daemon) ready(c *Client, spec StackSpec) {
	d.t.Helper()
	if steps, err := deploy(d.t, c, spec, everything); err != nil {
		d.t.Fatalf("the first deployment failed: %v (%v)", err, steps)
	}
	d.steps = nil
}

func impatient(t *testing.T) {
	quick(t)
	old := []time.Duration{restartPatience, healthyLimit, completedLimit}
	restartPatience, healthyLimit, completedLimit = 300*time.Millisecond, 300*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { restartPatience, healthyLimit, completedLimit = old[0], old[1], old[2] })
}

func TestDeployAStack(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	d.add("other", "nginx:1", nil)
	c := d.client("")
	spec := shop()
	spec.Services[1].Files = []StackFile{{Path: "/run/secrets/key", Content: "word", UID: 7, GID: 8, Mode: 0o400}}

	plan, err := c.CheckStack(context.Background(), spec, ChangeOptions{})
	if err != nil || len(plan.Removed)+len(plan.Missing) != 0 || len(d.steps) != 0 {
		t.Fatalf("check: %+v, %v, steps %q", plan, err, d.steps)
	}
	steps, err := deploy(t, c, spec, ChangeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cron", "db", "web"} {
		if steps[name] != StepCreated {
			t.Errorf("%s ended as %q", name, steps[name])
		}
	}
	if want := []string{"other running nginx:1", "shop-cron-1 running nginx:1", "shop-db-1 running nginx:1", "shop-web-1 running nginx:1"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers %q", d.names())
	}
	at := func(step string) int { return slices.Index(d.steps, step) }
	if at("create network shop_default") != 0 || at("create volume shop_data") != 1 ||
		at("put shop-db-1") > at("start shop-db-1") || at("start shop-db-1") > at("create shop-web-1") {
		t.Errorf("steps %q", d.steps)
	}
	if got := d.files["shop-db-1 /run/secrets/key"]; got != "word 400 7:8" {
		t.Errorf("file %q", got)
	}

	web, db := d.find("shop-web-1"), d.find("shop-db-1")
	labels := web.Config.Labels
	if labels[composeProject] != "shop" || labels[composeService] != "web" || labels[composeNumber] != "1" || labels[composeOneOff] != "False" ||
		labels[composeDependsOn] != "db:service_started:false" || labels[composeImage] != "sha256:nginx:1" || len(labels[composeHash]) != 64 {
		t.Errorf("labels %v", labels)
	}
	if endpoint := web.NetworkSettings.Networks["shop_default"]; endpoint == nil || !slices.Equal(endpoint.Aliases, []string{"web"}) {
		t.Errorf("networks %+v", web.NetworkSettings.Networks)
	}
	if len(db.HostConfig.Mounts) != 1 || db.HostConfig.Mounts[0].Source != "shop_data" {
		t.Errorf("mounts %+v", db.HostConfig.Mounts)
	}
	if d.networks["shop_default"].Labels[composeNetworkKey] != "default" || d.networks["shop_default"].Labels[composeProject] != "shop" {
		t.Errorf("network %+v", d.networks["shop_default"])
	}

	// The second time there is nothing to do.
	d.steps = nil
	steps, err = deploy(t, c, spec, ChangeOptions{})
	if err != nil || len(d.steps) != 0 || steps["web"] != StepUnchanged || steps["db"] != StepUnchanged {
		t.Errorf("again: %v, steps %q, %v", err, d.steps, steps)
	}
}

func TestAnUpdateOnlyReplacesWhatChanged(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	c := d.client("")
	spec := shop()
	d.ready(c, spec)
	db := d.find("shop-db-1").ID

	spec.Services[2].Container.Image = "nginx:2"
	steps, err := deploy(t, c, spec, ChangeOptions{})
	if err != nil || steps["web"] != StepReplaced || steps["db"] != StepUnchanged || steps["cron"] != StepUnchanged {
		t.Fatalf("%v, %v", err, steps)
	}
	if want := []string{"shop-cron-1 running nginx:1", "shop-db-1 running nginx:1", "shop-web-1 running nginx:2"}; !slices.Equal(d.names(), want) || d.find("shop-db-1").ID != db {
		t.Errorf("containers %q", d.names())
	}

	// The same name, and another image behind it.
	d.images["nginx:2"]["Id"] = "sha256:newer"
	d.images["sha256:newer"] = d.images["nginx:2"]
	if steps, err = deploy(t, c, spec, ChangeOptions{}); err != nil || steps["web"] != StepReplaced || steps["db"] != StepUnchanged {
		t.Errorf("a newer image: %v, %v", err, steps)
	}
	// A container that somebody stopped starts again.
	d.find("shop-db-1").State = &container.State{Status: container.StateExited}
	d.steps = nil
	if steps, err = deploy(t, c, spec, ChangeOptions{}); err != nil || steps["db"] != StepUnchanged || !slices.Equal(d.steps, []string{"start shop-db-1"}) {
		t.Errorf("a stopped container: %v, %v, steps %q", err, steps, d.steps)
	}
	// One that never started can be without its files, and is made again.
	d.find("shop-db-1").State = &container.State{Status: container.StateCreated}
	if steps, err = deploy(t, c, spec, ChangeOptions{}); err != nil || steps["db"] != StepReplaced {
		t.Errorf("a container that never started: %v, %v", err, steps)
	}
	// One that somebody took out of its network is made again.
	delete(d.find("shop-db-1").NetworkSettings.Networks, "shop_default")
	if steps, err = deploy(t, c, spec, ChangeOptions{}); err != nil || steps["db"] != StepReplaced {
		t.Errorf("a container without its network: %v, %v", err, steps)
	}
	// And all of them when somebody asks.
	if steps, err = deploy(t, c, spec, ChangeOptions{Recreate: true}); err != nil || steps["db"] != StepReplaced || steps["cron"] != StepReplaced {
		t.Errorf("everything again: %v, %v", err, steps)
	}
}

func TestADeploymentThatFailsBringsBackThePreviousContainer(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	d.image("nginx:broken", map[string]any{})
	d.exits["nginx:broken"] = 3
	d.logs = frame(2, "2026-12-27T10:00:01Z no configuration file\n")
	c := d.client("")
	spec := shop()
	d.ready(c, spec)
	db, web := d.find("shop-db-1").ID, d.find("shop-web-1").ID

	// The database does not start. What needs it stays as it was, and what
	// does not is updated.
	spec.Services[0].Container.Image, spec.Services[1].Container.Image, spec.Services[2].Container.Image = "nginx:2", "nginx:broken", "nginx:2"
	steps, err := deploy(t, c, spec, ChangeOptions{})
	var service *ServiceError
	var start *StartError
	if !errors.As(err, &service) || service.Service != "db" || !service.Restored || !errors.As(err, &start) || start.ExitCode != 3 || start.Output != "no configuration file" {
		t.Fatalf("error %v", err)
	}
	if want := []string{"shop-cron-1 running nginx:2", "shop-db-1 running nginx:1", "shop-web-1 running nginx:1"}; !slices.Equal(d.names(), want) ||
		d.find("shop-db-1").ID != db || d.find("shop-web-1").ID != web {
		t.Errorf("containers %q", d.names())
	}
	if steps["db"] != StepFailed || steps["web"] != StepWaiting || steps["cron"] != StepReplaced {
		t.Errorf("steps %v", steps)
	}

	// If the previous one does not come back either, it says so.
	d.fail["start shop-db-1"] = failure{http.StatusInternalServerError, "no space left on device"}
	_, err = deploy(t, c, spec, ChangeOptions{})
	var lost *RollbackError
	if !errors.As(err, &service) || service.Restored || !errors.As(err, &lost) {
		t.Errorf("error %v", err)
	}
}

func TestTheFirstDeploymentLeavesWhatDoesNotStart(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	d.exits["nginx:2"] = 1
	c := d.client("")
	spec := shop()
	spec.Services[2].Container.Image = "nginx:2"
	_, err := deploy(t, c, spec, ChangeOptions{})
	var service *ServiceError
	if !errors.As(err, &service) || service.Service != "web" || service.Restored {
		t.Errorf("error %v", err)
	}
	// So a person can read its log.
	if want := []string{"shop-cron-1 running nginx:1", "shop-db-1 running nginx:1", "shop-web-1 exited nginx:2"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers %q", d.names())
	}
	// The correction takes its place.
	spec.Services[2].Container.Image = "nginx:1"
	if steps, err := deploy(t, c, spec, ChangeOptions{}); err != nil || steps["web"] != StepReplaced {
		t.Errorf("the correction: %v, %v", err, steps)
	}
}

func TestAContainerThatNeedsSomeTries(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	d.loops["nginx:2"] = 3
	c := d.client("")
	spec := shop()
	spec.Services[2].Container.Image, spec.Services[2].Container.RestartPolicy = "nginx:2", RestartAlways
	if _, err := deploy(t, c, spec, ChangeOptions{}); err != nil {
		t.Errorf("it stays up after some tries: %v", err)
	}

	d.loops["nginx:2"] = 1 << 30
	spec.Services[2].Container.User = "somebody"
	_, err := deploy(t, c, spec, ChangeOptions{})
	var service *ServiceError
	var start *StartError
	if !errors.As(err, &service) || !service.Restored || !errors.As(err, &start) {
		t.Errorf("it never stays up: %v", err)
	}
}

func TestTheConditionsOfADependency(t *testing.T) {
	impatient(t)
	healthy := func(spec StackSpec) StackSpec {
		spec.Services[1].Health = &HealthCheck{Test: []string{"CMD", "check"}}
		spec.Services[2].DependsOn[0].Condition = WaitHealthy
		return spec
	}

	d := newDaemon(t)
	d.health["nginx:1"] = []container.HealthStatus{container.Starting, container.Starting, container.Healthy}
	c := d.client("")
	spec := healthy(shop())
	if steps, err := deploy(t, c, spec, ChangeOptions{}); err != nil || steps["web"] != StepCreated {
		t.Fatalf("a database that gets ready: %v, %v", err, steps)
	}
	// The new database is not well. The one of before comes back, and the
	// application does not change.
	d.health["nginx:2"] = []container.HealthStatus{container.Starting, container.Unhealthy}
	spec.Services[1].Container.Image, spec.Services[2].Container.Image = "nginx:2", "nginx:2"
	_, err := deploy(t, c, spec, ChangeOptions{})
	var service *ServiceError
	var dependency *DependencyError
	if !errors.As(err, &service) || !service.Restored || !errors.As(err, &dependency) || dependency.Problem != DependencyUnhealthy || dependency.Output != "the check says unhealthy" {
		t.Errorf("a database that is not well: %v", err)
	}
	if want := []string{"shop-cron-1 running nginx:1", "shop-db-1 running nginx:1", "shop-web-1 running nginx:1"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers %q", d.names())
	}
	d.health["nginx:2"] = []container.HealthStatus{container.Starting}
	if _, err = deploy(t, c, spec, ChangeOptions{}); !errors.As(err, &dependency) || dependency.Problem != DependencySlow {
		t.Errorf("a database that never says: %v", err)
	}
	// The application can start without it.
	spec.Services[2].DependsOn[0].Optional = true
	if steps, err := deploy(t, c, spec, ChangeOptions{}); err != nil || steps["web"] != StepReplaced {
		t.Errorf("a database that is optional: %v, %v", err, steps)
	}

	// Nobody can say whether it works. The panel knows it before it starts.
	d = newDaemon(t)
	c = d.client("")
	spec = healthy(shop())
	spec.Services[1].Health = nil
	if _, err := c.CheckStack(context.Background(), spec, ChangeOptions{}); !errors.As(err, &dependency) || dependency.Problem != DependencyNoHealthCheck {
		t.Errorf("a database without a health check: %v", err)
	}
	spec.Services[1].Replicas = 0
	if _, err := c.CheckStack(context.Background(), spec, ChangeOptions{}); !errors.As(err, &dependency) || dependency.Problem != DependencyStopped {
		t.Errorf("a database without containers: %v", err)
	}
}

func TestAServiceThatEnds(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	d.image("nginx:job", map[string]any{})
	d.exits["nginx:job"] = 0
	c := d.client("")
	spec := shop()
	spec.Services[1].Container.Image = "nginx:job"
	spec.Services[2].DependsOn[0].Condition = WaitCompleted
	if steps, err := deploy(t, c, spec, ChangeOptions{}); err != nil || steps["web"] != StepCreated {
		t.Fatalf("%v, %v", err, steps)
	}
	// It did its work: neither an update nor starting the stack repeat it.
	d.steps = nil
	if _, err := deploy(t, c, spec, ChangeOptions{}); err != nil || len(d.steps) != 0 {
		t.Errorf("again: %v, steps %q", err, d.steps)
	}
	if err := c.ControlStack(context.Background(), "shop", ActionStart, ChangeOptions{}); err != nil || len(d.steps) != 0 {
		t.Errorf("start: %v, steps %q", err, d.steps)
	}
	// If it fails, what needs it does not start.
	d.exits["nginx:job"] = 2
	spec.Services[1].Container.User, spec.Services[2].Container.User = "x", "x"
	steps, err := deploy(t, c, spec, ChangeOptions{})
	var start *StartError
	if !errors.As(err, &start) || start.ExitCode != 2 || steps["web"] != StepWaiting {
		t.Errorf("a job that fails: %v, %v", err, steps)
	}
}

func TestAServiceThatSharesTheNetworkOfAnother(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	c := d.client("")
	spec := shop()
	spec.Services[2].NetworkMode, spec.Services[2].PIDMode, spec.Services[2].Networks = "service:db", "service:db", nil
	d.ready(c, spec)
	web, db := d.find("shop-web-1"), d.find("shop-db-1")
	if string(web.HostConfig.NetworkMode) != "container:"+db.ID || string(web.HostConfig.PidMode) != "container:"+db.ID {
		t.Errorf("it shares %q and %q", web.HostConfig.NetworkMode, web.HostConfig.PidMode)
	}
	if steps, err := deploy(t, c, spec, ChangeOptions{}); err != nil || steps["web"] != StepUnchanged {
		t.Errorf("again: %v, %v", err, steps)
	}
	// With another database, it needs another container.
	spec.Services[1].Container.Image = "nginx:2"
	if steps, err := deploy(t, c, spec, ChangeOptions{}); err != nil || steps["db"] != StepReplaced || steps["web"] != StepReplaced {
		t.Errorf("another database: %v, %v", err, steps)
	}
	if web, db := d.find("shop-web-1"), d.find("shop-db-1"); string(web.HostConfig.NetworkMode) != "container:"+db.ID {
		t.Errorf("it shares %q", web.HostConfig.NetworkMode)
	}
}

func TestAServiceThatRestartsWithAnother(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	c := d.client("")
	spec := shop()
	spec.Services[2].DependsOn[0].Restart = true
	d.ready(c, spec)
	spec.Services[1].Container.Image = "nginx:2"
	steps, err := deploy(t, c, spec, ChangeOptions{})
	if err != nil || steps["web"] != StepUnchanged || !slices.Contains(d.steps, "restart shop-web-1") {
		t.Errorf("%v, %v, steps %q", err, steps, d.steps)
	}
}

func TestServicesThatAStackDoesNotHaveAnymore(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	c := d.client("")
	spec := shop()
	spec.Services[0].Replicas = 3
	spec.Networks = append(spec.Networks, StackNetwork{Key: "back", NetworkSpec: NetworkSpec{Name: "shop_back"}})
	d.ready(c, spec)
	if len(d.names()) != 5 {
		t.Fatalf("containers %q", d.names())
	}

	// The new service wants the name of the one that goes.
	smaller := shop()
	smaller.Services[1].Name, smaller.Services[2].DependsOn[0].Service = "database", "database"
	smaller.Services[1].Container.Name = "shop-db-1"
	plan, err := c.CheckStack(context.Background(), smaller, ChangeOptions{})
	if err != nil || !slices.Equal(plan.Removed, []string{"db"}) || len(d.steps) != 0 {
		t.Fatalf("check: %+v, %v, steps %q", plan, err, d.steps)
	}

	// If something fails, they come back.
	d.fail["create shop-db-1"] = failure{http.StatusBadRequest, "invalid mount config"}
	if _, err := deploy(t, c, smaller, ChangeOptions{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("error %v", err)
	}
	if want := []string{"shop-cron-1 running nginx:1", "shop-cron-2 running nginx:1", "shop-cron-3 running nginx:1", "shop-db-1 running nginx:1", "shop-web-1 running nginx:1"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers %q", d.names())
	}
	delete(d.fail, "create shop-db-1")

	d.steps = nil
	steps, err := deploy(t, c, smaller, ChangeOptions{})
	if err != nil || steps["db"] != StepRemoved || steps["database"] != StepCreated {
		t.Fatalf("%v, %v", err, steps)
	}
	if want := []string{"shop-cron-1 running nginx:1", "shop-db-1 running nginx:1", "shop-web-1 running nginx:1"}; !slices.Equal(d.names(), want) {
		t.Errorf("containers %q", d.names())
	}
	if d.networks["shop_back"] != nil || d.networks["shop_default"] == nil || d.volumes["shop_data"] == nil {
		t.Errorf("networks %v, volumes %v", d.networks, d.volumes)
	}
}

func TestTheDataWithoutANameStays(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	d.image("nginx:1", map[string]any{"Volumes": map[string]any{"/cache": map[string]any{}}})
	c := d.client("")
	spec := shop()
	spec.Services[2].Mounts = []StackMount{{MountSpec: MountSpec{Type: MountVolume, Target: "/uploads"}}}
	d.ready(c, spec)
	cache, uploads, named := strings.Repeat("a", 64), strings.Repeat("b", 64), "shop_data"
	d.find("shop-web-1").Mounts = []container.MountPoint{
		{Type: mount.TypeVolume, Name: cache, Destination: "/cache"}, {Type: mount.TypeVolume, Name: uploads, Destination: "/uploads"},
		{Type: mount.TypeVolume, Name: named, Destination: "/old"},
	}
	spec.Services[2].Container.User = "x"
	if _, err := deploy(t, c, spec, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range d.find("shop-web-1").HostConfig.Mounts {
		got = append(got, m.Source[:1]+" "+m.Target)
	}
	if !slices.Equal(got, []string{"b /uploads", "a /cache"}) {
		t.Errorf("mounts %q", got)
	}
}

// What the panel can know before is an error before anything changes.
func TestADeploymentThatCannotWork(t *testing.T) {
	impatient(t)
	labelled := func(project string) map[string]string { return map[string]string{composeProject: project} }
	for name, tc := range map[string]struct {
		setup func(d *daemon)
		spec  func(s *StackSpec)
		want  error
	}{
		"another container has the name": {func(d *daemon) { d.add("shop-web-1", "nginx:1", nil) }, nil, ErrNameTaken},
		"two services have the name": {nil, func(s *StackSpec) {
			s.Services[0].Container.Name, s.Services[1].Container.Name = "one", "one"
		}, ErrNameTaken},
		"another one has the network": {func(d *daemon) {
			d.networks["shop_default"] = &network.Network{ID: "n", Name: "shop_default", Driver: "bridge"}
		}, nil, ErrNameTaken},
		"another one has the volume": {func(d *daemon) {
			d.volumes["shop_data"] = map[string]any{"Name": "shop_data", "Driver": "local", "Labels": labelled("other")}
		}, nil, ErrNameTaken},
		"the network is another one": {func(d *daemon) {
			d.networks["shop_default"] = &network.Network{ID: "n", Name: "shop_default", Driver: "bridge", Internal: true, Labels: labelled("shop")}
		}, nil, ErrResourceChanged},
		"the volume is another one": {func(d *daemon) {
			d.volumes["shop_data"] = map[string]any{"Name": "shop_data", "Driver": "local", "Options": map[string]string{"size": "1m"}, "Labels": labelled("shop")}
		}, nil, ErrResourceChanged},
		"the network does not exist": {nil, func(s *StackSpec) { s.Networks[0].External = true }, ErrResourceMissing},
		"the volume does not exist":  {nil, func(s *StackSpec) { s.Volumes[0].External = true }, ErrResourceMissing},
		"the network of a service does not exist": {nil, func(s *StackSpec) {
			s.Services[0].NetworkMode, s.Services[0].Networks = "nowhere", nil
		}, ErrResourceMissing},
		"the image is not there": {nil, func(s *StackSpec) { s.Services[0].Container.Image = "nginx:9" }, ErrImageMissing},
		"they wait for each other": {nil, func(s *StackSpec) {
			s.Services[1].DependsOn = []StackDependency{{Service: "web", Condition: WaitStarted}}
		}, ErrInvalid},
		"it needs a service that is not there": {nil, func(s *StackSpec) { s.Services[2].DependsOn[0].Service = "x" }, ErrInvalid},
		"it has no name":                       {nil, func(s *StackSpec) { s.Name = "" }, ErrInvalid},
		"it has no key":                        {nil, func(s *StackSpec) { s.Key = nil }, ErrInvalid},
	} {
		d := newDaemon(t)
		if tc.setup != nil {
			tc.setup(d)
		}
		spec := shop()
		if tc.spec != nil {
			tc.spec(&spec)
		}
		c := d.client("")
		if _, err := deploy(t, c, spec, everything); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
		if len(d.steps) != 0 {
			t.Errorf("%s: something changed: %q", name, d.steps)
		}
		plan, err := c.CheckStack(context.Background(), spec, everything)
		if tc.want == ErrImageMissing {
			if err != nil || !slices.Equal(plan.Missing, []string{"nginx:9"}) {
				t.Errorf("%s: check: %+v, %v", name, plan, err)
			}
		} else if !errors.Is(err, tc.want) {
			t.Errorf("%s: check: %v", name, err)
		}
	}
}

// Whoever cannot give a container access to the server cannot do it with a
// stack either, whatever the way is.
func TestAStackWithAccessToTheServer(t *testing.T) {
	impatient(t)
	set := func(change func(s *StackService)) func(*StackSpec) {
		return func(spec *StackSpec) { change(&spec.Services[2]) }
	}
	bind := func(m *StackMount) { m.Type, m.Source, m.Target = MountBind, "/", "/host" }
	for name, tc := range map[string]struct {
		change func(*StackSpec)
		reason string
	}{
		"privileged":    {set(func(s *StackService) { s.Container.Privileged = true }), HostPrivileged},
		"a capability":  {set(func(s *StackService) { s.Container.CapAdd = []string{"SYS_ADMIN"} }), HostCapabilities},
		"a device":      {set(func(s *StackService) { s.Container.Devices = []DeviceSpec{{HostPath: "/dev/sda"}} }), HostDevices},
		"a path":        {set(func(s *StackService) { s.Mounts = make([]StackMount, 1); bind(&s.Mounts[0]) }), HostPaths},
		"the network":   {set(func(s *StackService) { s.NetworkMode, s.Networks = "host", nil }), HostNetwork},
		"the processes": {set(func(s *StackService) { s.PIDMode = "host" }), HostPID},
		"the memory":    {set(func(s *StackService) { s.IPCMode = "host" }), HostIPC},
		"the name":      {set(func(s *StackService) { s.UTSMode = "host" }), HostUTS},
		"the users":     {set(func(s *StackService) { s.UsersMode = "host" }), HostUsers},
		"the cgroups":   {set(func(s *StackService) { s.CgroupMode = "host" }), HostCgroups},
		"a profile":     {set(func(s *StackService) { s.Security = []string{"seccomp=unconfined"} }), HostProfiles},
		"the network of a container of the server":               {set(func(s *StackService) { s.NetworkMode, s.Networks = "container:agent", nil }), HostNetwork},
		"the processes of a container with a path of the server": {set(func(s *StackService) { s.PIDMode = "container:backup" }), HostProcesses},
		"the memory of a container with a path of the server":    {set(func(s *StackService) { s.IPCMode = "container:backup" }), HostProcesses},
		"the processes of nobody":                                {set(func(s *StackService) { s.PIDMode = "container:gone" }), HostUnknown},
		"a network that exists and is of the server": {func(s *StackSpec) {
			s.Networks[0] = StackNetwork{Key: "default", External: true, NetworkSpec: NetworkSpec{Name: "host"}}
			for i := range s.Services {
				s.Services[i].Networks[0].Network = "host"
			}
		}, HostNetwork},
		"the volume of the panel": {func(s *StackSpec) {
			s.Volumes[0].External, s.Volumes[0].Name = true, "panel_data"
			s.Services[1].Mounts[0].Source = "panel_data"
		}, HostPanel},
		"a volume of a container of the server": {func(s *StackSpec) {
			s.Volumes[0].External, s.Volumes[0].Name = true, "agent_data"
			s.Services[1].Mounts[0].Source = "agent_data"
		}, HostShared},
		"a volume that is a path": {func(s *StackSpec) {
			s.Volumes[0].VolumeSpec.Options = map[string]string{"type": "none", "o": "bind", "device": "/"}
		}, HostVolume},
		"a network with another driver": {func(s *StackSpec) { s.Networks[0].Driver = "macvlan" }, HostNetwork},
		"a network with its range":      {func(s *StackSpec) { s.Networks[0].Subnets = []Subnet{{Range: "10.9.0.0/16"}} }, HostRange},
		"a network with the card of another": {func(s *StackSpec) {
			s.Networks[0].Options = map[string]string{"com.docker.network.bridge.name": "br0"}
		}, HostNetwork},
	} {
		d := newDaemon(t)
		d.networks["host"] = &network.Network{ID: "h", Name: "host", Driver: "host"}
		d.volumes["panel_data"] = map[string]any{"Name": "panel_data", "Driver": "local"}
		d.volumes["agent_data"] = map[string]any{"Name": "agent_data", "Driver": "local"}
		volume := func(name string) []container.MountPoint {
			return []container.MountPoint{{Type: mount.TypeVolume, Name: name, Destination: "/data"}}
		}
		panel := d.add("panel", "nginx:1", func(c *container.InspectResponse) { c.Mounts = volume("panel_data") })
		d.add("agent", "nginx:1", func(c *container.InspectResponse) {
			c.HostConfig.NetworkMode = "host"
			c.HostConfig.Binds, c.Mounts = []string{"agent_data:/data"}, volume("agent_data")
		})
		d.add("backup", "nginx:1", func(c *container.InspectResponse) { c.HostConfig.Binds = []string{"/srv:/srv:ro"} })
		spec := shop()
		tc.change(&spec)
		c := d.client(panel)
		_, err := c.CheckStack(context.Background(), spec, ChangeOptions{})
		_, err2 := deploy(t, c, spec, ChangeOptions{})
		for _, err := range []error{err, err2} {
			var access *HostAccessError
			if !errors.As(err, &access) || !slices.Contains(access.Reasons, tc.reason) {
				t.Errorf("%s: %v, want a refusal because of %s", name, err, tc.reason)
			}
		}
		// Whoever can do it knows what the text asks for.
		plan, err := c.CheckStack(context.Background(), spec, everything)
		if err != nil || !slices.ContainsFunc(plan.Access, func(a StackAccess) bool { return a.Name != "" && slices.Contains(a.Reasons, tc.reason) }) {
			t.Errorf("%s: the plan of an administrator says %+v, %v", name, plan.Access, err)
		}
		if len(d.steps) != 0 {
			t.Errorf("%s: something changed: %q", name, d.steps)
		}
	}
	safe := newDaemon(t)
	if plan, err := safe.client("").CheckStack(context.Background(), shop(), everything); err != nil || len(plan.Access) != 0 {
		t.Errorf("a stack without access: %+v, %v", plan.Access, err)
	}

	// It cannot replace a container that has that access either.
	d := newDaemon(t)
	c := d.client("")
	spec := shop()
	spec.Services[2].Container.Privileged = true
	d.ready(c, spec)
	var access *HostAccessError
	if _, err := deploy(t, c, shop(), ChangeOptions{}); !errors.As(err, &access) || len(d.steps) != 0 {
		t.Errorf("replace a container with access: %v, steps %q", err, d.steps)
	}
}

func TestTheStackOfThePanel(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	panel := d.add("opendeploy", "nginx:1", func(c *container.InspectResponse) {
		c.Config.Labels = map[string]string{composeProject: "shop", composeService: "opendeploy"}
	})
	c := d.client(panel)
	ctx := context.Background()
	_, check := c.CheckStack(ctx, shop(), everything)
	_, deployed := deploy(t, c, shop(), everything)
	for name, err := range map[string]error{
		"check": check, "deploy": deployed, "stop": c.ControlStack(ctx, "shop", ActionStop, ChangeOptions{}), "delete": c.RemoveStack(ctx, "shop", true, ChangeOptions{}),
	} {
		if !errors.Is(err, ErrSelf) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(d.steps) != 0 {
		t.Errorf("something changed: %q", d.steps)
	}
}

func TestControlAStack(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	c := d.client("")
	ctx := context.Background()
	d.ready(c, shop())
	d.add("shop-web-run-1", "nginx:1", func(c *container.InspectResponse) {
		c.Config.Labels = map[string]string{composeProject: "shop", composeService: "web", composeOneOff: "True"}
	})
	before := func(first, second string) {
		t.Helper()
		if a, b := slices.Index(d.steps, first), slices.Index(d.steps, second); a < 0 || b < 0 || a > b {
			t.Errorf("%q does not go before %q: %q", first, second, d.steps)
		}
		if slices.ContainsFunc(d.steps, func(s string) bool { return strings.Contains(s, "run") }) {
			t.Errorf("it touched what somebody runs apart: %q", d.steps)
		}
		d.steps = nil
	}
	if err := c.ControlStack(ctx, "shop", ActionStop, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	before("stop shop-web-1", "stop shop-db-1")
	if err := c.ControlStack(ctx, "shop", ActionStart, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	before("start shop-db-1", "start shop-web-1")
	if err := c.ControlStack(ctx, "shop", ActionRestart, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	before("restart shop-db-1", "restart shop-web-1")

	d.fail["stop shop-db-1"] = failure{http.StatusInternalServerError, "cannot stop container"}
	var service *ServiceError
	if err := c.ControlStack(ctx, "shop", ActionStop, ChangeOptions{}); !errors.As(err, &service) || service.Service != "db" {
		t.Errorf("error %v", err)
	}
	if err := c.ControlStack(ctx, "nothing", ActionStop, ChangeOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a stack that does not exist: %v", err)
	}
	if err := c.ControlStack(ctx, "shop", ActionKill, ChangeOptions{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("another action: %v", err)
	}
}

func TestRemoveAStack(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	other := d.add("other", "nginx:1", func(c *container.InspectResponse) {
		c.NetworkSettings.Networks["shop_default"] = &network.EndpointSettings{}
	})
	d.volumes["precious"] = map[string]any{"Name": "precious", "Driver": "local"}
	c := d.client("")
	ctx := context.Background()
	d.ready(c, shop())
	// Two that look the same, and only one has no name.
	unnamed, named := strings.Repeat("a", 64), strings.Repeat("b", 64)
	d.volumes[unnamed] = map[string]any{"Name": unnamed, "Driver": "local", "Labels": map[string]string{anonymousVolume: ""}}
	d.volumes[named] = map[string]any{"Name": named, "Driver": "local"}
	mounts := []container.MountPoint{{Type: mount.TypeVolume, Name: unnamed, Destination: "/a"}, {Type: mount.TypeVolume, Name: named, Destination: "/b"}}
	d.find("shop-db-1").Mounts = mounts

	// Somebody else uses its network. Nothing is deleted.
	var resource *ResourceError
	if err := c.RemoveStack(ctx, "shop", true, ChangeOptions{}); !errors.As(err, &resource) || !errors.Is(err, ErrResourceUsed) || resource.Name != "shop_default" || !slices.Equal(resource.UsedBy, []string{"other"}) || len(d.steps) != 0 {
		t.Errorf("error %v, steps %q", err, d.steps)
	}
	delete(d.containers[other].NetworkSettings.Networks, "shop_default")

	if err := c.RemoveStack(ctx, "shop", false, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.names(), []string{"other running nginx:1"}) || len(d.networks) != 0 || d.volumes["shop_data"] == nil || d.volumes[unnamed] == nil {
		t.Errorf("containers %q, networks %v, volumes %v", d.names(), d.networks, d.volumes)
	}
	d.ready(c, shop())
	d.find("shop-db-1").Mounts = mounts
	// The volumes only go when somebody says so.
	if err := c.RemoveStack(ctx, "shop", true, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if d.volumes["shop_data"] != nil || d.volumes[unnamed] != nil || d.volumes["precious"] == nil || d.volumes[named] == nil {
		t.Errorf("volumes %v", d.volumes)
	}
	// There is nothing left, and that is what somebody wants.
	if err := c.RemoveStack(ctx, "shop", true, ChangeOptions{}); err != nil {
		t.Errorf("again: %v", err)
	}
	if err := c.RemoveStack(ctx, "", true, ChangeOptions{}); !errors.Is(err, ErrInvalid) || len(d.names()) != 1 {
		t.Errorf("without a name: %v", err)
	}
}

// The containers of a stack that have access to the server do not go either,
// whatever the way.
func TestOnlyWhoCanDeletesAStackWithAccessToTheServer(t *testing.T) {
	impatient(t)
	ctx := context.Background()
	privileged := func(service int) StackSpec {
		spec := shop()
		spec.Services[service].Container.Privileged = true
		return spec
	}
	without := func(spec StackSpec, service int) StackSpec {
		name := spec.Services[service].Name
		spec.Services = slices.Delete(spec.Services, service, service+1)
		for i := range spec.Services {
			spec.Services[i].DependsOn = slices.DeleteFunc(spec.Services[i].DependsOn, func(d StackDependency) bool { return d.Service == name })
		}
		return spec
	}
	last := len(shop().Services) - 1
	service := shop().Services[last].Name
	for name, tc := range map[string]struct {
		prepare func(d *daemon)
		do      func(c *Client, options ChangeOptions) error
	}{
		"delete the stack": {nil, func(c *Client, options ChangeOptions) error { return c.RemoveStack(ctx, "shop", false, options) }},
		"deploy it without the service": {nil, func(c *Client, options ChangeOptions) error {
			return c.DeployStack(ctx, without(shop(), last), options, func(StackProgress) {})
		}},
		"deploy it with no containers of the service": {nil, func(c *Client, options ChangeOptions) error {
			spec := shop()
			spec.Services[last].Replicas = 0
			return c.DeployStack(ctx, spec, options, func(StackProgress) {})
		}},
		"stop it, when Docker deletes what stops": {func(d *daemon) {
			d.find("shop-" + service + "-1").HostConfig.AutoRemove = true
		}, func(c *Client, options ChangeOptions) error { return c.ControlStack(ctx, "shop", ActionStop, options) }},
	} {
		d := newDaemon(t)
		c := d.client("")
		d.ready(c, privileged(last))
		if tc.prepare != nil {
			tc.prepare(d)
		}
		before := d.names()
		var access *HostAccessError
		var about *ServiceError
		if err := tc.do(c, ChangeOptions{}); !errors.As(err, &access) || !errors.As(err, &about) || about.Service != service {
			t.Errorf("%s: %v", name, err)
		}
		if len(d.steps) != 0 || !slices.Equal(d.names(), before) {
			t.Errorf("%s: something changed: %q", name, d.steps)
		}
		if err := tc.do(c, everything); err != nil || slices.Equal(d.names(), before) {
			t.Errorf("%s, by an administrator: %v, containers %q", name, err, d.names())
		}
	}

	// The review says it before anybody deploys.
	d := newDaemon(t)
	c := d.client("")
	d.ready(c, privileged(last))
	var access *HostAccessError
	if _, err := c.CheckStack(ctx, without(shop(), last), ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("review a file without the service: %v", err)
	}
	// One that somebody ran only once in the stack counts too.
	d = newDaemon(t)
	c = d.client("")
	d.ready(c, shop())
	d.add("shop-web-run-1", "nginx:1", func(c *container.InspectResponse) {
		c.Config.Labels = map[string]string{composeProject: "shop", composeService: "web", composeOneOff: "True"}
		c.HostConfig.Privileged = true
	})
	if err := c.RemoveStack(ctx, "shop", false, ChangeOptions{}); !errors.As(err, &access) || len(d.steps) != 0 {
		t.Errorf("delete a stack with one that ran apart: %v, steps %q", err, d.steps)
	}
}

func TestOneChangeOfAStackAtATime(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	c := d.client("")
	ctx, cancel := context.WithCancel(context.Background())
	d.health["nginx:1"] = []container.HealthStatus{container.Starting}
	healthyLimit = time.Minute
	spec := shop()
	spec.Services[1].Health = &HealthCheck{Test: []string{"CMD", "check"}}
	spec.Services[2].DependsOn[0].Condition = WaitHealthy

	checking, ended := make(chan struct{}), make(chan error, 1)
	var once sync.Once
	go func() {
		ended <- c.DeployStack(ctx, spec, everything, func(p StackProgress) {
			if p.Service == "db" && p.Step == StepChecking {
				once.Do(func() { close(checking) })
			}
		})
	}()
	<-checking
	for name, err := range map[string]error{
		"deploy": c.DeployStack(ctx, spec, everything, func(StackProgress) {}), "stop": c.ControlStack(ctx, "shop", ActionStop, ChangeOptions{}), "delete": c.RemoveStack(ctx, "shop", false, ChangeOptions{}),
	} {
		if !errors.Is(err, ErrBusy) {
			t.Errorf("%s at the same time: %v", name, err)
		}
	}
	// The panel stops: the wait ends, and nothing else starts.
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the deployment did not end")
	}
	if d.find("shop-web-1") != nil {
		t.Error("the application started")
	}
}

func TestTheFingerprintOfAService(t *testing.T) {
	spec := shop()
	of := func(s StackSpec, change func(*StackService)) string {
		service := s.Services[1]
		if change != nil {
			change(&service)
		}
		return s.fingerprint(service, &container.HostConfig{NetworkMode: "shop_default"})
	}
	base := of(spec, nil)
	zero := 0
	seen := map[string]string{base: "nothing"}
	for name, change := range map[string]func(*StackService){
		"a variable":      func(s *StackService) { s.Container.Env = []EnvVar{{"PASSWORD", "other"}} },
		"a port":          func(s *StackService) { s.Container.Ports = []PublishedPort{{ContainerPort: 1}} },
		"a file":          func(s *StackService) { s.Files = []StackFile{{Path: "/a", Content: "x"}} },
		"another file":    func(s *StackService) { s.Files = []StackFile{{Path: "/a", Content: "y"}} },
		"the time to end": func(s *StackService) { s.StopTimeout = &zero },
		"no entrypoint":   func(s *StackService) { s.Container.Entrypoint = []string{} },
	} {
		got := of(spec, change)
		if other, twice := seen[got]; twice {
			t.Errorf("%s is the same as %s", name, other)
		}
		seen[got] = name
	}
	if got := of(spec, func(s *StackService) { s.Replicas, s.PullPolicy = 9, PullAlways }); got != base {
		t.Error("how to deploy it counts as a change")
	}
	// Without the key, nobody can try passwords until one gives the label.
	other := shop()
	other.Key = []byte("another key")
	if of(other, nil) == base {
		t.Error("the key does not count")
	}
	if got := withoutEmpty(map[string]any{"a": "", "b": []any{}, "c": map[string]any{"d": 0.0}, "e": nil, "f": false}); !reflect.DeepEqual(got, map[string]any{"b": []any{}}) {
		t.Errorf("without the empty values: %#v", got)
	}
}
