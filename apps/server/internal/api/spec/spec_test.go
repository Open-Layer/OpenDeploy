package spec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type Owner struct {
	Email string `json:"email" pattern:"^[^@]+@[^@]+$" doc:"The address of the owner."`
}

type Widget struct {
	ID    string            `json:"id" doc:"The identifier of the widget."`
	Name  string            `json:"name"`
	Size  string            `json:"size,omitempty" enum:"small,large"`
	Tags  []string          `json:"tags,omitempty"`
	Owner *Owner            `json:"owner"`
	Meta  map[string]string `json:"meta,omitempty"`
	Count int               `json:"count,omitempty"`
	Made  time.Time         `json:"made"`
}

type NewWidget struct {
	Name  string   `json:"name" minLength:"2" maxLength:"10"`
	Size  string   `json:"size,omitempty" enum:"small,large"`
	Tags  []string `json:"tags,omitempty" maxItems:"2"`
	Owner *Owner   `json:"owner,omitempty"`
	Count int      `json:"count,omitempty" minimum:"1" maximum:"5"`
}

type WidgetEvent struct {
	Seq int `json:"seq"`
}

type listInput struct {
	All   bool     `query:"all" doc:"Include the hidden widgets."`
	Limit int      `query:"limit" minimum:"1" maximum:"100"`
	Tags  []string `query:"tag"`
}

type idInput struct {
	ID string `path:"id"`
}

type createInput struct {
	Body NewWidget
}

type roleKey struct{}

var made = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

// newTestRegistry builds a small API that uses every kind of operation.
func newTestRegistry(t *testing.T) (*Registry, *[]error) {
	t.Helper()
	reg := NewRegistry(Info{Title: "Widgets", Version: "1.2.3", Description: "A test API."}, "/api/v1")
	reg.Tags = []Tag{{Name: "Widgets", Description: "Things."}, {Name: "Meta"}}
	reg.Session("session", "Session-Key")
	reg.DeclareValues("sizes", []string{"small", "large"})
	reg.RequestID = func(context.Context) string { return "req-1" }
	var reported []error
	reg.Report = func(_ *http.Request, _ *Operation, err error) { reported = append(reported, err) }
	reg.Authorizer = func(r *http.Request, op *Operation) (context.Context, error) {
		if op.Permission == Public {
			return nil, nil
		}
		role := r.Header.Get("X-Role")
		if role == "" {
			return nil, Unauthorized("auth.required", "log in first")
		}
		if op.Permission == "widgets.write" && role != "admin" {
			return nil, Forbidden("auth.forbidden", "your role cannot do this")
		}
		return context.WithValue(r.Context(), roleKey{}, role), nil
	}

	Handle(reg, Operation{ID: "meta.ping", Method: "GET", Path: "/ping", Tag: "Meta", Summary: "Says that the API answers.", Permission: Public},
		func(context.Context, *struct{}) (map[string]string, error) {
			return map[string]string{"status": "ok"}, nil
		})

	Handle(reg, Operation{ID: "widgets.list", Method: "GET", Path: "/widgets", Tag: "Widgets", Summary: "Lists the widgets.", Permission: "widgets.read"},
		func(_ context.Context, in *listInput) ([]Widget, error) {
			if !in.All {
				return nil, nil
			}
			return []Widget{{ID: "w1", Name: "first", Tags: in.Tags, Count: in.Limit, Made: made}}, nil
		})

	Handle(reg, Operation{ID: "widgets.get", Method: "GET", Path: "/widgets/{id}", Tag: "Widgets", Summary: "Returns a widget.", Permission: "widgets.read"},
		func(ctx context.Context, in *idInput) (Widget, error) {
			if in.ID != "w1" {
				return Widget{}, NotFound("widget.not_found", "there is no widget "+in.ID)
			}
			role, _ := ctx.Value(roleKey{}).(string)
			return Widget{ID: "w1", Name: role, Made: made}, nil
		})

	Handle(reg, Operation{ID: "widgets.create", Method: "POST", Path: "/widgets", Tag: "Widgets", Summary: "Creates a widget.", Permission: "widgets.write", Status: http.StatusCreated},
		func(ctx context.Context, in *createInput) (Widget, error) {
			ResponseHeader(ctx).Set("Location", Request(ctx).URL.Path+"/w2")
			return Widget{ID: "w2", Name: in.Body.Name, Size: in.Body.Size, Owner: in.Body.Owner, Made: made}, nil
		})

	Handle(reg, Operation{ID: "widgets.delete", Method: "DELETE", Path: "/widgets/{id}", Tag: "Widgets", Summary: "Deletes a widget.", Permission: "widgets.write"},
		func(context.Context, *idInput) (None, error) { return None{}, nil })

	Handle(reg, Operation{ID: "widgets.break", Method: "POST", Path: "/widgets/{id}/break", Tag: "Widgets", Summary: "Fails.", Permission: "widgets.write"},
		func(context.Context, *idInput) (None, error) { return None{}, errors.New("the disk is on fire") })

	Stream(reg, Operation{ID: "widgets.watch", Method: "GET", Path: "/widgets/{id}/events", Tag: "Widgets", Summary: "Follows a widget.", Permission: "widgets.read"},
		func(_ context.Context, in *idInput) (Run[WidgetEvent], error) {
			if in.ID == "missing" {
				return nil, NotFound("widget.not_found", "there is no such widget")
			}
			return func(send func(WidgetEvent) error) error {
				for seq := 1; seq <= 2; seq++ {
					if err := send(WidgetEvent{Seq: seq}); err != nil {
						return err
					}
				}
				if in.ID == "broken" {
					return Conflict("widget.broken", "the widget broke")
				}
				return nil
			}, nil
		})

	Raw(reg, Operation{ID: "widgets.attach", Method: "GET", Path: "/widgets/{id}/attach", Tag: "Widgets", Summary: "Attaches to a widget.", Description: "A WebSocket.", Permission: "widgets.write"},
		func(w http.ResponseWriter, _ *http.Request, in *idInput) {
			_, _ = w.Write([]byte("attached to " + in.ID))
		})

	return reg, &reported
}

