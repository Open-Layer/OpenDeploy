package stacks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// maxLog is how much of what a build writes the panel keeps, in bytes. When
// there is more, the start goes: the end says why it failed.
const maxLog = 512 << 10

// buildLog is what the builds of a release write.
type buildLog struct {
	mu   sync.Mutex
	text []byte
	// left is how many bytes of the start are gone.
	left    int64
	ended   bool
	changed chan struct{}
}

const cutLog = "[...]\n"

func (l *buildLog) write(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text = append(l.text, text...)
	// Not each time: moving the text has a price.
	if more := len(l.text) - maxLog; more > maxLog/4 {
		l.left += int64(more)
		l.text = append(l.text[:0], l.text[more:]...)
	}
	l.tell()
}

func (l *buildLog) tell() {
	close(l.changed)
	l.changed = make(chan struct{})
}

// end says that nothing else comes, and returns what to store.
func (l *buildLog) end() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended = true
	l.tell()
	text := l.text[max(len(l.text)-maxLog, 0):]
	return shorten(text, l.left > 0 || len(l.text) > maxLog)
}

// shorten returns a text as a person can read it. One without its start begins
// with the next line, which also is where a character starts.
func shorten(text []byte, cut bool) string {
	out := string(text)
	if cut {
		if _, rest, found := strings.Cut(out, "\n"); found {
			out = rest
		}
		out = cutLog + out
	}
	return strings.ToValidUTF8(out, "\ufffd")
}

// after returns what the log has from a place, the next place, and a channel
// that closes when there is more.
func (l *buildLog) after(place int64) (text string, next int64, ended bool, changed <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := place < l.left
	from := l.text[max(place-l.left, 0):]
	// A character can come in two pieces.
	if size := len(from); !l.ended {
		for back := 1; back < utf8.UTFMax && back <= size; back++ {
			if r := from[size-back]; utf8.RuneStart(r) {
				if !utf8.FullRune(from[size-back:]) {
					from = from[:size-back]
				}
				break
			}
		}
	}
	next = max(place, l.left) + int64(len(from))
	return shorten(from, cut), next, l.ended, l.changed
}

func (d *deployment) write(text string) { d.log.write(text) }

// FollowLog sends what the builds of a release wrote, and what they write until
// it ends.
func (s *Service) FollowLog(ctx context.Context, name string, number int64, send func(text string) error) error {
	stored, err := s.Store.Stack(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return s.unmanaged(ctx, name)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	d := s.last[name]
	s.mu.Unlock()
	if d == nil || d.release() != number {
		text, err := s.Store.ReleaseLog(ctx, stored.ID, number)
		if errors.Is(err, store.ErrNotFound) {
			return spec.NotFound("stack.no_release", "the stack does not have this release")
		}
		if err != nil {
			return err
		}
		return send(text)
	}
	for place := int64(0); ; {
		text, next, ended, changed := d.log.after(place)
		if text != "" || place == 0 {
			if err := send(text); err != nil {
				return err
			}
		}
		if place = next; ended {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(followEvery):
		}
	}
}

func (d *deployment) release() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.value.Release
}
