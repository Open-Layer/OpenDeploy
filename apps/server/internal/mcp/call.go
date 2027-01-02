package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
)

// maxText is how much of an answer an agent receives. It pays for each word that
// it reads.
const maxText = 100_000

// follows says how to read an operation that answers with a stream, because a
// tool answers once.
type follows struct {
	// first ends with the first event. The answer is the last one that arrived.
	first bool
	// wait lets the agent choose how long to wait for the end.
	wait bool
	// whole waits for the end, because the work stops with its stream. The answer
	// only says that it ended.
	whole bool
	// text writes an event as a text, and the tool returns the end of all of
	// them. Without it, they are JSON.
	text func(event json.RawMessage) string
}

// times are how long the panel waits. The tests make them shorter.
type times struct {
	// longest is how long a tool follows a stream. Many agents do not wait for a
	// tool more than a minute.
	longest time.Duration
	// whole is how long it follows one that has to end.
	whole time.Duration
	// silence is how long a stream can say nothing after its start, and pause
	// after an event, until the panel takes what it has for everything.
	silence, pause time.Duration
	// patience is how long the answer can take before the panel says that it
	// works on it, and heartbeat how often it says it again.
	patience, heartbeat time.Duration
}

var usual = times{longest: 50 * time.Second, whole: 30 * time.Minute, silence: 3 * time.Second, pause: 700 * time.Millisecond, patience: 5 * time.Second, heartbeat: 15 * time.Second}

// inside returns the request that runs an operation for the agent of another
// request. It has its token and the address of its client, and never a cookie.
func (s *Server) inside(ctx context.Context, r *http.Request, op *spec.Operation, arguments map[string]json.RawMessage) (*http.Request, error) {
	request, err := s.registry.NewRequest(ctx, op, arguments)
	if err != nil {
		return nil, err
	}
	request.Host, request.RemoteAddr, request.TLS = r.Host, r.RemoteAddr, r.TLS
	request.Header.Set("Authorization", r.Header.Get("Authorization"))
	request.Header.Set("User-Agent", r.UserAgent())
	return request, nil
}

// ask runs an operation that answers once.
func (s *Server) ask(ctx context.Context, r *http.Request, op *spec.Operation, arguments map[string]json.RawMessage) (*reply, error) {
	request, err := s.inside(ctx, r, op, arguments)
	if err != nil {
		return nil, err
	}
	out := &reply{header: http.Header{}, status: http.StatusOK}
	s.api.ServeHTTP(out, request)
	return out, nil
}

// permissions returns what the token of a request can do.
func (s *Server) permissions(r *http.Request) ([]string, error) {
	out, err := s.ask(r.Context(), r, s.registry.Operation("auth.session"), nil)
	if err != nil {
		return nil, err
	}
	if out.status != http.StatusOK {
		return nil, out.problem()
	}
	var session struct {
		Permissions []string `json:"permissions"`
	}
	err = json.Unmarshal(out.body.Bytes(), &session)
	return session.Permissions, err
}

// call runs a tool.
func (s *Server) call(w http.ResponseWriter, r *http.Request, in message, now bool) {
	var params struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}
	wrong := http.StatusOK
	if now {
		wrong = http.StatusBadRequest
	}
	if err := json.Unmarshal(in.Params, &params); err != nil {
		answer(w, wrong, in.ID, nil, fail(0, codeParams, "the arguments of a tool are an object"))
		return
	}
	at := slices.IndexFunc(s.tools, func(t *tool) bool { return t.name == params.Name })
	if at < 0 {
		answer(w, wrong, in.ID, nil, fail(0, codeParams, "there is no such tool"))
		return
	}

	// Some tools take minutes. When the answer takes long, it is a stream that
	// says from time to time that it is still there: otherwise what is between
	// the two ends would take the connection for dead.
	control := http.NewResponseController(w)
	_ = control.SetReadDeadline(time.Time{})
	_ = control.SetWriteDeadline(time.Time{})
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	done := make(chan map[string]any, 1)
	go func() { done <- s.run(ctx, r, s.tools[at], params.Arguments) }()

	finish := func(result map[string]any) []byte {
		if now {
			result["resultType"] = "complete"
		}
		return encode(in.ID, result, nil)
	}
	write := func(text []byte) bool {
		_ = control.SetWriteDeadline(time.Now().Add(20 * time.Second))
		_, err := w.Write(text)
		return err == nil && control.Flush() == nil
	}
	patience := s.times.patience
	if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		patience = 24 * time.Hour
	}
	select {
	case <-r.Context().Done():
		return
	case result := <-done:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		write(finish(result))
		return
	case <-time.After(patience):
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	ticker := time.NewTicker(s.times.heartbeat)
	defer ticker.Stop()
	for alive := write([]byte(": working\n\n")); alive; {
		select {
		case <-r.Context().Done():
			return
		case result := <-done:
			write(slices.Concat([]byte("event: message\ndata: "), finish(result), []byte("\n\n")))
			return
		case <-ticker.C:
			alive = write([]byte(": working\n\n"))
		}
	}
}

