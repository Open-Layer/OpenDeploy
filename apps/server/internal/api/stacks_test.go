package api

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

const (
	stackSecret = "hunter3-hunter3"
	shopFile    = "services:\n  db: {image: postgres:17, environment: {PASSWORD: \"${PASSWORD}\"}, volumes: [data:/data]}\n  web: {image: nginx:1, depends_on: [db]}\nvolumes: {data: }\n"
)

// settled waits until the deployment of a stack ends.
func (p *panel) settled(name string, as *caller) StackDetail {
	p.t.Helper()
	for range 200 {
		var s StackDetail
		got := p.do("GET", here+"/stacks/"+name, nil, as)
		got.decode(p.t, &s)
		if got.Code != http.StatusOK {
			p.t.Fatalf("the stack %s: %d %s", name, got.Code, got.Body)
		}
		if s.State != "deploying" {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.t.Fatalf("the deployment of %s did not end", name)
	return StackDetail{}
}

func (p *panel) source(name string, as *caller) StackSource {
	p.t.Helper()
	var out StackSource
	p.do("GET", here+"/stacks/"+name+"/source", nil, as).decode(p.t, &out)
	return out
}

func TestStacks(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Set(func(f *fakeEngine) {
		f.Pulled = []string{"nginx:1"}
		f.PullProgress = []docker.PullProgress{{Layer: "a", Step: docker.PullDownloading, Current: 5, Total: 10}, {Layer: "a", Step: docker.PullDone}}
		f.StoredVolumes = []docker.Volume{{Name: "shop_data", Project: "shop"}, {Name: "other"}}
		f.StoredNetworks = []docker.Network{{Name: "shop_default", Project: "shop"}, {Name: "bridge"}}
	})
	draft := StackDraft{Name: "shop", File: shopFile, Variables: "PASSWORD=" + stackSecret + "\n"}

	var check StackCheck
	got := p.do("POST", here+"/stacks/check", draft, operator)
	got.decode(t, &check)
	if got.Code != http.StatusOK || len(check.Services) != 2 || !reflect.DeepEqual(check.Services[1], StackCheckService{Name: "web", Image: "nginx:1", Replicas: 1, Ports: []uint16{}}) ||
		!slices.Equal(check.Missing, []string{"postgres:17"}) || len(check.Unset) != 0 {
		t.Fatalf("check: %d %s", got.Code, got.Body)
	}
	if list := p.do("GET", here+"/stacks", nil, viewer); list.Body.String() != "[]\n" && list.Body.String() != "[]" {
		t.Errorf("the check stored something: %s", list.Body)
	}

	// The answer comes before the deployment ends.
	gate := make(chan struct{})
	p.engine.Set(func(f *fakeEngine) { f.StackGate = gate })
	var created StackDetail
	got = p.do("POST", here+"/stacks", NewStack{StackDraft: draft}, operator)
	got.decode(t, &created)
	if got.Code != http.StatusAccepted || !created.Managed || created.State != "deploying" || created.Deployment == nil || created.Deployment.FinishedAt != nil || len(created.Deployment.Services) != 2 {
		t.Fatalf("create: %d %s", got.Code, got.Body)
	}
	for name, busy := range map[string]answer{
		"update":  p.do("PUT", here+"/stacks/shop", StackUpdate{File: shopFile}, operator),
		"restart": p.do("POST", here+"/stacks/shop/restart", nil, operator),
		"delete":  p.do("DELETE", here+"/stacks/shop", nil, operator),
	} {
		if busy.Code != http.StatusConflict || busy.code(t) != "stack.busy" {
			t.Errorf("%s while it is deployed: %d %s", name, busy.Code, busy.Body)
		}
	}
	close(gate)
	// Whoever follows it sees the end, also a viewer.
	followed := p.do("GET", here+"/stacks/shop/progress", nil, viewer).Body.String()
	if !strings.Contains(followed, `"state":"deployed"`) || !strings.Contains(followed, `{"service":"web","step":"created","current":0,"total":0}`) || !strings.HasSuffix(followed, "event: end\ndata: {}\n\n") {
		t.Errorf("progress: %s", followed)
	}

	shop := p.settled("shop", viewer)
	if shop.State != "deployed" || shop.Containers != 2 || shop.Running != 2 || shop.DeployedAt == nil || len(shop.Members) != 2 || shop.Deployment.Problem != nil ||
		!slices.Equal(shop.Volumes, []string{"shop_data"}) || !slices.Equal(shop.Networks, []string{"shop_default"}) {
		t.Errorf("the stack: %+v", shop)
	}
	var list []StackSummary
	p.do("GET", here+"/stacks", nil, viewer).decode(t, &list)
	if len(list) != 1 || list[0].Name != "shop" || list[0].State != "deployed" || list[0].Running != 2 {
		t.Errorf("the list: %+v", list)
	}

	// A change that fails: the text of the person stays, and the deployed one
	// too.
	p.engine.Set(func(f *fakeEngine) {
		f.StackGate = nil
		f.ChangeErr = &docker.ServiceError{Service: "db", Restored: true, Reason: &docker.StartError{ExitCode: 3, Output: "the password is " + stackSecret}}
	})
	second := strings.Replace(shopFile, "nginx:1", "nginx:2", 1)
	p.engine.Set(func(f *fakeEngine) { f.Pulled = append(f.Pulled, "nginx:2") })
	if got := p.do("PUT", here+"/stacks/shop", StackUpdate{File: second, Variables: draft.Variables}, operator); got.Code != http.StatusAccepted {
		t.Fatalf("update: %d %s", got.Code, got.Body)
	}
	failed := p.settled("shop", operator)
	if problem := failed.Deployment.Problem; failed.State != "failed" || problem == nil || problem.Code != "stack.start_failed" || problem.Field != "services.db" || !problem.Restored ||
		problem.Detail != "exit code 3\nthe password is "+stackSecret {
		t.Errorf("a change that fails: %+v", failed.Deployment)
	}
	if hidden := p.settled("shop", viewer); hidden.Deployment.Problem == nil || hidden.Deployment.Problem.Detail != "" {
		t.Errorf("a viewer sees %+v", hidden.Deployment.Problem)
	}
	if source := p.source("shop", operator); source.Last.File != second || source.Deployed == nil || source.Deployed.File != shopFile || source.Previous != nil {
		t.Errorf("the texts after a failure: %+v", source)
	}

	p.engine.Set(func(f *fakeEngine) { f.ChangeErr = nil })
	p.do("PUT", here+"/stacks/shop", StackUpdate{File: second, Variables: draft.Variables, Pull: true, Recreate: true}, operator)
	p.settled("shop", operator)
	if source := p.source("shop", operator); source.Deployed.File != second || source.Previous == nil || source.Previous.File != shopFile || source.Previous.Variables != draft.Variables {
		t.Errorf("the texts after a change: %+v", source)
	}
	pulled := 0
	p.engine.Set(func(f *fakeEngine) {
		for _, change := range f.Changes {
			if change.Method == "PullImage" {
				pulled++
			}
		}
	})
	// The one that was missing, and then both.
	if pulled != 3 {
		t.Errorf("%d downloads", pulled)
	}

	if refused := p.do("GET", here+"/stacks/shop/source", nil, viewer); refused.Code != http.StatusForbidden || strings.Contains(refused.Body.String(), stackSecret) {
		t.Errorf("a viewer asked for the texts: %d %s", refused.Code, refused.Body)
	}
	for _, action := range []string{"stop", "start", "restart"} {
		if got := p.do("POST", here+"/stacks/shop/"+action, nil, operator); got.Code != http.StatusNoContent {
			t.Errorf("%s: %d %s", action, got.Code, got.Body)
		}
	}

	if got := p.do("DELETE", here+"/stacks/shop", nil, operator); got.Code != http.StatusNoContent || p.engine.LastChange().Detail != false {
		t.Errorf("delete: %d %s, %+v", got.Code, got.Body, p.engine.LastChange())
	}
	for _, path := range []string{here + "/stacks/shop", here + "/stacks/shop/source", here + "/stacks/shop/progress"} {
		if gone := p.do("GET", path, nil, operator); gone.Code != http.StatusNotFound || gone.code(t) != "stack.not_found" {
			t.Errorf("%s of a deleted stack: %d %s", path, gone.Code, gone.Body)
		}
	}

	logs := p.logs.String()
	for _, event := range []string{"event=stack.create user=operator@example.com stack=shop", "event=stack.update", "event=stack.delete user=operator@example.com stack=shop volumes=false", "a stack was deployed", "code=stack.start_failed about=services.db restored=true"} {
		if !strings.Contains(logs, event) {
			t.Errorf("the log has no %q: %s", event, logs)
		}
	}
	if strings.Contains(logs, stackSecret) {
		t.Errorf("the log has a password: %s", logs)
	}
}

func TestAStackThatCannotBeDeployed(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	p.engine.Set(func(f *fakeEngine) { f.Pulled = []string{"nginx:1"} })

	for name, tc := range map[string]struct {
		draft StackDraft
		want  string
		field string
	}{
		"a field":          {StackDraft{Name: "shop", File: "services: {web: {build: .}}"}, "422 stack.invalid_file", `"field":"services.web.build","code":"needs_repository"`},
		"an unknown field": {StackDraft{Name: "shop", File: "services: {web: {image: a, gpus: all}}"}, "422 stack.invalid_file", `"field":"services.web.gpus","code":"unsupported"`},
		"not YAML":         {StackDraft{Name: "shop", File: "services: ["}, "422 stack.invalid_file", ""},
		"the variables":    {StackDraft{Name: "shop", File: "services: {web: {image: a}}", Variables: "A B C"}, "422 stack.invalid_variables", ""},
		"a name":           {StackDraft{Name: "Shop!", File: "services: {web: {image: a}}"}, "422 request.invalid", `"field":"name"`},
		"without a file":   {StackDraft{Name: "shop"}, "422 request.invalid", `"field":"file"`},
		"the server":       {StackDraft{Name: "shop", File: "services: {web: {image: 'nginx:1', privileged: true}}"}, "403 container.host_access", `"field":"services.web"`},
		"a server folder":  {StackDraft{Name: "shop", File: "services: {web: {image: 'nginx:1', volumes: ['/:/host']}}"}, "403 container.host_access", `"field":"services.web"`},
	} {
		for path, body := range map[string]any{here + "/stacks/check": tc.draft, here + "/stacks": NewStack{StackDraft: tc.draft}} {
			got := p.do("POST", path, body, operator)
			if have := itoa(int64(got.Code)) + " " + got.code(t); have != tc.want || !strings.Contains(got.Body.String(), tc.field) {
				t.Errorf("%s at %s: %s %s, want %s with %s", name, path, have, got.Body, tc.want, tc.field)
			}
		}
	}
	if got := p.do("GET", here+"/stacks/shop", nil, operator); got.Code != http.StatusNotFound {
		t.Errorf("a text that cannot be deployed was stored: %d %s", got.Code, got.Body)
	}
	// An administrator can, and knows it before.
	private := StackDraft{Name: "shop", File: "services: {web: {image: 'nginx:1', privileged: \"${ROOT:-true}\"}}"}
	var check StackCheck
	p.do("POST", here+"/stacks/check", private, admin).decode(t, &check)
	if len(check.Access) != 1 || check.Access[0].Field != "services.web" || !slices.Equal(check.Access[0].Reasons, []string{"privileged"}) {
		t.Errorf("the access: %+v", check.Access)
	}
	// The image comes again from its registry, and nobody takes its name.
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: private, Pull: true}, admin); got.Code != http.StatusAccepted {
		t.Errorf("an administrator: %d %s", got.Code, got.Body)
	}
	p.settled("shop", admin)
	var steps []string
	p.engine.Set(func(f *fakeEngine) {
		for _, change := range f.Changes {
			steps = append(steps, change.Method)
		}
	})
	if want := []string{"ReserveImages", "PullImage", "DeployStack", "ReleaseImages"}; !slices.Equal(steps, want) {
		t.Errorf("the deployment did %v, want %v", steps, want)
	}
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: private}, admin); got.Code != http.StatusConflict || got.code(t) != "stack.name_taken" {
		t.Errorf("the same name again: %d %s", got.Code, got.Body)
	}

	// The registry says no. The stack stays, to try again.
	p.engine.Set(func(f *fakeEngine) { f.ChangeErr = docker.ErrDenied })
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: StackDraft{Name: "blog", File: "services: {web: {image: 'ghcr.io/team/web:1'}}"}}, operator); got.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", got.Code, got.Body)
	}
	if blog := p.settled("blog", operator); blog.State != "failed" || blog.Deployment.Problem.Code != "registry.denied" || blog.Deployment.Problem.Field != "services.web" || blog.Deployment.Services[0].Step != "failed" || blog.DeployedAt != nil {
		t.Errorf("a download that fails: %+v", blog.Deployment)
	}
}

