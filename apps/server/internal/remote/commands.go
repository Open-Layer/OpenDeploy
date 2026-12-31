package remote

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
)

// The panel runs these two on every other server, and they only read. The only other
// ones are in install.go, for an administrator who asks for an engine. Nothing that a
// person writes in the panel is part of any of them.
//
// SSH gives a command to the shell of the user, which can be any. So each text
// is one line without single quotes, backslashes or exclamation marks, that
// every shell gives to sh as it is. A test checks it.
const (
	// detect says what the server is, and whether it has Docker or Podman. The
	// socket of Docker can be the one of Podman with another name: then it is of
	// Podman.
	detect = `s=` + Socket + `; p=` + PodmanSocket + `; i=$(id -u); u=/run/user/$i/podman/podman.sock; ` +
		`can() { [ -S $1 ] && [ -r $1 ] && [ -w $1 ]; }; ` +
		`has() { command -v $1 >/dev/null 2>&1; }; ` +
		`if [ $s -ef $p ] || [ $s -ef $u ]; then echo docker=missing; ` +
		`elif can $s; then echo docker=ready; elif [ -S $s ]; then echo docker=denied; ` +
		`elif has dockerd; then echo docker=stopped; elif has podman; then echo docker=missing; ` +
		`elif has docker; then echo docker=stopped; else echo docker=missing; fi; ` +
		`if can $p; then echo podman=ready; elif has podman; then echo podman=stopped; else echo podman=missing; fi; ` +
		`echo user=$i; if can $u; then echo own=ready; fi; ` +
		`echo "kernel=$(uname -s)"; echo "machine=$(uname -m)"; echo "name=$(uname -n)"; ` +
		`grep -E "^(PRETTY_NAME|ID|VERSION_ID)=" /etc/os-release 2>/dev/null`

	// measure says how the server is, once for each line that it receives. It
	// ends when the connection does.
	measure = `while read -r _; do ` +
		`grep "^cpu" /proc/stat; grep -E "^(Mem|Swap)" /proc/meminfo; ` +
		`echo "load $(cat /proc/loadavg)"; echo "uptime $(cat /proc/uptime)"; ` +
		`echo disk; for d in /var/lib/docker $HOME/.local/share/containers /var/lib/containers /; do ` +
		`df -P -k $d 2>/dev/null && break; done; ` +
		`echo ` + measureEnd + `; done`

	measureEnd = "opendeploy-end"
)

// command is what the panel asks SSH to run.
func command(text string) string { return "sh -c '" + text + "'" }

// Engine is what runs the containers of a server.
type Engine string

const (
	// EngineDocker is Docker Engine.
	EngineDocker Engine = "docker"
	// EnginePodman is Podman, the one of root or the one of another user.
	EnginePodman Engine = "podman"
)

const (
	// Socket is where Docker listens on the other servers.
	Socket = "/var/run/docker.sock"
	// PodmanSocket is where the Podman of root listens.
	PodmanSocket = "/run/podman/podman.sock"
)

// ownSocket is where the Podman of a user that is not root listens.
var ownSocket = regexp.MustCompile(`^/run/user/[1-9][0-9]{0,9}/podman/podman\.sock$`)

// EngineOf returns what listens in a socket, or an empty text for one that the
// panel does not use. There is no other place where it looks for an engine.
func EngineOf(socket string) Engine {
	switch {
	case socket == Socket:
		return EngineDocker
	case socket == PodmanSocket, ownSocket.MatchString(socket):
		return EnginePodman
	}
	return ""
}

// Rootless says whether a socket is the one of the Podman of a user that is not
// root.
func Rootless(socket string) bool { return ownSocket.MatchString(socket) }

// Docker is what a server has of its engine: Docker, or Podman.
type Docker string

