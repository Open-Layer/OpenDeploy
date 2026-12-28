package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func text(value string) *string { return &value }

// web is a container that runs, with a secret in its environment.
func (p *panel) web() docker.Container {
	return p.engine.Add(docker.Container{
		Name: "web", ImageID: "sha256:nginx", Created: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC),
		StartedAt: time.Date(2026, 12, 27, 10, 0, 1, 0, time.UTC),
		Spec: docker.ContainerSpec{
			Image: "nginx:alpine", Env: []docker.EnvVar{{Name: "PASSWORD", Value: "hunter2"}}, Networks: []string{"bridge"},
			Ports:  []docker.PublishedPort{{HostPort: 8080, ContainerPort: 80, Protocol: "tcp"}},
			Mounts: []docker.MountSpec{{Type: "volume", Source: "site", Target: "/srv"}}, RestartPolicy: "always", MemoryBytes: 64 << 20,
		},
		ImageEnv: []docker.EnvVar{{Name: "NGINX_VERSION", Value: "1.29"}},
		Ports:    []docker.PublishedPort{{HostPort: 8080, ContainerPort: 80, Protocol: "tcp"}},
	})
}

func TestSeeContainers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	_, operator := p.member(admin, "operator", rbac.Operator)
	added := p.web()

	var list []ContainerSummary
	got := p.do("GET", here+"/containers", nil, viewer)
	got.decode(t, &list)
	if got.Code != http.StatusOK || len(list) != 1 || list[0].Name != "web" || list[0].State != "running" ||
		!slices.Equal(list[0].Ports, []PublishedPort{{HostPort: 8080, ContainerPort: 80, Protocol: "tcp"}}) {
		t.Fatalf("list: %d %s", got.Code, got.Body)
	}

	// The values of the environment are only for who can see them. The names
	// are for everybody.
	for name, tc := range map[string]struct {
		as   *caller
		sees bool
	}{"viewer": {viewer, false}, "operator": {operator, true}, "administrator": {admin, true}} {
		for _, id := range []string{"web", added.ID} {
			var detail ContainerDetail
			got := p.do("GET", here+"/containers/"+id, nil, tc.as)
			got.decode(t, &detail)
			if got.Code != http.StatusOK || detail.Config.Image != "nginx:alpine" || len(detail.Config.Env) != 1 || detail.Config.Env[0].Name != "PASSWORD" || detail.FinishedAt != nil {
				t.Fatalf("%s, %s: %d %s", name, id, got.Code, got.Body)
			}
			if sees := strings.Contains(got.Body.String(), "hunter2") && detail.Config.Env[0].Value != nil && detail.ImageEnv[0].Value != nil; sees != tc.sees {
				t.Errorf("a user that is %s sees the values: %v, want %v: %s", name, sees, tc.sees, got.Body)
			}
		}
		raw := p.do("GET", here+"/containers/web/inspect", nil, tc.as)
		if sees := raw.Code == http.StatusOK && strings.Contains(raw.Body.String(), "PASSWORD=hunter2"); sees != tc.sees {
			t.Errorf("a user that is %s inspects: %d %s", name, raw.Code, raw.Body)
		}
	}
	for _, path := range []string{here + "/containers/nothing", here + "/containers/nothing/inspect", here + "/containers/nothing/logs", here + "/containers/nothing/stats"} {
		if missing := p.do("GET", path, nil, admin); missing.Code != http.StatusNotFound || missing.code(t) != "container.not_found" {
			t.Errorf("%s: %d %s", path, missing.Code, missing.Body)
		}
	}
}

