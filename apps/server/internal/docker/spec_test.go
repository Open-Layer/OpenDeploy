package docker

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

const (
	oldID       = "1111111111111111111111111111111111111111111111111111111111111111"
	anonymousID = "2222222222222222222222222222222222222222222222222222222222222222"
)

// redis is an image with a default for everything that an image can have.
var redis = imageDefaults{
	entrypoint: []string{"docker-entrypoint.sh"},
	command:    []string{"redis-server"},
	env:        []string{"PATH=/usr/bin", "REDIS_VERSION=8.0"},
	labels:     map[string]string{"maintainer": "redis"},
	workingDir: "/data",
	user:       "redis",
	stopSignal: "SIGTERM",
	volumes:    map[string]struct{}{"/data": {}},
	ports:      map[string]struct{}{"6379/tcp": {}},
	health:     &container.HealthConfig{Test: []string{"CMD", "redis-cli", "ping"}},
}

// existing is a container that somebody made with many options, some of them
// unknown to the panel.
func existing() container.InspectResponse {
	yes := true
	stop := 30
	port := network.MustParsePort
	return container.InspectResponse{
		ID:   oldID,
		Name: "/cache",
		Config: &container.Config{
			Hostname:     oldID[:12],
			Image:        "redis:alpine",
			Entrypoint:   []string{"docker-entrypoint.sh"},
			Cmd:          []string{"redis-server", "--appendonly", "yes"},
			Env:          []string{"PATH=/usr/bin", "REDIS_VERSION=8.0", "MODE=fast", "EMPTY=", "TERM"},
			Labels:       map[string]string{"maintainer": "redis", "team": "core"},
			WorkingDir:   "/data",
			User:         "redis",
			StopSignal:   "SIGTERM",
			StopTimeout:  &stop,
			Volumes:      map[string]struct{}{"/data": {}},
			ExposedPorts: network.PortSet{port("6379/tcp"): {}, port("9121/tcp"): {}, port("7000/udp"): {}},
			Healthcheck:  &container.HealthConfig{Test: []string{"CMD", "redis-cli", "ping"}},
		},
		HostConfig: &container.HostConfig{
			Binds:         []string{"config:/etc/redis:ro,nocopy", "/srv/backup:/backup:rw,rshared"},
			Mounts:        []mount.Mount{{Type: mount.TypeVolume, Source: "extra", Target: "/extra", VolumeOptions: &mount.VolumeOptions{Subpath: "inner"}}},
			Tmpfs:         map[string]string{"/scratch": "size=1m"},
			NetworkMode:   "backend",
			PortBindings:  network.PortMap{port("6379/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "16379"}}, port("7000/udp"): {{HostPort: "7000-7010"}}},
			RestartPolicy: container.RestartPolicy{Name: "unless-stopped"},
			LogConfig:     container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "10m"}},
			Links:         []string{"/db:/cache/database"},
			Sysctls:       map[string]string{"net.core.somaxconn": "1024"},
			ExtraHosts:    []string{"legacy:10.0.0.5"},
			MaskedPaths:   []string{"/proc/kcore"},
			ReadonlyPaths: []string{"/proc/sys"},
			Init:          &yes,
			ConsoleSize:   [2]uint{40, 120},
			CapDrop:       []string{"CAP_NET_RAW"},
			Resources: container.Resources{
				Memory: 256 << 20, MemorySwap: 512 << 20, NanoCPUs: 500_000_000,
				Ulimits: []*container.Ulimit{{Name: "nofile", Soft: 1024, Hard: 2048}},
			},
		},
		Mounts: []container.MountPoint{
			{Type: mount.TypeVolume, Name: "config", Destination: "/etc/redis"},
			{Type: mount.TypeBind, Source: "/srv/backup", Destination: "/backup", RW: true},
			{Type: mount.TypeVolume, Name: "extra", Destination: "/extra", RW: true},
			{Type: mount.TypeVolume, Name: anonymousID, Destination: "/data", RW: true},
		},
		NetworkSettings: &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
			"backend": {
				NetworkID: "net1", Aliases: []string{"cache", "store", oldID[:12]},
				IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: netip.MustParseAddr("172.31.0.9")},
				IPAddress:  netip.MustParseAddr("172.31.0.9"), Gateway: netip.MustParseAddr("172.31.0.1"),
			},
			"metrics": {NetworkID: "net2", IPAddress: netip.MustParseAddr("172.32.0.4"), DriverOpts: map[string]string{"mtu": "1400"}},
		}},
	}
}

