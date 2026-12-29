package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// calm is how long a problem has to be gone before its alert ends. One that
	// comes and goes would be a message each time.
	calm = 3 * time.Minute
	// tellAgain is when the panel says again that a problem is still there.
	tellAgain = 24 * time.Hour
	// margin is how much a disk has to go under its limit for its alert to end.
	margin = 2
	// maxNamed is how many old images an alert names.
	maxNamed = 5

	problemDocker = "docker"
	reasonMoved   = "moved"
	// factOld marks a problem that is not new. It opens no alert, and it does not
	// end the one that there is.
	factOld = "old"

	rulesSetting = "alerts.rules"
)

// Rule says when there is an alert of a kind.
type Rule struct {
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	// Limit is a percentage, or a number of days for a certificate. Minutes is
	// how long it lasts before there is an alert. They are zero for the kinds
	// that have none.
	Limit   int `json:"limit,omitempty"`
	Minutes int `json:"minutes,omitempty"`
}

// usual are the rules of a new panel. A zero is a number that the kind does not
// have.
var usual = []Rule{
	{Kind: notify.ServerCPU, Enabled: true, Limit: 90, Minutes: 10},
	{Kind: notify.ServerMemory, Enabled: true, Limit: 90, Minutes: 10},
	{Kind: notify.ServerDisk, Enabled: true, Limit: 85},
	{Kind: notify.ServerOffline, Enabled: true, Minutes: 3},
	{Kind: notify.ContainerStopped, Enabled: true},
	{Kind: notify.ContainerUnhealthy, Enabled: true},
	{Kind: notify.CheckFailed, Enabled: true},
	{Kind: notify.CertificateEnding, Enabled: true, Limit: 14},
	{Kind: notify.BackupFailed, Enabled: true},
	{Kind: notify.DeployFailed, Enabled: true},
	// It is not a problem yet, and most people look at it when they can.
	{Kind: notify.ImageOutdated},
}

// Rules returns when there is an alert, in the order of the kinds.
func (s *Service) Rules(ctx context.Context) ([]Rule, error) {
	out := slices.Clone(usual)
	text, found, err := s.Store.Setting(ctx, rulesSetting)
	if err != nil || !found {
		return out, err
	}
	var stored []Rule
	if err := json.Unmarshal([]byte(text), &stored); err != nil {
		return nil, fmt.Errorf("monitor: the rules cannot be read: %w", err)
	}
	for i, rule := range out {
		for _, other := range stored {
			if other.Kind == rule.Kind {
				out[i] = other
			}
		}
	}
	return out, nil
}

// SetRules changes the rules of some kinds, and leaves the others.
func (s *Service) SetRules(ctx context.Context, changes []Rule) ([]Rule, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	rules, err := s.Rules(ctx)
	if err != nil {
		return nil, err
	}
	for _, change := range changes {
		at := slices.IndexFunc(rules, func(r Rule) bool { return r.Kind == change.Kind })
		if at < 0 {
			return nil, spec.Invalid("rules", "not_allowed", "there is no such alert")
		}
		most := 99
		if change.Kind == notify.CertificateEnding {
			most = 60
		}
		if usual[at].Limit == 0 {
			change.Limit = 0
		} else if change.Limit < 1 || change.Limit > most {
			return nil, spec.Invalid(change.Kind+".limit", "not_allowed", fmt.Sprintf("it is a number from 1 to %d", most))
		}
		if usual[at].Minutes == 0 {
			change.Minutes = 0
		} else if change.Minutes < 1 || change.Minutes > 60 {
			return nil, spec.Invalid(change.Kind+".minutes", "not_allowed", "it is a number from 1 to 60")
		}
		rules[at] = change
	}
	text, err := json.Marshal(rules)
	if err != nil {
		return nil, err
	}
	return rules, s.Store.SetSetting(ctx, rulesSetting, string(text))
}

// problem is something that is wrong now.
type problem struct {
	kind, key, subject string
	facts              map[string]string
}

// judgment is what a look says about the problems of a server.
type judgment struct {
	found []problem
	// unknown are the kinds that the panel could not look at.
	unknown map[string]bool
}

func (j *judgment) add(kind, key, subject string, facts map[string]string) {
	if facts == nil {
		facts = map[string]string{}
	}
	j.found = append(j.found, problem{kind, key, subject, facts})
}

