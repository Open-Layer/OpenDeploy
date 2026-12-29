//go:build integration

package openssh

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed" // the image of the servers with Podman
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

const image = "alpine:3.23"

// The engines that a server can have. Podman runs inside of the container, so it
// touches nothing of the machine.
const (
	// Docker is the one where the container runs.
	Docker = ""
	// Podman is the one of root, and PodmanRootless the one of another user.
	Podman         = "podman"
	PodmanRootless = "podman-rootless"
)

// Engine is the one that the tests ask for.
func Engine() string { return os.Getenv("ODTEST_ENGINE") }

// setup installs OpenSSH, with the key of the test. The container ends by
// itself if a test is interrupted.
const setup = `set -e
apk add --no-cache openssh-server >/dev/null
ssh-keygen -A >/dev/null
mkdir -p -m 700 /root/.ssh
echo "$1" > /root/.ssh/authorized_keys
chmod 600 /root/.ssh/authorized_keys`

// given are the images that a server with Podman receives when it starts. It has
// none, and a registry limits how many times somebody downloads one.
var given = []string{"busybox:stable", image}

// podman is the image of the servers with Podman.
//
//go:embed podman.Dockerfile
var podman []byte

// Forwarding is what the configuration of OpenSSH needs for the panel. Alpine
// closes it, and Debian and the others do not.
var Forwarding = []string{"-o", "AllowTcpForwarding=local", "-o", "AllowStreamLocalForwarding=local"}

// Server is a container with OpenSSH and the socket of the Docker where it
// runs, or with a Podman of its own. It publishes no port: each connection to
// Target starts a server of its own inside of the container, as inetd does, and
// goes through the API of Docker.
type Server struct {
	Key *remote.Key

	docker    *http.Client
	open      func(ctx context.Context) (net.Conn, error)
	container string
	user      string
	options   []string
	images    []string
	listener  net.Listener
}

// mirror makes a server with Podman ask first a public copy of Docker Hub, which
// limits how many images an address downloads in some hours.
const mirror = `cat > /etc/containers/registries.conf.d/mirror.conf <<END
[[registry]]
location = "docker.io"
[[registry.mirror]]
location = "mirror.gcr.io"
END`

// Port is a port of 127.0.0.1 of the machine of the tests that leads to the same
// one of the servers with Podman, or 0. One package at a time can have it.
var Port int

