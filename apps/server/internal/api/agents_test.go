package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/mcp"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// agent is a program that uses the panel through the Model Context Protocol.
type agent struct {
	t      *testing.T
	server *mcp.Server
	token  string
}

// agent returns one with a token of a user.
func (p *panel) agent(owner *caller, name, scope string, server int64) *agent {
	p.t.Helper()
	return p.agentWith(owner, NewAccessToken{Name: name, Scope: scope, Server: server})
}

func (p *panel) agentWith(owner *caller, token NewAccessToken) *agent {
	p.t.Helper()
	var created CreatedToken
	got := p.do("POST", "/account/tokens", token, owner)
	got.decode(p.t, &created)
	if got.Code != http.StatusCreated {
		p.t.Fatalf("token: %d %s", got.Code, got.Body)
	}
	return &agent{t: p.t, server: mcp.New(mcp.Options{Registry: p.reg, Version: "test", Log: slog.New(slog.DiscardHandler)}), token: created.Text}
}

func (a *agent) send(method string, params any) (result json.RawMessage) {
	a.t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		a.t.Fatal(err)
	}
	r := httptest.NewRequest("POST", mcp.Path, strings.NewReader(string(body)))
	r.RemoteAddr = "192.0.2.9:4444"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.server.ServeHTTP(w, r)
	var out struct{ Result json.RawMessage }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
		a.t.Fatalf("%s: %d %s", method, w.Code, w.Body)
	}
	return out.Result
}

func (a *agent) tools() (names []string) {
	a.t.Helper()
	var list struct{ Tools []struct{ Name string } }
	if err := json.Unmarshal(a.send("tools/list", nil), &list); err != nil {
		a.t.Fatal(err)
	}
	for _, one := range list.Tools {
		names = append(names, one.Name)
	}
	return names
}

func (a *agent) call(tool string, arguments map[string]any) (text string, failed bool) {
	a.t.Helper()
	var result struct {
		Content []struct{ Text string }
		IsError bool
	}
	if err := json.Unmarshal(a.send("tools/call", map[string]any{"name": tool, "arguments": arguments}), &result); err != nil || len(result.Content) != 1 {
		a.t.Fatalf("%s: %v", tool, err)
	}
	return result.Content[0].Text, result.IsError
}

// done runs a tool that has to work.
func (a *agent) done(tool string, arguments map[string]any) string {
	a.t.Helper()
	text, failed := a.call(tool, arguments)
	if failed {
		a.t.Fatalf("%s: %s", tool, text)
	}
	return text
}

func TestAnAgentDeploys(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.Set(func(f *fakeEngine) {
		f.Pulled = []string{"nginx:1", "postgres:17"}
		f.LogLines = []docker.LogLine{{Stream: "stdout", Text: "ready"}}
	})
	a := p.agent(admin, "builder", "operator", 0)

	text := a.done("check_stack", map[string]any{"name": "shop", "file": shopFile})
	if !strings.Contains(text, `"unset":["PASSWORD"]`) {
		t.Errorf("check: %s", text)
	}
	if text, failed := a.call("create_stack", map[string]any{"name": "shop", "file": "services: {web: {image: nginx:1, privileged: true}}"}); !failed || !strings.Contains(text, "host_access") && !strings.Contains(text, "auth.forbidden") {
		t.Errorf("access to the server: %v %s", failed, text)
	}
	if text, failed := a.call("create_stack", map[string]any{"name": "shop", "file": shopFile, "acceptAccess": true}); !failed || !strings.Contains(text, "acceptAccess: the tool does not have this argument") {
		t.Errorf("what is for a person: %v %s", failed, text)
	}
	a.done("create_stack", map[string]any{"name": "shop", "file": shopFile, "variables": "PASSWORD=" + stackSecret})
	if text := a.done("wait_for_deployment", map[string]any{"name": "shop"}); !strings.Contains(text, `"state":"deployed"`) {
		t.Errorf("wait: %s", text)
	}
	if text := a.done("container_logs", map[string]any{"id": "shop-web-1"}); !strings.HasSuffix(text, " stdout ready\n") {
		t.Errorf("logs: %q", text)
	}
	a.done("control_stack", map[string]any{"name": "shop", "action": "restart", "server": 1})
	if text := a.done("delete_stack", map[string]any{"name": "shop"}); text != "Done." {
		t.Errorf("delete: %s", text)
	}

	// Who looks at the log knows that it was the agent, and not the person.
	var page AuditPage
	p.do("GET", "/audit", nil, admin).decode(t, &page)
	seen := []string{}
	for _, entry := range page.Entries {
		if entry.Token == "builder" && entry.Remote == "192.0.2.9" {
			seen = append(seen, entry.Action)
		}
	}
	for _, want := range []string{"stacks.create", "stacks.restart", "stacks.delete"} {
		if !slices.Contains(seen, want) {
			t.Errorf("the log does not have %s of the agent: %v", want, seen)
		}
	}
	if text := p.logs.String() + p.do("GET", "/audit", nil, admin).Body.String(); strings.Contains(text, stackSecret) || strings.Contains(text, a.token) {
		t.Error("a log has a secret")
	}
}

