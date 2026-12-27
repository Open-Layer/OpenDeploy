package auth

import (
	"sync"
	"time"
)

// throttle slows down repeated failures, as wrong passwords. Each key, such
// as a username or an address, can fail a few times. After that it has to
// wait, and each new failure doubles the wait.
//
// It lives in memory: a restart of the panel forgets it, and that is fine,
// because a restart takes longer than the waits.
type throttle struct {
	mu       sync.Mutex
	entries  map[string]*attempts
	now      func() time.Time
	free     int           // failures that do not cause a wait
	window   time.Duration // a key that is quiet for this long starts again
	first    time.Duration // the first wait
	longest  time.Duration // the limit of the waits
	capacity int           // the keys that it remembers at most
}

type attempts struct {
	failures int
	last     time.Time
	until    time.Time
}

func newThrottle(now func() time.Time, free int) *throttle {
	return &throttle{
		entries:  map[string]*attempts{},
		now:      now,
		free:     free,
		window:   15 * time.Minute,
		first:    30 * time.Second,
		longest:  15 * time.Minute,
		capacity: 10_000,
	}
}

// wait returns how long the keys still have to wait. Zero means that they
// can try.
func (t *throttle) wait(keys ...string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	var longest time.Duration
	for _, key := range keys {
		if entry, ok := t.entries[key]; ok && entry.until.After(now) {
			longest = max(longest, entry.until.Sub(now))
		}
	}
	return longest
}

// fail records a failure of each key.
func (t *throttle) fail(keys ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for _, key := range keys {
		entry, ok := t.entries[key]
		if !ok || now.Sub(entry.last) > t.window {
			t.makeRoom(now)
			entry = &attempts{}
			t.entries[key] = entry
		}
		entry.failures++
		entry.last = now
		if extra := entry.failures - t.free; extra > 0 {
			delay := t.longest
			// Doubling more than twenty times is past any limit, and it
			// would overflow.
			if extra <= 20 {
				delay = min(t.first<<(extra-1), t.longest)
			}
			entry.until = now.Add(delay)
		}
	}
}

// succeed forgets the failures of each key.
func (t *throttle) succeed(keys ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, key := range keys {
		delete(t.entries, key)
	}
}

// makeRoom keeps the memory bounded when somebody tries many different
// keys: it forgets the quiet ones, and then the oldest one.
func (t *throttle) makeRoom(now time.Time) {
	if len(t.entries) < t.capacity {
		return
	}
	var oldest string
	var oldestAt time.Time
	for key, entry := range t.entries {
		if now.Sub(entry.last) > t.window && !entry.until.After(now) {
			delete(t.entries, key)
			continue
		}
		if oldest == "" || entry.last.Before(oldestAt) {
			oldest, oldestAt = key, entry.last
		}
	}
	if len(t.entries) >= t.capacity && oldest != "" {
		delete(t.entries, oldest)
	}
}