// Start creates the container in the Docker of an address, with an engine and
// the options of the server of SSH.
func Start(ctx context.Context, dockerHost, engine string, options []string) (*Server, error) {
	address, err := url.Parse(dockerHost)
	if err != nil {
		return nil, err
	}
	network, where := address.Scheme, address.Host
	if network == "unix" {
		where = address.Path
	}
	open := func(ctx context.Context) (net.Conn, error) { return (&net.Dialer{}).DialContext(ctx, network, where) }
	s := &Server{
		open:    open,
		user:    "root",
		options: options,
		docker: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return open(ctx)
		}}},
	}
	text, err := remote.NewKey()
	if err != nil {
		return nil, err
	}
	if s.Key, err = remote.ParseKey(text); err != nil {
		return nil, err
	}

	var random [4]byte
	_, _ = rand.Read(random[:])
	called := "opendeploy-test-ssh-" + hex.EncodeToString(random[:])
	if engine == Docker {
		name, tag, _ := strings.Cut(image, ":")
		err = s.ask(ctx, http.MethodPost, "/images/create?fromImage="+name+"&tag="+tag, nil, nil)
	} else {
		err = s.build(ctx)
	}
	if err != nil {
		return nil, err
	}
	container := map[string]any{
		"Image":  image,
		"Cmd":    []string{"sleep", "1800"},
		"Labels": map[string]string{"io.opendeploy.test": "1"},
		"HostConfig": map[string]any{
			"AutoRemove": true,
			"Init":       true,
			"Binds":      []string{remote.Socket + ":" + remote.Socket},
		},
	}
	command := []string{"sh", "-c", setup, "setup", s.Key.Public()}
	if engine != Docker {
		container["Image"], container["Cmd"] = podmanImage(), nil
		// Its files cannot be over the ones of the container, and the volumes go
		// away with it.
		container["HostConfig"] = map[string]any{
			"AutoRemove": true, "Privileged": true, "CgroupnsMode": "private",
			// Docker lets everybody use the ports under 1024 of a container, and a
			// server does not.
			"Sysctls": map[string]string{"net.ipv4.ip_unprivileged_port_start": "1024"},
			"Tmpfs":   map[string]string{"/run": "", "/run/lock": "", "/tmp": ""},
			"Mounts":  []map[string]any{{"Type": "volume", "Target": "/var/lib/containers"}, {"Type": "volume", "Target": "/home"}},
		}
		if Port != 0 {
			inside := fmt.Sprintf("%d/tcp", Port)
			container["ExposedPorts"] = map[string]any{inside: map[string]any{}}
			container["HostConfig"].(map[string]any)["PortBindings"] = map[string]any{inside: []map[string]string{{"HostIp": "127.0.0.1", "HostPort": strconv.Itoa(Port)}}}
		}
		command = []string{"sh", "-c", mirror + `
exec setup "$@"`, "setup", s.Key.Public(), engine}
	}
	if engine == PodmanRootless {
		s.user = "ana"
	}
	var created struct{ ID string }
	if err := s.ask(ctx, http.MethodPost, "/containers/create?name="+called, container, &created); err != nil {
		return nil, err
	}
	s.container = created.ID
	err = s.start(ctx, command)
	if err == nil && engine != Docker {
		err = s.give(ctx)
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// give copies the images of given that the Docker of the machine has. The server
// receives them as a file, and never the socket of that Docker. The tests
// download the others.
func (s *Server) give(ctx context.Context) error {
	for _, name := range given {
		saved, err := s.saved(ctx, name)
		if err != nil {
			return err
		}
		if saved == nil {
			continue
		}
		var files bytes.Buffer
		out := tar.NewWriter(&files)
		if err := errors.Join(out.WriteHeader(&tar.Header{Name: "image.tar", Mode: 0o644, Size: int64(len(saved))}), second(out.Write(saved)), out.Close()); err != nil {
			return err
		}
		if err := s.send(ctx, http.MethodPut, "/containers/"+s.container+"/archive?path=/var/tmp", "application/x-tar", &files, nil); err != nil {
			return err
		}
		load := "podman load --quiet --input /var/tmp/image.tar"
		if s.user != "root" {
			load = "su - " + s.user + " -c 'export XDG_RUNTIME_DIR=/run/user/1000; " + load + "'"
		}
		if err := s.run(ctx, "sh", "-c", load+" && rm /var/tmp/image.tar"); err != nil {
			return err
		}
		s.images = append(s.images, name)
	}
	return nil
}

// saved is an image as a file, or nothing if the Docker does not have it.
func (s *Server) saved(ctx context.Context, name string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/images/get?names="+url.QueryEscape(name), nil)
	if err != nil {
		return nil, err
	}
	response, err := s.docker.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	switch {
	case response.StatusCode == http.StatusNotFound:
		return nil, nil
	case err == nil && response.StatusCode != http.StatusOK:
		err = fmt.Errorf("openssh: save %s: %s: %s", name, response.Status, content)
	}
	return content, err
}

// podmanBase is the system of the servers with Podman.
func podmanBase() string { return cmp.Or(os.Getenv("ODTEST_PODMAN_BASE"), "debian:13") }

// podmanImage has in its name what it is made of.
func podmanImage() string {
	recipe := sha256.Sum256(podman)
	return "opendeploy-test-podman:" + strings.NewReplacer(":", "-", "/", "-").Replace(podmanBase()) + "-" + hex.EncodeToString(recipe[:6])
}

// build makes the image of the servers with Podman, unless the Docker has it.
func (s *Server) build(ctx context.Context) error {
	if s.ask(ctx, http.MethodGet, "/images/"+podmanImage()+"/json", nil, nil) == nil {
		return nil
	}
	// Many versions of Docker do not build from an image that they do not have,
	// unless who asks has a session. See session.go of internal/docker.
	name, tag, _ := strings.Cut(podmanBase(), ":")
	if err := s.ask(ctx, http.MethodPost, "/images/create?fromImage="+name+"&tag="+tag, nil, nil); err != nil {
		return err
	}
	var code bytes.Buffer
	files := tar.NewWriter(&code)
	if err := errors.Join(files.WriteHeader(&tar.Header{Name: "Dockerfile", Mode: 0o644, Size: int64(len(podman))}), second(files.Write(podman)), files.Close()); err != nil {
		return err
	}
	args, _ := json.Marshal(map[string]string{"BASE": podmanBase()})
	query := url.Values{"t": {podmanImage()}, "version": {"2"}, "buildargs": {string(args)}, "labels": {`{"io.opendeploy.test":"1"}`}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker/build?"+query.Encode(), &code)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-tar")
	response, err := s.docker.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(response.Body)
		return fmt.Errorf("openssh: build the image: %s: %s", response.Status, text)
	}
	for decoder := json.NewDecoder(response.Body); ; {
		var message struct{ Error string }
		if err := decoder.Decode(&message); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if message.Error != "" {
			return errors.New("openssh: build the image: " + message.Error)
		}
	}
}

