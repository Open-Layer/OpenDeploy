package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

const siteFile = `services: {web: {image: "nginx:${TAG:-1}", ports: ["${PORT:-8080}:80"], environment: {PASSWORD: "${PASSWORD:?}"}}}
x-opendeploy:
  title: My site
  website: https://example.com
  description: { en: A site., es: Un sitio. }
  after: { en: The key is ` + stackSecret + `., es: La clave es ` + stackSecret + `. }
  variables:
    PORT: { type: port, opens: http }
    PASSWORD: { type: password, generate: 32, label: { en: Password, es: Contraseña } }
`

func TestTemplates(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)

	var created TemplateDetail
	got := p.do("POST", "/templates", TemplateDraft{File: siteFile}, admin)
	got.decode(t, &created)
	if got.Code != http.StatusCreated || created.Name != "My site" || !created.Custom || created.UpdatedAt == nil || len(created.Questions) != 3 {
		t.Fatalf("create: %d %s", got.Code, got.Body)
	}
	want := TemplateQuestion{Name: "PASSWORD", Label: TemplateText{EN: "Password", ES: "Contraseña"}, Type: "password", Required: true, Generate: 32}
	if q := created.Questions[1]; q.Name != want.Name || q.Label != want.Label || q.Type != want.Type || !q.Required || q.Generate != 32 || q.Choices == nil {
		t.Errorf("a question: %+v", q)
	}
	path := "/templates/" + created.ID

	// Everybody sees the names, and only who can see secrets sees the file.
	for name, as := range map[string]*caller{"admin": admin, "operator": operator, "viewer": viewer} {
		list := p.do("GET", "/templates", nil, as)
		var all []TemplateSummary
		list.decode(t, &all)
		at := slices.IndexFunc(all, func(s TemplateSummary) bool { return s.ID == created.ID })
		if list.Code != http.StatusOK || at < 0 || all[at].Description.ES != "Un sitio." || strings.Contains(list.Body.String(), stackSecret) {
			t.Errorf("the list of the %s: %d %s", name, list.Code, list.Body)
		}
		if at := slices.IndexFunc(all, func(s TemplateSummary) bool { return s.ID == "wordpress" }); at < 0 || all[at].Custom || all[at].UpdatedAt != nil {
			t.Errorf("the list of the %s has no template of the project: %s", name, list.Body)
		}
	}
	var detail TemplateDetail
	got = p.do("GET", path, nil, operator)
	got.decode(t, &detail)
	if got.Code != http.StatusOK || detail.File != siteFile {
		t.Errorf("an operator reads it: %d %s", got.Code, got.Body)
	}
	for _, id := range []string{created.ID, "wordpress"} {
		if refused := p.do("GET", "/templates/"+id, nil, viewer); refused.Code != http.StatusForbidden {
			t.Errorf("a viewer read the file of %s: %d %s", id, refused.Code, refused.Body)
		}
	}

	// Only an administrator changes them, and nobody the ones of the project.
	for name, as := range map[string]*caller{"operator": operator, "viewer": viewer} {
		for _, refused := range []answer{
			p.do("POST", "/templates", TemplateDraft{File: siteFile}, as), p.do("PUT", path, TemplateDraft{File: siteFile}, as), p.do("DELETE", path, nil, as),
		} {
			if refused.Code != http.StatusForbidden {
				t.Errorf("the %s changed a template: %d %s", name, refused.Code, refused.Body)
			}
		}
	}
	for _, refused := range []answer{p.do("PUT", "/templates/wordpress", TemplateDraft{File: siteFile}, admin), p.do("DELETE", "/templates/wordpress", nil, admin)} {
		if refused.Code != http.StatusConflict || refused.code(t) != "template.read_only" {
			t.Errorf("a template of the project changed: %d %s", refused.Code, refused.Body)
		}
	}
	wrong := p.do("POST", "/templates", TemplateDraft{Name: "x", File: "services: {web: {build: .}}"}, admin)
	var problem spec.Problem
	wrong.decode(t, &problem)
	if wrong.Code != http.StatusUnprocessableEntity || problem.Code != "stack.invalid_file" || len(problem.Errors) != 1 || problem.Errors[0].Field != "services.web.build" {
		t.Errorf("a file that is not valid: %d %s", wrong.Code, wrong.Body)
	}

	// Installing it is creating a stack, which says what its file says.
	p.engine.Set(func(f *fakeEngine) { f.Pulled = []string{"nginx:1"} })
	installed := p.do("POST", here+"/stacks", NewStack{StackDraft: StackDraft{Name: "site", File: detail.File, Variables: "PASSWORD=x\nPORT=9000\n"}}, operator)
	if installed.Code != http.StatusAccepted {
		t.Fatalf("install: %d %s", installed.Code, installed.Body)
	}
	about := p.settled("site", operator).About
	if about == nil || about.Title != "My site" || about.Website != "https://example.com" || !strings.Contains(about.After.EN, stackSecret) || !slices.Equal(about.Pages, []StackWebPage{{Scheme: "http", Port: 9000}}) {
		t.Errorf("the stack says %+v", about)
	}
	if hidden := p.settled("site", viewer).About; hidden == nil || hidden.After != (TemplateText{}) || len(hidden.Pages) != 1 {
		t.Errorf("a viewer sees %+v", hidden)
	}

	// Another template with the same name does not change what is installed.
	if got := p.do("PUT", path, TemplateDraft{Name: "Site", File: shopFile}, admin); got.Code != http.StatusOK {
		t.Errorf("update: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", path, nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", got.Code, got.Body)
	}
	if gone := p.do("GET", path, nil, operator); gone.Code != http.StatusNotFound || gone.code(t) != "template.not_found" {
		t.Errorf("after deleting it: %d %s", gone.Code, gone.Body)
	}
	if source := p.source("site", operator); source.Last.File != siteFile {
		t.Errorf("the stack has another file: %s", source.Last.File)
	}
	if plain := p.do("PUT", here+"/stacks/site", StackUpdate{File: "services: {web: {image: 'nginx:1'}}"}, operator); plain.Code != http.StatusAccepted {
		t.Fatalf("update of the stack: %d %s", plain.Code, plain.Body)
	}
	if about := p.settled("site", operator).About; about != nil {
		t.Errorf("a stack without the block says %+v", about)
	}

	logs := p.logs.String()
	for _, event := range []string{`event=template.create user=root@example.com template="My site"`, "event=template.update user=root@example.com template=Site", "event=template.delete"} {
		if !strings.Contains(logs, event) {
			t.Errorf("the log has no %q: %s", event, logs)
		}
	}
	if strings.Contains(logs, stackSecret) {
		t.Errorf("the log has the text of a template: %s", logs)
	}
}
