package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func TestUpdates(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Pulled = []string{"nginx:1"}
	p.engine.StoredImages = []docker.Image{{ImageSummary: docker.ImageSummary{ID: "a", Tags: []string{"nginx:1"}, Digests: []string{"nginx@d1"}}}}
	p.engine.Newest = map[string][]string{"nginx:1": {"d2"}}
	web := p.engine.Add(docker.Container{Name: "web", ImageID: "a", Spec: docker.ContainerSpec{Image: "nginx:1", Env: []docker.EnvVar{{Name: "A", Value: "1"}}}})
	p.engine.Add(docker.Container{Name: "power", ImageID: "a", HostAccess: []string{"privileged"}, Spec: docker.ContainerSpec{Image: "nginx:1", Privileged: true}})

	var list []ImageUpdate
	p.do("GET", here+"/updates", nil, viewer).decode(t, &list)
	if len(list) != 1 || list[0].State != "waiting" || list[0].CheckedAt != nil || list[0].Containers[0].Outdated {
		t.Errorf("before a check: %+v", list)
	}
	if got := p.do("POST", here+"/updates/check", nil, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer: %d", got.Code)
	}
	got := p.do("POST", here+"/updates/check", nil, operator)
	got.decode(t, &list)
	if got.Code != http.StatusOK || len(list) != 1 || list[0].State != "outdated" || list[0].Image != "nginx:1" || list[0].CheckedAt == nil || len(list[0].Containers) != 2 || !list[0].Containers[0].Outdated {
		t.Errorf("a check: %d %+v", got.Code, list)
	}

	// The page of a container asks only about its image.
	if got := p.do("POST", here+"/updates/check?container=web", nil, operator); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"image":"nginx:1"`) {
		t.Errorf("one container: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/updates/check?stack=shop", nil, operator); got.Code != http.StatusOK || strings.TrimSpace(got.Body.String()) != "[]" {
		t.Errorf("a stack without images: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/updates/check?container=nothing", nil, operator); got.Code != http.StatusNotFound || got.code(t) != "container.not_found" {
		t.Errorf("a container that is not there: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/updates/check?container=web", nil, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer checked a container: %d", got.Code)
	}

	if got := p.do("POST", here+"/containers/web/renew", nil, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer renewed it: %d", got.Code)
	}
	if got := p.do("POST", here+"/containers/web/renew", nil, operator); got.Code != http.StatusOK {
		t.Fatalf("renew: %d %s", got.Code, got.Body)
	}
	change := p.engine.LastChange()
	if change.Method != "ReplaceContainer" || change.Target != web.ID {
		t.Errorf("%+v", change)
	}
	if got := p.do("POST", here+"/containers/nothing/renew", nil, operator); got.code(t) != "container.not_found" {
		t.Errorf("nothing: %s", got.Body)
	}
}

func TestRenewStack(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Pulled = []string{"nginx:1"}
	created := p.do("POST", here+"/stacks", map[string]any{"name": "shop", "file": "services: {web: {image: 'nginx:1'}}"}, admin)
	if created.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	p.settled("shop", admin)
	if got := p.do("POST", here+"/stacks/shop/renew", nil, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer: %d", got.Code)
	}
	if got := p.do("POST", here+"/stacks/nothing/renew", nil, admin); got.code(t) != "stack.not_found" {
		t.Errorf("nothing: %s", got.Body)
	}
	if got := p.do("POST", here+"/stacks/shop/renew", nil, admin); got.Code != http.StatusAccepted {
		t.Fatalf("renew: %d %s", got.Code, got.Body)
	}
	p.settled("shop", admin)
	pulls := 0
	p.engine.Set(func(f *fakeEngine) {
		for _, c := range f.Changes {
			if c.Method == "PullImage" && strings.HasPrefix(c.Target, "nginx") {
				pulls++
			}
		}
	})
	if pulls != 1 {
		t.Errorf("%d downloads", pulls)
	}
	// A container of the stack changes with it.
	list, _ := p.engine.Containers(t.Context())
	if got := p.do("POST", here+"/containers/"+list[0].ID+"/renew", nil, admin); got.code(t) != "container.in_stack" {
		t.Errorf("a container of the stack: %s", got.Body)
	}
}
