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
	// Since is when it got to this state. For one that is not connected, it is
	// when it was lost, whatever it tried after that.
	Since time.Time
}

// LinkOptions is what a link needs.
type LinkOptions struct {
	Target Target
	Login  Login
	// HostKey is the key that the server has to have.
	HostKey string
	// Socket is the one of the engine of the server, if somebody knows it.
	Socket string
	Log    *slog.Logger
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
	socket string
	conn   *Conn
	status Status
	// lost is when the server stopped being connected.
	lost time.Time
	// drop ends what the link does now: a connection, or trying to open one.
	drop context.CancelFunc
	// changed closes each time that the status changes.
	changed chan struct{}
	// ended says that nothing keeps the connection anymore.
	ended bool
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
		socket:  options.Socket,
		again:   make(chan struct{}, 1),
		drop:    func() {},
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

// Look says how the link is, and returns a channel that closes when that
// changes.
func (l *Link) Look() (Status, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status, l.changed
}

// Retry tries again now, also after a problem that the link does not try again
// by itself.
func (l *Link) Retry() {
	l.mu.Lock()
	if l.status.State == Disconnected {
		l.become(Status{State: Connecting, Since: time.Now()})
	}
	l.mu.Unlock()
	l.ask()
}

func (l *Link) ask() {
	select {
	case l.again <- struct{}{}:
	default:
	}
}

// Reconnect ends the connection and opens another one.
func (l *Link) Reconnect() {
	l.mu.Lock()
	l.conn = nil
	l.become(Status{State: Connecting, Since: time.Now()})
	l.drop()
	l.mu.Unlock()
	l.ask()
}

// become changes the status. The caller has the lock.
func (l *Link) become(status Status) {
	l.status = status
	close(l.changed)
	l.changed = make(chan struct{})
}

// set says how a connection went, and writes to the log what is new.
func (l *Link) set(conn *Conn, state State, problem Problem, err error) {
	l.mu.Lock()
	before := l.status
	now := time.Now()
	switch {
	case state == Connected:
		l.lost = time.Time{}
	case l.lost.IsZero():
		l.lost = now
	}
	status := Status{State: state, Problem: problem, Since: now}
	if state == Disconnected {
		status.Since = l.lost
	}
	l.conn = conn
	l.become(status)
	address := l.options.Target.Address()
	l.mu.Unlock()

	if l.options.Log == nil || (before.State == state && before.Problem == problem) {
		return
	}
	if state == Connected {
		l.options.Log.Info("a server is connected", "address", address)
	} else {
		l.options.Log.Warn("a server is not connected", "address", address, "problem", problem, "error", err)
	}
}

// begin returns a context that ends when somebody asks for another connection.
func (l *Link) begin(ctx context.Context) context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	ctx, l.drop = context.WithCancel(ctx)
	return ctx
}

// end says that the link does not connect anymore. Nobody waits for it, not
// even who is patient.
func (l *Link) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conn, l.ended = nil, true
	l.become(Status{State: Disconnected, Problem: Lost, Since: time.Now()})
}

// Run keeps the connection until the context ends. A link is for one server,
// with one key: for another one, it has to be another link, so nothing that
// started on a server goes on in another one.
func (l *Link) Run(ctx context.Context) {
	defer l.end()
	options := l.options
	wait := options.Timing.FirstWait
	for ctx.Err() == nil {
		current := l.begin(ctx)
		conn, err := Open(current, options.Target, options.Login, Known{HostKey: options.HostKey})
		problem := ProblemOf(err)
		if err == nil && current.Err() == nil {
			l.set(conn, Connected, "", nil)
			started := time.Now()
			err = l.watch(current, conn)
			problem = Lost
			if time.Since(started) > options.Timing.LastWait {
				wait = options.Timing.FirstWait
			}
		}
		if conn != nil {
			_ = conn.Close()
		}
		if current.Err() != nil {
			// The panel stops, or somebody asked for another connection.
			wait = options.Timing.FirstWait
			continue
		}
		if problem == "" {
			problem = Unreachable
		}
		l.set(nil, Disconnected, problem, err)

		var timer <-chan time.Time
		if !problem.final() {
			// Servers of SSH block the addresses that they refuse many times,
			// and nobody but a person can say that another key is fine. For
			// those, somebody has to ask.
			timer = time.After(wait)
			wait = min(2*wait, options.Timing.LastWait)
		}
		select {
		case <-ctx.Done():
			return
		case <-timer:
		case <-l.again:
			wait = options.Timing.FirstWait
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

// final says that only a person can solve the problem.
func (p Problem) final() bool { return p == Refused || p == RefusedPassword || p == Changed }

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
		conn, status, changed, ended := l.conn, l.status, l.changed, l.ended
		l.mu.Unlock()
		if ended {
			return nil, &Error{Problem: Lost, Err: errors.New("the panel does not use this connection anymore")}
		}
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
		if left <= 0 || status.Problem.final() {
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

// Socket is where the engine of the server listens. It is the one of Docker
// until somebody knows it.
func (l *Link) Socket() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return cmp.Or(l.socket, Socket)
}

// Use says which socket is the one of the engine of the server.
func (l *Link) Use(socket string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.socket = socket
}

// DialDocker opens a connection to the engine of the server.
func (l *Link) DialDocker(ctx context.Context) (net.Conn, error) {
	for {
		conn, err := l.current(ctx)
		if err != nil {
			return nil, err
		}
		joined, err := conn.DialDocker(ctx, l.Socket())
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

// Detect asks the server what it is, and how its engine is. When nobody knows
// which one it has, it is the first one that the panel can use.
func (l *Link) Detect(ctx context.Context) (System, error) {
	conn, err := l.current(ctx)
	if err != nil {
		return System{}, err
	}
	l.mu.Lock()
	socket := l.socket
	l.mu.Unlock()
	return conn.Detect(ctx, socket)
}

// Shell opens a shell on the server.
func (l *Link) Shell(ctx context.Context, cols, rows uint) (*Shell, error) {
	conn, err := l.current(ctx)
	if err != nil {
		return nil, err
	}
	return conn.Shell(ctx, cols, rows)
}

// Measure asks the server how it is.
func (l *Link) Measure(ctx context.Context) (string, error) {
	conn, err := l.current(ctx)
	if err != nil {
		return "", err
	}
	return conn.Measure(ctx)
}
