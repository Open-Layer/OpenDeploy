package backups

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// The kinds of a backup.
const (
	kindVolumes = "volumes"
	kindStack   = "stack"
	// kindServer is every stack and every volume of the server.
	kindServer = "server"
	// kindPanel is the panel itself.
	kindPanel = "panel"
)

// The ways to keep the copies.
const (
	// modeVersions keeps the last ones, and each one is complete. modeMirror
	// only has the last one.
	modeVersions = "versions"
	modeMirror   = "mirror"
)

const (
	maxVolumes  = 200
	maxExclude  = 50
	maxPattern  = 256
	maxSchedule = 256
	maxPlaces   = 10
	maxKeep     = 1000
)

func isKind(kind string) bool {
	return slices.Contains([]string{kindVolumes, kindStack, kindServer, kindPanel}, kind)
}

// PlanDraft is a backup that somebody writes.
type PlanDraft struct {
	Name    string
	Kind    string
	Stack   string
	Volumes []string
	Places  []int64
	Mode    string
	Keep    int
	Exclude []string
	Stop    bool
	Enabled bool
	// Schedule is a line of cron, in UTC. Without it, the fields after it say when
	// the plan runs, as in v1.0.0.
	Schedule string
	Every    string
	Minute   int
	Hour     int
	Weekday  int
	Day      int
	Zone     string
}

// Plan is a backup as people see it.
type Plan struct {
	store.BackupPlan
	// Last is its last run, or nil.
	Last *Run
}

func noPlan() error { return spec.NotFound("backup.not_found", "there is no such backup") }

// Plans lists the backups of the server.
func (s *Service) Plans(ctx context.Context) ([]Plan, error) {
	plans, err := s.Store.BackupPlans(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	runs, err := s.Runs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Plan, 0, len(plans))
	for _, plan := range plans {
		view := Plan{BackupPlan: plan}
		if at := slices.IndexFunc(runs, func(r Run) bool { return r.Plan == plan.ID && r.Action == "copy" }); at >= 0 {
			// With several places, the one that failed says more.
			last := runs[at]
			for _, other := range runs[at+1:] {
				if other.Plan == plan.ID && other.CreatedAt.Equal(last.CreatedAt) && other.State == store.BackupFailed && last.State == store.BackupDone {
					last = other
				}
			}
			view.Last = &last
		}
		out = append(out, view)
	}
	return out, nil
}

func (s *Service) plan(ctx context.Context, id int64) (store.BackupPlan, error) {
	plan, err := s.Store.BackupPlan(ctx, s.Server, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.BackupPlan{}, noPlan()
	}
	return plan, err
}

// SetPlan stores a backup: a new one when id is zero. access says whether
// whoever writes it has access to the server.
func (s *Service) SetPlan(ctx context.Context, id int64, draft PlanDraft, access bool) (store.BackupPlan, error) {
	plan := store.BackupPlan{
		ID: id, Server: s.Server, Name: strings.TrimSpace(draft.Name), Kind: draft.Kind, Stack: draft.Stack, Volumes: draft.Volumes, Places: draft.Places,
		Mode: draft.Mode, Keep: draft.Keep, Exclude: draft.Exclude, Stop: draft.Stop, Enabled: draft.Enabled,
		Schedule: strings.Join(strings.Fields(draft.Schedule), " "), Every: draft.Every, Minute: draft.Minute, Hour: draft.Hour, Weekday: draft.Weekday, Day: cmp.Or(draft.Day, 1), Zone: cmp.Or(draft.Zone, "UTC"),
	}
	if id == 0 {
		plan.Folder = folderName(plan.Name)
	} else {
		old, err := s.plan(ctx, id)
		if err != nil {
			return store.BackupPlan{}, err
		}
		if old.HostAccess && !access {
			return store.BackupPlan{}, refused(old.Name)
		}
		plan.Folder = old.Folder
	}
	if err := s.checkPlan(ctx, &plan); err != nil {
		return store.BackupPlan{}, err
	}
	what, err := s.choose(ctx, plan)
	if known := problemOf(err); known != nil {
		switch known.Code {
		case problemNoVolume:
			return store.BackupPlan{}, spec.Invalid("volumes", "not_found", known.Detail)
		case problemNoStack:
			return store.BackupPlan{}, spec.Invalid("stack", "not_found", known.Detail)
		case problemAccess:
			return store.BackupPlan{}, spec.Invalid("volumes", "not_allowed", known.Detail)
		}
		return store.BackupPlan{}, s.visible(err)
	}
	if plan.HostAccess = what.access(); plan.HostAccess && !access {
		return store.BackupPlan{}, refused(strings.Join(what.protected(), ", "))
	}
	plan.Due = next(plan, s.Now())
	stored, err := s.Store.SetBackupPlan(ctx, plan)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return store.BackupPlan{}, noPlan()
	case errors.Is(err, store.ErrBackupName):
		return store.BackupPlan{}, spec.Conflict("backup.name", "another backup of the server has this name")
	case errors.Is(err, store.ErrNoPlace):
		return store.BackupPlan{}, spec.Invalid("places", "not_found", "there is no such place")
	}
	s.notice()
	return stored, err
}

