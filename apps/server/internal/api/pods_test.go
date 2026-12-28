package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func TestPods(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)

	if refused := p.do("GET", here+"/pods", nil, viewer); refused.Code != http.StatusConflict || refused.code(t) != "pod.not_supported" {
		t.Errorf("the pods of Docker: %d %s", refused.Code, refused.Body)
	}

	p.engine.Set(func(f *dockertest.Fake) {
		f.InfoValue.Podman = true
		f.StoredPods = []docker.Pod{
			{ID: "a0d", Name: "shop", State: "running", Networks: []string{"podman"}, Containers: []docker.PodContainer{{ID: "c0ffee", Name: "shop-web", State: "running"}}},
			{ID: "b0d", Name: "agent", State: "exited", Containers: []docker.PodContainer{{ID: "decade", Name: "agent-1", State: "exited"}}},
			{ID: "f0d", Name: "panel", State: "running", Self: true},
		}
	})
	p.engine.Add(docker.Container{ID: "decade", Name: "agent-1", HostAccess: []string{docker.HostPaths}})

	var pods []Pod
	got := p.do("GET", here+"/pods", nil, viewer)
	got.decode(t, &pods)
	if got.Code != http.StatusOK || len(pods) != 3 || pods[0].Name != "shop" || pods[0].Containers[0].Name != "shop-web" || pods[1].Networks == nil || pods[1].Ports == nil {
		t.Fatalf("list: %d %s", got.Code, got.Body)
	}
	for _, test := range []struct {
		name         string
		method, path string
		as           *caller
		status       int
		code         string
	}{
		{"a pod that is not there", "GET", "/pods/none", viewer, http.StatusNotFound, "pod.not_found"},
		{"a viewer starts one", "POST", "/pods/shop/start", viewer, http.StatusForbidden, "auth.forbidden"},
		{"the one of the panel", "POST", "/pods/panel/stop", admin, http.StatusConflict, "container.is_panel"},
		{"one with access to the server", "DELETE", "/pods/agent", operator, http.StatusForbidden, "container.host_access"},
		{"one that runs", "DELETE", "/pods/shop", operator, http.StatusConflict, "engine.conflict"},
		{"an operator stops one", "POST", "/pods/shop/stop", operator, http.StatusNoContent, ""},
		{"an administrator deletes that one", "DELETE", "/pods/b0d?force=true", admin, http.StatusNoContent, ""},
	} {
		got := p.do(test.method, here+test.path, nil, test.as)
		if got.Code != test.status || test.code != "" && got.code(t) != test.code {
			t.Errorf("%s: %d %s", test.name, got.Code, got.Body)
		}
	}
	// The audit log has the name that people know.
	if !slices.ContainsFunc(p.audit(admin, ""), func(e AuditEntry) bool {
		return e.Action == "pods.delete" && e.Outcome == "done" && slices.Contains(e.Facts, AuditDetail{Name: "pod", Value: "agent"})
	}) {
		t.Errorf("the audit log has %+v", p.audit(admin, ""))
	}
}
