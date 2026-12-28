//go:build integration

package docker

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest/openssh"
)

// shellImage is small and has a shell. The tests download it.
const shellImage = "busybox:stable"

func needImage(ctx context.Context, t *testing.T, c *Client) {
	t.Helper()
	if openssh.Given(shellImage) {
		// Another test can have deleted it.
		if image, err := c.imageDefaults(ctx, shellImage); err == nil {
			// It did not come from a download, and nobody else put it there.
			c.changingMu.Lock()
			defer c.changingMu.Unlock()
			c.downloaded[canonicalName(shellImage)] = image.id
			return
		}
	}
	steps := map[string]bool{}
	if err := c.PullImage(ctx, shellImage, nil, everything, func(p PullProgress) error {
		steps[p.Step] = true
		return nil
	}); err != nil {
		t.Fatalf("pull %s: %v", shellImage, err)
	}
	if _, err := c.imageDefaults(ctx, shellImage); err != nil {
		t.Fatalf("the image is not in the engine after the download: %v", err)
	}
}

// testContainer creates a container of the tests, and deletes it at the end
// whatever its name is by then.
func testContainer(ctx context.Context, t *testing.T, c *Client, spec ContainerSpec, options ChangeOptions) ContainerSpec {
	t.Helper()
	if spec.Name == "" {
		spec.Name = testName(t)
	}
	spec.Image = cmp.Or(spec.Image, shellImage)
	if spec.Command == nil {
		spec.Command = []string{"sleep", "600"}
	}
	spec.Init = true
	spec.Labels = map[string]string{testLabel: spec.Name}
	cleanup(t, func(ctx context.Context) {
		list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", testLabel+"="+spec.Name)})
		if err != nil {
			t.Errorf("clean up: %v", err)
			return
		}
		for _, item := range list.Items {
			_, _ = c.api.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
		}
	})
	if _, err := c.CreateContainer(ctx, spec, options); err != nil {
		t.Fatalf("create: %v", err)
	}
	return spec
}

func testVolume(ctx context.Context, t *testing.T, c *Client, options map[string]string) string {
	t.Helper()
	name := testName(t)
	if _, err := c.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: testLabels, DriverOpts: options}); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{Force: true})
	})
	return name
}

// run runs a command in a container through a terminal, and returns what it
// wrote and its exit code.
func run(ctx context.Context, t *testing.T, c *Client, name string, options TerminalOptions) (output string, code int) {
	t.Helper()
	options.Cols, options.Rows = max(options.Cols, 80), max(options.Rows, 24)
	options.AllowHostAccess = true
	term, err := c.OpenTerminal(ctx, name, options)
	if err != nil {
		t.Fatalf("terminal: %v", err)
	}
	defer func() { _ = term.Close() }()
	content, _ := io.ReadAll(term)
	if code, err = term.ExitCode(ctx); err != nil {
		t.Fatalf("exit code: %v", err)
	}
	return strings.ReplaceAll(string(content), "\r\n", "\n"), code
}

