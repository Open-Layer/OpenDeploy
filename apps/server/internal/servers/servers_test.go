package servers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
)

type logs struct {
	mu      sync.Mutex
	content bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.content.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.content.String()
}

// fixture is the service on a data directory, as a start of the panel opens it.
type fixture struct {
	*Service
	t    *testing.T
	dir  string
	logs *logs
	// away is the engine of every other server.
	away *dockertest.Fake
	stop func()
	// noScript is why the panel has no script that installs an engine.
	noScript error
}

func start(t *testing.T, dir string) *fixture {
	t.Helper()
	f := &fixture{t: t, dir: dir, logs: &logs{}, away: &dockertest.Fake{InfoValue: docker.Info{Version: "29.1.0"}}}
	logger := slog.New(slog.NewTextHandler(f.logs, nil))
	db, err := store.Open(context.Background(), dir, logger)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	uploaded, err := uploads.New(filepath.Join(dir, "code"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.Service, err = New(ctx, Options{
		Uploads: uploaded,
		Store:   db, Box: box, Registries: registries.NewService(db, box), Log: logger,
		Engine: &dockertest.Fake{}, Host: hostinfo.NewSampler(hostinfo.NewReader(dir), time.Second, 2),
		Open:     func(docker.Door) (docker.Engine, error) { return f.away, nil },
		StackKey: []byte("only for the tests"), Explain: func(err error) error { return err },
		Installer: func() ([]byte, error) { return []byte("the script"), f.noScript },
		Timing:    remote.Timing{Ask: 100 * time.Millisecond, Answer: 300 * time.Millisecond, FirstWait: 10 * time.Millisecond, LastWait: 50 * time.Millisecond},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.stop = sync.OnceFunc(func() {
		cancel()
		f.Wait(10 * time.Second)
		_ = db.Close()
	})
	t.Cleanup(f.stop)
	return f
}

// machine is a server that accepts the key of the panel.
func (f *fixture) machine(state string) (*remotetest.Server, Draft) {
	f.t.Helper()
	key, err := f.Key(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	server := remotetest.New(f.t, key.Line)
	server.Run(remotetest.Linux(state))
	if state == "ready" {
		withDocker(server)
	}
	return server, Draft{Name: "Shop", Address: "127.0.0.1", Port: server.Port(), Username: "root", Tags: []string{"web"}}
}

func withDocker(server *remotetest.Server) { server.Docker(anEngine) }

func anEngine() (net.Conn, error) {
	near, far := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, far) }()
	return near, nil
}

func (f *fixture) add(draft Draft) *Server {
	f.t.Helper()
	server, err := f.Add(context.Background(), draft)
	if err != nil {
		f.t.Fatal(err)
	}
	return server
}

// until waits for something about a server.
func until(t *testing.T, server *Server, what string, ok func(v View) bool) View {
	t.Helper()
	for range 1000 {
		if view := server.View(); ok(view) {
			return view
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the server is never %s: %+v", what, server.View())
	return View{}
}

func connected(v View) bool { return v.Status.State == remote.Connected }

func wantCode(t *testing.T, err error, code, field string) {
	t.Helper()
	var refused *spec.Error
	if !errors.As(err, &refused) || refused.Code != code {
		t.Errorf("err = %v, want %s", err, code)
		return
	}
	if field != "" && (len(refused.Fields) == 0 || refused.Fields[0].Field+"."+refused.Fields[0].Code != field) {
		t.Errorf("the fields are %+v, want %s", refused.Fields, field)
	}
}

func TestThePanelHasItsOwnServer(t *testing.T) {
	f := start(t, t.TempDir())
	list := f.List()
	if len(list) != 1 || list[0].ID != store.LocalServer {
		t.Fatalf("the servers are %+v", list)
	}
	view := list[0].View()
	if !view.Local || !connected(view) || view.System.Docker != remote.DockerReady || view.Fingerprint != "" {
		t.Errorf("the server of the panel is %+v", view)
	}
	if _, err := f.Store.ServerKey(context.Background()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a panel with one server has a key: %v", err)
	}

	name, address := " Panel ", "example.com"
	updated, err := f.Update(context.Background(), store.LocalServer, Change{Name: &name, Tags: []string{"home", "Home", " "}})
	if err != nil || updated.View().Name != "Panel" || !reflect.DeepEqual(updated.View().Tags, []string{"home"}) {
		t.Errorf("updated %+v, %v", updated, err)
	}
	_, err = f.Update(context.Background(), store.LocalServer, Change{Address: &address})
	wantCode(t, err, "server.is_panel", "")
	_, err = f.Delete(context.Background(), store.LocalServer, false)
	wantCode(t, err, "server.is_panel", "")
	if view := list[0].Refresh(context.Background()); !connected(view) {
		t.Errorf("refreshed %+v", view)
	}
}

func TestAddingAServer(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	machine, draft := f.machine("ready")

	found, err := f.Check(ctx, draft)
	if err != nil || found.System.Docker != remote.DockerReady || found.Version != "29.1.0" || !strings.HasPrefix(found.Fingerprint, "SHA256:") || found.System.System == "" {
		t.Fatalf("the test says %+v, %v", found, err)
	}
	if len(f.List()) != 1 {
		t.Error("the test added the server")
	}
	draft.Fingerprint = "SHA256:another"
	_, err = f.Add(ctx, draft)
	wantCode(t, err, "server.changed", "")

	draft.Fingerprint = found.Fingerprint
	server := f.add(draft)
	view := until(t, server, "connected", connected)
	if view.Local || view.Name != "Shop" || view.Fingerprint != found.Fingerprint || view.System.Docker != remote.DockerReady {
		t.Errorf("added %+v", view)
	}
	if got, ok := f.Get(server.ID); !ok || got != server || len(f.List()) != 2 || f.List()[0].ID != store.LocalServer {
		t.Error("the server is not in the list, or not after the one of the panel")
	}
	for range 200 {
		if len(server.Host.History()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sample := server.Host.Latest(); sample.Memory == nil || sample.Memory.Total == 0 {
		t.Errorf("the server is not measured: %+v", sample)
	}

	_, same := f.machine("ready")
	_, err = f.Add(ctx, same)
	wantCode(t, err, "server.name_taken", "")
	draft.Name = "Other"
	_, err = f.Add(ctx, draft)
	wantCode(t, err, "server.address_taken", "")

	machine.Accept()
	_, err = f.Check(ctx, draft)
	wantCode(t, err, "server.refused", "")
	machine.Close()
	_, err = f.Check(ctx, draft)
	wantCode(t, err, "server.unreachable", "")
}

func TestWhatIsNotAServer(t *testing.T) {
	f := start(t, t.TempDir())
	good := Draft{Name: "Shop", Address: "192.0.2.1", Port: 22, Username: "root"}
	for field, change := range map[string]func(d *Draft){
		"name.required":           func(d *Draft) { d.Name = "  " },
		"name.invalid_format":     func(d *Draft) { d.Name = "a\nb" },
		"address.invalid_format":  func(d *Draft) { d.Address = "root@example.com" },
		"port.too_large":          func(d *Draft) { d.Port = 70000 },
		"username.invalid_format": func(d *Draft) { d.Username = "-oProxyCommand=x" },
		"tags.invalid_format":     func(d *Draft) { d.Tags = []string{strings.Repeat("x", 33)} },
		"tags.too_many":           func(d *Draft) { d.Tags = strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",") },
	} {
		draft := good
		change(&draft)
		_, err := f.Add(context.Background(), draft)
		wantCode(t, err, "request.invalid", field)
	}
	for _, address := range []string{"", "https://example.com", "example.com:22", "a b", "$(id)", "example..com"} {
		_, err := f.Check(context.Background(), Draft{Address: address, Port: 22, Username: "root"})
		wantCode(t, err, "request.invalid", "address.invalid_format")
	}
}

// A server without Docker is added too, and its Docker appears later.
func TestDockerAppears(t *testing.T) {
	f := start(t, t.TempDir())
	machine, draft := f.machine("missing")
	found, err := f.Check(context.Background(), draft)
	if err != nil || found.System.Docker != remote.DockerMissing || found.Version != "" {
		t.Fatalf("the test says %+v, %v", found, err)
	}
	server := f.add(draft)
	if view := until(t, server, "connected", connected); view.System.Docker != remote.DockerMissing {
		t.Errorf("it has %+v", view.System)
	}
	attempts := machine.Attempts()
	machine.Run(remotetest.Linux("ready"))
	withDocker(machine)
	if view := server.Refresh(context.Background()); !connected(view) || view.System.Docker != remote.DockerReady {
		t.Errorf("after installing it, the server is %+v", view)
	}
	if machine.Attempts() == attempts {
		t.Error("the panel asked on the same connection, where the user does not have its new groups")
	}
	attempts = machine.Attempts()
	if view := server.Refresh(context.Background()); !connected(view) || machine.Attempts() != attempts {
		t.Errorf("asking again ended a connection that works: %+v", view)
	}
}

// An administrator installs an engine from the panel, and its pages appear.
func TestInstallAnEngine(t *testing.T) {
	f := start(t, t.TempDir())
	machine, draft := f.machine("missing")
	server := f.add(draft)
	until(t, server, "connected", connected)
	install := func(engine remote.Engine) error {
		return f.InstallEngine(context.Background(), server.ID, engine, "es")
	}
	// run says how the script goes: it waits for steps, and ends with a code.
	steps, code, linux := make(chan string), make(chan int), remotetest.Linux("missing")
	machine.Run(func(command string, in io.Reader, out io.Writer) int {
		if !strings.Contains(command, "--only-engine docker --lang es") {
			return linux(command, in, out)
		}
		script, _ := io.ReadAll(in)
		_, _ = out.Write(append(script, '\n'))
		for {
			select {
			case step := <-steps:
				_, _ = io.WriteString(out, step)
			case ended := <-code:
				return ended
			}
		}
	})

	if err := install(remote.EngineDocker); err != nil {
		t.Fatal(err)
	}
	wantCode(t, install(remote.EngineDocker), "server.installing", "")
	wantCode(t, install(remote.EnginePodman), "server.installing", "")
	steps <- "Instalo Docker\n"
	view := until(t, server, "installing", func(v View) bool {
		return v.Installation != nil && v.Installation.Said == "the script\nInstalo Docker\n"
	})
	if one := view.Installation; one.Engine != remote.EngineDocker || !one.Running || one.Problem != "" {
		t.Errorf("it is installing %+v", one)
	}
	// Nobody moves the server meanwhile.
	user := "ana"
	_, err := f.Update(context.Background(), server.ID, Change{Username: &user})
	wantCode(t, err, "server.busy", "")
	code <- 1
	view = until(t, server, "without it", func(v View) bool { return v.Installation != nil && !v.Installation.Running })
	if one := view.Installation; one.Problem != InstallFailed || !strings.HasSuffix(one.Said, "Instalo Docker\n") {
		t.Errorf("a script that failed leaves %+v", one)
	}

	// Without root, the panel says it.
	for ended, problem := range map[int]string{77: InstallNeedsRoot, 3: InstallFailed} {
		if err := install(remote.EngineDocker); err != nil {
			t.Fatal(err)
		}
		code <- ended
		until(t, server, problem, func(v View) bool { return v.Installation != nil && v.Installation.Problem == problem })
	}

	// The connection ends in the middle.
	if err := install(remote.EngineDocker); err != nil {
		t.Fatal(err)
	}
	steps <- "Instalo Docker\n"
	machine.Cut()
	until(t, server, "lost", func(v View) bool { return v.Installation != nil && v.Installation.Problem == InstallLost })
	code <- 0
	until(t, server, "connected", connected)

	// It went on there: the panel finds the engine, and enters again to use it. It
	// does not try forever.
	machine.Run(remotetest.Linux("denied"))
	for tries := 1; tries <= maxEntered+1; tries++ {
		attempts := machine.Attempts()
		status, _ := server.link.Look()
		server.look(status)
		until(t, server, "denied", func(v View) bool {
			again := machine.Attempts() > attempts || tries > maxEntered
			return again && connected(v) && v.System.Docker == remote.DockerDenied && v.Installation == nil
		})
		if tries > maxEntered && machine.Attempts() > attempts {
			t.Error("the panel enters again forever")
		}
	}
	machine.Run(remotetest.Linux("missing"))
	status, _ := server.link.Look()
	server.look(status)
	until(t, server, "without an engine", func(v View) bool { return connected(v) && v.System.Docker == remote.DockerMissing })
	machine.Run(func(command string, in io.Reader, out io.Writer) int {
		if !strings.Contains(command, "--only-engine") {
			return linux(command, in, out)
		}
		_, _ = io.Copy(io.Discard, in)
		_, _ = io.WriteString(out, <-steps)
		return <-code
	})

	// The user is in the group of Docker only in the next connection.
	if err := install(remote.EngineDocker); err != nil {
		t.Fatal(err)
	}
	steps <- "Instalo Docker\n"
	attempts := machine.Attempts()
	withDocker(machine)
	code <- 0
	ready := remotetest.Linux("ready")
	machine.Run(ready)
	until(t, server, "ready", func(v View) bool { return v.System.Docker == remote.DockerReady && v.Installation == nil })
	if machine.Attempts() == attempts {
		t.Error("the panel looked for the engine on the same connection")
	}
	wantCode(t, install(remote.EngineDocker), "server.has_engine", "")
}

func TestWhereNobodyInstallsAnEngine(t *testing.T) {
	f := start(t, t.TempDir())
	wantCode(t, f.InstallEngine(context.Background(), store.LocalServer, remote.EngineDocker, "en"), "server.is_panel", "")
	wantCode(t, f.InstallEngine(context.Background(), 99, remote.EngineDocker, "en"), "server.not_found", "")
	machine, draft := f.machine("missing")
	server := f.add(draft)
	until(t, server, "connected", connected)
	wantCode(t, f.InstallEngine(context.Background(), server.ID, "containerd", "en"), "server.no_package", "")
	f.noScript = errors.New("there is no such file")
	wantCode(t, f.InstallEngine(context.Background(), server.ID, remote.EngineDocker, "en"), "server.no_installer", "")
	f.noScript = nil
	machine.Run(func(command string, in io.Reader, out io.Writer) int {
		if strings.Contains(command, "while read") {
			return 0
		}
		_, _ = io.WriteString(out, "docker=missing\npodman=missing\nID=alpine\nVERSION_ID=3.23.0\n")
		return 0
	})
	if view := server.Refresh(context.Background()); len(view.System.Offers) > 0 {
		t.Errorf("it offers %v", view.System.Offers)
	}
	wantCode(t, f.InstallEngine(context.Background(), server.ID, remote.EngineDocker, "en"), "server.no_package", "")
	machine.Close()
	until(t, server, "gone", func(v View) bool { return v.Status.Problem == remote.Unreachable })
	wantCode(t, f.InstallEngine(context.Background(), server.ID, remote.EngineDocker, "en"), "server.unreachable", "")
}

// The panel keeps the end of what the script says, in whole lines.
func TestLastOf(t *testing.T) {
	long := strings.Repeat("a line of the script\n", 1000)
	if got := lastOf(long + "\x1b[31mthe end\r\n"); len(got) > maxSaid || !strings.HasPrefix(got, "a line of the script\n") || !strings.HasSuffix(got, "[31mthe end\n") {
		t.Errorf("it keeps %q", got[max(0, len(got)-60):])
	}
}

// The first engine that works is the one of the server, until somebody says
// another thing.
func TestTheEngineOfAServer(t *testing.T) {
	ctx := context.Background()
	const own = "/run/user/1000/podman/podman.sock"
	uses := func(t *testing.T, f *fixture, server *Server, socket string) {
		t.Helper()
		view := until(t, server, "connected", connected)
		stored, err := f.Store.Server(ctx, server.ID)
		if err != nil || stored.Socket != socket || server.link.Socket() != socket || view.Socket != socket || view.System.Engine != remote.EngineOf(socket) || view.System.Docker != remote.DockerReady {
			t.Errorf("the server uses %q, stored %q, and is %+v, %v", server.link.Socket(), stored.Socket, view, err)
		}
	}

	t.Run("with the two", func(t *testing.T) {
		dir := t.TempDir()
		f := start(t, dir)
		machine, draft := f.machine("ready\npodman=ready\nuser=1000\nown=ready")
		withDocker(machine)
		machine.Socket(own, anEngine)
		machine.Socket(remote.PodmanSocket, anEngine)
		found, err := f.Check(ctx, draft)
		if err != nil || found.System.Engine != remote.EngineDocker || !reflect.DeepEqual(found.System.Engines(), []remote.Engine{remote.EngineDocker, remote.EnginePodman}) {
			t.Fatalf("the test says %+v, %v", found, err)
		}
		draft.Engine = remote.EnginePodman
		if found, err = f.Check(ctx, draft); err != nil || found.System.Engine != remote.EnginePodman || !found.System.Rootless || found.Version == "" {
			t.Fatalf("the test of Podman says %+v, %v", found, err)
		}
		server := f.add(draft)
		uses(t, f, server, own)

		// Docker appears before it on the list, and nobody changes the engine.
		server.Refresh(ctx)
		uses(t, f, server, own)
		name := "Other"
		if server, err = f.Update(ctx, server.ID, Change{Name: &name, Engine: remote.EnginePodman}); err != nil {
			t.Fatal(err)
		}
		uses(t, f, server, own)
		moved, err := f.Update(ctx, server.ID, Change{Engine: remote.EngineDocker})
		if err != nil || moved == server {
			t.Fatalf("the change of engine: %v", err)
		}
		uses(t, f, moved, remote.Socket)

		f.stop()
		f = start(t, dir)
		again, _ := f.Get(server.ID)
		uses(t, f, again, remote.Socket)
	})
	t.Run("without the one that somebody chose", func(t *testing.T) {
		f := start(t, t.TempDir())
		_, draft := f.machine("ready")
		draft.Engine = remote.EnginePodman
		_, err := f.Add(ctx, draft)
		wantCode(t, err, "request.invalid", "engine.not_ready")
		draft.Engine = ""
		server := f.add(draft)
		_, err = f.Update(ctx, server.ID, Change{Engine: remote.EnginePodman})
		wantCode(t, err, "request.invalid", "engine.not_ready")
		uses(t, f, server, remote.Socket)
		_, err = f.Update(ctx, store.LocalServer, Change{Engine: remote.EnginePodman})
		wantCode(t, err, "server.is_panel", "")
	})
	t.Run("that appears later", func(t *testing.T) {
		f := start(t, t.TempDir())
		machine, draft := f.machine("missing\npodman=stopped\nuser=0")
		server := f.add(draft)
		view := until(t, server, "connected", connected)
		if view.System.Docker != remote.DockerStopped || view.System.Engine != remote.EnginePodman || view.Socket != "" {
			t.Errorf("a Podman that does not run: %+v", view)
		}
		machine.Run(remotetest.Linux("missing\npodman=ready\nuser=0"))
		machine.Socket(remote.PodmanSocket, anEngine)
		server.Refresh(ctx)
		uses(t, f, server, remote.PodmanSocket)

		// It stops, and somebody installs Docker: the server waits for its Podman.
		machine.Run(remotetest.Linux("ready\npodman=stopped\nuser=0"))
		machine.Socket(remote.PodmanSocket, nil)
		withDocker(machine)
		if view := server.Refresh(ctx); view.System.Docker != remote.DockerStopped || view.System.Engine != remote.EnginePodman || server.link.Socket() != remote.PodmanSocket {
			t.Errorf("after Podman stopped: %+v", view)
		}
	})
	t.Run("of another user", func(t *testing.T) {
		f := start(t, t.TempDir())
		machine, draft := f.machine("missing\npodman=ready\nuser=0")
		machine.Socket(remote.PodmanSocket, anEngine)
		server := f.add(draft)
		uses(t, f, server, remote.PodmanSocket)
		machine.Run(remotetest.Linux("missing\npodman=stopped\nuser=1000\nown=ready"))
		machine.Socket(remote.PodmanSocket, nil)
		machine.Socket(own, anEngine)
		username := "ana"
		server, err := f.Update(ctx, server.ID, Change{Username: &username})
		if err != nil {
			t.Fatal(err)
		}
		uses(t, f, server, own)
	})
}

// The server of the panel says which engine it has.
func TestTheEngineOfThePanel(t *testing.T) {
	f := start(t, t.TempDir())
	server, _ := f.Get(store.LocalServer)
	until(t, server, "recognised", func(v View) bool { return v.System.Engine == remote.EngineDocker && !v.System.Rootless })
}

func TestAServerThatIsAnotherOne(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	machine, draft := f.machine("ready")
	server := f.add(draft)
	before := until(t, server, "connected", connected)

	machine.Renew()
	machine.Cut()
	until(t, server, "refused by the panel", func(v View) bool { return v.Status.Problem == remote.Changed })
	if view := server.Refresh(ctx); view.Status.Problem != remote.Changed {
		t.Errorf("asking again accepted it: %+v", view)
	}
	name := "New name"
	if _, err := f.Update(ctx, server.ID, Change{Name: &name}); err != nil {
		t.Errorf("a server that is not connected cannot change its name: %v", err)
	}
	user := "ana"
	_, err := f.Update(ctx, server.ID, Change{Username: &user})
	wantCode(t, err, "server.changed", "")
	_, err = f.Update(ctx, server.ID, Change{Fingerprint: "SHA256:another"})
	wantCode(t, err, "server.changed", "")

	found, err := f.Check(ctx, draft)
	if err != nil || found.Fingerprint == before.Fingerprint {
		t.Fatalf("the test says %+v, %v", found, err)
	}
	if server, err = f.Update(ctx, server.ID, Change{Fingerprint: found.Fingerprint}); err != nil {
		t.Fatal(err)
	}
	if view := until(t, server, "connected", connected); view.Fingerprint != found.Fingerprint || view.Name != name {
		t.Errorf("accepted %+v", view)
	}

	// The same server with another address.
	_, other := f.machine("ready")
	_, err = f.Update(ctx, server.ID, Change{Port: &other.Port})
	wantCode(t, err, "server.changed", "")
	found, err = f.Check(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	old := server
	if server, err = f.Update(ctx, server.ID, Change{Port: &other.Port, Fingerprint: found.Fingerprint}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-old.Gone():
	default:
		t.Error("who uses the server at the address of before does not know that it moved")
	}
	if view := until(t, server, "connected", connected); view.Port != other.Port {
		t.Errorf("moved %+v", view)
	}
}

func TestTheKey(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	f := start(t, dir)
	machine, draft := f.machine("ready")
	server := f.add(draft)
	until(t, server, "connected", connected)
	first, err := f.Key(ctx)
	if err != nil || !strings.HasPrefix(first.Line, "ssh-ed25519 ") || first.CreatedAt.IsZero() {
		t.Fatalf("the key is %+v, %v", first, err)
	}

	// The next start uses the same one.
	f.stop()
	f = start(t, dir)
	if again, err := f.Key(ctx); err != nil || again.Line != first.Line {
		t.Errorf("after a start the key is %+v, %v", again, err)
	}
	server, _ = f.Get(server.ID)
	until(t, server, "connected", connected)

	second, err := f.RenewKey(ctx, false)
	if err != nil || second.Line == first.Line {
		t.Fatalf("the new key is %+v, %v", second, err)
	}
	server, _ = f.Get(server.ID)
	until(t, server, "refusing the panel", func(v View) bool { return v.Status.Problem == remote.Refused })
	machine.Accept(second.Line)
	if view := server.Refresh(ctx); !connected(view) {
		t.Errorf("with the new line, the server is %+v", view)
	}

	// No file, and no line of the log, has the private half.
	f.stop()
	text, err := os.ReadFile(filepath.Join(dir, "opendeploy.db"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(text, []byte("PRIVATE KEY")) || strings.Contains(f.logs.String(), "PRIVATE KEY") {
		t.Error("the private key is in clear")
	}

	// Without what opens it, the panel creates another one, and says it.
	if err := os.Remove(filepath.Join(dir, secrets.KeyFile)); err != nil {
		t.Fatal(err)
	}
	f = start(t, dir)
	if third, err := f.Key(ctx); err != nil || third.Line == second.Line || !strings.Contains(f.logs.String(), "creates another one") {
		t.Errorf("after losing the key, it is %+v, %v", third, err)
	}
}

func TestAServerWithAPassword(t *testing.T) {
	ctx := context.Background()
	const secret = "correct horse battery"
	dir := t.TempDir()
	f := start(t, dir)
	machine, draft := f.machine("ready")
	machine.Accept()
	machine.Password(secret, false)

	_, err := f.Check(ctx, draft)
	wantCode(t, err, "server.refused", "")
	draft.Access = ByPassword
	_, err = f.Check(ctx, draft)
	wantCode(t, err, "request.invalid", "password.required")
	draft.Password = "wrong"
	_, err = f.Add(ctx, draft)
	wantCode(t, err, "server.refused_password", "")
	draft.Password = secret
	server := f.add(draft)
	view := until(t, server, "connected", connected)
	if view.Access != ByPassword || view.Password != nil {
		t.Errorf("it is %+v", view)
	}

	// Another key of the panel is not about this server.
	if _, err := f.RenewKey(ctx, false); err != nil {
		t.Fatal(err)
	}
	if again, _ := f.Get(server.ID); again != server || !connected(server.View()) {
		t.Error("another key cut a server that does not use it")
	}

	// The test of a server that is there uses its password, and only there.
	same := Draft{Of: server.ID, Address: draft.Address, Port: draft.Port, Username: draft.Username, Access: ByPassword}
	if _, err := f.Check(ctx, same); err != nil {
		t.Errorf("the test with the password that the panel has: %v", err)
	}
	other := same
	other.Username = "ana"
	_, err = f.Check(ctx, other)
	wantCode(t, err, "request.invalid", "password.required")
	user := "ana"
	_, err = f.Update(ctx, server.ID, Change{Username: &user})
	wantCode(t, err, "request.invalid", "password.required")
	name := "Store"
	if server, err = f.Update(ctx, server.ID, Change{Name: &name}); err != nil {
		t.Fatal(err)
	}

	// Nobody reads it in the disk or in the log, and the next start has it.
	f.stop()
	for _, file := range []string{"opendeploy.db", "opendeploy.db-wal"} {
		text, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if bytes.Contains(text, []byte(secret)) {
			t.Errorf("the password is in clear in %s", file)
		}
	}
	if strings.Contains(f.logs.String(), secret) {
		t.Error("the password is in the log")
	}
	f = start(t, dir)
	server, _ = f.Get(server.ID)
	until(t, server, "connected", connected)

	// Another machine in its place never hears it.
	machine.Renew()
	tried := len(machine.Tried())
	machine.Cut()
	until(t, server, "refused by the panel", func(v View) bool { return v.Status.Problem == remote.Changed })
	_, err = f.Check(ctx, same)
	wantCode(t, err, "server.changed", "")
	now, err := f.FingerprintOf(ctx, server.ID)
	if err != nil || !strings.HasPrefix(now, "SHA256:") || len(machine.Tried()) != tried {
		t.Fatalf("its fingerprint is %q, %v, and it heard %d passwords", now, err, len(machine.Tried())-tried)
	}
	if server, err = f.Update(ctx, server.ID, Change{Fingerprint: now}); err != nil {
		t.Fatal(err)
	}
	until(t, server, "connected", connected)

	// A password that changed there.
	machine.Password("another one", false)
	machine.Cut()
	until(t, server, "refusing the password", func(v View) bool { return v.Status.Problem == remote.RefusedPassword })
	if server, err = f.Update(ctx, server.ID, Change{Password: "another one"}); err != nil {
		t.Fatal(err)
	}
	until(t, server, "connected", connected)

	// From then on, with the key.
	key, err := f.Key(ctx)
	if err != nil {
		t.Fatal(err)
	}
	machine.Accept(key.Line)
	if server, err = f.Update(ctx, server.ID, Change{Access: ByKey}); err != nil {
		t.Fatal(err)
	}
	if view := until(t, server, "connected", connected); view.Access != ByKey {
		t.Errorf("it is %+v", view)
	}
	if count, err := f.Store.CountServerSecrets(ctx); err != nil || count != 0 {
		t.Errorf("the panel still has %d passwords, %v", count, err)
	}
	_, err = f.Update(ctx, store.LocalServer, Change{Password: "x"})
	wantCode(t, err, "server.is_panel", "")
	_, err = f.FingerprintOf(ctx, store.LocalServer)
	wantCode(t, err, "server.is_panel", "")
}

func TestATerminalOfAServer(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	// It does not need an engine.
	machine, draft := f.machine("missing")
	server := f.add(draft)
	until(t, server, "connected", connected)
	_, err := f.OpenTerminal(ctx, server, 80, 24)
	wantCode(t, err, "server.no_shell", "")
	machine.GiveShell(true)
	shell, err := f.OpenTerminal(ctx, server, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(shell, "exit\r"); err != nil {
		t.Fatal(err)
	}
	if said, err := io.ReadAll(shell); err != nil || string(said) != "exit\r" {
		t.Errorf("it said %q, %v", said, err)
	}
	_ = shell.Close()
	machine.Close()
	until(t, server, "away", func(v View) bool { return !connected(v) })
	limited, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := f.OpenTerminal(limited, server, 80, 24); err == nil {
		t.Error("a server that is away gave a shell")
	}

	// The one of the panel goes through its engine, which keeps the image.
	own, _ := f.Get(store.LocalServer)
	engine := f.Engine.(*dockertest.Fake)
	for _, known := range []string{"", "sha256:host"} {
		if _, err := f.OpenTerminal(ctx, own, 100, 30); err != nil {
			t.Fatal(err)
		}
		if last := engine.LastChange(); last.Method != "OpenServerTerminal" || last.Target != known {
			t.Errorf("the engine received %+v, want the image %q", last, known)
		}
	}
	engine.Set(func(e *dockertest.Fake) { e.HostErr = docker.ErrNoHost })
	if _, err := f.OpenTerminal(ctx, own, 100, 30); !errors.Is(err, docker.ErrNoHost) {
		t.Errorf("an engine without root: %v", err)
	}
}

func TestDeletingAServer(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	_, draft := f.machine("ready")
	server := f.add(draft)
	until(t, server, "connected", connected)

	// Not in the middle of a deployment.
	gate := make(chan struct{})
	f.away.Set(func(e *dockertest.Fake) { e.Pulled, e.StackGate = []string{"nginx:1"}, gate })
	request := stacks.Request{Source: stacks.Source{Name: "shop", File: "services: {web: {image: 'nginx:1'}}"}, New: true}
	if err := server.Stacks.Deploy(ctx, request, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	_, err := f.Delete(ctx, server.ID, false)
	wantCode(t, err, "server.busy", "")
	_, err = f.RenewKey(ctx, false)
	wantCode(t, err, "server.busy", "")
	close(gate)
	if err := server.Stacks.Follow(ctx, "shop", func(stacks.Deployment) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if !server.Stacks.Busy() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if view, err := f.Delete(ctx, server.ID, false); err != nil || view.Name != "Shop" {
		t.Fatalf("deleted %+v, %v", view, err)
	}
	select {
	case <-server.Gone():
	default:
		t.Error("who uses the server does not know that it is gone")
	}
	if _, found := f.Get(server.ID); found || len(f.List()) != 1 {
		t.Error("the server is still there")
	}
	for _, call := range f.away.Changes {
		if call.Method != "DeployStack" && call.Method != "PullImage" {
			t.Errorf("deleting it changed the server: %+v", call)
		}
	}
	_, err = f.Delete(ctx, server.ID, false)
	wantCode(t, err, "server.not_found", "")
	_, err = f.Update(ctx, server.ID, Change{})
	wantCode(t, err, "server.not_found", "")
}

// What changes on a server ends there, and never goes on in another one.
func TestRestart(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	_, draft := f.machine("ready")
	server := f.add(draft)
	until(t, server, "connected", connected)

	// It remembers the image, also when the server does not accept it.
	f.away.RestartErr = docker.ErrNoRestart
	if err := f.Restart(ctx, server.ID, false); !errors.Is(err, docker.ErrNoRestart) {
		t.Errorf("a server that does not restart: %v", err)
	}
	f.away.RestartErr = nil
	if err := f.Restart(ctx, server.ID, false); err != nil {
		t.Fatal(err)
	}
	if change := f.away.LastChange(); change.Method != "RestartServer" || change.Target != "sha256:restarter" {
		t.Errorf("%+v", change)
	}

	// Something changes there. It waits, unless somebody insists.
	done, err := server.Change()
	if err != nil {
		t.Fatal(err)
	}
	wantCode(t, f.Restart(ctx, server.ID, false), "server.busy", "")
	if err := f.Restart(ctx, server.ID, true); err != nil {
		t.Errorf("insisting: %v", err)
	}
	done()
	// Afterwards it accepts changes as before.
	if done, err := server.Change(); err != nil {
		t.Errorf("a change after it: %v", err)
	} else {
		done()
	}
	wantCode(t, f.Restart(ctx, 99, false), "server.not_found", "")
}

func TestMovingAServerThatChanges(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	_, draft := f.machine("ready")
	server := f.add(draft)
	until(t, server, "connected", connected)
	_, other := f.machine("ready")
	found, err := f.Check(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	move := Change{Port: &other.Port, Fingerprint: found.Fingerprint}

	done, err := server.Change()
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Update(ctx, server.ID, move)
	wantCode(t, err, "server.busy", "")
	_, err = f.RenewKey(ctx, false)
	wantCode(t, err, "server.busy", "")
	_, err = f.Delete(ctx, server.ID, false)
	wantCode(t, err, "server.busy", "")
	tags := []string{"web"}
	if _, err := f.Update(ctx, server.ID, Change{Tags: tags}); err != nil {
		t.Errorf("its tags cannot change: %v", err)
	}
	// Those that failed do not leave it closed.
	again, err := server.Change()
	if err != nil {
		t.Fatal(err)
	}
	again()
	again()

	// Somebody insists. What is changing has a moment to end, on the server
	// where it started, and nothing else starts.
	insisted := make(chan *Server, 1)
	move.Force = true
	go func() {
		moved, err := f.Update(ctx, server.ID, move)
		if err != nil {
			t.Error(err)
		}
		insisted <- moved
	}()
	<-server.Gone()
	_, err = server.Change()
	wantCode(t, err, "server.moving", "")
	socket, err := server.link.DialDocker(ctx)
	if err != nil {
		t.Errorf("what was changing cannot end: %v", err)
	} else {
		_ = socket.Close()
	}
	select {
	case <-insisted:
		t.Fatal("it did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	done()
	moved := <-insisted
	if view := until(t, moved, "connected", connected); view.Port != other.Port || !slices.Equal(view.Tags, tags) {
		t.Errorf("moved %+v", view)
	}
	started := time.Now()
	if _, err := server.link.DialDocker(remote.WithPatience(ctx, time.Minute)); remote.ProblemOf(err) != remote.Lost || time.Since(started) > 5*time.Second {
		t.Errorf("what started on the other one goes on: %v", err)
	}
	if _, err := moved.Change(); err != nil {
		t.Errorf("nothing can change on it: %v", err)
	}
}

// A deployment that never ends does not keep an administrator from closing the
// way to a server.
func TestInsistingWithADeployment(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	_, draft := f.machine("ready")
	server := f.add(draft)
	until(t, server, "connected", connected)
	f.away.Set(func(e *dockertest.Fake) { e.Pulled, e.StackGate = []string{"nginx:1"}, make(chan struct{}) })
	request := stacks.Request{Source: stacks.Source{Name: "shop", File: "services: {web: {image: 'nginx:1'}}"}, New: true}
	if err := server.Stacks.Deploy(ctx, request, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	first, err := f.Key(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := f.RenewKey(ctx, true); err != nil || key.Line == first.Line {
		t.Fatalf("the new key is %+v, %v", key, err)
	}
	server, _ = f.Get(server.ID)
	if detail, err := f.Store.Stack(ctx, server.ID, "shop"); err != nil || detail.State != store.StackInterrupted {
		t.Errorf("the stack is %+v, %v", detail, err)
	}
	if server.Stacks.Busy() {
		t.Error("the deployment is still there")
	}
}

// Two people change a server at the same time.
func TestTwoChangesAtOnce(t *testing.T) {
	ctx := context.Background()
	f := start(t, t.TempDir())
	_, draft := f.machine("ready")
	server := f.add(draft)
	until(t, server, "connected", connected)

	for name, change := range map[string]Change{"the tags": {Tags: []string{"web"}}, "the user": {Username: new("ana")}} {
		f.changing.Lock()
		type result struct {
			server *Server
			err    error
		}
		changed := make(chan result, 1)
		go func() {
			server, err := f.Update(ctx, server.ID, change)
			changed <- result{server, err}
		}()
		time.Sleep(300 * time.Millisecond)
		// The other one ends first.
		moved := server.record()
		moved.Port++
		moved, err := f.Store.UpdateServer(ctx, moved)
		if err != nil {
			t.Fatal(err)
		}
		server.mu.Lock()
		server.stored = moved
		server.mu.Unlock()
		f.changing.Unlock()
		r := <-changed
		if change.Tags == nil {
			wantCode(t, r.err, "server.busy", "")
			continue
		}
		if r.err != nil {
			t.Fatal(r.err)
		}
		if got := r.server.record(); got.Port != moved.Port || !slices.Equal(got.Tags, change.Tags) {
			t.Errorf("after changing %s, the server is %+v", name, got)
		}
		// The second round needs the server where it is.
		moved.Port, moved.Tags = draft.Port, change.Tags
		if moved, err = f.Store.UpdateServer(ctx, moved); err != nil {
			t.Fatal(err)
		}
		server.mu.Lock()
		server.stored = moved
		server.mu.Unlock()
	}
}

func TestCounts(t *testing.T) {
	f := start(t, t.TempDir())
	_, draft := f.machine("ready")
	server := f.add(draft)
	f.away.Set(func(e *dockertest.Fake) { e.Err = docker.ErrUnavailable })
	if _, err := server.Counts(context.Background()); !errors.Is(err, docker.ErrUnavailable) {
		t.Errorf("without Docker: %v", err)
	}
	f.away.Set(func(e *dockertest.Fake) { e.Err = nil })
	if counts, err := server.Counts(context.Background()); err != nil || counts != (Counts{}) {
		t.Errorf("counted %+v, %v", counts, err)
	}
}
