// Package remotetest has a server of SSH for the tests, which runs in the same
// process and only listens on this computer.
package remotetest

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Server is a server of SSH with a Docker behind it.
type Server struct {
	t        testing.TB
	listener net.Listener

	mu sync.Mutex
	// accept has the lines of the keys that can enter.
	accept []string
	host   ssh.Signer
	// sockets opens the ones of the engines. What is not there has no socket.
	sockets map[string]func() (net.Conn, error)
	run     func(command string, in io.Reader, out io.Writer) int
	conns   map[*gate]struct{}
	// attempts counts the connections that arrived.
	attempts int
}

// New starts a server. It accepts the key of a line of authorized_keys.
func New(t testing.TB, public string) *Server {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{t: t, listener: listener, accept: []string{public}, conns: map[*gate]struct{}{}, sockets: map[string]func() (net.Conn, error){}}
	s.Renew()
	go s.serve()
	t.Cleanup(s.Close)
	return s
}

// Close turns the server off.
func (s *Server) Close() {
	_ = s.listener.Close()
	s.Cut()
}

// Port is where it listens, on 127.0.0.1.
func (s *Server) Port() int { return s.listener.Addr().(*net.TCPAddr).Port }

// Renew gives the server another key, as when somebody installs it again.
func (s *Server) Renew() {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		s.t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.host = signer
}

// Accept changes the keys that can enter.
func (s *Server) Accept(public ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accept = public
}

// Docker says how to reach the Docker of the server, or that it has none.
func (s *Server) Docker(dial func() (net.Conn, error)) { s.Socket("/var/run/docker.sock", dial) }

// Socket says how to reach what listens in a socket of the server, or that
// nobody does.
func (s *Server) Socket(path string, dial func() (net.Conn, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sockets[path] = dial
}

// Run says what the server does with a command. It returns the exit code.
func (s *Server) Run(run func(command string, in io.Reader, out io.Writer) int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.run = run
}

// Cut ends the connections that are open.
func (s *Server) Cut() {
	s.each(func(g *gate) { _ = g.Close() })
}

// Freeze makes the open connections stop answering, as when a cable is cut:
// nobody says that they ended.
func (s *Server) Freeze() { s.each(func(g *gate) { g.freeze() }) }

// Attempts counts the connections that arrived since the start.
func (s *Server) Attempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

func (s *Server) each(do func(*gate)) {
	s.mu.Lock()
	var open []*gate
	for g := range s.conns {
		open = append(open, g)
	}
	s.mu.Unlock()
	for _, g := range open {
		do(g)
	}
}

func (s *Server) serve() {
	for {
		raw, err := s.listener.Accept()
		if err != nil {
			return
		}
		g := &gate{Conn: raw, frozen: make(chan struct{}), closed: make(chan struct{})}
		s.mu.Lock()
		s.attempts++
		s.conns[g] = struct{}{}
		s.mu.Unlock()
		go func() {
			s.greet(g)
			_ = g.Close()
			s.mu.Lock()
			delete(s.conns, g)
			s.mu.Unlock()
		}()
	}
}

func (s *Server) greet(raw net.Conn) {
	config := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, line := range s.accept {
			known, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
			if err == nil && string(known.Marshal()) == string(key.Marshal()) {
				return nil, nil
			}
		}
		return nil, errors.New("unknown key")
	}}
	s.mu.Lock()
	config.AddHostKey(s.host)
	s.mu.Unlock()
	conn, channels, requests, err := ssh.NewServerConn(raw, config)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	go func() {
		for request := range requests {
			if request.WantReply {
				_ = request.Reply(false, nil)
			}
		}
	}()
	for offered := range channels {
		switch offered.ChannelType() {
		case "direct-streamlocal@openssh.com":
			go s.join(offered)
		case "session":
			go s.session(offered)
		default:
			_ = offered.Reject(ssh.Prohibited, "open failed")
		}
	}
}

