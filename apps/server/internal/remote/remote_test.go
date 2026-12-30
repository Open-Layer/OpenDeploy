package remote

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest"
)

func newKey(t *testing.T) *Key {
	t.Helper()
	text, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := ParseKey(text)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// newServer starts a server that lets a new key in.
func newServer(t *testing.T) (*remotetest.Server, Target, *Key) {
	t.Helper()
	key := newKey(t)
	server := remotetest.New(t, key.Public())
	server.Run(remotetest.Linux("ready"))
	server.Docker(echo)
	return server, Target{Host: "127.0.0.1", Port: server.Port(), User: "root"}, key
}

// echo is a Docker that repeats what it hears.
func echo() (net.Conn, error) {
	here, there := net.Pipe()
	go func() {
		_, _ = io.Copy(there, there)
		_ = there.Close()
	}()
	return here, nil
}

func open(t *testing.T, target Target, key *Key, hostKey string) *Conn {
	t.Helper()
	conn, err := Open(t.Context(), target, Login{Key: key}, Known{HostKey: hostKey})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestKey(t *testing.T) {
	key := newKey(t)
	if public := key.Public(); !strings.HasPrefix(public, "ssh-ed25519 ") || !strings.HasSuffix(public, " opendeploy") || strings.Contains(public, "\n") {
		t.Errorf("the public half is %q", public)
	}
	if key.Public() == newKey(t).Public() {
		t.Error("two keys are the same")
	}
	if _, err := ParseKey("nothing"); err == nil {
		t.Error("a text that is not a key was read")
	}
}

func TestAPassword(t *testing.T) {
	server, target, key := newServer(t)
	server.Accept()
	login := Login{Password: "correct horse"}
	for name, asks := range map[string]bool{"a server that takes it": false, "a server that asks for it": true} {
		t.Run(name, func(t *testing.T) {
			server.Password("correct horse", asks)
			conn, err := Open(t.Context(), target, login, Known{})
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.Close()
			before := len(server.Tried())
			if _, err := Open(t.Context(), target, Login{Password: "another"}, Known{}); ProblemOf(err) != RefusedPassword {
				t.Errorf("a wrong password: %v", err)
			}
			// Some servers close the door to who tries many.
			if tried := server.Tried()[before:]; len(tried) != 1 {
				t.Errorf("the panel tried %d times", len(tried))
			}
			if _, err := Open(t.Context(), target, Login{Key: key}, Known{}); ProblemOf(err) != Refused {
				t.Errorf("a key: %v", err)
			}
		})
	}
	if _, err := Open(t.Context(), target, Login{}, Known{}); ProblemOf(err) != RefusedPassword {
		t.Errorf("without a password: %v", err)
	}

	t.Run("only for its own server", func(t *testing.T) {
		conn, err := Open(t.Context(), target, login, Known{})
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
		server.Renew()
		before := len(server.Tried())
		for _, known := range []Known{{HostKey: conn.HostKey()}, {Fingerprint: Fingerprint(conn.HostKey())}} {
			if _, err := Open(t.Context(), target, login, known); ProblemOf(err) != Changed {
				t.Errorf("another server: %v", err)
			}
		}
		// Asking who it is does not say it either.
		now, err := HostKeyOf(t.Context(), target)
		if err != nil || now == conn.HostKey() || Fingerprint(now) == "" {
			t.Errorf("its key is %q, %v", now, err)
		}
		if tried := server.Tried()[before:]; len(tried) != 0 {
			t.Error("the panel sent the password to another server")
		}
		if _, err := Open(t.Context(), target, login, Known{HostKey: now}); err != nil {
			t.Errorf("the key that it says is not its own: %v", err)
		}
	})
	t.Run("nobody there", func(t *testing.T) {
		if _, err := HostKeyOf(t.Context(), Target{Host: "127.0.0.1", Port: 1, User: "root"}); ProblemOf(err) != Unreachable {
			t.Errorf("the error is %v", err)
		}
	})
}

func TestShell(t *testing.T) {
	server, target, key := newServer(t)
	conn := open(t, target, key, "")
	if _, err := conn.Shell(t.Context(), 80, 24); !errors.Is(err, ErrNoShell) {
		t.Errorf("a user without a shell: %v", err)
	}
	server.GiveShell(true)
	shell, err := conn.Shell(t.Context(), 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	opened := server.Shells()[0]
	if cols, rows, _ := opened.Size(); cols != 100 || rows != 30 || opened.Term != "xterm-256color" {
		t.Errorf("the terminal is %s of %d by %d", opened.Term, cols, rows)
	}
	answer := make([]byte, 3)
	if _, err := io.WriteString(shell, "ls\r"); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(shell, answer); err != nil || string(answer) != "ls\r" {
		t.Errorf("it answered %q, %v", answer, err)
	}
	if err := shell.Resize(t.Context(), 120, 50); err != nil {
		t.Error(err)
	}
	if _, err := io.WriteString(shell, "exit\r"); err != nil {
		t.Fatal(err)
	}
	if rest, err := io.ReadAll(shell); err != nil || string(rest) != "exit\r" {
		t.Errorf("it ended with %q, %v", rest, err)
	}
	if code, err := shell.ExitCode(t.Context()); err != nil || code != 7 {
		t.Errorf("the code is %d, %v", code, err)
	}
	// The server hears the new size apart from what somebody writes.
	for range 500 {
		if cols, _, _ := opened.Size(); cols == 120 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if cols, rows, _ := opened.Size(); cols != 120 || rows != 50 {
		t.Errorf("the size is %d by %d", cols, rows)
	}

	// Closing the window ends the shell, and not the connection.
	second, err := conn.Shell(t.Context(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_ = second.Close()
	for range 500 {
		if _, _, closed := server.Shells()[1].Size(); closed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, _, closed := server.Shells()[1].Size(); !closed {
		t.Error("the shell goes on")
	}
	if _, err := conn.Detect(t.Context(), ""); err != nil {
		t.Errorf("the connection ended with it: %v", err)
	}
}

func TestOpen(t *testing.T) {
	server, target, key := newServer(t)
	conn := open(t, target, key, "")
	if !strings.HasPrefix(Fingerprint(conn.HostKey()), "SHA256:") {
		t.Errorf("the fingerprint of %q is %q", conn.HostKey(), Fingerprint(conn.HostKey()))
	}
	// The same server is known the next time.
	open(t, target, key, conn.HostKey())

	docker, err := conn.DialDocker(t.Context(), Socket)
	if err != nil {
		t.Fatal(err)
	}
	answer := make([]byte, 5)
	if _, err := io.WriteString(docker, "hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(docker, answer); err != nil || string(answer) != "hello" {
		t.Errorf("Docker answered %q, %v", answer, err)
	}

	t.Run("another key of the server", func(t *testing.T) {
		server.Renew()
		if _, err := Open(t.Context(), target, Login{Key: key}, Known{HostKey: conn.HostKey()}); ProblemOf(err) != Changed {
			t.Errorf("the error is %v", err)
		}
		// Without knowing it, it is another server.
		if other := open(t, target, key, ""); other.HostKey() == conn.HostKey() {
			t.Error("the server has the same key")
		}
	})
	t.Run("a key that cannot enter", func(t *testing.T) {
		if _, err := Open(t.Context(), target, Login{Key: newKey(t)}, Known{}); ProblemOf(err) != Refused {
			t.Errorf("the error is %v", err)
		}
	})
	t.Run("a stored key that is not one", func(t *testing.T) {
		if _, err := Open(t.Context(), target, Login{Key: key}, Known{HostKey: "nothing"}); err == nil {
			t.Error("it connected")
		}
	})
}

func TestOpenWithoutSSH(t *testing.T) {
	key := newKey(t)
	listen := func(t *testing.T, serve func(net.Conn)) Target {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				go serve(conn)
			}
		}()
		return Target{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "root"}
	}

	t.Run("nobody listens", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := listener.Addr().(*net.TCPAddr).Port
		_ = listener.Close()
		if _, err := Open(t.Context(), Target{Host: "127.0.0.1", Port: port, User: "root"}, Login{Key: key}, Known{}); ProblemOf(err) != Unreachable {
			t.Errorf("the error is %v", err)
		}
	})
	t.Run("another kind of server", func(t *testing.T) {
		target := listen(t, func(conn net.Conn) {
			_, _ = io.WriteString(conn, strings.Repeat("HTTP/1.1 400 Bad Request\r\n", 100))
			_ = conn.Close()
		})
		if _, err := Open(t.Context(), target, Login{Key: key}, Known{}); ProblemOf(err) != NotSSH {
			t.Errorf("the error is %v", err)
		}
	})
	t.Run("another kind of server that says little", func(t *testing.T) {
		target := listen(t, func(conn net.Conn) {
			_, _ = io.WriteString(conn, "220 mail.example.com\r\n")
			_ = conn.Close()
		})
		if _, err := Open(t.Context(), target, Login{Key: key}, Known{}); ProblemOf(err) != NotSSH {
			t.Errorf("the error is %v", err)
		}
	})
	t.Run("somebody that hangs up", func(t *testing.T) {
		target := listen(t, func(conn net.Conn) { _ = conn.Close() })
		if _, err := Open(t.Context(), target, Login{Key: key}, Known{}); ProblemOf(err) != Unreachable {
			t.Errorf("the error is %v", err)
		}
	})
	t.Run("somebody that says nothing", func(t *testing.T) {
		target := listen(t, func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) })
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if _, err := Open(ctx, target, Login{Key: key}, Known{}); ProblemOf(err) != Unreachable {
			t.Errorf("the error is %v", err)
		}
	})
	t.Run("who asks goes away", func(t *testing.T) {
		target := listen(t, func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) })
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(100*time.Millisecond, cancel)
		if _, err := Open(ctx, target, Login{Key: key}, Known{}); !errors.Is(err, context.Canceled) {
			t.Errorf("the error is %v", err)
		}
	})
}

