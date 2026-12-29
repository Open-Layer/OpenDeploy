//go:build integration

package remote_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest/openssh"
)

// The panel enters a server with OpenSSH, and not only the one of the tests.
// See internal/docker/integration_test.go for when these tests run.

func openServer(t *testing.T, options []string) (*openssh.Server, context.Context) {
	t.Helper()
	return openServerWith(t, openssh.Docker, options)
}

func openServerWith(t *testing.T, engine string, options []string) (*openssh.Server, context.Context) {
	t.Helper()
	host := os.Getenv("ODTEST_DOCKER_HOST")
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	server, err := openssh.Start(ctx, host, engine, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	return server, ctx
}

func TestIntegrationOpenSSH(t *testing.T) {
	t.Parallel()
	server, ctx := openServer(t, openssh.Forwarding)
	conn, err := remote.Open(ctx, server.Target(), remote.Login{Key: server.Key}, remote.Known{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	system, err := conn.Detect(ctx, "")
	if err != nil || system.Docker != remote.DockerReady || !strings.HasPrefix(system.System, "Alpine Linux") || system.Name == "" || system.Machine == "" {
		t.Errorf("the server is %+v, %v", system, err)
	}
	// The same program answers again.
	for range 2 {
		measures, err := conn.Measure(ctx)
		if err != nil || !strings.Contains(measures, "MemTotal:") || !strings.Contains(measures, "cpu ") {
			t.Errorf("the server measures %q, %v", measures, err)
		}
	}
	if err := conn.Alive(5 * time.Second); err != nil {
		t.Errorf("the server does not answer: %v", err)
	}
	api := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return conn.DialDocker(ctx, remote.Socket) }}}
	response, err := api.Get("http://docker/_ping")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if string(body) != "OK" {
		t.Errorf("Docker answers %q", body)
	}

	// The same server enters with its fingerprint, and another key does not.
	again, err := remote.Open(ctx, server.Target(), remote.Login{Key: server.Key}, remote.Known{HostKey: conn.HostKey()})
	if err != nil {
		t.Fatalf("the server that the panel knows: %v", err)
	}
	_ = again.Close()
	text, _ := remote.NewKey()
	other, err := remote.ParseKey(text)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := remote.Open(ctx, server.Target(), remote.Login{Key: other}, remote.Known{}); remote.ProblemOf(err) != remote.Refused {
		t.Errorf("another key: %v", err)
	}
}

// TestIntegrationPasswords enters the two kinds of servers that take a password:
// the ones that say so, and the ones that ask for it as PAM does.
func TestIntegrationPasswords(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		engine  string
		options []string
	}{
		"password":             {openssh.Docker, []string{"PasswordAuthentication=yes"}},
		"keyboard-interactive": {openssh.Podman, []string{"PasswordAuthentication=no", "KbdInteractiveAuthentication=yes", "UsePAM=yes"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			options := []string{"-o", "PermitRootLogin=yes"}
			for _, option := range one.options {
				options = append(options, "-o", option)
			}
			server, ctx := openServerWith(t, one.engine, options)
			const password = "only for this test"
			if err := server.SetPassword(ctx, password); err != nil {
				t.Fatal(err)
			}
			if _, err := remote.Open(ctx, server.Target(), remote.Login{Password: "another"}, remote.Known{}); remote.ProblemOf(err) != remote.RefusedPassword {
				t.Errorf("a wrong password: %v", err)
			}
			hostKey, err := remote.HostKeyOf(ctx, server.Target())
			if err != nil {
				t.Fatal(err)
			}
			conn, err := remote.Open(ctx, server.Target(), remote.Login{Password: password}, remote.Known{HostKey: hostKey})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()

			shell, err := conn.Shell(ctx, 111, 33)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = shell.Close() }()
			if err := shell.Resize(ctx, 120, 40); err != nil {
				t.Error(err)
			}
			if _, err := io.WriteString(shell, "echo \"<$(id -un) $HOME $(stty size) $TERM>\"; exit 4\r"); err != nil {
				t.Fatal(err)
			}
			said, err := io.ReadAll(shell)
			if err != nil || !strings.Contains(string(said), "<root /root 40 120 xterm-256color>") {
				t.Errorf("the shell says %q, %v", said, err)
			}
			if code, err := shell.ExitCode(ctx); err != nil || code != 4 {
				t.Errorf("the code is %d, %v", code, err)
			}
		})
	}
}

// TestIntegrationOpenSSHThatBlocks uses each option that closes the way to the
// socket of Docker.
func TestIntegrationOpenSSHThatBlocks(t *testing.T) {
	t.Parallel()
	for _, option := range []string{"AllowTcpForwarding=no", "AllowStreamLocalForwarding=no", "DisableForwarding=yes"} {
		t.Run(option, func(t *testing.T) {
			t.Parallel()
			server, ctx := openServer(t, append([]string{"-o", option}, openssh.Forwarding...))
			conn, err := remote.Open(ctx, server.Target(), remote.Login{Key: server.Key}, remote.Known{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			if system, err := conn.Detect(ctx, ""); err != nil || system.Docker != remote.DockerBlocked {
				t.Errorf("the server is %+v, %v", system, err)
			}
		})
	}
}
