package docker

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

// Somebody who can give names to the images changes the one of a name between the
// moment when the panel looks at it and the one when Docker uses it. The labels
// of the second one say that its containers are of a stack of others.
func TestAnImageThatChangesInTheMiddle(t *testing.T) {
	quick(t)
	forged := map[string]any{"Cmd": []string{"x"}, "Labels": map[string]string{composeProject: "shop", composeService: "web", composeNumber: "1", proxyLabel: "x"}}
	for name, change := range map[string]func(c *Client) error{
		"a new container": func(c *Client) error {
			_, err := c.CreateContainer(t.Context(), ContainerSpec{Name: "new", Image: "flip:1"}, ChangeOptions{})
			return err
		},
		"a container that changes": func(c *Client) error {
			spec := specOf(t, c, "mine")
			spec.Image = "flip:1"
			_, err := c.ReplaceContainer(t.Context(), "mine", spec, ChangeOptions{})
			return err
		},
		"a stack": func(c *Client) error {
			_, err := deploy(t, c, StackSpec{Name: "other", Key: []byte("k"), Services: []StackService{{Name: "web", Replicas: 1, NetworkMode: "none", Container: ContainerSpec{Image: "flip:1"}}}}, ChangeOptions{})
			return err
		},
	} {
		d := newDaemon(t)
		d.image("flip:1", map[string]any{"Cmd": []string{"x"}})
		mine := d.add("mine", "nginx:1", nil)
		c := d.client("")
		d.before = func(r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/containers/create") {
				d.images["flip:1"]["Config"] = forged
			}
			return true
		}
		err := change(c)
		d.before = nil
		if !errors.Is(err, ErrBusy) {
			t.Errorf("%s: %v", name, err)
		}
		if names := d.names(); !slices.Equal(names, []string{"mine running nginx:1"}) || d.find("mine").ID != mine {
			t.Errorf("%s: it left %q", name, names)
		}
		// Now that the panel sees the labels, they do not count.
		if err := change(c); err != nil {
			t.Errorf("%s, again: %v", name, err)
		}
		for _, item := range d.containers {
			if item.Config.Labels[composeProject] == "shop" || item.Config.Labels[proxyLabel] != "" {
				t.Errorf("%s: %s has the labels %q", name, item.Name, item.Config.Labels)
			}
		}
	}
}

