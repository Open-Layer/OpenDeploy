//go:build integration

package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"testing"
)

// makeInPodman asks Podman for something that the panel never makes: a pod, or
// a container in it. It returns the identifier.
func makeInPodman(ctx context.Context, t *testing.T, c *Client, path string, body any) string {
	t.Helper()
	content, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return c.api.Dialer()(ctx) }}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://podman/v"+c.api.kind.libpodVersion()+"/libpod"+path, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, _ := io.ReadAll(response.Body)
	var made struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(answer, &made); err != nil || made.ID == "" {
		t.Fatalf("%s: %d %s", path, response.StatusCode, answer)
	}
	return made.ID
}

func TestIntegrationPods(t *testing.T) {
	c, ctx := engine(t)
	if !isPodman(ctx, t, c) {
		if _, err := c.Pods(ctx); !errors.Is(err, ErrNoPods) {
			t.Errorf("Docker has pods: %v", err)
		}
		return
	}
	needImage(ctx, t, c)
	name := testName(t)
	id := makeInPodman(ctx, t, c, "/pods/create", map[string]any{"name": name, "labels": testLabels, "portmappings": []map[string]any{{"container_port": 80, "host_port": 18080, "host_ip": "127.0.0.1"}}})
	cleanup(t, func(ctx context.Context) { _ = c.RemovePod(ctx, id, RemoveOptions{Force: true, AllowHostAccess: true}) })
	for _, one := range []string{"web", "db"} {
		makeInPodman(ctx, t, c, "/containers/create", map[string]any{"name": name + "-" + one, "pod": name, "image": shellImage, "command": []string{"sleep", "600"}, "labels": testLabels, "init": true})
	}

	pod, err := c.Pod(ctx, name)
	if err != nil || pod.ID != id || pod.State != "created" || len(pod.Containers) != 2 || pod.Containers[0].Name != name+"-db" || pod.Containers[0].State != StateCreated {
		t.Errorf("a new pod is %+v, %v", pod, err)
	}
	if want := []PublishedPort{{HostIP: "127.0.0.1", HostPort: 18080, ContainerPort: 80, Protocol: "tcp"}}; !slices.Equal(pod.Ports, want) {
		t.Errorf("its ports are %+v", pod.Ports)
	}
	// Again changes nothing, and it is not an error.
	for range 2 {
		if err := c.ControlPod(ctx, name, ActionStart, ChangeOptions{}); err != nil {
			t.Fatalf("start: %v", err)
		}
	}
	state := func(want string) {
		t.Helper()
		if pod, err = c.Pod(ctx, name); err != nil || pod.State != want {
			t.Errorf("the pod is %+v, %v, not %s", pod, err, want)
		}
	}
	state("running")

	list, err := c.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.Pod != "" {
			t.Logf("in a pod: %s (%s), %s, ports %+v", item.Name, item.Image, item.State, item.Ports)
		}
	}
	web, err := c.Container(ctx, name+"-web")
	if err != nil || web.Pod != name || len(web.HostAccess) != 0 {
		t.Errorf("a container of the pod: %+v, %v", web, err)
	}
	t.Logf("its networks are %q, and its first process %v", web.Spec.Networks, web.Spec.Init)
	changed := web.Spec
	changed.Env = append(changed.Env, EnvVar{Name: "A", Value: "b"})
	if _, err := c.ReplaceContainer(ctx, web.ID, changed, ChangeOptions{}); !errors.Is(err, ErrInPod) {
		t.Errorf("a change that takes it out of the pod: %v", err)
	}

	if err := c.ControlContainer(ctx, name+"-db", ActionStop, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	state("degraded")
	if err := c.ControlPod(ctx, name, ActionRestart, ChangeOptions{}); err != nil {
		t.Errorf("restart: %v", err)
	}
	state("running")
	if err := c.RemovePod(ctx, name, RemoveOptions{}); !errors.Is(err, ErrConflict) {
		t.Errorf("deleting a pod that runs: %v", err)
	}
	if err := c.ControlContainer(ctx, name+"-web", ActionStop, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	state("degraded")
	for range 2 {
		if err := c.ControlPod(ctx, name, ActionStop, ChangeOptions{}); err != nil {
			t.Errorf("stop: %v", err)
		}
	}
	state("exited")
	if err := c.RemovePod(ctx, name, RemoveOptions{}); err != nil {
		t.Errorf("remove: %v", err)
	}
	if _, err := c.Pod(ctx, name); !errors.Is(err, ErrNotFound) {
		t.Errorf("the pod is still there: %v", err)
	}
	if _, err := c.Container(ctx, web.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("its container is still there: %v", err)
	}
}

// Linux keeps the ports under 1024 for root, and the panel says it.
func TestIntegrationPortsWithoutRoot(t *testing.T) {
	c, ctx := engine(t)
	info, err := c.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Rootless {
		return
	}
	needImage(ctx, t, c)
	name := testName(t)
	cleanup(t, func(ctx context.Context) { _ = c.RemoveContainer(ctx, name, RemoveOptions{Force: true}) })
	spec := ContainerSpec{Name: name, Image: shellImage, Command: []string{"sleep", "60"}, Labels: testLabels, Ports: []PublishedPort{{HostIP: "127.0.0.1", HostPort: 80, ContainerPort: 80}}}
	if _, err := c.CreateContainer(ctx, spec, ChangeOptions{}); !errors.Is(err, ErrPortNeedsRoot) {
		t.Errorf("a port of root: %v", err)
	}

	_ = c.RemoveContainer(ctx, name, RemoveOptions{Force: true})
	spec.Ports[0].HostPort = 18081
	if _, err := c.CreateContainer(ctx, spec, ChangeOptions{}); err != nil {
		t.Errorf("another port: %v", err)
	}
}