// run returns the result of a tool. What the API refuses is a result too, with
// its code, so the agent can do something about it.
func (s *Server) run(ctx context.Context, r *http.Request, t *tool, arguments map[string]json.RawMessage) (result map[string]any) {
	defer func() {
		if crash := recover(); crash != nil {
			s.log.Error("panic while running a tool", "tool", t.name, "panic", crash, "stack", string(debug.Stack()))
			result = resultOf("the server could not complete the request", true)
		}
	}()
	text, err := s.work(ctx, r, t, arguments)
	if ctx.Err() != nil {
		// Nobody waits for it.
		return resultOf("canceled", true)
	}
	if err != nil {
		return resultOf(explain(s.registry.ProblemOf(r, err)), true)
	}
	return resultOf(text, false)
}

func resultOf(text string, failed bool) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": failed}
}

// explain writes a problem of the API for an agent.
func explain(p spec.Problem) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s: %s", p.Code, cmp.Or(p.Detail, p.Title))
	for _, field := range p.Errors {
		fmt.Fprintf(&out, "\n- %s: %s", field.Field, cmp.Or(field.Detail, field.Code))
	}
	return out.String()
}

func (s *Server) work(ctx context.Context, r *http.Request, t *tool, sent map[string]json.RawMessage) (string, error) {
	if t.apart {
		ctx = auth.WithoutHostAccess(ctx)
	}
	arguments := map[string]json.RawMessage{}
	properties := t.schema["properties"].(map[string]any)
	for name, value := range sent {
		if properties[name] == nil {
			return "", spec.Invalid(short(name), "unknown", "the tool does not have this argument")
		}
		arguments[name] = value
	}
	for name, value := range t.usual {
		if arguments[name] == nil {
			arguments[name] = json.RawMessage(value)
		}
	}

	for name, values := range t.only {
		var value string
		if raw := arguments[name]; raw != nil && (json.Unmarshal(raw, &value) != nil || !slices.Contains(values, value)) {
			return "", spec.Invalid(name, "not_allowed", "it must be one of: "+strings.Join(values, ", "))
		}
	}

	choice := ""
	if t.choices != nil {
		if json.Unmarshal(arguments[argAction], &choice) != nil || t.operations[choice] == nil {
			return "", spec.Invalid(argAction, "not_allowed", "it must be one of: "+strings.Join(t.choices, ", "))
		}
		delete(arguments, argAction)
	}
	op := t.operations[choice]
	if none := strings.TrimSpace(string(arguments[argServer])); t.server && (none == "" || none == "null") {
		id, err := s.onlyServer(ctx, r)
		if err != nil {
			return "", err
		}
		arguments[argServer] = json.RawMessage(strconv.FormatInt(id, 10))
	}
	if t.follows != nil {
		return s.follow(ctx, r, op, *t.follows, arguments)
	}

	out, err := s.ask(ctx, r, op, arguments)
	switch {
	case err != nil:
		return "", err
	case out.status >= http.StatusMultipleChoices:
		return "", out.problem()
	case out.body.Len() == 0:
		return "Done.", nil
	}
	return start(strings.TrimSpace(out.body.String())), nil
}

// onlyServer is the server of who does not name one.
func (s *Server) onlyServer(ctx context.Context, r *http.Request) (int64, error) {
	out, err := s.ask(ctx, r, s.registry.Operation("servers.list"), nil)
	if err != nil {
		return 0, err
	}
	if out.status != http.StatusOK {
		return 0, out.problem()
	}
	var servers []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(out.body.Bytes(), &servers); err != nil {
		return 0, err
	}
	if len(servers) != 1 {
		return 0, spec.Invalid(argServer, "required", fmt.Sprintf("there are %d servers: list_servers has their numbers", len(servers)))
	}
	return servers[0].ID, nil
}

