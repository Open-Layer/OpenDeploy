package docker

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestSandboxPlan(t *testing.T) {
	until := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	spec := SandboxSpec{Name: "try", Image: "python:3", Owner: 7, CPUs: 1.5, Memory: 1 << 29, Life: 90 * time.Second, Env: []EnvVar{{Name: "A", Value: "b=c"}}}
	plan, err := sandboxPlan(spec, "", until)
	if err != nil {
		t.Fatal(err)
	}
	host := plan.host
	if plan.name != "opendeploy-sandbox-try" || !IsTemporary(plan.name) || plan.config.Cmd[0] != "90" || plan.config.Env[0] != "A=b=c" {
		t.Errorf("%q %+v", plan.name, plan.config)
	}
	if host.NetworkMode != "none" || !host.AutoRemove || host.Privileged || len(host.CapAdd)+len(host.Binds)+len(host.Mounts)+len(host.PortBindings) != 0 ||
		!slices.Contains(host.SecurityOpt, "no-new-privileges") || !slices.Contains(host.CapDrop, "NET_RAW") {
		t.Errorf("%+v", host)
	}
	if host.Memory != 1<<29 || host.MemorySwap != 1<<29 || host.NanoCPUs != 1.5e9 || *host.PidsLimit != sandboxProcesses {
		t.Errorf("the limits are %+v", host.Resources)
	}
	// It is what anybody can create, so whoever creates containers can also stop
	// it or open a terminal in it.
	if reasons, err := newDaemon(t).client("").hostAccess(t.Context(), "", host); err != nil || len(reasons) > 0 {
		t.Errorf("%q, %v", reasons, err)
	}

	spec.Internet, spec.Port = true, 8000
	for _, public := range []bool{false, true} {
		spec.Public = public
		plan, err = sandboxPlan(spec, sandboxNetwork, until)
		if err != nil {
			t.Fatal(err)
		}
		if plan.host.NetworkMode != sandboxNetwork || len(plan.host.PortBindings) != 1 {
			t.Errorf("%+v", plan.host)
		}
		for port, bindings := range plan.host.PortBindings {
			if port.String() != "8000/tcp" || bindings[0].HostPort != "" || bindings[0].HostIP.IsValid() == public {
				t.Errorf("public %t: %s %+v", public, port, bindings)
			}
		}
	}
}

