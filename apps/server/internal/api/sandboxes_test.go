package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func TestSandboxes(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.InfoValue = docker.Info{CPUs: 4, MemoryBytes: 4 << 30, Runtimes: []string{"runc", "runsc", "io.containerd.kata.v2", "crun"}}
	const all = here + "/sandboxes"

	var offers SandboxOptions
	p.do("GET", here+"/sandbox-options", nil, operator).decode(t, &offers)
	if offers.CPUs != 4 || len(offers.Templates) == 0 || !slices.Equal(offers.Runtimes, []string{"io.containerd.kata.v2", "runsc"}) {
		t.Errorf("%+v", offers)
	}
	for _, path := range []string{here + "/sandbox-options", all} {
		if got := p.do("GET", path, nil, viewer); got.Code != http.StatusForbidden {
			t.Errorf("a viewer reads %s: %d", path, got.Code)
		}
	}

	// The server downloads the image of the template, and nothing else is needed.
	got := p.do("POST", all, map[string]any{"template": "python"}, operator)
	var one Sandbox
	got.decode(t, &one)
	if got.Code != http.StatusCreated || one.Name == "" || one.Image != "python:3.14-slim" || !one.Mine || one.CPUs != 1 || one.Memory != 512<<20 || one.Internet || time.Until(one.EndsAt) < 29*time.Minute {
		t.Fatalf("open: %d %+v", got.Code, one)
	}
	if !slices.Contains(p.engine.Pulled, "python:3.14-slim") {
		t.Errorf("the image was not downloaded: %q", p.engine.Pulled)
	}
	got = p.do("POST", all, map[string]any{
		"name": "app", "image": "node:24", "internet": true, "port": 3000, "public": true, "cpus": 2, "memory": 1 << 30, "minutes": 5, "runtime": "runsc",
		"env": []map[string]string{{"name": "KEY", "value": "very-secret"}},
	}, operator)
	if got.Code != http.StatusCreated || strings.Contains(got.Body.String(), "very-secret") {
		t.Fatalf("open: %d %s", got.Code, got.Body)
	}
	spec, _ := p.engine.LastChange().Detail.(docker.SandboxSpec)
	if spec.Name != "app" || !spec.Internet || !spec.Public || spec.Port != 3000 || spec.CPUs != 2 || spec.Life != 5*time.Minute || spec.Runtime != "runsc" || len(spec.Env) != 1 {
		t.Errorf("%+v", spec)
	}

	for want, body := range map[string]map[string]any{
		"template not_allowed":        {"template": "nothing"},
		"runtime not_allowed":         {"template": "python", "runtime": "runc"},
		"memory too_small":            {"template": "python", "memory": 1000},
		"cpus too_large":              {"template": "python", "cpus": 5},
		"port needs_internet":         {"template": "python", "port": 80},
		"name invalid_format":         {"template": "python", "name": "../web"},
		"minutes too_large":           {"template": "python", "minutes": 2000},
		"env[0].value required":       {"template": "python", "env": []map[string]string{{"name": "A"}}},
		"env[0].name invalid_format":  {"template": "python", "env": []map[string]string{{"name": "A=B", "value": ""}}},
		"conflict sandbox.name_taken": {"template": "python", "name": "app"},
	} {
		got := p.do("POST", all, body, operator)
		field, code, _ := strings.Cut(want, " ")
		if field == "conflict" {
			if got.code(t) != code {
				t.Errorf("%v: %s", body, got.Body)
			}
		} else if !strings.Contains(got.Body.String(), `"field":"`+field+`","code":"`+code+`"`) {
			t.Errorf("%v: %s", body, got.Body)
		}
	}

	p.engine.SandboxRun = func(_ context.Context, name string, options docker.SandboxRun) (docker.SandboxResult, error) {
		return docker.SandboxResult{ExitCode: 3, Stdout: []byte("ran " + strings.Join(options.Command, " ") + " with " + string(options.Input) + " \xff"), Took: 1500 * time.Millisecond}, nil
	}
	var output SandboxOutput
	p.do("POST", all+"/app/run", map[string]any{"command": "cat password", "input": "text"}, operator).decode(t, &output)
	if output.ExitCode != 3 || output.Stdout != "ran /bin/sh -c cat password with text \uFFFD" || output.Seconds != 1.5 {
		t.Errorf("%+v", output)
	}
	if got := p.do("POST", all+"/app/run", map[string]any{"command": "ls", "seconds": 601}, operator); got.Code != http.StatusUnprocessableEntity {
		t.Errorf("a long time: %d", got.Code)
	}
	if got := p.do("POST", all+"/nothing/run", map[string]any{"command": "ls"}, operator); got.code(t) != "sandbox.not_found" {
		t.Errorf("nothing: %s", got.Body)
	}
	if got := p.do("DELETE", all+"/app", nil, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer closes it: %d", got.Code)
	}
	if got := p.do("DELETE", all+"/app", nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("close: %d %s", got.Code, got.Body)
	}

	// The audit log does not have what a command says, nor the variables.
	log := p.do("GET", "/audit", nil, admin).Body.String()
	for _, secret := range []string{"cat password", "very-secret"} {
		if strings.Contains(log, secret) || strings.Contains(p.logs.String(), secret) {
			t.Errorf("a log has %q", secret)
		}
	}
	for _, action := range []string{"sandboxes.open", "sandboxes.run", "sandboxes.close"} {
		if !strings.Contains(log, `"`+action+`"`) {
			t.Errorf("the audit log does not have %s", action)
		}
	}
}

