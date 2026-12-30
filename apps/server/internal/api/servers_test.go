package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest"
)

// machine is a server of SSH that accepts the key of the panel.
func (p *panel) machine(admin *caller, state string) (*remotetest.Server, NewServer) {
	p.t.Helper()
	var key ServersKey
	if got := p.do("GET", "/servers/key", nil, admin); got.Code != http.StatusOK {
		p.t.Fatalf("the key: %d %s", got.Code, got.Body)
	} else {
		got.decode(p.t, &key)
	}
	server := remotetest.New(p.t, key.PublicKey)
	server.Run(remotetest.Linux(state))
	if state == "ready" {
		server.Docker(func() (net.Conn, error) {
			near, far := net.Pipe()
			go func() { _, _ = io.Copy(io.Discard, far) }()
			return near, nil
		})
	}
	return server, NewServer{Name: "Shop", Address: "127.0.0.1", Port: server.Port(), Username: "root", Tags: []string{"web"}}
}

// another adds a second server to the panel, and returns the start of its paths.
func (p *panel) another(admin *caller) (Server, string) {
	p.t.Helper()
	_, machine := p.machine(admin, "ready")
	added := p.do("POST", "/servers", machine, admin)
	if added.Code != http.StatusCreated {
		p.t.Fatalf("add a server: %d %s", added.Code, added.Body)
	}
	var server Server
	added.decode(p.t, &server)
	return server, "/servers/" + itoa(server.ID)
}

func TestServers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()

	var list []Server
	p.do("GET", "/servers", nil, admin).decode(t, &list)
	if len(list) != 1 || !list[0].Local || list[0].ID != 1 || list[0].State != "connected" || list[0].Connection != nil || list[0].Name != "" {
		t.Fatalf("a new panel has %+v", list)
	}

	machine, draft := p.machine(admin, "ready")
	target := ServerTarget{Address: draft.Address, Port: draft.Port, Username: draft.Username}
	var check ServerCheck
	tried := p.do("POST", "/servers/check", target, admin)
	tried.decode(t, &check)
	if tried.Code != http.StatusOK || check.Docker != "ready" || check.EngineVersion != "29.1.0" || check.System != "Ubuntu 26.10" || !strings.HasPrefix(check.Fingerprint, "SHA256:") {
		t.Fatalf("the test: %d %s", tried.Code, tried.Body)
	}
	target.Fingerprint = "SHA256:another"
	if other := p.do("POST", "/servers/check", target, admin); other.Code != http.StatusBadGateway || other.code(t) != "server.changed" {
		t.Errorf("another fingerprint: %d %s", other.Code, other.Body)
	}

	draft.Fingerprint = check.Fingerprint
	var server Server
	added := p.do("POST", "/servers", draft, admin)
	added.decode(t, &server)
	want := ServerConnection{Port: machine.Port(), Username: "root", Access: "key", Fingerprint: check.Fingerprint, Installable: []string{}}
	if added.Code != http.StatusCreated || server.State != "connected" || server.Docker != "ready" || server.Connection == nil || !reflect.DeepEqual(*server.Connection, want) || server.Local {
		t.Fatalf("add: %d %s", added.Code, added.Body)
	}
	path := "/servers/" + itoa(server.ID)
	if len(server.Permissions) != len(rbac.Permissions) {
		t.Errorf("an administrator can %v there", server.Permissions)
	}
	if again := p.do("POST", "/servers", draft, admin); again.Code != http.StatusConflict {
		t.Errorf("the same server twice: %d %s", again.Code, again.Body)
	}

	name := "Store"
	if renamed := p.do("PATCH", path, ServerUpdate{Name: &name, Tags: []string{}}, admin); renamed.Code != http.StatusOK || !strings.Contains(renamed.Body.String(), `"name":"Store"`) {
		t.Errorf("a new name: %d %s", renamed.Code, renamed.Body)
	}
	if own := p.do("PATCH", here, ServerUpdate{Name: &name}, admin); own.Code != http.StatusConflict || own.code(t) != "server.name_taken" {
		t.Errorf("the name of another server: %d %s", own.Code, own.Body)
	}
	if own := p.do("DELETE", here, nil, admin); own.Code != http.StatusConflict || own.code(t) != "server.is_panel" {
		t.Errorf("deleting the server of the panel: %d %s", own.Code, own.Body)
	}

	// Its Docker is not the one of the panel.
	p.engine.Add(docker.Container{Name: "here", State: docker.StateRunning})
	p.away.Add(docker.Container{Name: "there", State: docker.StateRunning})
	p.away.Add(docker.Container{Name: "broken", State: docker.StateRestarting})
	if got := p.do("GET", path+"/containers", nil, admin); !strings.Contains(got.Body.String(), "there") || strings.Contains(got.Body.String(), `"here"`) {
		t.Errorf("the containers of the server: %s", got.Body)
	}
	var overview []ServerOverview
	p.do("GET", "/servers/overview", nil, admin).decode(t, &overview)
	if len(overview) != 2 || overview[0].Counts == nil || *overview[0].Counts != (ServerCounts{Containers: 1, Running: 1}) ||
		overview[1].Counts == nil || *overview[1].Counts != (ServerCounts{Containers: 2, Running: 1, Problems: 1}) {
		t.Errorf("all the servers: %+v", overview)
	}

	// Without the server, its operations say why, and the rest works.
	machine.Close()
	for range 500 {
		if p.do("GET", path, nil, admin).decode(t, &server); server.Problem == "unreachable" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if server.State != "disconnected" || server.Problem != "unreachable" || server.System != "Ubuntu 26.10" {
		t.Errorf("a server that is off is %+v", server)
	}
	if got := p.do("GET", "/servers/overview", nil, admin); got.Code != http.StatusOK {
		t.Errorf("all the servers, with one that is off: %d %s", got.Code, got.Body)
	}

	if gone := p.do("DELETE", path, nil, admin); gone.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", gone.Code, gone.Body)
	}
	for _, path := range []string{path, path + "/containers", path + "/system/overview"} {
		if got := p.do("GET", path, nil, admin); got.Code != http.StatusNotFound || got.code(t) != "server.not_found" {
			t.Errorf("%s of a server that is gone: %d %s", path, got.Code, got.Body)
		}
	}
	for _, event := range []string{"server.check", "server.create", "server.update", "server.delete"} {
		if !strings.Contains(p.logs.String(), "event="+event) {
			t.Errorf("the log does not have %s", event)
		}
	}
	if strings.Contains(p.logs.String(), "PRIVATE") {
		t.Error("the log has the private key")
	}
}

