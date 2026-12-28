package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

const registrySecret = "hunter2-hunter2"

func TestRegistries(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()

	var created Registry
	got := p.do("POST", "/registries", NewRegistry{Name: "Team", Address: "https://ghcr.io", Username: "ana", Password: registrySecret}, admin)
	got.decode(t, &created)
	if got.Code != http.StatusCreated || created.ID == 0 || created.Address != "ghcr.io" || created.Username != "ana" {
		t.Fatalf("create: %d %s", got.Code, got.Body)
	}
	answers := []answer{got}

	var list []Registry
	got = p.do("GET", "/registries", nil, admin)
	got.decode(t, &list)
	if got.Code != http.StatusOK || !slices.Equal(list, []Registry{created}) {
		t.Errorf("list: %d %s", got.Code, got.Body)
	}
	answers = append(answers, got)

	path := "/registries/" + itoa(created.ID)
	got = p.do("PATCH", path, RegistryUpdate{Name: text("Ops")}, admin)
	var updated Registry
	got.decode(t, &updated)
	if got.Code != http.StatusOK || updated.Name != "Ops" || updated.Username != "ana" {
		t.Errorf("update: %d %s", got.Code, got.Body)
	}
	answers = append(answers, got, p.do("PATCH", path, RegistryUpdate{Address: text("evil.example.com")}, admin))
	if last := answers[len(answers)-1]; last.Code != http.StatusUnprocessableEntity || !strings.Contains(last.Body.String(), `"field":"password"`) {
		t.Errorf("another address without the password: %d %s", last.Code, last.Body)
	}
	if taken := p.do("POST", "/registries", NewRegistry{Name: "ops", Address: "quay.io"}, admin); taken.Code != http.StatusConflict || taken.code(t) != "registry.name_taken" {
		t.Errorf("a name that exists: %d %s", taken.Code, taken.Body)
	}

	// The check says why a registry cannot be used.
	stored := RegistryCheck{ID: created.ID, Address: "ghcr.io", Username: "ana"}
	if ok := p.do("POST", "/registries/check", stored, admin); ok.Code != http.StatusNoContent {
		t.Errorf("check: %d %s", ok.Code, ok.Body)
	}
	if sent := p.engine.LastChange(); sent.Detail != (docker.Credentials{Address: "ghcr.io", Username: "ana", Password: registrySecret}) {
		t.Errorf("Docker received %+v", sent)
	}
	for err, want := range map[error]string{
		docker.ErrDenied: "403 registry.refused", docker.ErrFailed: "502 registry.unreachable", docker.ErrUnavailable: "503 engine.unavailable",
	} {
		p.engine.Set(func(f *fakeEngine) { f.ChangeErr = err })
		failed := p.do("POST", "/registries/check", stored, admin)
		if got := itoa(int64(failed.Code)) + " " + failed.code(t); got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
		answers = append(answers, failed)
	}
	p.engine.Set(func(f *fakeEngine) { f.ChangeErr = docker.ErrDenied })
	if private := p.do("POST", "/registries/check", RegistryCheck{Address: "ghcr.io"}, admin); private.Code != http.StatusForbidden || private.code(t) != "registry.private" {
		t.Errorf("a registry that needs credentials: %d %s", private.Code, private.Body)
	}
	p.engine.Set(func(f *fakeEngine) { f.ChangeErr = nil })

	if deleted := p.do("DELETE", path, nil, admin); deleted.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", deleted.Code, deleted.Body)
	}
	if again := p.do("DELETE", path, nil, admin); again.Code != http.StatusNotFound || again.code(t) != "registry.not_found" {
		t.Errorf("delete again: %d %s", again.Code, again.Body)
	}

	// The password goes to Docker, and nowhere else.
	for _, a := range answers {
		if strings.Contains(a.Body.String(), registrySecret) {
			t.Errorf("an answer has the password: %s", a.Body)
		}
	}
	logs := p.logs.String()
	if strings.Contains(logs, registrySecret) {
		t.Errorf("the log has the password: %s", logs)
	}
	for _, event := range []string{"event=registry.create user=root@example.com registry=ghcr.io", "event=registry.update", "event=registry.delete"} {
		if !strings.Contains(logs, event) {
			t.Errorf("the log has no %q: %s", event, logs)
		}
	}
}

// An operator downloads the images of a private registry without seeing its
// credentials.
func TestADownloadUsesTheCredentialsOfItsRegistry(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	if created := p.do("POST", "/registries", NewRegistry{Name: "Team", Address: "ghcr.io", Username: "ana", Password: registrySecret}, admin); created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	if refused := p.do("GET", "/registries", nil, operator); refused.Code != http.StatusForbidden {
		t.Errorf("an operator saw the registries: %d %s", refused.Code, refused.Body)
	}

	sent := func() *docker.Credentials {
		credentials, _ := p.engine.LastChange().Detail.(*docker.Credentials)
		return credentials
	}
	got := p.do("POST", here+"/images/pull", PullRequest{Image: "ghcr.io/team/web:1"}, operator)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "event: end") || sent() == nil || sent().Password != registrySecret {
		t.Errorf("a private image: %d %s, with %+v", got.Code, got.Body, sent())
	}
	if got := p.do("POST", here+"/images/pull", PullRequest{Image: "nginx"}, operator); got.Code != http.StatusOK || sent() != nil {
		t.Errorf("a public image: %d %s, with %+v", got.Code, got.Body, sent())
	}
	if logs := p.logs.String(); strings.Contains(logs, registrySecret) || !strings.Contains(logs, "image=ghcr.io/team/web:1 credentials=true") {
		t.Errorf("the log: %s", logs)
	}
}
