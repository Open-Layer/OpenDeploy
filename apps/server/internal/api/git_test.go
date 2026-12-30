package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git/gittest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

const (
	appDockerfile = "FROM alpine:3.23\nEXPOSE 8080 53/udp\n"
	appCompose    = "services:\n  web: {build: ., ports: ['80:8080']}\n"
)

func TestGitAccounts(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	server := gittest.New(t)
	server.Commit("team/shop", "main", "First", map[string]string{"Dockerfile": appDockerfile, "package.json": "{}", "docs/a": "", ".github/a": ""})
	server.Commit("team/shop", "next", "Second", map[string]string{"compose.yml": appCompose, "requirements.txt": ""})

	if refused := p.do("POST", "/git/accounts", NewGitAccount{Name: "x", Kind: "gitea", Address: server.URL, Token: gittest.Token}, operator); refused.Code != http.StatusForbidden {
		t.Errorf("an operator added an account: %d %s", refused.Code, refused.Body)
	}
	if wrong := p.do("POST", "/git/accounts", NewGitAccount{Name: "x", Kind: "gitea", Address: server.URL, Token: "another"}, admin); wrong.Code != http.StatusBadGateway || wrong.code(t) != "git.token" {
		t.Errorf("a token that is not valid: %d %s", wrong.Code, wrong.Body)
	}
	var account GitAccount
	created := p.do("POST", "/git/accounts", NewGitAccount{Name: "Work", Kind: "gitea", Address: server.URL, Token: gittest.Token}, admin)
	if created.decode(t, &account); created.Code != http.StatusCreated || account.Login == "" || account.Unreadable {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	for _, body := range []string{created.Body.String(), p.do("GET", "/git/accounts", nil, admin).Body.String(), p.logs.String()} {
		if strings.Contains(body, gittest.Token) {
			t.Errorf("the token is in %s", body)
		}
	}
	var choices []GitAccountChoice
	list := p.do("GET", here+"/repositories/accounts", nil, operator)
	if list.decode(t, &choices); len(choices) != 1 || choices[0].Name != "Work" || strings.Contains(list.Body.String(), "login") {
		t.Errorf("what an operator can choose: %s", list.Body)
	}
	var found []Repository
	p.do("GET", here+"/repositories?account="+itoa(account.ID), nil, operator).decode(t, &found)
	if len(found) != 1 || found[0].Path != "team/shop" {
		t.Errorf("the repositories: %+v", found)
	}
	var branches []string
	p.do("GET", here+"/repositories/branches?account="+itoa(account.ID)+"&repository="+url.QueryEscape("team/shop"), nil, operator).decode(t, &branches)
	if len(branches) != 2 {
		t.Errorf("the branches: %v", branches)
	}

	var look RepositoryLook
	inspected := p.do("POST", here+"/repositories/inspect", RepositoryQuestion{Account: account.ID, Repository: "team/shop"}, operator)
	if inspected.decode(t, &look); look.Branch != "main" || !look.Dockerfile || len(look.Ports) != 1 || look.Ports[0] != 8080 || look.Language != "node" || !slices.Equal(look.Builders, []string{"railpack", "heroku"}) || look.Compose != "" || len(look.Folders) != 1 || look.Commit.Message != "First" {
		t.Errorf("the main branch: %s", inspected.Body)
	}
	inspected = p.do("POST", here+"/repositories/inspect", RepositoryQuestion{Account: account.ID, Repository: "team/shop", Branch: "next"}, operator)
	if inspected.decode(t, &look); look.Compose != "compose.yml" || look.Dockerfile || look.Language != "python" {
		t.Errorf("another branch: %s", inspected.Body)
	}
	for field, question := range map[string]RepositoryQuestion{
		"folder":     {Account: account.ID, Repository: "team/shop", Folder: "../../../user"},
		"branch":     {Account: account.ID, Repository: "team/shop", Branch: "a..b"},
		"repository": {Repository: server.URL + "/team/shop"},
	} {
		if got := p.do("POST", here+"/repositories/inspect", question, operator); got.Code != http.StatusUnprocessableEntity || !strings.Contains(got.Body.String(), `"field":"`+field+`"`) {
			t.Errorf("%s: %d %s", field, got.Code, got.Body)
		}
	}
	for _, asked := range server.Requests() {
		if strings.Contains(asked, "..") {
			t.Errorf("the panel asked for %s", asked)
		}
	}

	name := "Company"
	if got := p.do("PATCH", "/git/accounts/"+itoa(account.ID), GitAccountUpdate{Name: &name}, admin); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "Company") {
		t.Errorf("another name: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", "/git/accounts/"+itoa(account.ID), nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", got.Code, got.Body)
	}
	if got := p.do("GET", here+"/repositories?account="+itoa(account.ID), nil, operator); got.Code != http.StatusNotFound || got.code(t) != "git.no_account" {
		t.Errorf("an account that is not there: %d %s", got.Code, got.Body)
	}
}

// notice sends what Gitea sends for a push.
func (p *panel) notice(address, secret, branch, hash string) answer {
	p.t.Helper()
	body := `{"ref":"refs/heads/` + branch + `","after":"` + hash + `"}`
	sum := hmac.New(sha256.New, []byte(secret))
	sum.Write([]byte(body))
	parsed, err := url.Parse(address)
	if err != nil {
		p.t.Fatal(err)
	}
	request := httptest.NewRequest("POST", parsed.Path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Gitea-Event", "push")
	request.Header.Set("X-Gitea-Signature", hex.EncodeToString(sum.Sum(nil)))
	recorder := httptest.NewRecorder()
	p.handler.ServeHTTP(recorder, request)
	return answer{recorder}
}

func TestAStackOfARepository(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	server := gittest.New(t)
	first := server.Commit("team/shop", "main", "First", map[string]string{"Dockerfile": appDockerfile})
	var account GitAccount
	p.do("POST", "/git/accounts", NewGitAccount{Name: "Work", Kind: "gitea", Address: server.URL, Token: gittest.Token}, admin).decode(t, &account)
	draft := StackDraft{Name: "shop", File: appCompose, Variables: "PASSWORD=" + stackSecret + "\n", Repository: &StackRepositoryChoice{Account: account.ID, Path: "team/shop", Branch: "main"}}

	var check StackCheck
	got := p.do("POST", here+"/stacks/check", draft, operator)
	if got.decode(t, &check); got.Code != http.StatusOK || len(check.Services) != 1 || !check.Services[0].Built || check.Commit == nil || check.Commit.Hash != first {
		t.Fatalf("check: %d %s", got.Code, got.Body)
	}
	if refused := p.do("POST", here+"/stacks", NewStack{StackDraft: draft}, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer deployed: %d", refused.Code)
	}
	if got := p.do("POST", here+"/stacks", NewStack{StackDraft: draft}, operator); got.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", got.Code, got.Body)
	}
	shop := p.settled("shop", viewer)
	if shop.State != "deployed" || shop.Repository == nil || shop.Repository.Path != "team/shop" || shop.Repository.Automatic || shop.Release == nil || shop.Release.Number != 1 || shop.Release.Commit.Hash != first || shop.Release.User != "operator@example.com" {
		t.Fatalf("the stack: %+v", shop)
	}
	if log := p.do("GET", here+"/stacks/shop/releases/1/log", nil, operator).Body.String(); !strings.Contains(log, "building opendeploy/shop/web:1") || !strings.HasSuffix(log, "event: end\ndata: {}\n\n") {
		t.Errorf("the log: %s", log)
	}
	if refused := p.do("GET", here+"/stacks/shop/releases/1/log", nil, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer read the log: %d", refused.Code)
	}
	if missing := p.do("GET", here+"/stacks/shop/releases/7/log", nil, operator); missing.Code != http.StatusNotFound || missing.code(t) != "stack.no_release" {
		t.Errorf("a release that is not there: %d %s", missing.Code, missing.Body)
	}

	// The webhook: only its secret opens it, and only a push to the branch
	// does something.
	var hook StackWebhook
	change := StackWebhookChange{Enabled: true, Address: "https://panel.example.com"}
	for want, body := range map[string]StackWebhookChange{"webhook.other_address": change, "webhook.no_address": {Enabled: true}} {
		if got := p.do("PUT", here+"/stacks/shop/webhook", body, operator); got.code(t) != want {
			t.Errorf("an operator before an administrator chose the address: %d %s", got.Code, got.Body)
		}
	}
	if chosen := p.do("PUT", here+"/stacks/shop/webhook", change, admin); chosen.Code != http.StatusOK {
		t.Fatalf("an administrator: %d %s", chosen.Code, chosen.Body)
	}
	var off StackWebhook
	if p.do("PUT", here+"/stacks/shop/webhook", StackWebhookChange{}, operator).decode(t, &off); off.Enabled || off.Panel != change.Address {
		t.Errorf("turned off: %+v", off)
	}
	set := p.do("PUT", here+"/stacks/shop/webhook", StackWebhookChange{Enabled: true}, operator)
	if set.decode(t, &hook); set.Code != http.StatusOK || !hook.Enabled || !hook.Created || hook.Secret == "" {
		t.Fatalf("the webhook: %d %s", set.Code, set.Body)
	}
	if refused := p.do("GET", here+"/stacks/shop/webhook", nil, viewer); refused.Code != http.StatusForbidden || strings.Contains(refused.Body.String(), hook.Secret) {
		t.Errorf("a viewer read the webhook: %d %s", refused.Code, refused.Body)
	}
	second := server.Commit("team/shop", "main", "Second", map[string]string{"Dockerfile": appDockerfile})
	wrong, unknown := p.notice(hook.Address, "another", "main", second), p.notice(strings.TrimRight(hook.Address, "0123456789abcdef")+"0000", hook.Secret, "main", second)
	if wrong.Code != http.StatusNotFound || unknown.Code != http.StatusNotFound || wrong.Body.String() != unknown.Body.String() {
		t.Errorf("a wrong secret: %d %s; a wrong address: %d %s", wrong.Code, wrong.Body, unknown.Code, unknown.Body)
	}
	if other := p.notice(hook.Address, hook.Secret, "next", second); other.Code != http.StatusAccepted {
		t.Errorf("another branch: %d %s", other.Code, other.Body)
	}
	if pushed := p.notice(hook.Address, hook.Secret, "main", second); pushed.Code != http.StatusAccepted || pushed.Body.Len() != 0 {
		t.Errorf("a push: %d %s", pushed.Code, pushed.Body)
	}
	var releases []StackRelease
	for range 500 {
		p.do("GET", here+"/stacks/shop/releases", nil, viewer).decode(t, &releases)
		if len(releases) == 2 && releases[0].State != "deploying" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(releases) != 2 || releases[0].Origin != "push" || releases[0].State != "deployed" || releases[0].Commit.Hash != second {
		t.Fatalf("the releases: %+v", releases)
	}

	// Another build that somebody stops.
	gate := make(chan struct{})
	defer close(gate)
	p.engine.Set(func(f *fakeEngine) { f.BuildGate = gate })
	server.Commit("team/shop", "main", "Third", map[string]string{"Dockerfile": appDockerfile})
	for range 500 {
		if got = p.do("POST", here+"/stacks/shop/deploy", StackDeploy{}, operator); got.Code != http.StatusConflict {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Code != http.StatusAccepted {
		t.Fatalf("deploy: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/stacks/shop/cancel", nil, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer stopped it: %d", got.Code)
	}
	if got := p.do("POST", here+"/stacks/shop/cancel", nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("cancel: %d %s", got.Code, got.Body)
	}
	if stopped := p.settled("shop", operator); stopped.State != "failed" || stopped.Deployment.Problem.Code != "stack.canceled" || stopped.Release.Number != 2 {
		t.Errorf("a stopped deployment: %+v", stopped.Deployment)
	}

	for range 500 {
		if got = p.do("POST", here+"/stacks/shop/releases/1/rollback", nil, operator); got.Code != http.StatusConflict {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Code != http.StatusAccepted {
		t.Fatalf("rollback: %d %s", got.Code, got.Body)
	}
	if back := p.settled("shop", operator); back.State != "deployed" || back.Release.Origin != "rollback" || back.Release.GoesBack != 1 || back.Release.Commit.Hash != first {
		t.Errorf("going back: %+v", back.Release)
	}

	logs := p.logs.String()
	for _, event := range []string{"event=git.create", "event=stack.deploy user=operator@example.com stack=shop", "event=stack.rollback user=operator@example.com stack=shop", "event=stack.webhook", "event=stack.cancel", "somebody pushed to the branch of a stack"} {
		if !strings.Contains(logs, event) {
			t.Errorf("the log has no %q: %s", event, logs)
		}
	}
	for _, secret := range []string{stackSecret, hook.Secret, gittest.Token} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log has a secret: %s", logs)
		}
	}
}

// Whoever has no access to the server does not get it through a repository.
func TestARepositoryDoesNotGiveAccessToTheServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	server := gittest.New(t)
	server.Commit("team/shop", "main", "First", map[string]string{"Dockerfile": appDockerfile, "compose.yaml": "services: {web: {build: ., privileged: true}}"})
	var account GitAccount
	p.do("POST", "/git/accounts", NewGitAccount{Name: "Work", Kind: "gitea", Address: server.URL, Token: gittest.Token}, admin).decode(t, &account)
	draft := StackDraft{Name: "shop", Repository: &StackRepositoryChoice{Account: account.ID, Path: "team/shop", Branch: "main", File: "compose.yaml"}}
	for path, body := range map[string]any{here + "/stacks/check": draft, here + "/stacks": NewStack{StackDraft: draft}} {
		if got := p.do("POST", path, body, operator); got.Code != http.StatusForbidden || got.code(t) != "container.host_access" {
			t.Errorf("%s: %d %s", path, got.Code, got.Body)
		}
	}
	// The administrator did not write that file, so the panel asks.
	asked := p.do("POST", here+"/stacks", NewStack{StackDraft: draft}, admin)
	if asked.Code != http.StatusConflict || asked.code(t) != "stack.needs_approval" || !strings.Contains(asked.Body.String(), `{"field":"services.web","code":"privileged"}`) {
		t.Fatalf("an administrator who does not know it: %d %s", asked.Code, asked.Body)
	}
	var check StackCheck
	p.do("POST", here+"/stacks/check", StackQuestion{StackDraft: draft}, admin).decode(t, &check)
	accepted := NewStack{StackDraft: draft, StackAcceptance: StackAcceptance{AcceptAccess: true}, Commit: check.Commit.Hash}
	if got := p.do("POST", here+"/stacks", accepted, operator); got.code(t) != "container.host_access" {
		t.Errorf("an operator who accepts it: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/stacks", accepted, admin); got.Code != http.StatusAccepted {
		t.Fatalf("an administrator: %d %s", got.Code, got.Body)
	}
	if shop := p.settled("shop", admin); shop.State != "deployed" {
		t.Fatalf("an administrator: %+v", shop.Deployment)
	}
	// The names of its images are reserved while it is deployed.
	var reserved []string
	p.engine.Set(func(f *fakeEngine) {
		for _, change := range f.Changes {
			if images, is := change.Detail.([]string); is && change.Method == "ReserveImages" {
				reserved = append(reserved, images...)
			}
			if spec, is := change.Detail.(docker.BuildSpec); is && !spec.Fresh {
				t.Error("the build trusts the images that the server has")
			}
		}
	})
	if !strings.Contains(strings.Join(reserved, " "), "opendeploy/shop/web:1") {
		t.Errorf("reserved %v", reserved)
	}
	for range 500 {
		got := p.do("POST", here+"/stacks/shop/deploy", StackDeploy{}, operator)
		if got.Code == http.StatusConflict {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if got.Code != http.StatusForbidden {
			t.Errorf("an operator deployed the stack of an administrator: %d %s", got.Code, got.Body)
		}
		break
	}
}