// The projects that Docker Compose created without the panel.
func TestAProjectOfSomebodyElse(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	p.engine.Set(func(f *fakeEngine) { f.Pulled = []string{"nginx:1"} })
	p.engine.Add(docker.Container{Name: "blog-web-1", Project: "blog", Service: "web", Spec: docker.ContainerSpec{Image: "nginx:1"}})
	p.engine.Add(docker.Container{Name: "blog-old-1", Project: "blog", Service: "old", Spec: docker.ContainerSpec{Image: "nginx:1"}})
	p.engine.Add(docker.Container{Name: "panel", Project: "opendeploy", Service: "opendeploy", Self: true})

	var list []StackSummary
	p.do("GET", here+"/stacks", nil, operator).decode(t, &list)
	if len(list) != 2 || list[0].Name != "blog" || list[0].Managed || list[0].Containers != 2 || list[0].State != "" || list[0].Self || !list[1].Self {
		t.Fatalf("the list: %+v", list)
	}
	var blog StackDetail
	p.do("GET", here+"/stacks/blog", nil, operator).decode(t, &blog)
	if blog.Managed || blog.Deployment != nil || len(blog.Members) != 2 || blog.UpdatedAt != nil {
		t.Errorf("the project: %+v", blog)
	}
	if got := p.do("POST", here+"/stacks/blog/stop", nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("stop: %d %s", got.Code, got.Body)
	}
	for name, got := range map[string]answer{
		"its text": p.do("GET", here+"/stacks/blog/source", nil, operator), "a change": p.do("PUT", here+"/stacks/blog", StackUpdate{File: "services: {web: {image: 'nginx:1'}}"}, operator),
		"delete": p.do("DELETE", here+"/stacks/blog?volumes=true", nil, operator), "progress": p.do("GET", here+"/stacks/blog/progress", nil, operator),
	} {
		if got.Code != http.StatusConflict || got.code(t) != "stack.not_managed" {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
	// Its containers can change one by one, as before.
	inside := func(id string) ContainerDetail {
		t.Helper()
		var c ContainerDetail
		p.do("GET", here+"/containers/"+id, nil, operator).decode(t, &c)
		return c
	}
	change := ContainerConfig{Name: "blog-web-1", Image: "nginx:1", User: "nobody"}
	if inside("blog-web-1").InStack {
		t.Error("the panel says that it has the stack")
	}
	if got := p.do("PUT", here+"/containers/blog-web-1", change, operator); got.Code != http.StatusOK {
		t.Errorf("change a container: %d %s", got.Code, got.Body)
	}

	// Nobody takes its containers without knowing it.
	draft := StackDraft{Name: "blog", File: "services: {web: {image: 'nginx:1'}}"}
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: draft}, operator); got.Code != http.StatusConflict || got.code(t) != "stack.exists_outside" {
		t.Errorf("a stack with its name: %d %s", got.Code, got.Body)
	}
	var check StackCheck
	p.do("POST", here+"/stacks/check", draft, operator).decode(t, &check)
	if !slices.Equal(check.Removed, []string{"old"}) {
		t.Errorf("check: %+v", check)
	}
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: draft, Import: true}, operator); got.Code != http.StatusAccepted {
		t.Fatalf("import: %d %s", got.Code, got.Body)
	}
	if blog := p.settled("blog", operator); !blog.Managed || blog.State != "deployed" || blog.Containers != 1 {
		t.Errorf("the stack: %+v", blog)
	}
	// From here on, its containers change with it.
	if !inside("blog-web-1").InStack {
		t.Error("the panel does not say that it has the stack")
	}
	if got := p.do("PUT", here+"/containers/blog-web-1", change, operator); got.Code != http.StatusConflict || got.code(t) != "container.in_stack" {
		t.Errorf("change a container of a stack: %d %s", got.Code, got.Body)
	}

	// Not even an administrator changes the one of the panel.
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: StackDraft{Name: "opendeploy", File: draft.File}, Import: true}, admin); got.Code != http.StatusConflict || got.code(t) != "container.is_panel" {
		t.Errorf("import the panel: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/stacks/opendeploy/stop", nil, admin); got.Code != http.StatusConflict || got.code(t) != "container.is_panel" {
		t.Errorf("stop the panel: %d %s", got.Code, got.Body)
	}
}

