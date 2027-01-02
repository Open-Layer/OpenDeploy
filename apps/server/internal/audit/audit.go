// Package audit writes what people do in the panel, and what the panel refuses.
//
// The registry of the API tells it about each request, so an operation that
// changes something is in the log also when nobody thought about it. See
// docs/adr/0016-second-factor-tokens-and-audit.md.
package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// Kept is how long an entry stays.
	Kept = 365 * 24 * time.Hour
	// together is how long the same problem counts as one entry.
	together = time.Hour
	// maxUnknown is how many entries of an hour can be of who the panel does not
	// know. After them, an entry does not say from where or about what, so the
	// equal ones are one: otherwise somebody with many addresses would fill the
	// disk.
	maxUnknown = 100
	// maxProblems is how many entries of an hour can be of what the panel did not
	// do for one user. After them, an entry does not say about what either: a
	// request about each name that somebody invents would be one more.
	maxProblems = 100
	// answerTime is how long somebody has to give what is missing, and maxWaiting
	// how many entries wait for it at most.
	answerTime = 5 * time.Minute
	maxWaiting = 1000
	// maxFacts and maxValue limit what an entry says.
	maxFacts = 12
	maxValue = 200
)

// The actions that are not an operation of the API that changes something.
const (
	// ActionRead is asking for something without permission.
	ActionRead = "access.read"
	// ActionRecover is the command that gives a user a new password from the
	// server.
	ActionRecover = "access.recover"
	// ActionTerminal is opening a terminal, whose method is GET because it is a
	// WebSocket.
	ActionTerminal = "containers.terminal"
	// ActionServerTerminal is opening one on a server.
	ActionServerTerminal = "servers.terminal"
	// ActionFile and ActionDownload are seeing a file of a volume, and taking it.
	ActionFile     = "volumes.file"
	ActionDownload = "volumes.download"
)

// FactOperation is what an ActionRead asked for.
const FactOperation = "operation"

// Facts lists the names of what an entry can say. The interface has a text for
// each one, and a test looks for the others.
var Facts = []string{
	FactOperation, "id", "name", "user", "email", "admin", "disabled", "roles", "recovery_code", "token", "scope", "restart", "days",
	"address", "engine", "fingerprint", "force", "registry", "credentials", "account", "template",
	"stack", "release", "import", "commit", "code", "enabled",
	"container", "container_user", "pod", "image", "recreated", "volume", "file", "network",
	"containers", "images", "volumes", "networks", "build_cache",
	"domain", "domains", "kind", "names", "http", "https", "authority",
	"backup", "copy", "place", "found",
	"version", "access", "check", "channel", "silent", "project", "sandbox", "internet", "public",
}

// Recorder writes the audit log.
type Recorder struct {
	store  *store.Store
	log    *slog.Logger
	remote func(*http.Request) string
	now    func() time.Time

	// waiting has the entries that nobody writes if the rest arrives in time.
	mu       sync.Mutex
	waiting  map[string]*time.Timer
	patience time.Duration
}

// New returns the audit log of a panel. remote says where a request comes from.
func New(db *store.Store, log *slog.Logger, remote func(*http.Request) string) *Recorder {
	return &Recorder{store: db, log: log, remote: remote, now: time.Now, waiting: map[string]*time.Timer{}, patience: answerTime}
}

// Act is what a request does. The parts of the panel that work for it say here
// what they know. Its methods work also without one, as in the tests.
type Act struct {
	op    *spec.Operation
	mu    sync.Mutex
	entry store.AuditEntry
	skip  bool
	over  bool
	// unless and answers are the keys of Unless and Answers.
	unless, answers string
}

type actKey struct{}

// From returns the act of a request, or nil.
func From(ctx context.Context) *Act {
	act, _ := ctx.Value(actKey{}).(*Act)
	return act
}

func (a *Act) change(fn func(e *store.AuditEntry)) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.over {
		fn(&a.entry)
	}
}

// By says who does it. token is the name of the token, or empty.
func (a *Act) By(username, token string) {
	a.change(func(e *store.AuditEntry) { e.User, e.Token, e.Known = username, token, true })
}

