package hostinfo

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// remoteReader reads what another server says about itself: the lines of
// /proc/stat and /proc/meminfo, "load" and "uptime" with what those files have,
// and "disk" before what df says.
type remoteReader struct{ counters }

func (r *remoteReader) read(text string, now time.Time) Sample {
	sample := Sample{Time: now.UTC()}
	measures, disk, _ := strings.Cut(text, "\ndisk\n")
	if times, ok := cpuTimesOf(measures); ok {
		sample.CPU = r.use(times)
	}
	sample.Memory = memoryOf(measures)
	for line := range strings.Lines(measures) {
		if rest, found := strings.CutPrefix(line, "load "); found {
			sample.Load = loadOf(rest)
		}
		if rest, found := strings.CutPrefix(line, "uptime "); found {
			sample.Uptime = uptimeOf(rest)
		}
	}
	sample.Storage = diskOf(disk)
	return sample
}

// diskLine finds the numbers in a line of df, whose other columns can have
// spaces: the blocks of 1024 bytes, the used ones and the free ones.
var diskLine = regexp.MustCompile(`\s([0-9]{1,15})\s+([0-9]{1,15})\s+(-?[0-9]{1,15})\s+[0-9]+%\s`)

func diskOf(text string) *Storage {
	found := diskLine.FindStringSubmatch(text)
	if found == nil {
		return nil
	}
	total, _ := strconv.ParseUint(found[1], 10, 64)
	used, _ := strconv.ParseUint(found[2], 10, 64)
	// It is negative when only root can still write.
	available, _ := strconv.ParseUint(found[3], 10, 64)
	if total == 0 {
		return nil
	}
	return &Storage{Total: total * 1024, Used: min(used, total) * 1024, Available: min(available, total) * 1024}
}
