package remote

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest"
)

// newLink starts a link with short waits.
func newLink(t *testing.T, target Target, key *Key, hostKey string) *Link {
	t.Helper()
	link := NewLink(LinkOptions{
		Target: target, Login: Login{Key: key}, HostKey: hostKey,
		Timing: Timing{Ask: 50 * time.Millisecond, Answer: 200 * time.Millisecond, FirstWait: 20 * time.Millisecond, LastWait: 100 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { link.Run(ctx) })
	t.Cleanup(func() {
		cancel()
		running.Wait()
	})
	return link
}

// until waits for a status.
func until(t *testing.T, link *Link, state State, problem Problem) Status {
	t.Helper()
	limit := time.After(10 * time.Second)
	for {
		link.mu.Lock()
		status, changed := link.status, link.changed
		link.mu.Unlock()
		if status.State == state && status.Problem == problem {
			return status
		}
		select {
		case <-changed:
		case <-limit:
			t.Fatalf("the link is %+v, and not %s %s", status, state, problem)
		}
	}
}

func TestLinkComesBack(t *testing.T) {
	server, target, key := newServer(t)
	link := newLink(t, target, key, "")
	// The first question waits for the first connection.
	docker, err := link.DialDocker(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	until(t, link, Connected, "")

	for name, lose := range map[string]func(){"cut": server.Cut, "frozen": server.Freeze} {
		t.Run(name, func(t *testing.T) {
			docker, err := link.DialDocker(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			attempts := server.Attempts()
			lose()
			if _, err := docker.Read(make([]byte, 1)); ProblemOf(err) != Lost {
				t.Errorf("who was reading saw %v", err)
			}
			for server.Attempts() == attempts {
				time.Sleep(5 * time.Millisecond)
			}
			until(t, link, Connected, "")
			if again, err := link.DialDocker(t.Context()); err != nil {
				t.Errorf("the new connection does not work: %v", err)
			} else {
				_ = again.Close()
			}
		})
	}
	_ = docker.Close()
}

// The end of what Docker says is not the loss of the server.
func TestLinkTellsTheEndApart(t *testing.T) {
	_, target, key := newServer(t)
	link := newLink(t, target, key, "")
	docker, err := link.DialDocker(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_ = docker.(interface{ CloseWrite() error }).CloseWrite()
	_ = docker.Close()
	if _, err := docker.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("the end is %v", err)
	}
}

func TestLinkDoesNotInsist(t *testing.T) {
	server, target, key := newServer(t)
	known := open(t, target, key, "").HostKey()

	t.Run("a refused key", func(t *testing.T) {
		server.Accept()
		link := newLink(t, target, key, known)
		until(t, link, Disconnected, Refused)
		attempts := server.Attempts()
		time.Sleep(300 * time.Millisecond)
		if now := server.Attempts(); now != attempts {
			t.Errorf("it tried %d times more", now-attempts)
		}
		// Nobody waits for it, not even who is patient.
		start := time.Now()
		if _, err := link.DialDocker(WithPatience(t.Context(), time.Minute)); ProblemOf(err) != Refused || time.Since(start) > 5*time.Second {
			t.Errorf("the error is %v", err)
		}
		server.Accept(key.Public())
		link.Retry()
		until(t, link, Connected, "")
	})
	t.Run("another server", func(t *testing.T) {
		link := newLink(t, target, key, known)
		until(t, link, Connected, "")
		server.Renew()
		server.Cut()
		until(t, link, Disconnected, Changed)
		attempts := server.Attempts()
		time.Sleep(300 * time.Millisecond)
		if now := server.Attempts(); now != attempts {
			t.Errorf("it tried %d times more", now-attempts)
		}
	})
}

func TestPatience(t *testing.T) {
	server, target, key := newServer(t)
	link := newLink(t, target, key, "")
	until(t, link, Connected, "")
	server.Accept()
	server.Accept(key.Public())

	t.Run("the server comes back", func(t *testing.T) {
		server.Freeze()
		// Nobody knows yet that the connection does not work.
		docker, err := link.DialDocker(WithPatience(t.Context(), 10*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		_ = docker.Close()
	})
	t.Run("the server does not come back", func(t *testing.T) {
		other := remotetest.New(t, key.Public())
		lonely := newLink(t, Target{Host: "127.0.0.1", Port: other.Port(), User: "root"}, key, "")
		until(t, lonely, Connected, "")
		other.Close()
		until(t, lonely, Disconnected, Unreachable)
		start := time.Now()
		if _, err := lonely.DialDocker(t.Context()); ProblemOf(err) == "" || time.Since(start) > time.Second {
			t.Errorf("who is not patient waited %s for %v", time.Since(start), err)
		}
		if _, err := lonely.DialDocker(WithPatience(t.Context(), time.Second)); ProblemOf(err) == "" || time.Since(start) > 5*time.Second {
			t.Errorf("who is patient waited %s for %v", time.Since(start), err)
		}
	})
}

// Asking for another connection ends what was open, and trying again does not
// change since when a server is lost.
func TestLinkReconnects(t *testing.T) {
	server, target, key := newServer(t)
	link := newLink(t, target, key, "")
	docker, err := link.DialDocker(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	attempts := server.Attempts()
	link.Reconnect()
	if _, err := docker.Read(make([]byte, 1)); ProblemOf(err) != Lost {
		t.Errorf("what was open ends with %v", err)
	}
	until(t, link, Connected, "")
	if server.Attempts() != attempts+1 {
		t.Errorf("it connected %d times more", server.Attempts()-attempts)
	}

	server.Accept()
	link.Reconnect()
	refused := until(t, link, Disconnected, Refused)
	link.Retry()
	if status, _ := link.Look(); status.State != Connecting {
		t.Errorf("while it tries again, the link is %+v", status)
	}
	if again := until(t, link, Disconnected, Refused); !again.Since.Equal(refused.Since) {
		t.Errorf("it is lost since %s, and was since %s", again.Since, refused.Since)
	}
}

// What started on a link that ended does not wait for it, not even with
// patience.
func TestLinkEnds(t *testing.T) {
	_, target, key := newServer(t)
	link := NewLink(LinkOptions{Target: target, Login: Login{Key: key}})
	ctx, cancel := context.WithCancel(t.Context())
	var running sync.WaitGroup
	running.Go(func() { link.Run(ctx) })
	until(t, link, Connected, "")
	cancel()
	running.Wait()
	start := time.Now()
	if _, err := link.DialDocker(WithPatience(t.Context(), time.Minute)); ProblemOf(err) != Lost || time.Since(start) > 5*time.Second {
		t.Errorf("after %s, the error is %v", time.Since(start), err)
	}
}