// About says whose account somebody tries to use, when the panel does not know
// yet that it is that person.
func (a *Act) About(username string) {
	a.change(func(e *store.AuditEntry) { e.User = username })
}

// On says which server it is about.
func (a *Act) On(server int64, name string) {
	a.change(func(e *store.AuditEntry) { e.Server, e.ServerName = server, name })
}

// Skip says that nothing happened that somebody would look for.
func (a *Act) Skip() { a.change(func(*store.AuditEntry) { a.skip = true }) }

// Unless says that this is half of something, as a password without its code. It
// goes to the log only when nobody does the rest with the same key in a while.
func (a *Act) Unless(key string) { a.change(func(*store.AuditEntry) { a.unless = key }) }

// Answers says that this is the rest of what waits with a key, when it ends well.
func (a *Act) Answers(key string) { a.change(func(*store.AuditEntry) { a.answers = key }) }

// Note says what it is about, as pairs of a name and a value. They go to
// whoever reads the log, so none can be a secret. A second value with the same
// name takes the place of the first one.
func (a *Act) Note(pairs ...any) {
	a.change(func(e *store.AuditEntry) { e.Facts = addFacts(e.Facts, pairs) })
}

func addFacts(facts []store.AuditFact, pairs []any) []store.AuditFact {
	for i := 0; i+1 < len(pairs); i += 2 {
		name, value := fmt.Sprint(pairs[i]), textOf(pairs[i+1])
		// How it ended is the outcome, and what is empty says nothing.
		if name == "failed" || name == "server" || value == "" {
			continue
		}
		if at := slices.IndexFunc(facts, func(f store.AuditFact) bool { return f.Name == name }); at >= 0 {
			facts[at].Value = value
		} else if len(facts) < maxFacts {
			facts = append(facts, store.AuditFact{Name: name, Value: value})
		}
	}
	return facts
}

func textOf(value any) string {
	text := ""
	switch value := value.(type) {
	case nil:
	case bool:
		if value {
			text = "true"
		}
	case []string:
		text = strings.Join(value, ", ")
	default:
		text = fmt.Sprint(value)
	}
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(text, "?"))
	if letters := []rune(text); len(letters) > maxValue {
		text = string(letters[:maxValue]) + "…"
	}
	return text
}

// Watch follows a request, for the registry of the API.
func (r *Recorder) Watch(request *http.Request, op *spec.Operation) (context.Context, func(error)) {
	act := &Act{op: op, entry: store.AuditEntry{Action: op.ID, Remote: r.remote(request)}}
	return context.WithValue(request.Context(), actKey{}, act), func(err error) {
		act.mu.Lock()
		act.over = true
		entry, skip, unless, answers := act.entry, act.skip, act.unless, act.answers
		act.mu.Unlock()
		entry.Outcome, entry.Code = outcomeOf(op, err)
		if answers != "" && err == nil {
			r.answered(answers)
		}
		if len(entry.Facts) == 0 {
			// It ended before the operation could say anything.
			entry.Facts = addFacts(nil, pathFacts(request, op))
		}
		if skip || !worth(op, &entry) {
			return
		}
		if unless != "" && r.wait(unless, entry) {
			return
		}
		// The client can be gone by now.
		r.Write(context.WithoutCancel(request.Context()), entry)
	}
}

// wait writes an entry later, unless somebody answers with its key before. It
// says whether it does: with too many of them, the entry does not wait.
func (r *Recorder) wait(key string, entry store.AuditEntry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waiting[key] != nil {
		return true
	}
	if len(r.waiting) >= maxWaiting {
		return false
	}
	entry.At = r.now()
	r.waiting[key] = time.AfterFunc(r.patience, func() {
		r.answered(key)
		r.Write(context.Background(), entry)
	})
	return true
}

func (r *Recorder) answered(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if timer := r.waiting[key]; timer != nil {
		timer.Stop()
		delete(r.waiting, key)
	}
}

var pathParam = regexp.MustCompile(`\{([a-z]+)\}`)

