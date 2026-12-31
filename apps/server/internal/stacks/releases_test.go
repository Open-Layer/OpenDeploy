package stacks

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git/gittest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	appFile = "services:\n  web: {build: ., ports: ['80:8080']}\n  db: {image: 'postgres:17'}\n"
	appCode = "FROM alpine:3.23\nEXPOSE 8080\n"
)

// workshop is a service with an account of Git and one repository.
type workshop struct {
	t       *testing.T
	s       *Service
	logs    *log
	dir     string
	engine  *dockertest.Fake
	server  *gittest.Server
	account int64
	hash    string
}

func newWorkshop(t *testing.T) *workshop {
	t.Helper()
	w := &workshop{t: t, dir: filepath.Join(t.TempDir(), "data"), engine: &dockertest.Fake{Pulled: []string{"postgres:17"}}, server: gittest.New(t)}
	var stop func()
	w.s, w.logs, stop = start(t, w.dir, w.engine)
	t.Cleanup(stop)
	w.hash = w.server.Commit("team/shop", "main", "First", map[string]string{"Dockerfile": appCode, "main.go": "package main", "secret.env": "x", ".dockerignore": "*.env"})
	account, err := w.s.Repositories.Create(t.Context(), repositories.New{Name: "Work", Kind: git.Gitea, Address: w.server.URL, Token: gittest.Token})
	if err != nil {
		t.Fatal(err)
	}
	w.account = account.ID
	return w
}

func (w *workshop) repository() *Repository {
	return &Repository{Account: w.account, Path: "team/shop", Branch: "main"}
}

// ended waits until the deployment of the stack ends, and returns its release.
func (w *workshop) ended() store.Release {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 20*time.Second)
	defer cancel()
	if err := w.s.Follow(ctx, "shop", func(Deployment) error { return nil }); err != nil {
		w.t.Fatal(err)
	}
	w.idle()
	return w.releases()[0]
}

