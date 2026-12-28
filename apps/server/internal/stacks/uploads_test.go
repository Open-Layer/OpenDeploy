package stacks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/source"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// upload stores code with some files, and returns its hash.
func (w *workshop) upload(files map[string]string) string {
	w.t.Helper()
	var list []source.File
	for name, content := range files {
		list = append(list, source.File{Path: name, Content: []byte(content)})
	}
	code, err := w.s.Uploads.Change(w.t.Context(), store.LocalServer, "", list, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return code.Hash
}

func (w *workshop) uploads() int {
	w.t.Helper()
	found, err := filepath.Glob(filepath.Join(w.dir, "code", "1", "*"))
	if err != nil {
		w.t.Fatal(err)
	}
	return len(found)
}

func (w *workshop) deploy(request Request) store.Release {
	w.t.Helper()
	request.Name, request.By = "shop", "ana"
	if err := w.s.Deploy(w.t.Context(), request, docker.ChangeOptions{}); err != nil {
		w.t.Fatal(err)
	}
	return w.ended()
}

func TestUploadedCodeIsBuiltAndDeployed(t *testing.T) {
	w := newWorkshop(t)
	one := w.upload(map[string]string{"Dockerfile": appCode, "main.go": "package main"})
	first := w.deploy(Request{Source: Source{File: appFile, Variables: "A=1\n"}, New: true, Repository: &Repository{Code: one, Message: " First "}})
	if first.State != store.StackDeployed || first.Hash != one || first.Message != "First" || first.Branch != "" || len(first.Images) != 1 || first.Images[0].Name != "opendeploy/shop/web:1" {
		t.Fatalf("the first release: %+v", first)
	}
	if text := w.log(1); !strings.Contains(text, "Reading the code "+one[:7]) {
		t.Errorf("the log: %s", text)
	}
	stack, err := w.s.Get(t.Context(), "shop")
	if err != nil || stack.Repository == nil || stack.Repository.Kind != store.KindUpload || stack.Repository.Seen != one {
		t.Errorf("the stack: %+v, %v", stack.Repository, err)
	}

	// Another text uses the same code, and so the same image.
	second := w.deploy(Request{Source: Source{File: appFile, Variables: "A=2\n"}})
	if second.Hash != one || second.Message != "First" || second.Images[0].Name != "opendeploy/shop/web:1" {
		t.Errorf("another text: %+v", second)
	}
	two := w.upload(map[string]string{"Dockerfile": appCode, "main.go": "package other"})
	third := w.deploy(Request{Source: Source{File: appFile}, Repository: &Repository{Code: two}})
	if third.Hash != two || third.Message != "" || third.Images[0].Name != "opendeploy/shop/web:3" {
		t.Errorf("other code: %+v", third)
	}
	// There is no newer commit than the last code.
	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}, Pull: true}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if fourth := w.ended(); fourth.Hash != two || fourth.Images[0].Name != "opendeploy/shop/web:4" {
		t.Errorf("the same code again: %+v", fourth)
	}

	// Going back builds again the code of before when its image is gone.
	w.engine.Set(func(f *dockertest.Fake) { f.StoredImages = nil })
	if err := w.s.Return(t.Context(), "shop", 1, "ana", false, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if back := w.ended(); back.State != store.StackDeployed || back.Hash != one || back.GoesBack != 1 || back.Images[0].Name != "opendeploy/shop/web:5" {
		t.Errorf("going back: %+v", back)
	}
	if _, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com", Chooses: true}); codeOf(err) != "stack.no_repository" {
		t.Errorf("a webhook without a repository: %v", err)
	}

	if err := w.s.Remove(t.Context(), "shop", false, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	// The last uploads stay for a day, as if nobody had used them.
	if used, err := w.s.Store.UploadsInUse(t.Context(), store.LocalServer); err != nil || len(used) != 0 || w.uploads() != 2 {
		t.Errorf("%v in use, and %d stay: %v", used, w.uploads(), err)
	}
}

func TestTheComposeFileOfUploadedCode(t *testing.T) {
	w := newWorkshop(t)
	files := map[string]string{"app/Dockerfile": appCode, "app/compose.yaml": appFile}
	code := w.upload(files)
	made := w.deploy(Request{New: true, Repository: &Repository{Code: code, Folder: "app", File: "compose.yaml"}})
	if stored, err := w.s.release(t.Context(), "shop", 1); err != nil || made.State != store.StackDeployed || stored.File != appFile {
		t.Fatalf("%+v, %v", stored, err)
	}

	// The one that uploads the code and the one that deploys it can be two people.
	files["app/compose.yaml"] = "services:\n  web: {build: ., privileged: true}\n"
	next := w.upload(files)
	request := Request{Source: Source{Name: "shop"}, Repository: &Repository{Code: next, Folder: "app", File: "compose.yaml"}}
	all := docker.ChangeOptions{AllowHostAccess: true}
	if err := w.s.Deploy(t.Context(), request, docker.ChangeOptions{}); err == nil || codeOf(err) == "stack.needs_approval" {
		t.Errorf("without the permission: %v", err)
	}
	if err := w.s.Deploy(t.Context(), request, all); codeOf(err) != "stack.needs_approval" {
		t.Errorf("without knowing it: %v", err)
	}
	request.Accept, request.Commit = true, next
	if err := w.s.Deploy(t.Context(), request, all); err != nil {
		t.Fatal(err)
	}
	if release := w.ended(); release.State != store.StackDeployed || release.Hash != next {
		t.Errorf("%+v", release)
	}
}