func TestDescribeAContainer(t *testing.T) {
	got := baselineOf(existing(), redis).spec
	want := ContainerSpec{
		Name:    "cache",
		Image:   "redis:alpine",
		Command: []string{"redis-server", "--appendonly", "yes"},
		Env:     []EnvVar{{"MODE", "fast"}, {"EMPTY", ""}},
		Labels:  map[string]string{"team": "core"},
		Ports: []PublishedPort{
			{HostIP: "127.0.0.1", HostPort: 16379, ContainerPort: 6379, Protocol: "tcp"},
			{ContainerPort: 7000, Protocol: "udp"},
		},
		Mounts: []MountSpec{
			{Type: "bind", Source: "/srv/backup", Target: "/backup"},
			{Type: "volume", Source: anonymousID, Target: "/data"},
			{Type: "volume", Source: "config", Target: "/etc/redis", ReadOnly: true},
			{Type: "volume", Source: "extra", Target: "/extra"},
			{Type: "tmpfs", Target: "/scratch"},
		},
		Networks:      []string{"backend", "metrics"},
		RestartPolicy: "unless-stopped",
		MemoryBytes:   256 << 20,
		CPUs:          0.5,
		Init:          true,
		CapDrop:       []string{"NET_RAW"},
	}
	if !sameSpec(got, want) {
		t.Errorf("the container is described as\n%+v\nwant\n%+v", got, want)
	}
}

func TestWhatNobodyChangedStaysAsItWas(t *testing.T) {
	c := existing()
	base := baselineOf(c, redis)
	spec := base.spec
	spec.Env = append(slices.Clone(spec.Env), EnvVar{"NEW", "value"})
	plan, err := base.build(normal(spec))
	if err != nil {
		t.Fatal(err)
	}

	// The variables of the image come from the image again, and the one that
	// takes a variable away stays.
	if want := []string{"TERM", "MODE=fast", "EMPTY=", "NEW=value"}; !slices.Equal(plan.config.Env, want) {
		t.Errorf("env = %q, want %q", plan.config.Env, want)
	}
	if plan.config.Hostname != "" {
		t.Errorf("the new container got the name of the old one on the network: %q", plan.config.Hostname)
	}
	if plan.config.Entrypoint != nil || !slices.Equal(plan.config.Cmd, []string{"redis-server", "--appendonly", "yes"}) {
		t.Errorf("entrypoint %q, command %q", plan.config.Entrypoint, plan.config.Cmd)
	}
	if plan.config.Healthcheck != nil || plan.config.User != "" || plan.config.WorkingDir != "" || plan.config.StopSignal != "" {
		t.Errorf("values of the image became values of the container: %+v", plan.config)
	}
	if plan.config.StopTimeout == nil || *plan.config.StopTimeout != 30 {
		t.Error("the time to stop was lost")
	}

	host, before := plan.host, c.HostConfig
	for name, pair := range map[string][2]any{
		// In the order of the places inside the container.
		"binds":          {host.Binds, []string{"/srv/backup:/backup:rw,rshared", "config:/etc/redis:ro,nocopy"}},
		"port bindings":  {host.PortBindings, before.PortBindings},
		"log":            {host.LogConfig, before.LogConfig},
		"sysctls":        {host.Sysctls, before.Sysctls},
		"extra hosts":    {host.ExtraHosts, before.ExtraHosts},
		"tmpfs":          {host.Tmpfs, before.Tmpfs},
		"resources":      {host.Resources, before.Resources},
		"init":           {host.Init, before.Init},
		"cap drop":       {host.CapDrop, before.CapDrop},
		"restart policy": {host.RestartPolicy, before.RestartPolicy},
		"network mode":   {host.NetworkMode, before.NetworkMode},
		"links":          {host.Links, []string{"db:database"}},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("%s = %+v, want %+v", name, pair[0], pair[1])
		}
	}
	// The volume without a name keeps its data in the new container, and the
	// volume with a part of it keeps that option.
	want := []mount.Mount{
		{Type: mount.TypeVolume, Source: anonymousID, Target: "/data"},
		{Type: mount.TypeVolume, Source: "extra", Target: "/extra", VolumeOptions: &mount.VolumeOptions{Subpath: "inner"}},
	}
	if !reflect.DeepEqual(host.Mounts, want) {
		t.Errorf("mounts = %+v, want %+v", host.Mounts, want)
	}
	if len(plan.config.Volumes) != 0 {
		t.Errorf("the new container would create volumes again: %v", plan.config.Volumes)
	}
	// The engine chooses these again.
	if host.MaskedPaths != nil || host.ReadonlyPaths != nil || host.ConsoleSize != [2]uint{} {
		t.Errorf("masked %v, read only %v, console %v", host.MaskedPaths, host.ReadonlyPaths, host.ConsoleSize)
	}
	// The ports that only the image exposes come from the image.
	port := network.MustParsePort
	if want := (network.PortSet{port("9121/tcp"): {}, port("7000/udp"): {}}); !reflect.DeepEqual(plan.config.ExposedPorts, want) {
		t.Errorf("exposed ports = %v, want %v", plan.config.ExposedPorts, want)
	}

	main := plan.main.EndpointsConfig["backend"]
	if len(plan.main.EndpointsConfig) != 1 || main == nil || !slices.Equal(main.Aliases, []string{"cache", "store"}) ||
		main.IPAMConfig == nil || main.IPAMConfig.IPv4Address.String() != "172.31.0.9" || main.IPAddress.IsValid() || main.NetworkID != "" {
		t.Errorf("the connection to the main network is %+v", main)
	}
	if other := plan.others["metrics"]; len(plan.others) != 1 || other == nil || other.DriverOpts["mtu"] != "1400" || other.IPAddress.IsValid() {
		t.Errorf("the connection to the other network is %+v", other)
	}
	// The description that the change started from is not touched.
	if !reflect.DeepEqual(c, existing()) {
		t.Error("building the new container changed the description of the old one")
	}
}