// judge compares what is wrong with the alerts that are open, and tells people
// what changed.
func (s *Service) judge(ctx context.Context, machines []Machine, seen []view, now time.Time) error {
	rules, err := s.Rules(ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(machines))
	for _, m := range machines {
		ids = append(ids, m.ID)
	}
	open, err := s.Store.OpenAlerts(ctx, ids)
	if err != nil {
		return err
	}
	var (
		notices []notify.Notice
		errs    []error
	)
	for i, m := range machines {
		j, err := s.problems(ctx, m, s.watched[m.ID], seen[i], rules, open, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		told, err := s.settle(ctx, m, seen[i], j, rules, open, now)
		notices = append(notices, told...)
		errs = append(errs, err)
	}
	return errors.Join(append(errs, s.Notify(ctx, notices))...)
}

func isOpen(open []store.Alert, server int64, kind, key string) bool {
	return slices.ContainsFunc(open, func(a store.Alert) bool { return a.Server == server && a.Kind == kind && a.Key == key })
}

// problems looks for what is wrong in a server.
func (s *Service) problems(ctx context.Context, m Machine, w *watched, v view, rules []Rule, open []store.Alert, now time.Time) (judgment, error) {
	j := judgment{unknown: map[string]bool{}}
	rule := map[string]Rule{}
	for _, r := range rules {
		rule[r.Kind] = r
	}

	if v.away == "" {
		w.away = time.Time{}
	} else if w.away.IsZero() {
		w.away = now
	}
	if v.away != "" {
		reason := ""
		if v.away == problemDocker {
			reason = problemDocker
		}
		if limit := time.Duration(rule[notify.ServerOffline].Minutes) * time.Minute; now.Sub(w.away) >= limit || isOpen(open, m.ID, notify.ServerOffline, "") {
			j.add(notify.ServerOffline, "", m.Name, map[string]string{"reason": reason, "problem": v.away})
		}
	}

	if err := s.loadOf(ctx, m, v.disk, &j, rule, open, now); err != nil {
		return j, err
	}

	if v.stopped == nil {
		j.unknown[notify.ContainerStopped], j.unknown[notify.ContainerUnhealthy] = true, true
	} else {
		for _, name := range slices.Sorted(maps.Keys(v.stopped)) {
			j.add(notify.ContainerStopped, name, name, v.stopped[name])
		}
		for _, c := range v.containers {
			if c.Health == "unhealthy" && c.State == docker.StateRunning && !c.Self {
				facts := map[string]string{}
				if m.Changing() {
					// A deployment looks at it, and can bring the previous one
					// back.
					facts[factOld] = "yes"
				}
				j.add(notify.ContainerUnhealthy, c.Name, c.Name, facts)
			}
		}
	}

	checks, err := s.Store.HealthChecks(ctx, m.ID)
	if err != nil {
		return j, err
	}
	for _, c := range checks {
		if !c.Enabled {
			continue
		}
		key := strconv.FormatInt(c.ID, 10)
		if c.State == store.CheckDown {
			j.add(notify.CheckFailed, key, c.Name, map[string]string{"reason": c.Problem, "status": strconv.Itoa(c.Answered), "tries": strconv.Itoa(c.Misses)})
		}
		if left := c.CertificateAt.Sub(now); !c.CertificateAt.IsZero() && !c.AnyCertificate && left < time.Duration(rule[notify.CertificateEnding].Limit)*24*time.Hour {
			j.add(notify.CertificateEnding, key, c.Name, map[string]string{"date": c.CertificateAt.Format(time.DateOnly), "days": strconv.Itoa(max(int(left.Hours()/24), 0))})
		}
	}

	failed, err := s.Store.FailedBackups(ctx, m.ID)
	if err != nil {
		return j, err
	}
	for _, f := range failed {
		j.add(notify.BackupFailed, fmt.Sprintf("%d:%d", f.Plan, f.Place), f.Name, map[string]string{"place": f.Where, "problem": f.Problem})
	}
	if m.Moved != nil && v.away == "" {
		if moved, err := m.Moved(ctx); err != nil {
			j.unknown[notify.BackupFailed] = true
		} else if moved {
			j.add(notify.BackupFailed, reasonMoved, m.Name, map[string]string{"reason": reasonMoved})
		}
	}
	releases, err := s.Store.FailedReleases(ctx, m.ID)
	if err != nil {
		return j, err
	}
	for _, f := range releases {
		j.add(notify.DeployFailed, f.Stack, f.Stack, map[string]string{"problem": f.Problem, "release": strconv.FormatInt(f.Number, 10)})
	}
	if s.Old != nil && rule[notify.ImageOutdated].Enabled {
		if v.stopped == nil {
			j.unknown[notify.ImageOutdated] = true
		} else if old, err := s.Old(ctx, m); err != nil {
			j.unknown[notify.ImageOutdated] = true
		} else if len(old) > 0 {
			// One alert for all of them: some are new each week.
			names := strings.Join(old[:min(len(old), maxNamed)], ", ")
			if len(old) > maxNamed {
				names += "…"
			}
			j.add(notify.ImageOutdated, "", m.Name, map[string]string{"count": strconv.Itoa(len(old)), "images": names})
		}
	}
	return j, nil
}

// loadOf looks at how much the server uses.
func (s *Service) loadOf(ctx context.Context, m Machine, disk *hostinfo.Storage, j *judgment, rule map[string]Rule, open []store.Alert, now time.Time) error {
	const longest = time.Hour
	series, points, err := s.Store.Usage(ctx, m.ID, "", store.UsageMinute, time.Minute, now.Add(-longest).Truncate(time.Minute))
	if errors.Is(err, store.ErrNotFound) {
		points, err = nil, nil
	}
	if err != nil {
		return err
	}
	value := func(kind string, p store.UsagePoint) (float64, bool) {
		if kind == notify.ServerCPU && p.CPU != nil {
			return *p.CPU, true
		}
		if kind == notify.ServerMemory && p.Memory != nil && series.MemoryTotal > 0 {
			return 100 * float64(*p.Memory) / float64(series.MemoryTotal), true
		}
		return 0, false
	}
	for _, kind := range []string{notify.ServerCPU, notify.ServerMemory} {
		r := rule[kind]
		// The last minutes, with one that can be missing.
		var values average
		over := 0
		for _, p := range points {
			if percent, ok := value(kind, p); ok && now.Sub(p.At) < time.Duration(r.Minutes)*time.Minute {
				values.add(percent)
				if percent >= float64(r.Limit) {
					over++
				}
			}
		}
		if values.count < max(r.Minutes-1, 1) {
			j.unknown[kind] = true
			continue
		}
		// It starts when every minute is over the limit, and ends when all of
		// them together are not.
		if middle, _ := values.of(); over == values.count || isOpen(open, m.ID, kind, "") && middle >= float64(r.Limit) {
			j.add(kind, "", m.Name, map[string]string{"percent": strconv.Itoa(int(math.Round(middle))), "limit": strconv.Itoa(r.Limit), "minutes": strconv.Itoa(r.Minutes)})
		}
	}

	r := rule[notify.ServerDisk]
	if disk == nil || disk.Total == 0 {
		j.unknown[notify.ServerDisk] = true
		return nil
	}
	percent := 100 * float64(disk.Used) / float64(disk.Total)
	if percent >= float64(r.Limit) || isOpen(open, m.ID, notify.ServerDisk, "") && percent >= float64(r.Limit-margin) {
		j.add(notify.ServerDisk, "", m.Name, map[string]string{"percent": strconv.Itoa(int(math.Floor(percent))), "limit": strconv.Itoa(r.Limit), "free": size(disk.Available)})
	}
	return nil
}

// size writes a number of bytes for people.
func size(bytes uint64) string {
	value, unit := float64(bytes), 0
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	for value >= 1024 && unit < len(units)-1 {
		value, unit = value/1024, unit+1
	}
	if unit < 3 || value >= 100 {
		return fmt.Sprintf("%.0f %s", value, units[unit])
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

// settle opens the alerts of the problems that are new, ends the ones that are
// gone, and returns what people have to know.
func (s *Service) settle(ctx context.Context, m Machine, v view, j judgment, rules []Rule, open []store.Alert, now time.Time) ([]notify.Notice, error) {
	enabled := map[string]bool{}
	for _, r := range rules {
		enabled[r.Kind] = r.Enabled
	}
	var (
		notices []notify.Notice
		errs    []error
		there   = map[[2]string]problem{}
	)
	for _, p := range j.found {
		if enabled[p.kind] {
			there[[2]string{p.kind, p.key}] = p
		}
	}
	tell := func(a store.Alert, moment string) {
		notices = append(notices, notify.Notice{ID: a.ID, Moment: moment, Kind: a.Kind, Server: m.ID, ServerName: m.Name, Subject: a.Subject, Facts: a.Facts, StartedAt: a.StartedAt, EndedAt: a.EndedAt})
	}
	for _, a := range open {
		if a.Server != m.ID {
			continue
		}
		name := [2]string{a.Kind, a.Key}
		p, still := there[name]
		delete(there, name)
		switch {
		case still:
			delete(s.better, a.ID)
			delete(p.facts, factOld)
			again := a.SilencedBy == "" && now.Sub(a.ToldAt) >= tellAgain
			if a.Subject == p.subject && maps.Equal(a.Facts, p.facts) && !again {
				continue
			}
			a.Subject, a.Facts = p.subject, p.facts
			if again {
				a.ToldAt = now
				tell(a, notify.Still)
			}
			errs = append(errs, s.Store.UpdateAlert(ctx, a))
		case !enabled[a.Kind] || s.forgotten(ctx, a):
			// Nobody wants to know about it.
			errs = append(errs, s.Store.EndAlert(ctx, a.ID, now))
		case j.unknown[a.Kind]:
		default:
			since, found := s.better[a.ID]
			if !found {
				since = now
				s.better[a.ID] = now
			}
			if now.Sub(since) < calm-time.Minute {
				continue
			}
			delete(s.better, a.ID)
			a.EndedAt = since
			errs = append(errs, s.Store.EndAlert(ctx, a.ID, since))
			if a.SilencedBy == "" && works(a, v) {
				tell(a, notify.Ended)
			}
		}
	}
	count := 0
	for _, a := range open {
		if a.Server == m.ID {
			count++
		}
	}
	// In the order in which somebody found them.
	for _, p := range j.found {
		name := [2]string{p.kind, p.key}
		if _, found := there[name]; !found {
			continue
		}
		delete(there, name)
		if p.facts[factOld] != "" || len(p.subject) > maxSubject {
			continue
		}
		if count++; count > maxOpen {
			s.Log.Warn("a server has too many alerts, and the new ones wait", "server", m.ID, "open", maxOpen)
			break
		}
		a, err := s.Store.OpenAlert(ctx, store.Alert{Server: m.ID, Kind: p.kind, Key: p.key, Subject: p.subject, Facts: p.facts, StartedAt: now})
		if errors.Is(err, store.ErrNoServer) {
			return notices, nil
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		a.ToldAt = now
		errs = append(errs, s.Store.UpdateAlert(ctx, a))
		s.Log.Warn("there is a new alert", "server", m.ID, "kind", a.Kind, "subject", a.Subject)
		tell(a, notify.Started)
	}
	return notices, errors.Join(errs...)
}

// works says that what an alert was about is there and runs. A container that
// somebody stopped or deleted is not a problem, and it is not fine again either.
func works(a store.Alert, v view) bool {
	if a.Kind != notify.ContainerStopped && a.Kind != notify.ContainerUnhealthy {
		return true
	}
	return slices.ContainsFunc(v.containers, func(c docker.ContainerSummary) bool {
		return c.Name == a.Key && c.State == docker.StateRunning
	})
}

// forgotten says that what an alert was about does not exist anymore, or that
// somebody turned it off.
func (s *Service) forgotten(ctx context.Context, a store.Alert) bool {
	switch a.Kind {
	case notify.CheckFailed, notify.CertificateEnding:
		id, _ := strconv.ParseInt(a.Key, 10, 64)
		c, err := s.Store.HealthCheck(ctx, a.Server, id)
		return errors.Is(err, store.ErrNotFound) || err == nil && !c.Enabled
	case notify.BackupFailed:
		var plan, place int64
		if _, err := fmt.Sscanf(a.Key, "%d:%d", &plan, &place); err != nil {
			return false
		}
		found, err := s.Store.BackupPlan(ctx, a.Server, plan)
		return errors.Is(err, store.ErrNotFound) || err == nil && !slices.Contains(found.Places, place)
	case notify.DeployFailed:
		_, err := s.Store.Stack(ctx, a.Server, a.Key)
		return errors.Is(err, store.ErrNotFound)
	}
	return false
}

// Alerts lists the problems that some servers have now, and the last ones that
// are gone. before is the last one that the reader has, or zero.
func (s *Service) Alerts(ctx context.Context, server []int64, before int64, limit int) (open, past []store.Alert, err error) {
	if before == 0 {
		if open, err = s.Store.OpenAlerts(ctx, server); err != nil {
			return nil, nil, err
		}
	}
	past, err = s.Store.PastAlerts(ctx, server, before, limit)
	return open, past, err
}

// Silence stops the messages about an alert until it ends, or lets them again
// with nobody.
func (s *Service) Silence(ctx context.Context, server, id int64, by string) error {
	err := s.Store.SilenceAlert(ctx, server, id, by, s.Now())
	if errors.Is(err, store.ErrNotFound) {
		return spec.NotFound("alert.not_open", "there is no such alert, or it ended")
	}
	return err
}
