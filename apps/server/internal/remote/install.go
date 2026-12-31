package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// installTime is how long a server can take to install its engine. A new one can
// be updating itself first.
const installTime = 20 * time.Minute

// needsRoot is how the command ends when the user is not root, and cannot be it
// without a password.
const needsRoot = 77

var (
	// ErrNeedsRoot says that the user of SSH cannot install anything.
	ErrNeedsRoot = errors.New("remote: the user is not root, and sudo asks for a password")
	// ErrNotInstalled says that the script did not end well. What it said says why.
	ErrNotInstalled = errors.New("remote: the engine could not be installed")
	// ErrNotOffered says that the panel does not install that engine there.
	ErrNotOffered = errors.New("remote: the panel does not install this engine")
)

// installs are the commands that install an engine, for each language of what they
// say. They give deploy/install.sh, which arrives in their input, to the sh of root.
// Nothing that a person writes in the panel is part of them. See
// docs/adr/0038-install-the-engine.md.
var installs = map[Engine]map[string]string{
	EngineDocker: {"en": install + "docker --lang en 2>&1", "es": install + "docker --lang es 2>&1"},
	EnginePodman: {"en": install + "podman --lang en 2>&1", "es": install + "podman --lang es 2>&1"},
}

const install = `s=; [ $(id -u) = 0 ] || s="sudo -n"; $s true >/dev/null 2>&1 || exit 77; exec $s sh -s -- --only-engine `

// offers says from which version the packages of a system have an engine that the
// panel can use. deploy/install.sh has the same list.
var offers = map[string]struct{ docker, podman int }{
	"debian":    {docker: 11, podman: 12},
	"ubuntu":    {docker: 22, podman: 24},
	"fedora":    {docker: 40, podman: 40},
	"rhel":      {docker: 8, podman: 9},
	"centos":    {docker: 9, podman: 9},
	"rocky":     {docker: 8, podman: 9},
	"almalinux": {docker: 8, podman: 9},
	"ol":        {docker: 8, podman: 9},
}

// offersOf returns the engines that the panel can install in a system, as its
// /etc/os-release names it.
func offersOf(id, version string) []Engine {
	out := []Engine{}
	major, _, _ := strings.Cut(version, ".")
	number, err := strconv.Atoi(major)
	from, known := offers[id]
	if err != nil || !known {
		return out
	}
	if number >= from.docker {
		out = append(out, EngineDocker)
	}
	if number >= from.podman {
		out = append(out, EnginePodman)
	}
	return out
}

// Install installs an engine on a server that has none, with the script of the
// panel. It calls said with each part of what the script says. When the connection
// ends in the middle, what started there goes on.
func (c *Conn) Install(ctx context.Context, engine Engine, language string, script []byte, said func(text string)) error {
	text, found := installs[engine][language]
	if !found {
		return ErrNotOffered
	}
	ctx, cancel := context.WithTimeout(ctx, installTime)
	defer cancel()
	session, err := c.session(ctx)
	if errors.Is(err, errRefusedCommand) {
		return ErrNoShell
	}
	if err != nil {
		return err
	}
	defer func() { _ = session.Close() }()
	done := make(chan error, 1)
	go func() {
		if err := session.Start(command(text)); err != nil {
			done <- ErrNoShell
			return
		}
		go func() {
			// It ends before reading everything when it is not root.
			_, _ = io.Copy(session, bytes.NewReader(script))
			_ = session.CloseWrite()
		}()
		buffer := make([]byte, 4096)
		for {
			n, err := session.Read(buffer)
			if n > 0 {
				said(string(buffer[:n]))
			}
			if err != nil {
				break
			}
		}
		<-session.ended
		switch session.code {
		case 0:
			done <- nil
		case needsRoot:
			done <- ErrNeedsRoot
		case -1:
			done <- &Error{Problem: Lost, Err: errors.New("the server did not say how it ended")}
		default:
			done <- fmt.Errorf("%w: it ended with the code %d", ErrNotInstalled, session.code)
		}
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Install installs an engine on the server.
func (l *Link) Install(ctx context.Context, engine Engine, language string, script []byte, said func(text string)) error {
	conn, err := l.current(ctx)
	if err != nil {
		return err
	}
	return conn.Install(ctx, engine, language, script, said)
}

// CanInstall says whether the panel can install an engine on a server.
func (s System) CanInstall(engine Engine) bool {
	return s.Docker == DockerMissing && slices.Contains(s.Offers, engine)
}