func TestNames(t *testing.T) {
	for host, valid := range map[string]bool{
		"192.0.2.10": true, "2001:db8::1": true, "example.com": true, "server-1": true, "localhost": true,
		"": false, "-a": false, "a b": false, "root@host": false, "host:22": false, "a..b": false, "host/path": false,
		strings.Repeat("a", 254): false,
	} {
		if ValidHost(host) != valid {
			t.Errorf("ValidHost(%q) is %v", host, !valid)
		}
	}
	for user, valid := range map[string]bool{
		"root": true, "ubuntu": true, "deploy.user-1": true, "": false, "-l": false, "a b": false, "a;b": false, "a@b": false,
	} {
		if ValidUser(user) != valid {
			t.Errorf("ValidUser(%q) is %v", user, !valid)
		}
	}
	if address := (Target{Host: "2001:db8::1", Port: 22}).Address(); address != "[2001:db8::1]:22" {
		t.Errorf("the address is %q", address)
	}
}

func TestDetect(t *testing.T) {
	for said, want := range map[string]Docker{"ready": DockerReady, "denied": DockerDenied, "stopped": DockerStopped, "missing": DockerMissing} {
		t.Run(said, func(t *testing.T) {
			server, target, key := newServer(t)
			server.Run(remotetest.Linux(said))
			got, err := open(t, target, key, "").Detect(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			if got.Docker != want || got.Name != "web-1" || got.System != "Ubuntu 26.10" || got.Machine != "x86_64" || got.Socket != Socket || (got.Engine == EngineDocker) != (want != DockerMissing) {
				t.Errorf("it is %+v", got)
			}
		})
	}
	t.Run("the socket cannot be reached", func(t *testing.T) {
		server, target, key := newServer(t)
		server.Docker(nil)
		conn := open(t, target, key, "")
		if got, err := conn.Detect(t.Context(), ""); err != nil || got.Docker != DockerBlocked {
			t.Errorf("it is %+v, %v", got, err)
		}
		if _, err := conn.DialDocker(t.Context(), Socket); ProblemOf(err) != NoSocket {
			t.Errorf("the error is %v", err)
		}
	})
	t.Run("without commands", func(t *testing.T) {
		server, target, key := newServer(t)
		server.Run(nil)
		conn := open(t, target, key, "")
		// The socket is enough to use Docker.
		if got, err := conn.Detect(t.Context(), ""); err != nil || got.Docker != DockerReady {
			t.Errorf("it is %+v, %v", got, err)
		}
		server.Docker(nil)
		if got, err := conn.Detect(t.Context(), ""); err != nil || got.Docker != DockerUnknown {
			t.Errorf("it is %+v, %v", got, err)
		}
	})
	t.Run("a command that does not end", func(t *testing.T) {
		server, target, key := newServer(t)
		server.Run(func(string, io.Reader, io.Writer) int { <-t.Context().Done(); return 0 })
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		if _, err := open(t, target, key, "").Detect(ctx, ""); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the error is %v", err)
		}
	})
}