// TestServerErrorsReachTheLog checks which of the errors that the API explains
// are reported. One that whoever made it already wrote to the log is not, so
// something that stays broken does not write a line for each request.
func TestServerErrorsReachTheLog(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"an error of the client", NotFound("widget.not_found", "there is no such widget"), 0},
		{"an error of the server", &Error{Status: http.StatusServiceUnavailable, Code: "widget.unavailable"}, 1},
		{"an error of the server that is quiet", &Error{Status: http.StatusServiceUnavailable, Code: "widget.unavailable", Quiet: true}, 0},
	}
	for _, tc := range cases {
		reg, reported := newTestRegistry(t)
		w := httptest.NewRecorder()
		reg.WriteError(w, httptest.NewRequest(http.MethodGet, "/api/v1/widgets", nil), tc.err)
		if len(*reported) != tc.want {
			t.Errorf("%s: %d reports, want %d: %v", tc.name, len(*reported), tc.want, *reported)
		}
		var visible *Error
		if !errors.As(tc.err, &visible) || w.Code != visible.Status || !strings.Contains(w.Body.String(), visible.Code) {
			t.Errorf("%s: the client got %d %s", tc.name, w.Code, w.Body)
		}
	}
}

type request struct {
	method  string
	path    string
	body    string
	role    string
	content string
}

func do(t *testing.T, reg *Registry, req request) *httptest.ResponseRecorder {
	t.Helper()
	var body *strings.Reader
	if req.body != "" {
		body = strings.NewReader(req.body)
	}
	var r *http.Request
	if body == nil {
		r = httptest.NewRequest(req.method, req.path, nil)
	} else {
		r = httptest.NewRequest(req.method, req.path, body)
		content := req.content
		if content == "" {
			content = "application/json"
		}
		r.Header.Set("Content-Type", content)
	}
	if req.role != "" {
		r.Header.Set("X-Role", req.role)
	}
	w := httptest.NewRecorder()
	reg.Handler().ServeHTTP(w, r)
	return w
}

func problemOf(t *testing.T, w *httptest.ResponseRecorder) Problem {
	t.Helper()
	if got := w.Header().Get("Content-Type"); got != "application/problem+json; charset=utf-8" {
		t.Fatalf("content type = %q, want a problem; body: %s", got, w.Body)
	}
	var problem Problem
	if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
		t.Fatalf("the problem is not JSON: %v; body: %s", err, w.Body)
	}
	if problem.Status != w.Code {
		t.Errorf("the problem says status %d and the answer has %d", problem.Status, w.Code)
	}
	return problem
}

func TestJSONOperation(t *testing.T) {
	reg, _ := newTestRegistry(t)

	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets?all=true&limit=7&tag=a&tag=b", role: "viewer"})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body: %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("content type = %q", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache control = %q", got)
	}
	var widgets []Widget
	if err := json.Unmarshal(w.Body.Bytes(), &widgets); err != nil {
		t.Fatal(err)
	}
	if len(widgets) != 1 || widgets[0].Count != 7 || strings.Join(widgets[0].Tags, ",") != "a,b" {
		t.Errorf("unexpected widgets: %+v", widgets)
	}
}

func TestNilListIsWrittenAsEmptyList(t *testing.T) {
	reg, _ := newTestRegistry(t)
	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets", role: "viewer"})
	if got := strings.TrimSpace(w.Body.String()); got != "[]" {
		t.Errorf("body = %q, want []", got)
	}
}

