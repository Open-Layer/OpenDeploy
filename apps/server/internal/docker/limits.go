package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"

	"github.com/moby/moby/client"
)

// What the Docker of another server answers has a limit. That server can be
// under the control of somebody else, and must not fill the memory of the panel.
const (
	// maxAnswer is the longest answer that is one document. The list of the
	// containers of a server has about 2 KB for each one.
	maxAnswer = 32 << 20
	// maxMessage is the longest message of a stream, as an event.
	maxMessage = 4 << 20
	// maxFrame is the most that the panel reads of a message of a log. Docker
	// divides the long ones in pieces of 16 KB.
	maxFrame = 1 << 20
)

var errTooLong = errors.New("the answer of the server is too long")

// budget is how much an answer can still say. A request without one has
// maxAnswer for all of its answer.
type budget struct {
	left atomic.Int64
	each int64
}

type budgetKey struct{}

// perMessage returns a context for a request whose answer is a stream. again
// says that a message came, so the next one can be as long.
func perMessage(ctx context.Context) (_ context.Context, again func()) {
	b := &budget{each: maxMessage}
	again = func() { b.left.Store(b.each) }
	again()
	return context.WithValue(ctx, budgetKey{}, b), again
}

// withoutLimit returns a context for a request whose reader has its own limits,
// and never keeps the whole answer.
func withoutLimit(ctx context.Context) context.Context {
	return context.WithValue(ctx, budgetKey{}, (*budget)(nil))
}

// limited makes a client read its answers with a limit. dial opens its
// connections.
//
// The SDK does not let anybody change what it reads. But each request says which
// connection it uses, and the connections are of the panel.
func limited(dial func(ctx context.Context) (net.Conn, error)) (dialer, hook client.Opt) {
	dialer = client.WithDialContext(func(ctx context.Context, _, _ string) (net.Conn, error) {
		conn, err := dial(ctx)
		if err != nil {
			return nil, err
		}
		return &limitedConn{Conn: conn}, nil
	})
	hook = client.WithHTTPRequestHook(func(request *http.Request) error {
		b, chosen := request.Context().Value(budgetKey{}).(*budget)
		if !chosen {
			b = &budget{}
			b.left.Store(maxAnswer)
		}
		*request = *request.WithContext(httptrace.WithClientTrace(request.Context(), &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) {
				if conn, ok := info.Conn.(*limitedConn); ok {
					conn.budget.Store(b)
				}
			},
		}))
		return nil
	})
	return dialer, hook
}

// limitedConn is a connection with the limit of the request that uses it. A
// terminal takes it for itself, and has none.
type limitedConn struct {
	net.Conn
	budget atomic.Pointer[budget]
}

func (c *limitedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if b := c.budget.Load(); b != nil && b.left.Add(-int64(n)) < 0 {
		_ = c.Close()
		return 0, errTooLong
	}
	return n, err
}

// CloseWrite says that nothing else comes. A terminal needs it.
func (c *limitedConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}

// separate reads the log of a container without a terminal, where each message
// says whether it is of stdout or of stderr, and its size. It gives each one to
// its writer at once, up to maxFrame.
func separate(stdout, stderr io.Writer, from io.Reader) error {
	var header [8]byte
	var message bytes.Buffer
	for {
		if _, err := io.ReadFull(from, header[:]); err != nil {
			return ending(err)
		}
		size := int64(binary.BigEndian.Uint32(header[4:]))
		message.Reset()
		if _, err := io.CopyN(&message, from, min(size, maxFrame)); err != nil {
			return ending(err)
		}
		if _, err := io.CopyN(io.Discard, from, max(size-maxFrame, 0)); err != nil {
			return ending(err)
		}
		out := stdout
		switch header[0] {
		case 0, 1:
		case 2:
			out = stderr
		case 3:
			return fmt.Errorf("%s%s", daemonPrefix, message.String())
		default:
			return fmt.Errorf("docker: a log has a message of an unknown kind: %d", header[0])
		}
		if _, err := out.Write(message.Bytes()); err != nil {
			return err
		}
	}
}

// ending is the error of a log that ends. One that ends in the middle of a
// message is of a container that somebody just deleted.
func ending(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}
