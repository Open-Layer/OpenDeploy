package upgrade

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

type noRegistries struct{}

func (noRegistries) For(context.Context, int64, string) (*docker.Credentials, error) { return nil, nil }

// ownServer is the server of the panel.
type ownServer struct {
	busy  bool
	held  chan struct{}
	freed chan struct{}
}

func (o *ownServer) HoldPanel(force bool) (func(), error) {
	if o.busy && !force {
		return nil, errors.New("busy")
	}
	o.held <- struct{}{}
	return func() { o.freed <- struct{}{} }, nil
}

func (o *ownServer) WithImage(_ context.Context, _ string, use func(string) (string, error)) error {
	_, err := use("")
	return err
}

type fixture struct {
	*Service
	engine *dockertest.Fake
	own    *ownServer
	latest string
	err    error
	asked  int
	now    time.Time
	logs   *bytes.Buffer
}

func newFixture(t *testing.T, version string) *fixture {
	t.Helper()
	f := &fixture{
		engine: &dockertest.Fake{Panel: &docker.PanelContainer{Name: "opendeploy", Repository: "ghcr.io/open-layer/opendeploy", Installed: true}},
		own:    &ownServer{held: make(chan struct{}, 10), freed: make(chan struct{}, 10)}, latest: "1.3.0", now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), logs: &bytes.Buffer{},
	}
	logger := slog.New(slog.NewTextHandler(f.logs, nil))
	db, err := store.Open(t.Context(), t.TempDir(), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f.Service = New(Options{
		Store: db, Engine: f.engine, Registries: noRegistries{}, Servers: f.own, Image: "host.image", Log: logger, Version: version, Every: time.Millisecond,
		Now: func() time.Time { return f.now },
		Latest: func(context.Context) (string, error) {
			f.asked++
			return f.latest, f.err
		},
	})
	return f
}

func (f *fixture) state(t *testing.T) State {
	t.Helper()
	state, err := f.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// ends says how the upgrade that runs ended.
func (f *fixture) ends(code int, said string) {
	f.engine.Set(func(e *dockertest.Fake) {
		job := &e.Upgrades[len(e.Upgrades)-1]
		job.Running, job.ExitCode, job.Said = false, code, said
	})
}

func (f *fixture) wait(t *testing.T, on chan struct{}) {
	t.Helper()
	select {
	case <-on:
	case <-time.After(5 * time.Second):
		t.Fatal("it did not happen")
	}
}

func TestVersions(t *testing.T) {
	for _, one := range []struct {
		version, than string
		want          bool
	}{
		{"1.2.0", "1.1.9", true}, {"1.10.0", "1.9.0", true}, {"2.0.0", "1.99.99", true}, {"1.2.1", "1.2.0", true},
		{"1.2.0", "1.2.0", false}, {"1.1.0", "1.2.0", false}, {"1.2.0", "dev", false}, {"1.3.0-rc.1", "1.2.0", false}, {"", "1.2.0", false}, {"1.3.0", "1.3.0-rc.1", false},
	} {
		if got := newer(one.version, one.than); got != one.want {
			t.Errorf("%q after %q: %v", one.version, one.than, got)
		}
	}
	for _, text := range []string{"1.2", "v1.2.0", "1.2.0 ", "1.2.0; reboot", "01.2.0", "1.2.0\n", "$(id)", "--help", "1.2.1234567"} {
		if Valid(text) {
			t.Errorf("%q is a version", text)
		}
	}
}

func TestAskingForTheLastVersion(t *testing.T) {
	answer := func(w http.ResponseWriter, _ *http.Request) {}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.Header.Get("User-Agent") != "opendeploy/1.2.0" || len(r.Cookies()) != 0 {
			t.Errorf("it asked with %s %v", r.Method, r.Header)
		}
		answer(w, r)
	}))
	defer server.Close()
	network := &outside.Network{Allow: func(netip.AddrPort) bool { return true }}
	client := &http.Client{Transport: network.Transport(false, nil), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for to, want := range map[string]string{
		"https://github.com/Open-Layer/OpenDeploy/releases/tag/v1.3.0": "1.3.0",
		"https://github.com/Open-Layer/OpenDeploy/releases":            "",
		"https://github.com/login":                                     "",
		"":                                                             "",
	} {
		answer = func(w http.ResponseWriter, _ *http.Request) {
			if to != "" {
				w.Header().Set("Location", to)
				w.WriteHeader(http.StatusFound)
			}
		}
		got, err := ask(t.Context(), client, server.URL, "opendeploy/1.2.0")
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", to, got, err)
		}
	}
}