func TestExplainStack(t *testing.T) {
	inService := func(err error) error { return &docker.ServiceError{Service: "web", Reason: err} }
	of := func(kind string, err error) error {
		return &docker.ResourceError{Kind: kind, Name: "x", UsedBy: []string{"a", "b"}, Reason: err}
	}
	for want, err := range map[string]error{
		"409 stack.busy ": docker.ErrBusy, "409 container.busy services.web": inService(docker.ErrBusy),
		"404 stack.not_found ": docker.ErrNotFound, "409 container.is_panel ": docker.ErrSelf,
		"503 engine.unavailable ":                    docker.ErrUnavailable,
		"403 container.host_access services.web":     inService(&docker.HostAccessError{Reasons: []string{"privileged"}}),
		"404 image.missing services.web":             inService(docker.ErrImageMissing),
		"409 container.name_taken services.web":      inService(docker.ErrNameTaken),
		"409 container.port_taken services.web":      inService(docker.ErrPortTaken),
		"409 stack.start_failed services.web":        inService(&docker.StartError{ExitCode: 1}),
		"409 stack.unhealthy services.db":            inService(&docker.DependencyError{Service: "db", Problem: docker.DependencyUnhealthy}),
		"409 stack.stopped services.db":              inService(&docker.DependencyError{Service: "db", Problem: docker.DependencyStopped}),
		"409 stack.no_healthcheck services.db":       inService(&docker.DependencyError{Service: "db", Problem: docker.DependencyNoHealthCheck}),
		"409 stack.timeout services.db":              inService(&docker.DependencyError{Service: "db", Problem: docker.DependencySlow}),
		"500 container.rollback_failed services.web": inService(&docker.RollbackError{Reason: &docker.StartError{}, Container: "c"}),
		"409 stack.resource_used networks.x":         of(docker.ResourceNetwork, docker.ErrResourceUsed),
		"409 stack.resource_changed volumes.x":       of(docker.ResourceVolume, docker.ErrResourceChanged),
		"409 stack.resource_missing volumes.x":       of(docker.ResourceVolume, docker.ErrResourceMissing),
		"409 volume.name_taken volumes.x":            of(docker.ResourceVolume, docker.ErrNameTaken),
		"403 container.host_access networks.x":       of(docker.ResourceNetwork, &docker.HostAccessError{Reasons: []string{"address_range"}}),
	} {
		explained := visible(t, ExplainStack(err))
		field := ""
		if len(explained.Fields) > 0 {
			field = explained.Fields[0].Field
		}
		if got := itoa(int64(explained.Status)) + " " + explained.Code + " " + field; got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
	}
	if ExplainStack(nil) != nil {
		t.Error("no error is an error")
	}
	if other := errors.New("something of the panel"); ExplainStack(other) != other {
		t.Error("an error of the panel is shown")
	}
}

