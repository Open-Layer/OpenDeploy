package hostinfo

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// proc writes the files of a fake /proc and returns a reader of it.
func proc(t *testing.T, files map[string]string) *Reader {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &Reader{procRoot: root, dataDir: root}
}

func write(t *testing.T, r *Reader, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.procRoot, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const meminfo = `MemTotal:        8000000 kB
MemFree:         1000000 kB
MemAvailable:    6000000 kB
Buffers:          200000 kB
SwapTotal:       2000000 kB
SwapFree:        1500000 kB
`

func TestProcessorUseIsWhatChangedBetweenTwoSamples(t *testing.T) {
	// user nice system idle iowait irq softirq steal guest guest_nice
	r := proc(t, map[string]string{
		"stat": "cpu  1000 0 500 8000 500 0 0 0 0 0\ncpu0 500 0 250 4000 250 0 0 0 0 0\ncpu1 500 0 250 4000 250 0 0 0 0 0\nintr 12345\n",
	})
	now := time.Now()

	if first := r.Read(now); first.CPU != nil {
		t.Errorf("the first sample has a processor use, with nothing to compare it with: %+v", first.CPU)
	}

	// 1000 more ticks: 600 of work, 300 idle and 100 waiting for the disk.
	// The guest time is part of the user time, and must not count twice.
	write(t, r, "stat", "cpu  1400 0 700 8300 600 0 0 0 400 0\ncpu0 700 0 350 4150 300 0 0 0 200 0\ncpu1 700 0 350 4150 300 0 0 0 200 0\n")
	second := r.Read(now.Add(2 * time.Second))
	if second.CPU == nil {
		t.Fatal("the second sample has no processor use")
	}
	if math.Abs(second.CPU.Percent-60) > 0.001 || second.CPU.Cores != 2 {
		t.Errorf("processor = %+v, want 60%% of 2 cores", second.CPU)
	}

	// Counters that did not move give no value, and not a division by zero.
	if third := r.Read(now.Add(4 * time.Second)); third.CPU != nil {
		t.Errorf("unexpected processor use: %+v", third.CPU)
	}
}

func TestMemory(t *testing.T) {
	sample := proc(t, map[string]string{"meminfo": meminfo}).Read(time.Now())
	if sample.Memory == nil {
		t.Fatal("no memory")
	}
	want := Memory{Total: 8000000 * 1024, Used: 2000000 * 1024, Available: 6000000 * 1024, SwapTotal: 2000000 * 1024, SwapUsed: 500000 * 1024}
	if *sample.Memory != want {
		t.Errorf("memory = %+v, want %+v", *sample.Memory, want)
	}
}

func TestLoadAndUptime(t *testing.T) {
	sample := proc(t, map[string]string{
		"loadavg": "0.52 1.25 2.00 3/456 7890\n",
		"uptime":  "93784.25 180000.00\n",
	}).Read(time.Now())
	if sample.Load == nil || *sample.Load != (Load{One: 0.52, Five: 1.25, Fifteen: 2}) {
		t.Errorf("load = %+v", sample.Load)
	}
	if want := 93784*time.Second + 250*time.Millisecond; sample.Uptime != want {
		t.Errorf("uptime = %v, want %v", sample.Uptime, want)
	}
}

func TestStorageIsTheDiskOfTheDataDirectory(t *testing.T) {
	sample := proc(t, nil).Read(time.Now())
	if sample.Storage == nil {
		t.Fatal("no storage")
	}
	storage := *sample.Storage
	if storage.Total == 0 || storage.Used > storage.Total || storage.Available > storage.Total {
		t.Errorf("unexpected storage: %+v", storage)
	}
	if got := storageOf(filepath.Join(t.TempDir(), "missing")); got != nil {
		t.Errorf("a directory that does not exist has storage: %+v", got)
	}
}

func TestASystemWithoutProcReportsWhatItCan(t *testing.T) {
	// Outside of Linux there is no /proc. The panel still starts, and it
	// shows what it has.
	sample := proc(t, nil).Read(time.Now())
	if sample.CPU != nil || sample.Memory != nil || sample.Load != nil || sample.Uptime != 0 {
		t.Errorf("unexpected values without /proc: %+v", sample)
	}
	if sample.Time.IsZero() {
		t.Error("the sample has no time")
	}
}

func TestDamagedFilesAreIgnored(t *testing.T) {
	sample := proc(t, map[string]string{
		"stat":    "cpu  one two three four five\ncpu0 1 2 3 4 5\n",
		"meminfo": "MemTotal: lots kB\nMemAvailable: 10 kB\n",
		"loadavg": "high\n",
		"uptime":  "forever\n",
	}).Read(time.Now())
	if sample.CPU != nil || sample.Memory != nil || sample.Load != nil || sample.Uptime != 0 {
		t.Errorf("damaged files gave values: %+v", sample)
	}
}

func TestSamplerKeepsTheLastSamplesAndFeedsItsFollowers(t *testing.T) {
	r := proc(t, map[string]string{"meminfo": meminfo})
	s := NewSampler(r, time.Hour, 3)

	// A sampler has a sample from the start, before it runs.
	if first := s.Latest(); first.Time.IsZero() || first.Memory == nil || len(s.History()) != 1 {
		t.Errorf("a new sampler has no first sample: %+v", first)
	}
	samples, stop := s.Follow()
	start := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	for i := range 5 {
		s.add(r.Read(start.Add(time.Duration(i) * time.Second)))
	}

	history := s.History()
	if len(history) != 3 || !history[0].Time.Equal(start.Add(2*time.Second)) || !history[2].Time.Equal(start.Add(4*time.Second)) {
		t.Errorf("the sampler does not keep the last three samples: %v", history)
	}
	if latest := s.Latest(); !latest.Time.Equal(start.Add(4 * time.Second)) {
		t.Errorf("latest = %v", latest.Time)
	}

	// A follower that did not read gets the first one that it missed, and
	// the sampler did not wait for it.
	select {
	case got := <-samples:
		if !got.Time.Equal(start) {
			t.Errorf("the follower got the sample of %v", got.Time)
		}
	default:
		t.Error("the follower got nothing")
	}
	stop()
	s.add(r.Read(start.Add(time.Minute)))
	select {
	case got := <-samples:
		t.Errorf("a follower that stopped got the sample of %v", got.Time)
	default:
	}
}

func TestSamplerRunsUntilItsContextEnds(t *testing.T) {
	s := NewSampler(proc(t, map[string]string{"meminfo": meminfo}), 5*time.Millisecond, 10)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()

	deadline := time.After(5 * time.Second)
	for len(s.History()) < 3 {
		select {
		case <-deadline:
			t.Fatal("the sampler did not take samples")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the sampler did not stop")
	}
}
