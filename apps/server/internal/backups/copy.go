package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sort"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func sumOf(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// content is what the panel remembers of a copy.
func (m manifest) content(text []byte) Content {
	out := Content{Volumes: m.Volumes, Panel: m.Panel, Sum: sumOf(text)}
	for _, stack := range m.Stacks {
		if stack.Repository != "" {
			out.FromGit = append(out.FromGit, stack.Name)
		} else {
			out.Stacks = append(out.Stacks, stack.Name)
		}
	}
	return out
}

// copy makes the copy of a plan in one place.
func (s *Service) copy(ctx context.Context, run *store.BackupRun) error {
	plan, err := s.Store.BackupPlan(ctx, s.Server, run.Plan)
	if err != nil {
		return err
	}
	place, err := s.openPlace(ctx, run.Place)
	if err != nil {
		return err
	}
	what, err := s.choose(ctx, plan)
	if err != nil {
		return err
	}
	if what.access() && !plan.HostAccess {
		names := what.protected()
		return problem(problemAccess, names[0])
	}
	older, err := s.Store.KeptBackups(ctx, s.Server, run.Place, run.Folder)
	if err != nil {
		return err
	}
	if err := s.safe(ctx, what, older); err != nil {
		return err
	}
	server, err := s.Store.Server(ctx, s.Server)
	if err != nil {
		return err
	}
	var m manifest
	describe := func(size int64) ([]byte, error) {
		m = manifest{Version: version, Name: plan.Name, Kind: plan.Kind, Server: server.Name, Created: run.CreatedAt, Size: size, Volumes: what.volumes, Stacks: what.stacks, Panel: what.panel}
		text, err := json.MarshalIndent(m, "", "  ")
		if err == nil && len(text) > maxManifest {
			err = problem(problemOther, "the files of the stacks are too large for one copy")
		}
		return text, err
	}
	if _, err := describe(0); err != nil {
		return err
	}
	way, err := s.open(ctx, place, errand{writes: true, volumes: len(what.volumes) > 0}, plan.HostAccess)
	if err != nil {
		return err
	}
	defer way.close()

	work := send{folder: run.Folder, stamp: run.Stamp}
	sizes := make([]int64, len(what.volumes))
	if len(what.volumes) > 0 {
		// Without the sizes, the copy works the same.
		known, err := s.Engine.VolumeSizes(ctx)
		if err != nil {
			s.Log.Warn("could not measure the volumes of a backup", "run", run.ID, "problem", problemOf(err).Code)
		}
		for i := range what.volumes {
			sizes[i] = known[what.volumes[i].Name]
			what.volumes[i].Size = sizes[i]
			work.expected += sizes[i]
		}
	}
	if run.Stamp != latest {
		// What does not end well has to go away some day.
		run.Kept = true
		s.save(ctx, run)
	}
	var text []byte
	run.Sent, err = way.store(ctx, work, func(out io.Writer) ([]byte, error) {
		phase := phaseCopying
		if plan.Stop && len(what.volumes) > 0 {
			ids, err := s.stop(ctx, run, what.names())
			if err != nil {
				return nil, err
			}
			defer s.start(ctx, run, ids)
			phase = phaseStopped
		}
		whole := newMeter(sizes, func(done int64, percent int) { s.report(Progress{Phase: phase, Done: done, Percent: percent}) })
		var err error
		text, err = s.pack(ctx, way, &what, plan.Exclude, describe, out, whole)
		return text, err
	}, func(done int64, percent int) { s.report(Progress{Phase: phaseSending, Done: done, Percent: percent}) })
	run.Size = m.Size
	if err != nil {
		return err
	}
	s.report(Progress{Phase: phaseFinishing, Percent: -1})
	run.Content, run.HostAccess, run.Kept = m.content(text).text(), what.access(), true
	older = slices.DeleteFunc(older, func(other store.BackupRun) bool {
		if other.Stamp == run.Stamp {
			// This copy took its place.
			other.Kept = false
			s.save(ctx, &other)
		}
		return !other.Kept
	})
	// From here on the copy is good, whatever happens.
	if err := s.prune(ctx, way, *run, older, plan); err != nil && run.Problem == "" {
		known := problemOf(err)
		run.Problem, run.Detail = problemPrune, known.Detail
	}
	return nil
}

