//go:build integration

package openssh

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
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
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/remote"
)

const image = "alpine:3.23"

// setup installs OpenSSH, with the key of the test. The container ends by
// itself if a test is interrupted.
const setup = `set -e
apk add --no-cache openssh-server >/dev/null
ssh-keygen -A >/dev/null
mkdir -p -m 700 /root/.ssh
echo "$PANEL_KEY" > /root/.ssh/authorized_keys
chmod 600 /root/.ssh/authorized_keys
touch /ready
exec sleep 1800`

// Forwarding is what the configuration of OpenSSH needs for the panel. Alpine
// closes it, and Debian and the others do not.
var Forwarding = []string{"-o", "AllowTcpForwarding=local", "-o", "AllowStreamLocalForwarding=local"}

// Server is a container with OpenSSH and the socket of the Docker where it
// runs. It publishes no port: each connection to Target starts a server of its
// own inside of the container, as inetd does, and goes through the API of
// Docker.
type Server struct {
	Key *remote.Key

	docker    *http.Client
	open      func(ctx context.Context) (net.Conn, error)
	container string
	options   []string
	listener  net.Listener
}

// Start creates the container in the Docker of an address, with the options of
// the server of SSH.
func Start(ctx context.Context, dockerHost string, options []string) (*Server, error) {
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

	name, tag, _ := strings.Cut(image, ":")
	if err := s.ask(ctx, http.MethodPost, "/images/create?fromImage="+name+"&tag="+tag, nil, nil); err != nil {
		return nil, err
	}
	var random [4]byte
	_, _ = rand.Read(random[:])
	var created struct{ ID string }
	err = s.ask(ctx, http.MethodPost, "/containers/create?name=opendeploy-test-ssh-"+hex.EncodeToString(random[:]), map[string]any{
		"Image":  image,
		"Cmd":    []string{"sh", "-c", setup},
		"Env":    []string{"PANEL_KEY=" + s.Key.Public()},
		"Labels": map[string]string{"io.opendeploy.test": "1"},
		"HostConfig": map[string]any{
			"AutoRemove": true,
			"Init":       true,
			"Binds":      []string{remote.Socket + ":" + remote.Socket},
		},
	}, &created)
	if err != nil {
		return nil, err
	}
	s.container = created.ID
	if err := s.start(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Server) start(ctx context.Context) error {
	if err := s.ask(ctx, http.MethodPost, "/containers/"+s.container+"/start", nil, nil); err != nil {
		return err
	}
	for {
		conn, err := s.exec(ctx, "test", "-e", "/ready")
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, conn)
		_ = conn.Close()
		var ended struct{ ExitCode int }
		if err := s.ask(ctx, http.MethodGet, "/exec/"+conn.id+"/json", nil, &ended); err != nil {
			return err
		}
		if ended.ExitCode == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("openssh: the container is not ready: %w", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
	var err error
	if s.listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		return err
	}
	go s.serve()
	return nil
}

// Target is where the panel finds the server.
func (s *Server) Target() remote.Target {
	return remote.Target{Host: "127.0.0.1", Port: s.listener.Addr().(*net.TCPAddr).Port, User: "root"}
}

// Close deletes the container.
func (s *Server) Close() {
	if s.listener != nil {
		_ = s.listener.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = s.ask(ctx, http.MethodDelete, "/containers/"+s.container+"?force=1", nil, nil)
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
	request, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, content)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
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

// Asked says whether the tests have to reach Docker as the one of another
// server: through SSH.
func Asked() bool { return os.Getenv("ODTEST_THROUGH_SSH") == "1" }

var shared struct {
	once   sync.Once
	server *Server
	link   *remote.Link
	stop   context.CancelFunc
	err    error
}

// Link is a connection of the panel to a server that all the tests of a
// package share. Its Docker is the one of the address.
func Link(dockerHost string) (*remote.Link, error) {
	shared.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if shared.server, shared.err = Start(ctx, dockerHost, Forwarding); shared.err != nil {
			return
		}
		shared.link = remote.NewLink(remote.LinkOptions{Target: shared.server.Target(), Key: shared.server.Key, Log: slog.New(slog.DiscardHandler)})
		var running context.Context
		running, shared.stop = context.WithCancel(context.Background())
		go shared.link.Run(running)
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