func visible(t *testing.T, err error) *spec.Error {
	t.Helper()
	var out *spec.Error
	if !errors.As(err, &out) {
		t.Fatalf("%v is not an error that the client sees", err)
	}
	return out
}

// Whoever cannot give a container access to the server cannot make one that
// has it go, by itself or with its stack.
func TestDeletingWhatHasAccessToTheServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	p.engine.Set(func(f *fakeEngine) { f.Pulled = []string{"nginx:1"} })
	access := []string{docker.HostPaths}
	p.engine.Add(docker.Container{Name: "agent", HostAccess: access, State: docker.StateRunning})
	p.engine.Add(docker.Container{Name: "once", HostAccess: access, AutoRemove: true, State: docker.StateRunning})
	p.engine.Add(docker.Container{Name: "blog-web-1", Project: "blog", Service: "web", Spec: docker.ContainerSpec{Image: "nginx:1"}})
	p.engine.Add(docker.Container{Name: "blog-backup-1", Project: "blog", Service: "backup", HostAccess: access})
	refused := func(what string, got answer) {
		t.Helper()
		if got.Code != http.StatusForbidden || got.code(t) != "container.host_access" {
			t.Errorf("%s: %d %s", what, got.Code, got.Body)
		}
	}

	refused("delete a container", p.do("DELETE", here+"/containers/agent?force=true&volumes=true", nil, operator))
	refused("stop one that Docker deletes then", p.do("POST", here+"/containers/once/stop", nil, operator))
	refused("kill it", p.do("POST", here+"/containers/once/kill", nil, operator))
	draft := StackDraft{Name: "blog", File: "services: {web: {image: 'nginx:1'}}"}
	refused("review a file without the service", p.do("POST", here+"/stacks/check", draft, operator))
	got := p.do("POST", here+"/stacks", NewStack{StackDraft: draft, Import: true}, operator)
	refused("deploy it", got)
	if !strings.Contains(got.Body.String(), "services.backup") {
		t.Errorf("the answer does not say which service: %s", got.Body)
	}
	if last := p.engine.LastChange(); last.Method != "" {
		t.Errorf("a refused change reached Docker: %+v", last)
	}

	// An administrator does all of it.
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: draft, Import: true}, admin); got.Code != http.StatusAccepted {
		t.Fatalf("deploy it, by an administrator: %d %s", got.Code, got.Body)
	}
	p.settled("blog", admin)
	p.engine.Add(docker.Container{Name: "blog-agent-1", Project: "blog", Service: "agent", HostAccess: access})
	refused("delete the stack", p.do("DELETE", here+"/stacks/blog?volumes=true", nil, operator))
	if got := p.do("GET", here+"/stacks/blog/source", nil, operator); got.Code != http.StatusOK {
		t.Errorf("the stack is not there after that: %d %s", got.Code, got.Body)
	}
	for _, request := range [][2]string{
		{"DELETE", here + "/stacks/blog"}, {"POST", here + "/containers/once/stop"}, {"DELETE", here + "/containers/once"}, {"DELETE", here + "/containers/agent?force=true"},
	} {
		if got := p.do(request[0], request[1], nil, admin); got.Code != http.StatusNoContent {
			t.Errorf("%s %s, by an administrator: %d %s", request[0], request[1], got.Code, got.Body)
		}
	}
}

