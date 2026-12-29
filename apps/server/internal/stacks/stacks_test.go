package stacks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
)

// The operations are tested with the API. These tests are about what happens
// when the panel stops.

type log struct {
	mu      sync.Mutex
	content bytes.Buffer
}

func (l *log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.content.Write(p)
}

func (l *log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.content.String()
}

// start opens the service on a data directory, as a start of the panel does.
// stop is what happens when it ends.
func start(t *testing.T, dir string, engine docker.Engine) (s *Service, logs *log, stop func()) {
	t.Helper()
	logs = &log{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	db, err := store.Open(context.Background(), dir, logger)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	uploaded, err := uploads.New(filepath.Join(dir, "code"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s, err = New(ctx, Options{
		Store: db, Server: store.LocalServer, Engine: engine, Registries: registries.NewService(db, box), Key: []byte("only for the tests"), Log: logger,
		Repositories: repositories.NewService(db, box, git.NewClient(nil)), Builds: filepath.Join(dir, "builds"), Uploads: uploaded,
		Explain: func(err error) error { return err },
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, logs, sync.OnceFunc(func() {
		cancel()
		s.Wait(30 * time.Second)
		_ = db.Close()
	})
}

func TestThePanelStopsWhileItDeploys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	engine := &dockertest.Fake{Pulled: []string{"nginx:1"}, StackGate: make(chan struct{})}
	ctx := context.Background()
	s, logs, stop := start(t, dir, engine)
	defer stop()
	request := Request{Source: Source{Name: "shop", File: "services: {web: {image: 'nginx:1'}}"}, New: true}
	if err := s.Deploy(ctx, request, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}

	// Somebody follows it. It ends for them too.
	followed := make(chan Deployment, 100)
	ended := make(chan error, 1)
	go func() {
		ended <- s.Follow(ctx, "shop", func(d Deployment) error { followed <- d; return nil })
	}()
	if first := <-followed; first.State != store.StackDeploying || len(first.Services) != 1 {
		t.Errorf("the deployment is %+v", first)
	}
	// Somebody else follows it, and leaves. That changes nothing.
	left, leave := context.WithCancel(ctx)
	leave()
	if err := s.Follow(left, "shop", func(Deployment) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("somebody who leaves: %v", err)
	}
	if stored, err := s.Store.Stack(ctx, store.LocalServer, "shop"); err != nil || stored.State != store.StackDeploying {
		t.Errorf("stored %+v, %v", stored, err)
	}
	stop()
	if err := <-ended; err != nil {
		t.Errorf("follow: %v", err)
	}
	var last Deployment
	for len(followed) > 0 {
		last = <-followed
	}
	if last.State != store.StackInterrupted || last.FinishedAt.IsZero() {
		t.Errorf("it ended as %+v", last)
	}
	if !strings.Contains(logs.String(), "because the panel stops") {
		t.Errorf("the log: %s", logs)
	}
	var visible *spec.Error
	if err := s.Deploy(ctx, request, docker.ChangeOptions{}); !errors.As(err, &visible) || visible.Code != "panel.stopping" {
		t.Errorf("a deployment after the stop: %v", err)
	}

	// The next start knows it, and can deploy the stack.
	engine.Set(func(f *dockertest.Fake) { f.StackGate = nil })
	s, _, stop = start(t, dir, engine)
	defer stop()
	shop, err := s.Get(ctx, "shop")
	if err != nil || shop.State != store.StackInterrupted || shop.Deployment == nil || len(shop.Deployment.Services) != 0 {
		t.Errorf("after the start: %+v, %v", shop, err)
	}
	request.New = false
	if err := s.Deploy(ctx, request, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Follow(ctx, "shop", func(d Deployment) error { last = d; return nil }); err != nil || last.State != store.StackDeployed {
		t.Errorf("again: %+v, %v", last, err)
	}
}

func TestThePanelStopsWithoutTimeToFinish(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	engine := &dockertest.Fake{}
	s, _, stop := start(t, dir, engine)
	// As if somebody turned off the server: nobody writes how it ended.
	if _, err := s.Store.CreateStack(context.Background(), store.LocalServer, "shop", "services: {}", ""); err != nil {
		t.Fatal(err)
	}
	stop()
	s, logs, stop := start(t, dir, engine)
	defer stop()
	if stored, err := s.Store.Stack(context.Background(), store.LocalServer, "shop"); err != nil || stored.State != store.StackInterrupted {
		t.Errorf("stored %+v, %v", stored, err)
	}
	if !strings.Contains(logs.String(), "stacks=1") {
		t.Errorf("the log: %s", logs)
	}
}

func TestADeploymentThatLosesItsServer(t *testing.T) {
	lost := fmt.Errorf("%w: %w", docker.ErrUnavailable, &remote.Error{Problem: remote.Lost})
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"in the middle":                    {&docker.ServiceError{Service: "web", Reason: lost}, store.StackInterrupted},
		"after going back":                 {&docker.ServiceError{Service: "web", Reason: lost, Restored: true}, store.StackFailed},
		"the server works, and not Docker": {&remote.Error{Problem: remote.NoSocket}, store.StackFailed},
		"something else":                   {docker.ErrUnavailable, store.StackFailed},
	} {
		engine := &dockertest.Fake{Pulled: []string{"nginx:1"}, ChangeErr: tc.err}
		s, _, stop := start(t, filepath.Join(t.TempDir(), "data"), engine)
		request := Request{Source: Source{Name: "shop", File: "services: {web: {image: 'nginx:1'}}"}, New: true}
		if err := s.Deploy(context.Background(), request, docker.ChangeOptions{}); err != nil {
			t.Fatal(err)
		}
		var last Deployment
		if err := s.Follow(context.Background(), "shop", func(d Deployment) error { last = d; return nil }); err != nil {
			t.Fatal(err)
		}
		if last.State != tc.want || last.Problem == nil {
			t.Errorf("%s: it ended as %+v, want %s", name, last, tc.want)
		}
		stop()
	}
}

func TestADownloadAddsItsLayers(t *testing.T) {
	engine := &dockertest.Fake{PullProgress: []docker.PullProgress{
		{Layer: "a", Step: docker.PullWaiting}, {Layer: "a", Step: docker.PullDownloading, Current: 4, Total: 10},
		{Layer: "b", Step: docker.PullDownloading, Current: 5, Total: 100}, {Layer: "a", Step: docker.PullVerifying},
		{Layer: "a", Step: docker.PullExtracting, Current: 1, Total: 50}, {Layer: "c", Step: docker.PullDone},
	}}
	s, _, stop := start(t, filepath.Join(t.TempDir(), "data"), engine)
	defer stop()
	d := newDeployment(context.Background(), store.Stack{}, docker.StackSpec{Services: []docker.StackService{{Name: "web"}, {Name: "worker"}, {Name: "db"}}}, 0)
	var seen []Progress
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			value, changed := d.look()
			seen = append(seen, value.Services...)
			if value.State == store.StackDeployed {
				return
			}
			<-changed
		}
	}()
	if err := s.pull(d, "nginx:1", []string{"web", "worker"}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	value, _ := d.look()
	if value.Services[0] != (Progress{Service: "web", Step: docker.StepWaiting}) || value.Services[1].Service != "worker" {
		t.Errorf("after the download: %+v", value.Services)
	}
	d.change(func(value *Deployment) { value.State = store.StackDeployed })
	<-done
	for _, p := range seen {
		if p.Current > p.Total || p.Total > 110 || (p.Service == "db" && p.Step != docker.StepWaiting) {
			t.Errorf("a wrong step: %+v", p)
		}
	}
}

func TestOnlyWhatRunsCanBeUnhealthy(t *testing.T) {
	var summary Summary
	summarize(&summary, []docker.ContainerSummary{
		{Name: "a", State: docker.StateRunning, Health: "healthy"},
		{Name: "b", State: docker.StateRunning, Health: "unhealthy"},
		{Name: "c", State: "exited", Health: "unhealthy"},
	})
	if summary.Containers != 3 || summary.Running != 2 || summary.Unhealthy != 1 {
		t.Errorf("%+v", summary)
	}
}

// Who looks at a stack at any moment sees one state, and not the one of the
// database next to the one of the memory.
func TestAStackAndItsDeploymentAgree(t *testing.T) {
	engine := &dockertest.Fake{}
	engine.Pulled = []string{"nginx:1"}
	engine.ChangeErr = docker.ErrDenied
	s, _, stop := start(t, t.TempDir(), engine)
	defer stop()
	ctx := context.Background()

	for i := range 40 {
		request := Request{Source: Source{Name: "shop", File: "services: {web: {image: 'nginx:1'}}"}, New: i == 0}
		for err := s.Deploy(ctx, request, docker.ChangeOptions{}); err != nil; err = s.Deploy(ctx, request, docker.ChangeOptions{}) {
			var busy *spec.Error
			if !errors.As(err, &busy) || busy.Code != "stack.busy" {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
		for {
			got, err := s.Get(ctx, "shop")
			if err != nil {
				t.Fatal(err)
			}
			if got.State != got.Deployment.State {
				t.Fatalf("the stack is %s and its deployment is %s", got.State, got.Deployment.State)
			}
			if got.State == store.StackDeploying {
				continue
			}
			if got.State != store.StackFailed || got.Deployment.Problem == nil || got.Deployment.FinishedAt.IsZero() {
				t.Fatalf("the deployment ended as %+v", got.Deployment)
			}
			break
		}
	}
}

// Anybody could have put there the image of a service with access to the server,
// so the panel downloads it again. With pull_policy: never, the file says that
// the one of the server is the good one.
func TestAnImageThatIsNotSure(t *testing.T) {
	for policy, want := range map[string]int{"": 1, ", pull_policy: missing": 1, ", pull_policy: never": 0} {
		engine := &dockertest.Fake{Pulled: []string{"agent:1", "nginx:1"}, Unsure: []string{"agent:1", "nginx:1"}}
		s, _, stop := start(t, t.TempDir(), engine)
		file := "services: {agent: {image: 'agent:1', privileged: true" + policy + "}, web: {image: 'nginx:1'}}"
		if err := s.Deploy(t.Context(), Request{Source: Source{Name: "shop", File: file}, New: true}, docker.ChangeOptions{AllowHostAccess: true}); err != nil {
			t.Fatal(err)
		}
		for got, err := s.Get(t.Context(), "shop"); err != nil || got.State != store.StackDeployed; got, err = s.Get(t.Context(), "shop") {
			if err != nil || got.State == store.StackFailed {
				t.Fatalf("%q: %+v, %v", policy, got.Deployment, err)
			}
			time.Sleep(time.Millisecond)
		}
		stop()
		var pulled []string
		for _, change := range engine.Changes {
			if change.Method == "PullImage" {
				pulled = append(pulled, change.Target)
			}
		}
		if len(pulled) != want || want == 1 && pulled[0] != "agent:1" {
			t.Errorf("%q: it downloaded %q", policy, pulled)
		}
	}
}