const (
	// DockerReady says that the panel can use it.
	DockerReady Docker = "ready"
	// DockerDenied says that it is there, and the user cannot use it.
	DockerDenied Docker = "denied"
	// DockerStopped says that it is installed, and does not run.
	DockerStopped Docker = "stopped"
	// DockerMissing says that it is not installed.
	DockerMissing Docker = "missing"
	// DockerBlocked says that it is ready, and that the configuration of SSH
	// does not let the panel reach its socket. OpenSSH needs two options for
	// that: AllowStreamLocalForwarding, and AllowTcpForwarding too.
	DockerBlocked Docker = "blocked"
	// DockerUnknown says that the server did not say it.
	DockerUnknown Docker = "unknown"
)

// System is what a server says about itself. The texts can be empty.
type System struct {
	// Docker is how the engine is, and Engine which one it is. It is empty when
	// there is none.
	Docker Docker
	Engine Engine
	// Socket is where the engine listens.
	Socket string
	// Rootless says that the engine runs as a user that is not root.
	Rootless bool
	// Ready are the sockets that the user can use.
	Ready []string
	// podman is where the Podman of the user listens, when it runs.
	podman string
	// Offers are the engines that the panel can install, when there is none.
	Offers []Engine
	// Name is the one of the machine, and System the one of its Linux.
	Name    string
	System  string
	Machine string
}

// SocketOf returns where an engine listens: the first of the ones that the user
// can use, or the usual one.
func (s System) SocketOf(engine Engine) string {
	for _, socket := range s.Ready {
		if EngineOf(socket) == engine {
			return socket
		}
	}
	if engine == EnginePodman {
		return cmp.Or(s.podman, PodmanSocket)
	}
	return Socket
}

// Engines returns the engines that the user can use.
func (s System) Engines() []Engine {
	out := []Engine{}
	for _, socket := range s.Ready {
		if engine := EngineOf(socket); !slices.Contains(out, engine) {
			out = append(out, engine)
		}
	}
	return out
}

// Detect asks the server what it is, and how the engine of a socket is. Without
// a socket, it is the first engine that the user can use.
func (c *Conn) Detect(ctx context.Context, socket string) (System, error) {
	output, err := c.output(ctx, detect)
	if err != nil {
		var ended *ssh.ExitError
		if !errors.As(err, &ended) && !errors.Is(err, errRefusedCommand) {
			return System{}, err
		}
		// The user has no shell, or the last command did not find its file.
	}
	out := parseSystem(output, socket)
	if out.Docker != DockerReady && out.Docker != DockerUnknown {
		return out, nil
	}
	// The socket says the truth.
	conn, err := c.DialDocker(ctx, out.Socket)
	switch {
	case err == nil:
		_ = conn.Close()
		out.Docker, out.Engine, out.Rootless = DockerReady, EngineOf(out.Socket), Rootless(out.Socket)
	case ProblemOf(err) != NoSocket:
		return System{}, err
	case out.Docker == DockerReady:
		out.Docker = DockerBlocked
	}
	return out, nil
}

func parseSystem(output, socket string) System {
	docker, podman, kernel := DockerUnknown, DockerUnknown, ""
	id, version := "", ""
	out := System{podman: PodmanSocket}
	ownReady := false
	for line := range strings.Lines(output) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		value = clean(strings.Trim(value, `"'`), 100)
		switch name {
		case "docker":
			docker = dockerOf(value)
		case "podman":
			podman = dockerOf(value)
		case "user":
			// The panel writes the path: it does not use one of the server.
			if own := "/run/user/" + value + "/podman/podman.sock"; Rootless(own) {
				out.podman = own
			}
		case "own":
			ownReady = value == "ready"
		case "name":
			out.Name = value
		case "machine":
			out.Machine = value
		case "kernel":
			kernel = value
		case "PRETTY_NAME":
			out.System = value
		case "ID":
			id = value
		case "VERSION_ID":
			version = value
		}
	}
	if out.System == "" {
		out.System = kernel
	}
	// A user that is not root has a Podman of its own before the one of root.
	if docker == DockerReady {
		out.Ready = append(out.Ready, Socket)
	}
	if ownReady && Rootless(out.podman) {
		out.Ready = append(out.Ready, out.podman)
	}
	if podman == DockerReady {
		out.Ready = append(out.Ready, PodmanSocket)
	}
	if socket == "" {
		switch {
		case len(out.Ready) > 0:
			socket = out.Ready[0]
		case docker == DockerMissing && podman == DockerStopped:
			socket = out.podman
		default:
			socket = Socket
		}
	}
	out.Socket, out.Docker = socket, docker
	if EngineOf(socket) == EnginePodman {
		out.Docker = podman
	}
	switch ready := slices.Contains(out.Ready, socket); {
	case ready:
		out.Docker = DockerReady
	case out.Docker == DockerReady:
		// It is the other Podman that runs.
		out.Docker = DockerStopped
	}
	if out.Docker == DockerMissing {
		out.Offers = offersOf(id, version)
	}
	if out.Docker != DockerMissing && out.Docker != DockerUnknown {
		out.Engine, out.Rootless = EngineOf(socket), Rootless(socket)
	}
	return out
}