func TestAnotherImageGivesItsOwnDefaults(t *testing.T) {
	base := baselineOf(existing(), redis)
	spec := base.spec
	spec.Image, spec.Command = "valkey:alpine", nil
	plan, err := base.build(normal(spec))
	if err != nil {
		t.Fatal(err)
	}
	if plan.config.Image != "valkey:alpine" || plan.config.Cmd != nil || plan.config.Entrypoint != nil {
		t.Errorf("unexpected configuration: %+v", plan.config)
	}
	if slices.Contains(plan.config.Env, "REDIS_VERSION=8.0") || plan.config.Labels["maintainer"] != "" {
		t.Errorf("the values of the old image follow the container: %v %v", plan.config.Env, plan.config.Labels)
	}
}

func TestAnOwnEntrypointKeepsItsCommand(t *testing.T) {
	// The command is the same as the one of the image, but the image does
	// not give it to a container with another entrypoint.
	config := withoutImage(container.Config{Entrypoint: []string{"tini", "--"}, Cmd: []string{"redis-server"}}, redis)
	if !slices.Equal(config.Entrypoint, []string{"tini", "--"}) || !slices.Equal(config.Cmd, []string{"redis-server"}) {
		t.Errorf("entrypoint %q, command %q", config.Entrypoint, config.Cmd)
	}
}

func TestChangeTheMounts(t *testing.T) {
	base := baselineOf(existing(), redis)
	spec := base.spec
	spec.Mounts = []MountSpec{
		{Type: "volume", Source: "config", Target: "/etc/redis"}, // it was read only
		{Type: "bind", Source: "/srv/backup", Target: "/backup/"},
		{Type: "volume", Source: "fresh", Target: "/fresh"},
		{Type: "tmpfs", Target: "/scratch"},
	}
	plan, err := base.build(normal(spec))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/srv/backup:/backup:rw,rshared"}; !slices.Equal(plan.host.Binds, want) {
		t.Errorf("binds = %q, want %q", plan.host.Binds, want)
	}
	want := []mount.Mount{
		{Type: mount.TypeVolume, Source: "config", Target: "/etc/redis"},
		{Type: mount.TypeVolume, Source: "fresh", Target: "/fresh"},
	}
	if !reflect.DeepEqual(plan.host.Mounts, want) {
		t.Errorf("mounts = %+v, want %+v", plan.host.Mounts, want)
	}
	if !reflect.DeepEqual(plan.host.Tmpfs, map[string]string{"/scratch": "size=1m"}) {
		t.Errorf("tmpfs = %v", plan.host.Tmpfs)
	}
}

func TestWhatDockerAddedDoesNotStay(t *testing.T) {
	c := existing()
	c.HostConfig.PidMode = "host"
	c.HostConfig.SecurityOpt = []string{"no-new-privileges:true", "label=disable"}
	base := baselineOf(c, redis)
	spec := base.spec
	spec.HostPID = false
	plan, err := base.build(normal(spec))
	if err != nil {
		t.Fatal(err)
	}
	if plan.host.PidMode != "" || !slices.Equal(plan.host.SecurityOpt, []string{"no-new-privileges:true"}) {
		t.Errorf("processes %q, security %q", plan.host.PidMode, plan.host.SecurityOpt)
	}
}

