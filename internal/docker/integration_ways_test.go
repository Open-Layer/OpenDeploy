//go:build integration

package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// The container of a copy can have the key of a place, or the data of the panel.
func TestIntegrationNobodyEntersACopy(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	copier, err := c.OpenCopier(ctx, CopierSpec{Image: shellImage, Owner: "tests"}, ChangeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer copier.Close()
	var access *HostAccessError
	if _, err := c.OpenTerminal(ctx, copier.ID(), TerminalOptions{Command: []string{"sh"}}); !errors.As(err, &access) {
		t.Errorf("a terminal: %v", err)
	}
	for _, action := range []Action{ActionStop, ActionPause, ActionRestart} {
		if err := c.ControlContainer(ctx, copier.ID(), action, ChangeOptions{}); !errors.As(err, &access) {
			t.Errorf("somebody can %s a copy: %v", action, err)
		}
	}
	if err := c.RemoveContainer(ctx, copier.ID(), RemoveOptions{Force: true}); !errors.As(err, &access) {
		t.Errorf("delete it: %v", err)
	}
	if found, err := c.Container(ctx, copier.ID()); err != nil || found.State != StateRunning {
		t.Errorf("the copy is %s, %v", found.State, err)
	}
}

// Podman takes in more ways than Docker what is of the server. Nobody without
// access to it can use them, and the engines refuse the rest.
func TestIntegrationWaysToTheServer(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	name := testName(t)
	cleanup(t, func(ctx context.Context) { _ = c.RemoveContainer(ctx, name, RemoveOptions{Force: true}) })
	secret := testVolume(ctx, t, c, nil)
	var access *HostAccessError

	stack := func(change func(s *StackService)) StackSpec {
		s := StackService{Name: "web", Replicas: 1, NetworkMode: "none", Container: ContainerSpec{Image: shellImage, Command: []string{"sleep", "60"}, Labels: testLabels}}
		change(&s)
		return StackSpec{Name: name, Key: []byte("test"), Services: []StackService{s}}
	}
	removeStackAtTheEnd(t, c, name)
	for what, change := range map[string]func(s *StackService){
		"the processes": func(s *StackService) { s.PIDMode = "ns:/proc/1/ns/pid" },
		"the memory":    func(s *StackService) { s.IPCMode = "ns:/proc/1/ns/ipc" },
		"the name":      func(s *StackService) { s.UTSMode = "ns:/proc/1/ns/uts" },
		"the users":     func(s *StackService) { s.UsersMode = "ns:/proc/1/ns/user" },
	} {
		if err := c.DeployStack(ctx, stack(change), ChangeOptions{}, func(StackProgress) {}); !errors.As(err, &access) {
			t.Errorf("%s of a process of the server: %v", what, err)
		}
	}
	for _, network := range []string{"ns:/proc/1/ns/net", "slirp4netns:allow_host_loopback=true", ProxyName + ":alias=x"} {
		if _, err := c.CreateContainer(ctx, ContainerSpec{Name: name, Image: shellImage, Labels: testLabels, Networks: []string{network}}, ChangeOptions{}); !errors.As(err, &access) {
			t.Errorf("the network %s: %v", network, err)
		}
	}

	// With Docker this is a folder with a strange name.
	err := c.DeployStack(ctx, stack(func(s *StackService) {
		s.Mounts = []StackMount{{MountSpec: MountSpec{Type: MountVolume, Target: "/x,source=" + secret}}}
	}), ChangeOptions{}, func(StackProgress) {})
	if podman := isPodman(ctx, t, c); podman != errors.Is(err, ErrInvalid) || !podman && err != nil {
		t.Errorf("a path with a comma: %v", err)
	}
	if users, err := c.VolumeUsers(ctx, []string{secret}); err != nil || len(users) != 0 {
		t.Errorf("a container uses the volume of somebody else: %v, %v", users, err)
	}
}

// For Podman, an image that somebody built in the server is the first one with a
// short name.
func TestIntegrationAnImageOfTheServer(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	real, err := c.Image(ctx, shellImage)
	if err != nil {
		t.Fatal(err)
	}
	forged := testImage(ctx, t, c, testName(t)+":latest")
	local := "localhost/" + shellImage
	err = c.TagImage(ctx, forged, local, ChangeOptions{})
	if podman := isPodman(ctx, t, c); podman != errors.Is(err, ErrNameReserved) || !podman && err != nil {
		t.Errorf("an operator gives the name: %v", err)
	}
	if err := c.TagImage(ctx, forged, local, everything); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _, _ = c.RemoveImage(ctx, local, true) })
	if found, err := c.Image(ctx, shellImage); err != nil || found.ID != real.ID {
		t.Errorf("%s is %s, %v, want %s", shellImage, found.ID, err, real.ID)
	}
	box := testContainer(ctx, t, c, ContainerSpec{}, ChangeOptions{})
	if found, err := c.Container(ctx, box.Name); err != nil || found.ImageID != real.ID || found.Spec.Image != shellImage {
		t.Errorf("the container has the image %s, %s, %v", found.Spec.Image, found.ImageID, err)
	}
	stack := testName(t)
	id, text, err := testBuild(ctx, t, c, BuildSpec{
		Name: stack + ":1", Stack: stack, Service: "web", Dockerfile: "Dockerfile", Bases: []string{shellImage}, Fresh: true,
		Code: testCode(map[string]string{"Dockerfile": "FROM " + shellImage + "\nCOPY Dockerfile /copy\n"}),
	}, everything)
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if built, err := c.Image(ctx, id); err != nil || built.Labels[testLabel] != "" {
		t.Errorf("the build started from the image of somebody else: %+v, %v", built.Labels, err)
	}
}

