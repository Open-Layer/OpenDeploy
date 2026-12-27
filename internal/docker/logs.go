package docker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

const (
	// maxLogLine is the longest line that the panel keeps together. A longer
	// one becomes several.
	maxLogLine = 64 << 10
	// maxLogBatch is how many lines travel together at most.
	maxLogBatch = 500
)

// ContainerLogs sends what a container wrote, and what it writes while it
// runs.
func (c *Client) ContainerLogs(ctx context.Context, id string, options LogOptions, send func([]LogLine) error) error {
	request := client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Follow: true, Tail: strconv.Itoa(options.Tail)}
	if !options.Since.IsZero() {
		// Docker sends the lines from a moment on, that moment included.
		request.Since = options.Since.Add(time.Nanosecond).UTC().Format(time.RFC3339Nano)
		request.Tail = "all"
	}
	return c.readLogs(ctx, id, request, send)
}

// readLogs reads the log of a container until it ends.
func (c *Client) readLogs(ctx context.Context, id string, options client.ContainerLogsOptions, send func([]LogLine) error) error {
	result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return translate(err)
	}
	terminal := result.Container.Config != nil && result.Container.Config.Tty

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	body, err := c.api.ContainerLogs(ctx, result.Container.ID, options)
	if err != nil {
		return translate(err)
	}
	defer func() { _ = body.Close() }()

	lines := make(chan LogLine, maxLogBatch)
	ended := make(chan error, 1)
	go func() {
		defer close(lines)
		stdout := &lineSplitter{ctx: ctx, stream: "stdout", framed: !terminal, out: lines}
		stderr := &lineSplitter{ctx: ctx, stream: "stderr", framed: !terminal, out: lines}
		var err error
		if terminal {
			// A container with a terminal has one stream, without marks.
			_, err = io.Copy(stdout, body)
		} else {
			_, err = stdcopy.StdCopy(stdout, stderr, body)
		}
		stdout.flush()
		stderr.flush()
		ended <- err
	}()

	// Send the lines that are ready together. A container that writes a lot
	// makes large groups, and one that writes little is not delayed.
	for line := range lines {
		batch := []LogLine{line}
	ready:
		for len(batch) < maxLogBatch {
			select {
			case next, open := <-lines:
				if !open {
					break ready
				}
				batch = append(batch, next)
			default:
				break ready
			}
		}
		if err := send(batch); err != nil {
			return err
		}
	}
	err = <-ended
	if err == nil || errors.Is(err, io.EOF) || ctx.Err() != nil {
		return ctx.Err()
	}
	return translate(err)
}

// lineSplitter turns what Docker sends of one stream into lines. Each message
// starts with its time.
type lineSplitter struct {
	ctx    context.Context
	stream string
	// framed says that each call to Write has one message. Docker divides a
	// very long line in several messages, and each one has its time.
	framed bool
	out    chan<- LogLine

	rest []byte
	when time.Time
}

func (s *lineSplitter) Write(content []byte) (int, error) {
	size := len(content)
	if s.framed {
		when, text := cutTime(content)
		if len(s.rest) == 0 {
			s.when = when
		}
		content = text
	}
	for len(content) > 0 {
		end := bytes.IndexByte(content, '\n')
		if end < 0 {
			s.rest = append(s.rest, content...)
			if len(s.rest) >= maxLogLine {
				if err := s.emit(); err != nil {
					return 0, err
				}
			}
			break
		}
		s.rest = append(s.rest, content[:end]...)
		content = content[end+1:]
		if err := s.emit(); err != nil {
			return 0, err
		}
	}
	return size, nil
}

// flush sends what is left when the stream ends without the end of a line.
func (s *lineSplitter) flush() {
	if len(s.rest) > 0 {
		_ = s.emit()
	}
}

func (s *lineSplitter) emit() error {
	text, when := s.rest, s.when
	if !s.framed {
		when, text = cutTime(text)
	}
	text = bytes.TrimSuffix(text, []byte("\r"))
	// A program that draws its progress writes over the same line. What is
	// after the last return is what a person would see.
	if at := bytes.LastIndexByte(text, '\r'); at >= 0 {
		text = text[at+1:]
	}
	line := LogLine{Time: when, Stream: s.stream, Text: string(text)}
	s.rest = s.rest[:0]
	select {
	case s.out <- line:
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}

// cutTime separates the time at the start of a message from its text.
func cutTime(message []byte) (time.Time, []byte) {
	stamp, text, found := bytes.Cut(message, []byte(" "))
	if !found {
		// An empty line can come without the space.
		stamp, text = bytes.TrimRight(message, "\r\n"), message[len(bytes.TrimRight(message, "\r\n")):]
	}
	when, err := time.Parse(time.RFC3339Nano, string(stamp))
	if err != nil {
		return time.Time{}, message
	}
	return when.UTC(), text
}
