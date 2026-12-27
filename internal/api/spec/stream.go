package spec

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"time"
)

// heartbeat is how often an idle stream writes a comment, so proxies and
// browsers keep the connection open.
const heartbeat = 15 * time.Second

// Run produces the events of a stream until it ends or its context is done.
type Run[Event any] func(send func(Event) error) error

// Stream registers an operation that answers with server-sent events.
//
// open runs first and can still fail with a normal error, such as 404. When
// it succeeds, the answer starts and the function that it returned sends the
// events. An error after that point reaches the client as an event called
// "problem". A stream that ends by itself sends an event called "end", so the
// client knows that it should not connect again.
func Stream[In, Event any](reg *Registry, op Operation, open func(ctx context.Context, in *In) (Run[Event], error)) {
	stored := reg.add(op, KindStream, reflect.TypeFor[In](), reflect.TypeFor[Event]())
	stored.serve = func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := reg.bind(w, r, stored.input, &in); err != nil {
			reg.writeError(w, r, stored, err)
			return
		}
		run, err := open(r.Context(), &in)
		if err != nil {
			reg.writeError(w, r, stored, err)
			return
		}

		stream := newEventStream(w)
		defer stream.close()
		err = run(func(event Event) error { return stream.send("", event) })
		switch {
		case r.Context().Err() != nil:
			// The client went away.
		case err == nil:
			_ = stream.send("end", struct{}{})
		default:
			_ = stream.send("problem", reg.problemOf(r, stored, err))
		}
	}
}

// problemOf turns an error into the problem that a client can see.
func (reg *Registry) problemOf(r *http.Request, op *Operation, err error) Problem {
	var visible *Error
	if !errors.As(err, &visible) {
		if reg.Report != nil {
			reg.Report(r, op, err)
		}
		visible = NewError(http.StatusInternalServerError, "internal", "the server could not complete the request")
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
	return problem
}

var errStreamClosed = errors.New("spec: the stream is closed")

type eventStream struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	control *http.ResponseController
	closed  bool
	done    chan struct{}
}

// newEventStream starts the answer of a stream and keeps it alive.
func newEventStream(w http.ResponseWriter) *eventStream {
	s := &eventStream{w: w, control: http.NewResponseController(w), done: make(chan struct{})}

	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Accel-Buffering", "no")
	// A stream lives longer than the timeouts of the server. The read one
	// matters too: when it ends, the server takes the client for gone.
	_ = s.control.SetWriteDeadline(time.Time{})
	_ = s.control.SetReadDeadline(time.Time{})
	w.WriteHeader(http.StatusOK)
	_ = s.control.Flush()

	go func() {
		ticker := time.NewTicker(heartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-s.done:
				return
			case <-ticker.C:
				s.mu.Lock()
				if !s.closed {
					_, _ = s.w.Write([]byte(": ping\n\n"))
					_ = s.control.Flush()
				}
				s.mu.Unlock()
			}
		}
	}()
	return s
}

func (s *eventStream) send(name string, event any) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	message := make([]byte, 0, len(data)+len(name)+16)
	if name != "" {
		message = append(message, "event: "...)
		message = append(message, name...)
		message = append(message, '\n')
	}
	// JSON has no line breaks outside of strings, and it escapes the ones
	// inside, so the data is always one line.
	message = append(message, "data: "...)
	message = append(message, data...)
	message = append(message, '\n', '\n')

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errStreamClosed
	}
	if _, err := s.w.Write(message); err != nil {
		return err
	}
	return s.control.Flush()
}

func (s *eventStream) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.done)
	}
}
