package stacks

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// The files of a repository without access to the server, and with it.
const (
	plainFile = "services: {web: {build: .}}\n"
	ownerFile = "services: {web: {build: ., privileged: true}}\n"
)

var administrator = docker.ChangeOptions{AllowHostAccess: true}

// withFile commits a Compose file with the code.
func (w *workshop) withFile(message, file string) string {
	return w.server.Commit("team/shop", "main", message, map[string]string{"Dockerfile": appCode, "compose.yaml": file})
}

// deploysItsFile creates a stack whose Compose file is in the repository.
func (w *workshop) deploysItsFile(file string) {
	w.t.Helper()
	w.withFile("With a file", file)
	repository := w.repository()
	repository.File = "compose.yaml"
	if err := w.s.Deploy(w.t.Context(), Request{Source: Source{Name: "shop"}, New: true, Repository: repository}, docker.ChangeOptions{}); err != nil {
		w.t.Fatal(err)
	}
	if first := w.ended(); first.State != store.StackDeployed {
		w.t.Fatalf("the first deployment: %+v", first)
	}
}

func (w *workshop) automatic() {
	w.t.Helper()
	w.s.waits = []time.Duration{time.Millisecond}
	if _, err := w.s.SetWebhook(w.t.Context(), "shop", WebhookChange{On: true, Address: "https://panel.example.com", Chooses: true}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *workshop) lastBuild() docker.BuildSpec {
	var last docker.BuildSpec
	w.engine.Set(func(f *dockertest.Fake) {
		for _, change := range f.Changes {
			if change.Method == "BuildImage" {
				last = change.Detail.(docker.BuildSpec)
			}
		}
	})
	return last
}

// fieldsOf returns the fields of an error, as "services.web privileged".
func fieldsOf(err error) []string {
	var visible *spec.Error
	if !errors.As(err, &visible) {
		return nil
	}
	var out []string
	for _, field := range visible.Fields {
		out = append(out, field.Field+" "+field.Code)
	}
	return out
}

// Whoever can push writes the file. An administrator who only wants the last
// commit has to know that it asks for the server.
func TestAnAdministratorAcceptsTheAccessOfACommit(t *testing.T) {
	w := newWorkshop(t)
	w.deploysItsFile(plainFile)
	owner := w.withFile("Improve the build", ownerFile)
	ctx := t.Context()

	update := Request{Source: Source{Name: "shop"}, By: "ana"}
	err := w.s.Update(ctx, update, administrator)
	if codeOf(err) != "stack.needs_approval" || !slices.Equal(fieldsOf(err), []string{"services.web " + docker.HostPrivileged}) {
		t.Fatalf("the last commit: %v, %q", err, fieldsOf(err))
	}
	// Accepting without saying what does not count: the branch can move.
	update.Accept = true
	if err := w.s.Update(ctx, update, administrator); codeOf(err) != "stack.needs_approval" {
		t.Errorf("accepting any commit: %v", err)
	}
	// Neither does it for who has no permission.
	update.Commit = owner
	if err := w.s.Update(ctx, update, docker.ChangeOptions{}); err == nil || codeOf(err) == "stack.needs_approval" {
		t.Errorf("an operator who accepts: %v", err)
	}
	if len(w.releases()) != 1 || len(w.did("BuildImage")) != 1 {
		t.Fatalf("something started: %+v", w.releases())
	}

	// The question says the commit, and the answer accepts it.
	check, err := w.s.Check(ctx, Request{Source: Source{Name: "shop"}, Latest: true}, administrator)
	if err != nil || check.Commit.Hash != owner || len(check.Access) != 1 {
		t.Fatalf("the question: %+v, %v", check, err)
	}
	if err := w.s.Update(ctx, update, administrator); err != nil {
		t.Fatal(err)
	}
	if done := w.ended(); done.State != store.StackDeployed || done.Hash != owner || !done.Images[0].Fresh || !w.lastBuild().Fresh {
		t.Errorf("the accepted one: %+v", done)
	}

	// The same file with other code was already accepted.
	w.withFile("Other code", ownerFile)
	if err := w.s.Update(ctx, Request{Source: Source{Name: "shop"}}, administrator); err != nil {
		t.Errorf("the file that works now: %v", err)
	}
	w.ended()
	// Another value of a variable is another text.
	if err := w.s.Deploy(ctx, Request{Source: Source{Name: "shop", Variables: "A=1\n"}}, administrator); codeOf(err) != "stack.needs_approval" {
		t.Errorf("other variables: %v", err)
	}

	// A new stack needs it too.
	repository := w.repository()
	repository.File = "compose.yaml"
	request := Request{Source: Source{Name: "other"}, New: true, Repository: repository}
	if err := w.s.Deploy(ctx, request, administrator); codeOf(err) != "stack.needs_approval" {
		t.Errorf("a new stack: %v", err)
	}
	if exists, err := w.s.Manages(ctx, "other"); exists || err != nil {
		t.Errorf("the panel has the stack: %v, %v", exists, err)
	}
}

func TestGoingBackToAFileWithAccessNeedsToAcceptIt(t *testing.T) {
	w := newWorkshop(t)
	w.deploysItsFile(plainFile)
	owner := w.withFile("For the server", ownerFile)
	ctx := t.Context()
	if err := w.s.Update(ctx, Request{Source: Source{Name: "shop"}, Commit: owner, Accept: true}, administrator); err != nil {
		t.Fatal(err)
	}
	w.ended()
	if err := w.s.Return(ctx, "shop", 1, "ana", false, administrator); err != nil {
		t.Fatalf("going back to one without access: %v", err)
	}
	w.ended()
	if err := w.s.Return(ctx, "shop", 2, "ana", false, administrator); codeOf(err) != "stack.needs_approval" {
		t.Errorf("going back to the one with access: %v", err)
	}
	if err := w.s.Return(ctx, "shop", 2, "ana", true, administrator); err != nil {
		t.Fatal(err)
	}
	if back := w.ended(); back.Hash != owner || back.State != store.StackDeployed {
		t.Errorf("the accepted one: %+v", back)
	}
}

// The text of a push that the panel refuses does not wait for the next person
// who deploys the stack.
func TestARefusedPushLeavesTheTextOfTheStack(t *testing.T) {
	w := newWorkshop(t)
	w.deploysItsFile(plainFile)
	w.automatic()
	w.push(w.withFile("Take the server", ownerFile))
	refused := w.releases()[0]
	if refused.Origin != store.OriginPush || refused.State != store.StackFailed || len(w.did("BuildImage")) != 1 {
		t.Fatalf("the push: %+v", refused)
	}
	texts, err := w.s.Texts(t.Context(), "shop")
	if err != nil || texts.Last.File != plainFile || texts.Deployed.File != plainFile {
		t.Errorf("the stack has %+v, %v", texts, err)
	}
	if whole, err := w.s.release(t.Context(), "shop", refused.Number); err != nil || whole.File != ownerFile {
		t.Errorf("the release has %+v, %v", whole, err)
	}
	// Going back to it is not a way around the question.
	if err := w.s.Return(t.Context(), "shop", refused.Number, "ana", false, administrator); codeOf(err) != "stack.needs_approval" {
		t.Errorf("going back to the refused one: %v", err)
	}
}

// An image that an operator built can have something of the server in it.
func TestAnImageOfAnOperatorNeverGetsAccess(t *testing.T) {
	w := newWorkshop(t)
	first := w.create()
	if first.Images[0].Fresh || w.lastBuild().Fresh {
		t.Fatalf("the first build: %+v", first)
	}
	withAccess := Request{Source: Source{Name: "shop", File: strings.Replace(appFile, "build: .", "build: ., privileged: true", 1)}}
	if err := w.s.Deploy(t.Context(), withAccess, administrator); err != nil {
		t.Fatal(err)
	}
	second := w.ended()
	if second.Hash != first.Hash || second.Images[0].Name != "opendeploy/shop/web:2" || !second.Images[0].Fresh || !w.lastBuild().Fresh {
		t.Errorf("the same commit with access: %+v", second)
	}
	// Then it is used again.
	withAccess.Variables = "A=2\n"
	if err := w.s.Deploy(t.Context(), withAccess, administrator); err != nil {
		t.Fatal(err)
	}
	if third := w.ended(); third.Images[0] != second.Images[0] || len(w.did("BuildImage")) != 2 {
		t.Errorf("another text: %+v", third)
	}
}

func TestTheBuildsOfTwoStacksShareNothing(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	one := w.lastBuild().Cache
	w.server.Commit("team/shop", "main", "More", map[string]string{"Dockerfile": appCode})
	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	w.ended()
	again := w.lastBuild().Cache
	if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: "other", File: plainFile}, New: true, Repository: w.repository()}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	w.idle()
	if other := w.lastBuild().Cache; len(one) != 64 || again != one || other == one {
		t.Errorf("the caches are %q, %q and %q", one, again, other)
	}
}