func TestPathParameterAndContext(t *testing.T) {
	reg, _ := newTestRegistry(t)

	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets/w1", role: "viewer"})
	var widget Widget
	if err := json.Unmarshal(w.Body.Bytes(), &widget); err != nil {
		t.Fatal(err)
	}
	if widget.Name != "viewer" {
		t.Errorf("the operation did not receive the context of the authorizer: %+v", widget)
	}

	w = do(t, reg, request{method: "GET", path: "/api/v1/widgets/nope", role: "viewer"})
	problem := problemOf(t, w)
	if w.Code != http.StatusNotFound || problem.Code != "widget.not_found" || problem.RequestID != "req-1" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}
	if problem.Type != "about:blank" || problem.Title != "Not Found" {
		t.Errorf("unexpected problem: %+v", problem)
	}
}

func TestCreatedStatusAndHeaders(t *testing.T) {
	reg, _ := newTestRegistry(t)
	w := do(t, reg, request{method: "POST", path: "/api/v1/widgets", role: "admin", body: `{"name":"second","owner":{"email":"a@b"}}`})
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, body: %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Location"); got != "/api/v1/widgets/w2" {
		t.Errorf("location = %q", got)
	}
	var widget Widget
	if err := json.Unmarshal(w.Body.Bytes(), &widget); err != nil {
		t.Fatal(err)
	}
	if widget.Name != "second" || widget.Owner == nil || widget.Owner.Email != "a@b" {
		t.Errorf("unexpected widget: %+v", widget)
	}
}

func TestNoContent(t *testing.T) {
	reg, _ := newTestRegistry(t)
	w := do(t, reg, request{method: "DELETE", path: "/api/v1/widgets/w1", role: "admin"})
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Errorf("status = %d, body: %q", w.Code, w.Body)
	}
}

func TestBodyErrors(t *testing.T) {
	reg, _ := newTestRegistry(t)
	reg.MaxBodyBytes = 200

	cases := []struct {
		name    string
		body    string
		content string
		status  int
		code    string
		field   string
		reason  string
	}{
		{name: "missing", status: 400, code: "request.body_required"},
		{name: "not json", body: `{`, status: 400, code: "request.invalid_json"},
		{name: "two documents", body: `{"name":"ab"} {"name":"cd"}`, status: 400, code: "request.invalid_json"},
		{name: "wrong media type", body: `{"name":"ab"}`, content: "text/plain", status: 415, code: "request.unsupported_media_type"},
		{name: "too large", body: `{"name":"` + strings.Repeat("a", 300) + `"}`, status: 413, code: "request.too_large"},
		{name: "unknown field", body: `{"name":"ab","bogus":1}`, status: 422, code: "request.invalid", field: "bogus", reason: "unknown"},
		{name: "wrong type", body: `{"name":5}`, status: 422, code: "request.invalid", field: "name", reason: "invalid_type"},
		{name: "required", body: `{}`, status: 422, code: "request.invalid", field: "name", reason: "required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := do(t, reg, request{method: "POST", path: "/api/v1/widgets", role: "admin", body: tc.body, content: tc.content})
			problem := problemOf(t, w)
			if w.Code != tc.status || problem.Code != tc.code {
				t.Fatalf("got %d %s, want %d %s; body: %s", w.Code, problem.Code, tc.status, tc.code, w.Body)
			}
			if tc.field == "" {
				return
			}
			if len(problem.Errors) != 1 || problem.Errors[0].Field != tc.field || problem.Errors[0].Code != tc.reason {
				t.Errorf("errors = %+v, want %s %s", problem.Errors, tc.field, tc.reason)
			}
		})
	}
}

func TestBodyRules(t *testing.T) {
	reg, _ := newTestRegistry(t)
	w := do(t, reg, request{method: "POST", path: "/api/v1/widgets", role: "admin",
		body: `{"name":"a","size":"huge","tags":["a","b","c"],"owner":{"email":"nope"},"count":9}`})
	problem := problemOf(t, w)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", w.Code)
	}
	want := []FieldError{
		{Field: "name", Code: "too_short"},
		{Field: "size", Code: "not_allowed"},
		{Field: "tags", Code: "too_many"},
		{Field: "owner.email", Code: "invalid_format"},
		{Field: "count", Code: "too_large"},
	}
	if len(problem.Errors) != len(want) {
		t.Fatalf("errors = %+v", problem.Errors)
	}
	for i, expected := range want {
		got := problem.Errors[i]
		if got.Field != expected.Field || got.Code != expected.Code || got.Detail == "" {
			t.Errorf("error %d = %+v, want %+v with a detail", i, got, expected)
		}
	}
}

func TestQueryErrors(t *testing.T) {
	reg, _ := newTestRegistry(t)

	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets?all=maybe", role: "viewer"})
	problem := problemOf(t, w)
	if w.Code != 422 || len(problem.Errors) != 1 || problem.Errors[0].Field != "all" || problem.Errors[0].Code != "invalid_type" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}

	w = do(t, reg, request{method: "GET", path: "/api/v1/widgets?limit=500", role: "viewer"})
	problem = problemOf(t, w)
	if w.Code != 422 || len(problem.Errors) != 1 || problem.Errors[0].Field != "limit" || problem.Errors[0].Code != "too_large" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}
}