func TestWhatAnAgentCanUse(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)

	all := p.agent(admin, "all", "all", 0).tools()
	if len(all) < 40 || !slices.Contains(all, "create_stack") || !slices.Contains(all, "open_sandbox") {
		t.Errorf("an administrator: %v", all)
	}
	for _, name := range p.agent(viewer, "eyes", "all", 0).tools() {
		if strings.HasPrefix(name, "create_") || strings.HasPrefix(name, "delete_") || strings.HasPrefix(name, "control_") || strings.Contains(name, "sandbox") || name == "read_stack" {
			t.Errorf("who only sees can use %s", name)
		}
	}
	a := p.agent(admin, "tries", "sandboxes", 1)
	for _, name := range a.tools() {
		if !strings.Contains(name, "sandbox") && name != "list_servers" && name != "list_alerts" {
			t.Errorf("an agent that is only for sandboxes can use %s", name)
		}
	}
	if text, failed := a.call("list_containers", nil); !failed || !strings.HasPrefix(text, "auth.forbidden") {
		t.Errorf("list_containers: %s", text)
	}
	p.engine.InfoValue = docker.Info{CPUs: 4, MemoryBytes: 4 << 30}
	a.done("open_sandbox", map[string]any{"template": "python", "name": "one"})
	a.done("run_in_sandbox", map[string]any{"name": "one", "command": "ls"})
	a.done("close_sandbox", map[string]any{"name": "one"})
}

// refused runs a tool that has to fail, and says why it did not fail as it has to.
func (a *agent) refused(tool string, arguments map[string]any, why string) {
	a.t.Helper()
	if text, failed := a.call(tool, arguments); !failed || !strings.Contains(text, why) {
		a.t.Errorf("%s %v: failed %v, %s, want %s", tool, arguments, failed, text, why)
	}
}

func TestAnAgentManagesContainers(t *testing.T) {
	p := newPanel(t)
	// Not even the token of an administrator gives access to the server here.
	a := p.agent(p.setup(), "all", "all", 0)

	wanted := map[string]any{
		"name": "shared-mariadb", "image": "mariadb:12", "restartPolicy": "always",
		"env":    []any{map[string]any{"name": "MARIADB_ROOT_PASSWORD", "value": stackSecret}},
		"ports":  []any{map[string]any{"hostPort": 3306, "containerPort": 3306}},
		"mounts": []any{map[string]any{"type": "volume", "source": "shared-mariadb-data", "target": "/var/lib/mysql"}},
	}
	a.refused("create_container", wanted, "image.missing")
	p.engine.Set(func(f *fakeEngine) {
		f.PullProgress = []docker.PullProgress{{Layer: "a", Step: "downloading", Current: 1, Total: 2}, {Layer: "a", Step: "done"}}
	})
	if text := a.done("pull_image", map[string]any{"image": "mariadb:12"}); text != "Done." {
		t.Errorf("pull: %s", text)
	}
	a.done("create_container", wanted)

	// What the description has is what the change needs.
	var found struct{ Config map[string]any }
	if err := json.Unmarshal([]byte(a.done("get_container", map[string]any{"id": "shared-mariadb"})), &found); err != nil {
		t.Fatal(err)
	}
	change := found.Config
	change["id"] = "shared-mariadb"
	delete(change, "ports")
	a.done("update_container", change)
	spec, _ := p.engine.LastChange().Detail.(docker.ContainerSpec)
	if len(spec.Ports) != 0 || !slices.Equal(spec.Env, []docker.EnvVar{{Name: "MARIADB_ROOT_PASSWORD", Value: stackSecret}}) ||
		len(spec.Mounts) != 1 || spec.Mounts[0].Source != "shared-mariadb-data" || spec.RestartPolicy != "always" {
		t.Errorf("closing a port changed something else: %+v", spec)
	}

	a.refused("create_container", map[string]any{"name": "strong", "image": "mariadb:12", "privileged": true}, "privileged: the tool does not have this argument")
	for name, more := range map[string]map[string]any{
		"a path of the server":    {"mounts": []any{map[string]any{"type": "bind", "source": "/", "target": "/host"}}},
		"the network of the host": {"networks": []any{"host"}},
	} {
		for tool, id := range map[string]string{"create_container": "", "update_container": "shared-mariadb"} {
			arguments := map[string]any{"name": "strong", "image": "mariadb:12"}
			if id != "" {
				arguments["id"] = id
			}
			for field, value := range more {
				arguments[field] = value
			}
			if text, failed := a.call(tool, arguments); !failed || !strings.Contains(text, "container.host_access") {
				t.Errorf("%s with %s: %v %s", tool, name, failed, text)
			}
		}
	}
	a.refused("update_container", map[string]any{"id": "shared-mariadb", "name": "shared-mariadb", "image": "mariadb:12", "privileged": true}, "container.host_access")
	p.engine.Add(docker.Container{Name: "agent", HostAccess: []string{docker.HostPaths}})
	a.refused("update_container", map[string]any{"id": "agent", "name": "agent", "image": "mariadb:12"}, "container.host_access")
	if text := p.logs.String(); strings.Contains(text, stackSecret) {
		t.Error("the log has a secret")
	}
}