// A server can say anything: what it says is only a text, and a short one.
func TestDetectDoesNotTrustTheServer(t *testing.T) {
	got := parseSystem("docker=rm -rf\nname=a\x1b[31mb\nPRETTY_NAME=\""+strings.Repeat("x", 500)+"\"\nmachine=\xff\xfe1\nother=1\nnothing\nuser=1/../../root\n", "")
	if got.Docker != DockerUnknown || got.Name != "a[31mb" || len(got.System) != 100 || got.Machine != "1" || len(got.Ready) > 0 {
		t.Errorf("it is %+v", got)
	}
}

// What a server has decides which engine the panel uses, and one that somebody
// chose stays.
func TestWhichEngine(t *testing.T) {
	const own = "/run/user/1000/podman/podman.sock"
	for said, want := range map[string]struct {
		asked, socket string
		docker        Docker
		engine        Engine
	}{
		"docker=ready podman=ready":                        {"", Socket, DockerReady, EngineDocker},
		"docker=ready podman=ready ":                       {PodmanSocket, PodmanSocket, DockerReady, EnginePodman},
		"docker=missing podman=ready":                      {"", PodmanSocket, DockerReady, EnginePodman},
		"docker=missing podman=ready user=1000 own=ready":  {"", own, DockerReady, EnginePodman},
		"docker=missing podman=ready user=1000 own=ready ": {PodmanSocket, PodmanSocket, DockerReady, EnginePodman},
		"docker=denied podman=stopped user=1000 own=ready": {"", own, DockerReady, EnginePodman},
		"docker=denied podman=stopped":                     {"", Socket, DockerDenied, EngineDocker},
		"docker=stopped podman=ready":                      {Socket, Socket, DockerStopped, EngineDocker},
		"docker=missing podman=stopped":                    {"", PodmanSocket, DockerStopped, EnginePodman},
		"docker=missing podman=stopped user=0":             {"", PodmanSocket, DockerStopped, EnginePodman},
		"docker=missing podman=stopped user=1000":          {"", own, DockerStopped, EnginePodman},
		"docker=missing podman=stopped user=1;ls":          {"", PodmanSocket, DockerStopped, EnginePodman},
		"docker=missing podman=ready ":                     {own, own, DockerStopped, EnginePodman},
		"docker=ready podman=missing":                      {PodmanSocket, PodmanSocket, DockerMissing, ""},
		"docker=missing podman=missing":                    {"", Socket, DockerMissing, ""},
		"":                                                 {"", Socket, DockerUnknown, ""},
	} {
		got := parseSystem(strings.ReplaceAll(said, " ", "\n"), want.asked)
		if got.Socket != want.socket || got.Docker != want.docker || got.Engine != want.engine || got.Rootless != (want.socket == own) {
			t.Errorf("%q with %q is %+v", said, want.asked, got)
		}
	}
	both := parseSystem("docker=ready\npodman=ready\nuser=1000\nown=ready", "")
	if got := both.Engines(); !slices.Equal(got, []Engine{EngineDocker, EnginePodman}) || both.SocketOf(EnginePodman) != own || both.SocketOf(EngineDocker) != Socket {
		t.Errorf("the engines are %v", got)
	}
	if none := parseSystem("docker=ready\npodman=missing\nuser=0", ""); none.SocketOf(EnginePodman) != PodmanSocket || len(none.Engines()) != 1 {
		t.Errorf("a server with only Docker: %+v", none)
	}
	for socket, engine := range map[string]Engine{
		Socket: EngineDocker, PodmanSocket: EnginePodman, own: EnginePodman, "": "", "/run/user/0/podman/podman.sock": "",
		"/run/user/1/../../x/podman/podman.sock": "", own + "\n": "", "/run/ssh.sock": "",
	} {
		if got := EngineOf(socket); got != engine {
			t.Errorf("%q is of %q", socket, got)
		}
	}
}