func TestCreateContainers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Pulled = []string{"nginx:alpine"}

	config := ContainerConfig{
		Name: "web", Image: "nginx:alpine", Env: []EnvVar{{"TOKEN", text("s3cret")}, {"EMPTY", text("")}},
		Ports:  []PortBinding{{HostPort: 8080, ContainerPort: 80}, {ContainerPort: 53, Protocol: "udp"}},
		Mounts: []Mount{{Type: "volume", Source: "site", Target: "/srv", ReadOnly: true}}, RestartPolicy: "always", CPUs: 0.5,
	}
	if refused := p.do("POST", here+"/containers", config, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer created a container: %d %s", refused.Code, refused.Body)
	}
	var change ContainerChange
	created := p.do("POST", here+"/containers", config, operator)
	created.decode(t, &change)
	if created.Code != http.StatusCreated || change.ID == "" || !change.Recreated || change.Warnings == nil {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	asked, _ := p.engine.LastChange().Detail.(docker.ContainerSpec)
	if !slices.Equal(asked.Env, []docker.EnvVar{{Name: "TOKEN", Value: "s3cret"}, {Name: "EMPTY"}}) || asked.CPUs != 0.5 || !asked.Mounts[0].ReadOnly ||
		!slices.Equal(asked.Ports, []docker.PublishedPort{{HostPort: 8080, ContainerPort: 80, Protocol: "tcp"}, {ContainerPort: 53, Protocol: "udp"}}) {
		t.Errorf("Docker received %+v", asked)
	}
	logs := p.logs.String()
	if !strings.Contains(logs, "event=container.create") || !strings.Contains(logs, "user=operator@example.com") || !strings.Contains(logs, "container=web") {
		t.Errorf("the creation is not in the log: %s", logs)
	}
	if strings.Contains(logs, "s3cret") {
		t.Errorf("the value of a variable is in the log: %s", logs)
	}

	if again := p.do("POST", here+"/containers", config, operator); again.Code != http.StatusConflict || again.code(t) != "container.name_taken" {
		t.Errorf("the same name twice: %d %s", again.Code, again.Body)
	}
	config.Name, config.Image = "other", "missing:1"
	if missing := p.do("POST", here+"/containers", config, operator); missing.Code != http.StatusNotFound || missing.code(t) != "image.missing" {
		t.Errorf("an image that Docker does not have: %d %s", missing.Code, missing.Body)
	}
}

func TestContainersWithAccessToTheServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	p.engine.Pulled = []string{"nginx:alpine"}

	for name, config := range map[string]ContainerConfig{
		"privileged": {Privileged: true},
		"path":       {Mounts: []Mount{{Type: "bind", Source: "/", Target: "/host"}}},
		"network":    {Networks: []string{"host"}},
	} {
		config.Name, config.Image = name, "nginx:alpine"
		if refused := p.do("POST", here+"/containers", config, operator); refused.Code != http.StatusForbidden || refused.code(t) != "container.host_access" {
			t.Errorf("an operator created a container with access to the server (%s): %d %s", name, refused.Code, refused.Body)
		}
		if created := p.do("POST", here+"/containers", config, admin); created.Code != http.StatusCreated {
			t.Errorf("an administrator cannot (%s): %d %s", name, created.Code, created.Body)
		}
		// The one that exists is not for the operator either.
		plain := ContainerConfig{Name: name, Image: "nginx:alpine"}
		if refused := p.do("PUT", here+"/containers/"+name, plain, operator); refused.Code != http.StatusForbidden || refused.code(t) != "container.host_access" {
			t.Errorf("an operator changed a container with access to the server (%s): %d %s", name, refused.Code, refused.Body)
		}
	}
}

