package docker

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

var (
	// ErrNoRestart says that nobody can restart the server from its engine: it
	// has no systemd, or the engine runs without root.
	ErrNoRestart = errors.New("docker: the server cannot be restarted from here")
	// ErrRestartBlocked says that something on the server asks not to shut it
	// down now, as an update of its system.
	ErrRestartBlocked = errors.New("docker: something on the server asks not to restart it now")
)

// Restarts is what the panel needs to restart a whole server, and not only its
// containers. See docs/adr/0030-restart-the-server.md.
type Restarts interface {
	// RestartServer asks the system of the server to shut down in order and to
	// start again, and returns when the system accepted it. known is the image
	// that it used the last time, or empty: without it, the engine builds the
	// image. It returns the one of now, also with an error.
	RestartServer(ctx context.Context, known string) (image string, err error)
}

const (
	restarterName  = "opendeploy-restart-"
	restarterLabel = "io.opendeploy.restart"
	// restarterLife is how long its container can exist, in seconds, when the
	// panel that opened it is gone.
	restarterLife = 120
	// systemBus is where the programs of a server speak with its systemd.
	systemBus = "/run/dbus/system_bus_socket"
	// loginManager is the part of systemd that shuts a server down. It respects
	// what the other programs ask it to wait for.
	loginManager = "org.freedesktop.login1.Manager"
	// restarterFile builds an image with dbus-send, which says one thing to the
	// system and shows its answer.
	restarterFile = "FROM " + helperBase + "\nRUN apk add --no-cache dbus\n"
)

// restarterHelper is not renewed: a server without the Internet can be the one
// that somebody has to restart.
var restarterHelper = newHelper("opendeploy/restart", "io.opendeploy.restart.version", restarterFile, false)

// restarterPlan is the container that speaks with the system. It has nothing
// else: no network, no capability, and no other file of the server. The profiles
// of AppArmor and SELinux of a container do not let it use that socket.
func restarterPlan(image string) blueprint {
	return blueprint{
		name: restarterName + randomSuffix() + randomSuffix(),
		config: &container.Config{
			Image: image, User: "0:0", WorkingDir: "/", Entrypoint: []string{"sleep"}, Cmd: []string{strconv.Itoa(restarterLife)},
			Labels: map[string]string{restarterLabel: "1"},
		},
		host: &container.HostConfig{
			// It has no init: it only lives for a moment, and some servers with
			// Podman do not have the program for it.
			AutoRemove: true, NetworkMode: "none", ReadonlyRootfs: true,
			// With other users, its root would not be the one of the server.
			UsernsMode: "host", CapDrop: []string{"ALL"},
			SecurityOpt: []string{"no-new-privileges", "apparmor=unconfined", "label=disable"},
			LogConfig:   container.LogConfig{Type: "none"},
			Mounts: []mount.Mount{{
				Type: mount.TypeBind, Source: systemBus, Target: systemBus, ReadOnly: true,
				BindOptions: &mount.BindOptions{CreateMountpoint: false},
			}},
		},
	}
}

// RestartServer restarts the server.
func (c *Client) RestartServer(ctx context.Context, known string) (string, error) {
	info, err := c.Info(ctx)
	if err != nil {
		return known, err
	}
	if info.Rootless {
		return known, fmt.Errorf("%w: its containers run without root", ErrNoRestart)
	}
	image, err := c.helperImage(ctx, restarterHelper, known)
	if errors.Is(err, ErrBuild) {
		return known, fmt.Errorf("%w: %s", ErrFailed, Message(err))
	}
	if err != nil {
		return known, err
	}
	created, err := c.create(ctx, restarterPlan(image))
	if err != nil {
		return image, noSystem(noFolder(err))
	}
	restarter := &copier{c: c, id: created.ID}
	accepted := false
	defer func() {
		if accepted {
			// The server is ending, and whoever asked has to know it before.
			go restarter.Close()
		} else {
			restarter.Close()
		}
	}()
	if _, err := c.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return image, noSystem(noFolder(translate(err)))
	}
	blocks, err := askSystem(ctx, restarter, "org.freedesktop.DBus.Properties.Get", "string:"+loginManager, "string:BlockInhibited")
	if err != nil {
		return image, err
	}
	// Some versions of systemd do not wait for them when root asks.
	if strings.Contains(blocks, "shutdown") {
		return image, ErrRestartBlocked
	}
	err = askRestart(ctx, restarter)
	accepted = err == nil
	return image, err
}

// askRestart asks the systemd of the server to restart it, and returns as soon as
// it accepts. The program that asked can end after the engine that says it.
func askRestart(ctx context.Context, from Copier) error {
	ctx, heard := context.WithCancel(ctx)
	defer heard()
	_, err := askSystem(ctx, hearing{from, heard}, loginManager+".Reboot", "boolean:false")
	return err
}

// hearing is a container whose program is over when the system answers.
type hearing struct {
	Copier
	heard func()
}

func (h hearing) Run(ctx context.Context, command []string, input string, line func(text string)) (int, string, error) {
	return h.Copier.Run(ctx, command, input, func(text string) {
		line(text)
		if strings.HasPrefix(text, "method return") {
			h.heard()
		}
	})
}

// noSystem says that a server without the socket has no systemd.
func noSystem(err error) error {
	if errors.Is(err, ErrNoFolder) {
		return fmt.Errorf("%w: it does not have systemd", ErrNoRestart)
	}
	return err
}

// askSystem says something to the systemd of the server, and returns its answer.
func askSystem(ctx context.Context, from Copier, method string, arguments ...string) (string, error) {
	command := append([]string{
		"dbus-send", "--bus=unix:path=" + systemBus, "--print-reply", "--reply-timeout=20000",
		"--dest=org.freedesktop.login1", "/org/freedesktop/login1", method,
	}, arguments...)
	var answer []string
	code, problems, err := from.Run(ctx, command, "", func(text string) { answer = append(answer, text) })
	if len(answer) > 0 && strings.HasPrefix(answer[0], "method return") {
		// The engine can stop with the server before it says how the program ended.
		return strings.Join(answer[1:], "\n"), nil
	}
	if err != nil {
		return "", err
	}
	problem := lastLine(problems)
	switch {
	case strings.Contains(problem, "BlockedByInhibitorLock"), strings.Contains(problem, "OperationInProgress"):
		return "", fmt.Errorf("%w: %s", ErrRestartBlocked, problem)
	case strings.Contains(problem, "ServiceUnknown"), strings.Contains(problem, "Failed to open connection"),
		strings.Contains(problem, "AccessDenied"), strings.Contains(problem, "InteractiveAuthorizationRequired"):
		return "", fmt.Errorf("%w: %s", ErrNoRestart, problem)
	}
	return "", fmt.Errorf("%w: the system did not accept it (%d): %s", ErrFailed, code, problem)
}
