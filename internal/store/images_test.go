package store

import (
	"slices"
	"testing"
	"time"
)

func TestImageChecks(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	set := func(server int64, c ImageCheck) {
		t.Helper()
		if err := s.SetImageCheck(ctx, server, c); err != nil {
			t.Fatal(err)
		}
	}
	set(LocalServer, ImageCheck{Image: "nginx:1", Digests: []string{"a", "b"}, CheckedAt: at})
	set(LocalServer, ImageCheck{Image: "redis:8", Problem: "denied", CheckedAt: at})
	set(99, ImageCheck{Image: "nginx:1", CheckedAt: at})
	// A failure keeps what was known, and an answer takes its place.
	set(LocalServer, ImageCheck{Image: "nginx:1", Problem: "failed", CheckedAt: at.Add(time.Hour)})
	known, err := s.ImageChecks(ctx, LocalServer)
	if c := known["nginx:1"]; err != nil || len(known) != 2 || !slices.Equal(c.Digests, []string{"a", "b"}) || c.Problem != "failed" || !c.CheckedAt.Equal(at.Add(time.Hour)) {
		t.Errorf("%+v, %v", known, err)
	}
	set(LocalServer, ImageCheck{Image: "nginx:1", Digests: []string{"c"}, CheckedAt: at})
	if err := s.KeepImageChecks(ctx, LocalServer, []string{"nginx:1", "new:1"}); err != nil {
		t.Fatal(err)
	}
	known, err = s.ImageChecks(ctx, LocalServer)
	if c := known["nginx:1"]; err != nil || len(known) != 1 || !slices.Equal(c.Digests, []string{"c"}) || c.Problem != "" {
		t.Errorf("%+v, %v", known, err)
	}
	if err := s.KeepImageChecks(ctx, LocalServer, nil); err != nil {
		t.Fatal(err)
	}
	if known, err = s.ImageChecks(ctx, LocalServer); err != nil || len(known) != 0 {
		t.Errorf("%+v, %v", known, err)
	}
}