func TestAContainerThatIsNotValid(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	valid := func() map[string]any { return map[string]any{"name": "web", "image": "nginx:alpine"} }
	cases := []struct {
		name  string
		field string
		value any
		// wrong is the field and the code of the problem.
		wrong string
	}{
		{"a name with spaces", "name", "my web", "name invalid_format"},
		{"no image", "image", "", "image required"},
		{"a variable without a value", "env", []any{map[string]any{"name": "A", "value": nil}}, "env[0].value required"},
		{"a variable with an equals sign", "env", []any{map[string]any{"name": "A=B", "value": ""}}, "env[0].name invalid_format"},
		{"the same variable twice", "env", []any{map[string]any{"name": "A", "value": ""}, map[string]any{"name": "A", "value": "1"}}, "env[1].name duplicate"},
		{"a port that does not exist", "ports", []any{map[string]any{"containerPort": 70000}}, "ports[0].containerPort too_large"},
		{"no port of the container", "ports", []any{map[string]any{"hostPort": 80}}, "ports[0].containerPort too_small"},
		{"an address that is not one", "ports", []any{map[string]any{"containerPort": 80, "hostIp": "here"}}, "ports[0].hostIp invalid_format"},
		{"the same port twice", "ports", []any{map[string]any{"containerPort": 80, "hostPort": 80}, map[string]any{"containerPort": 81, "hostPort": 80, "protocol": "tcp"}}, "ports[1].hostPort duplicate"},
		{"a volume without a name", "mounts", []any{map[string]any{"type": "volume", "target": "/a"}}, "mounts[0].source required"},
		{"a path as a volume", "mounts", []any{map[string]any{"type": "volume", "source": "/etc", "target": "/a"}}, "mounts[0].source invalid_volume"},
		{"a name as a path", "mounts", []any{map[string]any{"type": "bind", "source": "etc", "target": "/a"}}, "mounts[0].source invalid_path"},
		{"a place that is not a path", "mounts", []any{map[string]any{"type": "tmpfs", "target": "a"}}, "mounts[0].target invalid_format"},
		{"a tmpfs with a source", "mounts", []any{map[string]any{"type": "tmpfs", "source": "x", "target": "/a"}}, "mounts[0].source not_allowed"},
		{"the same place twice", "mounts", []any{map[string]any{"type": "tmpfs", "target": "/a"}, map[string]any{"type": "tmpfs", "target": "/a"}}, "mounts[1].target duplicate"},
		{"the network of the server with another", "networks", []any{"host", "bridge"}, "networks exclusive"},
		{"a policy that does not exist", "restartPolicy", "sometimes", "restartPolicy not_allowed"},
		{"too little memory", "memoryBytes", 1024, "memoryBytes too_small"},
		{"a field that does not exist", "securityOpt", []any{"seccomp=unconfined"}, "securityOpt unknown"},
	}
	for _, tc := range cases {
		body := valid()
		body[tc.field] = tc.value
		got := p.do("POST", here+"/containers", body, admin)
		var problem struct {
			Code   string `json:"code"`
			Errors []struct{ Field, Code string }
		}
		got.decode(t, &problem)
		if got.Code != http.StatusUnprocessableEntity || len(problem.Errors) != 1 || problem.Errors[0].Field+" "+problem.Errors[0].Code != tc.wrong {
			t.Errorf("%s: %d %s, want %s", tc.name, got.Code, got.Body, tc.wrong)
		}
	}
	if change := p.engine.LastChange(); change.Method != "" {
		t.Errorf("a request that is not valid reached Docker: %+v", change)
	}

	// Docker chooses the ports of these two, so they are not the same.
	random := []any{map[string]any{"containerPort": 80}, map[string]any{"containerPort": 81}}
	p.engine.Pulled = []string{"nginx:alpine"}
	body := valid()
	body["ports"] = random
	if got := p.do("POST", here+"/containers", body, admin); got.Code != http.StatusCreated {
		t.Errorf("two ports that Docker chooses: %d %s", got.Code, got.Body)
	}
}

func TestChangeAndDeleteContainers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Pulled = []string{"nginx:alpine", "nginx:2"}
	p.web()

	// What the panel gives is what it takes back.
	var detail ContainerDetail
	p.do("GET", here+"/containers/web", nil, operator).decode(t, &detail)
	detail.Config.Image = "nginx:2"
	if refused := p.do("PUT", here+"/containers/web", detail.Config, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer changed a container: %d", refused.Code)
	}
	if changed := p.do("PUT", here+"/containers/web", detail.Config, operator); changed.Code != http.StatusOK {
		t.Fatalf("change: %d %s", changed.Code, changed.Body)
	}
	asked, _ := p.engine.LastChange().Detail.(docker.ContainerSpec)
	if asked.Image != "nginx:2" || !slices.Equal(asked.Env, []docker.EnvVar{{Name: "PASSWORD", Value: "hunter2"}}) || asked.RestartPolicy != "always" || asked.MemoryBytes != 64<<20 {
		t.Errorf("Docker received %+v", asked)
	}

	for _, step := range []struct {
		action string
		state  string
	}{{"pause", "paused"}, {"unpause", "running"}, {"stop", "exited"}, {"start", "running"}, {"kill", "exited"}, {"restart", "running"}} {
		if refused := p.do("POST", here+"/containers/web/"+step.action, nil, viewer); refused.Code != http.StatusForbidden {
			t.Errorf("a viewer did %s: %d", step.action, refused.Code)
		}
		done := p.do("POST", here+"/containers/web/"+step.action, nil, operator)
		p.do("GET", here+"/containers/web", nil, viewer).decode(t, &detail)
		if done.Code != http.StatusNoContent || detail.State != step.state {
			t.Errorf("%s: %d %s, state %q", step.action, done.Code, done.Body, detail.State)
		}
	}

	if running := p.do("DELETE", here+"/containers/web", nil, operator); running.Code != http.StatusConflict || running.code(t) != "engine.conflict" {
		t.Errorf("delete a container that runs: %d %s", running.Code, running.Body)
	}
	if refused := p.do("DELETE", here+"/containers/web?force=true", nil, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer deleted a container: %d", refused.Code)
	}
	if deleted := p.do("DELETE", here+"/containers/web?force=true&volumes=true", nil, operator); deleted.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", deleted.Code, deleted.Body)
	}
	if options := p.engine.LastChange().Detail; options != (docker.RemoveOptions{Force: true, Volumes: true}) {
		t.Errorf("Docker received %+v", options)
	}
	if logs := p.logs.String(); !strings.Contains(logs, "event=container.delete") || !strings.Contains(logs, "event=container.update") || strings.Contains(logs, "hunter2") {
		t.Errorf("unexpected log: %s", logs)
	}
}