func TestUnknownPathAndMethod(t *testing.T) {
	reg, _ := newTestRegistry(t)

	w := do(t, reg, request{method: "GET", path: "/api/v1/nothing"})
	if problem := problemOf(t, w); w.Code != http.StatusNotFound || problem.Code != "request.not_found" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}

	w = do(t, reg, request{method: "POST", path: "/api/v1/ping"})
	if problem := problemOf(t, w); w.Code != http.StatusMethodNotAllowed || problem.Code != "request.method_not_allowed" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}
}

func TestAuthorizer(t *testing.T) {
	reg, _ := newTestRegistry(t)

	if w := do(t, reg, request{method: "GET", path: "/api/v1/ping"}); w.Code != http.StatusOK {
		t.Errorf("a public operation needs no session: %d", w.Code)
	}
	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets"})
	if problem := problemOf(t, w); w.Code != http.StatusUnauthorized || problem.Code != "auth.required" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}
	// The authorizer runs before the request is read, so a viewer learns
	// nothing about what the body should be.
	w = do(t, reg, request{method: "POST", path: "/api/v1/widgets", role: "viewer", body: `{`})
	if problem := problemOf(t, w); w.Code != http.StatusForbidden || problem.Code != "auth.forbidden" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}
}

func TestWithoutAuthorizerOnlyPublicOperationsAnswer(t *testing.T) {
	reg, _ := newTestRegistry(t)
	reg.Authorizer = nil

	if w := do(t, reg, request{method: "GET", path: "/api/v1/ping"}); w.Code != http.StatusOK {
		t.Errorf("status = %d", w.Code)
	}
	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets", role: "admin"})
	if problem := problemOf(t, w); w.Code != http.StatusForbidden || problem.Code != "auth.forbidden" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}
}

func TestInternalErrorsAreHidden(t *testing.T) {
	reg, reported := newTestRegistry(t)
	w := do(t, reg, request{method: "POST", path: "/api/v1/widgets/w1/break", role: "admin"})
	problem := problemOf(t, w)
	if w.Code != http.StatusInternalServerError || problem.Code != "internal" {
		t.Errorf("unexpected problem: %d %+v", w.Code, problem)
	}
	if strings.Contains(w.Body.String(), "fire") {
		t.Errorf("the client saw the cause: %s", w.Body)
	}
	if len(*reported) != 1 || (*reported)[0].Error() != "the disk is on fire" {
		t.Errorf("the error was not reported: %v", *reported)
	}
}

func TestRawOperation(t *testing.T) {
	reg, _ := newTestRegistry(t)
	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets/w9/attach", role: "admin"})
	if got := w.Body.String(); got != "attached to w9" {
		t.Errorf("body = %q", got)
	}
}

// Whoever does not read what it receives would keep the stream, also after its
// session ends.
func TestAClientThatDoesNotReadLosesItsStream(t *testing.T) {
	defer func(before time.Duration) { streamWrite = before }(streamWrite)
	streamWrite = 100 * time.Millisecond
	ended := make(chan error, 1)
	reg := NewRegistry(Info{}, "/api")
	Stream(reg, Operation{ID: "words.follow", Method: "GET", Path: "/words", Tag: "Words", Summary: "Sends words.", Permission: Public},
		func(context.Context, *struct{}) (Run[string], error) {
			return func(send func(string) error) (err error) {
				for err == nil {
					err = send(strings.Repeat("a word ", 10_000))
				}
				ended <- err
				return err
			}, nil
		})
	server := httptest.NewServer(reg.Handler())
	defer server.Close()
	defer server.CloseClientConnections()
	answer, err := http.Get(server.URL + "/api/words")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the stream goes on with a client that does not read")
	}
}

func TestDownload(t *testing.T) {
	reg := NewRegistry(Info{}, "/api")
	reg.Authorizer = func(*http.Request, *Operation) (context.Context, error) { return nil, nil }
	var lock sync.Mutex
	var ended []error
	reg.Watch = func(r *http.Request, _ *Operation) (context.Context, func(error)) {
		return r.Context(), func(err error) {
			lock.Lock()
			defer lock.Unlock()
			ended = append(ended, err)
		}
	}
	Download(reg, Operation{ID: "files.get", Method: http.MethodGet, Path: "/file", Tag: "t", Summary: "s", Permission: "p"}, func(_ context.Context, in *struct {
		How string `query:"how"`
	}, begin func(string, int64) io.Writer) error {
		if in.How == "missing" {
			return NotFound("file.missing", "no")
		}
		_, err := io.WriteString(begin("año \"1\".txt", 5), "hello"[:len("hello")-len(in.How)])
		if in.How != "" {
			err = errors.New("it ended")
		}
		return err
	})
	server := httptest.NewServer(reg.Handler())
	defer server.Close()
	get := func(how string) (*http.Response, string, error) {
		t.Helper()
		answer, err := http.Get(server.URL + "/api/file?how=" + how)
		if err != nil {
			return nil, "", err
		}
		defer func() { _ = answer.Body.Close() }()
		content, err := io.ReadAll(answer.Body)
		return answer, string(content), err
	}
	answer, content, err := get("")
	if err != nil || content != "hello" || answer.Header.Get("Content-Disposition") != `attachment; filename*=utf-8''a%C3%B1o%20%221%22.txt` || answer.ContentLength != 5 {
		t.Errorf("a file: %q %v %v", content, answer.Header, err)
	}
	if answer, content, err := get("missing"); err != nil || answer.StatusCode != http.StatusNotFound || !strings.Contains(content, "file.missing") {
		t.Errorf("one that does not exist: %v %s %v", answer, content, err)
	}
	// The client sees that it is not complete.
	if _, content, err := get("cut"); err == nil {
		t.Errorf("a file that ends in the middle: %q", content)
	}
	// The client can have its answer before the request ends here. It can ask
	// twice for the last one.
	server.Close()
	lock.Lock()
	defer lock.Unlock()
	if len(ended) < 3 || ended[0] != nil || ended[1] == nil || ended[2] == nil {
		t.Errorf("the requests ended with %v", ended)
	}
	if text := string(reg.OpenAPI()); !strings.Contains(text, `"contentMediaType": "application/octet-stream"`) {
		t.Errorf("the contract does not say that it is a file: %s", text)
	}
}

