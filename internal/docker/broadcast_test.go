package docker

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// counter is a source that sends 1, 2, 3 and so on when a test says so.
type counter struct {
	starts, stops atomic.Int32
	next          chan error
}

func (c *counter) run(ctx context.Context, send func(int) error) error {
	c.starts.Add(1)
	defer c.stops.Add(1)
	for value := 1; ; value++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-c.next:
			if err != nil {
				return err
			}
			if err := send(value); err != nil {
				return err
			}
		}
	}
}

type follower struct {
	values chan int
	ended  chan error
	leave  context.CancelFunc
}

func followIt(b *broadcast[int]) follower {
	ctx, cancel := context.WithCancel(context.Background())
	f := follower{values: make(chan int, 10), ended: make(chan error, 1), leave: cancel}
	go func() {
		f.ended <- b.follow(ctx, func(value int) error {
			f.values <- value
			return nil
		})
	}()
	return f
}

func receive[T any](t *testing.T, from <-chan T) T {
	t.Helper()
	select {
	case value := <-from:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
		panic("unreachable")
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

func TestABroadcastWorksOnceForEverybody(t *testing.T) {
	source := &counter{next: make(chan error)}
	b := &broadcast[int]{source: source.run}

	first := followIt(b)
	source.next <- nil
	if got := receive(t, first.values); got != 1 {
		t.Fatalf("the first value is %d", got)
	}
	// Who arrives later has the last value at once, without a new start.
	second := followIt(b)
	if got := receive(t, second.values); got != 1 {
		t.Errorf("the second follower started with %d", got)
	}
	// The one that started the source goes away, and the other one stays.
	first.leave()
	if err := receive(t, first.ended); !errors.Is(err, context.Canceled) {
		t.Errorf("the first follower ended with %v", err)
	}
	source.next <- nil
	if got := receive(t, second.values); got != 2 {
		t.Errorf("the second follower got %d", got)
	}
	if source.starts.Load() != 1 || source.stops.Load() != 0 {
		t.Errorf("the source started %d times and stopped %d", source.starts.Load(), source.stops.Load())
	}

	// Without followers it does not work, and the next one starts it again.
	second.leave()
	receive(t, second.ended)
	eventually(t, "the source works for nobody", func() bool { return source.stops.Load() == 1 })
	third := followIt(b)
	defer third.leave()
	source.next <- nil
	if got := receive(t, third.values); got != 1 || source.starts.Load() != 2 {
		t.Errorf("after a new start, the first value is %d, and the source started %d times", got, source.starts.Load())
	}
}

func TestABroadcastThatFailsTellsEverybody(t *testing.T) {
	source := &counter{next: make(chan error)}
	b := &broadcast[int]{source: source.run}
	followers := []follower{followIt(b), followIt(b)}
	source.next <- nil
	for _, f := range followers {
		receive(t, f.values)
	}
	source.next <- ErrUnavailable
	for _, f := range followers {
		if err := receive(t, f.ended); !errors.Is(err, ErrUnavailable) {
			t.Errorf("a follower ended with %v", err)
		}
	}
	again := followIt(b)
	defer again.leave()
	source.next <- nil
	if got := receive(t, again.values); got != 1 {
		t.Errorf("after the failure, the first value is %d", got)
	}
}

func TestASlowFollowerGetsTheLastValue(t *testing.T) {
	source := &counter{next: make(chan error)}
	b := &broadcast[int]{source: source.run}
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	busy, values := make(chan struct{}), make(chan int, 10)
	go func() {
		_ = b.follow(ctx, func(value int) error {
			values <- value
			<-busy
			return nil
		})
	}()
	source.next <- nil
	receive(t, values)
	// These come while it is busy, and the source does not wait for it.
	for range 3 {
		source.next <- nil
	}
	eventually(t, "the source did not go on", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.run.last == 4
	})
	close(busy)
	if got := receive(t, values); got != 4 {
		t.Errorf("the slow follower got %d, want the last one", got)
	}
}
