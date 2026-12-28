package backups

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/internal/store"
)

// RestoreRequest is what somebody wants back of a copy.
type RestoreRequest struct {
	Targets []Target
	// Stack is the one to create again, or empty.
	Stack string
	By    string
	// Access says that whoever asks has access to the server.
	Access bool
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
		Kind: run.Kind, Origin: "person", Username: request.By, State: store.BackupWaiting, HostAccess: request.Access, CreatedAt: s.Now(),
		Content: Content{Targets: request.Targets, Stack: request.Stack}.text(),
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
	need := docker.CopierSpec{Write: true, Create: map[string]map[string]string{}}
	var names []string
	for _, t := range want.Targets {
		names = append(names, t.name())
		need.Create[t.name()] = nil
		if at := slices.IndexFunc(have.Volumes, func(v Volume) bool { return v.Name == t.name() }); at >= 0 && t.name() == t.Volume {
			// It is again of its stack.
			need.Create[t.name()] = have.Volumes[at].Labels
		}
	}
	need.Volumes = names
	way, err := s.open(ctx, place, need, run.HostAccess)
	if err != nil {
		return err
	}
	defer way.close()
	text, err := way.manifest(ctx, run.Folder, run.Stamp)
	if err != nil {
		return err
	}
	if have.Sum != "" && have.Sum != sumOf(text) {
		return problem(problemChanged, "")
	}
	m, err := readManifest(text)
	if err != nil {
		return err
	}
	if len(want.Targets) > 0 {
		if err := s.bring(ctx, run, way, want, names); err != nil {
			return err
		}
	}
	if want.Stack == "" {
		return nil
	}
	way.close()
	s.report(Progress{Phase: phaseDeploying, Percent: -1})
	return s.deploy(ctx, run, m, want.Stack)
}

// bring writes the volumes of a copy.
func (s *Service) bring(ctx context.Context, run *store.BackupRun, way opened, want Content, names []string) error {
	ids, err := s.stop(ctx, run, names)
	if err != nil {
		return err
	}
	// From now on, a volume can have only a part of the copy. If something
	// fails, its application stays stopped: it could damage what is there.
	run.Stopped = nil
	if err := s.Store.UpdateBackupRun(ctx, *run); err != nil {
		run.Stopped = ids
		s.start(ctx, run, ids)
		return err
	}
	for _, t := range want.Targets {
		progress := func(done int64, percent int) {
			s.report(Progress{Phase: phaseRestoring, Done: run.Size + done, Percent: percent})
		}
		progress(0, -1)
		done, err := way.fetch(ctx, run.Folder, run.Stamp, item{path: "volumes/" + t.Volume}, docker.CopierVolumes+"/"+t.name(), progress)
		run.Size, run.Sent = run.Size+done.size, run.Sent+done.moved
		if err != nil {
			want.Incomplete = true
			run.Content = want.text()
			return err
		}
	}
	s.start(ctx, run, ids)
	return nil
}

// deploy creates the stack of a copy again.
func (s *Service) deploy(ctx context.Context, run *store.BackupRun, m manifest, name string) error {
	at := slices.IndexFunc(m.Stacks, func(other stack) bool { return other.Name == name })
	if at < 0 {
		return problem(problemNoStack, name)
	}
	text := m.Stacks[at]
	err := s.Stacks.Deploy(ctx, stacks.Request{
		Source: stacks.Source{Name: name, File: text.File, Variables: text.Variables}, New: true, By: run.Username,
	}, docker.ChangeOptions{AllowHostAccess: run.HostAccess})
	var known *spec.Error
	if errors.As(err, &known) {
		detail := known.Code + ": " + known.Detail
		for _, field := range known.Fields {
			detail += "\n" + strings.TrimSpace(field.Field+" "+field.Detail)
		}
		return problem(problemStack, detail)
	}
	if err != nil {
		return err
	}
	var last stacks.Deployment
	if err := s.Stacks.Follow(ctx, name, func(d stacks.Deployment) error { last = d; return nil }); err != nil {
		return err
	}
	if last.State != store.StackDeployed {
		detail := last.State
		if last.Problem != nil {
			detail = strings.TrimSpace(last.Problem.Field + " " + last.Problem.Code + " " + last.Problem.Detail)
		}
		return problem(problemStack, detail)
	}
	return nil
}
