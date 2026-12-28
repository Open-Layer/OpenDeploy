package remote

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"
)

// State says how the connection to a server is.
type State string

const (
	// Connecting is a link that did not try yet, or that tries for the first
	// time.
	Connecting State = "connecting"
	// Connected is a link that works.
	Connected State = "connected"
	// Disconnected is a link that failed. It can be trying again.
	Disconnected State = "disconnected"
)

// Status is how a link is.
type Status struct {
	State State
	// Problem is why it is not connected.
	Problem Problem
	// Since is when it got to this state.
	Since time.Time
}

// LinkOptions is what a link needs.
type LinkOptions struct {
	Target Target
	Key    *Key
	// HostKey is the key that the server has to have.
	HostKey string
	Log     *slog.Logger
	// Timing is only for the tests, which cannot wait as much.
	Timing Timing
}

// Timing says how long a link waits. What is zero has the value of the panel.
type Timing struct {
	// Ask is how often the link asks whether the server is there, and Answer
	// how long the server has to say so.
	Ask, Answer time.Duration
	// FirstWait is what it waits before it tries again. It grows up to
	// LastWait.
	FirstWait, LastWait time.Duration
}

// Link keeps a connection to a server, and opens another one when it is lost.
type Link struct {
	options LinkOptions
	// again asks to try now.
	again chan struct{}

	mu     sync.Mutex
	conn   *Conn
	status Status
	// changed closes each time that the status changes.
	changed chan struct{}
}

// NewLink creates a link. It connects when Run starts.
func NewLink(options LinkOptions) *Link {
	options.Timing = Timing{
		Ask:       cmp.Or(options.Timing.Ask, 15*time.Second),
		Answer:    cmp.Or(options.Timing.Answer, 10*time.Second),
		FirstWait: cmp.Or(options.Timing.FirstWait, time.Second),
		LastWait:  cmp.Or(options.Timing.LastWait, time.Minute),
	}
	return &Link{
		options: options,
		again:   make(chan struct{}, 1),
		status:  Status{State: Connecting, Since: time.Now()},
		changed: make(chan struct{}),
	}
}

// Status says how the link is.
func (l *Link) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Retry tries again now, also after a problem that the link does not try again
// by itself.
func (l *Link) Retry() {
	select {
	case l.again <- struct{}{}:
	default:
	}
}

// set changes the status, and writes it to the log when it is another one. The
// moment of a link that stays disconnected is the first one.
func (l *Link) set(conn *Conn, state State, problem Problem, err error) {
	l.mu.Lock()
	before := l.status
	l.conn = conn
	l.status = Status{State: state, Problem: problem, Since: time.Now()}
	if state == Disconnected && before.State == Disconnected {
		l.status.Since = before.Since
	}
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()

	if l.options.Log == nil || (before.State == state && before.Problem == problem) {
		return
	}
	address := l.options.Target.Address()
	if state == Connected {
		l.options.Log.Info("a server is connected", "address", address)
	} else {
		l.options.Log.Warn("a server is not connected", "address", address, "problem", problem, "error", err)
	}
}

// Run keeps the connection until the context ends.
func (l *Link) Run(ctx context.Context) {
	wait := l.options.Timing.FirstWait
	for ctx.Err() == nil {
		conn, err := Open(ctx, l.options.Target, l.options.Key, l.options.HostKey)
		if ctx.Err() != nil {
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		problem := ProblemOf(err)
		if err == nil {
			l.set(conn, Connected, "", nil)
			started := time.Now()
			err = l.watch(ctx, conn)
			_ = conn.Close()
			if ctx.Err() != nil {
				return
			}
			problem = Lost
			if time.Since(started) > l.options.Timing.LastWait {
				wait = l.options.Timing.FirstWait
			}
		}
		if problem == "" {
			problem = Unreachable
		}
		l.set(nil, Disconnected, problem, err)

		var timer <-chan time.Time
		if problem != Refused && problem != Changed {
			// Servers of SSH block the addresses that they refuse many times,
			// and nobody but a person can say that another key is fine. For
			// those two, somebody has to ask.
			timer = time.After(wait)
			wait = min(2*wait, l.options.Timing.LastWait)
		}
		select {
		case <-ctx.Done():
			return
		case <-timer:
		case <-l.again:
			wait = l.options.Timing.FirstWait
		}
	}
}

// watch waits until the connection ends, or the server does not answer.
func (l *Link) watch(ctx context.Context, conn *Conn) error {
	ticker := time.NewTicker(l.options.Timing.Ask)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-conn.Down():
			return errors.New("the connection ended")
		case <-ticker.C:
			if err := conn.Alive(l.options.Timing.Answer); err != nil {
				return err
			}
		case <-l.again:
			// It is connected: there is nothing to try.
		}
	}
}

type patienceKey struct{}

// WithPatience returns a context for something that must not fail because the
// connection is lost for a moment, as a deployment: what it asks for waits
// until the server is back, up to a limit from the moment of the loss.
func WithPatience(ctx context.Context, limit time.Duration) context.Context {
	return context.WithValue(ctx, patienceKey{}, limit)
}

// Patient says whether a context is of something that waits for the server.
func Patient(ctx context.Context) bool {
	limit, _ := ctx.Value(patienceKey{}).(time.Duration)
	return limit > 0
}

// firstConnection is how long somebody waits for a link that is trying for the
// first time, as when the panel just started.
const firstConnection = 5 * time.Second

// current returns the connection, or why there is none.
func (l *Link) current(ctx context.Context) (*Conn, error) {
	patience, _ := ctx.Value(patienceKey{}).(time.Duration)
	for {
		l.mu.Lock()
		conn, status, changed := l.conn, l.status, l.changed
		l.mu.Unlock()
		if conn != nil {
			select {
			case <-conn.Down():
				// It just ended, and the link does not know it yet.
				status = Status{State: Disconnected, Problem: Lost, Since: time.Now()}
			default:
				return conn, nil
			}
		}
		limit := patience
		if status.State == Connecting {
			limit = max(limit, firstConnection)
		}
		left := time.Until(status.Since.Add(limit))
		if left <= 0 || status.Problem == Refused || status.Problem == Changed {
			problem := status.Problem
			if problem == "" {
				problem = Unreachable
			}
			return nil, &Error{Problem: problem, Err: errors.New("the server is not connected")}
		}
		timer := time.NewTimer(left)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-changed:
		case <-timer.C:
		}
		timer.Stop()
	}
}

// DialDocker opens a connection to the socket of Docker of the server.
func (l *Link) DialDocker(ctx context.Context) (net.Conn, error) {
	for {
		conn, err := l.current(ctx)
		if err != nil {
			return nil, err
		}
		joined, err := conn.DialDocker(ctx)
		if ProblemOf(err) != Lost || !Patient(ctx) {
			return joined, err
		}
		// Whoever is patient tries with the next connection.
		select {
		case <-conn.Down():
		default:
			// The server does not answer, and nobody noticed yet.
			_ = conn.Close()
			<-conn.Down()
		}
	}
}

// Detect asks the server what it is, and whether it has Docker.
func (l *Link) Detect(ctx context.Context) (System, error) {
	conn, err := l.current(ctx)
	if err != nil {
		return System{}, err
	}
	return conn.Detect(ctx)
}

// Measure asks the server how it is.
func (l *Link) Measure(ctx context.Context) (string, error) {
	conn, err := l.current(ctx)
	if err != nil {
		return "", err
	}
	return conn.Measure(ctx)
}