func dockerOf(text string) Docker {
	switch found := Docker(text); found {
	case DockerReady, DockerDenied, DockerStopped, DockerMissing:
		return found
	}
	return DockerUnknown
}

var errRefusedCommand = errors.New("remote: the server does not run commands")

// session opens what a command needs.
func (c *Conn) session(ctx context.Context) (*channel, error) {
	session, err := c.open(ctx, "session", nil)
	if err == nil || ctx.Err() != nil {
		return session, err
	}
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) {
		return nil, errRefusedCommand
	}
	return nil, &Error{Problem: Lost, Err: err}
}

// answer is what a command says.
type answer struct {
	text string
	err  error
}

// output runs one of the commands and returns what it writes, up to a limit.
func (c *Conn) output(ctx context.Context, text string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	session, err := c.session(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = session.Close() }()
	done := make(chan answer, 1)
	go func() {
		if err := session.Start(command(text)); err != nil {
			done <- answer{err: err}
			return
		}
		content, err := io.ReadAll(io.LimitReader(session, maxOutput))
		if err == nil && len(content) < maxOutput {
			if <-session.ended; session.code != 0 {
				err = fmt.Errorf("remote: the command ended with the code %d", session.code)
			}
		}
		done <- answer{text: string(content), err: err}
	}()
	select {
	case a := <-done:
		return a.text, a.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// meter is the command that measures the server. It stays there, so measuring
// does not start programs each time to enter.
type meter struct {
	session *channel
	started bool
	out     *bufio.Reader
}

// Measure asks the server how it is, and returns the text that the package
// hostinfo reads.
func (c *Conn) Measure(ctx context.Context) (string, error) {
	c.meterMu.Lock()
	defer c.meterMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	current := c.meter
	c.meter = nil
	if current == nil {
		session, err := c.session(ctx)
		if err != nil {
			return "", err
		}
		current = &meter{session: session, out: bufio.NewReader(session)}
	}
	done := make(chan answer, 1)
	go func() {
		if !current.started {
			if err := current.session.Start(command(measure)); err != nil {
				done <- answer{err: err}
				return
			}
			current.started = true
		}
		text, err := current.ask()
		done <- answer{text: text, err: err}
	}()
	var out answer
	select {
	case out = <-done:
	case <-ctx.Done():
		out.err = ctx.Err()
	}
	if out.err != nil {
		_ = current.session.Close()
		return "", out.err
	}
	c.meter = current
	return out.text, nil
}

func (m *meter) ask() (string, error) {
	if _, err := io.WriteString(m.session, "\n"); err != nil {
		return "", err
	}
	var text strings.Builder
	for {
		line, err := m.out.ReadSlice('\n')
		if err != nil {
			// Also a line that is too long: it is not one of ours.
			return "", err
		}
		if strings.TrimSpace(string(line)) == measureEnd {
			return text.String(), nil
		}
		if text.Len()+len(line) > maxOutput {
			return "", errors.New("remote: the server says too much about itself")
		}
		_, _ = text.Write(line)
	}
}
