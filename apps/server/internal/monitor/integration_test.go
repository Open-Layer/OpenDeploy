//go:build integration

package monitor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest/openssh"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// These tests use a real Docker. See internal/docker/integration_test.go for
// when they run.

const image = "busybox:stable"

func TestMain(m *testing.M) { os.Exit(dockertest.Run(m)) }

// TestIntegrationContainers looks at containers that end in every way, as Docker
// says it.
func TestIntegrationContainers(t *testing.T) {
	engine := dockertest.Real(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(func() { cancel(); _ = engine.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(ctx, t.TempDir(), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if !openssh.Given(image) {
		if err := engine.PullImage(ctx, image, nil, docker.ChangeOptions{AllowHostAccess: true}, func(docker.PullProgress) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}

	var random [4]byte
	_, _ = rand.Read(random[:])
	prefix := "opendeploy-test-" + hex.EncodeToString(random[:]) + "-"
	told := map[string]string{}
	// later is how much the clock of the test is ahead, to not wait for minutes.
	var later time.Duration
	s := New(Options{
		Store: db, Log: log, Network: &outside.Network{}, Now: func() time.Time { return time.Now().Add(later) },
		Machines: func() []Machine {
			return []Machine{{ID: 1, Name: "main", Engine: engine, Samples: func() []hostinfo.Sample { return nil }, Changing: func() bool { return false }}}
		},
		// The server has other containers, which are not of the test.
		Notify: func(_ context.Context, notices []notify.Notice) error {
			for _, n := range notices {
				if name, ours := strings.CutPrefix(n.Subject, prefix); ours {
					told[name] = strings.TrimSpace(n.Moment + " " + n.Kind + " " + n.Facts["code"] + " " + n.Facts["reason"])
				}
			}
			return nil
		},
	})
	look := func() {
		t.Helper()
		if err := s.Look(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// What ended before is not new.
	look()

	create := func(name, command, restart string, memory int64) {
		t.Helper()
		spec := docker.ContainerSpec{Name: prefix + name, Image: image, Command: []string{"sh", "-c", command}, RestartPolicy: restart, MemoryBytes: memory, Init: true, Labels: map[string]string{"io.opendeploy.test": "1"}}
		if _, err := engine.CreateContainer(ctx, spec, docker.ChangeOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := engine.ControlContainer(ctx, spec.Name, docker.ActionStart, docker.ChangeOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(ctx context.Context, name string) error {
		return engine.RemoveContainer(ctx, prefix+name, docker.RemoveOptions{Force: true, Volumes: true})
	}
	names := []string{"broken", "done", "greedy", "looping", "stopped", "works"}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, name := range names {
			_ = remove(ctx, name)
		}
		_ = engine.RemoveStack(ctx, prefix+"stack", true, docker.ChangeOptions{})
	})
	create("broken", "exit 3", "no", 0)
	create("done", "exit 0", "no", 0)
	// The engine does not always see that the memory was the reason. Without that
	// there is nothing to say, so this asks for one where it saw it.
	for try := 1; ; try++ {
		create("greedy", "tail /dev/zero", "no", 16<<20)
		var ended docker.Container
		for ended.State != docker.StateExited {
			time.Sleep(200 * time.Millisecond)
			if ended, err = engine.Container(ctx, prefix+"greedy"); err != nil {
				t.Fatal(err)
			}
		}
		if ended.OutOfMemory {
			break
		}
		if try == 6 {
			t.Fatalf("the engine never says that a container ran out of memory: it ended with %d", ended.ExitCode)
		}
		if err := remove(ctx, "greedy"); err != nil {
			t.Fatal(err)
		}
	}
	create("looping", "exit 5", "always", 0)
	create("stopped", "sleep 600", "no", 0)
	create("works", "while :; do :; done", "no", 0)
	health := docker.StackService{
		Name: "sick", Replicas: 1, Container: docker.ContainerSpec{Image: image, Command: []string{"sleep", "600"}, Init: true, Labels: map[string]string{"io.opendeploy.test": "1"}},
		Health: &docker.HealthCheck{Test: []string{"CMD", "false"}, Interval: time.Second, Timeout: time.Second, Retries: 1},
	}
	if err := engine.DeployStack(ctx, docker.StackSpec{Name: prefix + "stack", Key: []byte("a key of the tests"), Services: []docker.StackService{health}}, docker.ChangeOptions{}, func(docker.StackProgress) {}); err != nil {
		t.Fatal(err)
	}
	// Whoever stops one with this signal leaves the code 143, or 137.
	if err := engine.ControlContainer(ctx, prefix+"stopped", docker.ActionStop, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"broken": "started container_stopped 3", "greedy": "started container_stopped 137 memory", "looping": "started container_stopped 5 loop", "stack-sick-1": "started container_unhealthy",
	}
	for deadline := time.Now().Add(90 * time.Second); !maps.Equal(told, want) && time.Now().Before(deadline); {
		time.Sleep(2 * time.Second)
		look()
	}
	if !maps.Equal(told, want) {
		t.Errorf("people heard %q, want %q", told, want)
	}

	// The history has the ones that run, by their name.
	for range 3 {
		time.Sleep(time.Second)
		later += time.Minute
		look()
	}
	_, _, points, err := s.Usage(ctx, 1, prefix+"works", LastHour)
	if err != nil || len(points) == 0 || !slices.ContainsFunc(points, func(p store.UsagePoint) bool { return p.CPU != nil && *p.CPU > 20 && p.Memory != nil && *p.Memory > 0 }) {
		t.Errorf("the history of a container that works a lot is %+v, %v", points, err)
	}
	if _, _, points, err := s.Usage(ctx, 1, prefix+"done", LastHour); err != nil || len(points) > 1 {
		t.Errorf("the history of one that ended is %+v, %v", points, err)
	}

	// What nobody has anymore is not a problem.
	for _, name := range names {
		if err := remove(ctx, name); err != nil {
			t.Error(err)
		}
	}
	for range 5 {
		later += time.Minute
		look()
	}
	open, _, err := s.Alerts(ctx, []int64{1}, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, alert := range open {
		if name, ours := strings.CutPrefix(alert.Subject, prefix); ours && name != "stack-sick-1" {
			t.Errorf("an alert of a container that does not exist is open: %+v", alert)
		}
	}
}