func TestStream(t *testing.T) {
	reg, _ := newTestRegistry(t)

	w := do(t, reg, request{method: "GET", path: "/api/v1/widgets/w1/events", role: "viewer"})
	if got := w.Header().Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Errorf("content type = %q", got)
	}
	want := "data: {\"seq\":1}\n\ndata: {\"seq\":2}\n\nevent: end\ndata: {}\n\n"
	if got := w.Body.String(); got != want {
		t.Errorf("stream = %q, want %q", got, want)
	}

	w = do(t, reg, request{method: "GET", path: "/api/v1/widgets/broken/events", role: "viewer"})
	body := w.Body.String()
	if !strings.Contains(body, "event: problem\ndata: {") || !strings.Contains(body, `"code":"widget.broken"`) {
		t.Errorf("the stream has no problem: %q", body)
	}
	if strings.Contains(body, "event: end") {
		t.Errorf("a stream that fails must not say that it is complete: %q", body)
	}

	w = do(t, reg, request{method: "GET", path: "/api/v1/widgets/missing/events", role: "viewer"})
	if problem := problemOf(t, w); w.Code != http.StatusNotFound || problem.Code != "widget.not_found" {
		t.Errorf("an error before the stream starts must be a normal answer: %d %+v", w.Code, problem)
	}
}

func TestOperationName(t *testing.T) {
	cases := map[string]string{
		"widgets.list":         "widgetsList",
		"auth.session.revoke":  "authSessionRevoke",
		"containers.logStream": "containersLogStream",
	}
	for id, want := range cases {
		op := Operation{ID: id}
		if got := op.Name(); got != want {
			t.Errorf("Name(%q) = %q, want %q", id, got, want)
		}
	}
}

func mustPanic(t *testing.T, name, want string, fn func()) {
	t.Helper()
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Errorf("%s: it did not panic", name)
			return
		}
		if text, _ := recovered.(string); !strings.Contains(text, want) {
			t.Errorf("%s: panic = %v, want it to mention %q", name, recovered, want)
		}
	}()
	fn()
}

func TestWrongDeclarationsPanic(t *testing.T) {
	ok := func(context.Context, *struct{}) (None, error) { return None{}, nil }
	base := Operation{ID: "things.do", Method: "POST", Path: "/things", Tag: "Things", Summary: "Does a thing.", Permission: "things.write"}
	with := func(change func(*Operation)) Operation {
		op := base
		change(&op)
		return op
	}

	mustPanic(t, "no permission", "no permission", func() {
		Handle(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.Permission = "" }), ok)
	})
	mustPanic(t, "bad id", "group.action", func() {
		Handle(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.ID = "things" }), ok)
	})
	mustPanic(t, "bad method", "unsupported method", func() {
		Handle(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.Method = "TRACE" }), ok)
	})
	mustPanic(t, "no summary", "tag and a summary", func() {
		Handle(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.Summary = "" }), ok)
	})
	mustPanic(t, "duplicate id", "already registered", func() {
		reg := NewRegistry(Info{}, "/api")
		Handle(reg, base, ok)
		Handle(reg, with(func(op *Operation) { op.Path = "/other" }), ok)
	})
	mustPanic(t, "duplicate route", "already registered as", func() {
		reg := NewRegistry(Info{}, "/api")
		Handle(reg, base, ok)
		Handle(reg, with(func(op *Operation) { op.ID = "things.again" }), ok)
	})
	mustPanic(t, "path parameter without a field", "not in the input", func() {
		Handle(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.Path = "/things/{id}" }), ok)
	})
	mustPanic(t, "field without a path parameter", "not in the path", func() {
		Handle(NewRegistry(Info{}, "/api"), base, func(context.Context, *idInput) (None, error) { return None{}, nil })
	})
	mustPanic(t, "body on GET", "cannot have a body", func() {
		Handle(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.Method = "GET" }),
			func(context.Context, *createInput) (None, error) { return None{}, nil })
	})
	mustPanic(t, "field without a source", "path or a query tag", func() {
		Handle(NewRegistry(Info{}, "/api"), base, func(context.Context, *struct{ Loose string }) (None, error) { return None{}, nil })
	})
	mustPanic(t, "stream on DELETE", "must use GET or POST", func() {
		Stream(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.Method = "DELETE" }),
			func(context.Context, *struct{}) (Run[WidgetEvent], error) { return nil, nil })
	})
	mustPanic(t, "raw operation on POST", "must use GET", func() {
		Raw(NewRegistry(Info{}, "/api"), base, func(http.ResponseWriter, *http.Request, *struct{}) {})
	})
	mustPanic(t, "timeout of a stream", "can have a timeout", func() {
		Stream(NewRegistry(Info{}, "/api"), with(func(op *Operation) { op.Timeout = time.Minute }),
			func(context.Context, *struct{}) (Run[WidgetEvent], error) { return nil, nil })
	})
	mustPanic(t, "bad rule", "pattern", func() {
		type bad struct {
			Body struct {
				Name string `json:"name" pattern:"("`
			}
		}
		Handle(NewRegistry(Info{}, "/api"), base, func(context.Context, *bad) (None, error) { return None{}, nil })
	})
}