func TestWhyDockerRefusesAChange(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.Pulled = []string{"nginx:alpine"}
	p.web()
	config := ContainerConfig{Name: "web", Image: "nginx:alpine"}
	cases := []struct {
		err    error
		status int
		code   string
		detail string
	}{
		{docker.ErrPortTaken, 409, "container.port_taken", ""},
		{docker.ErrPortNeedsRoot, 409, "container.port_needs_root", ""},
		{docker.ErrBusy, 409, "container.busy", ""},
		{docker.ErrAutoRemove, 409, "container.auto_remove", ""},
		{&docker.StartError{ExitCode: 3, Output: "no configuration"}, 409, "container.start_failed", "exit code 3\nno configuration"},
		{&docker.RollbackError{Reason: docker.ErrPortTaken, Container: "web-previous-1", Problem: "it is gone"}, 500, "container.rollback_failed", "the previous container is called web-previous-1: it is gone"},
		{docker.ErrFailed, 502, "engine.failed", ""},
		{context.DeadlineExceeded, 504, "engine.timeout", ""},
	}
	for _, tc := range cases {
		p.engine.Set(func(f *fakeEngine) { f.ChangeErr = tc.err })
		got := p.do("PUT", here+"/containers/web", config, admin)
		var problem struct{ Code, Detail string }
		got.decode(t, &problem)
		if got.Code != tc.status || problem.Code != tc.code || (tc.detail != "" && problem.Detail != tc.detail) {
			t.Errorf("%v: %d %s, want %d %s", tc.err, got.Code, got.Body, tc.status, tc.code)
		}
	}
}

