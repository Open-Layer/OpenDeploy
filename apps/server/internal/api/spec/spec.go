// Package spec declares the operations of a REST API once and derives the
// HTTP routes, the OpenAPI contract and the TypeScript types from those
// declarations. It only uses the standard library.
//
// See docs/adr/0005-rest-api-contract.md.
package spec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// Permissions that every API understands. The caller defines the other
// values, and its Authorizer checks them.
const (
	// Public operations need no session.
	Public = "public"
	// Authenticated operations need a session, with any role.
	Authenticated = "authenticated"
)

// Kind says how an operation answers.
type Kind string

const (
	// KindJSON answers with one JSON document, or with no content.
	KindJSON Kind = "json"
	// KindStream answers with a stream of server-sent events.
	KindStream Kind = "stream"
	// KindFile answers with the content of a file.
	KindFile Kind = "file"
	// KindRaw takes over the connection, as a WebSocket does.
	KindRaw Kind = "raw"
)

// None is the output type of an operation that answers without a body.
type None struct{}

// Operation describes one operation of the API.
type Operation struct {
	// ID identifies the operation, as "containers.list".
	ID string
	// Method is the HTTP method.
	Method string
	// Path is relative to the base path of the registry, as "/containers/{id}".
	Path string
	// Tag groups the operation in the contract.
	Tag string
	// Summary is a short sentence for the contract.
	Summary string
	// Description is a longer text for the contract. It is optional.
	Description string
	// Permission is what the caller needs. It has no default: an operation
	// without one cannot be registered.
	Permission string
	// Status is the status of a successful answer. Zero means 200, or 204
	// when the output is None.
	Status int
	// Timeout is how long the operation can take when it needs more time
	// than the server gives to every request, as stopping a container. Zero
	// leaves the limits of the server.
	Timeout time.Duration
	// ReadOnly says that the operation changes nothing, although its method is
	// not GET, as the test of a form.
	ReadOnly bool
	// SessionOnly says that a token cannot run the operation: it needs a person
	// with a session.
	SessionOnly bool

	kind Kind
	// upload is how large the file of its body can be, or zero when its body is
	// not one.
	upload int64
	input  *inputSpec
	output reflect.Type
	serve  http.HandlerFunc
}

// Kind says how the operation answers.
func (op *Operation) Kind() Kind { return op.kind }

// Name is the ID in camel case, as "containersList". The contract and the
// TypeScript types use it.
func (op *Operation) Name() string {
	parts := strings.FieldsFunc(op.ID, func(r rune) bool { return r == '.' || r == '_' || r == '-' })
	var b strings.Builder
	for i, part := range parts {
		if i == 0 {
			b.WriteString(part)
			continue
		}
		b.WriteString(strings.ToUpper(part[:1]))
		b.WriteString(part[1:])
	}
	return b.String()
}

// Changes says whether the operation changes something.
func (op *Operation) Changes() bool { return op.Method != http.MethodGet && !op.ReadOnly }

// HasParam says whether the path of the operation has a parameter.
func (op *Operation) HasParam(name string) bool { return strings.Contains(op.Path, "{"+name+"}") }

var listIndex = regexp.MustCompile(`\[\d+\]`)

// Own returns the path of a field without the places in its lists, as
// "tags.name", when every part of it is a name of the operation. Otherwise a part
// of it is something that the client wrote, as the name of a label.
func (op *Operation) Own(field string) (string, bool) {
	field = listIndex.ReplaceAllString(field, "")
	for part := range strings.SplitSeq(field, ".") {
		if op.input == nil || !op.input.names[part] {
			return "", false
		}
	}
	return field, true
}

func (op *Operation) successStatus() int {
	switch {
	case op.Status != 0:
		return op.Status
	case op.kind == KindJSON && op.output == noneType:
		return http.StatusNoContent
	default:
		return http.StatusOK
	}
}

// Info describes the API in the contract.
type Info struct {
	Title       string
	Version     string
	Description string
}

// Tag describes a group of operations in the contract.
type Tag struct {
	Name        string
	Description string
	// Deprecated says that its operations stay only for the programs that already
	// use them.
	Deprecated bool
}

// Authorizer decides whether a request can run an operation. It returns the
// context that the operation receives, or an error, usually an *Error with
// status 401 or 403.
type Authorizer func(r *http.Request, op *Operation) (context.Context, error)

