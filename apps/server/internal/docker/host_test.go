package docker

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestThePanelKnowsWhoInstalledIt(t *testing.T) {
	script := map[string]string{composeProject: "opendeploy", composeProject + ".working_dir": "/opt/opendeploy"}
	for name, one := range map[string]struct {
		container, image string
		labels           map[string]string
		want             PanelContainer
	}{
		"the script with Docker":  {"opendeploy-opendeploy-1", "ghcr.io/open-layer/opendeploy:1.2.0", script, PanelContainer{"opendeploy-opendeploy-1", "ghcr.io/open-layer/opendeploy", true}},
		"the script with Podman":  {"opendeploy", "ghcr.io/open-layer/opendeploy:1.2.0", map[string]string{"PODMAN_SYSTEMD_UNIT": "opendeploy.service"}, PanelContainer{"opendeploy", "ghcr.io/open-layer/opendeploy", true}},
		"a registry with a port":  {"opendeploy", "registry.test:5000/opendeploy:1.2.0", script, PanelContainer{"opendeploy", "registry.test:5000/opendeploy", true}},
		"the code of the project": {"opendeploy-opendeploy-1", "opendeploy:dev", map[string]string{composeProject: "opendeploy", composeProject + ".working_dir": "/root/OpenDeploy/deploy"}, PanelContainer{"opendeploy-opendeploy-1", "opendeploy", false}},
		"a command of somebody":   {"panel", "ghcr.io/open-layer/opendeploy@sha256:" + strings.Repeat("a", 64), nil, PanelContainer{"panel", "", false}},
	} {
		got := panelOf(container.InspectResponse{Name: "/" + one.container, Config: &container.Config{Image: one.image, Labels: one.labels}})
		if got != one.want {
			t.Errorf("%s: %+v, want %+v", name, got, one.want)
		}
	}
	d := newDaemon(t)
	if _, err := d.client("").PanelContainer(t.Context()); !errors.Is(err, ErrNotFound) {
		t.Errorf("outside of a container: %v", err)
	}
}