// What the panel says when it cannot use a server that it has.
func TestAServerThatDoesNotAnswer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	machine, draft := p.machine(admin, "missing")
	var server Server
	added := p.do("POST", "/servers", draft, admin)
	added.decode(t, &server)
	if added.Code != http.StatusCreated || server.Docker != "missing" || server.State != "connected" {
		t.Fatalf("a server without Docker: %d %s", added.Code, added.Body)
	}
	path := "/servers/" + itoa(server.ID)
	machine.Accept()
	machine.Cut()
	for range 500 {
		if p.do("GET", path, nil, admin).decode(t, &server); server.Problem == "refused" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if again := p.do("POST", path+"/connect", nil, admin); again.Code != http.StatusOK || !strings.Contains(again.Body.String(), `"problem":"refused"`) {
		t.Errorf("trying again: %d %s", again.Code, again.Body)
	}

	var before, after ServersKey
	p.do("GET", "/servers/key", nil, admin).decode(t, &before)
	p.do("POST", "/servers/key", nil, admin).decode(t, &after)
	if after.PublicKey == "" || after.PublicKey == before.PublicKey {
		t.Errorf("the new key is %+v", after)
	}
	machine.Accept(after.PublicKey)
	if again := p.do("POST", path+"/connect", nil, admin); again.Code != http.StatusOK || !strings.Contains(again.Body.String(), `"state":"connected"`) {
		t.Errorf("with the new line: %d %s", again.Code, again.Body)
	}
}