func TestIntegrationContainerIsWhatWasAskedFor(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	_, front := testNetwork(ctx, t, c)
	_, back := testNetwork(ctx, t, c)
	volume := testVolume(ctx, t, c, nil)

	asked := testContainer(ctx, t, c, ContainerSpec{
		Env:         []EnvVar{{"GREETING", "hello world"}, {"EMPTY", ""}},
		WorkingDir:  "/tmp",
		User:        "nobody",
		Hostname:    "box",
		Ports:       []PublishedPort{{HostIP: "127.0.0.1", ContainerPort: 8080}, {ContainerPort: 9000, Protocol: "udp"}},
		Mounts:      []MountSpec{{Type: MountVolume, Source: volume, Target: "/data"}, {Type: MountTmpfs, Target: "/scratch"}},
		Networks:    []string{front, back},
		MemoryBytes: 64 << 20, CPUs: 0.5, RestartPolicy: RestartOnFailure, MaxRetries: 3,
		ReadOnlyRootfs: true, CapDrop: []string{"SETPCAP"},
	}, ChangeOptions{})

	found, err := c.Container(ctx, asked.Name)
	if err != nil {
		t.Fatal(err)
	}
	want := normal(asked)
	if isPodman(ctx, t, c) {
		// Podman says the ports that it chose and the home of the user, and not
		// which network is the main one. It keeps the variables in any order.
		want.Ports = found.Spec.Ports
		want.Env = append(want.Env, EnvVar{"HOME", "/home"})
		slices.Sort(want.Networks)
		for _, list := range [][]EnvVar{want.Env, found.Spec.Env} {
			slices.SortFunc(list, func(a, b EnvVar) int { return strings.Compare(a.Name, b.Name) })
		}
	}
	if !sameSpec(found.Spec, want) {
		t.Errorf("the container is\n%+v\nwant\n%+v", found.Spec, want)
	}
	if found.State != StateRunning || found.StartedAt.IsZero() || !found.FinishedAt.IsZero() || len(found.HostAccess) != 0 || found.Self {
		t.Errorf("unexpected state: %+v", found)
	}
	if len(found.ImageEnv) == 0 || found.ImageEnv[0].Name != "PATH" {
		t.Errorf("the variables of the image are %+v", found.ImageEnv)
	}
	// Docker chose the ports of the server.
	if len(found.Ports) != 2 || found.Ports[0].HostIP != "127.0.0.1" || found.Ports[0].HostPort == 0 || found.Ports[1].Protocol != "udp" || found.Ports[1].HostPort == 0 {
		t.Errorf("ports = %+v", found.Ports)
	}
	if len(found.Networks) != 2 || found.Networks[0].IPAddress == "" || found.Networks[1].IPAddress == "" {
		t.Errorf("networks = %+v", found.Networks)
	}

	// Seen from inside.
	output, code := run(ctx, t, c, asked.Name, TerminalOptions{Command: []string{"sh", "-c", `echo "$GREETING|$PWD|$(whoami)|$(hostname)"; touch /root-is-read-only; echo $TERM; exit 5`}})
	if !strings.Contains(output, "hello world|/tmp|nobody|box\n") || !strings.Contains(output, "Read-only file system") || !strings.Contains(output, "xterm-256color") || code != 5 {
		t.Errorf("the command wrote %q and ended with %d", output, code)
	}

	// In the list too.
	list, err := c.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(list, func(s ContainerSummary) bool { return s.Name == asked.Name })
	if at < 0 || list[at].State != StateRunning || list[at].Image != shellImage || len(list[at].Ports) != 2 || !strings.HasPrefix(list[at].Status, "Up ") {
		t.Errorf("the list has %+v", list)
	}
	raw, err := c.InspectContainer(ctx, asked.Name)
	if err != nil || !bytes.Contains(raw, []byte(`"GREETING=hello world"`)) {
		t.Errorf("inspect: %v %s", err, raw)
	}
}

