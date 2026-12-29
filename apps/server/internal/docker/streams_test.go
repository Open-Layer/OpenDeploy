package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func at(second int) time.Time { return time.Date(2026, 12, 27, 10, 0, second, 0, time.UTC) }

func TestLogsOfAContainer(t *testing.T) {
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	d.logs = bytes.Join([][]byte{
		frame(1, "2026-12-27T10:00:01.000000000Z first\n"),
		frame(2, "2026-12-27T10:00:02.000000000Z \x1b[31mbad\x1b[0m\r\n"),
		frame(1, "2026-12-27T10:00:03.000000000Z \n"),
		frame(1, "2026-12-27T10:00:04.000000000Z 10%\r50%\r100%\n"),
		// Docker divides a very long line, and each part has its time.
		frame(1, "2026-12-27T10:00:05.000000000Z a long "),
		frame(1, "2026-12-27T10:00:06.000000000Z line\n"),
		frame(1, "2026-12-27T10:00:07.000000000Z without an end"),
	}, nil)
	c := d.client("")

	var got []LogLine
	if err := c.ContainerLogs(context.Background(), "web", LogOptions{Tail: 100}, func(lines []LogLine) error {
		got = append(got, lines...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.SortStableFunc(got, func(a, b LogLine) int { return a.Time.Compare(b.Time) })
	want := []LogLine{
		{at(1), "stdout", "first"}, {at(2), "stderr", "\x1b[31mbad\x1b[0m"}, {at(3), "stdout", ""},
		{at(4), "stdout", "100%"}, {at(5), "stdout", "a long line"}, {at(7), "stdout", "without an end"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLogsOfAContainerWithATerminal(t *testing.T) {
	d := newDaemon(t)
	d.add("shell", "nginx:1", func(c *container.InspectResponse) { c.Config.Tty = true })
	// Without marks, and in pieces that are not lines.
	d.logs = []byte("2026-12-27T10:00:01Z one\r\n2026-12-27T10:00:02Z two\r\n2026-12-27T10:00:03Z \r\n")
	c := d.client("")
	var got []LogLine
	if err := c.ContainerLogs(context.Background(), "shell", LogOptions{Tail: 100}, func(lines []LogLine) error {
		got = append(got, lines...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := []LogLine{{at(1), "stdout", "one"}, {at(2), "stdout", "two"}, {at(3), "stdout", ""}}; !slices.Equal(got, want) {
		t.Errorf("lines = %+v, want %+v", got, want)
	}
}

func TestAVeryLongLineIsDivided(t *testing.T) {
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	part := strings.Repeat("x", 16<<10)
	for range 9 {
		d.logs = append(d.logs, frame(1, "2026-12-27T10:00:01Z "+part)...)
	}
	d.logs = append(d.logs, frame(1, "2026-12-27T10:00:01Z end\n")...)
	c := d.client("")
	total, longest := 0, 0
	if err := c.ContainerLogs(context.Background(), "web", LogOptions{Tail: 1}, func(lines []LogLine) error {
		for _, line := range lines {
			total += len(line.Text)
			longest = max(longest, len(line.Text))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if total != 9*len(part)+3 || longest > maxLogLine+len(part) {
		t.Errorf("%d characters, and the longest line has %d", total, longest)
	}
}

func TestLogsStopWhenTheirReaderDoes(t *testing.T) {
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	for range 5000 {
		d.logs = append(d.logs, frame(1, "2026-12-27T10:00:01Z again\n")...)
	}
	c := d.client("")
	gone := errors.New("the page is closed")
	batches := 0
	err := c.ContainerLogs(context.Background(), "web", LogOptions{Tail: 5000}, func(lines []LogLine) error {
		if len(lines) > maxLogBatch {
			t.Errorf("%d lines at once", len(lines))
		}
		batches++
		return gone
	})
	if !errors.Is(err, gone) || batches != 1 {
		t.Errorf("error %v after %d batches", err, batches)
	}
	if err := c.ContainerLogs(context.Background(), "missing", LogOptions{}, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("the logs of a container that does not exist: %v", err)
	}
}

func TestStatsOfAContainer(t *testing.T) {
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	d.add("off", "nginx:1", func(c *container.InspectResponse) { c.State = &container.State{Status: container.StateExited} })
	sample := func(second, used, system string) string {
		return `{"read":"2026-12-27T10:00:0` + second + `Z","cpu_stats":{"cpu_usage":{"total_usage":` + used + `},"system_cpu_usage":` + system + `,"online_cpus":4},` +
			`"memory_stats":{"usage":3000,"limit":8000,"stats":{"inactive_file":1000}},"pids_stats":{"current":7},` +
			`"networks":{"eth0":{"rx_bytes":10,"tx_bytes":1},"eth1":{"rx_bytes":20,"tx_bytes":2}},` +
			`"blkio_stats":{"io_service_bytes_recursive":[{"op":"read","value":5},{"op":"write","value":6},{"op":"Read","value":7}]}}` + "\n"
	}
	d.stats = sample("1", "1000", "100000") + sample("2", "2000", "104000") + `{"read":"0001-01-01T00:00:00Z"}` + "\n" + sample("9", "1", "1")
	c := d.client("")

	var got []ContainerStats
	if err := c.ContainerStats(context.Background(), "web", func(s ContainerStats) error {
		got = append(got, s)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A quarter of the time of four processors is one processor.
	want := ContainerStats{
		Time: at(2), CPUPercent: 100, CPUs: 4, MemoryBytes: 2000, MemoryLimit: 8000,
		NetworkReceived: 30, NetworkSent: 3, BlockRead: 12, BlockWritten: 6, Processes: 7,
	}
	if len(got) != 1 || got[0] != want {
		t.Errorf("stats = %+v, want only %+v", got, want)
	}
	if err := c.ContainerStats(context.Background(), "off", nil); !errors.Is(err, ErrNotRunning) {
		t.Errorf("the statistics of a stopped container: %v", err)
	}
}

func TestUsageOfAllTheContainers(t *testing.T) {
	d := newDaemon(t)
	web := d.add("web", "nginx:1", nil)
	idle := d.add("idle", "nginx:1", nil)
	gone := d.add("gone", "nginx:1", nil)
	late := d.add("late", "nginx:1", nil)
	d.add("off", "nginx:1", func(c *container.InspectResponse) { c.State = &container.State{Status: container.StateExited} })
	sample := func(used, system, memory int) string {
		return fmt.Sprintf(`{"read":"2026-12-27T10:00:01Z","cpu_stats":{"cpu_usage":{"total_usage":%d},"system_cpu_usage":%d,"online_cpus":4},`+
			`"memory_stats":{"usage":%d,"limit":8000,"stats":{"inactive_file":1000}}}`, used, system, memory)
	}
	const stopped = `{"read":"0001-01-01T00:00:00Z"}`
	d.stats = stopped
	d.samples = map[string][]string{
		"web":  {sample(1000, 100_000, 3000), sample(2000, 104_000, 3000), sample(4000, 108_000, 5000)},
		"idle": {sample(50, 100_000, 2000), sample(50, 104_000, 2000), sample(50, 108_000, 2000)},
		// One stops while Docker measures the others, and another one starts.
		"gone": {sample(10, 100_000, 2000), stopped, stopped},
		"late": {stopped, sample(0, 104_000, 2000), sample(500, 108_000, 2000)},
	}
	c := d.client("")

	enough := errors.New("enough")
	var got []ContainersUsage
	if err := c.followUsage(context.Background(), time.Millisecond, time.Millisecond, func(usage ContainersUsage) error {
		if got = append(got, usage); len(got) == 2 {
			return enough
		}
		return nil
	}); !errors.Is(err, enough) {
		t.Fatal(err)
	}
	use := func(usage ContainersUsage) map[string]ContainerLoad {
		out := map[string]ContainerLoad{}
		for _, load := range usage.Containers {
			out[load.ID] = load
		}
		return out
	}
	want := []map[string]ContainerLoad{
		{web: {web, 100, 2000}, idle: {idle, 0, 1000}},
		{web: {web, 200, 4000}, idle: {idle, 0, 1000}, late: {late, 50, 1000}},
	}
	for i, usage := range got {
		if usage.MemoryTotal != 8000 || !maps.Equal(use(usage), want[i]) {
			t.Errorf("measurement %d = %+v, want %+v (gone is %s)", i, usage, want[i], gone)
		}
	}
}

func TestMeasureOfTheContainers(t *testing.T) {
	d := newDaemon(t)
	d.add("web", "nginx:1", nil)
	d.add("again", "nginx:1", nil)
	d.add("late", "nginx:1", nil)
	sample := func(used, system int) string {
		return fmt.Sprintf(`{"read":"2026-12-27T10:00:01Z","cpu_stats":{"cpu_usage":{"total_usage":%d},"system_cpu_usage":%d,"online_cpus":4},"memory_stats":{"usage":3000}}`, used, system)
	}
	d.samples = map[string][]string{
		"web": {sample(1000, 100_000), sample(2000, 104_000)},
		// This one started again, so its counters are the ones of another one.
		"again": {sample(5000, 100_000), sample(100, 104_000)},
		"late":  {`{"read":"0001-01-01T00:00:00Z"}`, sample(9, 104_000)},
	}
	c := d.client("")
	first, err := c.MeasureContainers(t.Context(), nil)
	if err != nil || len(first.Containers) != 2 || first.Containers[1].Name != "web" || first.Containers[1].CPUPercent != nil {
		t.Fatalf("the first measure is %+v, %v", first, err)
	}
	second, err := c.MeasureContainers(t.Context(), first)
	if err != nil || len(second.Containers) != 3 {
		t.Fatalf("the second measure is %+v, %v", second, err)
	}
	for _, one := range second.Containers {
		if (one.CPUPercent != nil) != (one.Name == "web") || one.MemoryBytes != 3000 {
			t.Errorf("%s = %+v", one.Name, one)
		}
	}
	if used := *second.Containers[2].CPUPercent; used != 100 {
		t.Errorf("the processor of the minute is %v", used)
	}
}

func TestCPUPercent(t *testing.T) {
	stats := func(used, system uint64, cpus uint32) container.CPUStats {
		return container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: used}, SystemUsage: system, OnlineCPUs: cpus}
	}
	cases := []struct {
		name          string
		before, after container.CPUStats
		want          float64
	}{
		{"half of one processor", stats(0, 0, 2), stats(250, 1000, 2), 50},
		{"nothing", stats(100, 1000, 2), stats(100, 2000, 2), 0},
		{"the container started again", stats(500, 1000, 2), stats(10, 2000, 2), 0},
		{"no time passed", stats(0, 1000, 2), stats(10, 1000, 2), 0},
		{"an engine that does not count the processors", stats(0, 0, 0), stats(500, 1000, 0), 50},
	}
	for _, tc := range cases {
		if got := cpuPercent(tc.before, tc.after); math.Abs(got-tc.want) > 0.001 {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPullAnImage(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	d.pulls = `{"status":"Pulling from library/nginx","id":"alpine"}
{"status":"Pulling fs layer","id":"aaa"}
{"status":"Already exists","id":"bbb"}
{"status":"Downloading","id":"aaa","progressDetail":{"current":10,"total":100}}
{"status":"Downloading","id":"aaa","progressDetail":{"current":20,"total":100}}
{"status":"Verifying Checksum","id":"aaa"}
{"status":"Extracting","id":"aaa","progressDetail":{"current":100,"total":100}}
{"status":"Pull complete","id":"aaa"}
{"status":"Digest: sha256:abc"}
{"status":"Status: Downloaded newer image for nginx:alpine"}
`
	c := d.client("")
	var got []PullProgress
	if err := c.PullImage(ctx, "nginx:alpine", nil, everything, func(p PullProgress) error {
		got = append(got, p)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The second report of the same step came too soon after the first one.
	want := []PullProgress{
		{Layer: "aaa", Step: PullWaiting}, {Layer: "bbb", Step: PullDone}, {Layer: "aaa", Step: PullDownloading, Current: 10, Total: 100},
		{Layer: "aaa", Step: PullVerifying}, {Layer: "aaa", Step: PullExtracting, Current: 100, Total: 100}, {Layer: "aaa", Step: PullDone},
	}
	if !slices.Equal(got, want) {
		t.Errorf("progress =\n%+v\nwant\n%+v", got, want)
	}
	if want := []string{"pull docker.io/library/nginx:alpine"}; !slices.Equal(d.steps, want) {
		t.Errorf("steps = %q, want %q", d.steps, want)
	}
}

func TestAPullThatFails(t *testing.T) {
	ctx := context.Background()
	ignore := func(PullProgress) error { return nil }
	d := newDaemon(t)
	c := d.client("")
	credentials := &Credentials{Address: DockerHub, Username: "ana", Password: "hunter2"}
	for message, want := range map[string]error{
		"manifest unknown: manifest unknown":                                       ErrNotFound,
		"unauthorized: authentication required":                                    ErrDenied,
		"denied: requested access to the resource is denied":                       ErrDenied,
		"dial tcp: lookup registry.example.com on 127.0.0.53:53: no such host":     ErrFailed,
		"failed to register layer: write /usr/lib/x: no space left on device: now": ErrFailed,
	} {
		d.pulls = `{"status":"Pulling fs layer","id":"aaa"}` + "\n" + `{"errorDetail":{"message":"` + message + `"},"error":"` + message + `"}` + "\n"
		if err := c.PullImage(ctx, "nginx", credentials, everything, ignore); !errors.Is(err, want) || Message(err) != message {
			t.Errorf("%s: %v, want %v", message, err, want)
		}
	}
	for status, want := range map[int]error{
		http.StatusNotFound: ErrNotFound, http.StatusUnauthorized: ErrDenied, http.StatusForbidden: ErrDenied, http.StatusInternalServerError: ErrFailed,
	} {
		d.fail["pull"] = failure{status, "what the registry said"}
		if err := c.PullImage(ctx, "nginx", credentials, everything, ignore); !errors.Is(err, want) || Message(err) != "what the registry said" {
			t.Errorf("status %d: %v, want %v", status, err, want)
		}
	}
	if err := c.PullImage(ctx, "Not A Reference", nil, everything, ignore); err == nil {
		t.Error("a name that is not one was accepted")
	}
}
