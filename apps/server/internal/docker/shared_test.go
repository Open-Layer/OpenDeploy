package docker_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
)

func TestSharedEngineAsksOnceForManyCallers(t *testing.T) {
	ctx := context.Background()
	fake := &dockertest.Fake{Delay: 50 * time.Millisecond}
	fake.UsageValue = docker.DiskUsage{Images: docker.Usage{Count: 3, Size: 900}}
	engine := docker.Shared(fake, nil)

	// Twenty pages ask for the disk usage at the same moment.
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			usage, err := engine.DiskUsage(ctx)
			if err != nil || usage.Images.Size != 900 {
				t.Errorf("DiskUsage = %+v, %v", usage, err)
			}
		})
	}
	wg.Wait()
	if calls := fake.Calls("DiskUsage"); calls != 1 {
		t.Errorf("Docker measured its disk %d times for twenty callers at once, want 1", calls)
	}

	// The summary and the information have their own answers.
	if _, err := engine.Summary(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Summary(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Info(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.Calls("Summary") != 1 || fake.Calls("Info") != 1 || fake.Calls("DiskUsage") != 1 {
		t.Errorf("calls: summary %d, info %d, disk usage %d", fake.Calls("Summary"), fake.Calls("Info"), fake.Calls("DiskUsage"))
	}
}

func TestSharedEngineForgetsAfterAPrune(t *testing.T) {
	ctx := context.Background()
	fake := &dockertest.Fake{}
	fake.UsageValue = docker.DiskUsage{Images: docker.Usage{Count: 3, Size: 900, Reclaimable: 400}}
	fake.SummaryValue = docker.Summary{Images: 3}
	engine := docker.Shared(fake, nil)

	if usage, _ := engine.DiskUsage(ctx); usage.Images.Reclaimable != 400 {
		t.Fatalf("usage = %+v", usage)
	}
	if _, err := engine.Summary(ctx); err != nil {
		t.Fatal(err)
	}

	// The prune changes what Docker has. The page that asked for it must see
	// the new values at once, and not the ones of a moment ago.
	fake.Set(func(f *dockertest.Fake) {
		f.UsageValue = docker.DiskUsage{Images: docker.Usage{Count: 1, Size: 500}}
		f.SummaryValue = docker.Summary{Images: 1}
	})
	if _, err := engine.Prune(ctx, docker.PruneOptions{Images: docker.PruneImagesUnused}); err != nil {
		t.Fatal(err)
	}
	if usage, _ := engine.DiskUsage(ctx); usage.Images.Count != 1 || usage.Images.Reclaimable != 0 {
		t.Errorf("the disk usage after a prune is the one of before: %+v", usage)
	}
	if summary, _ := engine.Summary(ctx); summary.Images != 1 {
		t.Errorf("the summary after a prune is the one of before: %+v", summary)
	}
}

func TestSharedEngineAsksAgainAfterAMoment(t *testing.T) {
	ctx := context.Background()
	fake := &dockertest.Fake{}
	engine := docker.Shared(fake, nil)
	if _, err := engine.Summary(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for fake.Calls("Summary") < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the summary was never asked again")
		}
		time.Sleep(100 * time.Millisecond)
		if _, err := engine.Summary(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSharedEngineDoesNotKeepErrors(t *testing.T) {
	ctx := context.Background()
	fake := &dockertest.Fake{}
	engine := docker.Shared(fake, nil)

	fake.Fail(docker.ErrUnavailable)
	if _, err := engine.Info(ctx); !errors.Is(err, docker.ErrUnavailable) {
		t.Fatalf("Info = %v", err)
	}
	// Docker is back: the next request sees it, without waiting.
	fake.Fail(nil)
	if _, err := engine.Info(ctx); err != nil {
		t.Errorf("Info after Docker came back = %v", err)
	}
}

func TestSharedEngineLetsAWaitingCallerGo(t *testing.T) {
	fake := &dockertest.Fake{Delay: 2 * time.Second}
	engine := docker.Shared(fake, nil)

	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = engine.DiskUsage(context.Background())
	}()
	deadline := time.Now().Add(5 * time.Second)
	for fake.Calls("DiskUsage") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the first caller never asked")
		}
		time.Sleep(time.Millisecond)
	}

	// A second caller waits for the first one, and its client goes away.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := engine.DiskUsage(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("DiskUsage = %v, want the end of its context", err)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Errorf("a caller whose client went away waited %v", waited)
	}
	<-first
}

func TestSharedEngineLogsEachChangeOnce(t *testing.T) {
	ctx := context.Background()
	var logs bytes.Buffer
	fake := &dockertest.Fake{}
	engine := docker.Shared(fake, slog.New(slog.NewTextHandler(&logs, nil)))
	count := func(text string) int { return strings.Count(logs.String(), text) }

	if err := engine.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if logs.Len() != 0 {
		t.Errorf("an engine that answers from the start wrote to the log: %s", logs.String())
	}

	fake.Fail(docker.ErrUnavailable)
	for range 5 {
		_ = engine.Ping(ctx)
		_, _ = engine.Summary(ctx)
		_, _ = engine.DiskUsage(ctx)
	}
	if count("Docker does not answer") != 1 {
		t.Errorf("fifteen failed requests wrote %d warnings, want 1: %s", count("Docker does not answer"), logs.String())
	}

	// A request that its client abandoned says nothing about Docker.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	fake.Fail(context.Canceled)
	_ = engine.Ping(gone)
	if count("Docker answers again") != 0 {
		t.Errorf("an abandoned request was taken for an answer: %s", logs.String())
	}

	fake.Fail(nil)
	for range 5 {
		_ = engine.Ping(ctx)
	}
	if count("Docker answers again") != 1 {
		t.Errorf("want one line when Docker answers again: %s", logs.String())
	}
}
