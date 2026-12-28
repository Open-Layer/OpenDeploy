package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func TestOverview(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.SummaryValue = docker.Summary{Containers: 5, ContainersRunning: 3, ContainersPaused: 1, ContainersStopped: 1, Images: 7, Volumes: 2, Networks: 4}

	var overview Overview
	got := p.do("GET", here+"/system/overview", nil, admin)
	got.decode(t, &overview)
	if got.Code != http.StatusOK || overview.Docker == nil {
		t.Fatalf("overview: %d %s", got.Code, got.Body)
	}
	if *overview.Docker != (ResourceCounts{Containers: 5, ContainersRunning: 3, ContainersPaused: 1, ContainersStopped: 1, Images: 7, Volumes: 2, Networks: 4}) {
		t.Errorf("unexpected counts: %+v", *overview.Docker)
	}
	if overview.Host.Time.IsZero() || overview.Host.Storage == nil || overview.Host.Storage.Total <= 0 {
		t.Errorf("the overview has no state of the server: %s", got.Body)
	}

	// Without Docker, the dashboard still shows the server.
	p.engine.Fail(docker.ErrUnavailable)
	got = p.do("GET", here+"/system/overview", nil, admin)
	overview = Overview{}
	got.decode(t, &overview)
	if got.Code != http.StatusOK || overview.Docker != nil || overview.Host.Time.IsZero() {
		t.Errorf("the overview without Docker: %d %s", got.Code, got.Body)
	}
	if !strings.Contains(got.Body.String(), `"resources":null`) {
		t.Errorf("the overview must say that it has no counts: %s", got.Body)
	}
}

func TestEngineInfoAndDiskUsage(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.InfoValue = docker.Info{
		ID: "abc", Name: "server-1", Version: "29.10.2", APIVersion: "1.57", MinAPIVersion: "1.40",
		Components:      []docker.Component{{Name: "Engine", Version: "29.10.2"}, {Name: "containerd", Version: "2.3.0"}},
		OperatingSystem: "Ubuntu 26.10", OSType: "linux", Architecture: "x86_64", KernelVersion: "7.3.0",
		CPUs: 4, MemoryBytes: 8 << 30, StorageDriver: "overlayfs", CgroupVersion: "2", DefaultRuntime: "runc",
		Runtimes: []string{"runc"}, RootDir: "/var/lib/docker", Warnings: []string{"a warning of Docker"},
	}
	p.engine.UsageValue = docker.DiskUsage{
		Images:  docker.Usage{Count: 7, Active: 3, Size: 900, Reclaimable: 400},
		Volumes: docker.Usage{Count: 2, Active: 2, Size: 50},
	}

	var info EngineInfo
	got := p.do("GET", here+"/system/info", nil, admin)
	got.decode(t, &info)
	if got.Code != http.StatusOK || info.Version != "29.10.2" || info.CPUs != 4 || info.MemoryBytes != 8<<30 || len(info.Components) != 2 || info.Components[1].Name != "containerd" || info.Warnings[0] != "a warning of Docker" {
		t.Errorf("info: %d %s", got.Code, got.Body)
	}
	// A list without elements is an empty list, and never null.
	if !strings.Contains(got.Body.String(), `"securityOptions":[]`) {
		t.Errorf("an empty list was written as null: %s", got.Body)
	}

	var usage DiskUsage
	got = p.do("GET", here+"/system/disk-usage", nil, admin)
	got.decode(t, &usage)
	if got.Code != http.StatusOK || usage.Images != (ResourceUsage{Count: 7, Active: 3, Size: 900, Reclaimable: 400}) || usage.Volumes.Size != 50 {
		t.Errorf("disk usage: %d %s", got.Code, got.Body)
	}

	p.engine.Fail(docker.ErrUnavailable)
	for _, path := range []string{here + "/system/info", here + "/system/disk-usage", here + "/system/events"} {
		got := p.do("GET", path, nil, admin)
		if got.Code != http.StatusServiceUnavailable || got.code(t) != "engine.unavailable" {
			t.Errorf("%s without Docker: %d %s", path, got.Code, got.Body)
		}
	}
}