func TestThePanelIsNotForChanging(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.Pulled = []string{"nginx:alpine"}
	p.engine.Add(docker.Container{Name: "panel", Self: true, Spec: docker.ContainerSpec{Image: "opendeploy"}})

	attempts := map[string]answer{
		"change": p.do("PUT", here+"/containers/panel", ContainerConfig{Name: "panel", Image: "nginx:alpine"}, admin),
		"delete": p.do("DELETE", here+"/containers/panel?force=true", nil, admin),
	}
	for _, action := range []string{"start", "stop", "restart", "pause", "unpause", "kill"} {
		attempts[action] = p.do("POST", here+"/containers/panel/"+action, nil, admin)
	}
	for name, got := range attempts {
		if got.Code != http.StatusConflict || got.code(t) != "container.is_panel" {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
	var list []ContainerSummary
	p.do("GET", here+"/containers", nil, admin).decode(t, &list)
	if len(list) != 1 || !list[0].Self {
		t.Errorf("the panel is not marked in the list: %+v", list)
	}
}

func TestLogsStream(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.web()
	at := func(second int) time.Time { return time.Date(2026, 12, 27, 10, 0, second, 0, time.UTC) }
	p.engine.LogLines = []docker.LogLine{{Time: at(1), Stream: "stdout", Text: "one"}, {Time: at(2), Stream: "stderr", Text: "two"}, {Time: at(3), Stream: "stdout", Text: "three"}}

	read := func(query string) []string {
		t.Helper()
		events, closeStream := p.stream(t, here+"/containers/web/logs"+query, admin)
		defer closeStream()
		data, _ := strings.CutPrefix(next(t, events), "data: ")
		var batch LogBatch
		if err := json.Unmarshal([]byte(data), &batch); err != nil {
			t.Fatalf("%v: %s", err, data)
		}
		var lines []string
		for _, line := range batch.Lines {
			lines = append(lines, line.Stream+" "+line.Text)
		}
		return lines
	}
	if got := read("?tail=2"); !slices.Equal(got, []string{"stderr two", "stdout three"}) {
		t.Errorf("the last two lines: %q", got)
	}
	if got := read("?since=" + url.QueryEscape(at(2).Format(time.RFC3339Nano))); !slices.Equal(got, []string{"stdout three"}) {
		t.Errorf("after the second line: %q", got)
	}

	// The stream of a container that stopped says that it is complete.
	if stopped := p.do("POST", here+"/containers/web/stop", nil, admin); stopped.Code != http.StatusNoContent {
		t.Fatal(stopped.Body)
	}
	events, closeStream := p.stream(t, here+"/containers/web/logs?tail=1", admin)
	defer closeStream()
	next(t, events)
	if end := next(t, events); !strings.HasPrefix(end, "event: end") {
		t.Errorf("the stream of a stopped container goes on: %q", end)
	}
	if bad := p.do("GET", here+"/containers/web/logs?tail=-1", nil, admin); bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("a number of lines that is not one: %d", bad.Code)
	}
}

func TestStatsStream(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.web()
	p.engine.StatsValue = docker.ContainerStats{CPUPercent: 12.5, CPUs: 4, MemoryBytes: 1000, MemoryLimit: 2000, Processes: 3}
	events, closeStream := p.stream(t, here+"/containers/web/stats", admin)
	defer closeStream()
	data, _ := strings.CutPrefix(next(t, events), "data: ")
	var usage ContainerUsage
	if err := json.Unmarshal([]byte(data), &usage); err != nil || usage.CPUPercent != 12.5 || usage.MemoryBytes != 1000 || usage.Processes != 3 {
		t.Errorf("usage: %v %s", err, data)
	}
	p.do("POST", here+"/containers/web/stop", nil, admin)
	if stopped := p.do("GET", here+"/containers/web/stats", nil, admin); stopped.Code != http.StatusConflict || stopped.code(t) != "container.not_running" {
		t.Errorf("the statistics of a stopped container: %d %s", stopped.Code, stopped.Body)
	}
}

func TestUsageStream(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	web := p.web()
	p.engine.Add(docker.Container{Name: "old", State: docker.StateExited})
	p.engine.InfoValue = docker.Info{MemoryBytes: 8000}
	p.engine.StatsValue = docker.ContainerStats{CPUPercent: 12.5, MemoryBytes: 1000}

	events, closeStream := p.stream(t, here+"/system/container-usage", viewer)
	defer closeStream()
	want := `data: {"memoryTotal":8000,"containers":[{"id":"` + web.ID + `","cpuPercent":12.5,"memoryBytes":1000}]}`
	if got := next(t, events); got != want {
		t.Errorf("usage = %s, want %s", got, want)
	}

	p.engine.Fail(docker.ErrUnavailable)
	if failed := p.do("GET", here+"/system/container-usage", nil, admin); failed.Code != http.StatusServiceUnavailable || failed.code(t) != "engine.unavailable" {
		t.Errorf("without Docker: %d %s", failed.Code, failed.Body)
	}
	if stranger := p.do("GET", here+"/system/container-usage", nil, nil); stranger.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", stranger.Code)
	}
}

func TestPullStream(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.PullProgress = []docker.PullProgress{{Layer: "aaa", Step: docker.PullDownloading, Current: 5, Total: 10}, {Layer: "aaa", Step: docker.PullDone}}

	got := p.do("POST", here+"/images/pull", PullRequest{Image: "nginx:alpine"}, admin)
	want := `data: {"layer":"aaa","step":"downloading","current":5,"total":10}` + "\n\n" +
		`data: {"layer":"aaa","step":"done","current":0,"total":0}` + "\n\nevent: end\ndata: {}\n\n"
	if got.Code != http.StatusOK || got.Body.String() != want {
		t.Errorf("pull: %d %q", got.Code, got.Body)
	}
	if !slices.Contains(p.engine.Pulled, "nginx:alpine") {
		t.Error("the image is not in the engine")
	}
	if refused := p.do("POST", here+"/images/pull", PullRequest{Image: "nginx"}, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer pulled an image: %d", refused.Code)
	}
	if bad := p.do("POST", here+"/images/pull", PullRequest{Image: "two words"}, admin); bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("a name that is not one: %d %s", bad.Code, bad.Body)
	}
	for err, code := range map[error]string{docker.ErrNotFound: "image.not_found", docker.ErrDenied: "registry.denied", docker.ErrFailed: "engine.failed"} {
		p.engine.Set(func(f *fakeEngine) { f.ChangeErr = err })
		if failed := p.do("POST", here+"/images/pull", PullRequest{Image: "x"}, admin); !strings.Contains(failed.Body.String(), "event: problem") || !strings.Contains(failed.Body.String(), `"code":"`+code+`"`) {
			t.Errorf("%v: %q", err, failed.Body)
		}
	}
}