// TestAServerIsNotTheOthers calls every operation of a server with the users of
// another one. For them, it does not exist.
func TestAServerIsNotTheOthers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	server, path := p.another(admin)
	p.away.Add(docker.Container{Name: "there", State: docker.StateRunning})
	p.engine.Add(docker.Container{Name: "here", State: docker.StateRunning})
	p.away.Set(func(e *dockertest.Fake) { e.Changes = nil })

	outside := map[rbac.Role]*caller{}
	_, outside[rbac.Operator] = p.member(admin, "operator", rbac.Operator)
	_, outside[rbac.Viewer] = p.member(admin, "viewer", rbac.Viewer)
	checked := 0
	for _, op := range p.reg.Operations() {
		if !strings.HasPrefix(op.Path, onServer) {
			if op.HasParam("server") {
				t.Errorf("%s has a server in another part of its path: %s", op.ID, op.Path)
			}
			continue
		}
		checked++
		there := *op
		there.Path = strings.NewReplacer(onServer, path, "{id}", "there", "{name}", "there").Replace(op.Path)
		for role, as := range outside {
			if got := p.send(&there, as); got.Code != http.StatusNotFound || got.code(t) != "server.not_found" {
				t.Errorf("%s answered %d to a %s of another server: %s", op.ID, got.Code, role, got.Body)
			}
			missing := there
			missing.Path = strings.Replace(there.Path, path, "/servers/999999", 1)
			if got := p.send(&missing, as); got.Code != http.StatusNotFound || got.code(t) != "server.not_found" {
				t.Errorf("%s tells a %s that a server exists: %d %s", op.ID, role, got.Code, got.Body)
			}
		}
	}
	if checked < 45 {
		t.Errorf("only %d operations are about a server", checked)
	}
	if changes := p.away.Changes; len(changes) > 0 {
		t.Errorf("they changed the server: %+v", changes)
	}

	// Each one only sees its own.
	_, inside := p.member(admin, "inside", rbac.Operator, server.ID)
	for name, tc := range map[string]struct {
		as   *caller
		want []int64
	}{"of the panel": {outside[rbac.Viewer], []int64{1}}, "of the other one": {inside, []int64{server.ID}}, "administrator": {admin, []int64{1, server.ID}}} {
		var list []Server
		p.do("GET", "/servers", nil, tc.as).decode(t, &list)
		var overview []ServerOverview
		p.do("GET", "/servers/overview", nil, tc.as).decode(t, &overview)
		var got, gotOverview []int64
		for _, s := range list {
			got = append(got, s.ID)
			if (s.Connection != nil) != (name == "administrator" && !s.Local) {
				t.Errorf("a user %s sees how the panel enters server %d: %+v", name, s.ID, s.Connection)
			}
		}
		for _, s := range overview {
			gotOverview = append(gotOverview, s.Server.ID)
		}
		if !slices.Equal(got, tc.want) || !slices.Equal(gotOverview, tc.want) {
			t.Errorf("a user %s sees %v and %v, want %v", name, got, gotOverview, tc.want)
		}
	}

	// The same person can be one thing here and another one there.
	created := p.do("POST", "/users", NewUser{Email: "both@example.com", Password: testPassword, Roles: []ServerRole{{Server: 1, Role: "viewer"}, {Server: server.ID, Role: "operator"}}}, admin)
	if created.Code != http.StatusCreated {
		t.Fatalf("a user of two servers: %d %s", created.Code, created.Body)
	}
	both := p.do("POST", "/auth/login", LoginRequest{Email: "both@example.com", Password: testPassword}, nil).caller(t)
	if refused := p.do("POST", here+"/containers/here/stop", nil, both); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer here stopped a container: %d", refused.Code)
	}
	if done := p.do("POST", path+"/containers/there/stop", nil, both); done.Code != http.StatusNoContent {
		t.Errorf("an operator there did not stop a container: %d %s", done.Code, done.Body)
	}
	if refused := p.do("GET", "/users", nil, both); refused.Code != http.StatusForbidden {
		t.Errorf("who is not an administrator reads the users: %d", refused.Code)
	}
	if !strings.Contains(p.logs.String(), "server="+itoa(server.ID)) {
		t.Error("the log does not say on which server something happened")
	}
}

