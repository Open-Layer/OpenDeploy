package docker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// ContainerStats sends the use of resources of a container while it runs.
func (c *Client) ContainerStats(ctx context.Context, id string, send func(ContainerStats) error) error {
	inspected, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return translate(err)
	}
	if state := inspected.Container.State; state == nil || !state.Running {
		return ErrNotRunning
	}

	ctx, again := perMessage(ctx)
	result, err := c.api.ContainerStats(ctx, inspected.Container.ID, client.ContainerStatsOptions{Stream: true})
	if err != nil {
		return translate(err)
	}
	defer func() { _ = result.Body.Close() }()

	var previous container.StatsResponse
	decoder := json.NewDecoder(result.Body)
	for {
		var sample container.StatsResponse
		if err := decoder.Decode(&sample); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return translate(err)
		}
		again()
		if sample.Read.IsZero() {
			// Docker goes on with empty samples after the container stops.
			return nil
		}
		// The use of the processor is what changed between two samples, so
		// the first one is only for comparing.
		if !previous.Read.IsZero() {
			if err := send(statsOf(previous, sample)); err != nil {
				return err
			}
		}
		previous = sample
	}
}

func statsOf(previous, sample container.StatsResponse) ContainerStats {
	stats := ContainerStats{
		Time:        sample.Read.UTC(),
		CPUs:        int(sample.CPUStats.OnlineCPUs),
		CPUPercent:  cpuPercent(previous.CPUStats, sample.CPUStats),
		MemoryBytes: memoryOf(sample.MemoryStats),
		MemoryLimit: sample.MemoryStats.Limit,
		Processes:   sample.PidsStats.Current,
	}
	for _, card := range sample.Networks {
		stats.NetworkReceived += card.RxBytes
		stats.NetworkSent += card.TxBytes
	}
	for _, entry := range sample.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(entry.Op) {
		case "read":
			stats.BlockRead += entry.Value
		case "write":
			stats.BlockWritten += entry.Value
		}
	}
	return stats
}

// cpuPercent compares the time that the container used with the time that
// all the processors had. 100 is one processor.
func cpuPercent(previous, current container.CPUStats) float64 {
	if current.CPUUsage.TotalUsage < previous.CPUUsage.TotalUsage || current.SystemUsage <= previous.SystemUsage {
		return 0
	}
	used := float64(current.CPUUsage.TotalUsage - previous.CPUUsage.TotalUsage)
	all := float64(current.SystemUsage - previous.SystemUsage)
	cpus := float64(current.OnlineCPUs)
	if cpus == 0 {
		cpus = float64(max(len(current.CPUUsage.PercpuUsage), 1))
	}
	return used / all * cpus * 100
}

// memoryOf leaves out the copies of files that the system can drop, as the
// tools of Docker do.
func memoryOf(memory container.MemoryStats) uint64 {
	// The first name is the one of the first version of cgroups.
	for _, name := range []string{"total_inactive_file", "inactive_file"} {
		if cache, found := memory.Stats[name]; found && cache < memory.Usage {
			return memory.Usage - cache
		}
	}
	return memory.Usage
}
