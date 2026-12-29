// Package remote reaches the Docker of other servers through SSH. It is the
// only package that uses SSH.
//
// The client is a library: the panel runs no program for it. On the other
// server it runs two commands, whose texts are constants of this package, that
// only read. Everything else is the API of Docker, through its socket, and the
// shell of an administrator who asks for one. See docs/adr/0011-several-servers.md
// and docs/adr/0032-terminal-of-the-server.md.
package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"
)

const (
	// connectTimeout is how long a server has to answer and to let the panel
	// in.
	connectTimeout = 15 * time.Second
	// endTimeout is how long it has to say that it is still there, when something
	// inside of the connection ended.
	endTimeout = 5 * time.Second
	// commandTimeout is how long one of the commands can take.
	commandTimeout = 15 * time.Second
	// maxOutput is what the panel reads of a command. A server can say
	// anything.
	maxOutput = 256 << 10
)

// Problem is why the panel is not connected to a server.
type Problem string

const (
	// Unreachable says that nobody answers at the address.
	Unreachable Problem = "unreachable"
	// NotSSH says that something answers, and it is not a server of SSH that
	// the panel understands.
	NotSSH Problem = "not_ssh"
	// Refused says that the server does not accept the key of the panel.
	Refused Problem = "refused"
	// RefusedPassword says that it does not accept the user with its password, or
	// that the panel cannot read the password anymore.
	RefusedPassword Problem = "refused_password"
	// Changed says that the server is not the one that the panel knows: its
	// fingerprint is another one.
	Changed Problem = "changed"
	// Lost says that the connection worked and ended.
	Lost Problem = "lost"
	// NoSocket says that the server is connected, and does not join the panel
	// to the socket of its engine.
	NoSocket Problem = "no_socket"
)

// Error is a failure of the connection to a server.
type Error struct {
	Problem Problem
	Err     error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return "remote: " + string(e.Problem)
	}
	return fmt.Sprintf("remote: %s: %v", e.Problem, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// ProblemOf returns why a connection failed, or an empty text when the error is
// about something else.
func ProblemOf(err error) Problem {
	var failure *Error
	if errors.As(err, &failure) {
		return failure.Problem
	}
	return ""
}

// Target is where a server is, and who enters it.
type Target struct {
	Host string
	Port int
	User string
}

// Login is how the panel enters a server: with its key, or with the password of
// the user when there is one. See docs/adr/0031-password-of-ssh.md.
type Login struct {
	Key      *Key
	Password string
}

// refused is what the panel says when the server does not accept it.
func (l Login) refused() Problem {
	if l.Key != nil {
		return Refused
	}
	return RefusedPassword
}

// errSecondQuestion says that a server asks for something else than a password.
var errSecondQuestion = errors.New("remote: the server asks for more than a password")

// methods are the ways to enter. Some servers ask for the password as any other
// question, and many accept the two ways. The panel says it one time, because a
// server can close the door to who tries many, and only answers what nobody would
// see written.
func (l Login) methods() []ssh.AuthMethod {
	if l.Key != nil {
		return []ssh.AuthMethod{ssh.PublicKeys(l.Key.signer)}
	}
	answered := false
	once := func() (string, error) {
		answered = true
		return l.Password, nil
	}
	return []ssh.AuthMethod{ssh.PasswordCallback(once), ssh.KeyboardInteractive(func(_, _ string, questions []string, shown []bool) ([]string, error) {
		if len(questions) == 0 {
			return nil, nil
		}
		if answered || len(questions) != 1 || shown[0] {
			return nil, errSecondQuestion
		}
		answered = true
		return []string{l.Password}, nil
	})}
}

// Known is what the panel knows of a server before it enters. It says nothing
// about itself to one that is not like that, and never sends it a password.
type Known struct {
	// HostKey is the key that the server has to have, as Conn.HostKey returned it,
	// or empty the first time.
	HostKey string
	// Fingerprint is the one of that key, when a person only knows it.
	Fingerprint string
}

// Address is the address to connect to.
func (t Target) Address() string { return net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) }

var (
	hostPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?)*$`)
	userPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$`)
)

// ValidHost says whether a text is the name or the address of a server.
func ValidHost(host string) bool {
	return len(host) <= 253 && (net.ParseIP(host) != nil || hostPattern.MatchString(host))
}

// ValidUser says whether a text is the name of a user of SSH.
func ValidUser(user string) bool { return userPattern.MatchString(user) }