func TestChangeThePorts(t *testing.T) {
	base := baselineOf(existing(), redis)
	spec := base.spec
	spec.Ports = []PublishedPort{
		{ContainerPort: 6379, HostPort: 6379},
		{ContainerPort: 6379, HostPort: 6380, HostIP: "::1", Protocol: "tcp"},
		{ContainerPort: 53, Protocol: "udp"},
	}
	plan, err := base.build(normal(spec))
	if err != nil {
		t.Fatal(err)
	}
	port := network.MustParsePort
	want := network.PortMap{
		port("6379/tcp"): {{HostPort: "6379"}, {HostIP: netip.MustParseAddr("::1"), HostPort: "6380"}},
		port("53/udp"):   {{}},
	}
	if !reflect.DeepEqual(plan.host.PortBindings, want) {
		t.Errorf("bindings = %v, want %v", plan.host.PortBindings, want)
	}
	// A port has to be exposed to be published. The one that is not
	// published anymore is gone, and the one that was only exposed stays.
	exposed := network.PortSet{port("6379/tcp"): {}, port("53/udp"): {}, port("9121/tcp"): {}}
	if !reflect.DeepEqual(plan.config.ExposedPorts, exposed) {
		t.Errorf("exposed = %v, want %v", plan.config.ExposedPorts, exposed)
	}

	spec.Ports = []PublishedPort{{ContainerPort: 80, HostIP: "not an address"}}
	if _, err := base.build(normal(spec)); err == nil {
		t.Error("an address that is not one was accepted")
	}
}

func TestChangeTheNetworks(t *testing.T) {
	base := baselineOf(existing(), redis)
	spec := base.spec

	spec.Networks = []string{"metrics", "backend", "public"}
	plan, _ := base.build(normal(spec))
	if plan.host.NetworkMode != "metrics" || plan.main.EndpointsConfig["metrics"].DriverOpts["mtu"] != "1400" {
		t.Errorf("mode %q, main %+v", plan.host.NetworkMode, plan.main)
	}
	if len(plan.others) != 2 || !slices.Equal(plan.others["backend"].Aliases, []string{"cache", "store"}) || plan.others["public"] == nil {
		t.Errorf("others = %+v", plan.others)
	}

	spec.Networks = []string{"host"}
	plan, _ = base.build(normal(spec))
	if !plan.host.NetworkMode.IsHost() || plan.main != nil || len(plan.others) != 0 {
		t.Errorf("mode %q, main %+v, others %v", plan.host.NetworkMode, plan.main, plan.others)
	}
}

