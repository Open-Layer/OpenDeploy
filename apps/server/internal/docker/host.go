package docker

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

var (
	// ErrNoHost says that nobody can work on the server through its engine,
	// because the engine runs without root.
	ErrNoHost = errors.New("docker: the engine has no access to its server")
	// ErrNoInstaller says that an image of the panel does not have the script that
	// installs it, or is not the version that its name says.
	ErrNoInstaller = errors.New("docker: the image does not have the script that installs the panel")
)

// Host is what the panel does on its own server, outside of every container. Only
// an administrator asks for it. See docs/adr/0032-terminal-of-the-server.md and
// docs/adr/0033-update-the-panel.md.
type Host interface {
	// OpenServerTerminal opens a shell of root on the server. known is the image
	// that it used the last time, or empty. It returns the one of now, also with
	// an error.
	OpenServerTerminal(ctx context.Context, known string, cols, rows uint) (Terminal, string, error)
	// CloseServerTerminals ends the ones that a panel left when it stopped.
	CloseServerTerminals(ctx context.Context) error
	// PanelContainer describes the container of the panel. It fails with
	// ErrNotFound when the panel does not run in one.
	PanelContainer(ctx context.Context) (PanelContainer, error)
	// StartUpgrade starts another version of the panel in the place of this one,
	// and returns before it ends. known and the image are as in
	// OpenServerTerminal.
	StartUpgrade(ctx context.Context, known string, upgrade Upgrade, credentials *Credentials) (string, error)
	// UpgradeJob returns the upgrade that started last, or nil.
	UpgradeJob(ctx context.Context) (*UpgradeJob, error)
	// ForgetUpgrade deletes what an upgrade that ended left.
	ForgetUpgrade(ctx context.Context, job *UpgradeJob) error
}

// PanelContainer is the container of the panel.
type PanelContainer struct {
	Name string
	// Repository is the name of its image, without the version.
	Repository string
	// Installed says that the script of the project installed it, so the same
	// script updates it.
	Installed bool
}

// Upgrade is another version of the panel.
type Upgrade struct {
	// Repository and Version are the name of its image.
	Repository, Version string
	// Language is the one of what the script says: "en" or "es".
	Language string
}

// UpgradeJob is how an upgrade goes.
type UpgradeJob struct {
	ID, Version string
	Running     bool
	ExitCode    int
	StartedAt   time.Time
	// Said is the end of what the script said.
	Said string
}

const (
	hostName = "opendeploy-host-"
	// hostLabel says what a container of the server is for. The one of hostRead
	// never starts: the panel only reads a file of its image. panelLabel has the
	// name of the container of its panel, because two panels can share an engine.
	hostLabel      = "io.opendeploy.host"
	hostTerminal   = "terminal"
	hostUpgrade    = "upgrade"
	hostRead       = "read"
	panelLabel     = "io.opendeploy.host.panel"
	upgradeVersion = "io.opendeploy.host.version"
	// terminalLife is how long a terminal can be open, in seconds. It ends the ones
	// of a panel that is gone.
	terminalLife = 24 * 60 * 60
	// installFolder is where deploy/install.sh writes the settings of the panel,
	// and installUnit what it calls its service with Podman.
	installFolder = "/opt/opendeploy"
	installUnit   = "opendeploy.service"
	// installerFile is where the image of the panel has that script, and
	// maxInstaller how long it can be.
	installerFile = "/install.sh"
	maxInstaller  = 1 << 20
	// installerCopy is where the container that upgrades has it.
	installerCopy = "/opendeploy/install.sh"
	// imageVersion is where an image says its version.
	imageVersion = "org.opencontainers.image.version"
	maxSaid      = 200
)

// hostHelper only needs nsenter, which its base has. It is not renewed, as the one
// that restarts a server.
var hostHelper = newHelper("opendeploy/host", "io.opendeploy.host.image", "FROM "+helperBase+"\n", false)

// onTheServer runs a program among the ones of the server, and not in the
// container: with its files, its network and its processes.
var onTheServer = []string{"nsenter", "-t", "1", "-m", "-u", "-i", "-n", "--"}

// serverShell opens the shell that root has on the server. With systemd, it is not
// part of the container: its terminal is one of the server, and what somebody
// leaves in the background goes on, as with SSH.
const serverShell = `shell=$(getent passwd 0 2>/dev/null | cut -d : -f 7)
case "$shell" in "" | */nologin | */false) shell=/bin/sh ;; esac
if [ -d /run/systemd/system ] && systemd-run --help 2>/dev/null | grep -q -e --collect; then
  export SYSTEMD_TINT_BACKGROUND=0
  exec systemd-run --quiet --collect --wait --pty --description="Terminal of OpenDeploy" --property=User=root --property=WorkingDirectory=~ --property=KillMode=process -- "$shell" -l
fi
exec su -l`

