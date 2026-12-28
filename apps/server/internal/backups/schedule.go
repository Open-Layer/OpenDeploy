package backups

import (
	"time"
	// The image of the panel has no files besides the panel, so the time zones
	// are inside of it.
	_ "time/tzdata"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// How often a backup runs. Empty is only by hand.
const (
	everyHour  = "hour"
	everyDay   = "day"
	everyWeek  = "week"
	everyMonth = "month"
)

// next is the first time that a plan runs after a moment, or zero when nobody
// wants it to run alone.
func next(plan store.BackupPlan, after time.Time) time.Time {
	if !plan.Enabled || plan.Every == "" {
		return time.Time{}
	}
	zone, err := time.LoadLocation(plan.Zone)
	if err != nil {
		zone = time.UTC
	}
	local := after.In(zone)
	year, month, day := local.Date()
	at := func(day int) time.Time {
		return time.Date(year, month, day, plan.Hour, plan.Minute, 0, 0, zone)
	}
	switch plan.Every {
	case everyHour:
		// The clock of the zone can repeat an hour, or not have it.
		for t := after.Truncate(time.Minute); ; t = t.Add(time.Minute) {
			if t.After(after) && t.In(zone).Minute() == plan.Minute {
				return t.UTC()
			}
		}
	case everyDay:
		for i := 0; ; i++ {
			if t := at(day + i); t.After(after) {
				return t.UTC()
			}
		}
	case everyWeek:
		for i := 0; ; i++ {
			if t := at(day + i); t.After(after) && time.Date(year, month, day+i, 12, 0, 0, 0, time.UTC).Weekday() == time.Weekday(plan.Weekday) {
				return t.UTC()
			}
		}
	case everyMonth:
		for i := 0; ; i++ {
			// A month without that day has it on its last one.
			last := time.Date(year, month+time.Month(i)+1, 0, 12, 0, 0, 0, time.UTC).Day()
			t := time.Date(year, month+time.Month(i), min(plan.Day, last), plan.Hour, plan.Minute, 0, 0, zone)
			if t.After(after) {
				return t.UTC()
			}
		}
	}
	return time.Time{}
}
