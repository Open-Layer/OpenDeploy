package docker

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// BuildKit asks things to whoever started a build, as the credentials of a
// registry, through a connection that it calls a session. Many versions of Docker
// ask also before they download a public image that the server does not have, and
// a build without a session fails there: "no active sessions". Docker 24 and 29.4
// do it, and 29.10 does not.
//
// This session has nothing to give. It says that it does not know each question,
// and BuildKit goes on without credentials. The private images are already in the
// server: see buildWithDockerfile.

const (
	// healthPath is the question of whether somebody is still there. BuildKit
	// closes the session of who does not answer it.
	healthPath = "/grpc.health.v1.Health/Check"
	// grpcUnimplemented is the code of gRPC for a question that nobody knows.
	grpcUnimplemented = "12"
)

// serving is the answer to healthPath: a message of gRPC that is not compressed,
// of two bytes, whose first field is 1.
var serving = []byte{0, 0, 0, 0, 2, 0x08, 1}

// openSession opens a session, and returns its identifier. end closes it.
func (c *Client) openSession(ctx context.Context) (id string, end func(), err error) {
	id = rand.Text()
	conn, err := c.api.DialHijack(ctx, "/session", "h2c", map[string][]string{
		"X-Docker-Expose-Session-Uuid": {id},
		"X-Docker-Expose-Session-Name": {"opendeploy"},
	})
	if err != nil {
		return "", nil, translate(err)
	}
	// Here Docker is who asks, so the panel is the server of the connection.
	server := &http.Server{Handler: http.HandlerFunc(answerSession), Protocols: new(http.Protocols), ReadHeaderTimeout: time.Minute}
	server.Protocols.SetUnencryptedHTTP2(true)
	one := &oneConn{conn: make(chan net.Conn, 1), addr: conn.LocalAddr(), closed: make(chan struct{})}
	one.conn <- conn
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = server.Serve(one)
	}()
	return id, func() {
		_ = server.Close()
		_ = conn.Close()
		<-ended
	}, nil
}

func answerSession(w http.ResponseWriter, r *http.Request) {
	// No question is long.
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
	w.Header().Set("Content-Type", "application/grpc")
	if r.URL.Path != healthPath {
		w.Header().Set("Grpc-Status", grpcUnimplemented)
		return
	}
	w.Header().Set("Trailer", "Grpc-Status")
	_, _ = w.Write(serving)
	w.Header().Set("Grpc-Status", "0")
}

// oneConn is a listener that has only one connection, which is already open.
type oneConn struct {
	conn   chan net.Conn
	addr   net.Addr
	once   sync.Once
	closed chan struct{}
}

func (l *oneConn) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conn:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *oneConn) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *oneConn) Addr() net.Addr { return l.addr }
