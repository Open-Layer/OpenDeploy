package backups

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// RestoreRequest is what somebody wants back of a copy.
type RestoreRequest struct {
	Targets []Target
	// Stack is the one to create again, or empty.
	Stack string
	By    string
	// Access says that whoever asks has access to the server, and StackAccess that
	// the stack of a copy that somebody found in a place can have it too.
	Access      bool
	StackAccess bool
}

// Restore starts to bring a copy back.
func (s *Service) Restore(ctx context.Context, id int64, request RestoreRequest) (store.BackupRun, error) {
	run, err := s.Run(ctx, id)
	if err != nil {
		return store.BackupRun{}, err
	}
	switch {
	case run.Action != "copy" || run.State != store.BackupDone || !run.Kept || run.Place == 0:
		return store.BackupRun{}, spec.Conflict("backup.no_copy", "its place does not have a complete copy of it")
	case run.Kind == kindPanel:
		return store.BackupRun{}, spec.Conflict("backup.by_hand", "the copy of the panel is restored by hand, with the panel stopped")
	case len(request.Targets) == 0 && request.Stack == "":
		return store.BackupRun{}, spec.Invalid("volumes", "required", "it needs a volume or a stack")
	}
	if run.Origin == "search" && !request.Access {
		return store.BackupRun{}, refused(run.PlanName)
	}
	if err := s.checkTargets(ctx, run, request); err != nil {
		return store.BackupRun{}, err
	}
	if request.Stack != "" {
		if slices.Contains(run.Content.FromGit, request.Stack) {
			return store.BackupRun{}, spec.Conflict("backup.stack_from_git", "the code of the stack is in Git: create it again from its repository")
		}
		if !slices.Contains(run.Content.Stacks, request.Stack) {
			return store.BackupRun{}, spec.Invalid("stack", "not_found", "the copy does not have this stack")
		}
		managed, err := s.Stacks.Manages(ctx, request.Stack)
		if err != nil {
			return store.BackupRun{}, err
		}
		if managed {
			return store.BackupRun{}, spec.Conflict("stack.name_taken", "the panel has another stack with this name")
		}
	}
	out, err := s.Store.AddBackupRun(ctx, store.BackupRun{
		Server: s.Server, Action: "restore", Source: run.ID, Plan: run.Plan, Place: run.Place, PlanName: run.PlanName, PlaceName: run.PlaceName, Folder: run.Folder, Stamp: run.Stamp,
		Kind: run.Kind, Origin: "person", User: request.By, State: store.BackupWaiting, HostAccess: request.Access, CreatedAt: s.Now(),
		Content: Content{Targets: request.Targets, Stack: request.Stack, StackAccess: request.StackAccess && request.Access && request.Stack != ""}.text(),
	})
	if err == nil {
		s.notice()
	}
	return out, err
}

// checkTargets checks the volumes that somebody wants back.
func (s *Service) checkTargets(ctx context.Context, run Run, request RestoreRequest) error {
	volumes, err := s.Engine.Volumes(ctx)
	if err != nil {
		return s.Explain(err)
	}
	var names []string
	for _, t := range request.Targets {
		at := slices.IndexFunc(run.Content.Volumes, func(v Volume) bool { return v.Name == t.Volume })
		if at < 0 {
			return spec.Invalid("volumes", "not_found", t.Volume)
		}
		if run.Content.Volumes[at].Access && !request.Access {
			return refused(t.Volume)
		}
		if !volumePattern.MatchString(t.name()) {
			return spec.Invalid("volumes", "invalid_format", t.name())
		}
		if slices.Contains(names, t.name()) {
			return spec.Invalid("volumes", "repeated", t.name())
		}
		if slices.ContainsFunc(volumes, func(v docker.Volume) bool { return v.Name == t.name() && v.Internal }) {
			return spec.Conflict("backup.of_the_panel", "the volume "+t.name()+" is of the panel")
		}
		names = append(names, t.name())
	}
	access, err := s.Engine.VolumeAccess(ctx, names)
	if err != nil {
		return s.Explain(err)
	}
	for _, name := range names {
		if len(access[name]) > 0 && !request.Access {
			return refused(name)
		}
	}
	return nil
}