// Somebody gave the name of the last image to another one: Buildpacks do not
// use its layers.
func TestBuildpacksOnlyUseTheImageOfThePanel(t *testing.T) {
	w := newWorkshop(t)
	w.server.Commit("team/shop", "main", "Node", map[string]string{"package.json": "{}"})
	w.create()
	w.engine.Set(func(f *dockertest.Fake) {
		for i := range f.StoredImages {
			if slices.Contains(f.StoredImages[i].Tags, "opendeploy/shop/web:1") {
				f.StoredImages[i].ID = "sha256:another"
			}
		}
	})
	w.server.Commit("team/shop", "main", "Node again", map[string]string{"package.json": "{ }"})
	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	w.ended()
	if built := w.lastBuild(); built.Name != "opendeploy/shop/web:2" || built.Previous != "" {
		t.Errorf("built %+v", built)
	}
}

func TestAPushDoesNotReachOtherApplications(t *testing.T) {
	w := newWorkshop(t)
	const mine = "services: {web: {build: ., networks: [front]}}\nnetworks: {front: {external: true, name: public}}\n"
	w.deploysItsFile(mine)
	w.automatic()

	// What works now stays allowed, with another name in the file too.
	w.push(w.withFile("Rename", strings.ReplaceAll(mine, "front", "outside")))
	if last := w.releases()[0]; last.State != store.StackDeployed || last.Number != 2 {
		t.Fatalf("the same network: %+v", last)
	}
	for name, file := range map[string]string{
		"networks.back":             "services: {web: {build: ., networks: [back]}}\nnetworks: {back: {external: true, name: shop-database_default}}\n",
		"volumes.data":              "services: {web: {build: ., volumes: ['data:/x']}}\nvolumes: {data: {external: true, name: database_data}}\n",
		"services.web.network_mode": "services: {web: {build: ., network_mode: 'container:database'}}\n",
		"services.web.pid":          "services: {web: {build: ., pid: 'container:database'}}\n",
	} {
		before := len(w.did("DeployStack"))
		w.push(w.withFile(name, file))
		last := w.releases()[0]
		problem := ProblemOf(last.Problem)
		if last.Message != name || last.State != store.StackFailed || problem == nil || problem.Code != "stack.borrows" || problem.Field != name || len(w.did("DeployStack")) != before {
			t.Errorf("%s: %+v, %+v", name, last, problem)
		}
	}
	// A person can.
	w.withFile("By a person", "services: {web: {build: ., networks: [back]}}\nnetworks: {back: {external: true, name: shop-database_default}}\n")
	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if last := w.ended(); last.State != store.StackDeployed {
		t.Errorf("a person: %+v", last)
	}
}