// Whoever can give names to the images can leave one for an administrator.
func TestIntegrationAnImageThatSomebodyLeft(t *testing.T) {
	c, ctx := engine(t)
	needImage(ctx, t, c)
	tag := testName(t) + ":1"
	if err := c.TagImage(ctx, shellImage, tag, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _, _ = c.RemoveImage(ctx, tag, true) })
	image, err := c.Image(ctx, tag)
	if err != nil {
		t.Fatal(err)
	}
	spec := ContainerSpec{Name: testName(t), Image: tag, Command: []string{"sleep", "60"}, Labels: testLabels, Mounts: []MountSpec{{Type: MountBind, Source: "/etc/hostname", Target: "/of-the-server", ReadOnly: true}}}
	cleanup(t, func(ctx context.Context) {
		_ = c.RemoveContainer(ctx, spec.Name, RemoveOptions{Force: true, AllowHostAccess: true})
	})
	if _, err := c.CreateContainer(ctx, spec, everything); !errors.Is(err, ErrImageUnsure) {
		t.Errorf("by its name: %v", err)
	}
	if _, err := c.Container(ctx, spec.Name); !errors.Is(err, ErrNotFound) {
		t.Errorf("it left the container: %v", err)
	}
	stack := StackSpec{Name: testName(t), Key: []byte("test"), Services: []StackService{{Name: "web", Replicas: 1, NetworkMode: "none", Container: ContainerSpec{Image: tag}, Mounts: []StackMount{{MountSpec: spec.Mounts[0]}}}}}
	if plan, err := c.CheckStack(ctx, stack, everything); err != nil || !slices.Equal(plan.Unsure, []string{tag}) {
		t.Errorf("a stack is not sure of %q, %v", plan.Unsure, err)
	}
	spec.Image = image.ID
	if _, err := c.CreateContainer(ctx, spec, everything); err != nil {
		t.Errorf("by its identifier: %v", err)
	}
}

// BuildKit does not give the server to a Dockerfile, and Buildah does.
func TestIntegrationADockerfileAsksForTheServer(t *testing.T) {
	c, ctx := engine(t)
	name := testName(t)
	build := func(tag, file, text string, options ChangeOptions) (string, error) {
		_, said, err := testBuild(ctx, t, c, BuildSpec{
			Name: name + ":" + tag, Stack: name, Service: "web", Dockerfile: file,
			Code: testCode(map[string]string{file: "FROM busybox:stable\nRUN echo " + time.Now().String() + "\n" + text}),
		}, options)
		return said, err
	}
	podman := isPodman(ctx, t, c)
	const steps = "RUN --network=host cat /proc/net/dev\n"
	var access *HostAccessError
	said, err := build("1", "Dockerfile", steps, ChangeOptions{})
	if err == nil || podman && (!errors.As(err, &access) || !slices.Equal(access.Reasons, []string{HostNetwork}) || !strings.Contains(said, "ERROR: ")) {
		t.Errorf("a step with the network of the server: %v\n%s", err, said)
	}
	if !podman {
		return
	}
	if said, err := build("2", "Dockerfile", steps, everything); err != nil {
		t.Errorf("an administrator cannot: %v\n%s", err, said)
	}
	if said, err := build("3", "Dockerfile.in", "#include \"/etc/hostname\"\n", everything); !errors.Is(err, ErrBuild) || !strings.Contains(said, "Use another name") {
		t.Errorf("a Dockerfile for the preprocessor of C: %v\n%s", err, said)
	}
	if said, err := build("4", "Dockerfile", "COPY --from=dir:/srv/image / /\n", ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("an image that is a folder of the server: %v\n%s", err, said)
	}
}