// Conn is one connection to a server.
type Conn struct {
	client  *ssh.Client
	hostKey string
	// down closes when the connection ends.
	down chan struct{}

	meterMu sync.Mutex
	meter   *meter

	// pending counts what the server has not answered. See expect.
	pending atomic.Int32
}

// hostKeyAlgorithms are the ones that the panel accepts from a server that it
// does not know yet. The first is the one whose fingerprint most guides show.
var hostKeyAlgorithms = []string{
	ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
}

// errSeen ends the greeting of who only wants to know the key of a server.
var errSeen = errors.New("remote: the key of the server is all that the panel wanted")

// HostKeyOf returns the key that a server has now. The panel does not enter it.
func HostKeyOf(ctx context.Context, target Target) (string, error) {
	seen := ""
	_, err := greet(ctx, target, nil, func(offered ssh.PublicKey) error {
		seen = lineOf(offered)
		return errSeen
	}, nil)
	if seen != "" {
		return seen, nil
	}
	return "", err
}

func lineOf(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

// Open connects to a server.
func Open(ctx context.Context, target Target, login Login, expected Known) (*Conn, error) {
	if login.Key == nil && login.Password == "" {
		return nil, &Error{Problem: RefusedPassword, Err: errors.New("the panel does not have the password of the user")}
	}
	var known ssh.PublicKey
	if expected.HostKey != "" {
		var err error
		if known, _, _, _, err = ssh.ParseAuthorizedKey([]byte(expected.HostKey)); err != nil {
			return nil, fmt.Errorf("remote: the stored key of the server cannot be read: %w", err)
		}
	}
	conn, err := greet(ctx, target, known, func(offered ssh.PublicKey) error {
		if known != nil && !slices.Equal(known.Marshal(), offered.Marshal()) || expected.Fingerprint != "" && expected.Fingerprint != ssh.FingerprintSHA256(offered) {
			return errOtherKey
		}
		return nil
	}, login.methods())
	if ProblemOf(err) == Refused {
		return nil, &Error{Problem: login.refused(), Err: err}
	}
	return conn, err
}

var errOtherKey = errors.New("the server has another key")

// greet connects to a server and enters it with one of the methods. check says
// whether its key is good, before the panel says anything about itself.
func greet(ctx context.Context, target Target, known ssh.PublicKey, check func(offered ssh.PublicKey) error, methods []ssh.AuthMethod) (*Conn, error) {
	config := &ssh.ClientConfig{
		User:              target.User,
		Auth:              methods,
		HostKeyAlgorithms: hostKeyAlgorithms,
		ClientVersion:     "SSH-2.0-OpenDeploy",
	}
	if known != nil {
		config.HostKeyAlgorithms = []string{known.Type()}
		if known.Type() == ssh.KeyAlgoRSA {
			config.HostKeyAlgorithms = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
		}
	}
	var seen ssh.PublicKey
	config.HostKeyCallback = func(_ string, _ net.Addr, offered ssh.PublicKey) error {
		seen = offered
		return check(offered)
	}

	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", target.Address())
	if err != nil {
		if cause := context.Cause(ctx); errors.Is(cause, context.Canceled) {
			return nil, cause
		}
		return nil, &Error{Problem: Unreachable, Err: err}
	}
	// The library does not follow the context while it greets the server.
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	greeting := &heard{Conn: raw}
	conn, channels, requests, err := ssh.NewClientConn(greeting, target.Address(), config)
	if !stop() && err == nil {
		_ = conn.Close()
		err = ctx.Err()
	}
	if err != nil {
		_ = raw.Close()
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		return nil, &Error{Problem: greetingProblem(err, known != nil, seen != nil, ctx.Err() != nil || !greeting.something.Load()), Err: err}
	}

	c := &Conn{
		client:  ssh.NewClient(conn, channels, requests),
		hostKey: lineOf(seen),
		down:    make(chan struct{}),
	}
	go func() {
		_ = c.client.Wait()
		close(c.down)
	}()
	return c, nil
}

// heard is a connection that knows whether the server said something.
type heard struct {
	net.Conn
	something atomic.Bool
}

func (h *heard) Read(p []byte) (int, error) {
	n, err := h.Conn.Read(p)
	if n > 0 {
		h.something.Store(true)
	}
	return n, err
}

// noQuestion is what the library says when a server refuses who enters before it
// asks anything, as OpenSSH does without PAM. 51 is the refusal of RFC 4252.
const noQuestion = "unexpected message type 51"

// greetingProblem says why a server that answered did not let the panel in.
// silent is one that stopped answering, or that closed the connection without
// a word, as a tunnel or a firewall does when there is nobody behind.
func greetingProblem(err error, known, seen, silent bool) Problem {
	var negotiation *ssh.AlgorithmNegotiationError
	switch {
	case errors.Is(err, errOtherKey):
		return Changed
	case known && errors.As(err, &negotiation):
		// The server does not have a key of the kind that it had.
		return Changed
	case errors.Is(err, errSecondQuestion), strings.Contains(err.Error(), "unable to authenticate"), strings.Contains(err.Error(), noQuestion):
		return Refused
	case silent || seen:
		// It stopped answering, or closed the connection before it asked for
		// the key: a busy server of SSH does that.
		return Unreachable
	default:
		return NotSSH
	}
}

// HostKey is the key of the server, to know it the next time.
func (c *Conn) HostKey() string { return c.hostKey }

// Fingerprint is how people compare the key of a server, as ssh-keygen shows
// it.
func Fingerprint(hostKey string) string {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(hostKey))
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(key)
}

