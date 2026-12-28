package sandboxes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
)

type noRegistries struct{ asked []string }

func (r *noRegistries) For(_ context.Context, server int64, reference string) (*docker.Credentials, error) {
	r.asked = append(r.asked, fmt.Sprint(server, " ", reference))
	return &docker.Credentials{Username: "team"}, nil
}

func newService(t *testing.T) (*Service, *dockertest.Fake, *noRegistries) {
	t.Helper()
	registries := &noRegistries{}
	engine := &dockertest.Fake{InfoValue: docker.Info{CPUs: 4, MemoryBytes: 8 << 30, Runtimes: []string{"runc", "runsc"}}}
	return New(registries), engine, registries
}

var (
	owner = Who{ID: 7}
	other = Who{ID: 8}
	admin = Who{ID: 1, Everything: true}
)

func spec(change func(s *Spec)) Spec {
	s := Spec{Template: "python", SandboxSpec: docker.SandboxSpec{CPUs: 1, Memory: 1 << 29, Life: time.Minute}}
	if change != nil {
		change(&s)
	}
	return s
}

func TestOpen(t *testing.T) {
	ctx := t.Context()
	s, engine, registries := newService(t)
	one, err := s.Open(ctx, 3, engine, owner, spec(nil))
	if err != nil || len(one.Name) != 8 || one.Owner != 7 || one.Image != "python:3.14-slim" {
		t.Fatalf("%+v, %v", one, err)
	}
	if !slices.Equal(registries.asked, []string{"3 python:3.14-slim"}) {
		t.Errorf("the credentials are of %q", registries.asked)
	}
	// The template is not a way to say an image.
	for want, change := range map[error]func(s *Spec){
		ErrTemplate:  func(s *Spec) { s.Template = "python:3.14-slim" },
		ErrImageFree: func(s *Spec) { s.Image = "python:3.14-slim" },
		ErrRuntime:   func(s *Spec) { s.Runtime = "runc" },
		ErrMemory:    func(s *Spec) { s.Memory = 9 << 30 },
		ErrCPUs:      func(s *Spec) { s.CPUs = 4.5 },
	} {
		if _, err := s.Open(ctx, 3, engine, owner, spec(change)); !errors.Is(err, want) {
			t.Errorf("%v, want %v", err, want)
		}
	}
	if one, err := s.Open(ctx, 3, engine, admin, spec(func(s *Spec) { s.Image = "team/tools:1" })); err != nil || one.Image != "team/tools:1" {
		t.Errorf("%+v, %v", one, err)
	}
}

