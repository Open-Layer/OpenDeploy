package docker

import (
	"context"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// bestShell runs bash where the container has it, and sh where it does not.
// It runs inside the container, for a person who asked for a terminal.
var bestShell = []string{"/bin/sh", "-c", "if [ -x /bin/bash ]; then exec /bin/bash; fi; exec /bin/sh"}

// OpenTerminal runs an interactive command inside a container.
func (c *Client) OpenTerminal(ctx context.Context, id string, options TerminalOptions) (Terminal, error) {
	target, err := c.ours(ctx, id)
	if err != nil {
		return nil, err
	}
	if target.State == nil || !target.State.Running || target.State.Paused || target.State.Restarting {
		return nil, ErrNotRunning
	}
	// Whoever runs commands in a container with access to the server has
	// that access too.
	if err := c.allowed(ctx, target.ID, target.HostConfig, ChangeOptions{AllowHostAccess: options.AllowHostAccess}); err != nil {
		return nil, err
	}

	command := options.Command
	if len(command) == 0 {
		command = bestShell
	}
	opened, err := c.openExec(ctx, target.ID, command, options.User, options.Cols, options.Rows)
	if err != nil {
		return nil, err
	}
	return opened, nil
}

// openExec runs an interactive command inside a container.
func (c *Client) openExec(ctx context.Context, id string, command []string, user string, cols, rows uint) (*terminal, error) {
	size := client.ConsoleSize{Height: rows, Width: cols}
	created, err := c.api.ExecCreate(ctx, id, client.ExecCreateOptions{
		User:         user,
		TTY:          true,
		ConsoleSize:  size,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		Env:          []string{"TERM=xterm-256color"},
		Cmd:          command,
	})
	if err != nil {
		return nil, translate(err)
	}
	attached, err := c.api.ExecAttach(ctx, created.ID, client.ExecAttachOptions{TTY: true, ConsoleSize: size})
	if err != nil {
		return nil, translate(err)
	}
	return &terminal{client: c, id: created.ID, attached: attached}, nil
}

type terminal struct {
	client   *Client
	id       string
	attached client.ExecAttachResult
	closing  sync.Once
}

func (t *terminal) Read(p []byte) (int, error)  { return t.attached.Reader.Read(p) }
func (t *terminal) Write(p []byte) (int, error) { return t.attached.Conn.Write(p) }

// Resize changes the size of the terminal.
func (t *terminal) Resize(ctx context.Context, cols, rows uint) error {
	_, err := t.client.api.ExecResize(ctx, t.id, client.ExecResizeOptions{Height: rows, Width: cols})
	return translate(err)
}

// ExitCode returns the code of a command that ended. Docker closes the
// connection a moment before it writes down the code, so this waits for it.
func (t *terminal) ExitCode(ctx context.Context) (int, error) {
	for {
		result, err := t.client.api.ExecInspect(ctx, t.id, client.ExecInspectOptions{})
		if err != nil {
			return 0, translate(err)
		}
		if !result.Running {
			return result.ExitCode, nil
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Close ends the terminal.
//
// Docker has no way to end a command that runs inside a container, and it
// goes on when the connection closes. So this does what a person would do
// before leaving: interrupt what runs, and end the shell. A program that
// ignores both stays in the container until it stops.
func (t *terminal) Close() error {
	t.closing.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if result, err := t.client.api.ExecInspect(ctx, t.id, client.ExecInspectOptions{}); err == nil && result.Running {
			const interrupt, endOfInput = 0x03, 0x04
			_ = t.attached.Conn.SetWriteDeadline(time.Now().Add(time.Second))
			if _, err := t.attached.Conn.Write([]byte{interrupt}); err == nil {
				time.Sleep(100 * time.Millisecond)
				_, _ = t.attached.Conn.Write([]byte{endOfInput})
				time.Sleep(100 * time.Millisecond)
			}
		}
		t.attached.Close()
	})
	return nil
}
