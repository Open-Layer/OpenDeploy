package docker

import (
	"context"
	"sync"
)

// broadcast gives the values of one source to everybody who follows them. The
// source starts with the first follower and stops with the last one, so ten
// open pages do not mean ten times the work, and none means no work.
type broadcast[T any] struct {
	// source sends values until its context ends or it fails.
	source func(ctx context.Context, send func(T) error) error

	mu  sync.Mutex
	run *broadcastRun[T]
}

// broadcastRun is the source from a start to its end.
type broadcastRun[T any] struct {
	stop      context.CancelFunc
	followers map[chan T]struct{}
	last      T
	started   bool
	// done closes when the source ends, and then err says why.
	done chan struct{}
	err  error
}

// follow sends the last value, if there is one, and then each new one. It
// returns when the context ends, when send fails or when the source ends.
func (b *broadcast[T]) follow(ctx context.Context, send func(T) error) error {
	values := make(chan T, 1)
	run := b.join(values)
	defer b.leave(run, values)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case value := <-values:
			if err := send(value); err != nil {
				return err
			}
		case <-run.done:
			return run.err
		}
	}
}

func (b *broadcast[T]) join(values chan T) *broadcastRun[T] {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run == nil {
		// The source does not end with the request that starts it: others
		// can follow it after that one goes away.
		ctx, stop := context.WithCancel(context.Background())
		run := &broadcastRun[T]{stop: stop, followers: map[chan T]struct{}{}, done: make(chan struct{})}
		b.run = run
		go func() {
			err := b.source(ctx, func(value T) error {
				b.publish(run, value)
				return nil
			})
			stop()
			b.mu.Lock()
			defer b.mu.Unlock()
			b.forget(run)
			run.err = err
			close(run.done)
		}()
	}
	if b.run.started {
		values <- b.run.last
	}
	b.run.followers[values] = struct{}{}
	return b.run
}

func (b *broadcast[T]) leave(run *broadcastRun[T], values chan T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(run.followers, values)
	if len(run.followers) == 0 {
		run.stop()
		b.forget(run)
	}
}

// forget makes the next follower start the source again.
func (b *broadcast[T]) forget(run *broadcastRun[T]) {
	if b.run == run {
		b.run = nil
	}
}

func (b *broadcast[T]) publish(run *broadcastRun[T], value T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	run.last, run.started = value, true
	for follower := range run.followers {
		// A follower that does not keep up gets the new value in the place of
		// the one that it did not take. Only this function sends, so there is
		// always room after that.
		select {
		case <-follower:
		default:
		}
		follower <- value
	}
}
