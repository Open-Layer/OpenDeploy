package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// message is a message of a log.
func message(kind byte, size int, text string) string {
	header := make([]byte, 8)
	header[0] = kind
	binary.BigEndian.PutUint32(header[4:], uint32(size)) //nolint:gosec // a small number
	return string(header) + text
}

func TestSeparateALog(t *testing.T) {
	long := strings.Repeat("x", maxFrame+100)
	from := message(1, 4, "one\n") + message(2, 4, "two\n") + message(1, 0, "") + message(1, len(long), long) + message(1, 6, "three\n") + message(2, 9, "half")
	var stdout, stderr bytes.Buffer
	if err := separate(&stdout, &stderr, strings.NewReader(from)); err != nil {
		t.Fatal(err)
	}
	if want := "one\n" + long[:maxFrame] + "three\n"; stdout.String() != want || stderr.String() != "two\n" {
		t.Errorf("stdout has %d bytes, want %d, and stderr is %q", stdout.Len(), len(want), stderr.String())
	}

	err := separate(io.Discard, io.Discard, strings.NewReader(message(3, 6, "broken")))
	if err == nil || Message(err) != "broken" {
		t.Errorf("an error of Docker is %v", err)
	}
	if err := separate(io.Discard, io.Discard, strings.NewReader(message(9, 1, "x"))); err == nil {
		t.Error("it read a kind of message that does not exist")
	}
	failed := errors.New("the reader left")
	if err := separate(writer(func([]byte) (int, error) { return 0, failed }), io.Discard, strings.NewReader(message(1, 1, "x"))); err != failed {
		t.Errorf("the error is %v", err)
	}
}

type writer func(p []byte) (int, error)

func (w writer) Write(p []byte) (int, error) { return w(p) }

// The size that a message says that it has takes no memory until it comes.
func TestAMessageThatLiesAboutItsSize(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := separate(io.Discard, io.Discard, strings.NewReader(message(1, 1<<31, "x"))); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 8<<20 {
		t.Errorf("it used %d MB", used>>20)
	}
}

// hostile is a Docker that answers what the test says.
// local is a Door of this computer.
type local string

func (l local) Socket() string { return string(l) }

func (l local) DialDocker(ctx context.Context) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", string(l))
}

func hostile(t *testing.T, answer http.HandlerFunc) *Client {
	t.Helper()
	socket := filepath.Join(shortDir(t), "d.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(answer)
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	c, err := NewRemote(local(socket), "opendeploy/test", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestAnAnswerWithoutAnEnd(t *testing.T) {
	// The server can still be writing when the panel leaves.
	var whole atomic.Bool
	c := hostile(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/_ping") {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		piece := []byte(strings.Repeat("x", 1<<20))
		_, _ = w.Write([]byte(`{"ID":"`))
		for range 200 {
			if _, err := w.Write(piece); err != nil {
				return
			}
		}
		whole.Store(true)
	})
	for name, ask := range map[string]func(ctx context.Context) error{
		"a document": func(ctx context.Context) error { _, err := c.Info(ctx); return err },
		"events": func(ctx context.Context) error {
			_, failed := c.Events(ctx, time.Time{})
			return <-failed
		},
		"a download": func(ctx context.Context) error {
			return c.PullImage(ctx, "nginx", nil, ChangeOptions{AllowHostAccess: true}, func(PullProgress) error { return nil })
		},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		if err := ask(ctx); err == nil || ctx.Err() != nil {
			t.Errorf("%s: %v", name, err)
		}
		cancel()
		if whole.Load() {
			t.Errorf("%s: the panel read everything", name)
		}
	}
}

// A stream can be as long as it wants: only its messages have a limit. The
// connection goes on for the next request, which has its own limit.
func TestAStreamHasNoEnd(t *testing.T) {
	c := hostile(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/images/create"):
			line := []byte(`{"status":"Downloading","id":"aaa","x":"` + strings.Repeat("x", 1<<20) + "\"}\n")
			for range 40 {
				if _, err := w.Write(line); err != nil {
					return
				}
			}
		case strings.HasSuffix(r.URL.Path, "/logs"):
			line := []byte(message(1, 1<<20, strings.Repeat("x", 1<<20-1)+"\n"))
			for range 40 {
				if _, err := w.Write(line); err != nil {
					return
				}
			}
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/json"):
			_, _ = w.Write([]byte(`{"Id":"c0de","Config":{},"HostConfig":{},"State":{},"NetworkSettings":{}}`))
		}
	})
	if err := c.PullImage(t.Context(), "nginx", nil, everything, func(PullProgress) error { return nil }); err != nil {
		t.Errorf("a long download: %v", err)
	}
	size := 0
	if err := c.ContainerLogs(t.Context(), "web", LogOptions{Tail: 100}, func(lines []LogLine) error {
		for _, line := range lines {
			size += len(line.Text)
		}
		return nil
	}); err != nil || size < 40<<20-100 {
		t.Errorf("a long log: %d MB, %v", size>>20, err)
	}
	for range 3 {
		if _, err := c.Containers(t.Context()); err != nil {
			t.Error(err)
		}
	}
}

func TestADownloadThatSaysNothing(t *testing.T) {
	defer func(before time.Duration) { pullSilence = before }(pullSilence)
	pullSilence = 100 * time.Millisecond
	for name, first := range map[string]string{"from the start": "", "in the middle": `{"status":"Pulling fs layer","id":"aaa"}` + "\n"} {
		c := hostile(t, func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "/images/create") {
				return
			}
			if first != "" {
				_, _ = w.Write([]byte(first))
				_ = http.NewResponseController(w).Flush()
			}
			<-r.Context().Done()
		})
		err := c.PullImage(t.Context(), "nginx", nil, ChangeOptions{AllowHostAccess: true}, func(PullProgress) error { return nil })
		if !errors.Is(err, ErrFailed) || Message(err) != "the registry does not answer" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A description without one of its parts is an error, and does not stop the
// panel.
func TestAContainerWithoutADescription(t *testing.T) {
	for _, body := range []string{"null", "{}", `{"Id":"c0de","Config":{},"State":{}}`} {
		c := hostile(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if strings.HasSuffix(r.URL.Path, "/containers/json") {
				_, _ = w.Write([]byte(`[{"Id":"c0de","Names":["/web"]}]`))
				return
			}
			_, _ = w.Write([]byte(body))
		})
		if _, err := c.ReplaceContainer(t.Context(), "web", ContainerSpec{Name: "web", Image: "nginx:1"}, everything); err == nil || !strings.Contains(err.Error(), "not complete") {
			t.Errorf("%s: changing it says %v", body, err)
		}
		if _, err := c.Container(t.Context(), "web"); err == nil || !strings.Contains(err.Error(), "not complete") {
			t.Errorf("%s: describing it says %v", body, err)
		}
	}
}
