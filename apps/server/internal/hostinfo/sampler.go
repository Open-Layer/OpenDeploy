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
// The panel has one sampler for each server, whoever looks at it: the use of the
// processors needs two readings, and ten browsers must not mean ten times the
// work.
type Sampler struct {
	take     func(ctx context.Context) (Sample, error)
	interval time.Duration
	keep     int

	mu      sync.Mutex
	history []Sample
	// blind says that the last measurement failed, as when another server is
	// not connected.
	blind     bool
	followers map[chan Sample]struct{}
}

// NewSampler returns a sampler that measures at an interval and keeps a
// number of samples. It takes the first sample at once, so it always has
// one.
func NewSampler(reader *Reader, interval time.Duration, keep int) *Sampler {
	take := func(context.Context) (Sample, error) { return reader.Read(time.Now()), nil }
	s := &Sampler{take: take, interval: interval, keep: keep, followers: map[chan Sample]struct{}{}}
	s.add(reader.Read(time.Now()))
	return s
}

// NewRemoteSampler returns a sampler of another server. ask returns what the
// server says about itself. It has no sample until it runs.
func NewRemoteSampler(ask func(ctx context.Context) (string, error), interval time.Duration, keep int) *Sampler {
	var reader remoteReader
	take := func(ctx context.Context) (Sample, error) {
		text, err := ask(ctx)
		if err != nil {
			return Sample{}, err
		}
		return reader.read(text, time.Now()), nil
	}
	return &Sampler{take: take, interval: interval, keep: keep, blind: true, followers: map[chan Sample]struct{}{}}
}

// Run measures until the context ends.
func (s *Sampler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		// Who has nothing yet does not wait for the first time.
		if len(s.History()) > 0 {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
		sample, err := s.take(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			s.add(sample)
			continue
		}
		s.mu.Lock()
		s.blind = true
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Sampler) add(sample Sample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blind = false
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

// Latest returns the last sample. It is an empty one while the server cannot be
// measured: an old value would look as one of now.
func (s *Sampler) Latest() Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blind {
		return Sample{Time: time.Now().UTC()}
	}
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
