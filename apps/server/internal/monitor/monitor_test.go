package monitor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// bench is a service with one server, whose time is the one of the test.
type bench struct {
	*Service
	t       *testing.T
	now     time.Time
	engine  *dockertest.Fake
	machine Machine
	samples []hostinfo.Sample
	told    []string
}

func newBench(t *testing.T) *bench {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(t.Context(), t.TempDir(), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := &bench{t: t, now: time.Now().UTC().Truncate(time.Minute), engine: &dockertest.Fake{}}
	b.machine = Machine{ID: 1, Name: "main", Engine: b.engine, Samples: func() []hostinfo.Sample { return b.samples }, Changing: func() bool { return false }}
	b.Service = New(Options{
		Store: db, Log: log, UserAgent: "opendeploy/test", Now: func() time.Time { return b.now },
		Network:  &outside.Network{Allow: func(netip.AddrPort) bool { return true }},
		Machines: func() []Machine { return []Machine{b.machine} },
		Notify: func(_ context.Context, notices []notify.Notice) error {
			for _, n := range notices {
				b.told = append(b.told, strings.Join([]string{n.Moment, n.Kind, n.Subject, n.Facts["reason"]}, " "))
			}
			return nil
		},
	})
	return b
}

// look passes some minutes, with a look in each one, and returns what people
// heard.
func (b *bench) look(minutes int) []string {
	b.t.Helper()
	b.told = nil
	for range minutes {
		b.now = b.now.Add(time.Minute)
		if err := b.Look(b.t.Context()); err != nil {
			b.t.Fatal(err)
		}
	}
	return b.told
}

func (b *bench) heard(what string, minutes int, want ...string) {
	b.t.Helper()
	for i, text := range want {
		want[i] = strings.TrimRight(text, " ")
	}
	got := b.look(minutes)
	for i, text := range got {
		got[i] = strings.TrimRight(text, " ")
	}
	if !slices.Equal(got, want) {
		b.t.Errorf("%s: people heard %q, want %q", what, got, want)
	}
}

// uses says how much the server uses from now on.
func (b *bench) uses(cpu float64, memory, disk uint64) {
	b.machine.Samples = func() []hostinfo.Sample {
		return []hostinfo.Sample{
			{Time: b.now.Add(-2 * time.Minute), CPU: &hostinfo.CPU{Percent: 100}},
			{Time: b.now.Add(-30 * time.Second), CPU: &hostinfo.CPU{Percent: cpu - 1}, Memory: &hostinfo.Memory{Total: 1000, Used: memory}},
			{Time: b.now.Add(-10 * time.Second), CPU: &hostinfo.CPU{Percent: cpu + 1}, Storage: &hostinfo.Storage{Total: 100 << 30, Used: disk << 30, Available: (100 - disk) << 30}},
		}
	}
}

func TestTheUseOfAServer(t *testing.T) {
	b := newBench(t)
	b.uses(50, 500, 50)
	b.engine.StatsValue = docker.ContainerStats{CPUPercent: 7, MemoryBytes: 64}
	b.engine.Add(docker.Container{Name: "web"})
	b.engine.Add(docker.Container{Name: "opendeploy-copy-1"})
	b.heard("a server that is fine", 20)
	series, step, points, err := b.Usage(t.Context(), 1, "", LastHour)
	if err != nil || step != time.Minute || len(points) != 20 || *points[3].CPU != 50 || *points[3].CPUMax != 51 || *points[3].Memory != 500 || series.MemoryTotal != 1000 || series.DiskTotal != 100<<30 || *points[3].Disk != 50<<30 {
		t.Fatalf("the history is %+v %v %+v, %v", series, step, points, err)
	}
	// Without a measure of before, nobody knows how much of the processor.
	if _, _, points, err := b.Usage(t.Context(), 1, "web", LastDay); err != nil || len(points) < 2 || *points[len(points)-1].CPU != 7 || *points[0].Memory != 64 {
		t.Errorf("the history of a container is %+v, %v", points, err)
	}
	if _, _, points, err := b.Usage(t.Context(), 1, "opendeploy-copy-1", LastHour); err != nil || points != nil {
		t.Errorf("the panel keeps the history of its own work: %+v, %v", points, err)
	}
	if _, _, points, err := b.Usage(t.Context(), 1, "", LastMonth); err != nil || len(points) == 0 {
		t.Errorf("the history of a month is %+v, %v", points, err)
	}

	// Every minute has to be over the limit.
	b.uses(95, 500, 50)
	b.heard("nine minutes", 9)
	b.heard("ten minutes", 1, "started server_cpu main")
	b.uses(92, 950, 86)
	b.heard("the disk at once, and the memory later", 9, "started server_disk main")
	b.heard("the memory", 1, "started server_memory main")
	b.uses(10, 100, 84)
	b.heard("less, and the disk near its limit", 10, "ended server_memory main", "ended server_cpu main")
	b.uses(10, 100, 82)
	b.heard("the disk too", 3, "ended server_disk main")

	if _, err := b.SetRules(t.Context(), []Rule{{Kind: notify.ServerDisk, Enabled: true, Limit: 50}}); err != nil {
		t.Fatal(err)
	}
	b.heard("another limit", 1, "started server_disk main")
	if _, err := b.SetRules(t.Context(), []Rule{{Kind: notify.ServerDisk, Limit: 50}}); err != nil {
		t.Fatal(err)
	}
	b.heard("an alert that nobody wants", 1)
	if open, past, err := b.Alerts(t.Context(), []int64{1}, 0, 10); err != nil || len(open) != 0 || len(past) != 4 || past[0].Facts["percent"] != "82" || past[0].Facts["free"] != "18.0 GiB" {
		t.Errorf("the alerts are %+v %+v, %v", open, past, err)
	}
	for _, rule := range []Rule{{Kind: "weather"}, {Kind: notify.ServerCPU, Limit: 100, Minutes: 5}, {Kind: notify.ServerCPU, Limit: 50}, {Kind: notify.CertificateEnding, Limit: 90}} {
		var wrong *spec.Error
		if _, err := b.SetRules(t.Context(), []Rule{rule}); !errors.As(err, &wrong) || wrong.Status != http.StatusUnprocessableEntity {
			t.Errorf("the rule %+v is %v", rule, err)
		}
	}
}

func TestAServerThatDoesNotAnswer(t *testing.T) {
	b := newBench(t)
	b.engine.Add(docker.Container{Name: "web", State: docker.StateRunning, Health: "unhealthy"})
	b.heard("a container without health", 1, "started container_unhealthy web")
	b.machine.Problem = "timeout"
	b.heard("three minutes", 3)
	b.heard("four minutes", 1, "started server_offline main")
	b.machine.Problem = ""
	b.engine.Set(func(e *dockertest.Fake) { e.Err = docker.ErrUnavailable })
	b.heard("without its Docker it is the same alert", 5)
	if open, _, err := b.Alerts(t.Context(), []int64{1}, 0, 10); err != nil || len(open) != 2 || open[0].Facts["reason"] != "docker" {
		t.Errorf("the alerts are %+v, %v", open, err)
	}
	b.engine.Set(func(e *dockertest.Fake) { e.Err = nil })
	b.heard("it comes back", 3, "ended server_offline main docker")

	// Somebody already knows it.
	open, _, err := b.Alerts(t.Context(), []int64{1}, 0, 10)
	if err != nil || len(open) != 1 {
		t.Fatalf("the alerts are %+v, %v", open, err)
	}
	b.now = b.now.Add(23 * time.Hour)
	b.heard("the next day", 60, "still container_unhealthy web")
	if err := b.Silence(t.Context(), 1, open[0].ID, "ana"); err != nil {
		t.Fatal(err)
	}
	b.now = b.now.Add(25 * time.Hour)
	b.heard("in silence", 5)
	if err := b.Silence(t.Context(), 1, 999, "ana"); err == nil {
		t.Error("it silenced an alert that does not exist")
	}
}

// starts is an engine as Podman: a container that is in its list as one that
// ended can run already when somebody asks for it.
type starts struct {
	Engine
	state string
	ended time.Time
}

func (s *starts) Container(ctx context.Context, id string) (docker.Container, error) {
	c, err := s.Engine.Container(ctx, id)
	c.State, c.FinishedAt = s.state, s.ended
	return c, err
}

func TestAContainerThatStartsAgainAtOnce(t *testing.T) {
	b := newBench(t)
	c := b.engine.Add(docker.Container{Name: "web", State: docker.StateExited, ExitCode: 5})
	list, err := b.engine.Containers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := b.now
	w := &watched{endings: newEndings(), lastLook: now.Add(-time.Minute)}
	engine := &starts{Engine: b.engine, state: docker.StateRestarting, ended: now.Add(-time.Second)}
	look := func(what string, want map[string]string) {
		t.Helper()
		got, err := w.stopped(t.Context(), engine, list, false, now)
		if err != nil || !maps.Equal(got["web"], want) {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
	end := func() {
		w.endings.note(docker.Event{Type: "container", Action: "die", ID: c.ID, ExitCode: "5", Time: now})
		now = now.Add(time.Second)
	}
	end()
	look("it ended once", nil)
	end()
	end()
	look("it ends again and again", map[string]string{"reason": reasonLoop, "code": "5"})

	// It ended before that look, and it did not start.
	engine.state, now = docker.StateExited, now.Add(time.Minute)
	look("it could not start", map[string]string{"code": "5"})
	now = now.Add(time.Minute)
	look("somebody knows it", map[string]string{"code": "5", factOld: "yes"})
}

func TestTheContainersThatStop(t *testing.T) {
	b := newBench(t)
	b.heard("nothing", 1)
	stopped := func(name string, code int, more func(*docker.Container)) docker.Container {
		c := docker.Container{Name: name, State: docker.StateExited, ExitCode: code, FinishedAt: b.now.Add(30 * time.Second)}
		if more != nil {
			more(&c)
		}
		return b.engine.Add(c)
	}
	stopped("done", 0, nil)
	stopped("failed", 3, nil)
	stopped("old", 3, func(c *docker.Container) { c.FinishedAt = b.now.Add(-time.Hour) })
	stopped("signal", 137, nil)
	stopped("big", 137, func(c *docker.Container) { c.OutOfMemory = true })
	stopped("self", 1, func(c *docker.Container) { c.Self = true })
	stopped("opendeploy-copy-1", 1, nil)
	told := b.look(1)
	slices.Sort(told)
	if want := []string{"started container_stopped big memory", "started container_stopped failed "}; !slices.Equal(told, want) {
		t.Errorf("people heard %q, want %q", told, want)
	}

	// What Docker says tells who stopped it.
	b.waitFollower()
	asked := stopped("asked", 1, nil)
	crashed := stopped("crashed", 143, nil)
	b.happens(asked.ID, "kill", "", 1)
	b.happens(asked.ID, "die", "1", 2)
	b.happens(crashed.ID, "kill", "", 1)
	b.happens(crashed.ID, "start", "", 2)
	b.happens(crashed.ID, "die", "143", 3)
	b.waitEnds(crashed.ID, 1)
	b.heard("one that ended by itself", 1, "started container_stopped crashed")

	loop := b.engine.Add(docker.Container{Name: "loop", State: docker.StateRunning})
	b.happens(loop.ID, "die", "9", 1)
	b.happens(loop.ID, "die", "9", 2)
	b.waitEnds(loop.ID, 2)
	b.heard("it started again two times", 1)
	b.happens(loop.ID, "die", "9", 1)
	b.happens(loop.ID, "die", "9", 1)
	b.waitEnds(loop.ID, 3)
	b.heard("three times", 1, "started container_stopped loop loop")
	b.heard("it stays up", 15, "ended container_stopped loop loop")

	// One that somebody deletes ends in silence, and one that runs is news.
	if err := b.engine.RemoveContainer(t.Context(), "big", docker.RemoveOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.engine.ControlContainer(t.Context(), "failed", docker.ActionStart, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	b.heard("after somebody repairs them", 3, "ended container_stopped failed")

	// What ends in a deployment can be part of it, and what stays that way is
	// news when it ends.
	changing := true
	b.machine.Changing = func() bool { return changing }
	stopped("during", 1, nil)
	b.heard("while the panel changes something", 2)
	changing = false
	b.heard("after it", 1, "started container_stopped during")
}

// happens sends an event of a container, some seconds after now.
func (b *bench) happens(id, action, code string, seconds int) {
	b.engine.Emit(docker.Event{Time: b.now.Add(time.Duration(seconds) * time.Second), Type: "container", Action: action, ID: id, ExitCode: code, Asked: action == "kill"})
}

func (b *bench) waitFollower() {
	b.t.Helper()
	b.until(func() bool { return b.engine.Followers() > 0 })
}

func (b *bench) waitEnds(id string, want int) {
	b.t.Helper()
	b.until(func() bool {
		w := b.watched[1]
		w.endings.mu.Lock()
		defer w.endings.mu.Unlock()
		one := w.endings.byID[id]
		return one != nil && len(one.ends) >= want
	})
}

func (b *bench) until(done func() bool) {
	b.t.Helper()
	for range 500 {
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatal("it did not happen")
}

func draft(kind, target string) CheckDraft {
	return CheckDraft{Name: "shop", Kind: kind, Target: target, Every: 1, Timeout: 2, Tries: 2, Enabled: true}
}

func TestHealthChecks(t *testing.T) {
	b := newBench(t)
	status, page := http.StatusOK, "welcome"
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.UserAgent() != "opendeploy/test" {
			t.Errorf("it asked %s as %q", r.Method, r.UserAgent())
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, page)
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusFound) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "file:///etc/passwd")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	secure := httptest.NewTLSServer(mux)
	defer secure.Close()
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()

	for name, c := range map[string]struct {
		draft  CheckDraft
		change func(*CheckDraft)
		want   string
	}{
		"a page":                  {draft(CheckHTTP, server.URL), nil, ""},
		"its text":                {draft(CheckHTTP, server.URL), func(d *CheckDraft) { d.Text = "welc" }, ""},
		"another text":            {draft(CheckHTTP, server.URL), func(d *CheckDraft) { d.Text = "bye" }, problemText},
		"another status":          {draft(CheckHTTP, server.URL), func(d *CheckDraft) { d.Status = 204 }, problemStatus},
		"a redirection":           {draft(CheckHTTP, server.URL+"/moved"), nil, ""},
		"the redirection itself":  {draft(CheckHTTP, server.URL+"/moved"), func(d *CheckDraft) { d.Status = 302 }, ""},
		"too many of them":        {draft(CheckHTTP, server.URL+"/loop"), nil, problemRedirect},
		"one to a file":           {draft(CheckHTTP, server.URL+"/file"), nil, problemRedirect},
		"a slow page":             {draft(CheckHTTP, server.URL+"/slow"), func(d *CheckDraft) { d.Timeout = 1 }, outside.ProblemTimeout},
		"a certificate of nobody": {draft(CheckHTTP, secure.URL), nil, outside.ProblemCertificate},
		"any certificate":         {draft(CheckHTTP, secure.URL), func(d *CheckDraft) { d.AnyCertificate = true }, ""},
		"a port":                  {draft(CheckTCP, server.Listener.Addr().String()), nil, ""},
		"a closed port":           {draft(CheckTCP, closed.Addr().String()), nil, outside.ProblemConnection},
	} {
		if c.change != nil {
			c.change(&c.draft)
		}
		if got, err := b.TryCheck(t.Context(), 1, 0, c.draft, true, "root"); err != nil || got.Problem != c.want {
			t.Errorf("%s is %+v, %v", name, got, err)
		}
	}

	made, err := b.SaveCheck(t.Context(), 1, 0, draft(CheckHTTP, server.URL+"/moved"), true)
	if err != nil {
		t.Fatal(err)
	}
	b.heard("it works", 2)
	status = http.StatusInternalServerError
	b.heard("one failure", 1)
	b.heard("two failures", 1, "started check_failed shop status")
	status = http.StatusOK
	b.heard("it works again", 3, "ended check_failed shop status")
	if checks, day, _, err := b.Checks(t.Context(), 1); err != nil || len(checks) != 1 || checks[0].State != store.CheckUp || day[made.ID].Total != 7 || day[made.ID].Good != 5 {
		t.Errorf("the checks are %+v %+v, %v", checks, day, err)
	}
	if _, step, points, err := b.CheckHistory(t.Context(), 1, made.ID, false); err != nil || step != 15*time.Minute || len(points) == 0 {
		t.Errorf("its history is %v %+v, %v", step, points, err)
	}

	// Without the health check there is no news.
	status = http.StatusInternalServerError
	b.heard("it fails again", 2, "started check_failed shop status")
	if err := b.DeleteCheck(t.Context(), 1, made.ID); err != nil {
		t.Fatal(err)
	}
	b.heard("after deleting it", 4)
	if open, _, err := b.Alerts(t.Context(), []int64{1}, 0, 10); err != nil || len(open) != 0 {
		t.Errorf("the alerts are %+v, %v", open, err)
	}
	if err := b.DeleteCheck(t.Context(), 1, made.ID); err == nil {
		t.Error("it deleted it twice")
	}
}

func TestACertificateThatIsAboutToEnd(t *testing.T) {
	b := newBench(t)
	c, err := b.SaveCheck(t.Context(), 1, 0, draft(CheckTCP, "example.com:443"), true)
	if err != nil {
		t.Fatal(err)
	}
	c.State, c.CheckedAt, c.CertificateAt = store.CheckUp, b.now.Add(time.Minute), b.now.Add(10*24*time.Hour)
	c.Every = 1440
	if err := b.Store.AddHealthResult(t.Context(), c, true); err != nil {
		t.Fatal(err)
	}
	checks, err := b.Store.HealthChecks(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	j, err := b.problems(t.Context(), b.machine, &watched{}, view{}, usual, nil, b.now)
	if err != nil || len(checks) != 1 || len(j.found) != 1 || j.found[0].kind != notify.CertificateEnding || j.found[0].facts["days"] != "10" {
		t.Errorf("the problems are %+v, %v", j.found, err)
	}
}

func TestWhoVisitsAPrivateNetwork(t *testing.T) {
	b := newBench(t)
	b.Network = &outside.Network{}
	problem := func(err error) string {
		var wrong *spec.Error
		if !errors.As(err, &wrong) {
			return ""
		}
		if len(wrong.Fields) > 0 {
			return wrong.Fields[0].Field + "." + wrong.Fields[0].Code
		}
		return wrong.Code
	}
	inside := draft(CheckHTTP, "http://10.1.2.3:8080/health")
	if _, err := b.SaveCheck(t.Context(), 1, 0, inside, false); problem(err) != "check.private_address" {
		t.Errorf("an operator: %v", err)
	}
	if _, err := b.TryCheck(t.Context(), 1, 0, inside, false, "olga"); problem(err) != "check.private_address" {
		t.Errorf("an operator that tries it: %v", err)
	}
	made, err := b.SaveCheck(t.Context(), 1, 0, inside, true)
	if err != nil || !made.Private {
		t.Fatalf("an administrator: %+v, %v", made, err)
	}
	// It is only for what is in one: another page chooses where it sends the
	// panel, and its name can have another address later.
	public := draft(CheckHTTP, "https://192.0.2.10/")
	public.Name = "public"
	if made, err := b.SaveCheck(t.Context(), 1, 0, public, true); err != nil || made.Private {
		t.Errorf("an administrator with a page of the Internet: %+v, %v", made, err)
	}
	// An operator can change when, and not what.
	inside.Every = 30
	if made, err = b.SaveCheck(t.Context(), 1, made.ID, inside, false); err != nil || !made.Private || made.Every != 30 {
		t.Errorf("another moment: %+v, %v", made, err)
	}
	for name, change := range map[string]func(*CheckDraft){
		"another page": func(d *CheckDraft) { d.Target = "http://10.1.2.3:8080/secrets" },
		"a text":       func(d *CheckDraft) { d.Text = "password" },
		"a status":     func(d *CheckDraft) { d.Status = 403 },
	} {
		other := inside
		change(&other)
		if _, err := b.SaveCheck(t.Context(), 1, made.ID, other, false); problem(err) != "check.private_address" {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := b.TryCheck(t.Context(), 1, made.ID, other, false, "olga"); problem(err) != "check.private_address" {
			t.Errorf("trying %s: %v", name, err)
		}
	}
	if _, err := b.SaveCheck(t.Context(), 1, 0, draft(CheckTCP, "127.0.0.1:22"), true); problem(err) != "target.forbidden_address" {
		t.Errorf("the server itself: %v", err)
	}
	for want, change := range map[string]func(*CheckDraft){
		"name.invalid_format":   func(d *CheckDraft) { d.Name = "" },
		"kind.not_allowed":      func(d *CheckDraft) { d.Kind = "ping" },
		"target.invalid_format": func(d *CheckDraft) { d.Target = "https://ana:secret@example.com" },
		"every.not_allowed":     func(d *CheckDraft) { d.Every = 0 },
		"timeout.not_allowed":   func(d *CheckDraft) { d.Timeout = 60 },
		"tries.not_allowed":     func(d *CheckDraft) { d.Tries = 0 },
		"status.not_allowed":    func(d *CheckDraft) { d.Status = 99 },
		"text.invalid_format":   func(d *CheckDraft) { d.Text = "a\nb" },
		"check.name_taken":      func(d *CheckDraft) { d.Name = "SHOP" },
	} {
		other := draft(CheckHTTP, "http://10.1.2.3/")
		other.Name = "other"
		change(&other)
		if _, err := b.SaveCheck(t.Context(), 1, 0, other, true); problem(err) != want {
			t.Errorf("%s is %v", want, err)
		}
	}
	for _, target := range []string{"file:///etc/passwd", "gopher://example.com", "//example.com", "example.com", "http://", "http://exa mple.com", "http://example.com/#a", "http://example.com:0"} {
		if _, err := b.SaveCheck(t.Context(), 1, 0, draft(CheckHTTP, target), true); problem(err) != "target.invalid_format" {
			t.Errorf("%s is %v", target, err)
		}
	}
}

func TestRunStopsWithThePanel(t *testing.T) {
	b := newBench(t)
	b.look(1)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	stop()
	for _, w := range b.watched {
		w.stop()
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("it did not stop")
	}
}

// A page of a private network does not send the panel to the rest of it.
func TestWhereAPrivatePageSendsThePanel(t *testing.T) {
	b := newBench(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/here", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusFound) })
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.1.2.3/", http.StatusFound)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	b.Network = &outside.Network{Allow: func(address netip.AddrPort) bool { return address.String() == server.Listener.Addr().String() }}
	for path, want := range map[string]string{"/here": "", "/away": outside.ProblemPrivate} {
		if got := b.visit(t.Context(), store.HealthCheck{Kind: CheckHTTP, Target: server.URL + path, Timeout: 1, Private: true}); got.Problem != want {
			t.Errorf("%s is %+v, want %q", path, got, want)
		}
	}
}

// The health checks of a server do not take the time of the others, and the ones
// that had no time are the first ones of the next look.
func TestEachServerHasItsTurns(t *testing.T) {
	b := newBench(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	server := httptest.NewServer(mux)
	defer server.Close()
	other, err := b.Store.CreateServer(t.Context(), store.Server{Name: "Shop", Address: "shop.example.com", Port: 22, Username: "root", HostKey: "ssh-ed25519 AAAA"})
	if err != nil {
		t.Fatal(err)
	}
	const slow = visitsAtOnce + 3
	for i := range slow {
		d := draft(CheckHTTP, server.URL+"/slow")
		d.Name, d.Timeout = fmt.Sprintf("!%03d", i), 1
		if _, err := b.SaveCheck(t.Context(), other.ID, 0, d, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.SaveCheck(t.Context(), 1, 0, draft(CheckHTTP, server.URL), true); err != nil {
		t.Fatal(err)
	}
	visited := func() (mine, others int) {
		all, err := b.Store.HealthChecks(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range all {
			switch {
			case c.CheckedAt.IsZero():
			case c.Server == 1:
				mine++
			default:
				others++
			}
		}
		return mine, others
	}
	for look, want := range []int{visitsAtOnce, slow} {
		ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		err := b.visitAll(ctx, b.now.Add(time.Duration(look)*time.Minute))
		cancel()
		if mine, others := visited(); err != nil || mine != 1 || others != want {
			t.Errorf("after the look %d, %d and %d were visited, want %d: %v", look, mine, others, want, err)
		}
	}
}

func TestHowManyVisitsPeopleWaitFor(t *testing.T) {
	b := newBench(t)
	for i := range triesAtOnce {
		if who := fmt.Sprint("person ", i/triesOfOne); !b.tries.start(who) {
			t.Fatalf("%s cannot try", who)
		}
	}
	_, err := b.TryCheck(t.Context(), 1, 0, draft(CheckTCP, "127.0.0.1:1"), true, "another person")
	var wrong *spec.Error
	if !errors.As(err, &wrong) || wrong.Code != "check.busy" {
		t.Errorf("one visit too many: %v", err)
	}
	b.tries.end("person 0")
	if b.tries.start("person 1") || !b.tries.start("another person") {
		t.Error("the limit of one person is not its own")
	}
}

// A server that somebody else controls says what it wants, and the panel only
// remembers a part.
func TestWhatTheEventsLeave(t *testing.T) {
	now := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	e := newEndings()
	say := func(id, action string, at time.Time) {
		e.note(docker.Event{Type: "container", Action: action, ID: id, ExitCode: "1", Time: at})
	}
	say(strings.Repeat("a", 2000), "die", now)
	e.note(docker.Event{Type: "container", Action: "die", ID: "long", ExitCode: strings.Repeat("1", 2000), Time: now})
	if len(e.byID) != 0 {
		t.Errorf("it remembers %d containers", len(e.byID))
	}
	say("here", "die", now)
	for i := range maxEndings + 10 {
		say(fmt.Sprintf("invented-%d", i), "start", now)
	}
	if len(e.byID) != maxEndings {
		t.Errorf("it remembers %d containers", len(e.byID))
	}
	say("invented-0", "destroy", now)
	say("new", "start", now.Add(unseenTime))
	e.keep([]docker.ContainerSummary{{ID: "here"}}, now.Add(unseenTime+time.Second))
	if _, _, known := e.of("here", now); !known || len(e.byID) != 2 || e.byID["new"] == nil {
		t.Errorf("after a list it remembers %d containers", len(e.byID))
	}
}

func TestAServerWithTooManyAlerts(t *testing.T) {
	b := newBench(t)
	for i := range maxOpen + 5 {
		b.engine.Add(docker.Container{Name: fmt.Sprintf("web-%04d", i), State: docker.StateRunning, Health: "unhealthy"})
	}
	b.engine.Add(docker.Container{Name: strings.Repeat("a", maxSubject+1), State: docker.StateRunning, Health: "unhealthy"})
	for range 2 {
		b.look(1)
		if open, _, err := b.Alerts(t.Context(), []int64{1}, 0, 1); err != nil || len(open) != maxOpen {
			t.Fatalf("%d alerts are open, %v", len(open), err)
		}
	}
	if _, _, points, err := b.Usage(t.Context(), 1, strings.Repeat("a", maxSubject+1), LastHour); err != nil || points != nil {
		t.Errorf("the name that is too long has a history: %+v, %v", points, err)
	}
}

func TestOldImages(t *testing.T) {
	b := newBench(t)
	var old []string
	b.Old = func(context.Context, Machine) ([]string, error) { return old, nil }
	b.uses(50, 500, 50)
	old = []string{"a:1", "b:1", "c:1", "d:1", "e:1", "f:1"}
	b.heard("nobody asked to know it", 2)
	if _, err := b.SetRules(t.Context(), []Rule{{Kind: notify.ImageOutdated, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	b.heard("old images", 2, "started image_outdated main")
	open, _, err := b.Alerts(t.Context(), []int64{1}, 0, 10)
	if err != nil || len(open) != 1 || open[0].Facts["count"] != "6" || open[0].Facts["images"] != "a:1, b:1, c:1, d:1, e:1…" {
		t.Errorf("%+v, %v", open, err)
	}
	old = old[:1]
	b.heard("some are new now", 2)
	b.engine.Fail(docker.ErrUnavailable)
	old = nil
	b.heard("nobody knows", 2)
	b.engine.Fail(nil)
	b.heard("all of them are new", 5, "ended image_outdated main")
}