func TestPrune(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	p.engine.PruneValue = docker.PruneReport{Containers: 2, Images: 3, SpaceReclaimed: 1 << 20}

	if nothing := p.do("POST", here+"/system/prune", PruneRequest{}, admin); nothing.Code != http.StatusUnprocessableEntity {
		t.Errorf("a prune of nothing: %d %s", nothing.Code, nothing.Body)
	}
	if bad := p.do("POST", here+"/system/prune", map[string]any{"images": "everything"}, admin); bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("a prune of unknown images: %d %s", bad.Code, bad.Body)
	}
	if refused := p.do("POST", here+"/system/prune", PruneRequest{Containers: true}, operator); refused.Code != http.StatusForbidden {
		t.Errorf("an operator pruned: %d %s", refused.Code, refused.Body)
	}
	if len(p.engine.Pruned) != 0 {
		t.Fatalf("a refused prune reached Docker: %+v", p.engine.Pruned)
	}

	var report PruneReport
	got := p.do("POST", here+"/system/prune", PruneRequest{Containers: true, Images: "unused", Volumes: true}, admin)
	got.decode(t, &report)
	if got.Code != http.StatusOK || report.Containers != 2 || report.Images != 3 || report.SpaceReclaimed != 1<<20 {
		t.Errorf("prune: %d %s", got.Code, got.Body)
	}
	want := docker.PruneOptions{Containers: true, Images: docker.PruneImagesUnused, Volumes: true}
	if len(p.engine.Pruned) != 1 || p.engine.Pruned[0] != want {
		t.Errorf("Docker received %+v, want %+v", p.engine.Pruned, want)
	}
	if logs := p.logs.String(); !strings.Contains(logs, "event=system.prune") || !strings.Contains(logs, "user=root") || !strings.Contains(logs, "volumes=true") {
		t.Errorf("the prune is not in the log with its user: %s", logs)
	}

	p.engine.Fail(docker.ErrConflict)
	if conflict := p.do("POST", here+"/system/prune", PruneRequest{Containers: true}, admin); conflict.Code != http.StatusConflict || conflict.code(t) != "engine.conflict" {
		t.Errorf("a prune that Docker refuses: %d %s", conflict.Code, conflict.Body)
	}
}

// stream opens a stream of the API through a real connection, and returns
// its events as they arrive.
func (p *panel) stream(t *testing.T, path string, as *caller) (events <-chan string, closeStream func()) {
	t.Helper()
	server := httptest.NewServer(p.handler)
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+BasePath+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	as.sign(request)
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("the stream answered %d %s", response.StatusCode, response.Header.Get("Content-Type"))
	}

	out := make(chan string, 64)
	go func() {
		defer close(out)
		scanner := bufio.NewScanner(response.Body)
		var event strings.Builder
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if event.Len() > 0 {
					out <- strings.TrimSpace(event.String())
					event.Reset()
				}
				continue
			}
			if !strings.HasPrefix(line, ":") {
				event.WriteString(line + "\n")
			}
		}
	}()
	return out, func() {
		cancel()
		_ = response.Body.Close()
		server.Close()
	}
}

func next(t *testing.T, events <-chan string) string {
	t.Helper()
	select {
	case event, open := <-events:
		if !open {
			t.Fatal("the stream ended")
		}
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("the stream sent nothing")
		return ""
	}
}

func TestMetricsStream(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	events, closeStream := p.stream(t, here+"/system/metrics", admin)
	defer closeStream()

	// The samples of the last minutes come at once, and then the new ones.
	// None comes twice, and they are in order.
	var previous time.Time
	for range 6 {
		event := next(t, events)
		data, found := strings.CutPrefix(event, "data: ")
		if !found {
			t.Fatalf("unexpected event: %q", event)
		}
		var sample HostSample
		if err := json.Unmarshal([]byte(data), &sample); err != nil || sample.Time.IsZero() || sample.Storage == nil {
			t.Fatalf("unexpected sample: %v %s", err, data)
		}
		if !sample.Time.After(previous) {
			t.Fatalf("the sample of %v came after the one of %v", sample.Time, previous)
		}
		previous = sample.Time
	}
}

func TestEventsStream(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	events, closeStream := p.stream(t, here+"/system/events", admin)
	defer closeStream()

	for deadline := time.Now().Add(5 * time.Second); p.engine.Followers() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the stream did not follow the engine")
		}
		time.Sleep(time.Millisecond)
	}
	when := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	p.engine.Emit(docker.Event{Time: when, Type: "container", Action: "start", ID: "abc123", Name: "web", Image: "nginx:alpine"})
	p.engine.Emit(docker.Event{Time: when.Add(time.Second), Type: "container", Action: "die", ID: "abc123", Name: "web", ExitCode: "137"})

	var first, second EngineEvent
	for _, target := range []*EngineEvent{&first, &second} {
		data, _ := strings.CutPrefix(next(t, events), "data: ")
		if err := json.Unmarshal([]byte(data), target); err != nil {
			t.Fatalf("unexpected event: %v %s", err, data)
		}
	}
	if first.Action != "start" || first.Name != "web" || first.Image != "nginx:alpine" || !first.Time.Equal(when) {
		t.Errorf("unexpected event: %+v", first)
	}
	if second.Action != "die" || second.ExitCode != "137" {
		t.Errorf("unexpected event: %+v", second)
	}
}