func second(_ int, err error) error { return err }

func (s *Server) start(ctx context.Context, setup []string) error {
	if err := s.ask(ctx, http.MethodPost, "/containers/"+s.container+"/start", nil, nil); err != nil {
		return err
	}
	if err := s.run(ctx, setup...); err != nil {
		return err
	}
	var err error
	if s.listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		return err
	}
	go s.serve()
	return nil
}

// SetPassword gives a password to the user of the server. Its options say whether
// it lets somebody in with it.
func (s *Server) SetPassword(ctx context.Context, password string) error {
	return s.run(ctx, "sh", "-c", `echo "$1:$2" | chpasswd`, "sh", s.user, password)
}

// run waits for a command inside of the container.
func (s *Server) run(ctx context.Context, command ...string) error {
	conn, err := s.exec(ctx, append([]string{"sh", "-c", `"$@" 2>&1`, "sh"}, command...)...)
	if err != nil {
		return err
	}
	said, _ := io.ReadAll(conn)
	_ = conn.Close()
	var ended struct{ ExitCode int }
	if err := s.ask(ctx, http.MethodGet, "/exec/"+conn.id+"/json", nil, &ended); err != nil {
		return err
	}
	if ended.ExitCode != 0 {
		return fmt.Errorf("openssh: the server is not ready: %s", said)
	}
	return nil
}

// Target is where the panel finds the server.
func (s *Server) Target() remote.Target {
	return remote.Target{Host: "127.0.0.1", Port: s.listener.Addr().(*net.TCPAddr).Port, User: s.user}
}

// Close deletes the container.
func (s *Server) Close() {
	if s.listener != nil {
		_ = s.listener.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = s.ask(ctx, http.MethodDelete, "/containers/"+s.container+"?force=1&v=1", nil, nil)
}

func (s *Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = conn.Close() }()
			inside, err := s.exec(context.Background(), append([]string{"/usr/sbin/sshd", "-i", "-e"}, s.options...)...)
			if err != nil {
				return
			}
			defer func() { _ = inside.Close() }()
			go func() {
				_, _ = io.Copy(inside.Conn, conn)
				_ = inside.Close()
			}()
			_, _ = io.Copy(conn, inside)
		}()
	}
}

// ask uses the API of Docker. Only internal/docker has the SDK.
func (s *Server) ask(ctx context.Context, method, path string, body, out any) error {
	var content io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		content = bytes.NewReader(encoded)
	}
	return s.send(ctx, method, path, "application/json", content, out)
}

