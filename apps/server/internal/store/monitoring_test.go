package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func value[T any](v T) *T { return &v }

func TestTheHistoryOfTheUse(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	start := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)

	for i := range 30 {
		at := start.Add(time.Duration(i) * time.Minute)
		records := []UsageRecord{
			{UsageSeries{Server: LocalServer, MemoryTotal: 1000, DiskTotal: 5000}, UsagePoint{At: at, CPU: value(float64(i)), CPUMax: value(float64(i) + 1), Memory: value(int64(100 + i)), MemoryMax: value(int64(200 + i)), Disk: value(int64(50))}},
			{UsageSeries{Server: LocalServer, Container: "web"}, UsagePoint{At: at, Memory: value(int64(7))}},
			// The same minute again changes nothing.
			{UsageSeries{Server: LocalServer, Container: "web"}, UsagePoint{At: at, Memory: value(int64(9))}},
		}
		if err := s.AddUsage(ctx, records); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddUsage(ctx, []UsageRecord{{UsageSeries{Server: 99}, UsagePoint{At: start}}}); err != nil {
		t.Errorf("a server that is gone: %v", err)
	}
	if at, err := s.LastUsage(ctx, LocalServer); err != nil || !at.Equal(start.Add(29*time.Minute)) {
		t.Errorf("the last one is %v, %v", at, err)
	}
	series, points, err := s.Usage(ctx, LocalServer, "", UsageMinute, 5*time.Minute, start.Add(10*time.Minute))
	if err != nil || series.MemoryTotal != 1000 || series.DiskTotal != 5000 || len(points) != 4 {
		t.Fatalf("the history is %+v, %d points, %v", series, len(points), err)
	}
	if p := points[0]; !p.At.Equal(start.Add(10*time.Minute)) || *p.CPU != 12 || *p.CPUMax != 15 || *p.Memory != 112 || *p.MemoryMax != 214 || *p.Disk != 50 {
		t.Errorf("a point of five minutes is %v %v %v %v", p.At, *p.CPU, *p.CPUMax, *p.Memory)
	}
	if _, points, err := s.Usage(ctx, LocalServer, "web", UsageMinute, time.Minute, start); err != nil || len(points) != 30 || points[3].CPU != nil || *points[3].Memory != 7 {
		t.Errorf("the one of a container has %d points, %v", len(points), err)
	}
	if _, _, err := s.Usage(ctx, LocalServer, "other", UsageMinute, time.Minute, start); !errors.Is(err, ErrNotFound) {
		t.Errorf("one without a history: %v", err)
	}

	// Only the quarters that ended are summed, and doing it twice is the same.
	for range 2 {
		if err := s.SumUsage(ctx, start, start.Add(29*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	_, points, err = s.Usage(ctx, LocalServer, "", UsageQuarter, 15*time.Minute, start)
	if err != nil || len(points) != 1 || *points[0].CPU != 7 || *points[0].CPUMax != 15 {
		t.Errorf("the quarters are %+v, %v", points, err)
	}
	if err := s.ForgetUsage(ctx, UsageMinute, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, points, err := s.Usage(ctx, LocalServer, "", UsageMinute, time.Minute, start); err != nil || len(points) != 0 {
		t.Errorf("after deleting the minutes there are %d, %v", len(points), err)
	}
	if err := s.ForgetUsage(ctx, UsageQuarter, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Usage(ctx, LocalServer, "", UsageMinute, time.Minute, start); !errors.Is(err, ErrNotFound) {
		t.Errorf("a series without points stays: %v", err)
	}
}

// A server that invents containers only loses its own history.
func TestHowMuchHistoryAServerHas(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	other, err := s.CreateServer(ctx, Server{Name: "Other", Address: "192.0.2.4", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	record := func(server int64, container string, minute int) UsageRecord {
		return UsageRecord{UsageSeries{Server: server, Container: container}, UsagePoint{At: start.Add(time.Duration(minute) * time.Minute), Memory: value(int64(1))}}
	}
	if err := s.AddUsage(ctx, []UsageRecord{record(LocalServer, "web", 0), record(other.ID, "", 0), record(other.ID, "old", 0)}); err != nil {
		t.Fatal(err)
	}
	for minute := 1; minute <= 2; minute++ {
		var records []UsageRecord
		for i := range MaxUsageSeries * 3 / 5 {
			records = append(records, record(other.ID, fmt.Sprintf("invented-%d-%d", minute, i), minute))
		}
		if err := s.AddUsage(ctx, records); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_series WHERE server_id = ?`, other.ID).Scan(&count); err != nil || count != MaxUsageSeries+1 {
		t.Errorf("it has %d series, %v", count, err)
	}
	for name, server := range map[string]int64{"web": LocalServer, "": other.ID, "invented-2-0": other.ID} {
		if _, points, err := s.Usage(ctx, server, name, UsageMinute, time.Minute, start); err != nil || len(points) != 1 {
			t.Errorf("the history of %q has %d points, %v", name, len(points), err)
		}
	}
	if _, _, err := s.Usage(ctx, other.ID, "old", UsageMinute, time.Minute, start); !errors.Is(err, ErrNotFound) {
		t.Errorf("the oldest one stays: %v", err)
	}
}

func TestHowManyAlertsStay(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	other, err := s.CreateServer(ctx, Server{Name: "Other", Address: "192.0.2.4", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	for i, server := range []int64{LocalServer, other.ID, other.ID, other.ID} {
		a, err := s.OpenAlert(ctx, Alert{Server: server, Kind: "container_stopped", Key: fmt.Sprint(i), StartedAt: start})
		if err == nil {
			err = s.EndAlert(ctx, a.ID, start)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ForgetAlerts(ctx, start, 2); err != nil {
		t.Fatal(err)
	}
	past, err := s.PastAlerts(ctx, []int64{LocalServer, other.ID}, 0, 10)
	if err != nil || len(past) != 3 || past[0].Key != "3" || past[1].Key != "2" || past[2].Server != LocalServer {
		t.Errorf("the past ones are %+v, %v", past, err)
	}
}

func TestAlerts(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	start := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	other, err := s.CreateServer(ctx, Server{Name: "Other", Address: "192.0.2.4", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.OpenAlert(ctx, Alert{Server: other.ID, Kind: "server_disk", Subject: "Other", Facts: map[string]string{"percent": "91"}, StartedAt: start})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenAlert(ctx, Alert{Server: other.ID, Kind: "server_disk", StartedAt: start}); err == nil {
		t.Error("the same problem is open twice")
	}
	if _, err := s.OpenAlert(ctx, Alert{Server: 99, Kind: "server_disk", StartedAt: start}); !errors.Is(err, ErrNoServer) {
		t.Errorf("one of a server that is gone: %v", err)
	}
	a.Facts["percent"], a.ToldAt = "95", start.Add(time.Minute)
	if err := s.UpdateAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.SilenceAlert(ctx, LocalServer, a.ID, "ana", start); !errors.Is(err, ErrNotFound) {
		t.Errorf("silencing it from another server: %v", err)
	}
	if err := s.SilenceAlert(ctx, other.ID, a.ID, "ana", start); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenAlerts(ctx, []int64{LocalServer, other.ID})
	if err != nil || len(open) != 1 || open[0].Facts["percent"] != "95" || !open[0].ToldAt.Equal(a.ToldAt) || open[0].SilencedBy != "ana" || !open[0].EndedAt.IsZero() {
		t.Fatalf("the open ones are %+v, %v", open, err)
	}
	if open, err := s.OpenAlerts(ctx, []int64{LocalServer}); err != nil || len(open) != 0 {
		t.Errorf("the ones of the other server are %+v, %v", open, err)
	}
	if open, err := s.OpenAlerts(ctx, nil); err != nil || len(open) != 0 {
		t.Errorf("the ones of no server are %+v, %v", open, err)
	}
	if err := s.EndAlert(ctx, a.ID, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if past, err := s.PastAlerts(ctx, []int64{other.ID}, 0, 10); err != nil || len(past) != 1 || !past[0].EndedAt.Equal(start.Add(time.Hour)) {
		t.Errorf("the past ones are %+v, %v", past, err)
	}
	// It can be there again.
	if _, err := s.OpenAlert(ctx, Alert{Server: other.ID, Kind: "server_disk", StartedAt: start}); err != nil {
		t.Error(err)
	}
	if err := s.ForgetAlerts(ctx, start.Add(2*time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	if past, err := s.PastAlerts(ctx, []int64{other.ID}, 0, 10); err != nil || len(past) != 0 {
		t.Errorf("the past ones stay: %+v, %v", past, err)
	}
	if err := s.DeleteServer(ctx, other.ID); err != nil {
		t.Error(err)
	}
}

func TestWhatFailedOfTheBackupsAndTheReleases(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	place, err := s.SetBackupPlace(ctx, BackupPlace{Name: "NAS", Kind: "rsync", Address: "192.0.2.4", Port: 873, Area: "copies"})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := s.SetBackupPlan(ctx, BackupPlan{Server: LocalServer, Name: "Night", Folder: "night", Kind: "volumes", Volumes: []string{"data"}, Mode: "versions", Keep: 3, Day: 1, Zone: "UTC", Places: []int64{place.ID}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(state, problem string) {
		t.Helper()
		if _, err := s.AddBackupRun(ctx, BackupRun{Server: LocalServer, Action: "copy", Plan: plan.ID, Place: place.ID, PlanName: "Night", PlaceName: "NAS", Folder: "night", Stamp: state, Kind: "volumes", Origin: "schedule", State: state, Problem: problem, Content: "{}"}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want int) {
		t.Helper()
		failed, err := s.FailedBackups(ctx, LocalServer)
		if err != nil || len(failed) != want {
			t.Fatalf("the ones that failed are %+v, %v", failed, err)
		}
	}
	expect(0)
	run("failed", "full")
	run("running", "")
	expect(1)
	run("canceled", "")
	expect(1)
	run("done", "")
	expect(0)

	stack, err := s.CreateStack(ctx, LocalServer, "shop", "file", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{StackDeployed, StackFailed, StackInterrupted} {
		r, err := s.CreateRelease(ctx, stack.ID, Release{Origin: "person"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRelease(ctx, stack.ID, r.Number, state, "build", ""); err != nil {
			t.Fatal(err)
		}
	}
	if failed, err := s.FailedReleases(ctx, LocalServer); err != nil || len(failed) != 1 || failed[0].Stack != "shop" || failed[0].Number != 2 {
		t.Errorf("the deployments that failed are %+v, %v", failed, err)
	}
}

func TestHealthChecks(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	draft := HealthCheck{Server: LocalServer, Name: "Shop", Kind: "http", Target: "https://shop.example.com", Every: 1, Timeout: 10, Tries: 3, Enabled: true}
	c, err := s.SetHealthCheck(ctx, draft)
	if err != nil || c.ID == 0 || c.State != "" {
		t.Fatalf("the new one is %+v, %v", c, err)
	}
	if _, err := s.SetHealthCheck(ctx, HealthCheck{Server: LocalServer, Name: "SHOP", Kind: "tcp", Target: "x:1", Every: 1, Timeout: 1, Tries: 1}); !errors.Is(err, ErrCheckName) {
		t.Errorf("the same name: %v", err)
	}
	if _, err := s.SetHealthCheck(ctx, HealthCheck{ID: 99, Server: LocalServer, Name: "z", Kind: "tcp", Target: "x:1", Every: 1, Timeout: 1, Tries: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("one that is gone: %v", err)
	}
	at := time.Date(2026, 5, 6, 10, 0, 30, 0, time.UTC)
	for i := range 90 {
		c.CheckedAt, c.State, c.Took = at.Add(time.Duration(i)*time.Minute), CheckUp, 100*time.Millisecond
		good := i%10 != 0
		if err := s.AddHealthResult(ctx, c, good); err != nil {
			t.Fatal(err)
		}
	}
	points, err := s.HealthPoints(ctx, c.ID, 1, 10*time.Minute, at.Truncate(time.Hour))
	if err != nil || len(points) != 9 || points[0].Total != 10 || points[0].Good != 9 || points[0].Took != 100*time.Millisecond {
		t.Errorf("the visits are %+v, %v", points, err)
	}
	totals, err := s.HealthTotals(ctx, LocalServer, 60, at.Add(-time.Hour))
	if err != nil || totals[c.ID].Total != 90 || totals[c.ID].Good != 81 {
		t.Errorf("the totals are %+v, %v", totals, err)
	}

	// Another name changes nothing of how it is. Another address does, and what
	// was being visited then does not count.
	c, err = s.HealthCheck(ctx, LocalServer, c.ID)
	if err != nil || c.State != CheckUp || c.Took != 100*time.Millisecond {
		t.Fatalf("it is %+v, %v", c, err)
	}
	c.Name = "Store"
	if c, err = s.SetHealthCheck(ctx, c); err != nil || c.State != CheckUp {
		t.Errorf("after another name it is %q, %v", c.State, err)
	}
	old := c
	s.now = func() time.Time { return time.Now().Add(time.Second) }
	c.Target = "https://other.example.com"
	if c, err = s.SetHealthCheck(ctx, c); err != nil || c.State != "" || c.Target != "https://other.example.com" {
		t.Errorf("after another address it is %+v, %v", c, err)
	}
	old.State, old.CheckedAt = CheckDown, time.Now()
	if err := s.AddHealthResult(ctx, old, false); err != nil {
		t.Fatal(err)
	}
	if c, err = s.HealthCheck(ctx, LocalServer, c.ID); err != nil || c.State != "" {
		t.Errorf("an old visit changed it: %q, %v", c.State, err)
	}
	if err := s.ForgetHealth(ctx, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if points, err := s.HealthPoints(ctx, c.ID, 1, time.Minute, time.Time{}); err != nil || len(points) != 0 {
		t.Errorf("the old visits stay: %d, %v", len(points), err)
	}
	if err := s.DeleteHealthCheck(ctx, 7, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting it from another server: %v", err)
	}
	if err := s.DeleteHealthCheck(ctx, LocalServer, c.ID); err != nil {
		t.Error(err)
	}
}

func TestChannels(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	other, err := s.CreateServer(ctx, Server{Name: "Other", Address: "192.0.2.4", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.SetChannel(ctx, Channel{Name: "Team", Kind: "webhook", Enabled: true, Language: "es", Kinds: []string{"server_disk"}, Servers: []int64{other.ID}, Settings: `{"url":"x"}`, Secret: []byte("closed")})
	if err != nil || !slices.Equal(c.Servers, []int64{other.ID}) || !slices.Equal(c.Kinds, []string{"server_disk"}) || c.AllServers {
		t.Fatalf("the new one is %+v, %v", c, err)
	}
	if _, err := s.SetChannel(ctx, Channel{Name: "team", Kind: "email", Language: "en", AllServers: true, Settings: `{}`}); !errors.Is(err, ErrChannelName) {
		t.Errorf("the same name: %v", err)
	}
	if n, err := s.CountChannelSecrets(ctx); err != nil || n != 1 {
		t.Errorf("there are %d secrets, %v", n, err)
	}

	for range maxQueued + 5 {
		if err := s.QueueMessage(ctx, c.ID, "text"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.QueueMessage(ctx, 99, "text"); err != nil {
		t.Errorf("a message for one that is gone: %v", err)
	}
	due, err := s.DueMessages(ctx)
	if err != nil || len(due) != 1 || due[0].ID != 6 {
		t.Fatalf("the ones to send are %+v, %v", due, err)
	}
	// The ones after it wait for it.
	if err := s.DelayMessage(ctx, due[0].ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if due, err := s.DueMessages(ctx); err != nil || len(due) != 0 {
		t.Errorf("the ones to send are %+v, %v", due, err)
	}
	if err := s.ChannelSent(ctx, c.ID, "login", "535"); err != nil {
		t.Fatal(err)
	}
	if c, err = s.Channel(ctx, c.ID); err != nil || c.Problem != "login" || c.Detail != "535" || c.FailedAt.IsZero() || !c.SentAt.IsZero() || c.Waiting != maxQueued {
		t.Errorf("after a problem it is %+v, %v", c, err)
	}
	if err := s.DropMessage(ctx, due[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ChannelSent(ctx, c.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if c, err = s.Channel(ctx, c.ID); err != nil || c.Problem != "" || !c.FailedAt.IsZero() || c.SentAt.IsZero() || c.Waiting != maxQueued-1 {
		t.Errorf("after a message it is %+v, %v", c, err)
	}

	// One about a server that is gone is about none, and not about all of them.
	if err := s.DeleteServer(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if c, err = s.Channel(ctx, c.ID); err != nil || c.AllServers || len(c.Servers) != 0 {
		t.Errorf("without its server it is %+v, %v", c, err)
	}
	c.Enabled = false
	if c, err = s.SetChannel(ctx, c); err != nil || c.Waiting != 0 {
		t.Errorf("one that is off has %d messages, %v", c.Waiting, err)
	}
	if err := s.DeleteChannel(ctx, c.ID); err != nil {
		t.Error(err)
	}
	if err := s.DeleteChannel(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting it twice: %v", err)
	}
}