func TestEventsStreamBringsBackWhatDockerRemembers(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	when := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	p.engine.Remembered = []docker.Event{
		{Time: when, Type: "image", Action: "pull", ID: "nginx:alpine", Name: "nginx"},
		{Time: when.Add(time.Minute), Type: "container", Action: "create", ID: "abc123", Name: "web"},
		{Time: when.Add(2 * time.Minute), Type: "container", Action: "start", ID: "abc123", Name: "web"},
	}

	// A client that has the first event asks for what came after it.
	events, closeStream := p.stream(t, here+"/system/events?since="+url.QueryEscape(when.Format(time.RFC3339Nano)), admin)
	defer closeStream()
	for _, want := range []string{"create", "start"} {
		var event EngineEvent
		data, _ := strings.CutPrefix(next(t, events), "data: ")
		if err := json.Unmarshal([]byte(data), &event); err != nil || event.Action != want {
			t.Fatalf("got %s (%v), want the event %q", data, err, want)
		}
	}

	if bad := p.do("GET", here+"/system/events?since=yesterday", nil, admin); bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("a moment that is not one: %d %s", bad.Code, bad.Body)
	}
}

func TestStreamsHaveALimit(t *testing.T) {
	limits := newStreamLimits(2, 3)
	first, ok := limits.open(1)
	if !ok {
		t.Fatal("the first stream was refused")
	}
	if _, ok := limits.open(1); !ok {
		t.Fatal("the second stream was refused")
	}
	if _, ok := limits.open(1); ok {
		t.Error("a user opened more streams than its limit")
	}
	if _, ok := limits.open(2); !ok {
		t.Fatal("the limit of a user stopped another one")
	}
	if _, ok := limits.open(3); ok {
		t.Error("the panel opened more streams than its limit")
	}

	// A stream that ends leaves its place, once.
	first()
	first()
	if _, ok := limits.open(3); !ok {
		t.Error("the place of a stream that ended is not free")
	}
	if _, ok := limits.open(1); ok {
		t.Error("ending a stream twice freed two places")
	}
}

func TestAUserWithTooManyStreamsIsRefused(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	var closers []func()
	defer func() {
		for _, closeStream := range closers {
			closeStream()
		}
	}()
	for range maxStreamsPerUser {
		_, closeStream := p.stream(t, here+"/system/metrics", admin)
		closers = append(closers, closeStream)
	}

	refused := p.do("GET", here+"/system/metrics", nil, admin)
	if refused.Code != http.StatusTooManyRequests || refused.code(t) != "stream.limit" || refused.Header().Get("Retry-After") == "" {
		t.Errorf("one stream too many: %d %s", refused.Code, refused.Body)
	}

	// Closing one makes room for another.
	closers[0]()
	closers = closers[1:]
	deadline := time.Now().Add(5 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		again := p.doContext(ctx, "GET", here+"/system/metrics", nil, admin)
		cancel()
		if again.Code == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a closed stream did not leave its place: %d %s", again.Code, again.Body)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAStreamEndsWithItsSession(t *testing.T) {
	p := newPanel(t, func(deps *Dependencies) { deps.sessionCheck = 20 * time.Millisecond })
	admin := p.setup()
	viewer, asViewer := p.member(admin, "viewer", rbac.Viewer)
	events, closeStream := p.stream(t, here+"/system/events", asViewer)
	defer closeStream()

	// An administrator disables the user while its stream is open.
	off := true
	if got := p.do("PATCH", "/users/"+itoa(viewer.ID), UserUpdate{Disabled: &off}, admin); got.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", got.Code, got.Body)
	}
	event := next(t, events)
	if !strings.HasPrefix(event, "event: problem\n") || !strings.Contains(event, `"code":"auth.required"`) {
		t.Errorf("the stream did not say that the session ended: %q", event)
	}
	select {
	case extra, open := <-events:
		if open {
			t.Errorf("the stream went on after its session ended: %q", extra)
		}
	case <-time.After(5 * time.Second):
		t.Error("the stream stayed open after its session ended")
	}
}