func TestSandboxFiles(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.InfoValue = docker.Info{CPUs: 4, MemoryBytes: 4 << 30}
	const files = here + "/sandboxes/box/files"
	p.do("POST", here+"/sandboxes", map[string]any{"template": "debian", "name": "box"}, admin)
	stored := map[string]string{}
	p.engine.SandboxRun = func(_ context.Context, _ string, options docker.SandboxRun) (docker.SandboxResult, error) {
		file := options.Command[4]
		if len(options.Command) == 6 && options.Command[5] != "" && options.Command[5] != "x" {
			content, found := stored[file]
			if !found {
				return docker.SandboxResult{ExitCode: 44}, nil
			}
			return docker.SandboxResult{Stdout: []byte(content)}, nil
		}
		if file == "/proc/x" {
			return docker.SandboxResult{ExitCode: 1, Stderr: []byte("Permission denied\n")}, nil
		}
		stored[file] = string(options.Input) + options.Command[5]
		return docker.SandboxResult{}, nil
	}
	got := p.do("PUT", files, map[string]any{"files": []map[string]any{
		{"path": "src/../src/main.py", "content": "print(1)"}, {"path": "/etc/raw", "content": "AP8=", "base64": true}, {"path": "run.sh", "content": "echo", "executable": true},
	}}, admin)
	if got.Code != http.StatusNoContent || stored["/workspace/src/main.py"] != "print(1)" || stored["/etc/raw"] != "\x00\xff" || stored["/workspace/run.sh"] != "echox" {
		t.Errorf("write: %d %s %q", got.Code, got.Body, stored)
	}
	read := func(path string) string { return files + "?path=" + url.QueryEscape(path) }
	for path, want := range map[string]SandboxContent{
		"src/main.py": {Path: "src/main.py", Content: "print(1)"},
		"/etc/raw":    {Path: "/etc/raw", Content: "AP8=", Base64: true},
	} {
		var content SandboxContent
		if p.do("GET", read(path), nil, admin).decode(t, &content); content != want {
			t.Errorf("%s: %+v", path, content)
		}
	}
	stored["/workspace/long"] = strings.Repeat("a", 512<<10+1)
	for want, got := range map[string]answer{
		"sandbox.no_file":     p.do("GET", read("nothing"), nil, admin),
		"sandbox.long_file":   p.do("GET", read("long"), nil, admin),
		"sandbox.file_failed": p.do("PUT", files, map[string]any{"files": []map[string]any{{"path": "/proc/x", "content": ""}}}, admin),
		"request.invalid":     p.do("PUT", files, map[string]any{"files": []map[string]any{{"path": "x", "content": "%", "base64": true}}}, admin),
	} {
		if got.code(t) != want {
			t.Errorf("%s: %s", want, got.Body)
		}
	}
}

// A token for the sandboxes is what somebody gives to an agent.
func TestSandboxToken(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.InfoValue = docker.Info{CPUs: 4, MemoryBytes: 4 << 30}
	const all = here + "/sandboxes"
	var created CreatedToken
	p.do("POST", "/account/tokens", map[string]any{"name": "agent", "scope": "sandboxes"}, admin).decode(t, &created)
	agent := func(method, path string, body any) answer {
		return p.do(method, path, body, &caller{token: created.Text})
	}

	p.do("POST", all, map[string]any{"template": "python", "name": "of-the-admin"}, admin)
	p.engine.Set(func(f *fakeEngine) { f.OpenSandboxes[0].Owner = 99 })
	if got := agent("POST", all, map[string]any{"template": "python", "name": "own", "internet": true}); got.Code != http.StatusCreated {
		t.Fatalf("open: %d %s", got.Code, got.Body)
	}
	var list []Sandbox
	agent("GET", all, nil).decode(t, &list)
	if len(list) != 1 || list[0].Name != "own" {
		t.Errorf("the agent sees %+v", list)
	}
	if p.do("GET", all, nil, admin).decode(t, &list); len(list) != 2 {
		t.Errorf("the administrator sees %+v", list)
	}
	for want, got := range map[string]answer{
		"200":                        agent("POST", all+"/own/run", map[string]any{"command": "ls"}),
		"404 sandbox.not_found":      agent("POST", all+"/of-the-admin/run", map[string]any{"command": "ls"}),
		"403 sandbox.only_templates": agent("POST", all, map[string]any{"image": "opendeploy/shop/web:3"}),
		"403 sandbox.no_port":        agent("POST", all, map[string]any{"template": "python", "internet": true, "port": 80}),
		"403 auth.forbidden":         agent("GET", here+"/containers", nil),
		"403 auth.forbidden ":        agent("POST", here+"/containers", map[string]any{"image": "nginx"}),
	} {
		status, code, _ := strings.Cut(strings.TrimSpace(want), " ")
		if strconv.Itoa(got.Code) != status || code != "" && got.code(t) != code {
			t.Errorf("%s: %d %s", want, got.Code, got.Body)
		}
	}
	// It has a server, and nothing about its resources.
	if got := agent("GET", "/servers", nil); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"id":1`) {
		t.Errorf("servers: %d %s", got.Code, got.Body)
	}
	var overview []json.RawMessage
	if agent("GET", "/servers/overview", nil).decode(t, &overview); len(overview) != 0 {
		t.Errorf("overview: %s", overview)
	}
}
