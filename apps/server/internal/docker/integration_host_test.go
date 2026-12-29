//go:build integration

package docker

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest/openssh"
)

// The terminal of the server is not one of a container: it has the files and the
// processes of the server, and nothing stays when it closes.
//
// With Podman, the server is one that the test starts. With Docker, it is the one
// where the Docker runs, so somebody has to allow it.
func TestIntegrationServerTerminal(t *testing.T) {
	if openssh.Engine() == openssh.Docker && os.Getenv("ODTEST_ALLOW_HOST") != "1" {
		t.Skip("it opens a shell of root on the server of this Docker: ODTEST_ALLOW_HOST=1")
	}
	c, ctx := engine(t)
	info, err := c.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opened, image, err := c.OpenServerTerminal(ctx, "", 111, 33)
	if info.Rootless {
		if !errors.Is(err, ErrNoHost) {
			t.Fatalf("without root: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.ImageRemove(ctx, image, client.ImageRemoveOptions{Force: true})
	})
	defer func() { _ = opened.Close() }()
	said := make(chan string, 1)
	go func() {
		text, _ := io.ReadAll(opened)
		said <- string(text)
	}()
	time.Sleep(2 * time.Second)
	if err := opened.Resize(ctx, 120, 40); err != nil {
		t.Error(err)
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := io.WriteString(opened, "unset HISTFILE; echo \"<$(id -un) $HOME $(cat /proc/1/comm) $(stty size)>\"; exit 3\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case text := <-said:
		if !strings.Contains(text, "<root /root ") || !strings.Contains(text, " 40 120>") || strings.Contains(text, "<root /root sleep ") {
			t.Errorf("it says %q", text)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the shell does not end")
	}
	if code, err := opened.ExitCode(ctx); err != nil || code != 3 {
		t.Errorf("the code is %d, %v", code, err)
	}
	_ = opened.Close()
	left, err := c.ofHost(ctx, hostTerminal)
	if err != nil || len(left) != 0 {
		t.Errorf("it left %v, %v", left, err)
	}
	if _, again, err := c.OpenServerTerminal(ctx, image, 80, 24); err != nil || again != image {
		t.Errorf("the second one uses %q, %v", again, err)
	}
	if err := c.CloseServerTerminals(ctx); err != nil {
		t.Error(err)
	}
	if left, err = c.ofHost(ctx, hostTerminal); err != nil || len(left) != 0 {
		t.Errorf("what a panel left stays: %v, %v", left, err)
	}
}
