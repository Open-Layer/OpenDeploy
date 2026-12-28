package spec

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// Problem is the body of every error answer, in the problem details format
// of RFC 9457.
type Problem struct {
	Type      string       `json:"type" doc:"Always \"about:blank\". The code identifies the error."`
	Title     string       `json:"title" doc:"The name of the HTTP status."`
	Status    int          `json:"status" doc:"The HTTP status."`
	Code      string       `json:"code" doc:"A stable identifier of the error. Clients use it to translate the message."`
	Detail    string       `json:"detail,omitempty" doc:"An explanation in English."`
	RequestID string       `json:"requestId,omitempty" doc:"The identifier of the request in the log of the server."`
	Errors    []FieldError `json:"errors,omitempty" doc:"The fields of the request that are not valid."`
}

// FieldError says what is wrong with one field of a request.
type FieldError struct {
	Field  string `json:"field" doc:"The name of the parameter, or the path of the field in the body."`
	Code   string `json:"code" doc:"A stable identifier of what is wrong, as \"required\" or \"too_long\"."`
	Detail string `json:"detail,omitempty" doc:"An explanation in English."`
}

// Error is an error that the client can see. Any other error becomes a
// generic answer with status 500, and only the log of the server has it.
type Error struct {
	Status int
	Code   string
	Detail string
	Fields []FieldError
	// Header is added to the answer, as Retry-After.
	Header http.Header
	// Err is the cause. The client never sees it.
	Err error
	// Quiet keeps a server error out of the report of the registry, when
	// whoever made it already wrote it to the log. Without it, something that
	// stays broken would write one line for each request.
	Quiet bool
}

func (e *Error) Error() string {
	text := strconv.Itoa(e.Status) + " " + e.Code
	if e.Detail != "" {
		text += ": " + e.Detail
	}
	if e.Err != nil {
		text += ": " + e.Err.Error()
	}
	return text
}

func (e *Error) Unwrap() error { return e.Err }

// NewError creates an error that the client can see.
func NewError(status int, code, detail string) *Error {
	return &Error{Status: status, Code: code, Detail: detail}
}

// BadRequest is an error with status 400.
func BadRequest(code, detail string) *Error {
	return NewError(http.StatusBadRequest, code, detail)
}

// Unauthorized is an error with status 401.
func Unauthorized(code, detail string) *Error {
	return NewError(http.StatusUnauthorized, code, detail)
}

// Forbidden is an error with status 403.
func Forbidden(code, detail string) *Error {
	return NewError(http.StatusForbidden, code, detail)
}

// NotFound is an error with status 404.
func NotFound(code, detail string) *Error {
	return NewError(http.StatusNotFound, code, detail)
}

// Conflict is an error with status 409.
func Conflict(code, detail string) *Error {
	return NewError(http.StatusConflict, code, detail)
}

// Invalid is an error with status 422 about one field of the request.
func Invalid(field, code, detail string) *Error {
	return &Error{
		Status: http.StatusUnprocessableEntity,
		Code:   "request.invalid",
		Detail: "the request is not valid",
		Fields: []FieldError{{Field: field, Code: code, Detail: detail}},
	}
}

// TooManyRequests is an error with status 429 that tells the client when to
// try again.
func TooManyRequests(code, detail string, retryAfter time.Duration) *Error {
	e := NewError(http.StatusTooManyRequests, code, detail)
	seconds := int(retryAfter.Round(time.Second) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	e.Header = http.Header{"Retry-After": []string{strconv.Itoa(seconds)}}
	return e
}

// WriteError answers a request with the problem of an error. Handlers that
// are outside of the registry use it to answer in the same format.
func (reg *Registry) WriteError(w http.ResponseWriter, r *http.Request, err error) {
	reg.writeError(w, r, nil, err)
}

// ProblemOf returns the problem that a client can see of an error. A raw
// operation uses it to answer in its own way, in the format of the others.
func (reg *Registry) ProblemOf(r *http.Request, err error) Problem {
	failed(r, err)
	_, problem := reg.explain(r, nil, err)
	return problem
}

// explain turns an error into what the client sees. It reports the errors
// that only the log of the server can have.
func (reg *Registry) explain(r *http.Request, op *Operation, err error) (*Error, Problem) {
	var visible *Error
	if !errors.As(err, &visible) {
		if reg.Report != nil {
			reg.Report(r, op, err)
		}
		visible = NewError(http.StatusInternalServerError, "internal", "the server could not complete the request")
	} else if visible.Status >= http.StatusInternalServerError && !visible.Quiet && reg.Report != nil {
		reg.Report(r, op, err)
	}
	problem := Problem{
		Type:   "about:blank",
		Title:  http.StatusText(visible.Status),
		Status: visible.Status,
		Code:   visible.Code,
		Detail: visible.Detail,
		Errors: visible.Fields,
	}
	if reg.RequestID != nil {
		problem.RequestID = reg.RequestID(r.Context())
	}
	return visible, problem
}

func (reg *Registry) writeError(w http.ResponseWriter, r *http.Request, op *Operation, err error) {
	failed(r, err)
	// The client went away. There is nobody to answer and nothing to report.
	if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
		return
	}

	visible, problem := reg.explain(r, op, err)
	body, marshalErr := json.Marshal(problem)
	if marshalErr != nil {
		body = []byte(`{"type":"about:blank","title":"Internal Server Error","status":500,"code":"internal"}`)
	}

	header := w.Header()
	for name, values := range visible.Header {
		for _, value := range values {
			header.Add(name, value)
		}
	}
	header.Set("Content-Type", "application/problem+json; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	w.WriteHeader(visible.Status)
	_, _ = w.Write(body)
}
