package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/events"
)

// shortDir returns a temporary directory with a short path. The path of a
// Unix socket has a limit of about a hundred characters, and the temporary
// directory of a test, which has the name of the test, passes it on macOS.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "od")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestAnEngineThatDoesNotAnswerIsUnavailable(t *testing.T) {
	// Creating the client works while Docker is stopped: the panel starts,
	// and it works when Docker is back.
	engine, err := New("unix://"+filepath.Join(shortDir(t), "none.sock"), "opendeploy/test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = engine.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := engine.Ping(ctx); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Ping = %v, want ErrUnavailable", err)
	}
	if _, err := engine.Info(ctx); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Info = %v, want ErrUnavailable", err)
	}
	if _, err := engine.Summary(ctx); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Summary = %v, want ErrUnavailable", err)
	}
	if _, err := engine.Prune(ctx, PruneOptions{Containers: true}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Prune = %v, want ErrUnavailable", err)
	}
	events, failed := engine.Events(ctx, time.Time{})
	select {
	case err := <-failed:
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("Events = %v, want ErrUnavailable", err)
		}
	case event, open := <-events:
		if open {
			t.Errorf("an engine that does not answer sent the event %+v", event)
		}
		if err := <-failed; !errors.Is(err, ErrUnavailable) {
			t.Errorf("Events = %v, want ErrUnavailable", err)
		}
	case <-ctx.Done():
		t.Error("Events did not report that the engine does not answer")
	}
}

func TestABadAddressIsRefused(t *testing.T) {
	if _, err := New("not an address", "opendeploy/test", ""); err == nil {
		t.Error("an address that is not one was accepted")
	}
}

func TestTranslate(t *testing.T) {
	daemon := func(kind error, message string) error {
		return fmt.Errorf("Error response from daemon: %s: %w", message, kind)
	}
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"not found", daemon(errdefs.ErrNotFound, "No such container: web"), ErrNotFound},
		{"conflict", daemon(errdefs.ErrConflict, "the container name is already in use"), ErrConflict},
		{"already exists", daemon(errdefs.ErrAlreadyExists, "network web already exists"), ErrConflict},
		{"invalid", daemon(errdefs.ErrInvalidArgument, "invalid reference format"), ErrInvalid},
		{"unavailable", daemon(errdefs.ErrUnavailable, "the daemon is shutting down"), ErrUnavailable},
		{"no permission on the socket", errors.New("permission denied while trying to connect to the Docker daemon socket"), ErrUnavailable},
		{"another server that does not answer", daemon(errdefs.ErrInternal, `Get "https://registry.example.com/v2/": dial tcp 10.0.0.9:443: connect: connection refused`), ErrFailed},
		{"no socket", errors.New("dial unix /var/run/docker.sock: connect: no such file or directory"), ErrUnavailable},
	}
	for _, tc := range cases {
		if got := translate(tc.err); !errors.Is(got, tc.want) {
			t.Errorf("%s: translate = %v, want %v", tc.name, got, tc.want)
		}
	}

	if translate(nil) != nil {
		t.Error("no error became an error")
	}
	if got := translate(context.Canceled); !errors.Is(got, context.Canceled) || errors.Is(got, ErrUnavailable) {
		t.Errorf("a request that was canceled became %v", got)
	}
	unexpected := translate(errors.New("something that nobody expected"))
	for _, known := range []error{ErrNotFound, ErrConflict, ErrInvalid, ErrUnavailable} {
		if errors.Is(unexpected, known) {
			t.Errorf("an unexpected error became %v", known)
		}
	}
}

func TestMessageIsWhatDockerSaid(t *testing.T) {
	err := translate(fmt.Errorf("Error response from daemon: %w", fmt.Errorf("conflict: unable to delete the image, a container uses it: %w", errdefs.ErrConflict)))
	want := "conflict: unable to delete the image, a container uses it: conflict"
	if got := Message(err); got != want {
		t.Errorf("Message = %q, want %q", got, want)
	}
	if Message(nil) != "" {
		t.Error("no error has a message")
	}
}

func TestEventOf(t *testing.T) {
	message := events.Message{
		Type:     events.ContainerEventType,
		Action:   events.ActionDie,
		Actor:    events.Actor{ID: "abc123", Attributes: map[string]string{"name": "web", "image": "nginx:alpine", "exitCode": "137", "com.example.secret": "a label that the panel does not pass on"}},
		Time:     1798340000,
		TimeNano: 1798340000123456789,
	}
	event := eventOf(message)
	want := Event{Time: time.Unix(0, 1798340000123456789).UTC(), Type: "container", Action: "die", ID: "abc123", Name: "web", Image: "nginx:alpine", ExitCode: "137"}
	if event != want {
		t.Errorf("event = %+v, want %+v", event, want)
	}

	message.TimeNano = 0
	if got := eventOf(message).Time; !got.Equal(time.Unix(1798340000, 0)) {
		t.Errorf("an event without nanoseconds has the time %v", got)
	}

	// The command of an exec can hold a secret, and it does not leave Docker.
	for action, want := range map[events.Action]string{
		"exec_create: mysql -uroot -pSECRET": "exec_create",
		"exec_start: /bin/sh -c env":         "exec_start",
		"exec_die":                           "exec_die",
		"health_status: healthy":             "health_status: healthy",
		"start":                              "start",
	} {
		message.Action = action
		if got := eventOf(message); got.Action != want || got.Asked {
			t.Errorf("the action %q became %+v, want %q", action, got, want)
		}
	}
	message.Action = events.ActionKill
	if !eventOf(message).Asked {
		t.Error("nobody asked a container that receives a signal to stop")
	}
}