func TestOnlySoManyAtOnce(t *testing.T) {
	ctx := t.Context()
	s, engine, _ := newService(t)
	for range MaxOpen {
		if _, err := s.Open(ctx, 1, engine, owner, spec(nil)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Open(ctx, 1, engine, admin, spec(nil)); !errors.Is(err, ErrTooMany) {
		t.Errorf("one more answered %v", err)
	}
	all, _ := s.List(ctx, engine, owner)
	if err := s.Close(ctx, engine, owner, all[0].Name); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, 1, engine, owner, spec(nil)); err != nil {
		t.Errorf("after closing one: %v", err)
	}

	// The commands have a limit too, and it does not stay taken.
	name := all[1].Name
	wait, started := make(chan struct{}), make(chan struct{}, maxRuns)
	engine.Set(func(f *dockertest.Fake) {
		f.SandboxRun = func(context.Context, string, docker.SandboxRun) (docker.SandboxResult, error) {
			started <- struct{}{}
			<-wait
			return docker.SandboxResult{}, nil
		}
	})
	ended := make(chan error, maxRuns)
	for range maxRuns {
		go func() {
			_, err := s.Run(ctx, engine, owner, name, "ls", nil, time.Second)
			ended <- err
		}()
	}
	for range maxRuns {
		<-started
	}
	if _, err := s.Run(ctx, engine, owner, name, "ls", nil, time.Second); !errors.Is(err, ErrTooBusy) {
		t.Errorf("one more command answered %v", err)
	}
	close(wait)
	for range maxRuns {
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}
	if _, err := s.Run(ctx, engine, owner, name, "ls", nil, time.Second); err != nil {
		t.Errorf("after they ended: %v", err)
	}
}

func TestTheSandboxOfSomebodyElseDoesNotExist(t *testing.T) {
	ctx := t.Context()
	s, engine, _ := newService(t)
	if _, err := s.Open(ctx, 1, engine, owner, spec(func(s *Spec) { s.Name = "mine" })); err != nil {
		t.Fatal(err)
	}
	for what, try := range map[string]func(who Who) error{
		"get":   func(who Who) error { _, err := s.Get(ctx, engine, who, "mine"); return err },
		"run":   func(who Who) error { _, err := s.Run(ctx, engine, who, "mine", "ls", nil, time.Second); return err },
		"write": func(who Who) error { return s.Write(ctx, engine, who, "mine", "a", nil, false) },
		"read":  func(who Who) error { _, err := s.Read(ctx, engine, who, "mine", "a"); return err },
		"close": func(who Who) error {
			if who == admin {
				return nil
			}
			return s.Close(ctx, engine, who, "mine")
		},
	} {
		if err := try(other); !errors.Is(err, docker.ErrNotFound) {
			t.Errorf("%s by somebody else answered %v", what, err)
		}
		if err := try(admin); err != nil {
			t.Errorf("%s by an administrator answered %v", what, err)
		}
	}
	if list, err := s.List(ctx, engine, other); err != nil || len(list) != 0 {
		t.Errorf("%+v, %v", list, err)
	}
}

// The code in a sandbox can stop its clock. Its time ends anyway.
func TestASandboxThatDoesNotEnd(t *testing.T) {
	ctx := t.Context()
	s, engine, _ := newService(t)
	for _, name := range []string{"old", "ending", "young"} {
		if _, err := s.Open(ctx, 1, engine, owner, spec(func(s *Spec) { s.Name = name })); err != nil {
			t.Fatal(err)
		}
	}
	engine.Set(func(f *dockertest.Fake) {
		f.OpenSandboxes[0].Until = time.Now().Add(-time.Minute)
		f.OpenSandboxes[1].Until = time.Now().Add(-time.Second)
	})
	for name, want := range map[string]error{"old": docker.ErrNotFound, "ending": docker.ErrNotFound, "young": nil} {
		if _, err := s.Run(ctx, engine, owner, name, "ls", nil, time.Second); !errors.Is(err, want) {
			t.Errorf("running in %s: %v", name, err)
		}
	}
	if err := s.Write(ctx, engine, owner, "old", "a", nil, false); !errors.Is(err, docker.ErrNotFound) {
		t.Errorf("writing: %v", err)
	}

	working, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		s.CloseOld(working, slog.New(slog.DiscardHandler), func() []Machine { return []Machine{{ID: 1, Engine: engine}} })
		close(done)
	}()
	left := func() (names []string) {
		all, _ := s.List(ctx, engine, admin)
		for _, one := range all {
			names = append(names, one.Name)
		}
		slices.Sort(names)
		return names
	}
	for deadline := time.Now().Add(5 * time.Second); len(left()) == 3 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
	}
	stop()
	<-done
	// One that just ended has a moment to go by itself.
	if names := left(); !slices.Equal(names, []string{"ending", "young"}) {
		t.Errorf("%v stay", names)
	}
	engine.Set(func(f *dockertest.Fake) {
		f.OpenSandboxes[0].Until = time.Now().Add(-time.Minute)
		f.ChangeErr = errors.New("busy")
	})
	if err := closeOld(ctx, engine, time.Now()); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Errorf("one that cannot be deleted: %v", err)
	}
}

func TestPlace(t *testing.T) {
	for file, want := range map[string]string{
		"main.py": "/workspace/main.py", "./a//b": "/workspace/a/b", "../etc/x": "/etc/x", "/tmp/../etc": "/etc", "-rf": "/workspace/-rf", "../../..": "/",
	} {
		if got := place(file); got != want {
			t.Errorf("place(%q) = %q, want %q", file, got, want)
		}
	}
}