func TestMeasure(t *testing.T) {
	server, target, key := newServer(t)
	conn := open(t, target, key, "")
	first, err := conn.Measure(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	second, err := conn.Measure(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.HasPrefix(first, "cpu  ") || strings.Contains(first, measureEnd) {
		t.Errorf("the measurements are %q and %q", first, second)
	}

	t.Run("who asks goes away", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, _ = conn.Measure(ctx)
		if _, err := conn.Measure(t.Context()); err != nil {
			t.Errorf("the next one failed: %v", err)
		}
	})
	t.Run("the command ends", func(t *testing.T) {
		server.Run(func(string, io.Reader, io.Writer) int { return 1 })
		if _, err := open(t, target, key, "").Measure(t.Context()); err == nil {
			t.Error("it measured something")
		}
	})
	t.Run("a server that says too much", func(t *testing.T) {
		server.Run(func(_ string, _ io.Reader, out io.Writer) int {
			for {
				if _, err := io.WriteString(out, strings.Repeat("x", 1000)+"\n"); err != nil {
					return 0
				}
			}
		})
		if _, err := open(t, target, key, "").Measure(t.Context()); err == nil {
			t.Error("it read everything")
		}
	})
}

// A server that leaves things without an answer loses the connection, and the
// panel does not keep what it sent.
func TestAServerThatDoesNotAnswer(t *testing.T) {
	server, target, key := newServer(t)
	conn := open(t, target, key, "")
	docker, err := conn.DialDocker(t.Context(), Socket)
	if err != nil {
		t.Fatal(err)
	}
	server.Freeze()
	_ = docker.Close()
	for range maxPending - 1 {
		ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
		if _, err := conn.DialDocker(ctx, Socket); err == nil {
			t.Fatal("a server that does not answer opened something")
		}
		cancel()
	}
	select {
	case <-conn.Down():
		t.Fatalf("it lost the connection with %d things pending", conn.pending.Load())
	default:
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	_, _ = conn.DialDocker(ctx, Socket)
	select {
	case <-conn.Down():
	case <-time.After(5 * time.Second):
		t.Error("the connection is still there")
	}
}

// What the server answers is not pending.
func TestNothingStaysPending(t *testing.T) {
	_, target, key := newServer(t)
	conn := open(t, target, key, "")
	for range 2 * maxPending {
		docker, err := conn.DialDocker(t.Context(), Socket)
		if err != nil {
			t.Fatal(err)
		}
		_ = docker.Close()
		if _, err := conn.Detect(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
	}
	for limit := time.Now().Add(5 * time.Second); conn.pending.Load() > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(limit) {
			t.Fatalf("%d things are pending", conn.pending.Load())
		}
	}
}

// The commands are constants that only read. Every shell gives them to sh as
// they are, because they have nothing that a shell changes inside of single
// quotes.
func TestCommands(t *testing.T) {
	for _, text := range []string{detect, measure} {
		if strings.ContainsAny(text, "'\\!\n") {
			t.Errorf("a shell can change this text: %s", text)
		}
		plain := strings.NewReplacer(">/dev/null 2>&1", "", "2>/dev/null", "").Replace(text)
		if strings.Contains(plain, ">") {
			t.Errorf("this text writes: %s", text)
		}
		for _, shell := range []string{"/bin/sh", "/bin/bash", "/bin/zsh", "/bin/dash", "/bin/tcsh"} {
			if _, err := os.Stat(shell); err != nil {
				continue
			}
			run := exec.CommandContext(t.Context(), shell, "-c", command(text))
			run.Stdin = strings.NewReader("\n")
			output, err := run.Output()
			var ended *exec.ExitError
			if err != nil && !errors.As(err, &ended) {
				t.Fatal(err)
			}
			want := "docker="
			if text == measure {
				want = measureEnd
			}
			if !strings.Contains(string(output), want) {
				t.Errorf("%s wrote %q for %s", shell, output, text)
			}
		}
	}
}

// Nothing else of the package can run something on a server. TestInstallCommands
// looks at the ones that install an engine.
func TestOnlyTheseCommands(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("the files of the package are not here")
	}
	starts, channels, kinds := 0, 0, 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		content, err := os.ReadFile(file) //nolint:gosec // a file of this package
		if err != nil {
			t.Fatal(err)
		}
		text := string(content)
		starts += strings.Count(text, ".Start(")
		channels += strings.Count(text, ".OpenChannel(") + strings.Count(text, ".NewSession(")
		kinds += strings.Count(text, "c.open(ctx, ")
		if strings.Count(text, ".Start(") != strings.Count(text, ".Start(command(measure))")+strings.Count(text, ".Start(command(text))") {
			t.Errorf("%s starts something else", file)
		}
		for _, other := range []string{".Run(", ".Output(", ".CombinedOutput(", ".Shell(", ".RequestSubsystem(", ".RequestPty(", ".Setenv("} {
			if strings.Contains(text, "session"+other) {
				t.Errorf("%s uses %s", file, other)
			}
		}
		if strings.Count(text, "c.output(") != strings.Count(text, "c.output(ctx, detect)") {
			t.Errorf("%s asks for another output", file)
		}
	}
	if starts != 3 {
		t.Errorf("there are %d places that start a command", starts)
	}
	if channels != 1 || kinds != 2 {
		t.Errorf("there are %d places that open something inside of a connection, for %d kinds of things", channels, kinds)
	}
}
