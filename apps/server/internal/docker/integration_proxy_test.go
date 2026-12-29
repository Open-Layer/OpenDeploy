//go:build integration

package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/client"
)

// caddyConfig sends everything of plain HTTP to an address. It tries again as the
// configuration of the panel does, in internal/proxy: right after a change of
// networks, Podman can take some seconds to find a container by its name.
func caddyConfig(to string) []byte {
	return []byte(`{"admin":{"listen":"` + ProxyAdmin + `","config":{"persist":false}},"apps":{"http":{"servers":{"plain":{"listen":[":80"],"routes":[{"handle":[{"handler":"reverse_proxy","load_balancing":{"try_duration":"5s","try_interval":"250ms"},"upstreams":[{"dial":"` + to + `"}]}]}]}}}}}`)
}

// The proxy of a server: it starts, changes without stopping, enters and leaves
// the networks of the applications, and keeps working when a change is wrong.
//
// There is one on each server, so this test needs a server without one.
func TestIntegrationProxy(t *testing.T) {
	c, ctx := engine(t)
	if _, err := c.Proxy(ctx); !errors.Is(err, ErrNotFound) {
		t.Skipf("the server has a proxy: %v", err)
	}
	name := testName(t)
	needImage(ctx, t, c)
	for _, one := range []string{"-a", "-b"} {
		if _, err := c.CreateNetwork(ctx, NetworkSpec{Name: name + one, Labels: testLabels}, everything); err != nil {
			t.Fatal(err)
		}
		cleanup(t, func(ctx context.Context) { _ = c.RemoveNetwork(ctx, name+one) })
		_, err := c.CreateContainer(ctx, ContainerSpec{
			Name: name + one, Image: shellImage, Init: true, Labels: testLabels, Networks: []string{name + one},
			Command: []string{"sh", "-c", "mkdir /www; echo this is " + one + " > /www/index.html; exec httpd -f -p 3000 -h /www"},
		}, everything)
		if err != nil {
			t.Fatal(err)
		}
		cleanup(t, func(ctx context.Context) { _ = c.RemoveContainer(ctx, name+one, RemoveOptions{Force: true}) })
	}
	cleanup(t, func(ctx context.Context) {
		_ = c.RemoveProxy(ctx)
		_ = c.RemoveVolume(ctx, ProxyName, everything)
	})

	spec := ProxySpec{Address: "127.0.0.1", HTTPPort: 19880, HTTPSPort: 19843, Networks: []string{name + "-a", "it-is-not-there"}, Config: caddyConfig(name + "-a:3000")}
	if err := c.SetProxy(ctx, spec); err != nil {
		t.Fatal(err)
	}
	ask := func() string {
		t.Helper()
		found, err := c.theProxy(ctx)
		if err != nil {
			t.Fatal(err)
		}
		text, _, err := c.runInProxy(ctx, found.ID, "wget", "-q", "-O", "-", "http://127.0.0.1:80/")
		if err != nil {
			t.Fatal(err)
		}
		if _, code, _ := c.runInProxy(ctx, found.ID, "wget", "-q", "-T", "2", "-O", "-", "http://127.0.0.1:2019/config/"); code == 0 {
			t.Error("whoever shares its network can change its configuration")
		}
		return strings.TrimSpace(text)
	}
	if got := ask(); got != "this is -a" {
		t.Errorf("the proxy says %q", got)
	}
	first, err := c.Proxy(ctx)
	if err != nil || first.State != StateRunning || !slices.Equal(first.Networks, []string{name + "-a"}) {
		t.Errorf("the proxy is %+v, %v", first, err)
	}
	found, err := c.theProxy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reasons, err := c.hostAccess(ctx, found.ID, found.HostConfig); err != nil || len(reasons) == 0 {
		t.Errorf("an operator can change the proxy: %v, %v", reasons, err)
	}
	if text, _, _ := c.runInProxy(ctx, found.ID, "sh", "-c", "id -u; ls -ld /data /data/opendeploy/config.json; touch /x 2>&1; grep Cap /proc/self/status"); !strings.Contains(text, "10002") || !strings.Contains(text, "Read-only") {
		t.Errorf("the proxy runs with %s", text)
	} else {
		t.Log(text)
	}

	// Another application, without creating the container again.
	spec.Networks, spec.Config = []string{name + "-b"}, caddyConfig(name+"-b:3000")
	if err := c.SetProxy(ctx, spec); err != nil {
		t.Fatal(err)
	}
	second, err := c.Proxy(ctx)
	if got := ask(); err != nil || second.ID != first.ID || !slices.Equal(second.Networks, []string{name + "-b"}) || got != "this is -b" {
		t.Errorf("the proxy is %+v, %v, and says %q", second, err, got)
	}
	// One that Caddy does not accept.
	wrong := spec
	wrong.Config = []byte(`{"admin":{"listen":"` + ProxyAdmin + `"},"apps":{"nothing":{}}}`)
	if err := c.SetProxy(ctx, wrong); !errors.Is(err, ErrProxyConfig) || !strings.Contains(err.Error(), "nothing") {
		t.Errorf("a wrong configuration: %v", err)
	}
	if got := ask(); got != "this is -b" {
		t.Errorf("after a wrong configuration, it says %q", got)
	}

	// With another port there is another container, with the same volume.
	spec.HTTPPort = 19881
	if err := c.SetProxy(ctx, spec); err != nil {
		t.Fatal(err)
	}
	third, err := c.Proxy(ctx)
	if err != nil || third.ID == second.ID || ask() != "this is -b" {
		t.Errorf("the proxy is %+v, %v", third, err)
	}
	// With one that is in use, the one of before stays.
	taken := spec
	taken.HTTPPort = 22
	taken.Address = ""
	if info, err := c.Info(ctx); err != nil {
		t.Fatal(err)
	} else if info.Rootless {
		// Nobody can use the one of SSH there, taken or not.
		taken.HTTPPort = 19883
		testContainer(ctx, t, c, ContainerSpec{Ports: []PublishedPort{{HostIP: "127.0.0.1", HostPort: taken.HTTPPort, ContainerPort: 80}}}, everything)
	}
	if err := c.SetProxy(ctx, taken); !errors.Is(err, ErrPortTaken) {
		t.Errorf("a port in use: %v", err)
	}
	fourth, err := c.Proxy(ctx)
	if err != nil || fourth.ID != third.ID {
		t.Fatalf("the proxy is %+v, %v", fourth, err)
	}
	// It started again a moment ago, and its program needs another one.
	if err := c.proxyReady(ctx, fourth.ID); err != nil {
		t.Fatal(err)
	}
	if got := ask(); got != "this is -b" {
		t.Errorf("after a port in use, it says %q", got)
	}

	if _, err := c.api.ContainerStop(ctx, ProxyName, client.ContainerStopOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetProxy(ctx, spec); err != nil || ask() != "this is -b" {
		t.Errorf("a proxy that somebody stopped: %v", err)
	}
	if text, err := c.ProxyFile(ctx, "opendeploy/config.json"); err != nil || string(text) != string(spec.Config) {
		t.Errorf("the configuration is %s, %v", text, err)
	}
	// Docker finds a container also by the start of its identifier.
	places, err := c.ProxyPlaces(ctx, []ProxyTarget{{Container: name + "-b"}})
	if err != nil || places[0].Problem != "" || len(places[0].Hosts) != 1 || !strings.HasPrefix(places[0].Containers[0], places[0].Hosts[0]) {
		t.Fatalf("the application is at %+v, %v", places, err)
	}
	spec.Config = caddyConfig(places[0].Hosts[0] + ":3000")
	if err := c.SetProxy(ctx, spec); err != nil || ask() != "this is -b" {
		t.Errorf("an application by its identifier: %v", err)
	}

	// Nothing reaches the proxy without its network, and it comes back.
	if err := c.RemoveNetwork(ctx, ProxyName); !errors.Is(err, ErrConflict) {
		t.Errorf("somebody deleted its network: %v", err)
	}
	if err := c.leave(ctx, ProxyName, ProxyName); err != nil {
		t.Fatal(err)
	}
	if err := c.SetProxy(ctx, spec); err != nil || ask() != "this is -b" {
		t.Errorf("a proxy that somebody took out of its network: %v", err)
	}
	if _, err := c.api.ContainerStop(ctx, ProxyName, client.ContainerStopOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveNetwork(ctx, ProxyName); !errors.Is(err, ErrConflict) {
		t.Errorf("somebody deleted its network while it is stopped: %v", err)
	}
	// Podman never deletes the network of a container, even if it is stopped.
	_, err = c.api.NetworkRemove(ctx, ProxyName, client.NetworkRemoveOptions{})
	if (err != nil) != isPodman(ctx, t, c) {
		t.Fatal(err)
	}
	if err := c.SetProxy(ctx, spec); err != nil || ask() != "this is -b" {
		t.Errorf("a proxy whose network is gone: %v", err)
	}
	// Its network can go away, although the proxy is there.
	if err := c.RemoveContainer(ctx, name+"-b", RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveNetwork(ctx, name+"-b"); err != nil {
		t.Error(err)
	}
	if last, err := c.Proxy(ctx); err != nil || len(last.Networks) != 0 {
		t.Errorf("the proxy did not leave the network: %+v, %v", last, err)
	}
	if err := c.RemoveProxy(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Proxy(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("the proxy is still there: %v", err)
	}
}