// upgradePanel gives the script to the shell of the server. Its arguments are the
// ones of the script. With systemd, it is a service of the server: Podman cannot
// look at the health of the new panel from the processes of another container.
const upgradePanel = `exec nsenter -t 1 -m -u -i -n -- /bin/sh -c '
if [ -d /run/systemd/system ] && systemd-run --help 2>/dev/null </dev/null | grep -q -e --collect; then
  exec systemd-run --quiet --collect --wait --pipe --description="Update of OpenDeploy" --property=User=root -- /bin/sh -s -- "$@"
fi
exec /bin/sh -s -- "$@"' sh "$@" <` + installerCopy

// hostPlan is a container with the whole server.
func hostPlan(image, use, panel string, command ...string) blueprint {
	return blueprint{
		name: hostName + randomSuffix() + randomSuffix(),
		config: &container.Config{
			Image: image, User: "0:0", WorkingDir: "/", Entrypoint: command[:1], Cmd: command[1:],
			Labels: map[string]string{hostLabel: use, panelLabel: panel},
		},
		host: &container.HostConfig{
			Privileged: true, PidMode: "host", UsernsMode: "host", NetworkMode: "none",
			AutoRemove: use == hostTerminal,
			LogConfig:  container.LogConfig{Type: "none"},
		},
	}
}

// hostImage returns the image of those containers, when the engine can have them.
func (c *Client) hostImage(ctx context.Context, known string) (string, error) {
	info, err := c.Info(ctx)
	if err != nil {
		return known, err
	}
	if info.Rootless {
		return known, fmt.Errorf("%w: its containers run without root", ErrNoHost)
	}
	image, err := c.helperImage(ctx, hostHelper, known)
	if errors.Is(err, ErrBuild) {
		return known, fmt.Errorf("%w: %s", ErrFailed, Message(err))
	}
	if err != nil {
		return known, err
	}
	return image, nil
}

// panelName is the name of the container of the panel, or empty outside of one.
func (c *Client) panelName(ctx context.Context) (string, error) {
	panel, err := c.PanelContainer(ctx)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return panel.Name, err
}

// OpenServerTerminal opens a shell on the server of the engine.
func (c *Client) OpenServerTerminal(ctx context.Context, known string, cols, rows uint) (Terminal, string, error) {
	image, err := c.hostImage(ctx, known)
	if err != nil {
		return nil, image, err
	}
	panel, err := c.panelName(ctx)
	if err != nil {
		return nil, image, err
	}
	created, err := c.create(ctx, hostPlan(image, hostTerminal, panel, "sleep", strconv.Itoa(terminalLife)))
	if err != nil {
		return nil, image, err
	}
	helper := &copier{c: c, id: created.ID}
	if _, err := c.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		helper.Close()
		return nil, image, translate(err)
	}
	shell, err := c.openExec(ctx, created.ID, append(onTheServer[:len(onTheServer):len(onTheServer)], "/bin/sh", "-c", serverShell), "", cols, rows)
	if err != nil {
		helper.Close()
		return nil, image, err
	}
	return &serverTerminal{terminal: shell, helper: helper}, image, nil
}

// serverTerminal is a terminal whose container goes with it.
type serverTerminal struct {
	*terminal
	helper *copier
}

// Close ends the shell, as when the window of a client of SSH closes: without its
// container, its terminal is gone, and the server tells what runs in it.
func (t *serverTerminal) Close() error {
	t.closing.Do(func() {
		t.attached.Close()
		t.helper.Close()
	})
	return nil
}

// ofHost lists the containers of the server for a use, of this panel.
func (c *Client) ofHost(ctx context.Context, use string) ([]container.Summary, error) {
	panel, err := c.panelName(ctx)
	if err != nil {
		return nil, err
	}
	found, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", hostLabel+"="+use)})
	if err != nil {
		return nil, translate(err)
	}
	var out []container.Summary
	for _, item := range found.Items {
		// Only who has access to the server gives that name to another one.
		if item.Labels[panelLabel] == panel && len(item.Names) > 0 && strings.HasPrefix(strings.TrimPrefix(item.Names[0], "/"), hostName) {
			out = append(out, item)
		}
	}
	return out, nil
}

// CloseServerTerminals ends the terminals that a panel left.
func (c *Client) CloseServerTerminals(ctx context.Context) error {
	var failed error
	for _, use := range []string{hostTerminal, hostRead} {
		found, err := c.ofHost(ctx, use)
		for _, item := range found {
			c.discard(ctx, item.ID)
		}
		failed = errors.Join(failed, err)
	}
	return failed
}

// PanelContainer describes the container of the panel.
func (c *Client) PanelContainer(ctx context.Context) (PanelContainer, error) {
	if c.self == "" {
		return PanelContainer{}, ErrNotFound
	}
	result, err := c.api.ContainerInspect(ctx, c.self, client.ContainerInspectOptions{})
	if err != nil {
		return PanelContainer{}, translate(err)
	}
	return panelOf(result.Container), nil
}