// restore brings a copy back.
func (s *Service) restore(ctx context.Context, run *store.BackupRun) error {
	want := contentOf(*run)
	source, err := s.Store.BackupRun(ctx, s.Server, run.Source)
	if errors.Is(err, store.ErrNotFound) || err == nil && !source.Kept {
		return problem(problemGone, "")
	}
	if err != nil {
		return err
	}
	have := contentOf(source)
	place, err := s.openPlace(ctx, run.Place)
	if err != nil {
		return err
	}
	way, err := s.open(ctx, place, errand{owners: len(want.Targets) > 0, volumes: len(want.Targets) > 0}, run.HostAccess)
	if err != nil {
		return err
	}
	defer way.close()
	text, err := way.manifest(ctx, run.Folder, run.Stamp)
	if err != nil {
		return err
	}
	sum := sumOf(text)
	if have.Sum != "" && have.Sum != sum {
		return problem(problemChanged, "")
	}
	m, err := readManifest(text)
	if err != nil {
		return err
	}
	if len(want.Targets) > 0 {
		if err := s.bring(ctx, run, way, want, m, sum); err != nil {
			return err
		}
	}
	if want.Stack == "" {
		return nil
	}
	way.close()
	s.report(Progress{Phase: phaseDeploying, Percent: -1})
	// Whoever writes in the place could have changed the stack of a copy that the
	// panel did not make.
	return s.deploy(ctx, run, m, want.Stack, run.HostAccess && (source.Origin != "search" || want.StackAccess))
}

// wanted is a volume that comes back.
type wanted struct {
	Target
	// had is what the copy says of it, and need its container.
	had  Volume
	need docker.CopierSpec
}

// bring writes the volumes of a copy. sum is the one of its file.
func (s *Service) bring(ctx context.Context, run *store.BackupRun, way *opened, want Content, m manifest, sum string) error {
	var (
		names []string
		left  []wanted
		sizes []int64
	)
	for _, t := range want.Targets {
		w := wanted{Target: t, need: docker.CopierSpec{Volume: t.name(), Write: true, Create: true}}
		at := slices.IndexFunc(m.Volumes, func(v Volume) bool { return v.Name == t.Volume })
		if at < 0 {
			return problem(problemNoVolume, t.Volume)
		}
		if w.had = m.Volumes[at]; t.name() == t.Volume {
			// It is again of its stack.
			w.need.Labels = w.had.Labels
		}
		names, left, sizes = append(names, t.name()), append(left, w), append(sizes, w.had.Size)
		// What cannot work fails before the applications stop.
		if err := way.with(ctx, w.need, func(docker.Copier) error { return nil }); err != nil {
			return err
		}
	}
	whole := newMeter(sizes, func(done int64, percent int) { s.report(Progress{Phase: phaseRestoring, Done: done, Percent: percent}) })
	open := func() (io.ReadCloser, error) {
		return way.archive(ctx, run.Folder, run.Stamp, func(done int64, percent int) { s.report(Progress{Phase: phaseSending, Done: done, Percent: percent}) })
	}
	var archive io.ReadCloser
	if m.Version > 1 {
		// Bringing it can take long, and the applications do not have to wait.
		var err error
		if archive, err = open(); err != nil {
			return err
		}
	}
	defer func() {
		if archive != nil {
			_ = archive.Close()
		}
	}()
	ids, err := s.stop(ctx, run, names)
	if err != nil {
		return err
	}
	// From now on, a volume can have only a part of the copy. If something
	// fails, its application stays stopped, because it could damage what is
	// there, and the volume is not copied.
	want.Incomplete = true
	run.Content, run.Stopped = want.text(), nil
	if err := s.Store.StartRestoring(ctx, *run, names); err != nil {
		want.Incomplete = false
		run.Content, run.Stopped = want.text(), ids
		s.start(ctx, run, ids)
		return err
	}
	if m.Version == 1 {
		err = s.fromFiles(ctx, run, way, left, sum, whole)
	} else {
		for left, err = s.fromArchive(ctx, run, way, archive, left, whole); err == nil && len(left) > 0; left, err = s.fromArchive(ctx, run, way, archive, left, whole) {
			// The same volume comes back with two names, and the archive has it once.
			_ = archive.Close()
			if archive, err = open(); err != nil {
				break
			}
		}
	}
	if err != nil {
		return err
	}
	want.Incomplete = false
	run.Content, run.Stopped = want.text(), ids
	s.save(ctx, run)
	s.start(ctx, run, ids)
	return nil
}