// folderName is the folder of a new backup: its name, so a person finds it, and
// something that no other one has.
func folderName(name string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			out.WriteRune(r)
		case out.Len() > 0 && !strings.HasSuffix(out.String(), "-"):
			out.WriteByte('-')
		}
		if out.Len() >= 40 {
			break
		}
	}
	return cmp.Or(strings.Trim(out.String(), "-"), "backup") + "-" + strings.ToLower(rand.Text()[:8])
}

func (s *Service) checkPlan(ctx context.Context, plan *store.BackupPlan) error {
	var wrong problems
	if plan.Name == "" || !printable(plan.Name, maxName) {
		wrong.add("name", "invalid_format", fmt.Sprintf("it needs a name of at most %d characters", maxName))
	}
	between := func(field string, value, low, high int) {
		if value < low {
			wrong.add(field, "too_small", fmt.Sprintf("it is a number from %d to %d", low, high))
		} else if value > high {
			wrong.add(field, "too_large", fmt.Sprintf("it is a number from %d to %d", low, high))
		}
	}
	if !isKind(plan.Kind) {
		wrong.add("kind", "not_allowed", "there is no such kind of backup")
	}
	if plan.Kind == kindPanel && s.Panel == nil {
		wrong.add("kind", "not_allowed", "the panel is not on this server")
	}
	if plan.Kind != kindStack {
		plan.Stack = ""
	} else if plan.Stack == "" {
		wrong.add("stack", "required", "it needs a stack")
	}
	if plan.Kind != kindVolumes {
		plan.Volumes = nil
	} else {
		plan.Volumes = slices.Compact(slices.Sorted(slices.Values(plan.Volumes)))
		if len(plan.Volumes) == 0 {
			wrong.add("volumes", "required", "it needs a volume")
		} else if len(plan.Volumes) > maxVolumes {
			wrong.add("volumes", "too_many", fmt.Sprintf("a backup accepts at most %d volumes", maxVolumes))
		}
	}
	switch plan.Mode {
	case modeMirror:
		plan.Keep = 1
	case modeVersions:
		between("keep", plan.Keep, 1, maxKeep)
	default:
		wrong.add("mode", "not_allowed", "there is no such way to keep the copies")
	}
	if plan.Schedule != "" {
		if _, err := parseCron(plan.Schedule); err != nil || len(plan.Schedule) > maxSchedule {
			wrong.add("schedule", "invalid_format", "it is a line of cron with five fields, as 0 0 * * *")
		}
		plan.Every, plan.Minute, plan.Hour, plan.Weekday, plan.Day, plan.Zone = "", 0, 0, 0, 1, "UTC"
	}
	switch plan.Every {
	case "", everyHour, everyDay, everyWeek, everyMonth:
	case everyCron:
		wrong.add("schedule", "required", "it needs a line of cron")
	default:
		wrong.add("every", "not_allowed", "it runs each hour, day, week or month")
	}
	between("minute", plan.Minute, 0, 59)
	between("hour", plan.Hour, 0, 23)
	between("weekday", plan.Weekday, 0, 6)
	between("day", plan.Day, 1, 31)
	if _, err := time.LoadLocation(plan.Zone); err != nil || plan.Zone == "Local" {
		wrong.add("zone", "invalid_format", "it is not a time zone, as America/Mexico_City")
	}
	plan.Places = slices.Compact(slices.Sorted(slices.Values(plan.Places)))
	if len(plan.Places) == 0 {
		wrong.add("places", "required", "it needs a place")
	} else if len(plan.Places) > maxPlaces {
		wrong.add("places", "too_many", fmt.Sprintf("a backup accepts at most %d places", maxPlaces))
	}
	for _, id := range plan.Places {
		place, err := s.Store.BackupPlace(ctx, id)
		if errors.Is(err, store.ErrNotFound) || err == nil && place.Server != 0 && place.Server != s.Server {
			wrong.add("places", "not_found", "there is no such place for this server")
			break
		}
		if err != nil {
			return err
		}
	}
	var patterns []string
	for _, pattern := range plan.Exclude {
		if pattern = strings.TrimSpace(pattern); pattern == "" {
			continue
		}
		// rsync read these ones as other rules, in v1.0.0.
		if !printable(pattern, maxPattern) || strings.HasPrefix(pattern, "!") || strings.HasPrefix(pattern, "+ ") || strings.HasPrefix(pattern, "- ") {
			wrong.add("exclude", "invalid_format", "it is a name or a pattern, as *.log or cache/")
			break
		}
		patterns = append(patterns, pattern)
	}
	if plan.Exclude = patterns; len(patterns) > maxExclude {
		wrong.add("exclude", "too_many", fmt.Sprintf("a backup accepts at most %d patterns", maxExclude))
	}
	return wrong.err()
}