func TestAnAgentManagesDomains(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.Add(docker.Container{Name: "shared-phpmyadmin", Networks: []docker.ContainerNetwork{{Name: "shared"}}})
	p.engine.Add(docker.Container{Name: "strong", HostAccess: []string{docker.HostPrivileged}, Networks: []docker.ContainerNetwork{{Name: "strong"}}})
	a := p.agent(admin, "works", "operator", 0)

	wanted := map[string]any{"host": "pma1.example.com", "kind": "container", "container": "shared-phpmyadmin", "port": 80, "tls": "none"}
	a.refused("add_domain", wanted, "proxy.off")
	if got := p.do("PUT", here+"/proxy", ProxySettings{}, admin); got.Code != http.StatusOK {
		t.Fatalf("the proxy: %d %s", got.Code, got.Body)
	}
	var d Domain
	if err := json.Unmarshal([]byte(a.done("add_domain", wanted)), &d); err != nil || d.Host != "pma1.example.com" || d.TLS != "none" {
		t.Fatalf("a domain: %v %+v", err, d)
	}
	wanted["id"], wanted["tls"] = d.ID, "automatic"
	a.done("update_domain", wanted)
	if text := a.done("list_domains", nil); !strings.Contains(text, `"host":"pma1.example.com"`) || !strings.Contains(text, `"tls":"automatic"`) {
		t.Errorf("the list: %s", text)
	}

	// What only a person does, also with the token of an administrator.
	all := p.agent(admin, "all", "all", 0)
	all.refused("add_domain", map[string]any{"host": "panel.example.com", "kind": "panel", "tls": "none"}, "kind: it must be one of: service, container")
	all.refused("add_domain", map[string]any{"host": "a.example.com", "kind": "container", "container": "shared-phpmyadmin", "port": 80, "tls": "internal"}, "tls: it must be one of: automatic, none")
	all.refused("add_domain", map[string]any{"host": "a.example.com", "kind": "container", "tls": "none", "redirect": "example.com"}, "redirect: the tool does not have this argument")
	all.refused("add_domain", map[string]any{"host": "strong.example.com", "kind": "container", "container": "strong", "port": 80, "tls": "none"}, "container.host_access")

	a.done("delete_domain", map[string]any{"id": d.ID})
	if text := a.done("list_domains", nil); text != "[]" {
		t.Errorf("after deleting it: %s", text)
	}
}