func TestIntegrationTerminal(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	box := testContainer(ctx, t, c, ContainerSpec{}, ChangeOptions{})

	term, err := c.OpenTerminal(ctx, box.Name, TerminalOptions{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = term.Close() }()
	var seen strings.Builder
	expect := func(text string) {
		t.Helper()
		buffer := make([]byte, 4096)
		for !strings.Contains(seen.String(), text) {
			n, err := term.Read(buffer)
			seen.Write(buffer[:n])
			if err != nil {
				t.Fatalf("the terminal ended before %q: %v\n%s", text, err, seen.String())
			}
		}
	}
	if _, err := term.Write([]byte("stty size\r")); err != nil {
		t.Fatal(err)
	}
	expect("30 100")
	if err := term.Resize(ctx, 132, 43); err != nil {
		t.Fatal(err)
	}
	_, _ = term.Write([]byte("stty size\r"))
	expect("43 132")
	_, _ = term.Write([]byte("exit 9\r"))
	if _, err := io.Copy(&seen, term); err != nil {
		t.Fatal(err)
	}
	if code, err := term.ExitCode(ctx); err != nil || code != 9 {
		t.Errorf("exit code %d, %v", code, err)
	}

	// Closing the page ends the shell that was waiting for a command.
	left, err := c.OpenTerminal(ctx, box.Name, TerminalOptions{Command: []string{"sh"}, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := left.Read(make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	_ = left.Close()
	time.Sleep(500 * time.Millisecond)
	if output, _ := run(ctx, t, c, box.Name, TerminalOptions{Command: []string{"sh", "-c", "ps -o args | grep -c '^sh$'"}}); strings.TrimSpace(output) != "0" {
		t.Errorf("the shell of a closed terminal still runs: %q", output)
	}

	if output, code := run(ctx, t, c, box.Name, TerminalOptions{Command: []string{"/no/such/program"}}); code == 0 || !strings.Contains(strings.ToLower(output), "no such file") {
		t.Errorf("a program that does not exist: %d %q", code, output)
	}
}

func TestIntegrationLogsAndStats(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	script := `for i in 1 2 3; do echo "line $i"; done; echo problem >&2; read x < /dev/null; sleep 2; echo later; dd if=/dev/zero of=/dev/null bs=1M count=100000 2>/dev/null`
	box := testContainer(ctx, t, c, ContainerSpec{Command: []string{"sh", "-c", script}, CPUs: 1, MemoryBytes: 32 << 20}, ChangeOptions{})

	follow, stop := context.WithCancel(ctx)
	defer stop()
	var got []LogLine
	err := c.ContainerLogs(follow, box.Name, LogOptions{Tail: 100}, func(lines []LogLine) error {
		got = append(got, lines...)
		if slices.ContainsFunc(lines, func(l LogLine) bool { return l.Text == "later" }) {
			stop()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("logs: %v", err)
	}
	var texts []string
	for _, line := range got {
		if time.Since(line.Time).Abs() > 5*time.Minute {
			t.Errorf("the line %q has the time %v", line.Text, line.Time)
		}
		texts = append(texts, line.Stream+" "+line.Text)
	}
	slices.Sort(texts)
	if want := []string{"stderr problem", "stdout later", "stdout line 1", "stdout line 2", "stdout line 3"}; !slices.Equal(texts, want) {
		t.Fatalf("lines = %q, want %q", texts, want)
	}

	// After the last line there is nothing, and the first one has not to
	// come again.
	last := got[len(got)-1]
	short, end := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer end()
	if err := c.ContainerLogs(short, box.Name, LogOptions{Since: last.Time}, func(lines []LogLine) error {
		// Podman writes the seconds, so the lines of the last one come again.
		if !isPodman(ctx, t, c) || slices.ContainsFunc(lines, func(l LogLine) bool { return l.Time.Before(last.Time) }) {
			t.Errorf("lines that came before: %+v", lines)
		}
		return nil
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("logs since the last line: %v", err)
	}

	enough := errors.New("enough")
	var usage ContainerStats
	samples := 0
	if err := c.ContainerStats(ctx, box.Name, func(s ContainerStats) error {
		usage = s
		if samples++; s.CPUPercent > 50 || samples == 5 {
			return enough
		}
		return nil
	}); !errors.Is(err, enough) {
		t.Fatalf("stats: %v", err)
	}
	// It uses its only processor completely.
	if usage.CPUPercent < 50 || usage.CPUPercent > 130 || usage.CPUs < 1 || usage.MemoryBytes == 0 || usage.MemoryLimit != 32<<20 || usage.Processes < 2 {
		t.Errorf("usage = %+v", usage)
	}
	t.Logf("usage = %+v", usage)

	// Both streams end by themselves when the container stops.
	if err := c.ControlContainer(ctx, box.Name, ActionKill, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := c.ContainerLogs(ctx, box.Name, LogOptions{Tail: 1}, func([]LogLine) error { return nil }); err != nil {
		t.Errorf("the logs of a stopped container: %v", err)
	}
	if err := c.ContainerStats(ctx, box.Name, nil); !errors.Is(err, ErrNotRunning) {
		t.Errorf("the statistics of a stopped container: %v", err)
	}
}

func TestIntegrationContainersUsage(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	busy := testContainer(ctx, t, c, ContainerSpec{Command: []string{"sh", "-c", "while :; do :; done"}, CPUs: 0.5}, ChangeOptions{})
	idle := testContainer(ctx, t, c, ContainerSpec{Command: []string{"sleep", "600"}}, ChangeOptions{})
	paused := testContainer(ctx, t, c, ContainerSpec{Command: []string{"sleep", "600"}}, ChangeOptions{})
	if err := c.ControlContainer(ctx, paused.Name, ActionPause, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}

	enough := errors.New("enough")
	id := func(name string) string {
		found, err := c.Container(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return found.ID
	}
	loads := map[string]ContainerLoad{}
	started := time.Now()
	if err := c.ContainersUsage(ctx, func(usage ContainersUsage) error {
		if usage.MemoryTotal < 64<<20 {
			t.Errorf("the memory of the server is %d", usage.MemoryTotal)
		}
		for _, load := range usage.Containers {
			loads[load.ID] = load
		}
		return enough
	}); !errors.Is(err, enough) {
		t.Fatal(err)
	}
	t.Logf("%d containers in %v: %+v", len(loads), time.Since(started), loads)
	// It uses the half of a processor that it has.
	if load := loads[id(busy.Name)]; load.CPUPercent < 25 || load.CPUPercent > 75 || load.MemoryBytes == 0 {
		t.Errorf("the busy container: %+v", load)
	}
	still := []string{idle.Name, paused.Name}
	if isPodman(ctx, t, c) {
		// It does not measure a container that is paused.
		still = still[:1]
	}
	for _, name := range still {
		if load, found := loads[id(name)]; !found || load.CPUPercent > 5 || load.MemoryBytes == 0 {
			t.Errorf("a container that does nothing: %+v, %v", load, found)
		}
	}
}

func TestIntegrationReplaceKeepsTheData(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	_, network := testNetwork(ctx, t, c)
	volume := testVolume(ctx, t, c, nil)
	box := testContainer(ctx, t, c, ContainerSpec{
		Env: []EnvVar{{"VERSION", "1"}}, Networks: []string{network}, Ports: []PublishedPort{{HostIP: "127.0.0.1", ContainerPort: 80}},
		Mounts: []MountSpec{{Type: MountVolume, Source: volume, Target: "/data"}},
	}, ChangeOptions{})
	run(ctx, t, c, box.Name, TerminalOptions{Command: []string{"sh", "-c", "echo kept > /data/file"}})
	before, err := c.Container(ctx, box.Name)
	if err != nil {
		t.Fatal(err)
	}

	spec := before.Spec
	spec.Env = []EnvVar{{"VERSION", "2"}}
	change, err := c.ReplaceContainer(ctx, box.Name, spec, ChangeOptions{})
	if err != nil || !change.Recreated || change.ID == before.ID {
		t.Fatalf("replace: %+v, %v", change, err)
	}
	if output, _ := run(ctx, t, c, box.Name, TerminalOptions{Command: []string{"sh", "-c", "echo $VERSION; cat /data/file"}}); output != "2\nkept\n" {
		t.Errorf("the new container says %q", output)
	}
	after, err := c.Container(ctx, box.Name)
	if err != nil || !sameSpec(after.Spec, normal(spec)) || after.State != StateRunning {
		t.Errorf("the new container is %+v, %v", after, err)
	}
	if _, err := c.Container(ctx, before.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old container is still there: %v", err)
	}

	// A new name and new limits stay in the same container.
	spec.Name, spec.MemoryBytes, spec.CPUs, spec.RestartPolicy = testName(t), 48<<20, 0.25, RestartUnlessStopped
	change, err = c.ReplaceContainer(ctx, after.ID, spec, ChangeOptions{})
	if err != nil || change.Recreated || change.ID != after.ID {
		t.Errorf("update: %+v, %v", change, err)
	}
	if found, err := c.Container(ctx, spec.Name); err != nil || !sameSpec(found.Spec, normal(spec)) {
		t.Errorf("after the update: %+v, %v", found.Spec, err)
	}
}

func TestIntegrationReplaceGoesBack(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	taken := testContainer(ctx, t, c, ContainerSpec{Ports: []PublishedPort{{HostIP: "127.0.0.1", ContainerPort: 80}}}, ChangeOptions{})
	other, err := c.Container(ctx, taken.Name)
	if err != nil {
		t.Fatal(err)
	}
	box := testContainer(ctx, t, c, ContainerSpec{Env: []EnvVar{{"VERSION", "1"}}}, ChangeOptions{})
	before, err := c.Container(ctx, box.Name)
	if err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		change func(spec *ContainerSpec)
		check  func(err error) bool
	}{
		"a command that fails": {
			func(spec *ContainerSpec) {
				spec.Command = []string{"sh", "-c", "echo the configuration is wrong; exit 4"}
			},
			func(err error) bool {
				var start *StartError
				return errors.As(err, &start) && start.ExitCode == 4 && strings.Contains(start.Output, "the configuration is wrong")
			},
		},
		"a command that does not exist": {
			func(spec *ContainerSpec) { spec.Command, spec.Init = []string{"/no/such/program"}, false },
			func(err error) bool { return Message(err) != "" },
		},
		"a port that is in use": {
			func(spec *ContainerSpec) {
				spec.Ports = []PublishedPort{{HostIP: "127.0.0.1", HostPort: other.Ports[0].HostPort, ContainerPort: 80}}
			},
			func(err error) bool { return errors.Is(err, ErrPortTaken) },
		},
		"a network that does not exist": {
			func(spec *ContainerSpec) { spec.Networks = []string{"bridge", "opendeploy-test-missing"} },
			func(err error) bool { return errors.Is(err, ErrNotFound) },
		},
	} {
		spec := before.Spec
		tc.change(&spec)
		if change, err := c.ReplaceContainer(ctx, box.Name, spec, ChangeOptions{}); err == nil || !tc.check(err) {
			t.Errorf("%s: %+v, %v", name, change, err)
		}
		after, err := c.Container(ctx, box.Name)
		if err != nil || after.ID != before.ID || after.State != StateRunning || !sameSpec(after.Spec, before.Spec) {
			t.Fatalf("%s: the container is not the one of before: %+v, %v", name, after, err)
		}
	}

	// A new container that cannot start does not stay either.
	ghost := testName(t)
	_, err = c.CreateContainer(ctx, ContainerSpec{
		Name: ghost, Image: shellImage, Command: []string{"sleep", "60"}, Labels: testLabels,
		Ports: []PublishedPort{{HostIP: "127.0.0.1", HostPort: other.Ports[0].HostPort, ContainerPort: 80}},
	}, ChangeOptions{})
	if !errors.Is(err, ErrPortTaken) {
		t.Errorf("create with a port in use: %v", err)
	}
	if _, err := c.Container(ctx, ghost); !errors.Is(err, ErrNotFound) {
		t.Errorf("the container that could not start is still there: %v", err)
	}
	if _, err := c.CreateContainer(ctx, ContainerSpec{Name: box.Name, Image: shellImage, Labels: testLabels}, ChangeOptions{}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("create with a name in use: %v", err)
	}
	if _, err := c.CreateContainer(ctx, ContainerSpec{Name: ghost, Image: "opendeploy-test/missing:1", Labels: testLabels}, ChangeOptions{}); !errors.Is(err, ErrImageMissing) {
		t.Errorf("create with an image that is not there: %v", err)
	}
	if err := c.PullImage(ctx, "opendeploy-test/missing:1", nil, everything, func(PullProgress) error { return nil }); !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrDenied) {
		t.Errorf("pull an image that does not exist: %v", err)
	}
}

func TestIntegrationHostAccess(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	// A volume that is a path of the server, as somebody with access can
	// make one.
	path := testVolume(ctx, t, c, map[string]string{"type": "none", "o": "bind", "device": "/tmp"})

	refused := ContainerSpec{Name: testName(t), Image: shellImage, Labels: testLabels}
	for reason, change := range map[string]func(spec *ContainerSpec){
		HostVolume: func(spec *ContainerSpec) {
			spec.Mounts = []MountSpec{{Type: MountVolume, Source: path, Target: "/host"}}
		},
		HostPaths: func(spec *ContainerSpec) {
			spec.Mounts = []MountSpec{{Type: MountBind, Source: "/tmp", Target: "/host"}}
		},
		HostPrivileged: func(spec *ContainerSpec) { spec.Privileged = true },
		HostNetwork:    func(spec *ContainerSpec) { spec.Networks = []string{"host"} },
	} {
		spec := refused
		change(&spec)
		var access *HostAccessError
		if _, err := c.CreateContainer(ctx, spec, ChangeOptions{}); !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{reason}) {
			t.Errorf("%s: %v", reason, err)
		}
	}

	// With permission it exists, and Docker describes it in the same way.
	box := testContainer(ctx, t, c, ContainerSpec{
		Mounts: []MountSpec{{Type: MountBind, Source: "/tmp", Target: "/host", ReadOnly: true}}, CapAdd: []string{"NET_ADMIN"}, HostPID: true,
	}, ChangeOptions{AllowHostAccess: true})
	found, err := c.Container(ctx, box.Name)
	if err != nil || !slices.Equal(found.HostAccess, []string{HostCapabilities, HostPaths, HostPID}) {
		t.Errorf("the container has %v, %v", found.HostAccess, err)
	}
	want := normal(box)
	if isPodman(ctx, t, c) {
		// It only has a first process in a container with its own.
		want.Networks, want.Init = []string{podmanNetwork}, false
	}
	if !sameSpec(found.Spec, want) {
		t.Errorf("the container is\n%+v\nwant\n%+v", found.Spec, want)
	}
	var access *HostAccessError
	if _, err := c.OpenTerminal(ctx, box.Name, TerminalOptions{}); !errors.As(err, &access) {
		t.Errorf("a terminal without permission: %v", err)
	}
	// A plain container of Docker has none of the reasons.
	plain := testContainer(ctx, t, c, ContainerSpec{}, ChangeOptions{})
	if found, err := c.Container(ctx, plain.Name); err != nil || len(found.HostAccess) != 0 {
		t.Errorf("a plain container has %v, %v", found.HostAccess, err)
	}
}

// A container can use the network of another one. When that one uses the
// network of the server, both do.
func TestIntegrationSharedNetwork(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	outside := testContainer(ctx, t, c, ContainerSpec{Networks: []string{"host"}}, ChangeOptions{AllowHostAccess: true})
	inside := testContainer(ctx, t, c, ContainerSpec{Name: testName(t) + "-inside"}, ChangeOptions{})

	refused := ContainerSpec{Name: testName(t) + "-refused", Image: shellImage, Labels: testLabels, Networks: []string{"container:" + outside.Name}}
	var access *HostAccessError
	if _, err := c.CreateContainer(ctx, refused, ChangeOptions{}); !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostNetwork}) {
		t.Errorf("the network of the server through another container: %v", err)
	}

	guest := testContainer(ctx, t, c, ContainerSpec{Name: testName(t) + "-guest", Networks: []string{"container:" + inside.Name}}, ChangeOptions{})
	host, err := c.Container(ctx, inside.Name)
	if err != nil {
		t.Fatal(err)
	}
	found, err := c.Container(ctx, guest.Name)
	if err != nil || len(found.HostAccess) != 0 {
		t.Fatalf("a container in the network of a plain one has %v, %v", found.HostAccess, err)
	}
	// Docker keeps the identifier, so another container that gets the name
	// later does not get the guest.
	if !slices.Equal(found.Spec.Networks, []string{"container:" + host.ID}) {
		t.Errorf("Docker keeps %q", found.Spec.Networks)
	}

	missing := ContainerSpec{Name: testName(t) + "-missing", Image: shellImage, Labels: testLabels, Networks: []string{"container:" + testName(t) + "-nobody"}}
	if _, err := c.CreateContainer(ctx, missing, ChangeOptions{}); !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostUnknown}) {
		t.Errorf("the network of a container that does not exist: %v", err)
	}
	if _, err := c.CreateContainer(ctx, missing, everything); err == nil {
		t.Error("Docker started a container in the network of one that does not exist")
		_ = c.RemoveContainer(ctx, missing.Name, RemoveOptions{Force: true})
	}
}

// The files of a container with access to the server decide what it does, so
// who cannot give that access cannot use its volumes either.
func TestIntegrationSharedVolume(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	volume := testName(t) + "-data"
	if err := c.CreateVolume(ctx, VolumeSpec{Name: volume, Labels: testLabels}, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.RemoveVolume(context.Background(), volume, everything) })
	mounts := []MountSpec{{Type: MountVolume, Source: volume, Target: "/data"}}

	// Two plain containers can share it.
	first := testContainer(ctx, t, c, ContainerSpec{Name: testName(t) + "-first", Mounts: mounts}, ChangeOptions{})
	if found, err := c.Container(ctx, first.Name); err != nil || len(found.HostAccess) != 0 {
		t.Fatalf("a plain container with a volume has %v, %v", found.HostAccess, err)
	}
	testContainer(ctx, t, c, ContainerSpec{Name: testName(t) + "-second", Mounts: mounts}, ChangeOptions{})

	testContainer(ctx, t, c, ContainerSpec{Name: testName(t) + "-manager", Mounts: mounts, Networks: []string{"host"}}, ChangeOptions{AllowHostAccess: true})
	refused := ContainerSpec{Name: testName(t) + "-refused", Image: shellImage, Labels: testLabels, Mounts: mounts}
	var access *HostAccessError
	if _, err := c.CreateContainer(ctx, refused, ChangeOptions{}); !errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostShared}) {
		t.Errorf("the volume of a container with access to the server: %v", err)
	}
	// The ones that already used it are in the same place now.
	if found, err := c.Container(ctx, first.Name); err != nil || !slices.Equal(found.HostAccess, []string{HostShared}) {
		t.Errorf("a container that shares its volume has %v, %v", found.HostAccess, err)
	}
}