// DeletePlan forgets a backup. Its copies stay where they are, and in the
// history.
func (s *Service) DeletePlan(ctx context.Context, id int64, access bool) error {
	plan, err := s.plan(ctx, id)
	if err != nil {
		return err
	}
	if plan.HostAccess && !access {
		return refused(plan.Name)
	}
	pending, err := s.Store.UnfinishedBackups(ctx, s.Server)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(pending, func(r store.BackupRun) bool { return r.Plan == id }) {
		return spec.Conflict("backup.running", "this backup is running: cancel it first")
	}
	err = s.Store.DeleteBackupPlan(ctx, s.Server, id)
	if errors.Is(err, store.ErrNotFound) {
		return noPlan()
	}
	return err
}

// Start runs a backup now.
func (s *Service) Start(ctx context.Context, id int64, by string, access bool) ([]store.BackupRun, error) {
	plan, err := s.plan(ctx, id)
	if err != nil {
		return nil, err
	}
	if plan.HostAccess && !access {
		return nil, refused(plan.Name)
	}
	if moved, err := s.Moved(ctx); err != nil {
		return nil, s.Explain(err)
	} else if moved {
		return nil, spec.Conflict("backup.moved", "the server is not the one of the last copies: say first that it has its data")
	}
	return s.add(ctx, plan, "person", by)
}

// --- What a backup has ---

// chosen is what a copy is going to have.
type chosen struct {
	volumes []Volume
	stacks  []stack
	panel   bool
	whole   bool
}

func (c chosen) names() []string {
	var out []string
	for _, v := range c.volumes {
		out = append(out, v.Name)
	}
	return out
}

func (c chosen) protected() []string {
	var out []string
	for _, v := range c.volumes {
		if v.Access {
			out = append(out, v.Name)
		}
	}
	return out
}

func (c chosen) access() bool { return c.panel || c.whole || len(c.protected()) > 0 }

// choose finds out what a plan copies now.
func (s *Service) choose(ctx context.Context, plan store.BackupPlan) (chosen, error) {
	if plan.Kind == kindPanel {
		return chosen{panel: true}, nil
	}
	volumes, err := s.Engine.Volumes(ctx)
	if err != nil {
		return chosen{}, err
	}
	var picked []docker.Volume
	out := chosen{whole: plan.Kind == kindServer}
	switch plan.Kind {
	case kindVolumes:
		for _, name := range plan.Volumes {
			at := slices.IndexFunc(volumes, func(v docker.Volume) bool { return v.Name == name })
			if at < 0 {
				return chosen{}, problem(problemNoVolume, name)
			}
			if volumes[at].Internal {
				return chosen{}, problem(problemAccess, name+" is of the panel")
			}
			picked = append(picked, volumes[at])
		}
	case kindStack:
		containers, err := s.Engine.Containers(ctx)
		if err != nil {
			return chosen{}, err
		}
		var names []string
		for _, c := range containers {
			if c.Project == plan.Stack {
				names = append(names, c.Name)
			}
		}
		managed, err := s.Stacks.Manages(ctx, plan.Stack)
		if err != nil {
			return chosen{}, err
		}
		if !managed && len(names) == 0 {
			return chosen{}, problem(problemNoStack, plan.Stack)
		}
		for _, v := range volumes {
			if !v.Internal && (v.Project == plan.Stack || slices.ContainsFunc(v.UsedBy, func(name string) bool { return slices.Contains(names, name) })) {
				picked = append(picked, v)
			}
		}
		if managed {
			if out.stacks, err = s.texts(ctx, plan.Stack); err != nil {
				return chosen{}, err
			}
		}
	case kindServer:
		for _, v := range volumes {
			// One without a name that nobody uses is what a container left.
			if !v.Internal && (!v.Anonymous || len(v.UsedBy) > 0) {
				picked = append(picked, v)
			}
		}
		list, err := s.Stacks.List(ctx)
		if err != nil {
			return chosen{}, err
		}
		for _, summary := range list {
			if !summary.Managed {
				continue
			}
			texts, err := s.texts(ctx, summary.Name)
			if err != nil {
				return chosen{}, err
			}
			out.stacks = append(out.stacks, texts...)
		}
	}
	for _, v := range picked {
		out.volumes = append(out.volumes, Volume{Name: v.Name, Labels: composeLabels(v.Labels)})
	}
	access, err := s.Engine.VolumeAccess(ctx, out.names())
	if err != nil {
		return chosen{}, err
	}
	for i := range out.volumes {
		out.volumes[i].Access = len(access[out.volumes[i].Name]) > 0
	}
	return out, nil
}

// texts returns the text of a stack that works, or the last one when none did.
func (s *Service) texts(ctx context.Context, name string) ([]stack, error) {
	texts, err := s.Stacks.Texts(ctx, name)
	if err != nil {
		return nil, err
	}
	text := texts.Last
	if texts.Deployed != nil {
		text = *texts.Deployed
	}
	out := stack{Name: name, File: text.File, Variables: text.Variables}
	stored, err := s.Store.Stack(ctx, s.Server, name)
	if err != nil {
		return nil, err
	}
	repository, err := s.Store.StackRepository(ctx, stored.ID)
	if err == nil {
		out.Repository = cmp.Or(repository.Repository, "git")
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return []stack{out}, nil
}