func TestSandboxesOfAnEngine(t *testing.T) {
	d := newDaemon(t)
	d.image("python:3", map[string]any{"Labels": map[string]string{sandboxLabel: `{"owner":1}`, composeProject: "shop"}})
	c := d.client("")
	before := time.Now()
	one, err := c.OpenSandbox(t.Context(), SandboxSpec{Name: "one", Image: "python:3", Owner: 7, CPUs: 1, Memory: 1 << 29, Life: time.Minute, Internet: true, Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if one.Name != "one" || one.Owner != 7 || one.Memory != 1<<29 || !one.Internet || one.Port != 80 || one.Until.Before(before.Add(time.Minute-time.Second)) {
		t.Errorf("%+v", one)
	}
	if found := d.find("opendeploy-sandbox-one"); found.Config.Labels[composeProject] != "" {
		t.Errorf("it is of the stack %q", found.Config.Labels[composeProject])
	}
	if _, err := c.OpenSandbox(t.Context(), SandboxSpec{Name: "one", Image: "python:3", Life: time.Minute}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the same name answered %v", err)
	}
	if _, err := c.OpenSandbox(t.Context(), SandboxSpec{Name: "two", Image: "nothing:3", Life: time.Minute}); !errors.Is(err, ErrImageMissing) && !errors.Is(err, ErrNotFound) {
		t.Errorf("an image that is not there answered %v", err)
	}

	// The label alone is not a sandbox, and neither is one that somebody changed.
	d.add("web", "nginx:1", func(c *container.InspectResponse) { c.Config.Labels = map[string]string{sandboxLabel: `{"owner":7}`} })
	d.add("opendeploy-sandbox-power", "nginx:1", func(c *container.InspectResponse) {
		c.Config.Labels = map[string]string{sandboxLabel: `{"owner":7}`}
		c.HostConfig.Privileged = true
	})
	all, err := c.Sandboxes(t.Context())
	if err != nil || slices.ContainsFunc(all, func(s Sandbox) bool { return s.Name != "one" && s.Name != "power" }) || len(all) != 2 {
		t.Errorf("%+v, %v", all, err)
	}
	var access *HostAccessError
	if _, err := c.RunInSandbox(t.Context(), "power", SandboxRun{Command: []string{"ls"}, Limit: time.Second}); !errors.As(err, &access) {
		t.Errorf("a container with access to the server answered %v", err)
	}
	for _, name := range []string{"web", "nothing", ""} {
		if _, err := c.RunInSandbox(t.Context(), name, SandboxRun{Command: []string{"ls"}, Limit: time.Second}); !errors.Is(err, ErrNotFound) {
			t.Errorf("running in %q answered %v", name, err)
		}
		if err := c.CloseSandbox(t.Context(), name); !errors.Is(err, ErrNotFound) {
			t.Errorf("closing %q answered %v", name, err)
		}
	}
	if err := c.CloseSandbox(t.Context(), "one"); err != nil || d.find("opendeploy-sandbox-one") != nil {
		t.Errorf("close: %v", err)
	}
}

// Nobody without access to the server puts something where the sandboxes are, or
// a sandbox where the applications are.
func TestSandboxesAreApart(t *testing.T) {
	d := newDaemon(t)
	d.image("nginx:1", nil)
	d.add("opendeploy-sandbox-one", "nginx:1", nil)
	d.add("mine", "nginx:1", nil)
	c := d.client("")
	refused := func(what string, err error) {
		t.Helper()
		var access *HostAccessError
		if !errors.As(err, &access) || !slices.Contains(access.Reasons, HostPanel) {
			t.Errorf("%s answered %v", what, err)
		}
	}
	_, err := c.CreateContainer(t.Context(), ContainerSpec{Name: "opendeploy-sandbox-two", Image: "nginx:1"}, ChangeOptions{})
	refused("the name of a sandbox", err)
	_, err = c.CreateContainer(t.Context(), ContainerSpec{Name: "new", Image: "nginx:1", Networks: []string{sandboxNetwork}}, ChangeOptions{})
	refused("the network of the sandboxes", err)
	refused("entering the network", c.ConnectNetwork(t.Context(), sandboxNetwork, NetworkConnection{Container: "mine"}, ChangeOptions{}))
	refused("a sandbox in another network", c.ConnectNetwork(t.Context(), "shop", NetworkConnection{Container: "opendeploy-sandbox-one"}, ChangeOptions{}))
	// With another name, nobody would know that it is one.
	free := specOf(t, c, "opendeploy-sandbox-one")
	free.Name = "free"
	_, err = c.ReplaceContainer(t.Context(), "opendeploy-sandbox-one", free, ChangeOptions{})
	refused("another name for a sandbox", err)
	_, err = c.CreateNetwork(t.Context(), NetworkSpec{Name: sandboxNetwork}, ChangeOptions{})
	refused("creating the network", err)
}

func TestBothEnds(t *testing.T) {
	for _, tc := range []struct {
		writes []string
		want   string
	}{
		{nil, ""},
		{[]string{"abc"}, "abc"},
		{[]string{"abcde", "fgh"}, "abcdefgh"},
		{[]string{"abcdefghijkl"}, "abcd\n[… 4 bytes …]\nijkl"},
		{[]string{"ab", "cdef", "ghijkl", "m"}, "abcd\n[… 5 bytes …]\njklm"},
	} {
		b := &bothEnds{size: 8}
		for _, text := range tc.writes {
			if n, err := b.Write([]byte(text)); n != len(text) || err != nil {
				t.Errorf("%d, %v", n, err)
			}
		}
		if got := string(b.content()); got != tc.want || (b.lost > 0) != strings.Contains(tc.want, "…") {
			t.Errorf("%q: %q, want %q", tc.writes, got, tc.want)
		}
	}
}
