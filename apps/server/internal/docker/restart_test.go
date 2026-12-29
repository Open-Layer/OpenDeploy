package docker

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/mount"
)

func TestTheContainerThatRestartsOnlySpeaksWithTheSystem(t *testing.T) {
	plan := restarterPlan("sha256:restarter")
	host := plan.host
	if host.Privileged || host.NetworkMode != "none" || host.PidMode != "" || host.IpcMode != "" || len(host.CapAdd) != 0 || !slices.Equal(host.CapDrop, []string{"ALL"}) ||
		!host.ReadonlyRootfs || !host.AutoRemove || !slices.Contains(host.SecurityOpt, "no-new-privileges") {
		t.Errorf("it has too much: %+v", host)
	}
	if len(host.Binds) != 0 || len(host.Mounts) != 1 {
		t.Fatalf("it mounts %v and %+v", host.Binds, host.Mounts)
	}
	if m := host.Mounts[0]; m.Type != mount.TypeBind || m.Source != systemBus || !m.ReadOnly || m.BindOptions.CreateMountpoint {
		t.Errorf("it mounts %+v", m)
	}
	// Nobody else can use the name, and nobody has to know that it ended.
	if !IsTemporary(plan.name) || plan.config.Image != "sha256:restarter" {
		t.Errorf("it is %q, %+v", plan.name, plan.config)
	}
}

func TestAServerThatCannotRestart(t *testing.T) {
	d := newDaemon(t)
	d.image("restarter", map[string]any{"Labels": map[string]string{restarterHelper.label: restarterHelper.version}})
	const known = "sha256:restarter"

	// Without systemd it has no socket.
	d.fail["create "+restarterName] = failure{http.StatusBadRequest, "invalid mount config for type \"bind\": bind source path does not exist: " + systemBus}
	if image, err := d.client("").RestartServer(t.Context(), known); !errors.Is(err, ErrNoRestart) || image != known {
		t.Errorf("without systemd: %q, %v", image, err)
	}

	// Whoever does not have root cannot restart it, and the panel does not try.
	d.security = []string{"name=seccomp,profile=builtin", "name=rootless"}
	d.steps = nil
	if image, err := d.client("").RestartServer(t.Context(), known); !errors.Is(err, ErrNoRestart) || image != known || len(d.steps) != 0 {
		t.Errorf("without root: %q, %v, after %v", image, err, d.steps)
	}
}

// system is what a server answers to the container that asks it to restart.
type system struct {
	Copier
	line, problem string
	code          int
	err           error
	// hangs says that nobody tells how the program ended.
	hangs bool
	asked []string
}

func (s *system) Run(ctx context.Context, command []string, _ string, line func(text string)) (int, string, error) {
	s.asked = command
	for text := range strings.Lines(s.line) {
		line(strings.TrimSuffix(text, "\n"))
	}
	if s.hangs {
		<-ctx.Done()
		return 0, "", ctx.Err()
	}
	return s.code, s.problem, s.err
}

func TestWhatTheSystemAnswers(t *testing.T) {
	yes := &system{line: "method return time=1.2 sender=:1.3 -> destination=:1.4 serial=5 reply_serial=2\n   variant       string \"shutdown:sleep\"\n"}
	answer, err := askSystem(t.Context(), yes, loginManager+".Reboot", "boolean:false")
	if err != nil || !strings.Contains(answer, "shutdown") {
		t.Errorf("it says %q, %v", answer, err)
	}
	if got := yes.asked; got[0] != "dbus-send" || !slices.Equal(got[len(got)-2:], []string{loginManager + ".Reboot", "boolean:false"}) {
		t.Errorf("it asked %q", got)
	}
	// The server is ending, so the panel does not wait for the program.
	ending := &system{line: "method return time=1.2", hangs: true}
	if err := askRestart(t.Context(), ending); err != nil || ending.asked[len(ending.asked)-2] != loginManager+".Reboot" {
		t.Errorf("a server that is ending: %v, after %q", err, ending.asked)
	}
	// The engine can stop before it says how the program ended.
	if _, err := askSystem(t.Context(), &system{line: "method return time=1.2", err: ErrUnavailable}, "Reboot"); err != nil {
		t.Errorf("an engine that stops: %v", err)
	}

	for problem, want := range map[string]error{
		"Error org.freedesktop.DBus.Error.ServiceUnknown: The name org.freedesktop.login1 was not provided by any .service files":                 ErrNoRestart,
		"Failed to open connection to \"/run/dbus/system_bus_socket\" message bus: Failed to connect to socket: Permission denied":                ErrNoRestart,
		"Error org.freedesktop.DBus.Error.AccessDenied: Permission denied":                                                                        ErrNoRestart,
		"Error org.freedesktop.DBus.Error.InteractiveAuthorizationRequired: Interactive authentication required.":                                 ErrNoRestart,
		"Error org.freedesktop.login1.BlockedByInhibitorLock: Access denied due to active block inhibitor":                                        ErrRestartBlocked,
		"Error org.freedesktop.login1.OperationInProgress: There's already a shutdown or sleep operation in progress":                             ErrRestartBlocked,
		"Error org.freedesktop.DBus.Error.NoReply: Did not receive a reply. Possible causes include: the remote application did not send a reply": ErrFailed,
	} {
		if _, err := askSystem(t.Context(), &system{problem: problem, code: 1}, "Reboot"); !errors.Is(err, want) {
			t.Errorf("%s: %v", problem, err)
		}
	}
	if _, err := askSystem(t.Context(), &system{err: ErrUnavailable}, "Reboot"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("without an answer: %v", err)
	}
}