func TestWhatARequestAsksOfUploadedCode(t *testing.T) {
	w := newWorkshop(t)
	code := w.upload(map[string]string{"Dockerfile": appCode})
	for want, repository := range map[string]*Repository{
		"code.gone":       {Code: strings.Repeat("a", 64)},
		"git.no_file":     {Code: code, File: "compose.yaml"},
		"request.invalid": {Code: code, Path: "team/shop"},
	} {
		request := Request{Source: Source{Name: "shop", File: appFile}, New: true, Repository: repository}
		if err := w.s.Deploy(t.Context(), request, docker.ChangeOptions{}); codeOf(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
	if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: "shop", File: appFile}, New: true, Repository: &Repository{}}, docker.ChangeOptions{}); codeOf(err) != "request.invalid" {
		t.Errorf("without code and without a repository: %v", err)
	}
	if found, err := w.s.Manages(t.Context(), "shop"); err != nil || found {
		t.Errorf("a stack that could not be deployed is there: %v", err)
	}
	check, err := w.s.Check(t.Context(), Request{Source: Source{Name: "shop", File: appFile}, Repository: &Repository{Code: code}}, docker.ChangeOptions{})
	if err != nil || check.Commit.Hash != code || !check.Services[1].Built && !check.Services[0].Built {
		t.Errorf("the check: %+v, %v", check, err)
	}
}

func TestAStackLeavesItsRepository(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	if _, err := w.s.SetWebhook(t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com", Chooses: true}); err != nil {
		t.Fatal(err)
	}
	code := w.upload(map[string]string{"Dockerfile": appCode})
	if moved := w.deploy(Request{Source: Source{File: appFile}, Repository: &Repository{Code: code}}); moved.State != store.StackDeployed || moved.Hash != code {
		t.Errorf("%+v", moved)
	}
	stack, err := w.s.Get(t.Context(), "shop")
	if err != nil || stack.Repository.Hook != "" || stack.Repository.HookSecret != nil || len(w.server.Hooks()) != 0 {
		t.Errorf("the webhook stays: %+v, %d, %v", stack.Repository, len(w.server.Hooks()), err)
	}
	// And it can go back to one.
	if moved := w.deploy(Request{Source: Source{File: appFile}, Repository: w.repository()}); moved.State != store.StackDeployed || moved.Hash != w.hash {
		t.Errorf("%+v", moved)
	}
}

// Updating what works never deploys code that did not work, also when that code
// is where the stack looks now.
func TestUpdatingAfterAMoveThatFailed(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	fails := func(failure error) { w.engine.Set(func(f *dockertest.Fake) { f.BuildErr = failure }) }
	renew := func() error { return w.s.Renew(t.Context(), "shop", "ana", docker.ChangeOptions{}) }
	code := w.upload(map[string]string{"Dockerfile": appCode})
	fails(errors.New("no"))
	if moved := w.deploy(Request{Source: Source{File: appFile}, Repository: &Repository{Code: code}}); moved.State == store.StackDeployed {
		t.Fatalf("%+v", moved)
	}
	fails(nil)
	if err := renew(); codeOf(err) != "stack.other_code" || len(w.releases()) != 2 {
		t.Errorf("from Git to a file: %v", err)
	}
	if again := w.deploy(Request{Source: Source{File: appFile}}); again.State != store.StackDeployed || again.Hash != code {
		t.Fatalf("%+v", again)
	}
	if err := renew(); err != nil {
		t.Fatal(err)
	}
	if now := w.ended(); now.State != store.StackDeployed || now.Hash != code {
		t.Errorf("%+v", now)
	}
	fails(errors.New("no"))
	w.engine.Set(func(f *dockertest.Fake) { f.StoredImages = nil })
	w.deploy(Request{Source: Source{File: appFile}, Repository: w.repository()})
	fails(nil)
	if err := renew(); codeOf(err) != "stack.other_code" {
		t.Errorf("from a file to Git: %v", err)
	}
}

func TestOldUploadedCodeGoes(t *testing.T) {
	w := newWorkshop(t)
	var hashes []string
	for i := range keepImages + 12 {
		hashes = append(hashes, w.upload(map[string]string{"Dockerfile": appCode, "version": strconv.Itoa(i)}))
		w.deploy(Request{Source: Source{File: appFile}, New: i == 0, Repository: &Repository{Code: hashes[i]}})
	}
	releases := w.releases()
	if len(releases) != keepImages {
		t.Errorf("%d releases stay", len(releases))
	}
	for _, release := range releases {
		if _, err := os.Stat(filepath.Join(w.dir, "code", "1", release.Hash+".tar.gz")); err != nil {
			t.Errorf("the stack cannot go back to %d: %v", release.Number, err)
		}
	}
	// Those, and the last ones that nobody uses.
	if count := w.uploads(); count != keepImages+10 {
		t.Errorf("%d uploads stay", count)
	}
	used, err := w.s.Store.UploadsInUse(t.Context(), store.LocalServer)
	if err != nil || len(used) != keepImages || !used[hashes[len(hashes)-1]] || slices.ContainsFunc(hashes[:12], func(hash string) bool { return used[hash] }) {
		t.Errorf("%d in use, %v", len(used), err)
	}
}