// Whoever has an old notice can send it again, whenever they want.
func TestAnOldNoticeChangesNothing(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	w.automatic()
	second := w.server.Commit("team/shop", "main", "Second", map[string]string{"Dockerfile": appCode})
	w.push(second)
	if len(w.releases()) != 2 {
		t.Fatalf("a push: %+v", w.releases())
	}
	// A person chooses the commit of before, and it stays.
	if err := w.s.Update(t.Context(), Request{Source: Source{Name: "shop"}, Commit: w.hash}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	w.ended()
	for _, hash := range []string{second, w.hash} {
		w.push(hash)
	}
	if last := w.releases(); len(last) != 3 || last[0].Hash != w.hash {
		t.Errorf("an old notice: %+v", last)
	}

	// It does not hold the stack either.
	w.s.waits = []time.Duration{time.Hour}
	w.s.Pushed("shop", w.hash)
	for range 100 {
		w.s.Pushed("shop", w.hash)
	}
	time.Sleep(20 * time.Millisecond)
	if err := w.s.Deploy(t.Context(), Request{Source: Source{Name: "shop", File: appFile, Variables: "A=3\n"}}, docker.ChangeOptions{}); err != nil {
		t.Errorf("a person during an old notice: %v", err)
	}
}

// The server of the repository can send the notice of one that failed again.
func TestANoticeTriesAgain(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	w.automatic()
	second := w.server.Commit("team/shop", "main", "Second", map[string]string{"Dockerfile": appCode})
	w.engine.Set(func(f *dockertest.Fake) { f.BuildErr = docker.ErrBuild })
	if w.push(second); w.releases()[0].State != store.StackFailed {
		t.Fatalf("a push that fails: %+v", w.releases()[0])
	}
	w.engine.Set(func(f *dockertest.Fake) { f.BuildErr = nil })
	if w.push(second); len(w.releases()) != 3 || w.releases()[0].State != store.StackDeployed {
		t.Errorf("the same notice: %+v", w.releases()[0])
	}
}

// The server of the repository sends the notices to the address of the panel. An
// operator could make it send them to any place that it reaches.
func TestAnAdministratorChoosesTheAddressOfThePanel(t *testing.T) {
	w := newWorkshop(t)
	w.create()
	ctx := t.Context()
	if _, err := w.s.SetWebhook(ctx, "shop", WebhookChange{On: true}); codeOf(err) != "webhook.no_address" {
		t.Errorf("before anybody chose one: %v", err)
	}
	if _, err := w.s.SetWebhook(ctx, "shop", WebhookChange{On: true, Address: "http://169.254.169.254"}); codeOf(err) != "webhook.other_address" || len(w.server.Hooks()) != 0 {
		t.Errorf("an operator chooses one: %v, %+v", err, w.server.Hooks())
	}
	if hook, err := w.s.SetWebhook(ctx, "shop", WebhookChange{On: true, Address: "https://panel.example.com/", Chooses: true}); err != nil || hook.Panel != "https://panel.example.com" {
		t.Fatalf("an administrator: %+v, %v", hook, err)
	}
	if off, err := w.s.SetWebhook(ctx, "shop", WebhookChange{}); err != nil || off != (Webhook{Panel: "https://panel.example.com"}) {
		t.Errorf("turning it off: %+v, %v", off, err)
	}
	for _, address := range []string{"", "https://panel.example.com"} {
		if hook, err := w.s.SetWebhook(ctx, "shop", WebhookChange{On: true, Address: address}); err != nil || !strings.HasPrefix(hook.URL, "https://panel.example.com/") {
			t.Errorf("an operator with %q: %+v, %v", address, hook, err)
		}
	}
	if _, err := w.s.SetWebhook(ctx, "shop", WebhookChange{On: true, Address: "https://other.example.com"}); codeOf(err) != "webhook.other_address" {
		t.Errorf("an operator chooses another one: %v", err)
	}
	if now, err := w.s.Webhook(ctx, "shop"); err != nil || !now.Enabled || !strings.HasPrefix(now.URL, "https://panel.example.com/") {
		t.Errorf("the webhook stays: %+v, %v", now, err)
	}
}