func TestNetworksOf(t *testing.T) {
	c := func(mode container.NetworkMode, networks map[string]*network.EndpointSettings) container.InspectResponse {
		return container.InspectResponse{
			HostConfig:      &container.HostConfig{NetworkMode: mode},
			NetworkSettings: &container.NetworkSettings{Networks: networks},
		}
	}
	cases := []struct {
		name string
		in   container.InspectResponse
		want []string
	}{
		{"the default one", c("default", map[string]*network.EndpointSettings{"bridge": {}}), []string{"bridge"}},
		{"the main one first", c("web", map[string]*network.EndpointSettings{"api": {}, "web": {}, "zed": {}}), []string{"web", "api", "zed"}},
		{"the main one with its identifier", c("abc", map[string]*network.EndpointSettings{"api": {NetworkID: "x"}, "web": {NetworkID: "abc"}}), []string{"web", "api"}},
		{"disconnected from the main one", c("web", map[string]*network.EndpointSettings{"api": {}}), []string{"api"}},
		{"disconnected from all", c("web", nil), []string{"none"}},
		{"the one of the server", c("host", map[string]*network.EndpointSettings{"host": {}}), []string{"host"}},
		{"the one of another container", c("container:db", nil), []string{"container:db"}},
	}
	for _, tc := range cases {
		if got := networksOf(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestANewContainer(t *testing.T) {
	plan, err := newBaseline().build(normal(ContainerSpec{
		Name: "web", Image: "nginx:alpine", Env: []EnvVar{{"A", "1"}}, Ports: []PublishedPort{{HostPort: 8080, ContainerPort: 80}},
		Mounts: []MountSpec{{Type: "volume", Source: "site", Target: "/srv"}}, Networks: []string{"front", "back"},
		RestartPolicy: "on-failure", MaxRetries: 3, MemoryBytes: 64 << 20, CPUs: 1.5, Init: true,
		Devices: []DeviceSpec{{HostPath: "/dev/fuse"}}, HostPID: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	host := plan.host
	if plan.name != "web" || plan.config.Image != "nginx:alpine" || !slices.Equal(plan.config.Env, []string{"A=1"}) {
		t.Errorf("unexpected configuration: %+v", plan.config)
	}
	if host.RestartPolicy.Name != "on-failure" || host.RestartPolicy.MaximumRetryCount != 3 || host.Memory != 64<<20 || host.MemorySwap != 128<<20 || host.NanoCPUs != 1_500_000_000 {
		t.Errorf("unexpected limits: %+v", host)
	}
	if host.Init == nil || !*host.Init || !host.PidMode.IsHost() || host.NetworkMode != "front" || plan.others["back"] == nil {
		t.Errorf("unexpected options: %+v, others %v", host, plan.others)
	}
	if want := []container.DeviceMapping{{PathOnHost: "/dev/fuse", PathInContainer: "/dev/fuse", CgroupPermissions: "rwm"}}; !reflect.DeepEqual(host.Devices, want) {
		t.Errorf("devices = %+v", host.Devices)
	}

	plain, err := newBaseline().build(normal(ContainerSpec{Name: "plain", Image: "busybox"}))
	if err != nil {
		t.Fatal(err)
	}
	if plain.host.NetworkMode != "bridge" || plain.host.Init != nil || plain.host.Privileged || plain.host.Memory != 0 || len(plain.host.PortBindings) != 0 || plain.config.Cmd != nil {
		t.Errorf("a container without options has some: %+v %+v", plain.config, plain.host)
	}
}

func TestSwapLimit(t *testing.T) {
	const mib = 1 << 20
	cases := []struct {
		name           string
		memory, swap   int64
		wanted, expect int64
	}{
		{"without limits before", 0, 0, 100 * mib, 200 * mib},
		{"the one of the engine", 100 * mib, 200 * mib, 300 * mib, 600 * mib},
		{"no swap at all", 100 * mib, 100 * mib, 300 * mib, 300 * mib},
		{"some swap", 100 * mib, 150 * mib, 300 * mib, 350 * mib},
		{"swap without a limit", 100 * mib, -1, 300 * mib, -1},
		{"no limit anymore", 100 * mib, 200 * mib, 0, 0},
	}
	for _, tc := range cases {
		if got := swapLimit(container.Resources{Memory: tc.memory, MemorySwap: tc.swap}, tc.wanted); got != tc.expect {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.expect)
		}
	}
}

func TestCPUsOf(t *testing.T) {
	for want, resources := range map[float64]container.Resources{
		0:    {},
		1.25: {NanoCPUs: 1_250_000_000},
		0.5:  {CPUQuota: 50_000},
		2:    {CPUQuota: 40_000, CPUPeriod: 20_000},
	} {
		if got := cpusOf(resources); got != want {
			t.Errorf("%+v: %v, want %v", resources, got, want)
		}
	}
}

func TestSelfFromMounts(t *testing.T) {
	mounts := `627 520 0:62 / / ro,relatime master:200 - overlay overlay ro
640 627 8:1 /var/lib/docker/containers/` + oldID + `/resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw
641 627 8:1 /var/lib/docker/containers/` + oldID + `/hostname /etc/hostname rw,relatime - ext4 /dev/sda1 rw
`
	if got := selfFromMounts(mounts); got != oldID {
		t.Errorf("self = %q, want %q", got, oldID)
	}
	// Podman, of root and of another user.
	for _, path := range []string{"/containers/storage/overlay-containers/", "/containers/overlay-containers/", "/user/1000/containers/vfs-containers/"} {
		if got := selfFromMounts("900 880 0:25 " + path + oldID + "/userdata/hostname /etc/hostname rw,nosuid - tmpfs tmpfs rw\n"); got != oldID {
			t.Errorf("self = %q in %s", got, path)
		}
	}
	// A server that is not a container, and a container that sees the files
	// of another one.
	for _, other := range []string{
		"25 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n",
		"640 627 8:1 /var/lib/docker/containers/" + oldID + "/logs /logs rw - ext4 /dev/sda1 rw\n",
	} {
		if got := selfFromMounts(other); got != "" {
			t.Errorf("self = %q for %q", got, other)
		}
	}
}
