package hostinfo

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

const said = `cpu  1000 0 500 8000 500 0 0 0 0 0
cpu0 500 0 250 4000 250 0 0 0 0 0
cpu1 500 0 250 4000 250 0 0 0 0 0
` + meminfo + `load 0.52 1.25 2.00 3/456 7890
uptime 93784.25 180000.00
disk
Filesystem     1024-blocks     Used Available Capacity Mounted on
/dev/my disk     100000000 40000000  55000000      43% /var/lib/docker
`

func TestWhatAnotherServerSays(t *testing.T) {
	var r remoteReader
	first := r.read(said, time.Now())
	if first.CPU != nil || first.Memory == nil || first.Memory.Total != 8000000*1024 || first.Memory.SwapUsed != 500000*1024 {
		t.Errorf("the first sample is %+v", first)
	}
	if first.Load == nil || first.Load.Five != 1.25 || first.Uptime != 93784*time.Second+250*time.Millisecond {
		t.Errorf("load %+v, uptime %v", first.Load, first.Uptime)
	}
	if first.Storage == nil || *first.Storage != (Storage{Total: 100000000 * 1024, Used: 40000000 * 1024, Available: 55000000 * 1024}) {
		t.Errorf("storage %+v", first.Storage)
	}
	next := strings.Replace(said, "cpu  1000 0 500 8000 500", "cpu  1400 0 700 8300 600", 1)
	if second := r.read(next, time.Now()); second.CPU == nil || math.Abs(second.CPU.Percent-60) > 0.001 || second.CPU.Cores != 2 {
		t.Errorf("processor %+v", second.CPU)
	}
	// The server started again, and its counters too.
	if third := r.read(strings.Replace(said, "cpu  1000 0 500 8000 500", "cpu  10 0 5 80 5", 1), time.Now()); third.CPU != nil {
		t.Errorf("processor %+v", third.CPU)
	}
}

func TestAnotherServerCanSayAnything(t *testing.T) {
	for _, text := range []string{
		"", "\n", "disk\n", "nothing\ndisk\nnothing\n", "cpu  a b c d e\nload x y z\nuptime NaN\ndisk\n/ 1 2 3\n",
		"load NaN Inf -1\nuptime 1e300\ndisk\n/dev/a 0 0 0 0% /\n", "MemTotal: 0 kB\nMemAvailable: 0 kB\n",
		"cpu  99999999999999999999999 1 1 1 1\ncpu0 1\ndisk\n/dev/a 9999999999999999999999 1 1 1% /\n",
	} {
		var r remoteReader
		for range 2 {
			if s := r.read(text, time.Now()); s.CPU != nil || s.Memory != nil || s.Load != nil || s.Uptime != 0 || s.Storage != nil {
				t.Errorf("%q gave %+v", text, s)
			}
		}
	}
	// A disk that only root can fill, and one that says that it is fuller than
	// it can be.
	if s := diskOf("/dev/a 100 98 -3 100% /\n"); s == nil || s.Available != 0 {
		t.Errorf("storage %+v", s)
	}
	if s := diskOf("/dev/a 100 200 300 100% /\n"); s == nil || s.Used != s.Total || s.Available != s.Total {
		t.Errorf("storage %+v", s)
	}
}

func TestSamplerOfAServerThatGoesAndComes(t *testing.T) {
	var mu sync.Mutex
	var failure error
	set := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		failure = err
	}
	s := NewRemoteSampler(func(context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return said, failure
	}, 2*time.Millisecond, 5)
	if latest := s.Latest(); latest.Time.IsZero() || latest.Memory != nil || len(s.History()) != 0 {
		t.Errorf("before it runs: %+v", latest)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go s.Run(ctx)
	wait := func(what string, reached func() bool) {
		t.Helper()
		for limit := time.Now().Add(5 * time.Second); !reached(); time.Sleep(time.Millisecond) {
			if time.Now().After(limit) {
				t.Fatalf("%s never happened", what)
			}
		}
	}
	wait("the first sample", func() bool { return s.Latest().Memory != nil })
	set(errors.New("it is not connected"))
	wait("the loss", func() bool { return s.Latest().Memory == nil })
	if len(s.History()) == 0 {
		t.Error("the samples of before are gone")
	}
	set(nil)
	wait("the return", func() bool { return s.Latest().Memory != nil })
}