// idle waits until nothing changes the stack.
func (w *workshop) idle() {
	w.t.Helper()
	for range 2000 {
		if !w.s.Busy() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	w.t.Fatal("the stack is still busy")
}

func (w *workshop) releases() []store.Release {
	w.t.Helper()
	found, err := w.s.Releases(w.t.Context(), "shop")
	if err != nil || len(found) == 0 {
		w.t.Fatalf("the releases: %v, %v", found, err)
	}
	return found
}

func (w *workshop) create() store.Release {
	w.t.Helper()
	request := Request{Source: Source{Name: "shop", File: appFile, Variables: "A=1\n"}, New: true, By: "ana", Repository: w.repository()}
	if err := w.s.Deploy(w.t.Context(), request, docker.ChangeOptions{}); err != nil {
		w.t.Fatal(err)
	}
	return w.ended()
}

// did returns what the engine was asked to do.
func (w *workshop) did(method string) []string {
	var out []string
	w.engine.Set(func(f *dockertest.Fake) {
		for _, change := range f.Changes {
			if change.Method == method {
				out = append(out, change.Target)
			}
		}
	})
	return out
}

func (w *workshop) log(number int64) string {
	w.t.Helper()
	var out strings.Builder
	if err := w.s.FollowLog(w.t.Context(), "shop", number, func(text string) error { out.WriteString(text); return nil }); err != nil {
		w.t.Fatal(err)
	}
	return out.String()
}

func codeOf(err error) string {
	var visible *spec.Error
	if !errors.As(err, &visible) {
		return "not one of the API"
	}
	return visible.Code
}

func TestARepositoryIsBuiltAndDeployed(t *testing.T) {
	w := newWorkshop(t)
	first := w.create()
	if first.Number != 1 || first.State != store.StackDeployed || first.Origin != store.OriginPerson || first.User != "ana" || first.Hash != w.hash || first.Message != "First" ||
		len(first.Images) != 1 || first.Images[0].Name != "opendeploy/shop/web:1" || first.Images[0].Service != "web" {
		t.Fatalf("the first release: %+v", first)
	}

	// The build receives the code without what .dockerignore says.
	var names []string
	w.engine.Set(func(f *dockertest.Fake) {
		archive := tar.NewReader(bytes.NewReader(f.Built[0]))
		for {
			header, err := archive.Next()
			if err != nil {
				if !errors.Is(err, io.EOF) {
					t.Error(err)
				}
				return
			}
			names = append(names, header.Name)
		}
	})
	if !slices.Contains(names, "Dockerfile") || !slices.Contains(names, "main.go") || slices.Contains(names, "secret.env") {
		t.Errorf("the build receives %v", names)
	}
	if log := w.log(1); !strings.Contains(log, "Building web with Dockerfile") || !strings.Contains(log, "building opendeploy/shop/web:1") {
		t.Errorf("the log: %q", log)
	}
	if left, _ := filepath.Glob(filepath.Join(w.dir, "builds", "*")); len(left) != 0 {
		t.Errorf("the code stays in the disk: %v", left)
	}

	// Another text keeps the commit, and does not build it again.
	w.server.Commit("team/shop", "main", "Second", map[string]string{"Dockerfile": appCode})
	if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: "shop", File: appFile, Variables: "A=2\n"}, By: "eva"}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	second := w.ended()
	if second.Hash != w.hash || second.Images[0] != first.Images[0] || len(w.did("BuildImage")) != 1 {
		t.Errorf("another text: %+v, built %v", second, w.did("BuildImage"))
	}

	// The last commit has another image.
	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}, By: "eva"}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	third := w.ended()
	if third.Hash == w.hash || third.Message != "Second" || third.Images[0].Name != "opendeploy/shop/web:3" {
		t.Errorf("the last commit: %+v", third)
	}
	detail, err := w.s.Get(t.Context(), "shop")
	if err != nil || detail.Release == nil || detail.Release.Number != 3 || detail.Repository == nil || detail.Repository.Repository != "team/shop" {
		t.Errorf("the stack: %+v, %v", detail, err)
	}

	// Going back uses the first image again, with the variables of then.
	if err := w.s.Return(t.Context(), "shop", 1, "ana", false, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	back := w.ended()
	texts, err := w.s.Texts(t.Context(), "shop")
	if back.Origin != store.OriginRollback || back.GoesBack != 1 || back.Hash != w.hash || back.Images[0].Name != "opendeploy/shop/web:1" || len(w.did("BuildImage")) != 2 || err != nil || texts.Last.Variables != "A=1\n" {
		t.Errorf("going back: %+v, %+v, %v", back, texts, err)
	}

	// Somebody else gave the name to another image: it is built again.
	w.engine.Set(func(f *dockertest.Fake) {
		for i := range f.StoredImages {
			if slices.Contains(f.StoredImages[i].Tags, "opendeploy/shop/web:3") {
				f.StoredImages[i].ID = "sha256:another"
			}
		}
	})
	if err := w.s.Return(t.Context(), "shop", 3, "ana", false, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if again := w.ended(); again.State != store.StackDeployed || again.Hash != third.Hash || again.Images[0].Name != "opendeploy/shop/web:5" {
		t.Errorf("going back to an image that is another one: %+v", again)
	}
}

func TestABuildThatFails(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	w.server.Commit("team/shop", "main", "Broken", map[string]string{"Dockerfile": appCode})
	for failure, want := range map[error]string{docker.ErrBuild: "build.failed", docker.ErrUnknownCode: "build.unknown", docker.ErrNoStart: "build.no_start"} {
		w.engine.Set(func(f *dockertest.Fake) { f.BuildErr = failure })
		if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}}, docker.ChangeOptions{}); err != nil {
			t.Fatal(err)
		}
		failed := w.ended()
		if problem := ProblemOf(failed.Problem); failed.State != store.StackFailed || problem == nil || problem.Code != want || problem.Field != "services.web" {
			t.Errorf("%v: %+v", failure, failed)
		}
		if log := w.log(failed.Number); !strings.Contains(log, "ERROR: ") {
			t.Errorf("the log: %q", log)
		}
	}
	// Nothing of the server changed.
	if deployed := w.did("DeployStack"); len(deployed) != 1 {
		t.Errorf("deployed %v", deployed)
	}
	if now, found := deployedRelease(w.releases()); !found || now.Number != 1 {
		t.Errorf("the release that works is %+v", now)
	}
}

