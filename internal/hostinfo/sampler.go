package hostinfo

import (
	"context"
	"sync"
	"time"
)

// Sampler measures the server every few seconds. It keeps the last samples,
// for a chart of the last minutes, and it gives each new one to whoever
// follows it.
//
// The panel has one sampler, whoever looks at it: the use of the processors
// needs two readings, and ten browsers must not mean ten times the work.
type Sampler struct {
	reader   *Reader
	interval time.Duration
	keep     int

	mu        sync.Mutex
	history   []Sample
	followers map[chan Sample]struct{}
}

// NewSampler returns a sampler that measures at an interval and keeps a
// number of samples. It takes the first sample at once, so it always has
// one.
func NewSampler(reader *Reader, interval time.Duration, keep int) *Sampler {
	s := &Sampler{reader: reader, interval: interval, keep: keep, followers: map[chan Sample]struct{}{}}
	s.add(reader.Read(time.Now()))
	return s
}

// Run measures until the context ends.
func (s *Sampler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.add(s.reader.Read(time.Now()))
		}
	}
}

func (s *Sampler) add(sample Sample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append(s.history, sample)
	if extra := len(s.history) - s.keep; extra > 0 {
		s.history = append(s.history[:0], s.history[extra:]...)
	}
	for follower := range s.followers {
		// A follower that does not keep up misses a sample. The next one
		// has everything that it needs.
		select {
		case follower <- sample:
		default:
		}
	}
}

// Latest returns the last sample.
func (s *Sampler) Latest() Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.history[len(s.history)-1]
}

// History returns the samples that the sampler keeps, from the oldest.
func (s *Sampler) History() []Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Sample(nil), s.history...)
}

// Follow returns a channel with each new sample, and a function to stop
// following. A caller that wants the history too follows first and asks for
// the history after, so it misses no sample, and skips the ones that it
// gets twice.
func (s *Sampler) Follow() (samples <-chan Sample, stop func()) {
	follower := make(chan Sample, 1)
	s.mu.Lock()
	s.followers[follower] = struct{}{}
	s.mu.Unlock()
	return follower, func() {
		s.mu.Lock()
		delete(s.followers, follower)
		s.mu.Unlock()
	}
}