// follow reads a stream until it ends, until it says nothing for a moment, or
// until the agent does not want to wait more.
func (s *Server) follow(ctx context.Context, r *http.Request, op *spec.Operation, how follows, arguments map[string]json.RawMessage) (string, error) {
	longest := s.times.longest
	if raw := arguments[argWait]; how.wait && raw != nil {
		var seconds *int
		if err := json.Unmarshal(raw, &seconds); err != nil || seconds != nil && (*seconds < 0 || time.Duration(*seconds)*time.Second > longest) {
			return "", spec.Invalid(argWait, "out_of_range", fmt.Sprintf("it is from 0 to %d seconds", int(longest.Seconds())))
		}
		if seconds != nil {
			longest = time.Duration(*seconds) * time.Second
		}
	}
	delete(arguments, argWait)
	switch {
	case how.first:
		longest = min(longest, 3*s.times.silence)
	case how.whole:
		longest = s.times.whole
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	request, err := s.inside(ctx, r, op, arguments)
	if err != nil {
		return "", err
	}
	out := &reply{header: http.Header{}, status: http.StatusOK, events: make(chan event, 1), gone: ctx.Done()}
	ended := make(chan any, 1)
	go func() {
		defer func() { ended <- recover() }()
		s.api.ServeHTTP(out, request)
	}()

	// Only what the answer needs stays in the memory: a log has no limit.
	var (
		got  json.RawMessage
		text ending
	)
	limit, quiet := time.NewTimer(longest), time.NewTimer(s.times.silence)
	defer limit.Stop()
	defer quiet.Stop()
	if how.wait || how.first || how.whole {
		quiet.Stop()
	}
	take := func(e event) error {
		if e.name == "problem" {
			var problem spec.Problem
			_ = json.Unmarshal(e.data, &problem)
			return errorOf(problem)
		}
		if e.name == "" {
			got = e.data
			if how.text != nil {
				text.add(how.text(e.data))
			}
		}
		return nil
	}
	for reading := true; reading; {
		select {
		case e := <-out.events:
			if err := take(e); err != nil {
				return "", err
			}
			if how.first && got != nil || e.name == "end" {
				reading = false
			}
			if how.text != nil {
				quiet.Reset(s.times.pause)
			}
		case crash := <-ended:
			if crash != nil {
				panic(crash)
			}
			// What it wrote last can still be there.
			for left := true; left; {
				select {
				case e := <-out.events:
					if err := take(e); err != nil {
						return "", err
					}
				default:
					left = false
				}
			}
			if out.status >= http.StatusMultipleChoices {
				return "", out.problem()
			}
			reading = false
		case <-limit.C:
			if how.whole {
				return "", spec.NewError(http.StatusGatewayTimeout, "agent.too_long", fmt.Sprintf("it did not end in %s, and it stopped: try again", longest))
			}
			// The first event says how it goes until now, so it is worth a moment
			// more.
			reading = got == nil && !how.first
			how.first = true
			limit.Reset(s.times.silence)
		case <-quiet.C:
			reading = false
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}

	switch {
	case how.whole:
		return "Done.", nil
	case how.text != nil:
		return text.String(), nil
	case got == nil:
		return "Nothing yet.", nil
	}
	return start(string(got)), nil
}

func short(name string) string {
	runes := []rune(name)
	return string(runes[:min(len(runes), 100)])
}

// start and end cut a text that is too long, and say so.
func start(text string) string {
	if len(text) <= maxText {
		return text
	}
	cut := maxText
	for !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + fmt.Sprintf("\n[the answer has %d characters more]", len(text)-cut)
}

// ending keeps the end of a text that can be very long.
type ending struct{ kept []byte }

func (e *ending) add(text string) {
	// One more than what the answer has, so it still knows that it is not all.
	e.kept = append(e.kept, text[max(0, len(text)-maxText-1):]...)
	if extra := len(e.kept) - maxText - 1; extra > maxText {
		e.kept = e.kept[:copy(e.kept, e.kept[extra:])]
	}
}

func (e *ending) String() string {
	text := string(e.kept)
	if text == "" {
		return "It is empty."
	}
	if len(text) <= maxText {
		return text
	}
	cut := len(text) - maxText
	if line := strings.IndexByte(text[cut:], '\n'); line >= 0 && line < 4096 {
		cut += line + 1
	}
	for cut < len(text) && !utf8.RuneStart(text[cut]) {
		cut++
	}
	return "[only the end is here]\n" + text[cut:]
}

// event is one of a stream of the API.
type event struct {
	name string
	data json.RawMessage
}

// reply receives the answer of an operation.
type reply struct {
	mu     sync.Mutex
	header http.Header
	status int
	body   bytes.Buffer
	// events receives the ones of a stream, until who reads them is gone.
	events chan event
	gone   <-chan struct{}
}

func (a *reply) Header() http.Header    { return a.header }
func (a *reply) WriteHeader(status int) { a.status = status }
func (a *reply) Flush()                 {}

func (a *reply) Write(content []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.body.Write(content)
	if a.events == nil || !strings.HasPrefix(a.header.Get("Content-Type"), "text/event-stream") {
		return len(content), nil
	}
	for {
		text, _, complete := bytes.Cut(a.body.Bytes(), []byte("\n\n"))
		if !complete {
			return len(content), nil
		}
		var e event
		for line := range strings.SplitSeq(string(text), "\n") {
			if name, found := strings.CutPrefix(line, "event: "); found {
				e.name = name
			} else if data, found := strings.CutPrefix(line, "data: "); found {
				e.data = json.RawMessage(data)
			}
		}
		a.body.Next(len(text) + 2)
		if e.data == nil {
			continue
		}
		select {
		case a.events <- e:
		case <-a.gone:
			return 0, context.Canceled
		}
	}
}

// problem is the error of an answer.
func (a *reply) problem() error {
	var problem spec.Problem
	if json.Unmarshal(a.body.Bytes(), &problem) != nil || problem.Code == "" {
		return spec.NewError(http.StatusBadGateway, "internal", fmt.Sprintf("the panel answered %d", a.status))
	}
	return errorOf(problem)
}

func errorOf(p spec.Problem) error {
	// The API already wrote it to the log.
	return &spec.Error{Status: p.Status, Code: p.Code, Detail: p.Detail, Fields: p.Errors, Quiet: true}
}