// pathFacts says what a request was about as its path does.
func pathFacts(r *http.Request, op *spec.Operation) (pairs []any) {
	for _, found := range pathParam.FindAllStringSubmatch(op.Path, -1) {
		// Whoever has the key of a webhook is close to use it.
		if name := found[1]; slices.Contains(Facts, name) {
			pairs = append(pairs, name, r.PathValue(name))
		}
	}
	return pairs
}

// worth decides whether the end of a request goes to the log. It is the only
// place that leaves something out.
func worth(op *spec.Operation, entry *store.AuditEntry) bool {
	refused := entry.Outcome == store.AuditRefused && slices.Contains([]string{"auth.forbidden", "auth.session_only", "server.not_found"}, entry.Code)
	switch {
	case op.Changes():
		// A page that stays open after its session asks again and again.
		return entry.Known || op.Permission == spec.Public || entry.Code != "auth.required"
	case refused && entry.Known:
		entry.Facts = append([]store.AuditFact{{Name: FactOperation, Value: op.ID}}, entry.Facts...)
		entry.Action = ActionRead
		return true
	}
	return false
}

// outcomeOf says how an operation ended. The code only has words of the panel: a
// text of whoever asks could be a password, and with another one each time the log
// would grow without an end.
func outcomeOf(op *spec.Operation, err error) (outcome, code string) {
	var visible *spec.Error
	switch {
	case err == nil:
		return store.AuditDone, ""
	case errors.As(err, &visible) && visible.Status < http.StatusInternalServerError:
		code = visible.Code
		if len(visible.Fields) > 0 {
			// It says more than that the request is not valid.
			if field, own := op.Own(visible.Fields[0].Field); own {
				code = field + "." + visible.Fields[0].Code
			}
		}
		return store.AuditRefused, code
	case errors.As(err, &visible):
		return store.AuditFailed, visible.Code
	}
	return store.AuditFailed, "internal"
}

// Now writes something in the middle of a request, as opening a terminal, which
// ends much later.
func (r *Recorder) Now(ctx context.Context, action string, err error, pairs ...any) {
	act := From(ctx)
	if r == nil || act == nil {
		return
	}
	act.mu.Lock()
	entry := act.entry
	act.mu.Unlock()
	entry.Action, entry.Facts = action, addFacts(slices.Clone(entry.Facts), pairs)
	entry.Outcome, entry.Code = outcomeOf(act.op, err)
	r.Write(context.WithoutCancel(ctx), entry)
}

// Write writes an entry. What it cannot write goes to the log of the panel, and
// does not stop what the person does.
func (r *Recorder) Write(ctx context.Context, entry store.AuditEntry) {
	if entry.At.IsZero() {
		entry.At = r.now()
	}
	since := entry.At.Add(-together)
	switch {
	case !entry.Known:
		if count, err := r.store.CountUnknownAudit(ctx, since); err == nil && count >= maxUnknown {
			entry.Remote, entry.Facts, entry.Server, entry.ServerName = "", nil, 0, ""
		}
	case entry.Outcome != store.AuditDone:
		if count, err := r.store.CountAuditProblems(ctx, entry.User, since); err == nil && count >= maxProblems {
			entry.Remote, entry.Server, entry.ServerName = "", 0, ""
			entry.Facts = slices.DeleteFunc(slices.Clone(entry.Facts), func(f store.AuditFact) bool { return f.Name != FactOperation })
		}
	}
	if err := r.store.AddAudit(ctx, entry, since); err != nil {
		r.log.Error("could not write the audit log", "action", entry.Action, "user", entry.User, "error", err)
	}
}

// List reads the audit log, from the newest to the oldest.
func (r *Recorder) List(ctx context.Context, filter store.AuditFilter) ([]store.AuditEntry, error) {
	return r.store.Audit(ctx, filter)
}

// People lists the names of who is in the audit log.
func (r *Recorder) People(ctx context.Context) ([]string, error) { return r.store.AuditUsers(ctx) }

// KeepClean deletes the old entries, now and every day, until the context ends.
func (r *Recorder) KeepClean(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		if err := r.store.ForgetAudit(ctx, r.now().Add(-Kept)); err != nil && ctx.Err() == nil {
			r.log.Warn("could not delete the old part of the audit log", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
