package remote

import (
	"context"
	"errors"

	"golang.org/x/crypto/ssh"
)

// ErrNoShell says that the user has no shell there.
var ErrNoShell = errors.New("remote: the server does not give a shell to this user")

// Shell is what any client of SSH opens: the shell of the user on the server, for
// a person who asked for it. The panel writes nothing in it. See
// docs/adr/0032-terminal-of-the-server.md.
type Shell struct{ channel *channel }

// Shell opens one, with a size in characters.
func (c *Conn) Shell(ctx context.Context, cols, rows uint) (*Shell, error) {
	session, err := c.session(ctx)
	if errors.Is(err, errRefusedCommand) {
		return nil, ErrNoShell
	}
	if err != nil {
		return nil, err
	}
	asked := make(chan error, 1)
	go func() {
		size := sizeOf(cols, rows)
		accepted, err := session.SendRequest("pty-req", true, ssh.Marshal(struct {
			Term                      string
			Cols, Rows, Width, Height uint32
			Modes                     string
		}{Term: "xterm-256color", Cols: size.Cols, Rows: size.Rows, Modes: "\x00"}))
		if err == nil && accepted {
			accepted, err = session.SendRequest("shell", true, nil)
		}
		if err == nil && !accepted {
			err = ErrNoShell
		}
		asked <- err
	}()
	select {
	case err = <-asked:
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		_ = session.Close()
		if errors.Is(err, ErrNoShell) || ctx.Err() != nil {
			return nil, err
		}
		return nil, &Error{Problem: Lost, Err: err}
	}
	return &Shell{channel: session}, nil
}

// windowSize is the size of a terminal in a message of SSH: in characters, and in
// points, which nobody uses.
type windowSize struct{ Cols, Rows, Width, Height uint32 }

func sizeOf(cols, rows uint) windowSize {
	return windowSize{Cols: uint32(min(cols, 1<<16)), Rows: uint32(min(rows, 1<<16))} //nolint:gosec // it is not larger than that
}

func (s *Shell) Read(p []byte) (int, error)  { return s.channel.Read(p) }
func (s *Shell) Write(p []byte) (int, error) { return s.channel.Write(p) }

// Resize changes the size of the terminal.
func (s *Shell) Resize(_ context.Context, cols, rows uint) error {
	_, err := s.channel.SendRequest("window-change", false, ssh.Marshal(sizeOf(cols, rows)))
	return err
}

// ExitCode returns the code of a shell that ended.
func (s *Shell) ExitCode(ctx context.Context) (int, error) {
	select {
	case <-s.channel.ended:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	if s.channel.code < 0 {
		return 0, errors.New("remote: the server did not say how the shell ended")
	}
	return s.channel.code, nil
}

// Close ends it, as when somebody closes the window of a client of SSH: the server
// tells the shell, and what it runs.
func (s *Shell) Close() error { return s.channel.Close() }
