package remote

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// These two are the only commands that the panel runs on another server. They
// only read, and nothing that a person writes in the panel is part of them.
//
// SSH gives a command to the shell of the user, which can be any. So each text
// is one line without single quotes, backslashes or exclamation marks, that
// every shell gives to sh as it is. A test checks it.
const (
	// detect says what the server is, and whether it has Docker.
	detect = `s=` + Socket + `; ` +
		`if [ -S $s ]; then if [ -r $s ] && [ -w $s ]; then echo docker=ready; else echo docker=denied; fi; ` +
		`elif command -v dockerd >/dev/null 2>&1 || command -v docker >/dev/null 2>&1; then echo docker=stopped; ` +
		`else echo docker=missing; fi; ` +
		`echo "kernel=$(uname -s)"; echo "machine=$(uname -m)"; echo "name=$(uname -n)"; ` +
		`grep "^PRETTY_NAME=" /etc/os-release 2>/dev/null`

	// measure says how the server is, once for each line that it receives. It
	// ends when the connection does.
	measure = `while read -r _; do ` +
		`grep "^cpu" /proc/stat; grep -E "^(Mem|Swap)" /proc/meminfo; ` +
		`echo "load $(cat /proc/loadavg)"; echo "uptime $(cat /proc/uptime)"; ` +
		`echo disk; df -P -k /var/lib/docker 2>/dev/null || df -P -k /; ` +
		`echo ` + measureEnd + `; done`

	measureEnd = "opendeploy-end"
)

// command is what the panel asks SSH to run.
func command(text string) string { return "sh -c '" + text + "'" }

// Docker is what a server has of Docker.
type Docker string

const (
	// DockerReady says that the panel can use it.
	DockerReady Docker = "ready"
	// DockerDenied says that it is there, and the user cannot use it.
	DockerDenied Docker = "denied"
	// DockerStopped says that it is installed, and does not run.
	DockerStopped Docker = "stopped"
	// DockerMissing says that it is not installed.
	DockerMissing Docker = "missing"
	// DockerBlocked says that it is ready, and that the configuration of SSH
	// does not let the panel reach its socket. OpenSSH needs two options for
	// that: AllowStreamLocalForwarding, and AllowTcpForwarding too.
	DockerBlocked Docker = "blocked"
	// DockerUnknown says that the server did not say it.
	DockerUnknown Docker = "unknown"
)

// System is what a server says about itself. The texts can be empty.
type System struct {
	Docker Docker
	// Name is the one of the machine, and System the one of its Linux.
	Name    string
	System  string
	Machine string
}

// Detect asks the server what it is, and whether it has Docker.
func (c *Conn) Detect(ctx context.Context) (System, error) {
	output, err := c.output(ctx, detect)
	if err != nil {
		var ended *ssh.ExitError
		if !errors.As(err, &ended) && !errors.Is(err, errRefusedCommand) {
			return System{}, err
		}
		// The user has no shell, or the last command did not find its file.
	}
	out := parseSystem(output)
	if out.Docker != DockerReady && out.Docker != DockerUnknown {
		return out, nil
	}
	// The socket says the truth.
	conn, err := c.DialDocker(ctx)
	switch {
	case err == nil:
		_ = conn.Close()
		out.Docker = DockerReady
	case ProblemOf(err) != NoSocket:
		return System{}, err
	case out.Docker == DockerReady:
		out.Docker = DockerBlocked
	}
	return out, nil
}

func parseSystem(output string) System {
	out := System{Docker: DockerUnknown}
	kernel := ""
	for line := range strings.Lines(output) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		value = clean(strings.Trim(value, `"'`), 100)
		switch name {
		case "docker":
			switch found := Docker(value); found {
			case DockerReady, DockerDenied, DockerStopped, DockerMissing:
				out.Docker = found
			}
		case "name":
			out.Name = value
		case "machine":
			out.Machine = value
		case "kernel":
			kernel = value
		case "PRETTY_NAME":
			out.System = value
		}
	}
	if out.System == "" {
		out.System = kernel
	}
	return out
}

