//go:build integration

package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest/openssh"
)

// These tests use a real Docker Engine. They only run when they are asked
// for, with the "integration" build tag, and only on a disposable machine or
// on a CI runner. See docs/adr/0008-testing-strategy-and-ci.md.
//
//	ODTEST_DOCKER_HOST   the address of Docker. The default is the local
//	                     socket.
//	ODTEST_ALLOW_PRUNE   "1" to run the tests of prune, which delete every
//	                     unused resource of that Docker.
//	ODTEST_THROUGH_SSH   "1" to reach that Docker as the one of another server,
//	                     through a server of SSH that the tests start in it.
//
// The names do not start with OPENDEPLOY_, because the panel refuses to start
// with a variable of that name that it does not know. The end-to-end tests of
// web/e2e use the first two.

func TestMain(m *testing.M) {
	code := m.Run()
	openssh.Stop()
	os.Exit(code)
}

// testLabel marks what these tests create. Except for the prune, they only
// change or delete resources with it.
const testLabel = "io.opendeploy.test"

var testLabels = map[string]string{testLabel: "1"}

func engine(t *testing.T) (*Client, context.Context) {
	t.Helper()
	host := os.Getenv("ODTEST_DOCKER_HOST")
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	c, err := New(host, "opendeploy/integration-test", "")
	if openssh.Asked() {
		link, failed := openssh.Link(host)
		if failed != nil {
			t.Fatal(failed)
		}
		c, err = NewRemote(link, "opendeploy/integration-test", "")
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(func() {
		cancel()
		_ = c.Close()
	})
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("Docker does not answer at %s: %v", host, err)
	}
	return c, ctx
}

// isPodman says whether the engine is Podman, for what it does in another way.
func isPodman(ctx context.Context, t *testing.T, c *Client) bool {
	t.Helper()
	engine, err := c.api.engineNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return engine == remote.EnginePodman
}

func testName(t *testing.T) string {
	t.Helper()
	var random [4]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	return "opendeploy-test-" + hex.EncodeToString(random[:])
}

// cleanup runs after the test, with its own time, because the context of the
// test is over by then.
func cleanup(t *testing.T, remove func(ctx context.Context)) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		remove(ctx)
	})
}

func testNetwork(ctx context.Context, t *testing.T, c *Client) (id, name string) {
	t.Helper()
	name = testName(t)
	created, err := c.api.NetworkCreate(ctx, name, client.NetworkCreateOptions{Labels: testLabels})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _, _ = c.api.NetworkRemove(ctx, created.ID, client.NetworkRemoveOptions{}) })
	return created.ID, name
}

