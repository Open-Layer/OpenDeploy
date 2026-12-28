package audit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

type fixture struct {
	*Recorder
	at time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(context.Background(), t.TempDir(), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fixture{Recorder: New(db, log, func(r *http.Request) string { return r.RemoteAddr }), at: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}
	f.now = func() time.Time { return f.at }
	return f
}

func (f *fixture) all(t *testing.T) []store.AuditEntry {
	t.Helper()
	entries, err := f.List(context.Background(), store.AuditFilter{Limit: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// request runs an operation, as the registry does.
func (f *fixture) request(op *spec.Operation, from string, run func(ctx context.Context) error) {
	r := httptest.NewRequest(op.Method, "/", nil)
	r.RemoteAddr = from
	r.SetPathValue("id", "c0ffee")
	r.SetPathValue("key", "the key of a webhook")
	ctx, ended := f.Watch(r, op)
	ended(run(ctx))
}

// registered gives an operation the fields of an input, as the API does.
func registered(op spec.Operation) *spec.Operation {
	reg := spec.NewRegistry(spec.Info{}, "")
	op.Tag, op.Summary = "Tests", "Is for the tests."
	spec.Handle(reg, op, func(context.Context, *struct {
		ID   string `path:"id"`
		Body struct {
			Name string `json:"name"`
			Tags []struct {
				Color string `json:"color"`
			} `json:"tags"`
			Labels map[string]string `json:"labels"`
		}
	}) (spec.None, error) {
		return spec.None{}, nil
	})
	return reg.Operations()[0]
}

var (
	stop   = registered(spec.Operation{ID: "containers.stop", Method: http.MethodPost, Path: "/containers/{id}/stop", Permission: "containers.run"})
	see    = &spec.Operation{ID: "containers.get", Method: http.MethodGet, Path: "/containers/{id}", Permission: "resources.read"}
	login  = &spec.Operation{ID: "auth.login", Method: http.MethodPost, Path: "/auth/login", Permission: spec.Public}
	notice = &spec.Operation{ID: "webhooks.receive", Method: http.MethodPost, Path: "/hooks/git/{key}", Permission: spec.Public}
)

func TestWhatAnEntrySays(t *testing.T) {
	f := newFixture(t)
	f.request(stop, "192.0.2.1", func(ctx context.Context) error {
		act := From(ctx)
		act.By("ana", "deployments")
		act.On(2, "Shop")
		act.Note("container", "web", "failed", false, "force", false, "credentials", true, "server", 2, "image", "")
		act.Note("container", "shop-web", "names", []string{"a", "b"}, "address", "two\nlines")
		act.Note("place", strings.Repeat("é", 300))
		return nil
	})
	got := f.all(t)[0]
	got.Facts[4].Value = fmt.Sprint(len([]rune(got.Facts[4].Value)))
	want := store.AuditEntry{
		ID: 1, At: f.at, LastAt: f.at, Times: 1, Action: "containers.stop", Outcome: "done", User: "ana", Known: true, Token: "deployments", Remote: "192.0.2.1", Server: 2, ServerName: "Shop",
		Facts: []store.AuditFact{{Name: "container", Value: "shop-web"}, {Name: "credentials", Value: "true"}, {Name: "names", Value: "a, b"}, {Name: "address", Value: "two lines"}, {Name: "place", Value: "201"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestHowAnEntryEnds(t *testing.T) {
	for name, test := range map[string]struct {
		err           error
		outcome, code string
	}{
		"nothing went wrong":        {nil, "done", ""},
		"the panel refused it":      {spec.Conflict("stack.busy", "wait"), "refused", "stack.busy"},
		"a field that is not valid": {spec.Invalid("name", "too_long", "too long"), "refused", "name.too_long"},
		"a field inside a list":     {spec.Invalid("tags[3].color", "required", "it needs one"), "refused", "tags.color.required"},
		// The rest of the name is of whoever asks, and could be a password.
		"a field that nobody knows": {spec.Invalid("hunter2", "unknown", "what is this"), "refused", "request.invalid"},
		"a name inside a field":     {spec.Invalid("labels.hunter2", "too_long", "too long"), "refused", "request.invalid"},
		"Docker does not answer":    {spec.NewError(http.StatusBadGateway, "engine.unreachable", "it does not answer"), "failed", "engine.unreachable"},
		"an error of the panel":     {errors.New("a secret detail"), "failed", "internal"},
	} {
		f := newFixture(t)
		f.request(stop, "192.0.2.1", func(ctx context.Context) error { From(ctx).By("ana", ""); return test.err })
		got := f.all(t)
		if len(got) != 1 || got[0].Outcome != test.outcome || got[0].Code != test.code || len(got[0].Facts) != 1 || got[0].Facts[0] != (store.AuditFact{Name: "id", Value: "c0ffee"}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestWhatIsNotWorthAnEntry(t *testing.T) {
	forbidden := spec.Forbidden("auth.forbidden", "no")
	required := spec.Unauthorized("auth.required", "log in")
	for name, test := range map[string]struct {
		op    *spec.Operation
		known bool
		err   error
		want  int
	}{
		"seeing something":                     {see, true, nil, 0},
		"something that is not there":          {see, true, spec.NotFound("container.not_found", "no"), 0},
		"seeing something without permission":  {see, true, forbidden, 1},
		"a page that stays open":               {see, false, required, 0},
		"a change from a page that stays open": {stop, false, required, 0},
		"a change with a token that ended":     {stop, false, spec.Unauthorized("auth.token_invalid", "no"), 1},
		"a login that did not work":            {login, false, spec.Unauthorized("auth.invalid_credentials", "no"), 1},
	} {
		f := newFixture(t)
		f.request(test.op, "192.0.2.1", func(ctx context.Context) error {
			if test.known {
				From(ctx).By("ana", "")
			}
			return test.err
		})
		if got := f.all(t); len(got) != test.want {
			t.Errorf("%s: %d entries, want %d", name, len(got), test.want)
		}
	}
	f := newFixture(t)
	f.request(notice, "192.0.2.1", func(ctx context.Context) error { From(ctx).Skip(); return nil })
	if got := f.all(t); len(got) != 0 {
		t.Errorf("a notice about another branch: %+v", got)
	}
	f.request(notice, "192.0.2.1", func(context.Context) error { return spec.NotFound("git.no_hook", "no") })
	if got := f.all(t); len(got) != 1 || len(got[0].Facts) != 0 {
		t.Errorf("the key of a webhook is in the audit log: %+v", got)
	}
}

func TestTheSameProblemIsOneEntry(t *testing.T) {
	f := newFixture(t)
	fail := func(from string) {
		f.request(login, from, func(ctx context.Context) error {
			From(ctx).About("ana")
			return spec.Unauthorized("auth.invalid_credentials", "no")
		})
	}
	fail("192.0.2.1")
	f.at = f.at.Add(59 * time.Minute)
	fail("192.0.2.1")
	fail("192.0.2.2")
	f.at = f.at.Add(2 * time.Minute)
	fail("192.0.2.1")
	got := f.all(t)
	if len(got) != 3 || got[2].Times != 2 || got[2].LastAt.Sub(got[2].At) != 59*time.Minute || got[1].Times != 1 || got[0].Times != 1 {
		t.Fatalf("got %+v", got)
	}
	// What worked is always apart.
	for range 3 {
		f.request(stop, "192.0.2.1", func(ctx context.Context) error { From(ctx).By("ana", ""); return nil })
	}
	if got := f.all(t); len(got) != 6 {
		t.Errorf("three times that worked are %d entries", len(got)-3)
	}
}

// Somebody with many addresses cannot fill the disk, and what the people of the
// panel do is still whole.
func TestAStrangerDoesNotFillTheLog(t *testing.T) {
	f := newFixture(t)
	for i := range 3 * maxUnknown {
		f.request(stop, fmt.Sprintf("192.0.%d.%d", i/250, i%250), func(ctx context.Context) error {
			From(ctx).On(int64(i), "")
			return spec.Unauthorized("auth.token_invalid", "no")
		})
	}
	got := f.all(t)
	if len(got) != maxUnknown+1 || got[0].Times != 2*maxUnknown || got[0].Remote != "" {
		t.Fatalf("%d entries, and the last one is %+v", len(got), got[0])
	}
	f.request(stop, "192.0.2.1", func(ctx context.Context) error {
		From(ctx).By("ana", "")
		return spec.Forbidden("auth.forbidden", "no")
	})
	if last := f.all(t)[0]; last.User != "ana" || last.Remote != "192.0.2.1" || len(last.Facts) != 1 {
		t.Errorf("the entry of a user: %+v", last)
	}
}

// Who has a session does not do it either.
func TestAUserDoesNotFillTheLog(t *testing.T) {
	f := newFixture(t)
	remove := &spec.Operation{ID: "volumes.delete", Method: http.MethodDelete, Path: "/volumes/{name}", Permission: "resources.write"}
	refused := func(who string, times int) {
		for i := range times {
			r := httptest.NewRequest(remove.Method, "/", nil)
			r.RemoteAddr = fmt.Sprintf("192.0.2.%d", i%200)
			r.SetPathValue("name", fmt.Sprintf("invented-%d", i))
			ctx, ended := f.Watch(r, remove)
			From(ctx).By(who, "")
			From(ctx).On(int64(i+1), "")
			ended(spec.Forbidden("auth.forbidden", "no"))
		}
	}
	refused("ana", 3*maxProblems)
	got := f.all(t)
	if len(got) != maxProblems+1 || got[0].Times != 2*maxProblems || got[0].User != "ana" || got[0].Remote != "" || got[0].Server != 0 || len(got[0].Facts) != 0 {
		t.Fatalf("%d entries, and the last one is %+v", len(got), got[0])
	}
	// The ones of the others are whole, and so is what works.
	refused("luis", 1)
	f.request(stop, "192.0.2.1", func(ctx context.Context) error { From(ctx).By("ana", ""); return nil })
	if got = f.all(t); got[0].Outcome != store.AuditDone || len(got[0].Facts) != 1 || got[1].User != "luis" || len(got[1].Facts) != 1 {
		t.Errorf("the next entries are %+v", got[:2])
	}
	// The next hour starts again.
	f.at = f.at.Add(together + time.Minute)
	refused("ana", 1)
	if got = f.all(t); len(got[0].Facts) != 1 {
		t.Errorf("after one hour it is %+v", got[0])
	}
}

func TestHalfOfALogin(t *testing.T) {
	f := newFixture(t)
	f.patience = 500 * time.Millisecond
	half := func(who string) {
		f.request(login, "192.0.2.1", func(ctx context.Context) error {
			From(ctx).About(who)
			From(ctx).Unless(who)
			return spec.Unauthorized("auth.code_required", "write the code")
		})
	}
	rest := func(who string, err error) {
		f.request(login, "192.0.2.1", func(ctx context.Context) error {
			From(ctx).Answers(who)
			return err
		})
	}
	half("ana")
	half("luis")
	half("luis")
	rest("ana", nil)
	rest("luis", spec.Unauthorized("auth.code_wrong", "no"))
	if got := f.all(t); len(got) != 2 {
		t.Fatalf("before the time ends there are %+v", got)
	}
	for deadline := time.Now().Add(5 * time.Second); len(f.all(t)) < 3 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
	}
	time.Sleep(f.patience / 4)
	got := f.all(t)
	if len(got) != 3 || got[0].Code != "auth.code_required" || got[0].User != "luis" || got[0].Known || got[0].Times != 1 {
		t.Errorf("the entries are %+v", got)
	}
}

func TestATerminalIsWrittenWhenItOpens(t *testing.T) {
	f := newFixture(t)
	terminal := &spec.Operation{ID: ActionTerminal, Method: http.MethodGet, Path: "/containers/{id}/terminal", Permission: "containers.exec"}
	f.request(terminal, "192.0.2.1", func(ctx context.Context) error {
		From(ctx).By("ana", "")
		From(ctx).Note("container", "web")
		f.Now(ctx, ActionTerminal, nil)
		if got := f.all(t); len(got) != 1 || got[0].Action != ActionTerminal || got[0].Facts[0].Value != "web" {
			t.Errorf("while it is open: %+v", got)
		}
		return nil
	})
	if got := f.all(t); len(got) != 1 {
		t.Errorf("a terminal is %d entries", len(got))
	}
}

func TestTheLogForgetsAfterAYear(t *testing.T) {
	f := newFixture(t)
	did := func() {
		f.request(stop, "192.0.2.1", func(ctx context.Context) error { From(ctx).By("ana", ""); return nil })
	}
	did()
	f.at = f.at.Add(Kept + time.Hour)
	did()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.KeepClean(ctx) }()
	for deadline := time.Now().Add(5 * time.Second); len(f.all(t)) != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the old entry stays")
		}
	}
	cancel()
	<-done
}

// The parts of the panel work also without a request.
func TestWithoutAnAct(t *testing.T) {
	act := From(context.Background())
	act.By("ana", "")
	act.About("ana")
	act.On(1, "")
	act.Note("container", "web")
	act.Skip()
	var recorder *Recorder
	recorder.Now(context.Background(), ActionTerminal, nil)
}