// terminal opens the terminal of a container through a real connection.
func (p *panel) terminal(t *testing.T, path string, as *caller, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	server := httptest.NewServer(p.handler)
	t.Cleanup(server.Close)
	if origin == "" {
		origin = server.URL
	}
	options := &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}, Subprotocols: []string{terminalProtocol}}
	if as != nil && as.token != "" {
		options.HTTPHeader = http.Header{"Authorization": {"Bearer " + as.token}}
	} else if as != nil {
		options.HTTPHeader.Set("Cookie", as.cookie.Name+"="+as.cookie.Value)
		if as.key != "" {
			options.Subprotocols = append(options.Subprotocols, auth.KeyProtocol+as.key)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, response, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+BasePath+path, options)
	if err == nil {
		// The answer names the protocol, and it does not repeat the key.
		if chosen := response.Header.Values("Sec-WebSocket-Protocol"); !slices.Equal(chosen, []string{terminalProtocol}) {
			t.Errorf("the server chose the protocol %q", chosen)
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
	}
	return conn, response, err
}

func readMessage(t *testing.T, conn *websocket.Conn) (kind websocket.MessageType, content string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	kind, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("the connection ended: %v", err)
	}
	return kind, string(raw)
}

func TestTerminal(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	p.web()
	conn, _, err := p.terminal(t, here+"/containers/web/terminal?cols=100&rows=30&user=nginx&command=sh&command=-l", operator, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if kind, content := readMessage(t, conn); kind != websocket.MessageText || content != `{"type":"ready"}` {
		t.Fatalf("the first message is %q", content)
	}
	options, _ := p.engine.LastChange().Detail.(docker.TerminalOptions)
	if options.User != "nginx" || !slices.Equal(options.Command, []string{"sh", "-l"}) || options.Cols != 100 || options.Rows != 30 || options.AllowHostAccess {
		t.Errorf("Docker received %+v", options)
	}

	if err := conn.Write(ctx, websocket.MessageBinary, []byte("ls ñ\r")); err != nil {
		t.Fatal(err)
	}
	if kind, content := readMessage(t, conn); kind != websocket.MessageBinary || content != "ls ñ\r" {
		t.Errorf("the terminal answered %q", content)
	}

	// A new size, and messages that mean nothing.
	for _, message := range []string{`{"type":"resize","cols":120,"rows":50}`, `{"type":"resize","cols":0,"rows":99999}`, `{"type":"dance"}`, `not json`} {
		if err := conn.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("exit\r")); err != nil {
		t.Fatal(err)
	}
	if _, content := readMessage(t, conn); content != "exit\r" {
		t.Errorf("the terminal answered %q", content)
	}
	if kind, content := readMessage(t, conn); kind != websocket.MessageText || content != `{"type":"exit","exitCode":7}` {
		t.Errorf("the last message is %q", content)
	}
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Errorf("the connection ended with %v", err)
	}
	term := p.engine.Terminals[0]
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if cols, rows, closed := term.State(); closed {
			if cols != 120 || rows != 50 {
				t.Errorf("the size is %d by %d", cols, rows)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the terminal of the container stayed open")
		}
	}
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(p.logs.String(), "event=container.terminal_closed"); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the end of the terminal is not in the log: %s", p.logs)
		}
	}
	if logs := p.logs.String(); !strings.Contains(logs, "event=container.terminal_opened user=operator@example.com container=web") || strings.Contains(logs, "ls ñ") {
		t.Errorf("unexpected log: %s", logs)
	}
}

func TestATerminalClosesWithItsPage(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.web()
	conn, _, err := p.terminal(t, here+"/containers/web/terminal", admin, "")
	if err != nil {
		t.Fatal(err)
	}
	readMessage(t, conn)
	_ = conn.CloseNow()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, _, closed := p.engine.Terminals[0].State(); closed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the terminal of the container stayed open")
		}
	}
}