func (s *Server) join(offered ssh.NewChannel) {
	var where struct {
		Path      string
		Reserved0 string
		Reserved1 uint32
	}
	broken := ssh.Unmarshal(offered.ExtraData(), &where) != nil
	s.mu.Lock()
	dial := s.sockets[where.Path]
	s.mu.Unlock()
	if broken || dial == nil {
		_ = offered.Reject(ssh.ConnectionFailed, "open failed")
		return
	}
	docker, err := dial()
	if err != nil {
		_ = offered.Reject(ssh.ConnectionFailed, "open failed")
		return
	}
	channel, requests, err := offered.Accept()
	if err != nil {
		_ = docker.Close()
		return
	}
	go ssh.DiscardRequests(requests)
	var both sync.WaitGroup
	both.Go(func() {
		_, _ = io.Copy(docker, channel)
		if half, ok := docker.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		}
	})
	both.Go(func() {
		_, _ = io.Copy(channel, docker)
		_ = channel.CloseWrite()
	})
	both.Wait()
	_ = channel.Close()
	_ = docker.Close()
}

func (s *Server) session(offered ssh.NewChannel) {
	channel, requests, err := offered.Accept()
	if err != nil {
		return
	}
	defer func() { _ = channel.Close() }()
	for request := range requests {
		var asked struct{ Command string }
		s.mu.Lock()
		run := s.run
		s.mu.Unlock()
		if request.Type != "exec" || ssh.Unmarshal(request.Payload, &asked) != nil || run == nil {
			_ = request.Reply(false, nil)
			continue
		}
		_ = request.Reply(true, nil)
		go ssh.DiscardRequests(requests)
		code := run(asked.Command, channel, channel)
		_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{uint32(code)})) //nolint:gosec // a small number
		return
	}
}

// Linux answers the commands of the panel as a server with Linux does. docker is
// what it says about Docker, as "ready". More lines can follow it.
func Linux(docker string) func(command string, in io.Reader, out io.Writer) int {
	return func(command string, in io.Reader, out io.Writer) int {
		if !strings.Contains(command, "while read") {
			_, _ = io.WriteString(out, "docker="+docker+"\nkernel=Linux\nmachine=x86_64\nname=web-1\nPRETTY_NAME=\"Ubuntu 26.10\"\n")
			return 0
		}
		line, busy := make([]byte, 1), uint64(100)
		for {
			if _, err := in.Read(line); err != nil {
				return 0
			}
			busy += 50
			_, _ = io.WriteString(out, "cpu  "+itoa(busy)+" 0 0 "+itoa(2*busy)+" 0 0 0 0 0 0\ncpu0 1 0 0 1 0 0 0 0 0 0\ncpu1 1 0 0 1 0 0 0 0 0 0\n"+
				"MemTotal:        8000000 kB\nMemFree:          100000 kB\nMemAvailable:    6000000 kB\nSwapTotal:             0 kB\nSwapFree:              0 kB\n"+
				"load 0.50 0.40 0.30 1/200 1234\nuptime 3600.10 7000.00\n"+
				"disk\nFilesystem     1024-blocks     Used Available Capacity Mounted on\n/dev/vda1        100000000 40000000  55000000      43% /\nopendeploy-end\n")
		}
	}
}

func itoa(n uint64) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// gate is a connection that can stop answering without ending.
type gate struct {
	net.Conn
	frozenOnce, closedOnce sync.Once
	frozen, closed         chan struct{}
}

func (g *gate) freeze() { g.frozenOnce.Do(func() { close(g.frozen) }) }

func (g *gate) wait() error {
	select {
	case <-g.frozen:
		<-g.closed
		return net.ErrClosed
	default:
		return nil
	}
}

func (g *gate) Read(p []byte) (int, error) {
	n, err := g.Conn.Read(p)
	if stopped := g.wait(); stopped != nil {
		return 0, stopped
	}
	return n, err
}

func (g *gate) Write(p []byte) (int, error) {
	if err := g.wait(); err != nil {
		return 0, err
	}
	return g.Conn.Write(p)
}

func (g *gate) Close() error {
	g.closedOnce.Do(func() { close(g.closed) })
	return g.Conn.Close()
}