// Registry holds the operations of an API.
type Registry struct {
	// Info describes the API in the contract.
	Info Info
	// BasePath is the prefix of every path, as "/api/v1".
	BasePath string
	// Tags lists the groups of the contract, in order.
	Tags []Tag
	// MaxBodyBytes limits the size of a request body.
	MaxBodyBytes int64
	// Authorizer checks every request. Without one, only public operations
	// answer.
	Authorizer Authorizer
	// Watch sees each request of an operation from the start, also the ones that
	// the authorizer refuses. It returns the context for the rest, and what runs
	// at the end with the error of the answer, or nil.
	Watch func(r *http.Request, op *Operation) (ctx context.Context, ended func(err error))
	// Report receives the errors that are not an *Error, before the client
	// gets a generic answer.
	Report func(r *http.Request, op *Operation, err error)
	// RequestID returns the identifier of a request, to include it in the
	// problems.
	RequestID func(ctx context.Context) string

	ops           []*Operation
	schemas       *schemaSet
	sessionCookie string
	sessionHeader string
	tokens        bool
	values        map[string][]string
	shared        map[string]param
}

// NewRegistry creates an empty registry.
func NewRegistry(info Info, basePath string) *Registry {
	return &Registry{
		Info:         info,
		BasePath:     strings.TrimSuffix(basePath, "/"),
		MaxBodyBytes: 1 << 20,
		schemas:      newSchemaSet(),
	}
}

// DeclareValues gives the interface a list of values that the API uses, as
// the names of the permissions. The TypeScript types have it as a constant
// and as a type, so a test of the interface can check that it knows them all.
func (reg *Registry) DeclareValues(name string, values []string) {
	if reg.values == nil {
		reg.values = map[string][]string{}
	}
	reg.values[name] = append([]string(nil), values...)
}

// DeclareParam declares a parameter that the paths of many operations have, as
// the server that they are about. The authorizer reads it from the request, so
// the inputs of the operations do not have it. T is its type.
func DeclareParam[T any](reg *Registry, name, doc string) {
	if reg.shared == nil {
		reg.shared = map[string]param{}
	}
	typ := reflect.TypeFor[T]()
	if !supportedParam(typ, "path") {
		panic(fmt.Sprintf("spec: the parameter %q cannot have the type %s", name, typ))
	}
	reg.shared[name] = param{name: name, in: "path", index: -1, typ: typ, required: true, rules: rules{doc: doc}}
}

// Operations returns the registered operations, in the order of registration.
func (reg *Registry) Operations() []*Operation {
	return append([]*Operation(nil), reg.ops...)
}