// A person can choose who builds, also for code that has a Dockerfile. What a
// Compose file says about its Dockerfile goes first.
func TestAPersonChoosesWhoBuilds(t *testing.T) {
	w := newWorkshop(t)
	const named = "services: {web: {build: {context: ., dockerfile: web.Dockerfile}}}\n"
	w.server.Commit("team/shop", "main", "More", map[string]string{"Dockerfile": appCode, "web.Dockerfile": appCode, "compose.yaml": appFile, "node/package.json": "{}"})
	for i, test := range []struct {
		builder, file, folder, compose string
		dockerfile, how                string
		own                            bool
	}{
		{builder: "", file: appFile, dockerfile: "Dockerfile", how: "Dockerfile"},
		{builder: docker.BuilderRailpack, file: appFile, how: "Railpack"},
		{builder: docker.BuilderHeroku, file: appFile, how: "Buildpacks"},
		// As before there was something to choose.
		{builder: "paketobuildpacks/builder:1", file: appFile, dockerfile: "Dockerfile", how: "Dockerfile"},
		{builder: docker.BuilderRailpack, file: named, dockerfile: "web.Dockerfile", how: "web.Dockerfile"},
		{builder: docker.BuilderRailpack, compose: "compose.yaml", dockerfile: "Dockerfile", how: "Dockerfile"},
		{builder: "", file: appFile, folder: "node", how: "Buildpacks"},
		{builder: docker.BuilderRailpack, file: "services: {web: {build: ., command: node server.js}}\n", folder: "node", how: "Railpack", own: true},
	} {
		repository := w.repository()
		repository.Builder, repository.Folder, repository.File = test.builder, test.folder, test.compose
		name := fmt.Sprintf("shop-%d", i)
		if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: name, File: test.file}, New: true, Repository: repository}, docker.ChangeOptions{}); err != nil {
			t.Fatal(err)
		}
		w.idle()
		built := w.lastBuild()
		if built.Stack != name || built.Dockerfile != test.dockerfile || built.Builder != test.builder || built.OwnCommand != test.own || built.App != map[bool]string{true: "node", false: "shop"}[test.folder == "node"] {
			t.Errorf("%+v: built %+v", test, built)
		}
		var log strings.Builder
		if err := w.s.FollowLog(t.Context(), name, 1, func(text string) error { log.WriteString(text); return nil }); err != nil || !strings.Contains(log.String(), "Building web with "+test.how+"\n") {
			t.Errorf("%+v: the log is %q, %v", test, log.String(), err)
		}
	}
}

func TestSomebodyStopsABuild(t *testing.T) {
	w := newWorkshop(t)
	gate := make(chan struct{})
	w.engine.Set(func(f *dockertest.Fake) { f.BuildGate = gate })
	if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: "shop", File: appFile}, New: true, Repository: w.repository()}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	// Whoever follows the log sees what is written while the build runs.
	seen := make(chan string, 100)
	ended := make(chan error, 1)
	go func() {
		ended <- w.s.FollowLog(t.Context(), "shop", 1, func(text string) error { seen <- text; return nil })
	}()
	for text := ""; !strings.Contains(text, "building opendeploy"); {
		select {
		case more := <-seen:
			text += more
		case <-time.After(10 * time.Second):
			t.Fatalf("the log has %q", text)
		}
	}
	if err := w.s.Stop(t.Context(), "shop"); err != nil {
		t.Fatal(err)
	}
	stopped := w.ended()
	if problem := ProblemOf(stopped.Problem); stopped.State != store.StackFailed || problem == nil || problem.Code != "stack.canceled" {
		t.Errorf("it ended as %+v", stopped)
	}
	if err := <-ended; err != nil {
		t.Errorf("the log ended with %v", err)
	}
	if err := w.s.Stop(t.Context(), "shop"); codeOf(err) != "stack.not_deploying" {
		t.Errorf("stopping nothing: %v", err)
	}
	if err := w.s.Stop(t.Context(), "other"); codeOf(err) != "stack.not_found" {
		t.Errorf("stopping what is not there: %v", err)
	}
}