func TestAnUpgradeRunsOutsideOfThePanel(t *testing.T) {
	d := newDaemon(t)
	d.image("host", map[string]any{"Labels": map[string]string{hostHelper.label: hostHelper.version}})
	const known, name = "sha256:host", "ghcr.io/open-layer/opendeploy:1.3.0"
	self := d.add("opendeploy-opendeploy-1", "nginx:1", nil)
	c := d.client(self[:12])
	upgrade := Upgrade{Repository: "ghcr.io/open-layer/opendeploy", Version: "1.3.0", Language: "es"}

	// An image that is not the version of its name, and one without the script.
	d.image(name, map[string]any{"Labels": map[string]string{imageVersion: "1.2.0"}})
	if _, err := c.StartUpgrade(t.Context(), known, upgrade, nil); !errors.Is(err, ErrNoInstaller) {
		t.Errorf("another version: %v", err)
	}
	d.image(name, map[string]any{"Labels": map[string]string{imageVersion: "1.3.0"}})
	if _, err := c.StartUpgrade(t.Context(), known, upgrade, nil); !errors.Is(err, ErrNoInstaller) {
		t.Errorf("without the script: %v", err)
	}
	if left := d.names(); len(left) != 1 {
		t.Errorf("what read the image stays: %v", left)
	}
	if job, err := c.UpgradeJob(t.Context()); job != nil || err != nil {
		t.Errorf("without an upgrade: %+v, %v", job, err)
	}

	d.files["sha256:"+name+" /install.sh"] = "echo the script"
	image, err := c.StartUpgrade(t.Context(), known, upgrade, nil)
	if err != nil || image != known {
		t.Fatalf("%q, %v", image, err)
	}
	if !slices.Contains(d.steps, "pull "+name) {
		t.Errorf("it did not download it: %v", d.steps)
	}
	job, err := c.UpgradeJob(t.Context())
	if err != nil || job == nil || job.Version != "1.3.0" || !job.Running {
		t.Fatalf("the upgrade is %+v, %v", job, err)
	}
	found := d.containers[job.ID]
	container := strings.TrimPrefix(found.Name, "/")
	if host := found.HostConfig; !host.Privileged || !host.PidMode.IsHost() || !host.UsernsMode.IsHost() || host.NetworkMode != "none" || len(host.Binds)+len(host.Mounts) != 0 {
		t.Errorf("it has %+v", host)
	}
	if !IsTemporary(container) || !strings.HasPrefix(d.files[container+" /opendeploy/install.sh"], "echo the script ") {
		t.Errorf("%s has %v", container, d.files)
	}
	// The script reads what comes from the panel as arguments, and never as a text.
	command := append(slices.Clone(found.Config.Entrypoint), found.Config.Cmd...)
	if !slices.Equal(command, []string{"/bin/sh", "-c", upgradePanel, "sh", "--version", "1.3.0", "--lang", "es"}) {
		t.Errorf("it runs %q", command)
	}
	// Another panel of the same engine does not know it.
	other := d.add("another", "nginx:1", nil)
	if job, err := d.client(other[:12]).UpgradeJob(t.Context()); job != nil || err != nil {
		t.Errorf("another panel sees %+v, %v", job, err)
	}

	d.logs = append([]byte{2, 0, 0, 0, 0, 0, 0, 9}, "Stopped: "...)
	found.State.Running, found.State.Status, found.State.ExitCode = false, "exited", 1
	if job, err = c.UpgradeJob(t.Context()); err != nil || job.Running || job.ExitCode != 1 || job.Said != "Stopped:" {
		t.Errorf("after it: %+v, %v", job, err)
	}
	if err := c.CloseServerTerminals(t.Context()); err != nil || d.find(container) == nil {
		t.Errorf("closing the terminals deleted it: %v", err)
	}
	if err := c.ForgetUpgrade(t.Context(), job); err != nil || d.find(container) != nil {
		t.Errorf("it stays: %v", err)
	}
	if err := c.ForgetUpgrade(t.Context(), job); err != nil {
		t.Errorf("forgetting it twice: %v", err)
	}
}

func TestATerminalOfTheServerNeedsRoot(t *testing.T) {
	d := newDaemon(t)
	d.security = []string{"name=rootless"}
	if _, _, err := d.client("").OpenServerTerminal(t.Context(), "", 80, 24); !errors.Is(err, ErrNoHost) || len(d.steps) != 0 {
		t.Errorf("without root: %v, after %v", err, d.steps)
	}
	if _, err := d.client("").StartUpgrade(t.Context(), "", Upgrade{Repository: "x", Version: "1.0.0"}, nil); !errors.Is(err, ErrNoHost) {
		t.Errorf("an upgrade without root: %v", err)
	}

	// The ones that a panel left end, and only its own.
	d = newDaemon(t)
	labels := func(use, panel string) func(c *container.InspectResponse) {
		return func(c *container.InspectResponse) {
			c.Config.Labels = map[string]string{hostLabel: use, panelLabel: panel}
		}
	}
	d.add(hostName+"mine", "nginx:1", labels(hostTerminal, ""))
	d.add(hostName+"read", "nginx:1", labels(hostRead, ""))
	d.add(hostName+"other", "nginx:1", labels(hostTerminal, "another"))
	d.add("forged", "nginx:1", labels(hostTerminal, ""))
	if err := d.client("").CloseServerTerminals(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := d.names(); len(left) != 2 || !strings.HasPrefix(left[0], "forged") || !strings.HasPrefix(left[1], hostName+"other") {
		t.Errorf("it left %v", left)
	}
	if name, ok := TaggedName("opendeploy/host:abc"); ok {
		t.Errorf("the panel looks for newer images of its own: %s", name)
	}
}