// fromArchive writes some volumes, in the order that the archive has them. It
// returns the ones that are left at the end of the archive.
func (s *Service) fromArchive(ctx context.Context, run *store.BackupRun, way *opened, archive io.Reader, left []wanted, whole *meter) ([]wanted, error) {
	moved, before := &counter{from: archive}, len(left)
	defer func() { run.Sent += moved.n }()
	from, err := newUnpacker(moved)
	if err != nil {
		return left, err
	}
	for len(left) > 0 {
		name, err := from.volume()
		if err != nil {
			return left, err
		}
		if name == "" {
			if len(left) == before {
				err = problem(problemChanged, "the archive does not have the volume "+left[0].Volume)
			}
			return left, err
		}
		at := slices.IndexFunc(left, func(w wanted) bool { return w.Volume == name })
		if at < 0 {
			if err := from.each(func(*tar.Header, io.Reader) error { return nil }); err != nil {
				return left, err
			}
			continue
		}
		w := left[at]
		progress := whole.part(w.had.Size)
		progress(0, -1)
		err = way.with(ctx, w.need, func(worker docker.Copier) error {
			if err := empty(ctx, worker); err != nil {
				return err
			}
			size, sum, err := from.write(ctx, worker, w.had.Size, progress)
			if run.Size += size; err == nil && sum != w.had.Sum {
				err = problem(problemChanged, "the archive has something else for the volume "+w.Volume)
			}
			return err
		})
		if err != nil {
			return left, err
		}
		if err := s.Store.EndRestoring(ctx, s.Server, w.name()); err != nil {
			return left, err
		}
		left = slices.Delete(left, at, at+1)
	}
	return left, nil
}

// fromFiles writes the volumes of a copy of v1.0.0, which does not have one
// archive. sum is the one of its file.
func (s *Service) fromFiles(ctx context.Context, run *store.BackupRun, way *opened, left []wanted, sum string, whole *meter) error {
	for _, w := range left {
		progress := whole.part(0)
		progress(0, -1)
		content, err := way.old(ctx, run.Folder, run.Stamp, w.Volume, progress)
		if err != nil {
			return err
		}
		moved := &counter{from: content, each: func(n int64) { progress(n, -1) }}
		err = way.with(ctx, w.need, func(worker docker.Copier) error {
			if err := empty(ctx, worker); err != nil {
				return err
			}
			if err := extract(ctx, worker, moved); err != nil {
				return err
			}
			// The sum of an archive is after its end.
			_, err := io.Copy(io.Discard, moved)
			return err
		})
		_ = content.Close()
		run.Size, run.Sent = run.Size+moved.n, run.Sent+moved.n
		if err != nil {
			return err
		}
		// Another panel can write over a mirror in the middle.
		text, err := way.manifest(ctx, run.Folder, run.Stamp)
		if err != nil {
			return err
		}
		if sumOf(text) != sum {
			return problem(problemChanged, "")
		}
		if err := s.Store.EndRestoring(ctx, s.Server, w.name()); err != nil {
			return err
		}
	}
	return nil
}

// deploy creates the stack of a copy again.
func (s *Service) deploy(ctx context.Context, run *store.BackupRun, m manifest, name string, access bool) error {
	at := slices.IndexFunc(m.Stacks, func(other stack) bool { return other.Name == name })
	if at < 0 {
		return problem(problemNoStack, name)
	}
	text := m.Stacks[at]
	err := s.Stacks.Deploy(ctx, stacks.Request{
		Source: stacks.Source{Name: name, File: text.File, Variables: text.Variables}, New: true, By: run.User,
	}, docker.ChangeOptions{AllowHostAccess: access})
	var known *spec.Error
	if errors.As(err, &known) {
		detail := known.Code + ": " + known.Detail
		for _, field := range known.Fields {
			detail += "\n" + strings.TrimSpace(field.Field+" "+field.Detail)
		}
		return problem(stackProblem(known.Code), detail)
	}
	if err != nil {
		return err
	}
	var last stacks.Deployment
	if err := s.Stacks.Follow(ctx, name, func(d stacks.Deployment) error { last = d; return nil }); err != nil {
		return err
	}
	if last.State != store.StackDeployed {
		code, detail := problemStack, last.State
		if last.Problem != nil {
			code = stackProblem(last.Problem.Code)
			detail = strings.TrimSpace(last.Problem.Field + " " + last.Problem.Code + " " + last.Problem.Detail)
		}
		return problem(code, detail)
	}
	return nil
}

// stackProblem says why a stack was not created, from the code of the error.
func stackProblem(code string) string {
	if code == "container.host_access" {
		return problemStackAccess
	}
	return problemStack
}