func TestWhatARequestAsksOfARepository(t *testing.T) {
	w := newWorkshop(t)
	w.server.Commit("team/shop", "files", "Compose", map[string]string{"app/compose.yaml": "services: {web: {build: {context: ../api, dockerfile: Other}}}", "api/Other": appCode})
	deploy := func(change func(r *Request)) error {
		request := Request{Source: Source{Name: "shop", File: appFile}, New: true, Repository: w.repository()}
		change(&request)
		return w.s.Deploy(t.Context(), request, docker.ChangeOptions{})
	}
	for want, change := range map[string]func(r *Request){
		"git.not_found":           func(r *Request) { r.Repository.Path = "team/other" },
		"git.no_account":          func(r *Request) { r.Repository.Account = 99 },
		"git.no_file":             func(r *Request) { r.Repository.File = "compose.yaml" },
		"request.invalid":         func(r *Request) { r.Repository.Branch = "a..b" },
		"stack.invalid_file":      func(r *Request) { r.File = "services: {web: {build: ../..}}" },
		"stack.invalid_variables": func(r *Request) { r.Variables = "A B" },
	} {
		if err := deploy(change); codeOf(err) != want {
			t.Errorf("want %s: %v", want, err)
		}
	}
	for _, folder := range []string{"../x", "a/../../b", "a\nb"} {
		if err := deploy(func(r *Request) { r.Repository.Folder = folder }); codeOf(err) != "request.invalid" {
			t.Errorf("the folder %q: %v", folder, err)
		}
	}
	if stored, err := w.s.List(t.Context()); err != nil || len(stored) != 0 {
		t.Errorf("something was stored: %+v, %v", stored, err)
	}

	// A public repository is only of the known servers.
	if err := deploy(func(r *Request) { r.Repository.Account, r.Repository.Path = 0, w.server.URL+"/team/shop" }); codeOf(err) != "request.invalid" {
		t.Errorf("another server without an account: %v", err)
	}

	// The Compose file of the repository, whose paths are from its folder.
	check, err := w.s.Check(t.Context(), Request{Source: Source{Name: "shop"}, Repository: &Repository{Account: w.account, Path: "team/shop", Branch: "files", Folder: "app", File: "compose.yaml"}}, docker.ChangeOptions{})
	if err != nil || len(check.Services) != 1 || !check.Services[0].Built || check.Services[0].Image != "" || check.Commit.Message != "Compose" || len(check.Missing) != 0 {
		t.Fatalf("the check: %+v, %v", check, err)
	}
	if err := deploy(func(r *Request) {
		r.File, r.Repository.Branch, r.Repository.Folder, r.Repository.File = "", "files", "app", "compose.yaml"
	}); err != nil {
		t.Fatal(err)
	}
	done := w.ended()
	if whole, err := w.s.release(t.Context(), "shop", done.Number); err != nil || done.State != store.StackDeployed || !strings.Contains(whole.File, "dockerfile: Other") {
		t.Errorf("the file of the repository: %+v, %v", whole, err)
	}
	built := docker.BuildSpec{}
	w.engine.Set(func(f *dockertest.Fake) {
		for _, change := range f.Changes {
			if change.Method == "BuildImage" {
				built = change.Detail.(docker.BuildSpec)
			}
		}
	})
	if built.Dockerfile != "Other" || !slices.Equal(built.Bases, []string{"alpine:3.23"}) || built.Fresh {
		t.Errorf("built %+v", built)
	}

	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "nothing"}}, docker.ChangeOptions{}); codeOf(err) != "stack.not_found" {
		t.Errorf("a stack that is not there: %v", err)
	}
	if err := w.s.Return(t.Context(), "shop", 9, "", false, docker.ChangeOptions{}); codeOf(err) != "stack.no_release" {
		t.Errorf("a release that is not there: %v", err)
	}
	w.engine.Set(func(f *dockertest.Fake) { f.Pulled = append(f.Pulled, "nginx:1") })
	if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: "plain", File: "services: {web: {image: 'nginx:1'}}"}, New: true}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	w.idle()
	for name, err := range map[string]error{
		"deploy": w.s.Update(t.Context(), Request{Source: Source{Name: "plain"}}, docker.ChangeOptions{}),
		"back":   w.s.Return(t.Context(), "plain", 1, "", false, docker.ChangeOptions{}),
	} {
		if code := codeOf(err); code != "stack.no_repository" && code != "stack.no_release" {
			t.Errorf("%s of a stack without a repository: %v", name, err)
		}
	}
}

