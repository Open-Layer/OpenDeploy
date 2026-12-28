package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// databaseName is the name of the database in a copy of the panel.
const databaseName = "opendeploy.db"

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
	describe := func() (manifest, []byte, error) {
		m := manifest{Version: version, Name: plan.Name, Kind: plan.Kind, Server: server.Name, Created: run.CreatedAt, Size: run.Size, Volumes: what.volumes, Stacks: what.stacks, Panel: what.panel}
		text, err := json.MarshalIndent(m, "", "  ")
		if err == nil && len(text) > maxManifest {
			err = problem(problemOther, "the files of the stacks are too large for one copy")
		}
		return m, text, err
	}
	if _, _, err := describe(); err != nil {
		return err
	}
	way, err := s.open(ctx, place, errand{writes: true, panel: what.panel, volumes: len(what.volumes) > 0}, plan.HostAccess)
	if err != nil {
		return err
	}
	defer way.close()

	work := send{folder: run.Folder, stamp: run.Stamp, mirror: run.Stamp == latest, exclude: plan.Exclude, bandwidth: plan.Bandwidth, compress: plan.Compress}
	if what.panel {
		if err := s.putPanel(ctx, way.desk); err != nil {
			return err
		}
		work.parts = []part{{path: kindPanel}}
	}
	sizes := map[string]int64{}
	if len(what.volumes) > 1 || len(what.volumes) == 1 && place.Kind == KindS3 {
		// Without the sizes, the copy works the same.
		if sizes, err = s.Engine.VolumeSizes(ctx); err != nil {
			s.Log.Warn("could not measure the volumes of a backup", "run", run.ID, "problem", problemOf(err).Code)
		}
	}
	for _, name := range what.names() {
		p := volumePart(name)
		p.size = sizes[name]
		work.parts = append(work.parts, p)
	}
	for i, other := range older {
		if other.Stamp == run.Stamp {
			// This copy writes over it.
			older[i].Kept = false
			s.save(ctx, &older[i])
		} else if work.previous == "" && other.State == store.BackupDone && other.Stamp != latest {
			work.previous = other.Stamp
		}
	}
	older = slices.DeleteFunc(older, func(r store.BackupRun) bool { return !r.Kept })
	run.Kept = true
	s.save(ctx, run)

	if err := way.begin(ctx, work); err != nil {
		return err
	}
	if err := s.send(ctx, run, way, work, plan.Stop, what); err != nil {
		return err
	}
	s.report(Progress{Phase: phaseFinishing, Percent: -1})
	m, text, err := describe()
	if err != nil {
		return err
	}
	if err := way.finish(ctx, work, text); err != nil {
		return err
	}
	run.Content, run.HostAccess = m.content(text).text(), what.access()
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

// send copies the data. With stop, the applications only stop for the last
// part: rsync copies everything before, and then what changed.
func (s *Service) send(ctx context.Context, run *store.BackupRun, way *opened, work send, stop bool, what chosen) error {
	stop = stop && len(what.volumes) > 0
	var before int64
	pass := func(phase string) error {
		done, err := way.sendAll(ctx, work, func(done int64, percent int) { s.report(Progress{Phase: phase, Done: done, Percent: percent}) })
		run.Size, run.Sent = done.size, done.moved+before
		return err
	}
	if !stop || way.repeats() {
		if err := pass(phaseCopying); err != nil || !stop {
			return err
		}
		before = run.Sent
	}
	ids, err := s.stop(ctx, run, what.names())
	if err != nil {
		return err
	}
	defer s.start(ctx, run, ids)
	return pass(phaseStopped)
}

// sendAll copies every part, one after the other.
func (o *opened) sendAll(ctx context.Context, work send, report reporter) (sent, error) {
	var out sent
	whole := newMeter(work.parts, report)
	for _, p := range work.parts {
		one := func(from docker.Copier, folder string) error {
			done, err := o.send(ctx, work, p, from, folder, whole.part(p))
			out.size, out.moved = out.size+done.size, out.moved+done.moved
			return err
		}
		var err error
		if name, found := strings.CutPrefix(p.path, volumesFolder+"/"); found {
			err = o.with(ctx, docker.CopierSpec{Volume: name}, func(worker docker.Copier) error { return one(worker, docker.CopierVolume) })
		} else {
			err = one(o.desk, panelFolder)
		}
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// meter turns how each part goes into how the whole goes.
type meter struct {
	report reporter
	// total and before are sizes. A part without one counts as the others.
	total, before, now int64
	done, last         int64
}

func newMeter(parts []part, report reporter) *meter {
	m := &meter{report: report}
	for _, p := range parts {
		m.total += p.size + 1
	}
	return m
}

func (m *meter) part(p part) reporter {
	m.before, m.done = m.before+m.now, m.done+m.last
	m.now, m.last = p.size+1, 0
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

// putPanel writes the files of the panel in the container of the copy.
func (s *Service) putPanel(ctx context.Context, copier docker.Copier) error {
	if s.Panel == nil {
		return problem(problemNoData, "the panel is not on this server")
	}
	folder, err := os.MkdirTemp(s.Panel.Folder, "backup-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	database := filepath.Join(folder, databaseName)
	if err := s.Store.Snapshot(ctx, database); err != nil {
		return err
	}
	put := func(name, from string) error {
		file, err := os.Open(from)
		if errors.Is(err, os.ErrNotExist) && name != databaseName {
			return nil
		}
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		return copier.Put(ctx, panelFolder+"/"+name, file, info.Size())
	}
	if err := put(databaseName, database); err != nil {
		return err
	}
	files := maps.Clone(s.Panel.Files)
	if files == nil {
		files = map[string]string{}
	}
	for name, folder := range s.Panel.Folders {
		err := filepath.WalkDir(folder, func(from string, entry fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil || !entry.Type().IsRegular() {
				return err
			}
			inside, err := filepath.Rel(folder, from)
			files[path.Join(name, filepath.ToSlash(inside))] = from
			return err
		})
		if err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := put(name, files[name]); err != nil {
			return err
		}
	}
	return nil
}

// CleanPanel deletes what a copy of the panel that did not end left in the
// disk.
func CleanPanel(folder string) error {
	found, err := filepath.Glob(filepath.Join(folder, "backup-*"))
	for _, name := range found {
		err = errors.Join(err, os.RemoveAll(name))
	}
	return err
}
