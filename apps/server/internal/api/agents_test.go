package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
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
	var created CreatedToken
	got := p.do("POST", "/account/tokens", NewAccessToken{Name: name, Scope: scope, Server: server}, owner)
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