// testImage makes a very small image out of one file, without a registry. An
// image without a name is a dangling one.
func testImage(ctx context.Context, t *testing.T, c *Client, name string) string {
	t.Helper()
	var archive bytes.Buffer
	content := []byte("made by the tests of OpenDeploy: " + testName(t) + "\n")
	w := tar.NewWriter(&archive)
	if err := w.WriteHeader(&tar.Header{Name: "hello", Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	before := imageIDs(ctx, t, c)
	result, err := c.api.ImageImport(ctx, client.ImageImportSource{Source: &archive, SourceName: "-"}, name, client.ImageImportOptions{
		Changes: []string{"LABEL " + testLabel + "=1", `CMD ["/hello"]`},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, result)
	_ = result.Close()

	for id := range imageIDs(ctx, t, c) {
		if !before[id] {
			cleanup(t, func(ctx context.Context) {
				_, _ = c.api.ImageRemove(ctx, id, client.ImageRemoveOptions{Force: true})
			})
			return id
		}
	}
	t.Fatal("the image that was imported is not in the list")
	return ""
}

func imageIDs(ctx context.Context, t *testing.T, c *Client) map[string]bool {
	t.Helper()
	list, err := c.api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, image := range list.Items {
		ids[image.ID] = true
	}
	return ids
}

func TestIntegrationInfo(t *testing.T) {
	c, ctx := engine(t)
	info, err := c.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version == "" || info.APIVersion == "" || info.CPUs <= 0 || info.MemoryBytes <= 0 || info.OSType == "" || info.RootDir == "" {
		t.Errorf("Docker did not describe itself: %+v", info)
	}
	if len(info.Components) == 0 || len(info.Runtimes) == 0 {
		t.Errorf("no components or runtimes: %+v", info)
	}
	t.Logf("Docker %s (API %s, from %s) on %s %s, %d CPUs, storage driver %s, firewall %q, components %+v",
		info.Version, info.APIVersion, info.MinAPIVersion, info.OperatingSystem, info.Architecture, info.CPUs, info.StorageDriver, info.FirewallBackend, info.Components)
}

func TestIntegrationSummaryAndDiskUsage(t *testing.T) {
	c, ctx := engine(t)
	before, err := c.Summary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.Containers != before.ContainersRunning+before.ContainersPaused+before.ContainersStopped {
		t.Errorf("the containers do not add up: %+v", before)
	}
	// Docker always has its three networks: bridge, host and none.
	if before.Networks < 3 {
		t.Errorf("networks = %d, want the three of Docker at least", before.Networks)
	}

	testNetwork(ctx, t, c)
	testImage(ctx, t, c, testName(t)+":latest")
	after, err := c.Summary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Networks != before.Networks+1 || after.Images != before.Images+1 {
		t.Errorf("a new network and a new image: before %+v, after %+v", before, after)
	}

	usage, err := c.DiskUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, u := range map[string]Usage{"images": usage.Images, "containers": usage.Containers, "volumes": usage.Volumes, "build cache": usage.BuildCache} {
		if u.Count < 0 || u.Active < 0 || u.Active > u.Count || u.Size < 0 || u.Reclaimable < 0 || u.Reclaimable > u.Size {
			t.Errorf("the usage of the %s does not make sense: %+v", name, u)
		}
	}
	if usage.Images.Count != int64(after.Images) {
		t.Errorf("the disk usage counts %d images, and the summary %d", usage.Images.Count, after.Images)
	}
	t.Logf("summary %+v, usage %+v", after, usage)
}

// nextEvent waits for an event that a test is looking for.
func nextEvent(t *testing.T, events <-chan Event, failed <-chan error, wanted func(Event) bool) Event {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case event, open := <-events:
			if !open {
				t.Fatal("the stream of events ended")
			}
			if wanted(event) {
				return event
			}
		case err := <-failed:
			t.Fatalf("the stream of events failed: %v", err)
		case <-deadline:
			t.Fatal("the event did not come")
		}
	}
}

func TestIntegrationEvents(t *testing.T) {
	c, ctx := engine(t)
	follow, stop := context.WithCancel(ctx)
	defer stop()
	events, failed := c.Events(follow, time.Time{})

	kind, create := "network", func() (id, name string) { return testNetwork(ctx, t, c) }
	if isPodman(ctx, t, c) {
		// Before its version 6, it says nothing about a new network.
		kind, create = "volume", func() (id, name string) {
			name = testVolume(ctx, t, c, nil)
			return name, name
		}
	}
	id, name := create()
	created := nextEvent(t, events, failed, func(e Event) bool { return e.Type == kind && e.Action == "create" && e.Name == name })
	if created.ID != id || time.Since(created.Time).Abs() > 5*time.Minute {
		t.Errorf("unexpected event: %+v", created)
	}

	// Stopping to follow closes the stream without an error.
	stop()
	select {
	case _, open := <-events:
		if open {
			t.Error("an event came after the stream was stopped")
		}
	case <-time.After(10 * time.Second):
		t.Error("the stream stayed open after it was stopped")
	}
	select {
	case err := <-failed:
		t.Errorf("stopping to follow reported an error: %v", err)
	default:
	}

	// Docker remembers the event. A client that connects again asks for what
	// came after the last event that it has, and does not get that one twice.
	_, second := create()
	again, stopAgain := context.WithCancel(ctx)
	defer stopAgain()
	events, failed = c.Events(again, created.Time)
	got := nextEvent(t, events, failed, func(e Event) bool {
		if e.Type == kind && e.Action == "create" && e.Name == name {
			t.Errorf("the event of %v came again after asking for the ones after it", created.Time)
		}
		return e.Type == kind && e.Action == "create" && e.Name == second
	})
	if !got.Time.After(created.Time) {
		t.Errorf("the events are not in order: %v, then %v", created.Time, got.Time)
	}
	stopAgain()

	// And a moment before it brings it back.
	past, stopPast := context.WithCancel(ctx)
	defer stopPast()
	events, failed = c.Events(past, created.Time.Add(-time.Nanosecond))
	nextEvent(t, events, failed, func(e Event) bool { return e.Type == kind && e.Action == "create" && e.Name == name })
}

func TestIntegrationPrune(t *testing.T) {
	// The server of ODTEST_ENGINE is only of these tests.
	if os.Getenv("ODTEST_ALLOW_PRUNE") != "1" && os.Getenv("ODTEST_ENGINE") == "" {
		t.Skip("a prune deletes every unused resource of this Docker: set ODTEST_ALLOW_PRUNE=1 on a disposable machine")
	}
	c, ctx := engine(t)

	// An unused network, a volume and an image that a stopped container
	// uses, and an image without a name.
	networkID, _ := testNetwork(ctx, t, c)
	volumeName := testName(t)
	if _, err := c.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: volumeName, Labels: testLabels}); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.VolumeRemove(ctx, volumeName, client.VolumeRemoveOptions{Force: true})
	})
	imageName := testName(t) + ":latest"
	named := testImage(ctx, t, c, imageName)
	dangling := testImage(ctx, t, c, "")
	created, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       testName(t),
		Config:     &container.Config{Image: imageName, Labels: testLabels},
		HostConfig: &container.HostConfig{Binds: []string{volumeName + ":/data"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
	})

	summary := func() Summary {
		t.Helper()
		s, err := c.Summary(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	prune := func(options PruneOptions) PruneReport {
		t.Helper()
		before := summary()
		report, err := c.Prune(ctx, options)
		if err != nil {
			t.Fatalf("prune %+v: %v", options, err)
		}
		after := summary()
		// The report says what the counts of Docker say.
		if report.Containers != before.Containers-after.Containers || report.Networks != before.Networks-after.Networks ||
			report.Volumes != before.Volumes-after.Volumes || report.Images != before.Images-after.Images {
			t.Errorf("prune %+v: the report %+v does not match the counts, before %+v and after %+v", options, report, before, after)
		}
		t.Logf("prune %+v: %+v", options, report)
		return report
	}
	has := func(id string) bool { return imageIDs(ctx, t, c)[id] }

	if report := prune(PruneOptions{}); report != (PruneReport{}) {
		t.Errorf("a prune of nothing deleted something: %+v", report)
	}

	// The images without a name go, and the one with a name stays.
	if report := prune(PruneOptions{Images: PruneImagesDangling}); report.Images < 1 || has(dangling) || !has(named) {
		t.Errorf("prune of dangling images: %+v, dangling still there %v, named still there %v", report, has(dangling), has(named))
	}

	// What a container uses stays, even if the container is stopped.
	prune(PruneOptions{Images: PruneImagesUnused, Volumes: true})
	if !has(named) {
		t.Error("a prune deleted the image of a container")
	}
	if _, err := c.api.VolumeInspect(ctx, volumeName, client.VolumeInspectOptions{}); err != nil {
		t.Errorf("a prune deleted the volume of a container: %v", err)
	}

	if report := prune(PruneOptions{Containers: true}); report.Containers < 1 {
		t.Errorf("prune of containers: %+v", report)
	}
	if _, err := c.api.ContainerInspect(ctx, created.ID, client.ContainerInspectOptions{}); translate(err) == nil {
		t.Error("the stopped container is still there")
	}

	// Without the container, nothing uses the rest.
	report := prune(PruneOptions{Networks: true, Volumes: true, Images: PruneImagesUnused, BuildCache: true})
	if report.Networks < 1 || report.Volumes < 1 || report.Images < 1 {
		t.Errorf("prune of everything: %+v", report)
	}
	if has(named) {
		t.Error("the unused image is still there")
	}
	if _, err := c.api.VolumeInspect(ctx, volumeName, client.VolumeInspectOptions{}); translate(err) == nil {
		t.Error("the unused volume is still there")
	}
	if _, err := c.api.NetworkInspect(ctx, networkID, client.NetworkInspectOptions{}); translate(err) == nil {
		t.Error("the unused network is still there")
	}
}
