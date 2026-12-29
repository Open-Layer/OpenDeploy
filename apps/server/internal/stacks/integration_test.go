//go:build integration

package stacks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest/openssh"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// These tests use a real Docker. See internal/docker/integration_test.go for
// when they run.

const testLabels = "labels: {io.opendeploy.test: '1'}"

func TestMain(m *testing.M) { os.Exit(dockertest.Run(m)) }

func realEngine(t *testing.T) (*docker.Client, context.Context, string) {
	t.Helper()
	engine := dockertest.Real(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	var random [4]byte
	_, _ = rand.Read(random[:])
	name := "opendeploy-test-" + hex.EncodeToString(random[:])
	t.Cleanup(func() {
		cancel()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := engine.RemoveStack(ctx, name, true, docker.ChangeOptions{AllowHostAccess: true}); err != nil {
			t.Errorf("clean up: %v", err)
		}
		_ = engine.Close()
	})
	return engine, ctx, name
}

// deployed deploys a text and waits until it ends.
func deployed(ctx context.Context, t *testing.T, s *Service, request Request) Deployment {
	t.Helper()
	if err := s.Deploy(ctx, request, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	var last Deployment
	if err := s.Follow(ctx, request.Name, func(d Deployment) error { last = d; return nil }); err != nil {
		t.Fatal(err)
	}
	return last
}

func output(ctx context.Context, t *testing.T, engine docker.Engine, container string, command ...string) string {
	t.Helper()
	terminal, err := engine.OpenTerminal(ctx, container, docker.TerminalOptions{Command: command, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	content, _ := io.ReadAll(terminal)
	return strings.TrimSpace(string(content))
}

func TestIntegrationStoredStack(t *testing.T) {
	engine, ctx, name := realEngine(t)
	s, logs, stop := start(t, filepath.Join(t.TempDir(), "data"), engine)
	defer stop()
	// A name that only this test uses. The tests of other packages run at the
	// same time, and nobody without access to the server can download an image
	// again while a container with that access uses its name.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = engine.RemoveStack(ctx, name, true, docker.ChangeOptions{AllowHostAccess: true})
		_, _ = engine.RemoveImage(ctx, "busybox:1", false)
	})

	file := `
services:
  web: {image: 'busybox:${TAG}', command: sh -c 'echo $$VERSION >> /data/versions; exec sleep 600', init: true, environment: {VERSION: '${VERSION}'}, volumes: ['data:/data'], ` + testLabels + `}
volumes: {data: {` + testLabels + `}}
networks: {default: {` + testLabels + `}}
`
	first := Request{Source: Source{Name: name, File: file, Variables: "TAG=1\nVERSION=1\n"}, New: true, Pull: true}
	if d := deployed(ctx, t, s, first); d.State != store.StackDeployed || len(d.Services) != 1 || d.Services[0].Step != docker.StepCreated {
		t.Fatalf("the first deployment: %+v, %+v\n%s", d, d.Problem, logs)
	}
	// Something that does not start.
	broken := Request{Source: Source{Name: name, File: strings.Replace(file, "exec sleep 600", "exit 4", 1), Variables: "TAG=1\nVERSION=2\n"}}
	if d := deployed(ctx, t, s, broken); d.State != store.StackFailed || d.Problem == nil || !d.Problem.Restored {
		t.Errorf("a broken one: %+v, %+v", d, d.Problem)
	}
	stack, err := s.Get(ctx, name)
	if err != nil || stack.Running != 1 || len(stack.Volumes) != 1 || len(stack.Networks) != 1 {
		t.Errorf("the stack: %+v, %v", stack, err)
	}
	if got := output(ctx, t, engine, name+"-web-1", "sh", "-c", "echo $VERSION"); got != "1" {
		t.Errorf("the container has the version %q", got)
	}
	third := Request{Source: Source{Name: name, File: file, Variables: "TAG=1\nVERSION=3\n"}}
	if d := deployed(ctx, t, s, third); d.State != store.StackDeployed || d.Services[0].Step != docker.StepReplaced {
		t.Errorf("a good one: %+v, %+v", d, d.Problem)
	}
	texts, err := s.Texts(ctx, name)
	if err != nil || texts.Previous == nil || texts.Previous.Variables != first.Variables {
		t.Errorf("the texts: %+v, %v", texts, err)
	}
	if got := output(ctx, t, engine, name+"-web-1", "sort", "-u", "/data/versions"); strings.Join(strings.Fields(got), " ") != "1 2 3" {
		t.Errorf("the volume has %q", got)
	}

	if err := s.Remove(ctx, name, false, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Volume(ctx, name+"_data"); err != nil {
		t.Errorf("the volume is gone: %v", err)
	}
	if _, err := s.Get(ctx, name); err == nil {
		t.Error("the stack is still there")
	}
}

// What the command of Docker Compose leaves in Docker: the same labels, and
// some more. The stack takes it, with its data.
func TestIntegrationImportAProject(t *testing.T) {
	engine, ctx, name := realEngine(t)
	s, _, stop := start(t, filepath.Join(t.TempDir(), "data"), engine)
	defer stop()
	everything := docker.ChangeOptions{AllowHostAccess: true}
	if !openssh.Given("busybox:stable") {
		if err := engine.PullImage(ctx, "busybox:stable", nil, everything, func(docker.PullProgress) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	labels := func(more ...string) map[string]string {
		out := map[string]string{"io.opendeploy.test": "1", "com.docker.compose.project": name, "com.docker.compose.version": "2.40.0", "com.docker.compose.config-hash": strings.Repeat("a", 64)}
		for i := 0; i < len(more); i += 2 {
			out["com.docker.compose."+more[i]] = more[i+1]
		}
		return out
	}
	if _, err := engine.CreateNetwork(ctx, docker.NetworkSpec{Name: name + "_default", Labels: labels("network", "default")}, everything); err != nil {
		t.Fatal(err)
	}
	if err := engine.CreateVolume(ctx, docker.VolumeSpec{Name: name + "_data", Labels: labels("volume", "data")}, everything); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.CreateContainer(ctx, docker.ContainerSpec{
		Name: name + "-web-1", Image: "busybox:stable", Command: []string{"sh", "-c", "echo precious > /data/file; exec sleep 600"}, Init: true,
		Networks: []string{name + "_default"}, Mounts: []docker.MountSpec{{Type: docker.MountVolume, Source: name + "_data", Target: "/data"}},
		Labels: labels("service", "web", "container-number", "1", "oneoff", "False", "depends_on", ""),
	}, everything); err != nil {
		t.Fatal(err)
	}

	request := Request{New: true, Source: Source{Name: name, File: `
services:
  web: {image: 'busybox:stable', command: sleep 600, init: true, volumes: ['data:/data'], ` + testLabels + `}
volumes: {data: {` + testLabels + `}}
networks: {default: {` + testLabels + `}}
`}}
	if err := s.Deploy(ctx, request, docker.ChangeOptions{}); err == nil || !strings.Contains(err.Error(), "stack.exists_outside") {
		t.Fatalf("without saying it: %v", err)
	}
	request.Import = true
	if d := deployed(ctx, t, s, request); d.State != store.StackDeployed || d.Services[0].Step != docker.StepReplaced {
		t.Fatalf("import: %+v, %+v", d, d.Problem)
	}
	if got := output(ctx, t, engine, name+"-web-1", "cat", "/data/file"); got != "precious" {
		t.Errorf("the volume has %q", got)
	}
	request.New, request.Import = false, false
	if d := deployed(ctx, t, s, request); d.State != store.StackDeployed || d.Services[0].Step != docker.StepUnchanged {
		t.Errorf("again: %+v, %+v", d, d.Problem)
	}
	if err := s.Remove(ctx, name, true, docker.ChangeOptions{}); err != nil {
		t.Error(err)
	}
}