// A live view of a server ends when the server is deleted, or when the user
// loses its role there.
// An administrator can close the way to a server at any time, also when
// somebody keeps something changing on it.
func TestInsistingOnAServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	server, path := p.another(admin)
	gate := make(chan struct{})
	defer close(gate)
	p.away.Set(func(e *dockertest.Fake) { e.Pulled, e.StackGate = []string{"nginx:1"}, gate })
	stack := map[string]any{"name": "shop", "file": "services: {web: {image: 'nginx:1'}}"}
	if got := p.do("POST", path+"/stacks", stack, admin); got.Code != http.StatusAccepted {
		t.Fatalf("deploy: %d %s", got.Code, got.Body)
	}

	user := "ana"
	for what, got := range map[string]answer{
		"another key":  p.do("POST", "/servers/key", nil, admin),
		"another user": p.do("PATCH", path, ServerUpdate{Username: &user}, admin),
		"deleting it":  p.do("DELETE", path, nil, admin),
	} {
		if got.Code != http.StatusConflict || got.code(t) != "server.busy" {
			t.Errorf("%s: %d %s", what, got.Code, got.Body)
		}
	}
	// The words of the panel about the server itself do not count as a change.
	name := "Store"
	if got := p.do("PATCH", path, ServerUpdate{Name: &name}, admin); got.Code != http.StatusOK {
		t.Errorf("a new name: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", path+"?force=true", nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("insisting: %d %s", got.Code, got.Body)
	}
	if got := p.do("GET", path, nil, admin); got.Code != http.StatusNotFound {
		t.Errorf("server %d is still there: %d", server.ID, got.Code)
	}
}

func TestStreamsOfAServer(t *testing.T) {
	p := newPanel(t, func(deps *Dependencies) { deps.sessionCheck = 20 * time.Millisecond })
	admin := p.setup()
	server, path := p.another(admin)
	user, member := p.member(admin, "member", rbac.Viewer, server.ID)

	events, closeStream := p.stream(t, path+"/system/metrics", member)
	defer closeStream()
	next(t, events)
	if changed := p.do("PATCH", "/users/"+itoa(user.ID), UserUpdate{Roles: []ServerRole{{Server: 1, Role: "viewer"}}}, admin); changed.Code != http.StatusOK {
		t.Fatalf("another role: %d %s", changed.Code, changed.Body)
	}
	waitProblem(t, events, "auth.required")

	events, closeAgain := p.stream(t, path+"/system/metrics", admin)
	defer closeAgain()
	next(t, events)
	if gone := p.do("DELETE", path, nil, admin); gone.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", gone.Code, gone.Body)
	}
	waitProblem(t, events, "server.not_found")
}

func waitProblem(t *testing.T, events <-chan string, code string) {
	t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case event, open := <-events:
			if !open {
				t.Fatalf("the stream ended without %s", code)
			}
			if strings.Contains(event, code) {
				return
			}
		case <-limit:
			t.Fatalf("the stream did not end with %s", code)
		}
	}
}

func TestTheRegistryOfAServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	server, path := p.another(admin)

	if refused := p.do("POST", "/registries", NewRegistry{Name: "Local", Address: "localhost:5000"}, admin); refused.Code != http.StatusUnprocessableEntity || !strings.Contains(refused.Body.String(), `"field":"server"`) {
		t.Errorf("localhost for every server: %d %s", refused.Code, refused.Body)
	}
	created := p.do("POST", "/registries", NewRegistry{Name: "Shop", Address: "ghcr.io", Server: server.ID, Username: "ana", Password: registrySecret}, admin)
	var registry Registry
	created.decode(t, &registry)
	if created.Code != http.StatusCreated || registry.Server != server.ID {
		t.Fatalf("a registry of a server: %d %s", created.Code, created.Body)
	}
	if missing := p.do("POST", "/registries/check", RegistryCheck{Address: "ghcr.io", Server: 999999}, admin); missing.Code != http.StatusUnprocessableEntity {
		t.Errorf("trying it from a server that does not exist: %d %s", missing.Code, missing.Body)
	}
	if ok := p.do("POST", "/registries/check", RegistryCheck{ID: registry.ID, Address: "ghcr.io", Server: server.ID, Username: "ana"}, admin); ok.Code != http.StatusNoContent {
		t.Errorf("trying it: %d %s", ok.Code, ok.Body)
	}
	if sent := p.away.LastChange(); sent.Detail != (docker.Credentials{Address: "ghcr.io", Username: "ana", Password: registrySecret}) {
		t.Errorf("its server received %+v", sent)
	}
	if sent := p.engine.LastChange(); sent.Method != "" {
		t.Errorf("the server of the panel received %+v", sent)
	}

	// A download uses it on its server, and not on the other one.
	pull := func(path string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if got := p.doContext(ctx, "POST", path+"/images/pull", map[string]any{"image": "ghcr.io/acme/app:1"}, admin); got.Code != http.StatusOK {
			t.Fatalf("the download: %d %s", got.Code, got.Body)
		}
	}
	pull(path)
	pull(here)
	if there := p.away.LastChange(); !strings.Contains(strings.ToLower(there.Method), "pull") || !hasCredentials(there) {
		t.Errorf("its server downloaded with %+v", there)
	}
	if local := p.engine.LastChange(); hasCredentials(local) {
		t.Errorf("the other server received the credentials: %+v", local)
	}
}

func hasCredentials(call dockertest.Call) bool {
	switch detail := call.Detail.(type) {
	case docker.Credentials:
		return detail.Password != ""
	case *docker.Credentials:
		return detail != nil && detail.Password != ""
	}
	return false
}

// The operations about a server are the ones that say it in their paths.
func TestTheServerIsInTheContract(t *testing.T) {
	contract := string(New(Dependencies{}).OpenAPI())
	if !strings.Contains(contract, `"/api/v1/servers/{server}/containers"`) && !strings.Contains(contract, `"/servers/{server}/containers"`) {
		t.Error("the contract does not have the paths of a server")
	}
	for _, op := range New(Dependencies{}).Operations() {
		if op.HasParam("server") && op.Permission == spec.Authenticated {
			t.Errorf("%s is about a server, and needs no permission on it", op.ID)
		}
	}
}

func TestInstallAnEngine(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	body := map[string]string{"engine": "podman"}
	if got := p.do("POST", here+"/engine", body, operator); got.Code != http.StatusForbidden {
		t.Errorf("an operator: %d %s", got.Code, got.Body)
	}
	// The server of the panel has its engine.
	if got := p.do("POST", here+"/engine", body, admin); got.Code != http.StatusConflict || got.code(t) != "server.is_panel" {
		t.Errorf("the server of the panel: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/engine", map[string]string{"engine": "containerd"}, admin); got.Code != http.StatusUnprocessableEntity {
		t.Errorf("another engine: %d %s", got.Code, got.Body)
	}
	if logs := p.logs.String(); !strings.Contains(logs, "event=server.install_engine") {
		t.Errorf("the log does not say it: %s", logs)
	}
}

func TestRestartAServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	if got := p.do("POST", here+"/restart", nil, operator); got.Code != http.StatusForbidden {
		t.Errorf("an operator: %d %s", got.Code, got.Body)
	}
	if change := p.engine.LastChange(); change.Method == "RestartServer" {
		t.Error("an operator restarted the server")
	}
	if got := p.do("POST", here+"/restart", nil, admin); got.Code != http.StatusNoContent {
		t.Fatalf("an administrator: %d %s", got.Code, got.Body)
	}
	if change := p.engine.LastChange(); change.Method != "RestartServer" {
		t.Errorf("%+v", change)
	}
	if logs := p.logs.String(); !strings.Contains(logs, "event=server.restart") || !strings.Contains(logs, "user=root") {
		t.Errorf("the log does not say it: %s", logs)
	}
	for code, err := range map[string]error{"server.no_restart": docker.ErrNoRestart, "server.restart_blocked": docker.ErrRestartBlocked} {
		p.engine.RestartErr = err
		if got := p.do("POST", here+"/restart", nil, admin); got.Code != http.StatusConflict || got.code(t) != code {
			t.Errorf("%s: %d %s", code, got.Code, got.Body)
		}
	}
}