var (
	noneType    = reflect.TypeFor[None]()
	idPattern   = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*(\.[a-z][a-zA-Z0-9]*)+$`)
	pathPattern = regexp.MustCompile(`\{([a-zA-Z][a-zA-Z0-9]*)\}`)
)

// add validates a declaration and stores it. It panics when the declaration
// is wrong, because that is a mistake of the program and not of a request.
func (reg *Registry) add(op Operation, kind Kind, in, out reflect.Type) *Operation {
	fail := func(format string, args ...any) {
		panic(fmt.Sprintf("spec: operation %q: %s", op.ID, fmt.Sprintf(format, args...)))
	}
	if !idPattern.MatchString(op.ID) {
		fail("the ID must look like \"group.action\"")
	}
	for _, other := range reg.ops {
		if other.ID == op.ID {
			fail("the ID is already registered")
		}
		if other.Method == op.Method && other.Path == op.Path {
			fail("%s %s is already registered as %q", op.Method, op.Path, other.ID)
		}
	}
	switch op.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		fail("unsupported method %q", op.Method)
	}
	if !strings.HasPrefix(op.Path, "/") || strings.HasSuffix(op.Path, "/") {
		fail("the path must start with a slash and not end with one")
	}
	if op.Permission == "" {
		fail("it has no permission")
	}
	if op.Tag == "" || op.Summary == "" {
		fail("it needs a tag and a summary")
	}
	// A stream that changes something, as the download of an image, uses
	// POST: a browser can be made to send a GET from another site.
	if kind == KindStream && op.Method != http.MethodGet && op.Method != http.MethodPost {
		fail("a stream must use GET or POST")
	}
	if (kind == KindRaw || kind == KindFile) && op.Method != http.MethodGet {
		fail("an operation that answers with a file, or a raw one, must use GET")
	}
	if op.Timeout != 0 && kind != KindJSON {
		fail("only an operation that answers once can have a timeout")
	}

	input, err := buildInput(in)
	if err != nil {
		fail("%v", err)
	}
	if input.body != nil && (op.Method == http.MethodGet || op.Method == http.MethodDelete) {
		fail("%s cannot have a body", op.Method)
	}
	inPath := map[string]bool{}
	for _, match := range pathPattern.FindAllStringSubmatch(op.Path, -1) {
		inPath[match[1]] = true
	}
	for _, p := range input.params {
		if p.in != "path" {
			continue
		}
		if !inPath[p.name] {
			fail("the input has the path parameter %q, which is not in the path", p.name)
		}
		delete(inPath, p.name)
	}
	var shared []param
	for _, match := range pathPattern.FindAllStringSubmatch(op.Path, -1) {
		if !inPath[match[1]] {
			continue
		}
		p, found := reg.shared[match[1]]
		if !found {
			fail("the path has {%s}, which is not in the input", match[1])
		}
		shared = append(shared, p)
	}
	input.params = append(shared, input.params...)

	// Register the schemas now, so two types with the same name fail when
	// the program starts and not when somebody asks for the contract.
	if input.body != nil {
		reg.schemas.of(input.body.typ, rules{})
	}
	if out != nil && out != noneType {
		reg.schemas.of(out, rules{})
	}

	stored := op
	stored.kind = kind
	stored.input = input
	stored.output = out
	reg.ops = append(reg.ops, &stored)
	return &stored
}

// Handle registers an operation that answers with JSON. Use None as the
// output for an answer without a body.
func Handle[In, Out any](reg *Registry, op Operation, fn func(ctx context.Context, in *In) (Out, error)) {
	stored := reg.add(op, KindJSON, reflect.TypeFor[In](), reflect.TypeFor[Out]())
	stored.serve = answer(reg, stored, func(ctx context.Context, in *In, _ http.ResponseWriter, _ *http.Request) (Out, error) {
		return fn(ctx, in)
	})
}

// FileType is the type of the body of an operation of Upload.
const FileType = "application/octet-stream"

// Upload registers an operation that receives a file as its body, of up to limit
// bytes, and answers with JSON. Reading more than the limit is an error that the
// client understands.
func Upload[In, Out any](reg *Registry, op Operation, limit int64, fn func(ctx context.Context, in *In, file io.Reader) (Out, error)) {
	stored := reg.add(op, KindJSON, reflect.TypeFor[In](), reflect.TypeFor[Out]())
	if stored.input.body != nil || limit <= 0 || op.Method == http.MethodGet || op.Method == http.MethodDelete {
		panic(fmt.Sprintf("spec: operation %q cannot receive a file", op.ID))
	}
	stored.upload = limit
	stored.serve = answer(reg, stored, func(ctx context.Context, in *In, w http.ResponseWriter, r *http.Request) (Out, error) {
		var none Out
		if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != FileType {
			return none, NewError(http.StatusUnsupportedMediaType, "request.unsupported_media_type", "the body must be a file, as "+FileType)
		}
		if r.ContentLength > limit {
			return none, bodyError(&http.MaxBytesError{Limit: limit})
		}
		out, err := fn(ctx, in, http.MaxBytesReader(w, r.Body, limit))
		if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
			err = bodyError(err)
		}
		return out, err
	})
}

// answer reads the input of an operation, runs it and writes its output.
func answer[In, Out any](reg *Registry, op *Operation, run func(ctx context.Context, in *In, w http.ResponseWriter, r *http.Request) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := reg.bind(w, r, op.input, &in); err != nil {
			reg.writeError(w, r, op, err)
			return
		}
		ctx := r.Context()
		if op.Timeout > 0 {
			limited, cancel := context.WithTimeout(ctx, op.Timeout)
			defer cancel()
			ctx = limited
			// The connection stays open a little longer, for the answer. The
			// time to read matters too: when it ends, the server takes the
			// client for gone.
			control := http.NewResponseController(w)
			deadline := time.Now().Add(op.Timeout + 10*time.Second)
			_ = control.SetWriteDeadline(deadline)
			_ = control.SetReadDeadline(deadline)
		}
		out, err := run(ctx, &in, w, r)
		if err != nil {
			reg.writeError(w, r, op, err)
			return
		}
		if op.output == noneType {
			w.WriteHeader(op.successStatus())
			return
		}
		writeJSON(w, op.successStatus(), out)
	}
}

// Raw registers an operation that takes over the connection, as a WebSocket
// does. The contract can only describe it with its texts.
func Raw[In any](reg *Registry, op Operation, fn func(w http.ResponseWriter, r *http.Request, in *In)) {
	stored := reg.add(op, KindRaw, reflect.TypeFor[In](), nil)
	stored.serve = func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := reg.bind(w, r, stored.input, &in); err != nil {
			reg.writeError(w, r, stored, err)
			return
		}
		fn(w, r, &in)
	}
}

// Handler returns the HTTP handler of the API. Unknown paths and methods get
// a problem, as every other error.
func (reg *Registry) Handler() http.Handler {
	routes := http.NewServeMux()
	paths := http.NewServeMux()
	seen := map[string]bool{}
	for _, op := range reg.ops {
		if op.serve == nil {
			panic(fmt.Sprintf("spec: operation %q has no handler", op.ID))
		}
		routes.Handle(op.Method+" "+reg.BasePath+op.Path, reg.guard(op))
		if !seen[op.Path] {
			seen[op.Path] = true
			paths.Handle(reg.BasePath+op.Path, http.NotFoundHandler())
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := routes.Handler(r); pattern != "" {
			routes.ServeHTTP(w, r)
			return
		}
		if _, pattern := paths.Handler(r); pattern != "" {
			reg.writeError(w, r, nil, NewError(http.StatusMethodNotAllowed, "request.method_not_allowed", "this path does not accept the method "+r.Method))
			return
		}
		reg.writeError(w, r, nil, NewError(http.StatusNotFound, "request.not_found", "the API has no such path"))
	})
}

type exchangeKey struct{}

type exchange struct {
	w http.ResponseWriter
	r *http.Request
	// err is what the client got, or nil.
	err error
}

// failed keeps the error of the answer to a request, for who watches it.
func failed(r *http.Request, err error) {
	if ex, ok := r.Context().Value(exchangeKey{}).(*exchange); ok && ex.err == nil {
		ex.err = err
	}
}

// guard runs the authorizer before an operation. Without an authorizer it
// refuses everything that is not public.
func (reg *Registry) guard(op *Operation) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The authorizer can count on the context to end with the operation.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		ex := &exchange{w: w}
		ctx = context.WithValue(ctx, exchangeKey{}, ex)
		r = r.WithContext(ctx)
		if reg.Watch != nil {
			watched, ended := reg.Watch(r, op)
			ctx = watched
			r = r.WithContext(ctx)
			defer func() {
				if crash := recover(); crash != nil {
					ended(fmt.Errorf("spec: the operation crashed: %v", crash))
					panic(crash)
				}
				ended(ex.err)
			}()
		}
		ex.r = r
		switch {
		case reg.Authorizer != nil:
			authorized, err := reg.Authorizer(r, op)
			if err != nil {
				reg.writeError(w, r, op, err)
				return
			}
			if authorized != nil {
				ctx = authorized
			}
		case op.Permission != Public:
			reg.writeError(w, r, op, NewError(http.StatusForbidden, "auth.forbidden", "the API has no access control configured"))
			return
		}
		r = r.WithContext(context.WithValue(ctx, exchangeKey{}, ex))
		ex.r = r
		op.serve(w, r)
	})
}

// Request returns the HTTP request that an operation is answering, or nil
// outside of one.
func Request(ctx context.Context) *http.Request {
	if ex, ok := ctx.Value(exchangeKey{}).(*exchange); ok {
		return ex.r
	}
	return nil
}

// ResponseHeader returns the headers of the answer of an operation, to add
// one such as Set-Cookie. It returns nil outside of an operation.
func ResponseHeader(ctx context.Context) http.Header {
	if ex, ok := ctx.Value(exchangeKey{}).(*exchange); ok {
		return ex.w.Header()
	}
	return nil
}

// writeJSON answers with a JSON document. A nil slice is written as an empty
// list, so clients never receive null where the contract promises a list.
func writeJSON(w http.ResponseWriter, status int, value any) {
	if v := reflect.ValueOf(value); v.IsValid() && v.Kind() == reflect.Slice && v.IsNil() {
		value = reflect.MakeSlice(v.Type(), 0, 0).Interface()
	}
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(w, `{"status":500,"code":"internal","title":"Internal Server Error"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