// Close ends the connection, and everything that is inside of it.
func (c *Conn) Close() error { return c.client.Close() }

// Down returns a channel that closes when the connection ends.
func (c *Conn) Down() <-chan struct{} { return c.down }

// Alive asks the server whether it is there. A connection that was cut without
// saying it looks as one that works until somebody asks.
func (c *Conn) Alive(limit time.Duration) error {
	answer := make(chan error, 1)
	go func() {
		// Any answer is good, also "I do not know that request".
		_, _, err := c.client.SendRequest("keepalive@openssh.com", true, nil)
		answer <- err
	}()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case err := <-answer:
		return err
	case <-timer.C:
		return fmt.Errorf("remote: the server did not answer in %s", limit)
	}
}

// DialDocker opens a connection to one of the sockets of the engines, on the
// server.
func (c *Conn) DialDocker(ctx context.Context, socket string) (net.Conn, error) {
	if EngineOf(socket) == "" {
		return nil, &Error{Problem: NoSocket, Err: errors.New("it is not the socket of an engine")}
	}
	ctx, cancel := context.WithTimeoutCause(ctx, connectTimeout, &Error{Problem: Lost, Err: errors.New("the server does not answer")})
	defer cancel()
	// It is how OpenSSH joins two sockets.
	opened, err := c.open(ctx, "direct-streamlocal@openssh.com", ssh.Marshal(struct {
		Path      string
		Reserved0 string
		Reserved1 uint32
	}{Path: socket}))
	if err == nil {
		return &joined{Conn: opened, server: c}, nil
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) {
		return nil, &Error{Problem: NoSocket, Err: err}
	}
	return nil, &Error{Problem: Lost, Err: err}
}

// Door is one of the sockets of a connection, for who only needs that one.
type Door struct {
	conn   *Conn
	socket string
}

// Door returns the one of a socket.
func (c *Conn) Door(socket string) Door { return Door{conn: c, socket: socket} }

// Socket is where the engine listens.
func (d Door) Socket() string { return d.socket }

// DialDocker opens a connection to the engine.
func (d Door) DialDocker(ctx context.Context) (net.Conn, error) {
	return d.conn.DialDocker(ctx, d.socket)
}

// joined is a connection to the socket of Docker. When the connection to the
// server ends, everything inside of it ends as if Docker had closed it: this
// says what happened.
type joined struct {
	net.Conn
	server *Conn
}

func (j *joined) explain(err error) error {
	switch {
	case err == nil:
		return nil
	case !errors.Is(err, io.EOF):
		// Inside of the connection there are no errors but the ones of the
		// connection itself.
		return &Error{Problem: Lost, Err: err}
	}
	// The end of the connection reaches what is inside of it a moment before it
	// is known here. A server that answers is still there.
	if j.server.Alive(endTimeout) != nil {
		return &Error{Problem: Lost, Err: io.ErrUnexpectedEOF}
	}
	return err
}

func (j *joined) Read(p []byte) (int, error) {
	n, err := j.Conn.Read(p)
	return n, j.explain(err)
}

func (j *joined) Write(p []byte) (int, error) {
	n, err := j.Conn.Write(p)
	return n, j.explain(err)
}

// CloseWrite says that nothing else comes. A terminal needs it.
func (j *joined) CloseWrite() error {
	if half, ok := j.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}

// clean makes a text of a server safe to show: one line, without control
// characters, and not longer than a limit.
func clean(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
	runes := []rune(strings.TrimSpace(text))
	return string(runes[:min(len(runes), limit)])
}