func panelOf(found container.InspectResponse) PanelContainer {
	out := PanelContainer{Name: strings.TrimPrefix(found.Name, "/")}
	if found.Config == nil {
		return out
	}
	if name, ok := TaggedName(found.Config.Image); ok {
		out.Repository = strings.TrimSuffix(name, name[strings.LastIndexByte(name, ':'):])
	}
	labels := found.Config.Labels
	out.Installed = labels[composeProject] == "opendeploy" && labels[composeProject+".working_dir"] == installFolder ||
		labels["PODMAN_SYSTEMD_UNIT"] == installUnit && out.Name == "opendeploy"
	return out
}

// StartUpgrade downloads another version of the panel, and gives the script that
// its image has to the server. It works in a container of its own, because the one
// of the panel ends in the middle.
func (c *Client) StartUpgrade(ctx context.Context, known string, upgrade Upgrade, credentials *Credentials) (string, error) {
	image, err := c.hostImage(ctx, known)
	if err != nil {
		return image, err
	}
	panel, err := c.panelName(ctx)
	if err != nil {
		return image, err
	}
	name := upgrade.Repository + ":" + upgrade.Version
	if err := c.PullImage(ctx, name, credentials, ChangeOptions{AllowHostAccess: true}, func(PullProgress) error { return nil }); err != nil {
		return image, err
	}
	script, err := c.installerIn(ctx, name, upgrade.Version, panel)
	if err != nil {
		return image, err
	}
	plan := hostPlan(image, hostUpgrade, panel, "/bin/sh", "-c", upgradePanel, "sh", "--version", upgrade.Version, "--lang", upgrade.Language)
	plan.config.Labels[upgradeVersion] = upgrade.Version
	// The next panel reads how it ended, with any engine.
	plan.host.LogConfig = container.LogConfig{Type: "json-file"}
	created, err := c.create(ctx, plan)
	if err != nil {
		return image, err
	}
	job := &copier{c: c, id: created.ID}
	err = job.Put(ctx, installerCopy, strings.NewReader(script), int64(len(script)))
	if err == nil {
		_, err = c.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{})
		err = translate(err)
	}
	if err != nil {
		job.Close()
	}
	return image, err
}

// installerIn reads the script that installs the panel from one of its images. It
// runs nothing of the image.
func (c *Client) installerIn(ctx context.Context, name, version, panel string) (string, error) {
	found, err := c.api.ImageInspect(ctx, name)
	if err != nil {
		return "", translate(err)
	}
	if found.Config == nil || found.Config.Labels[imageVersion] != version {
		return "", fmt.Errorf("%w: it is not the version %s", ErrNoInstaller, version)
	}
	created, err := c.create(ctx, blueprint{
		name:   hostName + randomSuffix() + randomSuffix(),
		config: &container.Config{Image: found.ID, Labels: map[string]string{hostLabel: hostRead, panelLabel: panel}},
		host:   &container.HostConfig{NetworkMode: "none", CapDrop: []string{"ALL"}},
	})
	if err != nil {
		return "", err
	}
	defer (&copier{c: c, id: created.ID}).Close()
	result, err := c.api.CopyFromContainer(ctx, created.ID, client.CopyFromContainerOptions{SourcePath: installerFile})
	if err = translate(err); errors.Is(err, ErrNotFound) {
		return "", ErrNoInstaller
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = result.Content.Close() }()
	archive := tar.NewReader(result.Content)
	header, err := archive.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Size == 0 || header.Size > maxInstaller {
		return "", ErrNoInstaller
	}
	script, err := io.ReadAll(archive)
	if err != nil {
		return "", translate(err)
	}
	return string(script), nil
}

// UpgradeJob returns the last upgrade of this panel.
func (c *Client) UpgradeJob(ctx context.Context) (*UpgradeJob, error) {
	found, err := c.ofHost(ctx, hostUpgrade)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	last := found[0]
	for _, item := range found[1:] {
		if item.Created > last.Created {
			last = item
		}
	}
	result, err := c.api.ContainerInspect(ctx, last.ID, client.ContainerInspectOptions{})
	if err != nil {
		return nil, translate(err)
	}
	job := &UpgradeJob{ID: last.ID, Version: last.Labels[upgradeVersion], StartedAt: time.Unix(last.Created, 0).UTC()}
	if state := result.Container.State; state != nil {
		// One that nobody started yet is about to start.
		job.Running, job.ExitCode = state.Running || state.Status == container.StateCreated, state.ExitCode
	}
	if !job.Running {
		job.Said = c.said(ctx, last.ID)
	}
	return job, nil
}

// said returns the end of what a container wrote.
func (c *Client) said(ctx context.Context, id string) string {
	stream, err := c.api.ContainerLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Tail: strconv.Itoa(maxSaid)})
	if err != nil {
		return ""
	}
	defer func() { _ = stream.Close() }()
	text := &lastBytes{}
	_ = separate(text, text, stream)
	return strings.TrimSpace(text.String())
}

// ForgetUpgrade deletes the container of an upgrade.
func (c *Client) ForgetUpgrade(ctx context.Context, job *UpgradeJob) error {
	_, err := c.api.ContainerRemove(ctx, job.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	if err = translate(err); errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