func TestAStackWithoutADockerfile(t *testing.T) {
	w := newWorkshop(t)
	w.server.Commit("team/shop", "main", "Node", map[string]string{"package.json": "{}"})
	w.create()
	w.server.Commit("team/shop", "main", "Node again", map[string]string{"package.json": "{ }"})
	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	w.ended()
	var built []docker.BuildSpec
	w.engine.Set(func(f *dockertest.Fake) {
		for _, change := range f.Changes {
			if change.Method == "BuildImage" {
				built = append(built, change.Detail.(docker.BuildSpec))
			}
		}
	})
	if len(built) != 2 || built[0].Dockerfile != "" || built[0].Previous != "" || built[1].Previous != "opendeploy/shop/web:1" {
		t.Errorf("built %+v", built)
	}

	// Another name is one that somebody wrote.
	if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: "shop", File: "services: {web: {build: {context: ., dockerfile: docker/Production}}}"}}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if failed := w.ended(); ProblemOf(failed.Problem) == nil || ProblemOf(failed.Problem).Code != "build.no_dockerfile" {
		t.Errorf("a Dockerfile that is not there: %+v", failed)
	}
}

// push sends the notice of a push, as the server of the repository does.
func (w *workshop) push(hash string) {
	w.s.Pushed("shop", hash)
	w.idle()
}

func TestAPushDeploysTheStack(t *testing.T) {
	w := newWorkshop(t)
	w.s.waits = []time.Duration{time.Millisecond, time.Millisecond}
	w.create()

	// Nothing happens until somebody turns it on.
	second := w.server.Commit("team/shop", "main", "Second", map[string]string{"Dockerfile": appCode})
	if w.push(second); len(w.releases()) != 1 {
		t.Fatalf("a push without a webhook: %+v", w.releases())
	}
	hook, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com/", Chooses: true})
	if err != nil || !hook.Enabled || !hook.Created || hook.Problem != "" || !strings.HasPrefix(hook.URL, "https://panel.example.com/api/v1/hooks/git/") || len(hook.Secret) != 64 {
		t.Fatalf("the webhook: %+v, %v", hook, err)
	}
	if there := w.server.Hooks(); len(there) != 1 || there[0].Config("url") != hook.URL || there[0].Config("secret") != hook.Secret {
		t.Errorf("the server has %+v", there)
	}
	if again, err := w.s.Webhook(t.Context(), "shop"); err != nil || again != hook {
		t.Errorf("the stored webhook: %+v, %v", again, err)
	}

	w.push(second)
	if last := w.releases()[0]; last.Number != 2 || last.Origin != store.OriginPush || last.User != "" || last.Hash != second || last.State != store.StackDeployed {
		t.Errorf("a push: %+v", last)
	}
	// The same notice again, and an old one, change nothing.
	w.push(second)
	w.push(w.hash)
	if len(w.releases()) != 2 {
		t.Errorf("an old notice: %+v", w.releases())
	}
	// Neither do they after going back.
	if err := w.s.Return(t.Context(), "shop", 1, "ana", false, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	w.ended()
	if w.push(second); len(w.releases()) != 3 {
		t.Errorf("an old notice after going back: %+v", w.releases())
	}

	// A push during a deployment waits for it.
	gate := make(chan struct{})
	w.engine.Set(func(f *dockertest.Fake) { f.BuildGate = gate })
	third := w.server.Commit("team/shop", "main", "Third", map[string]string{"Dockerfile": appCode})
	w.s.Pushed("shop", third)
	for range 2000 {
		if len(w.did("BuildImage")) == 3 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	w.server.Commit("team/shop", "main", "Fourth", map[string]string{"Dockerfile": appCode})
	fifth := w.server.Commit("team/shop", "main", "Fifth", map[string]string{"Dockerfile": appCode})
	w.s.Pushed("shop", fifth)
	w.engine.Set(func(f *dockertest.Fake) { f.BuildGate = nil })
	close(gate)
	w.idle()
	if last := w.releases(); len(last) != 5 || last[0].Hash != fifth || last[1].Hash != third {
		t.Errorf("a push during a deployment: %+v", last)
	}

	// A server that does not answer is in the history too.
	w.server.Answer(http.StatusBadGateway)
	w.push("0123456789012345678901234567890123456789")
	if last := w.releases()[0]; last.State != store.StackFailed || ProblemOf(last.Problem) == nil || ProblemOf(last.Problem).Code != "git.strange" {
		t.Errorf("a push that cannot be read: %+v", last)
	}
	w.server.Answer(0)

	if off, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{}); err != nil || off.Enabled || len(w.server.Hooks()) != 0 {
		t.Errorf("turning it off: %+v, %v, %+v", off, err, w.server.Hooks())
	}
	if strings.Contains(w.logs.String(), hook.Secret) {
		t.Error("the log has the secret of the webhook")
	}
}

// Whoever pushes to a repository is not an administrator of the server.
func TestAPushNeverHasAccessToTheServer(t *testing.T) {
	w := newWorkshop(t)
	w.s.waits = nil
	const file = "services: {web: {build: ., privileged: true}}"
	request := Request{Source: Source{Name: "shop", File: file}, New: true, Repository: w.repository()}
	if err := w.s.Deploy(t.Context(), request, docker.ChangeOptions{}); codeOf(err) == "" || err == nil {
		t.Fatalf("an operator: %v", err)
	}
	if err := w.s.Deploy(t.Context(), request, docker.ChangeOptions{AllowHostAccess: true}); err != nil {
		t.Fatal(err)
	}
	if first := w.ended(); first.State != store.StackDeployed {
		t.Fatalf("an administrator: %+v", first)
	}
	if _, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com", Chooses: true}); err != nil {
		t.Fatal(err)
	}
	next := w.server.Commit("team/shop", "main", "Second", map[string]string{"Dockerfile": appCode})
	w.push(next)
	last := w.releases()[0]
	if last.Origin != store.OriginPush || last.State != store.StackFailed || len(w.did("BuildImage")) != 1 {
		t.Errorf("a push: %+v, built %v", last, w.did("BuildImage"))
	}
}

