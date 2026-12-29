package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func TestUpdatingThePanel(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	var state PanelVersion
	got := p.do("GET", "/panel/version", nil, admin)
	got.decode(t, &state)
	if got.Code != http.StatusOK || state.Version != "1.2.0" || state.Latest != "" || state.CheckedAt != nil || state.Updates || state.Problem != nil {
		t.Errorf("before asking: %d %s", got.Code, got.Body)
	}
	got = p.do("POST", "/panel/version/check", nil, admin)
	got.decode(t, &state)
	if got.Code != http.StatusOK || state.Latest != "1.3.0" || !state.Newer || state.CheckedAt == nil {
		t.Errorf("after asking: %d %s", got.Code, got.Body)
	}

	// Outside of the container that the script installs, somebody does it by hand.
	if got := p.do("POST", "/panel/update", PanelUpdate{Version: "1.3.0"}, admin); got.Code != http.StatusConflict || got.code(t) != "panel.by_hand" {
		t.Errorf("by hand: %d %s", got.Code, got.Body)
	}
	p.engine.Set(func(f *fakeEngine) {
		f.Panel = &docker.PanelContainer{Name: "opendeploy", Repository: "ghcr.io/open-layer/opendeploy", Installed: true}
	})
	for _, version := range []string{"1.2.0", "1.3.0;id", "latest"} {
		if got := p.do("POST", "/panel/update", PanelUpdate{Version: version}, admin); got.Code != http.StatusUnprocessableEntity {
			t.Errorf("the version %q: %d %s", version, got.Code, got.Body)
		}
	}
	p.engine.Set(func(f *fakeEngine) { f.HostErr = docker.ErrNoInstaller })
	if got := p.do("POST", "/panel/update", PanelUpdate{Version: "1.3.0"}, admin); got.Code != http.StatusConflict || got.code(t) != "panel.no_installer" {
		t.Errorf("without the script: %d %s", got.Code, got.Body)
	}
	p.engine.Set(func(f *fakeEngine) { f.HostErr = nil })
	if got := p.do("POST", "/panel/update", PanelUpdate{Version: "1.3.0", Language: "es"}, admin); got.Code != http.StatusNoContent {
		t.Fatalf("the update: %d %s", got.Code, got.Body)
	}
	if upgrade, _ := p.engine.LastChange().Detail.(docker.Upgrade); upgrade.Language != "es" || upgrade.Version != "1.3.0" {
		t.Errorf("the engine received %+v", upgrade)
	}
	if got := p.do("POST", "/panel/update", PanelUpdate{Version: "1.3.0"}, admin); got.code(t) != "panel.updating" {
		t.Errorf("two at once: %d %s", got.Code, got.Body)
	}
	// Nothing begins on a server whose panel is about to stop.
	if got := p.do("POST", here+"/volumes", map[string]any{"name": "data"}, admin); got.Code != http.StatusConflict || got.code(t) != "server.moving" {
		t.Errorf("a change in the middle: %d %s", got.Code, got.Body)
	}
	p.engine.Set(func(f *fakeEngine) {
		f.Upgrades[0].Running, f.Upgrades[0].ExitCode, f.Upgrades[0].Said = false, 1, "Me detuve"
	})
	for range 500 {
		p.do("GET", "/panel/version", nil, admin).decode(t, &state)
		if state.Problem != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if state.Problem == nil || state.Problem.Detail != "Me detuve" || state.Problem.Version != "1.3.0" || state.Updating != "" {
		t.Errorf("after a failure: %+v", state)
	}
}

func TestATerminalOfTheServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	path := here + "/terminal?cols=100&rows=30"
	robot := &caller{token: p.agent(admin, "robot", "all", 0).token}
	for name, as := range map[string]*caller{"nobody": nil, "an operator": operator, "a token": robot} {
		if _, response, err := p.terminal(t, path, as, ""); err == nil || response == nil || response.StatusCode < 400 {
			t.Errorf("%s: %v %v", name, response, err)
		}
	}
	if len(p.engine.Terminals) != 0 {
		t.Fatal("a refused connection opened a terminal")
	}

	conn, _, err := p.terminal(t, path, admin, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, content := readMessage(t, conn); content != `{"type":"ready"}` {
		t.Fatalf("the first message is %q", content)
	}
	if cols, rows, _ := p.engine.Terminals[0].State(); cols != 100 || rows != 30 {
		t.Errorf("the size is %d by %d", cols, rows)
	}
	if err := conn.Write(t.Context(), websocket.MessageBinary, []byte("my secret exit\r")); err != nil {
		t.Fatal(err)
	}
	if _, content := readMessage(t, conn); content != "my secret exit\r" {
		t.Errorf("it answered %q", content)
	}
	if _, content := readMessage(t, conn); content != `{"type":"exit","exitCode":7}` {
		t.Errorf("the last message is %q", content)
	}
	for range 500 {
		if strings.Contains(p.logs.String(), "event=server.terminal_closed") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if logs := p.logs.String(); !strings.Contains(logs, "event=server.terminal_opened") || !strings.Contains(logs, "event=server.terminal_closed") || strings.Contains(logs, "my secret") {
		t.Errorf("unexpected log: %s", logs)
	}
	if entries := p.audit(admin, "?action=servers.terminal"); len(entries) == 0 || entries[0].Action != "servers.terminal" {
		t.Errorf("the audit log says %+v", entries)
	}

	p.engine.Set(func(f *fakeEngine) { f.HostErr = docker.ErrNoHost })
	conn, _, err = p.terminal(t, path, admin, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, content := readMessage(t, conn); !strings.Contains(content, `"code":"server.no_terminal"`) {
		t.Errorf("an engine without root: %s", content)
	}
}

func TestAServerWithAPassword(t *testing.T) {
	const secret = "correct horse battery"
	p := newPanel(t)
	admin := p.setup()
	machine, draft := p.machine(admin, "ready")
	machine.Accept()
	machine.Password(secret, true)
	if got := p.do("POST", "/servers", draft, admin); got.Code != http.StatusBadGateway || got.code(t) != "server.refused" {
		t.Errorf("with the key: %d %s", got.Code, got.Body)
	}
	draft.Password = "wrong"
	if got := p.do("POST", "/servers", draft, admin); got.Code != http.StatusBadGateway || got.code(t) != "server.refused_password" {
		t.Errorf("with another password: %d %s", got.Code, got.Body)
	}
	draft.Password = secret
	got := p.do("POST", "/servers", draft, admin)
	var server Server
	got.decode(t, &server)
	if got.Code != http.StatusCreated || server.State != "connected" || server.Connection.Access != "password" || strings.Contains(got.Body.String(), secret) {
		t.Fatalf("added: %d %s", got.Code, got.Body)
	}
	path := "/servers/" + itoa(server.ID)
	target := ServerTarget{Address: draft.Address, Port: draft.Port, Username: draft.Username, Access: "password", Server: server.ID}
	if got := p.do("POST", "/servers/check", target, admin); got.Code != http.StatusOK {
		t.Errorf("the test of one that is there: %d %s", got.Code, got.Body)
	}
	var now ServerFingerprint
	if got := p.do("GET", path+"/fingerprint", nil, admin); got.Code != http.StatusOK {
		t.Errorf("its fingerprint: %d %s", got.Code, got.Body)
	} else if got.decode(t, &now); now.Fingerprint != server.Connection.Fingerprint {
		t.Errorf("its fingerprint is %q", now.Fingerprint)
	}
	if got := p.do("PATCH", path, map[string]any{"access": "key"}, admin); got.Code != http.StatusBadGateway || got.code(t) != "server.refused" {
		t.Errorf("with the key again: %d %s", got.Code, got.Body)
	}
	for _, entry := range p.audit(admin, "") {
		for _, fact := range entry.Facts {
			if strings.Contains(fact.Value, secret) {
				t.Errorf("the audit log has the password: %+v", entry)
			}
		}
	}
	if strings.Contains(p.logs.String(), secret) {
		t.Error("the log has the password")
	}
}