var errRefusedCommand = errors.New("remote: the server does not run commands")

// session opens what a command needs.
func (c *Conn) session() (*ssh.Session, error) {
	session, err := c.client.NewSession()
	if err == nil {
		return session, nil
	}
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) {
		return nil, errRefusedCommand
	}
	return nil, &Error{Problem: Lost, Err: err}
}

// output runs one of the commands and returns what it writes, up to a limit.
func (c *Conn) output(ctx context.Context, text string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	opened := make(chan *ssh.Session, 1)
	go func() {
		session, err := c.session()
		if err != nil {
			done <- result{err: err}
			return
		}
		opened <- session
		defer func() { _ = session.Close() }()
		written, err := session.StdoutPipe()
		if err != nil {
			done <- result{err: err}
			return
		}
		if err := session.Start(command(text)); err != nil {
			done <- result{err: errRefusedCommand}
			return
		}
		content, err := io.ReadAll(io.LimitReader(written, maxOutput))
		if err == nil && len(content) < maxOutput {
			err = session.Wait()
		}
		done <- result{text: string(content), err: err}
	}()
	select {
	case r := <-done:
		return r.text, r.err
	case <-ctx.Done():
		// Closing it ends the one that waits. If it is not open yet, the
		// connection does not answer, and Link.watch ends it.
		select {
		case session := <-opened:
			_ = session.Close()
		default:
		}
		return "", ctx.Err()
	}
}

// meter is the command that measures the server. It stays there, so measuring
// does not start programs each time to enter.
type meter struct {
	session *ssh.Session
	in      io.WriteCloser
	out     *bufio.Reader
}

func (m *meter) close() { _ = m.session.Close() }

// Measure asks the server how it is, and returns the text that the package
// hostinfo reads.
func (c *Conn) Measure(ctx context.Context) (string, error) {
	c.meterMu.Lock()
	defer c.meterMu.Unlock()
	type result struct {
		text  string
		meter *meter
		err   error
	}
	done := make(chan result, 1)
	current := c.meter
	c.meter = nil
	go func() {
		if current == nil {
			var err error
			if current, err = c.startMeter(); err != nil {
				done <- result{err: err}
				return
			}
		}
		text, err := current.ask()
		done <- result{text: text, meter: current, err: err}
	}()
	timer := time.NewTimer(commandTimeout)
	defer timer.Stop()
	var ended error
	select {
	case r := <-done:
		if r.err == nil {
			c.meter = r.meter
		} else if r.meter != nil {
			r.meter.close()
		}
		return r.text, r.err
	case <-ctx.Done():
		ended = ctx.Err()
	case <-timer.C:
		ended = context.DeadlineExceeded
	}
	// Nobody waits for it anymore. It ends when it answers, or with the
	// connection.
	go func() {
		if r := <-done; r.meter != nil {
			r.meter.close()
		}
	}()
	return "", ended
}

func (c *Conn) startMeter() (*meter, error) {
	session, err := c.session()
	if err != nil {
		return nil, err
	}
	in, errIn := session.StdinPipe()
	out, errOut := session.StdoutPipe()
	if err := errors.Join(errIn, errOut); err != nil {
		_ = session.Close()
		return nil, err
	}
	if err := session.Start(command(measure)); err != nil {
		_ = session.Close()
		return nil, errRefusedCommand
	}
	return &meter{session: session, in: in, out: bufio.NewReader(out)}, nil
}

func (m *meter) ask() (string, error) {
	if _, err := io.WriteString(m.in, "\n"); err != nil {
		return "", err
	}
	var text strings.Builder
	for {
		line, err := m.out.ReadSlice('\n')
		if err != nil {
			// Also a line that is too long: it is not one of ours.
			return "", err
		}
		if strings.TrimSpace(string(line)) == measureEnd {
			return text.String(), nil
		}
		if text.Len()+len(line) > maxOutput {
			return "", errors.New("remote: the server says too much about itself")
		}
		_, _ = text.Write(line)
	}
}