// safe fails when a copy would take the place of good ones with something that
// is not what they have.
func (s *Service) safe(ctx context.Context, what chosen, older []store.BackupRun) error {
	if moved, err := s.Moved(ctx); err != nil {
		return err
	} else if moved {
		return problem(problemMoved, "")
	}
	half, err := s.Store.HalfRestored(ctx, s.Server)
	if err != nil {
		return err
	}
	names := what.names()
	for _, name := range names {
		if slices.Contains(half, name) {
			return problem(problemHalf, name)
		}
	}
	at := slices.IndexFunc(older, func(r store.BackupRun) bool { return r.State == store.BackupDone })
	if at < 0 {
		return nil
	}
	had := contentOf(older[at]).Volumes
	if len(had) > 0 && !slices.ContainsFunc(had, func(v Volume) bool { return slices.Contains(names, v.Name) }) {
		return problem(problemReplaced, had[0].Name)
	}
	return nil
}

// openPlace opens a place for a run, where nobody waits for the answer.
func (s *Service) openPlace(ctx context.Context, id int64) (target, error) {
	if id == 0 {
		return target{}, problem(problemNoPlace, "")
	}
	place, err := s.Places.open(ctx, id)
	var known *spec.Error
	if errors.As(err, &known) {
		if known.Code == "backup.secret_lost" {
			return target{}, problem(problemSecret, "")
		}
		return target{}, problem(problemNoPlace, "")
	}
	return place, err
}

// meter turns how each part goes into how the whole goes.
type meter struct {
	report reporter
	// total and before are sizes. A part without one counts as the others.
	total, before, now int64
	done, last         int64
}

func newMeter(sizes []int64, report reporter) *meter {
	m := &meter{report: report}
	for _, size := range sizes {
		m.total += size + 1
	}
	return m
}

// part starts the next one, which has that size.
func (m *meter) part(size int64) reporter {
	m.before, m.done = m.before+m.now, m.done+m.last
	m.now, m.last = size+1, 0
	return func(done int64, percent int) {
		m.last = done
		if percent >= 0 {
			percent = int((m.before*100 + m.now*int64(percent)) / m.total)
		}
		m.report(m.done+done, percent)
	}
}

func (s *Service) phase(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.progress.Phase = name
}

// stop stops the containers that use some volumes. The database knows them
// first, so they start again also when the panel does not get to it.
func (s *Service) stop(ctx context.Context, run *store.BackupRun, volumes []string) ([]string, error) {
	ids, err := s.Engine.VolumeUsers(ctx, volumes)
	if errors.Is(err, docker.ErrConflict) {
		return nil, problem(problemStops, docker.Message(err))
	}
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	run.Stopped = ids
	if err := s.Store.UpdateBackupRun(ctx, *run); err != nil {
		return nil, err
	}
	s.phase(phaseStopped)
	if err := s.Engine.StopUsers(ctx, ids); err != nil {
		s.start(ctx, run, ids)
		return nil, problem(problemStops, docker.Message(err))
	}
	return ids, nil
}

// start starts them again, also when the run was canceled.
func (s *Service) start(ctx context.Context, run *store.BackupRun, ids []string) {
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanTime)
	defer cancel()
	err := s.Engine.StartUsers(ctx, ids)
	if errors.Is(err, docker.ErrUnavailable) {
		// The database still has them: the panel tries again until it can.
		s.left.Store(true)
		return
	}
	if err != nil {
		run.Problem, run.Detail = problemStart, problem(problemStart, docker.Message(err)).Detail
		// What Docker says can have values of the containers.
		s.Log.Error("some containers that a backup stopped do not start", "run", run.ID)
	}
	run.Stopped = nil
	s.save(ctx, run)
}

// prune deletes the copies that the plan does not keep, and the ones that did
// not end.
func (s *Service) prune(ctx context.Context, way *opened, run store.BackupRun, older []store.BackupRun, plan store.BackupPlan) error {
	keep := plan.Keep - 1
	if plan.Mode == modeMirror {
		keep = 0
	}
	sort.SliceStable(older, func(i, j int) bool { return older[i].CreatedAt.After(older[j].CreatedAt) })
	var (
		old    []store.BackupRun
		stamps []string
	)
	for _, other := range older {
		if other.State == store.BackupDone && keep > 0 {
			keep--
			continue
		}
		old, stamps = append(old, other), append(stamps, other.Stamp)
	}
	if len(stamps) == 0 {
		return nil
	}
	if err := way.remove(ctx, run.Folder, stamps); err != nil {
		return err
	}
	for i := range old {
		old[i].Kept = false
		s.save(ctx, &old[i])
	}
	return nil
}
