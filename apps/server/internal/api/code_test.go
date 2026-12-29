package api

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for name, content := range files {
		part, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, content)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// upload sends a file, as a browser does.
func (p *panel) upload(path string, file []byte, as *caller) answer {
	p.t.Helper()
	r := httptest.NewRequest("POST", BasePath+path, bytes.NewReader(file))
	r.RemoteAddr = "192.0.2.7:5555"
	r.Header.Set("Content-Type", spec.FileType)
	as.sign(r)
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	return answer{w}
}

func TestAStackOfUploadedCode(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	file := zipOf(t, map[string]string{"shop/Dockerfile": appDockerfile, "shop/web/package.json": "{}", "shop/logo": "\x89\x00"})

	if refused := p.upload(here+"/code", file, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer uploaded code: %d", refused.Code)
	}
	if wrong := p.do("POST", here+"/code", map[string]any{}, operator); wrong.Code != http.StatusUnsupportedMediaType {
		t.Errorf("JSON as a file: %d %s", wrong.Code, wrong.Body)
	}
	if wrong := p.upload(here+"/code", []byte("hello"), operator); wrong.Code != http.StatusUnprocessableEntity || wrong.code(t) != "code.format" {
		t.Errorf("a file that is not an archive: %d %s", wrong.Code, wrong.Body)
	}
	var code UploadedCode
	got := p.upload(here+"/code", file, operator)
	if got.decode(t, &code); got.Code != http.StatusCreated || code.Files != 3 || !slices.Equal(code.Paths, []string{"Dockerfile", "logo", "web/package.json"}) || !code.Dockerfile || !slices.Equal(code.Ports, []int{8080}) || !slices.Equal(code.Folders, []string{"web"}) {
		t.Fatalf("the upload: %d %s", got.Code, got.Body)
	}
	var web UploadedCode
	if p.do("GET", here+"/code/"+code.Hash+"?folder=web", nil, operator).decode(t, &web); web.Dockerfile || web.Language != "node" || web.Hash != code.Hash {
		t.Errorf("a folder: %+v", web)
	}
	if refused := p.do("GET", here+"/code/"+code.Hash, nil, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer looked at the code: %d", refused.Code)
	}

	draft := StackDraft{Name: "shop", File: appCompose, Repository: &StackRepositoryChoice{Code: code.Hash, Message: "First"}}
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: draft}, operator); got.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", got.Code, got.Body)
	}
	shop := p.settled("shop", viewer)
	if shop.State != "deployed" || shop.Repository == nil || shop.Repository.Kind != "upload" || shop.Repository.Path != "" || shop.Repository.Automatic || shop.Release.Commit.Hash != code.Hash || shop.Release.Commit.Message != "First" {
		t.Fatalf("the stack: %+v", shop)
	}
	if got := p.do("PUT", here+"/stacks/shop/webhook", StackWebhookChange{Enabled: true, Address: "https://panel.example.com"}, admin); got.code(t) != "stack.no_repository" {
		t.Errorf("a webhook: %d %s", got.Code, got.Body)
	}

	// The code file by file, from the one that is there.
	change := CodeChange{Base: code.Hash, Remove: []string{"web", "Dockerfile"}, Files: []CodeFile{
		{Path: "requirements.txt", Content: "flask"}, {Path: "icon", Content: base64.StdEncoding.EncodeToString([]byte{0xff, 0}), Base64: true}}}
	var changed UploadedCode
	got = p.do("POST", here+"/code/files", change, operator)
	if got.decode(t, &changed); got.Code != http.StatusCreated || changed.Hash == code.Hash || !slices.Equal(changed.Paths, []string{"icon", "logo", "requirements.txt"}) || changed.Language != "python" {
		t.Fatalf("the change: %d %s", got.Code, got.Body)
	}
	for path, want := range map[string]CodeContent{"requirements.txt": {Path: "requirements.txt", Content: "flask"}, "icon": {Path: "icon", Content: "/wA=", Base64: true}} {
		var file CodeContent
		if got := p.do("GET", here+"/code/"+changed.Hash+"/file?path="+path, nil, operator); got.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, got.Code, got.Body)
		} else if got.decode(t, &file); file != want {
			t.Errorf("%s: %+v", path, file)
		}
	}
	for want, try := range map[string]answer{
		"code.gone":       p.do("GET", here+"/code/"+strings.Repeat("0", 64), nil, operator),
		"code.no_file":    p.do("GET", here+"/code/"+code.Hash+"/file?path=nothing", nil, operator),
		"code.path":       p.do("POST", here+"/code/files", CodeChange{Files: []CodeFile{{Path: "../a"}}}, operator),
		"request.invalid": p.do("POST", here+"/code/files", CodeChange{Files: []CodeFile{{Path: "a", Content: "?", Base64: true}}}, operator),
	} {
		if try.code(t) != want {
			t.Errorf("%s: %d %s", want, try.Code, try.Body)
		}
	}
	found := p.audit(admin, "?area=code")
	if !slices.ContainsFunc(found, func(e AuditEntry) bool { return e.Action == "code.upload" && e.User == "operator@example.com" }) {
		t.Errorf("the audit log does not have the upload: %+v", found)
	}
}

func TestAnAgentDeploysItsCode(t *testing.T) {
	p := newPanel(t)
	a := p.agent(p.setup(), "builder", "operator", 0)
	hash := func(text string) string {
		var code UploadedCode
		if err := json.Unmarshal([]byte(text), &code); err != nil || len(code.Hash) != 64 {
			t.Fatalf("%v: %s", err, text)
		}
		return code.Hash
	}
	first := hash(a.done("write_code", map[string]any{"files": []any{map[string]any{"path": "Dockerfile", "content": appDockerfile}, map[string]any{"path": "main.py", "content": "print(1)"}}}))
	a.done("create_stack", map[string]any{"name": "shop", "file": appCompose, "repository": map[string]any{"code": first, "message": "The first one"}})
	if text := a.done("wait_for_deployment", map[string]any{"name": "shop"}); !strings.Contains(text, `"state":"deployed"`) {
		t.Fatalf("wait: %s", text)
	}
	second := hash(a.done("write_code", map[string]any{"base": first, "files": []any{map[string]any{"path": "main.py", "content": "print(2)"}}}))
	if text := a.done("read_code", map[string]any{"hash": second, "path": "main.py"}); !strings.Contains(text, "print(2)") {
		t.Errorf("read: %s", text)
	}
	if text := a.done("look_at_code", map[string]any{"hash": second}); !strings.Contains(text, `"main.py"`) {
		t.Errorf("look: %s", text)
	}
	a.done("update_stack", map[string]any{"name": "shop", "file": appCompose, "repository": map[string]any{"code": second, "message": "Counts to two"}})
	a.done("wait_for_deployment", map[string]any{"name": "shop"})
	if text := a.done("list_releases", map[string]any{"name": "shop"}); !strings.Contains(text, first) || !strings.Contains(text, second) || !strings.Contains(text, "Counts to two") || strings.Contains(text, `"failed"`) {
		t.Errorf("the releases: %s", text)
	}
}