func TestAWebhookThatThePanelCannotCreate(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	w.server.RefuseHooks()
	hook, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com", Chooses: true})
	if err != nil || !hook.Enabled || hook.Created || hook.Problem == "" || hook.Secret == "" {
		t.Errorf("the webhook: %+v, %v", hook, err)
	}
	if _, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "javascript:alert(1)", Chooses: true}); codeOf(err) != "request.invalid" {
		t.Errorf("an address that is not one: %v", err)
	}
	if _, err := w.s.SetWebhook(t.Context(), "nothing", WebhookChange{On: true, Address: "https://a", Chooses: true}); codeOf(err) != "stack.not_found" {
		t.Errorf("a stack that is not there: %v", err)
	}
}

func TestAStackChangesItsRepository(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	w.server.Commit("team/other", "trunk", "Other", map[string]string{"Dockerfile": appCode})
	hook, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com", Chooses: true})
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Source: Source{Name: "shop", File: appFile}, Repository: &Repository{Account: w.account, Path: "team/other", Branch: "trunk"}}
	if err := w.s.Deploy(t.Context(), request, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if moved := w.ended(); moved.Message != "Other" || moved.Branch != "trunk" {
		t.Errorf("the release: %+v", moved)
	}
	there := w.server.Hooks()
	if len(there) != 1 || there[0].Repository != "team/other" || there[0].Config("url") != hook.URL || there[0].Config("secret") != hook.Secret {
		t.Errorf("the webhooks: %+v", there)
	}
	if now, err := w.s.Webhook(t.Context(), "shop"); err != nil || !now.Created || now.URL != hook.URL {
		t.Errorf("the webhook of the stack: %+v, %v", now, err)
	}
}