func TestTheCheckOfAStackSaysThePortsOfItsContainers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	for ports, want := range map[string][]uint16{
		"ports: [\"8080:80\", \"443\"]":                         {80, 443},
		"expose: [\"3000\", \"9000/udp\"]":                      {3000},
		"ports: [\"8080:80\", \"53:53/udp\"], expose: [80, 81]": {80, 81},
		"expose: [\"8000-8002\"]":                               {8000, 8001, 8002},
		"restart: always":                                       {},
	} {
		var check StackCheck
		got := p.do("POST", here+"/stacks/check", StackDraft{Name: "shop", File: "services:\n  web: {image: nginx:1, " + ports + "}\n"}, admin)
		got.decode(t, &check)
		if got.Code != http.StatusOK || len(check.Services) != 1 || check.Services[0].Ports == nil || !slices.Equal(check.Services[0].Ports, want) {
			t.Errorf("%s: %d %s, want %v", ports, got.Code, got.Body, want)
		}
	}
}

func TestTheCheckOfAStackSaysWhoUsesItsPorts(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.Pulled = []string{"mariadb:13"}
	port := func(number uint16, address string) []docker.PublishedPort {
		return []docker.PublishedPort{{HostPort: number, HostIP: address, ContainerPort: 3306, Protocol: "tcp"}}
	}
	p.engine.Add(docker.Container{Name: "mariadb", State: docker.StateRunning, Ports: port(3306, "127.0.0.1"), Spec: docker.ContainerSpec{Image: "mariadb:13"}})
	p.engine.Add(docker.Container{Name: "stopped", State: docker.StateExited, Spec: docker.ContainerSpec{Image: "mariadb:13", Ports: port(3307, "")}})
	p.engine.Add(docker.Container{Name: "php-db-1", Project: "php", Service: "db", State: docker.StateRunning, Ports: port(3308, ""), Spec: docker.ContainerSpec{Image: "mariadb:13"}})
	for published, want := range map[string][]StackPort{
		"3306:3306":              {{Service: "db", Port: 3306, Protocol: "tcp", Container: "mariadb"}},
		"0.0.0.0:3306:3306":      {{Service: "db", Port: 3306, Protocol: "tcp", Container: "mariadb"}},
		"192.168.1.10:3306:3306": {},
		"3306:3306/udp":          {},
		"3307:3306":              {},
		"3308:3306":              {},
		"3306":                   {},
	} {
		var check StackCheck
		got := p.do("POST", here+"/stacks/check", StackDraft{Name: "php", File: "services:\n  db:\n    image: mariadb:13\n    ports: [\"" + published + "\"]\n"}, admin)
		got.decode(t, &check)
		if got.Code != http.StatusOK || check.Ports == nil || !slices.Equal(check.Ports, want) {
			t.Errorf("%s: %d %+v, want %+v", published, got.Code, check.Ports, want)
		}
	}
}