func TestWhoCanOpenATerminal(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.web()
	p.engine.Add(docker.Container{Name: "agent", HostAccess: []string{docker.HostPaths}})
	p.engine.Add(docker.Container{Name: "off", State: docker.StateExited})
	p.engine.Add(docker.Container{Name: "panel", Self: true})

	// These do not even get a connection.
	for name, tc := range map[string]struct {
		as     *caller
		origin string
		status int
	}{
		"nobody":                 {nil, "", http.StatusUnauthorized},
		"a cookie without a key": {&caller{cookie: admin.cookie}, "", http.StatusUnauthorized},
		"a viewer":               {viewer, "", http.StatusForbidden},
		"a page of another site": {admin, "https://evil.example", http.StatusForbidden},
	} {
		_, response, err := p.terminal(t, here+"/containers/web/terminal", tc.as, tc.origin)
		if err == nil || response == nil || response.StatusCode != tc.status {
			t.Errorf("%s: %v %v, want %d", name, response, err, tc.status)
		}
	}
	if len(p.engine.Terminals) != 0 {
		t.Fatal("a refused connection opened a terminal")
	}

	for name, tc := range map[string]struct {
		container string
		as        *caller
		code      string
	}{
		"an operator in a container with access to the server": {"agent", operator, "container.host_access"},
		"a container that is stopped":                          {"off", admin, "container.not_running"},
		"the container of the panel":                           {"panel", admin, "container.is_panel"},
		"a container that does not exist":                      {"nothing", admin, "container.not_found"},
	} {
		conn, _, err := p.terminal(t, here+"/containers/"+tc.container+"/terminal", tc.as, "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, content := readMessage(t, conn); !strings.Contains(content, `"type":"problem"`) || !strings.Contains(content, `"code":"`+tc.code+`"`) {
			t.Errorf("%s: %s, want %s", name, content, tc.code)
		}
	}
	conn, _, err := p.terminal(t, here+"/containers/agent/terminal", admin, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, content := readMessage(t, conn); content != `{"type":"ready"}` {
		t.Errorf("an administrator in a container with access to the server: %s", content)
	}
}

func TestATerminalEndsWithItsSession(t *testing.T) {
	p := newPanel(t, func(deps *Dependencies) { deps.sessionCheck = 20 * time.Millisecond })
	admin := p.setup()
	user, operator := p.member(admin, "operator", rbac.Operator)
	p.web()
	conn, _, err := p.terminal(t, here+"/containers/web/terminal", operator, "")
	if err != nil {
		t.Fatal(err)
	}
	readMessage(t, conn)
	role := string(rbac.Viewer)
	if changed := p.do("PATCH", "/users/"+itoa(user.ID), UserUpdate{Roles: []ServerRole{{Server: 1, Role: role}}}, admin); changed.Code != http.StatusOK {
		t.Fatal(changed.Body)
	}
	if _, content := readMessage(t, conn); !strings.Contains(content, `"code":"auth.required"`) {
		t.Errorf("the terminal of a user that lost the role: %s", content)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the connection stayed open: %v", err)
	}
}

// Another role does not end the tokens of a user, and an operator can open
// terminals too. The ones that it opened as an administrator are another thing.
func TestATerminalEndsWithTheAccessToTheServer(t *testing.T) {
	p := newPanel(t, func(deps *Dependencies) { deps.sessionCheck = 20 * time.Millisecond })
	admin := p.setup()
	var user User
	p.do("POST", "/users", NewUser{Email: "second@example.com", Password: testPassword, Admin: true}, admin).decode(t, &user)
	var created CreatedToken
	second := p.do("POST", "/auth/login", LoginRequest{Email: "second@example.com", Password: testPassword}, nil).caller(t)
	p.do("POST", "/account/tokens", NewAccessToken{Name: "robot", Scope: "all"}, second).decode(t, &created)
	robot := &caller{token: created.Text}
	p.engine.Add(docker.Container{Name: "agent", State: docker.StateRunning, HostAccess: []string{docker.HostPaths}})
	conn, _, err := p.terminal(t, here+"/containers/agent/terminal", robot, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, content := readMessage(t, conn); content != `{"type":"ready"}` {
		t.Fatalf("the terminal of an administrator: %s", content)
	}
	no := false
	if got := p.do("PATCH", "/users/"+itoa(user.ID), UserUpdate{Admin: &no, Roles: []ServerRole{{Server: 1, Role: string(rbac.Operator)}}}, admin); got.Code != http.StatusOK {
		t.Fatal(got.Body)
	}
	if _, content := readMessage(t, conn); !strings.Contains(content, `"code":"auth.required"`) {
		t.Errorf("the terminal after another role: %s", content)
	}
}

// A browser answers the pings by itself. A client that does not could keep the
// terminal, also after its user was deleted.
func TestATerminalWhoseClientDoesNotAnswerCloses(t *testing.T) {
	p := newPanel(t, func(deps *Dependencies) { deps.terminalPing = 20 * time.Millisecond })
	admin := p.setup()
	p.web()
	conn, _, err := p.terminal(t, here+"/containers/web/terminal", admin, "")
	if err != nil {
		t.Fatal(err)
	}
	// The library only answers while somebody reads.
	readMessage(t, conn)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, _, closed := p.engine.Terminals[0].State(); closed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the terminal of the container stayed open")
		}
	}
}