func TestOldReleasesAndImagesGo(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	for range keepReleases + 3 {
		w.server.Commit("team/shop", "main", "More", map[string]string{"Dockerfile": appCode})
		if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}}, docker.ChangeOptions{}); err != nil {
			t.Fatal(err)
		}
		w.ended()
	}
	last := w.releases()
	if len(last) != keepReleases || last[0].Number != keepReleases+4 {
		t.Errorf("%d releases, the last one is %d", len(last), last[0].Number)
	}
	count := func() (kept int) {
		w.engine.Set(func(f *dockertest.Fake) {
			for _, image := range f.StoredImages {
				if slices.ContainsFunc(image.Tags, func(tag string) bool { return strings.HasPrefix(tag, "opendeploy/shop/") }) {
					kept++
				}
			}
		})
		return kept
	}
	if kept := count(); kept != keepImages {
		t.Errorf("%d images stay", kept)
	}

	// Deleting the stack deletes all that it built.
	if _, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com", Chooses: true}); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Remove(t.Context(), "shop", false, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if kept := count(); kept != 0 || len(w.server.Hooks()) != 0 || !slices.Contains(w.did("ForgetBuilds"), "shop") {
		t.Errorf("%d images and %d webhooks stay", kept, len(w.server.Hooks()))
	}
}

func TestThePanelStopsWhileItBuilds(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	engine := &dockertest.Fake{Pulled: []string{"postgres:17"}, BuildGate: make(chan struct{})}
	server := gittest.New(t)
	server.Commit("team/shop", "main", "First", map[string]string{"Dockerfile": appCode})
	s, _, stop := start(t, dir, engine)
	defer stop()
	account, err := s.Repositories.Create(t.Context(), repositories.New{Name: "Work", Kind: git.Gitea, Address: server.URL, Token: gittest.Token})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Deploy(t.Context(), Request{Source: Source{Name: "shop", File: appFile}, New: true, Repository: &Repository{Account: account.ID, Path: "team/shop", Branch: "main"}}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	stop()
	// A panel that ended in another way leaves the code.
	left := filepath.Join(dir, "builds", "code-1.tar.gz")
	if err := os.MkdirAll(filepath.Dir(left), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(left, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CleanCode(filepath.Join(dir, "builds")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the code of before stays: %v", err)
	}
	s, _, stop = start(t, dir, engine)
	defer stop()
	releases, err := s.Releases(t.Context(), "shop")
	if err != nil || len(releases) != 1 || releases[0].State != store.StackInterrupted {
		t.Errorf("the releases: %+v, %v", releases, err)
	}
}

func TestTheNamesOfTheImages(t *testing.T) {
	seen := map[string]string{}
	for _, name := range [][2]string{
		{"shop", "web"}, {"shop-web", "a"}, {"shop", "web-a"}, {"shop_", "web"}, {"shop", "Web"}, {"shop", "a___b"}, {"shop", "a..b"}, {"shop", strings.Repeat("a", 80)}, {"a__b", "c.d"},
	} {
		image := imageName(name[0], name[1], 3)
		if other, taken := seen[image]; taken {
			t.Errorf("%v and %s have the same image %s", name, other, image)
		}
		seen[image] = name[0] + " " + name[1]
		if parts := strings.Split(strings.TrimSuffix(image, ":3"), "/"); len(parts) != 3 || !imagePart.MatchString(parts[1]) || !imagePart.MatchString(parts[2]) {
			t.Errorf("%v: %s", name, image)
		}
	}
	if image := imageName("shop", "web", 12); image != "opendeploy/shop/web:12" {
		t.Error(image)
	}
}

func TestTheLogKeepsItsEnd(t *testing.T) {
	l := &buildLog{changed: make(chan struct{})}
	l.write("one\ntwo\nñ"[:9])
	text, next, ended, _ := l.after(0)
	if text != "one\ntwo\n" || ended {
		t.Errorf("half a character: %q, %d", text, next)
	}
	l.write("ñ"[1:] + "\n")
	if text, _, _, _ := l.after(next); text != "ñ\n" {
		t.Errorf("the rest: %q", text)
	}
	line := strings.Repeat("x", 99) + "\n"
	for range 2 * maxLog / len(line) {
		l.write(line)
	}
	l.write("the end\n")
	text, _, _, _ = l.after(next)
	if !strings.HasPrefix(text, cutLog+"xxx") || !strings.HasSuffix(text, "the end\n") {
		t.Errorf("what is left starts with %q", text[:20])
	}
	stored := l.end()
	if len(stored) > maxLog+len(cutLog) || !strings.HasPrefix(stored, cutLog+"xxx") || !strings.HasSuffix(stored, "the end\n") {
		t.Errorf("%d bytes are stored", len(stored))
	}
	if _, _, ended, _ := l.after(0); !ended {
		t.Error("it did not end")
	}
}