func TestAnAgentManagesVolumesNetworksAndImages(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.Add(docker.Container{Name: "web"})
	p.engine.Set(func(f *fakeEngine) {
		f.StoredVolumes = []docker.Volume{{Name: "used", Driver: "local", UsedBy: []string{"web"}}, {Name: "root", Driver: "local", OnHost: true}}
	})
	p.engine.CopierStream = func(_ context.Context, _ *dockertest.Copier, command []string, _ io.Reader, output io.Writer) (int, string, error) {
		text := "d\x009\x001798416000.5\x00755\x000\x000\x00\x00\x00"
		switch {
		case command[0] == "head":
			text = "port=80"
		case command[1] != "/volume":
			text = "f" + text[1:]
		case command[3] == "1":
			text += "f\x007\x001798416000.5\x00640\x001\x002\x00app.conf\x00\x00"
		}
		_, err := io.WriteString(output, text)
		return 0, "", err
	}
	a := p.agent(admin, "all", "all", 0)

	a.done("create_volume", map[string]any{"name": "site"})
	a.refused("create_volume", map[string]any{"name": "disk", "options": map[string]any{"device": "/"}}, "options: the tool does not have this argument")
	if text := a.done("list_volumes", nil); !strings.Contains(text, `"name":"site"`) {
		t.Errorf("the volumes: %s", text)
	}
	if text := a.done("list_volume_files", map[string]any{"name": "site"}); !strings.Contains(text, `"name":"app.conf"`) {
		t.Errorf("the files: %s", text)
	}
	if text := a.done("read_volume_file", map[string]any{"name": "site", "path": "/app.conf"}); !strings.Contains(text, `"text":"port=80"`) {
		t.Errorf("the file: %s", text)
	}
	a.refused("list_volume_files", map[string]any{"name": "root"}, "container.host_access")
	a.refused("delete_volume", map[string]any{"name": "used"}, "engine.conflict")
	a.done("delete_volume", map[string]any{"name": "site"})

	a.done("create_network", map[string]any{"name": "private", "internal": true})
	a.refused("create_network", map[string]any{"name": "lan", "driver": "macvlan", "parent": "eth0"}, "the tool does not have this argument")
	a.done("connect_network", map[string]any{"id": "private", "container": "web"})
	if text := a.done("list_networks", nil); !strings.Contains(text, `"usedBy":["web"]`) {
		t.Errorf("the networks: %s", text)
	}
	a.refused("delete_network", map[string]any{"id": "private"}, "engine.conflict")
	a.done("disconnect_network", map[string]any{"id": "private", "container": "web"})
	a.done("get_network", map[string]any{"id": "private"})
	a.done("delete_network", map[string]any{"id": "private"})

	p.engine.Set(func(f *fakeEngine) {
		f.StoredImages = []docker.Image{{ImageSummary: docker.ImageSummary{ID: "sha256:1", Tags: []string{"old:1"}}}}
	})
	a.refused("delete_image", map[string]any{"id": "old:1", "force": true}, "force: the tool does not have this argument")
	a.done("delete_image", map[string]any{"id": "old:1"})

	// Who reads the audit log sees which file the agent read.
	if text := p.do("GET", "/audit", nil, admin).Body.String(); !strings.Contains(text, "volumes.file") || !strings.Contains(text, "volumes.delete") || strings.Contains(text, "port=80") {
		t.Errorf("the audit log: %s", text)
	}
}

func TestWhichAgentRestartsAServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	for name, a := range map[string]*agent{"plain": p.agent(admin, "plain", "operator", 0), "of an operator": p.agent(operator, "mine", "all", 0), "of one server": p.agent(admin, "one", "all", 1)} {
		if slices.Contains(a.tools(), "restart_server") {
			t.Errorf("the token %s sees it", name)
		}
		a.refused("restart_server", map[string]any{"server": 1}, "auth.forbidden")
	}
	if got := p.do("POST", "/account/tokens", NewAccessToken{Name: "no", Scope: "operator", Restart: true}, operator); got.Code != http.StatusUnprocessableEntity {
		t.Errorf("an operator gave it: %d %s", got.Code, got.Body)
	}
	if change := p.engine.LastChange(); change.Method == "RestartServer" {
		t.Fatal("somebody restarted the server")
	}

	a := p.agentWith(admin, NewAccessToken{Name: "again", Scope: "operator", Restart: true})
	if tools := a.tools(); !slices.Contains(tools, "restart_server") || !slices.Contains(tools, "update_container") {
		t.Errorf("the tools: %v", tools)
	}
	a.refused("restart_server", map[string]any{"force": true}, "force: the tool does not have this argument")
	a.done("restart_server", nil)
	if change := p.engine.LastChange(); change.Method != "RestartServer" {
		t.Errorf("%+v", change)
	}
	var tokens []Token
	p.do("GET", "/account/tokens", nil, admin).decode(t, &tokens)
	for _, token := range tokens {
		if token.Restart != (token.Name == "again") {
			t.Errorf("the token %s: restart is %v", token.Name, token.Restart)
		}
	}
}