func TestLookingForVersions(t *testing.T) {
	f := newFixture(t, "1.2.0")
	if state := f.state(t); state.Newer || state.Latest.Version != "" || !state.ByButton || state.Version != "1.2.0" {
		t.Errorf("a panel that asked nobody: %+v", state)
	}
	f.Round(t.Context())
	if state := f.state(t); !state.Newer || state.Latest.Version != "1.3.0" || !state.Latest.CheckedAt.Equal(f.now) {
		t.Errorf("after asking: %+v", state)
	}
	// Once a day.
	f.now = f.now.Add(23 * time.Hour)
	f.Round(t.Context())
	if f.asked != 1 {
		t.Errorf("it asked %d times", f.asked)
	}
	f.now, f.err = f.now.Add(2*time.Hour), errors.New("no Internet")
	f.Round(t.Context())
	if state := f.state(t); f.asked != 2 || !state.Latest.Failed || !state.Newer {
		t.Errorf("without an answer: %+v, after %d questions", state, f.asked)
	}
	f.err, f.latest = nil, "1.2.0"
	if state, err := f.Check(t.Context()); err != nil || state.Newer || state.Latest.Failed {
		t.Errorf("with the last version: %+v, %v", state, err)
	}
}

func TestWhoUpdatesByHand(t *testing.T) {
	installed := docker.PanelContainer{Name: "opendeploy", Repository: "ghcr.io/open-layer/opendeploy", Installed: true}
	for name, one := range map[string]struct {
		version string
		panel   *docker.PanelContainer
	}{
		"outside of a container":      {"1.2.0", nil},
		"installed in another way":    {"1.2.0", &docker.PanelContainer{Name: "panel", Repository: "ghcr.io/open-layer/opendeploy"}},
		"a build of somebody":         {"dev", &installed},
		"an image without a registry": {"1.2.0", &docker.PanelContainer{Name: "opendeploy", Installed: true}},
	} {
		f := newFixture(t, one.version)
		f.engine.Panel = one.panel
		if state := f.state(t); state.ByButton {
			t.Errorf("%s: %+v", name, state)
		}
		if err := f.Start(t.Context(), "1.3.0", "en", true); !errors.Is(err, ErrByHand) || len(f.engine.Upgrades) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnUpgradeThatFails(t *testing.T) {
	f := newFixture(t, "1.2.0")
	for _, version := range []string{"1.2.0", "1.1.0", "latest", "1.3.0 --port 1"} {
		if err := f.Start(t.Context(), version, "en", false); !errors.Is(err, ErrNotNewer) {
			t.Errorf("%q: %v", version, err)
		}
	}
	f.own.busy = true
	if err := f.Start(t.Context(), "1.3.0", "es", false); err == nil || len(f.engine.Upgrades) != 0 {
		t.Errorf("while something changes: %v", err)
	}
	f.engine.HostErr = docker.ErrNoInstaller
	if err := f.Start(t.Context(), "1.3.0", "es", true); !errors.Is(err, docker.ErrNoInstaller) {
		t.Errorf("an image without the script: %v", err)
	}
	f.wait(t, f.own.held)
	f.wait(t, f.own.freed)

	f.engine.HostErr = nil
	if err := f.Start(t.Context(), "1.3.0", "es", true); err != nil {
		t.Fatal(err)
	}
	f.wait(t, f.own.held)
	want := docker.Upgrade{Repository: "ghcr.io/open-layer/opendeploy", Version: "1.3.0", Language: "es"}
	if last := f.engine.LastChange(); last.Detail != want {
		t.Errorf("the engine received %+v", last)
	}
	if state := f.state(t); state.Upgrading != "1.3.0" || state.Failure != nil {
		t.Errorf("while it runs: %+v", state)
	}
	if err := f.Start(t.Context(), "1.3.0", "es", true); !errors.Is(err, ErrRunning) {
		t.Errorf("two at once: %v", err)
	}
	// The panel is still here, so it did not change.
	f.ends(1, "Stopped: there is no disk")
	f.wait(t, f.own.freed)
	state := f.state(t)
	if state.Upgrading != "" || state.Failure == nil || state.Failure.Version != "1.3.0" || state.Failure.Detail != "Stopped: there is no disk" || !state.Failure.At.Equal(f.now) {
		t.Errorf("after it: %+v %+v", state, state.Failure)
	}
	if job, _ := f.engine.UpgradeJob(t.Context()); job != nil {
		t.Error("its container stays")
	}
	// Trying again forgets it.
	if err := f.Start(t.Context(), "1.3.0", "es", true); err != nil {
		t.Fatal(err)
	}
	f.ends(1, "again")
	f.wait(t, f.own.freed)
}

// The panel that starts finishes what the one of before began.
func TestTheNextPanel(t *testing.T) {
	for name, one := range map[string]struct {
		version string
		code    int
		fails   bool
	}{
		"the new one":                         {"1.3.0", 0, false},
		"the one of before, after going back": {"1.2.0", 1, true},
	} {
		f := newFixture(t, one.version)
		f.engine.Upgrades = []docker.UpgradeJob{{ID: "job", Version: "1.3.0", Running: true}}
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			f.Run(ctx)
			close(done)
		}()
		time.Sleep(10 * time.Millisecond)
		if state := f.state(t); state.Upgrading != "1.3.0" {
			t.Errorf("%s: while the script ends: %+v", name, state)
		}
		f.ends(one.code, "what it said")
		for range 500 {
			if job, _ := f.engine.UpgradeJob(ctx); job == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if state := f.state(t); state.Upgrading != "" || (state.Failure != nil) != one.fails {
			t.Errorf("%s: %+v", name, state)
		}
		stop()
		<-done
		if f.engine.Calls("CloseServerTerminals") != 1 {
			t.Errorf("%s: the terminals that were open stay", name)
		}
		if strings.Contains(f.logs.String(), "what it said") {
			t.Errorf("%s: the log has what the script said", name)
		}
	}
}

// slowEngine looks for the upgrade in a list, and then at its container, as the
// real one. Meanwhile, somebody can delete it.
type slowEngine struct{ *dockertest.Fake }

func (e slowEngine) UpgradeJob(ctx context.Context) (*docker.UpgradeJob, error) {
	listed, err := e.Fake.UpgradeJob(ctx)
	if err != nil || listed == nil {
		return nil, err
	}
	time.Sleep(20 * time.Millisecond)
	if job, err := e.Fake.UpgradeJob(ctx); err != nil || job != nil {
		return job, err
	}
	return nil, docker.ErrNotFound
}

// The panel that starts is deleting what the last upgrade left when somebody asks
// for another one.
func TestAnotherUpgradeAtOnce(t *testing.T) {
	f := newFixture(t, "1.3.0")
	f.Engine = slowEngine{f.engine}
	f.engine.Upgrades = []docker.UpgradeJob{{ID: "job", Version: "1.3.0"}}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		f.Run(ctx)
		close(done)
	}()
	time.Sleep(10 * time.Millisecond)
	if err := f.Start(t.Context(), "1.4.0", "en", false); err != nil {
		t.Errorf("right after the last one: %v", err)
	}
	f.ends(1, "")
	f.wait(t, f.own.freed)
	stop()
	<-done
}
