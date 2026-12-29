// Package hostinfo measures the server: its processor, its memory and the
// disk that holds the data of Docker.
//
// It reads /proc, where a container sees the values of the whole host, and
// asks the file system of the data directory for its space. It mounts
// nothing of the host. See docs/adr/0007-distribution-as-a-container.md.
//
// The other servers send the same as text, through SSH. See
// docs/adr/0011-several-servers.md.
package hostinfo

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Sample is the state of the server at one moment. A part is nil when the
// system does not report it, as outside of Linux.
type Sample struct {
	Time    time.Time
	CPU     *CPU
	Memory  *Memory
	Storage *Storage
	Load    *Load
	// Uptime is how long the server has been running. Zero means unknown.
	Uptime time.Duration
}

// CPU is the use of the processors since the previous sample.
type CPU struct {
	// Percent goes from 0 to 100, for all the processors together.
	Percent float64
	Cores   int
}

// Memory is the memory of the server, in bytes.
type Memory struct {
	Total uint64
	// Used is what programs hold and the system cannot give to others.
	Used      uint64
	Available uint64
	SwapTotal uint64
	SwapUsed  uint64
}

// Storage is the space of the disk that holds the data of the panel, which
// is the disk of the volumes of Docker. It is in bytes.
type Storage struct {
	Total     uint64
	Used      uint64
	Available uint64
}

// Load is the load average of the server over 1, 5 and 15 minutes.
type Load struct {
	One     float64
	Five    float64
	Fifteen float64
}

// Reader takes samples. It remembers the previous one, because the use of
// the processors is what changed between two readings.
type Reader struct {
	procRoot string
	dataDir  string
	counters
}

// counters remember the last reading of the processors.
type counters struct {
	previous cpuTimes
	primed   bool
}

// use returns what the processors did since the last reading.
func (c *counters) use(times cpuTimes) *CPU {
	var use *CPU
	if c.primed && times.total > c.previous.total && times.idle >= c.previous.idle {
		total := float64(times.total - c.previous.total)
		idle := float64(times.idle - c.previous.idle)
		use = &CPU{Percent: min(max(100*(1-idle/total), 0), 100), Cores: times.cores}
	}
	c.previous, c.primed = times, true
	return use
}

// NewReader returns a reader of the system. The data directory says which
// disk to measure.
func NewReader(dataDir string) *Reader {
	return &Reader{procRoot: "/proc", dataDir: dataDir}
}

type cpuTimes struct {
	total uint64
	idle  uint64
	cores int
}

// Read takes a sample. The first one has no processor use, because there is
// nothing to compare it with.
func (r *Reader) Read(now time.Time) Sample {
	sample := Sample{Time: now.UTC()}

	if times, ok := cpuTimesOf(r.read("stat")); ok {
		sample.CPU = r.use(times)
	}
	sample.Memory = memoryOf(r.read("meminfo"))
	sample.Storage = storageOf(r.dataDir)
	sample.Load = loadOf(r.read("loadavg"))
	sample.Uptime = uptimeOf(r.read("uptime"))
	return sample
}

// read returns a file of /proc, or nothing when it is not there.
func (r *Reader) read(name string) string {
	content, err := os.ReadFile(filepath.Join(r.procRoot, name))
	if err != nil {
		return ""
	}
	return string(content)
}

// cpuTimesOf reads the counters of the processors. The first line of
// /proc/stat adds all of them:
//
//	cpu  user nice system idle iowait irq softirq steal guest guest_nice
//
// The guest times are already part of user and nice.
func cpuTimesOf(text string) (cpuTimes, bool) {
	var times cpuTimes
	found := false
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		if fields[0] != "cpu" {
			times.cores++
			continue
		}
		for i, field := range fields[1:min(len(fields), 9)] {
			value, err := strconv.ParseUint(field, 10, 64)
			if err != nil {
				return cpuTimes{}, false
			}
			times.total += value
			// The fourth and the fifth are idle and iowait.
			if i == 3 || i == 4 {
				times.idle += value
			}
		}
		found = true
	}
	return times, found && times.cores > 0
}

func memoryOf(text string) *Memory {
	// The values are in kB, as "MemTotal:       16337052 kB".
	values := map[string]uint64{}
	for line := range strings.Lines(text) {
		name, rest, ok := strings.Cut(line, ":")
		fields := strings.Fields(rest)
		if !ok || len(fields) == 0 {
			continue
		}
		if value, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
			values[name] = value * 1024
		}
	}
	total, hasTotal := values["MemTotal"]
	available, hasAvailable := values["MemAvailable"]
	if !hasTotal || !hasAvailable || total == 0 {
		return nil
	}
	memory := &Memory{Total: total, Available: min(available, total), SwapTotal: values["SwapTotal"]}
	memory.Used = total - memory.Available
	if free := values["SwapFree"]; free <= memory.SwapTotal {
		memory.SwapUsed = memory.SwapTotal - free
	}
	return memory
}

func loadOf(text string) *Load {
	fields := strings.Fields(text)
	if len(fields) < 3 {
		return nil
	}
	var values [3]float64
	for i := range values {
		var err error
		if values[i], err = strconv.ParseFloat(fields[i], 64); err != nil || !(values[i] >= 0 && values[i] < 1e9) {
			return nil
		}
	}
	return &Load{One: values[0], Five: values[1], Fifteen: values[2]}
}

func uptimeOf(text string) time.Duration {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return 0
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || !(seconds >= 0 && seconds < maxUptime) {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}

// maxUptime is a century: what is longer is not true.
const maxUptime = 100 * 365 * 24 * 3600

// storageOf asks the file system of a directory for its space.
func storageOf(dir string) *Storage {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return nil
	}
	// The types of these fields are different on each system.
	blockSize := uint64(stat.Bsize) //nolint:gosec,unconvert // a block size is positive
	total := uint64(stat.Blocks) * blockSize
	if total == 0 {
		return nil
	}
	free := uint64(stat.Bfree) * blockSize
	return &Storage{
		Total: total,
		Used:  total - min(free, total),
		// What a program that is not root can still write.
		Available: uint64(stat.Bavail) * blockSize, //nolint:unconvert // see above
	}
}
