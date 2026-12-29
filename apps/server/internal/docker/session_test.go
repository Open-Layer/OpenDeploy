package docker

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// BuildKit is the one that asks in a session, with gRPC over HTTP/2.
func TestSessionOfABuild(t *testing.T) {
	type answer struct {
		status, body string
	}
	answers := make(chan answer, 2)
	closed := make(chan error, 1)
	opened := make(chan string, 1)
	docker := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/session" || r.Header.Get("Upgrade") != "h2c" {
			w.Header().Set("Api-Version", "1.57")
			return
		}
		opened <- r.Header.Get("X-Docker-Expose-Session-Uuid")
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: h2c\r\n\r\n")
		transport := &http.Transport{Protocols: new(http.Protocols), DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}
		transport.Protocols.SetUnencryptedHTTP2(true)
		for _, path := range []string{"/moby.filesync.v1.Auth/GetTokenAuthority", healthPath} {
			response, err := transport.RoundTrip(httptest.NewRequest(http.MethodPost, "http://session"+path, strings.NewReader("\x00\x00\x00\x00\x00")))
			if err != nil {
				t.Error(err)
				return
			}
			body, _ := io.ReadAll(response.Body)
			answers <- answer{response.Header.Get("Grpc-Status") + response.Trailer.Get("Grpc-Status"), string(body)}
		}
		// The panel closes the connection when the build ends.
		transport.CloseIdleConnections()
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, err = io.Copy(io.Discard, bufio.NewReader(conn))
		closed <- err
	}))
	listener, err := net.Listen("unix", filepath.Join(shortDir(t), "d.sock"))
	if err != nil {
		t.Fatal(err)
	}
	docker.Listener = listener
	docker.Start()
	t.Cleanup(docker.Close)
	c, err := New("unix://"+listener.Addr().String(), "opendeploy/test", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	id, end, err := c.openSession(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := <-opened; got != id || id == "" {
		t.Errorf("the session is %q, and Docker has %q", id, got)
	}
	if got := <-answers; got != (answer{grpcUnimplemented, ""}) {
		t.Errorf("a question about a password: %+v", got)
	}
	if got := <-answers; got != (answer{"0", string(serving)}) {
		t.Errorf("the question of whether it is there: %+v", got)
	}
	end()
	<-closed
}

// A build that goes on without a session is the one of a Docker that has none.
func TestNoSession(t *testing.T) {
	d := newDaemon(t)
	d.unexpected = func(*http.Request) {}
	if _, _, err := d.client("").openSession(t.Context()); err == nil {
		t.Error("a session of a Docker that has none")
	}
}