func (s *Server) send(ctx context.Context, method, path, kind string, content io.Reader, out any) error {
	request, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, content)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", kind)
	response, err := s.docker.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		return fmt.Errorf("openssh: %s %s: %s: %s", method, path, response.Status, answer)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(answer, out)
}

// running is a command inside of the container: what is written goes to its
// input, and what is read is its output.
type running struct {
	net.Conn
	id     string
	reader *bufio.Reader
	// left is what is missing of the current piece of output.
	left int
}

func (s *Server) exec(ctx context.Context, command ...string) (*running, error) {
	var created struct{ ID string }
	err := s.ask(ctx, http.MethodPost, "/containers/"+s.container+"/exec", map[string]any{
		"AttachStdin": true, "AttachStdout": true, "AttachStderr": true, "Cmd": command,
	}, &created)
	if err != nil {
		return nil, err
	}
	conn, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	const options = `{"Detach":false,"Tty":false}`
	_, err = fmt.Fprintf(conn, "POST /exec/%s/start HTTP/1.1\r\nHost: docker\r\nContent-Type: application/json\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Length: %d\r\n\r\n%s", created.ID, len(options), options)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, nil)
	if err == nil && response.StatusCode != http.StatusSwitchingProtocols {
		err = errors.New("openssh: Docker answered " + response.Status)
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &running{Conn: conn, id: created.ID, reader: reader}, nil
}

// Read takes the output out of the pieces that Docker puts it in, and leaves
// the errors out.
func (r *running) Read(p []byte) (int, error) {
	for r.left == 0 {
		var header [8]byte
		if _, err := io.ReadFull(r.reader, header[:]); err != nil {
			return 0, err
		}
		size := int(binary.BigEndian.Uint32(header[4:]))
		if header[0] == 1 {
			r.left = size
		} else if _, err := io.CopyN(io.Discard, r.reader, int64(size)); err != nil {
			return 0, err
		}
	}
	n, err := r.reader.Read(p[:min(len(p), r.left)])
	r.left -= n
	return n, err
}

// Asked says whether the tests have to reach the engine as the one of another
// server: through SSH.
func Asked() bool { return os.Getenv("ODTEST_THROUGH_SSH") == "1" || Engine() != Docker }

// Given says whether the server that Link started has an image already, so the
// tests do not download it.
func Given(name string) bool {
	return shared.server != nil && slices.Contains(shared.server.images, name)
}

var shared struct {
	once   sync.Once
	server *Server
	link   *remote.Link
	stop   context.CancelFunc
	err    error
}

// Link is a connection of the panel to a server that all the tests of a
// package share. It has the engine that they ask for, and it runs in the Docker
// of the address.
func Link(dockerHost string) (*remote.Link, error) {
	shared.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if shared.server, shared.err = Start(ctx, dockerHost, Engine(), Forwarding); shared.err != nil {
			return
		}
		shared.link = remote.NewLink(remote.LinkOptions{Target: shared.server.Target(), Login: remote.Login{Key: shared.server.Key}, Log: slog.New(slog.DiscardHandler)})
		var running context.Context
		running, shared.stop = context.WithCancel(context.Background())
		go shared.link.Run(running)
		// Podman starts after the server of SSH.
		for {
			system, err := shared.link.Detect(ctx)
			if err == nil && system.Docker == remote.DockerReady {
				shared.link.Use(system.Socket)
				return
			}
			select {
			case <-ctx.Done():
				shared.err = fmt.Errorf("openssh: the engine is %q, and the link %+v: %w", system.Docker, shared.link.Status(), errors.Join(ctx.Err(), err))
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	})
	return shared.link, shared.err
}

// Stop ends what Link started. The tests of a package call it at the end.
func Stop() {
	if shared.stop != nil {
		shared.stop()
	}
	if shared.server != nil {
		shared.server.Close()
	}
}
