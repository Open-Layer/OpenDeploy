package compose

import (
	"crypto/sha256"
	"sync"
)

// Memo remembers what was read from the last text of each thing that has one,
// as a stack. Many people ask for the same stack at once, and again every few
// seconds, and reading its text is much more work than answering.
//
// It keeps a hash and not the text, which can have passwords.
type Memo[V any] struct {
	mu    sync.Mutex
	known map[string]remembered[V]
}

type remembered[V any] struct {
	hash  [sha256.Size]byte
	value V
}

// Get returns what read gives for the text of a thing. It calls read only when
// the text is not the last one, and one time for everybody who waits.
func (m *Memo[V]) Get(name, text string, read func() V) V {
	hash := sha256.Sum256([]byte(text))
	m.mu.Lock()
	defer m.mu.Unlock()
	if last, found := m.known[name]; found && last.hash == hash {
		return last.value
	}
	if m.known == nil {
		m.known = map[string]remembered[V]{}
	}
	value := read()
	m.known[name] = remembered[V]{hash: hash, value: value}
	return value
}

// Forget is for a thing that does not exist anymore.
func (m *Memo[V]) Forget(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.known, name)
}