func TestAStreamCanReceiveABody(t *testing.T) {
	reg := NewRegistry(Info{}, "/api")
	Stream(reg, Operation{ID: "widgets.build", Method: "POST", Path: "/widgets/build", Tag: "Widgets", Summary: "Builds a widget.", Permission: Public},
		func(_ context.Context, in *createInput) (Run[WidgetEvent], error) {
			return func(send func(WidgetEvent) error) error { return send(WidgetEvent{Seq: len(in.Body.Name)}) }, nil
		})
	w := do(t, reg, request{method: "POST", path: "/api/widgets/build", body: `{"name":"wheel"}`, content: "application/json"})
	if want := "data: {\"seq\":5}\n\nevent: end\ndata: {}\n\n"; w.Body.String() != want {
		t.Errorf("stream = %q, want %q", w.Body, want)
	}
	w = do(t, reg, request{method: "POST", path: "/api/widgets/build", body: `{}`, content: "application/json"})
	if problem := problemOf(t, w); w.Code != http.StatusUnprocessableEntity || problem.Code != "request.invalid" {
		t.Errorf("a body that is not valid: %d %+v", w.Code, problem)
	}
}

func TestAnOperationWithMoreTime(t *testing.T) {
	reg := NewRegistry(Info{}, "/api")
	op := Operation{ID: "slow.wait", Method: "POST", Path: "/slow", Tag: "Slow", Summary: "Waits.", Permission: Public, Timeout: 30 * time.Millisecond}
	Handle(reg, op, func(ctx context.Context, _ *struct{}) (None, error) {
		<-ctx.Done()
		return None{}, NewError(http.StatusGatewayTimeout, "slow.timeout", ctx.Err().Error())
	})
	server := httptest.NewUnstartedServer(reg.Handler())
	// Less than the operation needs.
	server.Config.WriteTimeout, server.Config.ReadTimeout = 10*time.Millisecond, 10*time.Millisecond
	server.Start()
	defer server.Close()
	response, err := http.Post(server.URL+"/api/slow", "", nil)
	if err != nil {
		t.Fatalf("the server closed the connection before the operation ended: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	var problem Problem
	if err := json.NewDecoder(response.Body).Decode(&problem); err != nil || problem.Code != "slow.timeout" || !strings.Contains(problem.Detail, "deadline exceeded") {
		t.Errorf("unexpected answer: %d %+v %v", response.StatusCode, problem, err)
	}
}

func TestEveryOperationHasAPermission(t *testing.T) {
	reg, _ := newTestRegistry(t)
	for _, op := range reg.Operations() {
		if op.Permission == "" {
			t.Errorf("%s has no permission", op.ID)
		}
	}
}

// path walks a decoded JSON document.
func path(t *testing.T, doc any, keys ...string) any {
	t.Helper()
	current := doc
	for _, key := range keys {
		object, ok := current.(map[string]any)
		if !ok {
			t.Fatalf("%v: %q is not inside an object", keys, key)
		}
		current, ok = object[key]
		if !ok {
			t.Fatalf("%v: there is no %q", keys, key)
		}
	}
	return current
}

func TestOpenAPI(t *testing.T) {
	reg, _ := newTestRegistry(t)
	first := reg.OpenAPI()
	if second := reg.OpenAPI(); string(first) != string(second) {
		t.Fatal("the contract changes between two calls")
	}
	other, _ := newTestRegistry(t)
	if string(first) != string(other.OpenAPI()) {
		t.Fatal("the contract changes between two registries with the same operations")
	}

	var doc any
	if err := json.Unmarshal(first, &doc); err != nil {
		t.Fatalf("the contract is not JSON: %v", err)
	}
	if got := path(t, doc, "openapi"); got != "3.1.0" {
		t.Errorf("openapi = %v", got)
	}
	if got := path(t, doc, "info", "version"); got != "1.2.3" {
		t.Errorf("version = %v", got)
	}
	if got := path(t, doc, "components", "securitySchemes", "session", "name"); got != "session" {
		t.Errorf("cookie = %v", got)
	}
	if got := path(t, doc, "components", "securitySchemes", "sessionKey", "name"); got != "Session-Key" {
		t.Errorf("header = %v", got)
	}
	// One requirement with the two schemes needs both of them.
	if security := path(t, doc, "security").([]any); len(security) != 1 || len(security[0].(map[string]any)) != 2 {
		t.Errorf("security = %v", security)
	}

	list := path(t, doc, "paths", "/widgets", "get")
	if got := path(t, list, "operationId"); got != "widgetsList" {
		t.Errorf("operationId = %v", got)
	}
	if got := path(t, list, "x-permission"); got != "widgets.read" {
		t.Errorf("x-permission = %v", got)
	}
	parameters := path(t, list, "parameters").([]any)
	if len(parameters) != 3 {
		t.Fatalf("parameters = %v", parameters)
	}
	all := parameters[0]
	if path(t, all, "name") != "all" || path(t, all, "in") != "query" || path(t, all, "required") != false ||
		path(t, all, "description") != "Include the hidden widgets." || path(t, all, "schema", "type") != "boolean" {
		t.Errorf("unexpected parameter: %v", all)
	}
	if got := path(t, parameters[1], "schema", "maximum"); got != float64(100) {
		t.Errorf("maximum = %v", got)
	}
	if got := path(t, parameters[2], "schema", "items", "type"); got != "string" {
		t.Errorf("items = %v", got)
	}
	if got := path(t, list, "responses", "200", "content", "application/json", "schema", "items", "$ref"); got != "#/components/schemas/Widget" {
		t.Errorf("result = %v", got)
	}
	if got := path(t, list, "responses", "default", "$ref"); got != "#/components/responses/Problem" {
		t.Errorf("default = %v", got)
	}

	if got := path(t, doc, "paths", "/ping", "get", "security").([]any); len(got) != 0 {
		t.Errorf("a public operation must say that it needs no session: %v", got)
	}

	create := path(t, doc, "paths", "/widgets", "post")
	if got := path(t, create, "requestBody", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/NewWidget" {
		t.Errorf("body = %v", got)
	}
	if got := path(t, create, "requestBody", "required"); got != true {
		t.Errorf("required = %v", got)
	}
	path(t, create, "responses", "201")
	path(t, doc, "paths", "/widgets/{id}", "delete", "responses", "204")
	path(t, doc, "paths", "/widgets/{id}/attach", "get", "responses", "101")
	if got := path(t, doc, "paths", "/widgets/{id}/events", "get", "x-event", "$ref"); got != "#/components/schemas/WidgetEvent" {
		t.Errorf("event = %v", got)
	}
	path(t, doc, "paths", "/widgets/{id}/events", "get", "responses", "200", "content", "text/event-stream")

	widget := path(t, doc, "components", "schemas", "Widget")
	required := path(t, widget, "required").([]any)
	if got := len(required); got != 4 {
		t.Errorf("required = %v, want id, made, name and owner", required)
	}
	// An answer can have more fields one day, and a request cannot.
	if got, ok := widget.(map[string]any)["additionalProperties"]; ok {
		t.Errorf("additionalProperties of an answer = %v", got)
	}
	if got := path(t, doc, "components", "schemas", "NewWidget", "additionalProperties"); got != false {
		t.Errorf("additionalProperties of a request = %v", got)
	}
	if got := path(t, widget, "properties", "id", "description"); got != "The identifier of the widget." {
		t.Errorf("description = %v", got)
	}
	if got := path(t, widget, "properties", "made", "format"); got != "date-time" {
		t.Errorf("format = %v", got)
	}
	if got := path(t, widget, "properties", "owner", "anyOf").([]any); len(got) != 2 {
		t.Errorf("a pointer that is always present must accept null: %v", got)
	}
	if got := path(t, widget, "properties", "meta", "additionalProperties", "type"); got != "string" {
		t.Errorf("meta = %v", got)
	}

	created := path(t, doc, "components", "schemas", "NewWidget", "properties")
	if got := path(t, created, "name", "minLength"); got != float64(2) {
		t.Errorf("minLength = %v", got)
	}
	if got := path(t, created, "size", "enum").([]any); len(got) != 2 {
		t.Errorf("enum = %v", got)
	}
	if got := path(t, created, "tags", "maxItems"); got != float64(2) {
		t.Errorf("maxItems = %v", got)
	}
	if got := path(t, doc, "components", "schemas", "Owner", "properties", "email", "pattern"); got != "^[^@]+@[^@]+$" {
		t.Errorf("pattern = %v", got)
	}
	path(t, doc, "components", "schemas", "Problem", "properties", "code")
	path(t, doc, "components", "schemas", "FieldError")
}

func TestTypeScript(t *testing.T) {
	reg, _ := newTestRegistry(t)
	generated := string(reg.TypeScript())
	if other, _ := newTestRegistry(t); generated != string(other.TypeScript()) {
		t.Fatal("the types change between two registries with the same operations")
	}

	for _, want := range []string{
		"// Code generated from the declarations of the API. DO NOT EDIT.",
		"export interface Widget {\n",
		"  /** The identifier of the widget. */\n  id: string;\n",
		"  count?: number;\n",
		"  made: string;\n",
		"  meta?: Record<string, string>;\n",
		"  owner: Owner | null;\n",
		"  size?: \"small\" | \"large\";\n",
		"  tags?: string[];\n",
		"export interface NewWidget {\n",
		"export interface Problem {\n",
		"  errors?: FieldError[];\n",
		"  widgetsList: {\n    path: Record<string, never>;\n    query: {\n",
		"      all?: boolean;\n",
		"      tag?: string[];\n",
		"    body: undefined;\n    result: Widget[];\n",
		"  widgetsGet: {\n    path: {\n      id: string;\n    };\n",
		"    body: NewWidget;\n    result: Widget;\n",
		"  widgetsDelete: {\n    path: {\n      id: string;\n    };\n    query: Record<string, never>;\n    body: undefined;\n    result: void;\n",
		"    result: WidgetEvent;\n",
		"  metaPing: {\n    path: Record<string, never>;\n    query: Record<string, never>;\n    body: undefined;\n    result: Record<string, string>;\n",
		"export type OperationPermission = \"public\" | \"widgets.read\" | \"widgets.write\";\n",
		"export const sizes = [\"small\", \"large\"] as const;\nexport type Size = (typeof sizes)[number];\n",
		"  widgetsCreate: { id: \"widgets.create\", method: \"POST\", path: \"/widgets\", permission: \"widgets.write\", kind: \"json\" },\n",
		"  widgetsWatch: { id: \"widgets.watch\", method: \"GET\", path: \"/widgets/{id}/events\", permission: \"widgets.read\", kind: \"stream\" },\n",
		"} as const;\n",
	} {
		if !strings.Contains(generated, want) {
			t.Errorf("the types do not contain %q", want)
		}
	}
	if t.Failed() {
		t.Logf("generated:\n%s", generated)
	}
}

func TestTwoTypesWithTheSameNamePanic(t *testing.T) {
	type Widget struct {
		Other string `json:"other"`
	}
	reg, _ := newTestRegistry(t)
	mustPanic(t, "same name", "two types of the API", func() {
		Handle(reg, Operation{ID: "things.get", Method: "GET", Path: "/things", Tag: "Things", Summary: "Returns a thing.", Permission: "things.read"},
			func(context.Context, *struct{}) (Widget, error) { return Widget{}, nil })
	})
}

func TestAnOperationThatReceivesAFile(t *testing.T) {
	reg := NewRegistry(Info{}, "/api")
	reg.MaxBodyBytes = 4
	Upload(reg, Operation{ID: "widgets.draw", Method: "POST", Path: "/widgets/{id}/drawing", Tag: "Widgets", Summary: "Receives a drawing.", Permission: Public, Status: http.StatusCreated}, 8,
		func(_ context.Context, in *idInput, file io.Reader) (map[string]string, error) {
			content, err := io.ReadAll(file)
			if err != nil {
				return nil, fmt.Errorf("read the drawing: %w", err)
			}
			return map[string]string{in.ID: string(content)}, nil
		})
	w := do(t, reg, request{method: "POST", path: "/api/widgets/w1/drawing", body: "12345678", content: FileType})
	if w.Code != http.StatusCreated || strings.TrimSpace(w.Body.String()) != `{"w1":"12345678"}` {
		t.Errorf("a file: %d %s", w.Code, w.Body)
	}
	for want, content := range map[string][2]string{"request.too_large": {"123456789", FileType}, "request.unsupported_media_type": {"{}", "application/json"}} {
		if w := do(t, reg, request{method: "POST", path: "/api/widgets/w1/drawing", body: content[0], content: content[1]}); problemOf(t, w).Code != want {
			t.Errorf("%s: %d %s", want, w.Code, w.Body)
		}
	}
	// A client does not always say how large its file is.
	r := httptest.NewRequest("POST", "/api/widgets/w1/drawing", io.MultiReader(strings.NewReader("12345"), strings.NewReader("67890")))
	r.Header.Set("Content-Type", FileType)
	r.ContentLength = -1
	recorder := httptest.NewRecorder()
	reg.Handler().ServeHTTP(recorder, r)
	if problem := problemOf(t, recorder); recorder.Code != http.StatusRequestEntityTooLarge || problem.Code != "request.too_large" {
		t.Errorf("a file without its size: %d %+v", recorder.Code, problem)
	}
}