// The ways around the rules that a review of the security found.
func TestIntegrationBypass(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	var access *HostAccessError

	// For the kernel, "bind" is stronger than the type of a file system.
	disguised := map[string]string{"type": "tmpfs", "o": "bind", "device": "/tmp"}
	if err := c.CreateVolume(ctx, VolumeSpec{Name: testName(t) + "-refused", Options: disguised, Labels: testLabels}, ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("a path that says that it is memory: %v", err)
	}
	path := testVolume(ctx, t, c, disguised)
	if found, err := c.Volume(ctx, path); err != nil || !found.OnHost {
		t.Errorf("the volume is %+v, %v", found, err)
	}
	// This is why it matters: it is a file system of the server, and memory
	// is not.
	box := testContainer(ctx, t, c, ContainerSpec{Name: testName(t) + "-box", Mounts: []MountSpec{
		{Type: MountVolume, Source: path, Target: "/disguised", ReadOnly: true}, {Type: MountBind, Source: "/tmp", Target: "/path", ReadOnly: true},
	}}, everything)
	if output, _ := run(ctx, t, c, box.Name, TerminalOptions{Command: []string{"sh", "-c", "stat -c %d:%i /disguised /path | uniq | wc -l"}, AllowHostAccess: true}); strings.TrimSpace(output) != "1" {
		t.Errorf("the volume and the path are not the same folder: %q", output)
	}
	memory := testVolume(ctx, t, c, map[string]string{"type": "tmpfs", "o": "size=1m,noexec", "device": "tmpfs"})
	if found, err := c.Volume(ctx, memory); err != nil || found.OnHost {
		t.Errorf("a volume in memory is %+v, %v", found, err)
	}
	testContainer(ctx, t, c, ContainerSpec{Name: testName(t) + "-memory", Mounts: []MountSpec{{Type: MountVolume, Source: memory, Target: "/m"}}}, ChangeOptions{})

	// The name of a container in the place of another kind of thing.
	for _, name := range []string{"../containers/" + box.Name, "x/../../containers/" + box.Name} {
		if _, err := c.RemoveImage(ctx, name, true); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete the image %s: %v", name, err)
		}
		if err := c.RemoveVolume(ctx, name, everything); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete the volume %s: %v", name, err)
		}
		if err := c.RemoveNetwork(ctx, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete the network %s: %v", name, err)
		}
	}
	if found, err := c.Container(ctx, box.Name); err != nil || found.State != StateRunning {
		t.Errorf("the container is %s, %v", found.State, err)
	}

	if _, err := c.CreateNetwork(ctx, NetworkSpec{Name: testName(t), Subnets: []Subnet{{Range: "198.51.100.0/24"}}, Labels: testLabels}, ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("a network with the addresses of somebody else: %v", err)
	}
}
