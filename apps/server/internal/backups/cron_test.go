package backups

import (
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func TestCron(t *testing.T) {
	at := func(text string) time.Time {
		value, err := time.Parse(time.RFC3339, text)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	// The 28 of December of 2026 is a Monday.
	const now = "2026-12-28T06:15:30Z"
	for line, want := range map[string]string{
		"* * * * *":          "2026-12-28T06:16:00Z",
		"15 * * * *":         "2026-12-28T07:15:00Z",
		"*/20 * * * *":       "2026-12-28T06:20:00Z",
		"0 3 * * *":          "2026-12-29T03:00:00Z",
		"30 1,13 * * *":      "2026-12-28T13:30:00Z",
		"0 8-18/5 * * *":     "2026-12-28T08:00:00Z",
		"0 4 * * 0":          "2027-01-03T04:00:00Z",
		"0 4 * * 7":          "2027-01-03T04:00:00Z",
		"0 4 * * sun":        "2027-01-03T04:00:00Z",
		"0 4 * * MON-WED":    "2026-12-29T04:00:00Z",
		"0 0 1 * *":          "2027-01-01T00:00:00Z",
		"0 0 31 * *":         "2026-12-31T00:00:00Z",
		"0 0 29 feb *":       "2028-02-29T00:00:00Z",
		"0 0 1 1,7 *":        "2027-01-01T00:00:00Z",
		"  5   4 *  *   *  ": "2026-12-29T04:05:00Z",
		"0 0 13 * 5":         "2027-01-01T00:00:00Z", // Any Friday, and any 13.
		"0 0 */2 * 5":        "2027-01-01T00:00:00Z", // An odd day that is a Friday.
		"10/15 * * * *":      "2026-12-28T06:25:00Z",
		"59 23 31 12 *":      "2026-12-31T23:59:00Z",
		"0 0 * * 1-5":        "2026-12-29T00:00:00Z",
		"0,30 6 28 12 *":     "2026-12-28T06:30:00Z",
		"0 6 28 12 *":        "2027-12-28T06:00:00Z",
	} {
		c, err := parseCron(line)
		if err != nil {
			t.Errorf("%q: %v", line, err)
			continue
		}
		if got := c.next(at(now)); !got.Equal(at(want)) {
			t.Errorf("%q after %s runs at %v, want %s", line, now, got, want)
		}
	}
	for _, line := range []string{
		"", "* * * *", "* * * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * 32 * *", "* * * 13 *", "* * * * 8", "*/0 * * * *", "*/60 * * * *", "5-1 * * * *", "a * * * *", "1, * * * *",
		"-1 * * * *", "+1 * * * *", "1-2-3 * * * *", "* * * mon *", "@daily", "0 0 30 2 *", "0 0 31 4,6 *",
	} {
		if _, err := parseCron(line); err == nil {
			t.Errorf("%q is a line of cron", line)
		}
	}
}

// The plans of v1.0.0 have their own fields, and a zone.
func TestTheLineOfAnOldPlan(t *testing.T) {
	now := time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)
	for want, plan := range map[string]store.BackupPlan{
		"":           {},
		"5 4 * * *":  {Schedule: "5 4 * * *"},
		"30 9 * * *": {Every: everyDay, Hour: 3, Minute: 30, Zone: "America/Mexico_City"},
		"45 * * * *": {Every: everyHour, Minute: 15, Zone: "Asia/Kolkata"},
		"0 1 * * 1":  {Every: everyWeek, Weekday: 0, Hour: 19, Zone: "America/Mexico_City"},
		"0 7 31 * *": {Every: everyMonth, Day: 31, Hour: 7, Zone: "UTC"},
		"0 5 1 * *":  {Every: everyMonth, Day: 31, Hour: 23, Zone: "America/Mexico_City"},
	} {
		if got := Schedule(plan, now); got != want {
			t.Errorf("%+v is %q, want %q", plan, got, want)
		}
	}
	if Every(store.BackupPlan{Schedule: "* * * * *"}) != everyCron || Every(store.BackupPlan{Every: everyDay}) != everyDay {
		t.Error("how often a plan runs is wrong")
	}
}
