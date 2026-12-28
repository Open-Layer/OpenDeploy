package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	// usageInterval is the time between two measurements of the containers.
	usageInterval = 3 * time.Second
	// usageFirst is the time between the first two. The use of the processor
	// needs both, so somebody is waiting for the second one.
	usageFirst = time.Second
	// usageAtOnce is how many containers Docker measures at the same time.
	usageAtOnce = 8
	// usageTimeout is how long one container can take. The others do not
	// wait more for it.
	usageTimeout = 5 * time.Second
)

// ContainersUsage measures the containers that run, again and again.
//
// It asks for one sample of each one, and not for a stream: a stream keeps a
// connection open for each container, and Docker measures it every second.
func (c *Client) ContainersUsage(ctx context.Context, send func(ContainersUsage) error) error {
	return c.followUsage(ctx, usageFirst, usageInterval, send)
}

func (c *Client) followUsage(ctx context.Context, first, interval time.Duration, send func(ContainersUsage) error) error {
	info, err := c.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return translate(err)
	}
	previous, err := c.sampleAll(ctx)
	if err != nil {
		return err
	}
	for wait := first; ; wait = interval {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		samples, err := c.sampleAll(ctx)
		if err != nil {
			return err
		}
		usage := ContainersUsage{MemoryTotal: info.Info.MemTotal, Containers: []ContainerLoad{}}
		for id, sample := range samples {
			// A container that just started has nothing to compare with yet.
			if before, found := previous[id]; found {
				usage.Containers = append(usage.Containers, ContainerLoad{
					ID: id, CPUPercent: cpuPercent(before.CPUStats, sample.CPUStats), MemoryBytes: memoryOf(sample.MemoryStats),
				})
			}
		}
		slices.SortFunc(usage.Containers, func(a, b ContainerLoad) int { return cmp.Compare(a.ID, b.ID) })
		if err := send(usage); err != nil {
			return err
		}
		previous = samples
	}
}

// MeasureContainers says how much each container that runs used since a measure
// of before.
func (c *Client) MeasureContainers(ctx context.Context, since *Measure) (*Measure, error) {
	samples, err := c.sampleAll(ctx)
	if err != nil {
		return nil, err
	}
	out := &Measure{Containers: make([]ContainerMeasure, 0, len(samples)), samples: samples}
	for id, sample := range samples {
		one := ContainerMeasure{ID: id, Name: sample.name, MemoryBytes: memoryOf(sample.MemoryStats)}
		if since != nil {
			// The counters begin again when the container does.
			if before, found := since.samples[id]; found && before.CPUStats.CPUUsage.TotalUsage <= sample.CPUStats.CPUUsage.TotalUsage {
				percent := cpuPercent(before.CPUStats, sample.CPUStats)
				one.CPUPercent = &percent
			}
		}
		out.Containers = append(out.Containers, one)
	}
	slices.SortFunc(out.Containers, func(a, b ContainerMeasure) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// sampled is one sample of a container.
type sampled struct {
	container.StatsResponse
	name string
}

// sampleAll takes one sample of each container that runs, by its identifier. A
// container that stops meanwhile, or that does not answer, is not there.
func (c *Client) sampleAll(ctx context.Context) (map[string]sampled, error) {
	// Without All, Docker only lists the ones that run.
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{})
	if err != nil {
		return nil, translate(err)
	}
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		samples = make(map[string]sampled, len(list.Items))
		turns   = make(chan struct{}, usageAtOnce)
	)
	for _, item := range list.Items {
		turns <- struct{}{}
		wg.Go(func() {
			defer func() { <-turns }()
			sample, ok := c.sample(ctx, item.ID)
			if !ok {
				return
			}
			mu.Lock()
			samples[item.ID] = sampled{StatsResponse: sample, name: ownName(item.Names)}
			mu.Unlock()
		})
	}
	wg.Wait()
	return samples, ctx.Err()
}

func (c *Client) sample(ctx context.Context, id string) (sample container.StatsResponse, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	result, err := c.api.ContainerStats(ctx, id, client.ContainerStatsOptions{})
	if err != nil {
		return sample, false
	}
	defer func() { _ = result.Body.Close() }()
	if err := json.NewDecoder(result.Body).Decode(&sample); err != nil {
		return sample, false
	}
	if c.api.podman(ctx) {
		sampleLikeDocker(&sample)
	}
	// The sample of a container that stopped is empty.
	return sample, !sample.Read.IsZero()
}