// A client that does not read what it receives has to lose its terminal at
// once too, when its session ends.
func TestATerminalWithoutASessionReceivesNothing(t *testing.T) {
	p := newPanel(t, func(deps *Dependencies) { deps.sessionCheck = 20 * time.Millisecond })
	admin := p.setup()
	user, operator := p.member(admin, "operator", rbac.Operator)
	p.web()
	conn, _, err := p.terminal(t, here+"/containers/web/terminal", operator, "")
	if err != nil {
		t.Fatal(err)
	}
	readMessage(t, conn)
	if deleted := p.do("DELETE", "/users/"+itoa(user.ID), nil, admin); deleted.Code != http.StatusNoContent {
		t.Fatal(deleted.Body)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, _, closed := p.engine.Terminals[0].State(); closed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the terminal of the container stayed open")
		}
	}
}

// The log of the panel says who logs in, and from where.
func TestWhoReadsTheLogOfThePanel(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Add(docker.Container{Name: "panel", Self: true, State: docker.StateExited})
	p.engine.LogLines = []docker.LogLine{{Time: time.Now(), Stream: "stdout", Text: "event=login.success"}}
	for name, tc := range map[string]struct {
		as     *caller
		status int
	}{"an administrator": {admin, http.StatusOK}, "an operator": {operator, http.StatusForbidden}, "a viewer": {viewer, http.StatusForbidden}} {
		got := p.do("GET", here+"/containers/panel/logs?tail=10", nil, tc.as)
		if got.Code != tc.status || strings.Contains(got.Body.String(), "login.success") != (tc.status == http.StatusOK) {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
}

// A build can write a password. The log of a release has the same rule.
func TestWhoReadsWhatABuildSays(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Add(docker.Container{Name: "opendeploy-build-abc-builder", OfBuild: true, State: docker.StateExited})
	p.engine.LogLines = []docker.LogLine{{Time: time.Now(), Stream: "stdout", Text: "NPM_TOKEN=secret"}}
	for name, tc := range map[string]struct {
		as     *caller
		status int
	}{"an administrator": {admin, http.StatusOK}, "an operator": {operator, http.StatusOK}, "a viewer": {viewer, http.StatusForbidden}} {
		got := p.do("GET", here+"/containers/opendeploy-build-abc-builder/logs?tail=10", nil, tc.as)
		if got.Code != tc.status || strings.Contains(got.Body.String(), "NPM_TOKEN") != (tc.status == http.StatusOK) {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
}

// It says the addresses that the visitors of every application open.
func TestWhoReadsTheLogOfTheProxy(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Add(docker.Container{Name: docker.ProxyName, State: docker.StateExited})
	p.engine.LogLines = []docker.LogLine{{Time: time.Now(), Stream: "stderr", Text: "/reset?token=secret"}}
	for name, tc := range map[string]struct {
		as     *caller
		status int
	}{"an administrator": {admin, http.StatusOK}, "an operator": {operator, http.StatusOK}, "a viewer": {viewer, http.StatusForbidden}} {
		got := p.do("GET", here+"/containers/"+docker.ProxyName+"/logs?tail=10", nil, tc.as)
		if got.Code != tc.status || strings.Contains(got.Body.String(), "token=secret") != (tc.status == http.StatusOK) {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
}
