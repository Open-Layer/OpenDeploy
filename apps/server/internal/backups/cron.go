package backups

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// everyCron is how the API calls a plan that has a line of cron. The database
// does not need it: the plan has the line.
const everyCron = "cron"

// cron is a line with five fields: the minute, the hour, the day of the month,
// the month and the day of the week. It is always in UTC. Each number has the
// values of its field as bits.
type cron struct {
	minutes, hours, days, months, weekdays uint64
	// both says that the line limits the day of the month and the one of the week.
	// Then cron runs on the days that are in any of the two.
	both bool
}

var errCron = errors.New("backups: it is not a line of cron")

// cronFields are the limits of each field, and the names that it accepts.
var cronFields = []struct {
	low, high int
	names     []string
}{
	{low: 0, high: 59},
	{low: 0, high: 23},
	{low: 1, high: 31},
	{low: 1, high: 12, names: []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}},
	// Sunday is zero, and also seven.
	{low: 0, high: 7, names: []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}},
}

func parseCron(line string) (cron, error) {
	fields := strings.Fields(strings.ToLower(line))
	if len(fields) != len(cronFields) {
		return cron{}, fmt.Errorf("%w: it has five fields", errCron)
	}
	var values [5]uint64
	for i, text := range fields {
		for item := range strings.SplitSeq(text, ",") {
			bits, err := cronItem(item, cronFields[i].low, cronFields[i].high, cronFields[i].names)
			if err != nil {
				return cron{}, err
			}
			values[i] |= bits
		}
	}
	if values[4]&(1<<7) != 0 {
		values[4] = values[4]&^(1<<7) | 1
	}
	c := cron{minutes: values[0], hours: values[1], days: values[2], months: values[3], weekdays: values[4]}
	c.both = !strings.HasPrefix(fields[2], "*") && !strings.HasPrefix(fields[4], "*")
	if c.next(time.Now()).IsZero() {
		return cron{}, fmt.Errorf("%w: no day is like that", errCron)
	}
	return c, nil
}

// cronItem reads one part of a field, as *, */15, 3, 1-5 or 0-30/10.
func cronItem(text string, low, high int, names []string) (uint64, error) {
	wrong := fmt.Errorf("%w: %q is not from %d to %d", errCron, text, low, high)
	number := func(text string) (int, bool) {
		if at := slices.Index(names, text); at >= 0 {
			return at + low, true
		}
		n, err := strconv.Atoi(text)
		return n, err == nil && n >= low && n <= high && !strings.HasPrefix(text, "+")
	}
	whole, every, steps := strings.Cut(text, "/")
	step := 1
	if steps {
		var err error
		if step, err = strconv.Atoi(every); err != nil || step < 1 || step > high {
			return 0, wrong
		}
	}
	from, to := low, high
	if whole != "*" {
		start, end, isRange := strings.Cut(whole, "-")
		var ok bool
		if from, ok = number(start); !ok {
			return 0, wrong
		}
		switch {
		case isRange:
			if to, ok = number(end); !ok || to < from {
				return 0, wrong
			}
		case !steps:
			to = from
		}
	}
	var bits uint64
	for n := from; n <= to; n += step {
		bits |= 1 << n
	}
	return bits, nil
}

func (c cron) onDay(t time.Time) bool {
	day, weekday := c.days&(1<<t.Day()) != 0, c.weekdays&(1<<int(t.Weekday())) != 0
	if c.months&(1<<int(t.Month())) == 0 {
		return false
	}
	if c.both {
		return day || weekday
	}
	return day && weekday
}

// next is the first time after a moment, or zero when there is none.
func (c cron) next(after time.Time) time.Time {
	t := after.UTC().Truncate(time.Minute).Add(time.Minute)
	// The 29 of February can need eight years.
	for last := t.AddDate(9, 0, 0); t.Before(last); {
		switch {
		case !c.onDay(t):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, time.UTC)
		case c.hours&(1<<t.Hour()) == 0:
			t = t.Truncate(time.Hour).Add(time.Hour)
		case c.minutes&(1<<t.Minute()) == 0:
			t = t.Add(time.Minute)
		default:
			return t
		}
	}
	return time.Time{}
}