// Anybody who can give a name to an image can leave one with the name that an
// administrator will use later, in a container with access to the server.
func TestAnImageThatSomebodyLeftForAnAdministrator(t *testing.T) {
	quick(t)
	ctx := context.Background()
	d := newDaemon(t)
	d.image("tools/agent:1", map[string]any{"Cmd": []string{"x"}})
	c := d.client("")
	create := func(name, image string, privileged bool) error {
		_, err := c.CreateContainer(ctx, ContainerSpec{Name: name, Image: image, Privileged: privileged}, everything)
		return err
	}
	stack := StackSpec{Name: "tools", Key: []byte("k"), Services: []StackService{
		{Name: "agent", Replicas: 1, NetworkMode: "none", Container: ContainerSpec{Image: "tools/agent:1", Privileged: true}},
		{Name: "web", Replicas: 1, NetworkMode: "none", Container: ContainerSpec{Image: "nginx:1"}},
	}}
	unsure := func(want ...string) {
		t.Helper()
		if plan, err := c.CheckStack(ctx, stack, everything); err != nil || !slices.Equal(plan.Unsure, want) {
			t.Errorf("the stack is not sure of %q, %v, want %q", plan.Unsure, err, want)
		}
	}
	pull := func(options ChangeOptions) {
		t.Helper()
		if err := c.PullImage(ctx, "tools/agent:1", nil, options, func(PullProgress) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}

	pull(ChangeOptions{})
	unsure("tools/agent:1")
	if err := create("one", "tools/agent:1", true); !errors.Is(err, ErrImageUnsure) || len(d.containers) != 0 {
		t.Errorf("an image that an operator downloaded: %v", err)
	}
	if err := create("free", "tools/agent:1", false); err != nil {
		t.Errorf("without access to the server: %v", err)
	}
	spec := specOf(t, c, "free")
	spec.Privileged = true
	if _, err := c.ReplaceContainer(ctx, "free", spec, everything); !errors.Is(err, ErrImageUnsure) || d.find("free").HostConfig.Privileged {
		t.Errorf("a container that gets the access: %v", err)
	}
	if err := create("exact", "sha256:tools/agent:1", true); err != nil {
		t.Errorf("by its identifier: %v", err)
	}

	pull(everything)
	unsure()
	// Another one has the name now.
	d.images["tools/agent:1"] = map[string]any{"Id": "sha256:another", "Config": map[string]any{"Cmd": []string{"x"}}}
	unsure("tools/agent:1")
	if err := create("one", "tools/agent:1", true); !errors.Is(err, ErrImageUnsure) {
		t.Errorf("after somebody changed it: %v", err)
	}
	pull(everything)
	if err := create("one", "tools/agent:1", true); err != nil {
		t.Errorf("an image that an administrator downloaded: %v", err)
	}
	// From here on, nobody else can give that name.
	c.downloaded = map[string]string{}
	unsure()
	if err := create("two", "docker.io/tools/agent:1", true); err != nil && !errors.Is(err, ErrImageMissing) {
		t.Errorf("a name that a container with access protects: %v", err)
	}
	if len(c.reserved) != 0 {
		t.Errorf("it still reserves %v", c.reserved)
	}
}

// An image and a person can write the label of the builds.
func TestCleaningTheBuildsOnlyDeletesTheOnesOfThePanel(t *testing.T) {
	d := newDaemon(t)
	d.add("tool", "nginx:1", func(c *container.InspectResponse) { c.Config.Labels = map[string]string{buildLabel: "x"} })
	d.add(buildVolumes+"one-builder", "nginx:1", func(c *container.InspectResponse) { c.Config.Labels = map[string]string{buildLabel: "x"} })
	for name, label := range map[string]string{"mine": buildLabel, buildVolumes + "one-code": buildLabel, "my-cache": buildCacheLabel, cacheVolumes + "one": buildCacheLabel} {
		d.volumes[name] = map[string]any{"Name": name, "Driver": "local", "Labels": map[string]string{label: "x"}}
	}
	for _, name := range []string{"mine", "my-cache"} {
		d.fail["delete volume "+name] = failure{http.StatusConflict, "volume is in use"}
	}
	c := d.client("")
	if err := errors.Join(c.CleanBuilds(t.Context()), c.ForgetBuilds(t.Context(), "x")); err != nil {
		t.Error(err)
	}
	want := []string{"delete volume " + buildVolumes + "one-code", "delete volume " + cacheVolumes + "one"}
	if got := slices.DeleteFunc(slices.Clone(d.steps), func(step string) bool { return !strings.HasPrefix(step, "delete volume") }); !slices.Equal(got, want) || !slices.Equal(d.names(), []string{"tool running nginx:1"}) {
		t.Errorf("it deleted %q, and left %q", got, d.names())
	}
}

func TestWhoDeletesAVolumeOfThePanel(t *testing.T) {
	d := newDaemon(t)
	c := d.client("")
	for _, name := range []string{ProxyName, buildVolumes + "one-code", cacheVolumes + "one", "mine"} {
		d.volumes[name] = map[string]any{"Name": name, "Driver": "local"}
		var access *HostAccessError
		if err := c.RemoveVolume(t.Context(), name, ChangeOptions{}); errors.As(err, &access) != (name != "mine") {
			t.Errorf("an operator with %s: %v", name, err)
		}
		d.volumes[name] = map[string]any{"Name": name, "Driver": "local"}
		if err := c.RemoveVolume(t.Context(), name, everything); err != nil {
			t.Errorf("an administrator with %s: %v", name, err)
		}
	}
}

// Podman obeys some labels, and an image can bring any of them.
func TestTheLabelsOfAnImageInAStack(t *testing.T) {
	quick(t)
	d := newDaemon(t)
	d.component = podmanEngine
	d.networks["podman"] = &network.Network{ID: "p", Name: "podman", Driver: "bridge"}
	forged := map[string]string{"PODMAN_SYSTEMD_UNIT": "ssh.service", "io.containers.autoupdate": "registry", composeProject + ".config_files": "/x", proxyLabel: "x", "own": "yes"}
	d.image("forged:1", map[string]any{"Cmd": []string{"x"}, "Labels": forged})
	c := d.client("")
	stack := StackSpec{Name: "shop", Key: []byte("k"), Services: []StackService{{Name: "web", Replicas: 1, NetworkMode: "none", Container: ContainerSpec{Image: "forged:1"}}}}
	if _, err := deploy(t, c, stack, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, item := range d.containers {
		for name := range forged {
			if got := item.Config.Labels[name]; (got != "") != (name == "own") {
				t.Errorf("%s has %s=%s", item.Name, name, got)
			}
		}
	}
	d.steps = nil
	if steps, err := deploy(t, c, stack, ChangeOptions{}); err != nil || slices.ContainsFunc(d.steps, func(step string) bool { return strings.HasPrefix(step, "create") }) {
		t.Errorf("again: %v, %v, %q", steps, err, d.steps)
	}
}
