// Package backups copies the data of the applications of a server to other
// places, and brings it back. Each copy is one archive: tar reads each volume in
// a container that exists while the copy runs, and the panel puts them together.
// rsync takes the archive to its place, in another container, and the panel
// itself sends the ones of the storages that speak S3.
//
// See docs/adr/0014-backups.md and docs/adr/0028-one-file-backups.md.
package backups

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// look is how often the panel looks whether a backup has to run, and
	// whether it can start what a copy left stopped.
	look = 30 * time.Second
	// longest is how much a copy can take.
	longest = 48 * time.Hour
	// cleanTime is what it has to leave things as they were.
	cleanTime = 5 * time.Minute
	// history is how many runs a server keeps, besides the ones with a copy.
	history = 200
	// shown is how many of them a person sees.
	shown = 500
)

// Stacks is what the copies need of the stacks of a server.
type Stacks interface {
	List(ctx context.Context) ([]stacks.Summary, error)
	Texts(ctx context.Context, name string) (store.StackTexts, error)
	Manages(ctx context.Context, name string) (bool, error)
	Deploy(ctx context.Context, request stacks.Request, options docker.ChangeOptions) error
	Follow(ctx context.Context, name string, send func(stacks.Deployment) error) error
}

// PanelFiles are the ones of the panel itself, for its copy. The key opens the
// credentials that the database has.
type PanelFiles struct {
	// Folder is where the panel can write a copy of its database for a moment.
	Folder string
	// Files are the others, by their name in the copy.
	Files map[string]string
	// Folders are the ones whose files go too, by their name in the copy.
	Folders map[string]string
}

// Options is what the service of a server needs.
type Options struct {
	Store  *store.Store
	Places *Places
	Server int64
	Engine docker.Engine
	Stacks Stacks
	Log    *slog.Logger
	// Panel is only for the server of the panel.
	Panel *PanelFiles
	// Change says that something is changing in the server, until it calls done.
	Change func() (done func(), err error)
	// Explain turns an error of Docker into the one that a person sees.
	Explain func(err error) error
	// Now is only for the tests.
	Now func() time.Time
}

// Service keeps the copies of a server.
type Service struct {
	Options

	// working lets one thing at a time use the places: a copy, a restoration, a
	// test, or what looks for copies and deletes them.
	working chan struct{}
	// starting makes the new runs one at a time.
	starting sync.Mutex
	wake     chan struct{}
	jobs     sync.WaitGroup
	// left says that there can be something to clean, or to start again.
	left atomic.Bool
	// waiting says that the log knows that the copies wait for a person.
	waiting atomic.Bool
	// ownerMu lets one at a time choose the owner.
	ownerMu sync.Mutex

	mu       sync.Mutex
	current  int64
	cancel   context.CancelCauseFunc
	progress Progress
}

// Progress is how the run that works now goes.
type Progress struct {
	// Phase is "preparing", "copying", "stopped", "sending", "finishing",
	// "restoring" or "deploying".
	Phase string
	Done  int64
	// Percent is -1 when nobody knows.
	Percent int
}

// The phases of a run.
const (
	phasePreparing = "preparing"
	phaseCopying   = "copying"
	phaseStopped   = "stopped"
	phaseSending   = "sending"
	phaseFinishing = "finishing"
	phaseRestoring = "restoring"
	phaseDeploying = "deploying"
)

// Volume is a volume of a copy.
type Volume struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels,omitempty"`
	// Access says that only who has access to the server could copy it, and can
	// restore it.
	Access bool `json:"access,omitempty"`
	// Size is how much its files have, and Sum is the one of all of them. A copy of
	// v1.0.0 has none.
	Size int64  `json:"size,omitempty"`
	Sum  string `json:"sum,omitempty"`
}

// Target is a volume that comes back. As is its new name, or empty.
type Target struct {
	Volume string `json:"volume"`
	As     string `json:"as,omitempty"`
}

func (t Target) name() string { return cmp.Or(t.As, t.Volume) }

// Content is what a copy has, or what a restoration writes.
type Content struct {
	Volumes []Volume `json:"volumes,omitempty"`
	// Stacks are the names of the ones whose text the copy has, and FromGit the
	// ones that the panel cannot create again alone.
	Stacks  []string `json:"stacks,omitempty"`
	FromGit []string `json:"fromGit,omitempty"`
	Panel   bool     `json:"panel,omitempty"`
	// Sum is the one of the file of the copy, so nobody changes it in the place.
	Sum string `json:"sum,omitempty"`

	// Targets and Stack are the ones of a restoration. Incomplete says that it
	// ended in the middle, so its applications stay stopped.
	Targets []Target `json:"targets,omitempty"`
	Stack   string   `json:"stack,omitempty"`
	// StackAccess says that a person let the stack of a copy that somebody found
	// have access to the server.
	StackAccess bool `json:"stackAccess,omitempty"`
	Incomplete  bool `json:"incomplete,omitempty"`
}

func (c Content) text() string {
	out, _ := json.Marshal(c)
	return string(out)
}

func contentOf(r store.BackupRun) Content {
	var out Content
	_ = json.Unmarshal([]byte(r.Content), &out)
	return out
}

// Run is a run as people see it.
type Run struct {
	store.BackupRun
	Content Content
	// Progress is nil when it does not work now.
	Progress *Progress
}

// errCanceled is why a run ends when a person says so.
var errCanceled = errors.New("backups: somebody canceled it")

// New prepares the copies of a server. It looks after them until ctx ends: call
// Wait then.
func New(ctx context.Context, options Options) *Service {
	if options.Now == nil {
		options.Now = time.Now
	}
	s := &Service{Options: options, working: make(chan struct{}, 1), wake: make(chan struct{}, 1)}
	s.jobs.Go(func() { s.run(ctx) })
	return s
}

// Wait waits until everything ends, after the context of the service did.
func (s *Service) Wait(limit time.Duration) {
	done := make(chan struct{})
	go func() {
		s.jobs.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

func (s *Service) notice() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// run looks after the copies.
func (s *Service) run(ctx context.Context) {
	s.interrupted(ctx)
	s.left.Store(true)
	for {
		// A server that is not there yet answers later.
		if s.left.Load() && s.recover(ctx) {
			s.left.Store(false)
		}
		s.schedule(ctx)
		for s.one(ctx) {
			s.schedule(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-time.After(look):
		}
	}
}

// interrupted ends the runs that worked when the panel stopped. The ones that
// waited go on waiting.
func (s *Service) interrupted(ctx context.Context) {
	runs, err := s.Store.UnfinishedBackups(ctx, s.Server)
	if err != nil {
		s.Log.Error("could not read the backups that did not end", "error", err)
		return
	}
	for _, run := range runs {
		if run.State != store.BackupRunning {
			continue
		}
		run.State, run.Problem, run.EndedAt = store.BackupFailed, problemInterrupted, s.Now()
		s.save(ctx, &run)
	}
}

// recover starts what a copy left stopped, and deletes its containers. It says
// whether it could.
func (s *Service) recover(ctx context.Context) bool {
	end, err := s.begin(ctx)
	if err != nil {
		return false
	}
	defer end()
	runs, err := s.Store.UnfinishedBackups(ctx, s.Server)
	if err != nil {
		return false
	}
	owner, err := s.owner(ctx)
	if err != nil {
		return false
	}
	if err := s.Engine.CleanCopiers(ctx, owner); err != nil {
		return false
	}
	for _, run := range runs {
		if len(run.Stopped) == 0 {
			continue
		}
		if err := s.Engine.StartUsers(ctx, run.Stopped); errors.Is(err, docker.ErrUnavailable) {
			return false
		} else if err != nil {
			// What Docker says can have values of the containers.
			s.Log.Error("some containers that a backup stopped do not start", "run", run.ID)
			run.Problem, run.Detail = problemStart, problem(problemStart, docker.Message(err)).Detail
		}
		run.Stopped = nil
		s.save(ctx, &run)
	}
	return true
}

func (s *Service) save(ctx context.Context, run *store.BackupRun) {
	if err := s.Store.UpdateBackupRun(context.WithoutCancel(ctx), *run); err != nil && !errors.Is(err, store.ErrNotFound) {
		s.Log.Error("could not store how a backup goes", "run", run.ID, "error", err)
	}
}

// schedule adds the runs of the plans whose time came. If the panel was off at
// that time, they run once now.
func (s *Service) schedule(ctx context.Context) {
	plans, err := s.Store.BackupPlans(ctx, s.Server)
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Error("could not read the backups", "error", err)
		}
		return
	}
	now := s.Now()
	plans = slices.DeleteFunc(plans, func(p store.BackupPlan) bool { return p.Due.IsZero() || p.Due.After(now) })
	if len(plans) == 0 {
		return
	}
	// An engine that does not answer fails later, and the history says it.
	if moved, err := s.Moved(ctx); err == nil && moved {
		if !s.waiting.Swap(true) {
			s.Log.Warn("the backups wait until somebody says that the server has its data: it is not the one of the last copies")
		}
		return
	}
	s.waiting.Store(false)
	for _, plan := range plans {
		if _, err := s.add(ctx, plan, "schedule", ""); err != nil && !isBusy(err) {
			s.Log.Error("could not start a backup", "backup", plan.ID, "error", err)
		}
		if err := s.Store.SetBackupDue(ctx, plan.ID, next(plan, now)); err != nil {
			s.Log.Error("could not store when a backup runs again", "backup", plan.ID, "error", err)
		}
	}
}

func isBusy(err error) bool {
	var known *spec.Error
	return errors.As(err, &known) && known.Code == "backup.running"
}

// add writes down that a plan runs, once for each place.
func (s *Service) add(ctx context.Context, plan store.BackupPlan, origin, by string) ([]store.BackupRun, error) {
	s.starting.Lock()
	defer s.starting.Unlock()
	pending, err := s.Store.UnfinishedBackups(ctx, s.Server)
	if err != nil {
		return nil, err
	}
	for _, run := range pending {
		if run.Plan == plan.ID && run.Action == "copy" && run.EndedAt.IsZero() {
			return nil, spec.Conflict("backup.running", "this backup is already running, or it waits for another one")
		}
	}
	now := s.Now().UTC().Truncate(time.Second)
	// Two copies never have the same folder.
	if last, err := s.Store.BackupRuns(ctx, s.Server, 1); err != nil {
		return nil, err
	} else if len(last) > 0 && last[0].Plan == plan.ID && !last[0].CreatedAt.Before(now) {
		now = last[0].CreatedAt.Truncate(time.Second).Add(time.Second)
	}
	var out []store.BackupRun
	for _, id := range plan.Places {
		place, err := s.Places.Get(ctx, id)
		if err != nil {
			return out, err
		}
		run := store.BackupRun{
			Server: s.Server, Action: "copy", Plan: plan.ID, Place: id, PlanName: plan.Name, PlaceName: place.Name, Folder: plan.Folder, Stamp: now.Format(stampFormat),
			Kind: plan.Kind, Origin: origin, User: by, State: store.BackupWaiting, HostAccess: plan.HostAccess, CreatedAt: now,
		}
		if plan.Mode == modeMirror && place.Kind != KindS3 {
			run.Stamp = latest
		}
		if run, err = s.Store.AddBackupRun(ctx, run); err != nil {
			return out, err
		}
		out = append(out, run)
	}
	s.notice()
	return out, nil
}

// one does the run that waits since more time. It says whether there was one.
func (s *Service) one(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	runs, err := s.Store.UnfinishedBackups(ctx, s.Server)
	if err != nil {
		return false
	}
	for _, run := range runs {
		if run.State == store.BackupWaiting {
			return s.do(ctx, run.ID)
		}
	}
	return false
}

// begin waits until nothing else uses the places.
func (s *Service) begin(ctx context.Context) (end func(), err error) {
	select {
	case s.working <- struct{}{}:
		return sync.OnceFunc(func() { <-s.working }), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// now is begin for a person, who does not wait.
func (s *Service) now() (end func(), err error) {
	select {
	case s.working <- struct{}{}:
		return sync.OnceFunc(func() { <-s.working }), nil
	default:
		return nil, spec.Conflict("backup.busy", "a backup is running on this server: try again when it ends")
	}
}

// do runs what a run says, and stores how it ends. It returns false when it
// cannot start now.
func (s *Service) do(ctx context.Context, id int64) bool {
	end, err := s.begin(ctx)
	if err != nil {
		return false
	}
	defer end()
	done, err := s.Change()
	if err != nil {
		// The panel is about to enter the server in another way. The run waits.
		return false
	}
	defer done()
	working, stop := context.WithTimeout(ctx, longest)
	defer stop()
	working, cancel := context.WithCancelCause(working)
	defer cancel(nil)
	s.mu.Lock()
	s.current, s.cancel, s.progress = id, cancel, Progress{Phase: phasePreparing, Percent: -1}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.current, s.cancel = 0, nil
	}()
	// Somebody can have canceled it while it waited.
	run, err := s.Store.BackupRun(ctx, s.Server, id)
	if err != nil || run.State != store.BackupWaiting {
		return err == nil
	}
	run.State, run.StartedAt = store.BackupRunning, s.Now()
	s.save(ctx, &run)

	if run.Action == "restore" {
		err = s.restore(working, &run)
	} else {
		err = s.copy(working, &run)
	}
	run.EndedAt = s.Now()
	known := problemOf(err)
	switch {
	case known == nil && run.Problem == "":
		run.State = store.BackupDone
	case known == nil:
		// The copy is good, and something after it is not.
		run.State = store.BackupDone
		s.Log.Warn("a backup ended, and something is missing", "run", run.ID, "problem", run.Problem, "detail", run.Detail)
	case errors.Is(context.Cause(working), errCanceled):
		run.State = store.BackupCanceled
	case working.Err() != nil:
		run.State, run.Problem = store.BackupFailed, problemInterrupted
	default:
		run.State, run.Problem, run.Detail = store.BackupFailed, known.Code, known.Detail
		s.Log.Error("a backup failed", "run", run.ID, "action", run.Action, "problem", known.Code)
	}
	s.save(ctx, &run)
	if err := s.Store.ForgetBackupRuns(context.WithoutCancel(ctx), s.Server, history); err != nil {
		s.Log.Error("could not delete the old runs", "error", err)
	}
	return true
}

func (s *Service) report(p Progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.progress = p
}

// --- The history ---

func noRun() error { return spec.NotFound("backup.no_run", "there is no such copy") }

func (s *Service) seen(run store.BackupRun) Run {
	out := Run{BackupRun: run, Content: contentOf(run)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == run.ID && run.State == store.BackupRunning {
		progress := s.progress
		out.Progress = &progress
	}
	return out
}

// Runs lists the last runs, the new ones first.
func (s *Service) Runs(ctx context.Context) ([]Run, error) {
	runs, err := s.Store.BackupRuns(ctx, s.Server, shown)
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(runs))
	for _, run := range runs {
		out = append(out, s.seen(run))
	}
	return out, nil
}

// Run returns one of them.
func (s *Service) Run(ctx context.Context, id int64) (Run, error) {
	run, err := s.Store.BackupRun(ctx, s.Server, id)
	if errors.Is(err, store.ErrNotFound) {
		return Run{}, noRun()
	}
	if err != nil {
		return Run{}, err
	}
	return s.seen(run), nil
}

// Cancel stops a run that works, or one that waits.
func (s *Service) Cancel(ctx context.Context, id int64, access bool) error {
	run, err := s.Run(ctx, id)
	if err != nil {
		return err
	}
	if run.HostAccess && !access {
		return refused(run.PlanName)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.current == id && s.cancel != nil:
		s.cancel(errCanceled)
		return nil
	case run.State == store.BackupWaiting:
		run.State, run.EndedAt = store.BackupCanceled, s.Now()
		s.save(ctx, &run.BackupRun)
		return nil
	}
	return spec.Conflict("backup.ended", "it is not running")
}

// refused is the error for who cannot reach the server through a copy.
func refused(what string) error {
	return spec.Forbidden("backup.needs_access", "only who has access to the server can do it: "+what)
}

// Forget deletes a run, and its copy from its place. access says whether
// whoever asks has access to the server.
func (s *Service) Forget(ctx context.Context, id int64, access bool) error {
	run, err := s.Run(ctx, id)
	if err != nil {
		return err
	}
	if run.EndedAt.IsZero() || len(run.Stopped) > 0 {
		return spec.Conflict("backup.running", "it did not end yet")
	}
	if run.HostAccess && !access {
		return refused(run.PlanName)
	}
	if run.Kept && run.Place != 0 {
		end, err := s.now()
		if err != nil {
			return err
		}
		defer end()
		err = s.remove(ctx, run.Place, run.Folder, []string{run.Stamp})
		if err != nil {
			return s.visible(err)
		}
	}
	err = s.Store.DeleteBackupRun(ctx, s.Server, id)
	if errors.Is(err, store.ErrNotFound) {
		return noRun()
	}
	return err
}

// remove deletes some copies of a place.
func (s *Service) remove(ctx context.Context, place int64, folder string, stamps []string) error {
	t, err := s.Places.open(ctx, place)
	if err != nil {
		return err
	}
	way, err := s.open(ctx, t, errand{writes: true}, false)
	if err != nil {
		return err
	}
	defer way.close()
	return way.remove(ctx, folder, stamps)
}

// visible turns a problem into the error that a person sees.
func (s *Service) visible(err error) error {
	var known *spec.Error
	if err == nil || errors.As(err, &known) {
		return err
	}
	var found *Problem
	if !errors.As(err, &found) {
		if errors.Is(err, docker.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return s.Explain(err)
		}
		found = problemOf(err)
	}
	if found.Code == problemDocker {
		return s.Explain(err)
	}
	out := spec.Conflict("backup.place_failed", found.Detail)
	out.Fields = []spec.FieldError{{Field: "place", Code: "backup." + found.Code, Detail: found.Detail}}
	return out
}

// --- The container ---

// opened is a way to a place, with the containers that it uses.
type opened struct {
	transport
	engine docker.Engine
	// desk reaches the place, and has no volume. It is nil when only the panel
	// reaches it.
	desk         docker.Copier
	image, owner string
	// access says that the volumes can be the ones of who has access to the
	// server.
	access  bool
	workers map[string]docker.Copier
}

// maxWorkers is how many containers of the volumes stay open until the end, as
// between the start of a restoration and its volume.
const maxWorkers = 8

// with opens the container of a volume, which only has that one.
func (o *opened) with(ctx context.Context, want docker.CopierSpec, use func(worker docker.Copier) error) error {
	if worker, found := o.workers[want.Volume]; found {
		return use(worker)
	}
	want.Image, want.Owner = o.image, o.owner
	worker, err := o.engine.OpenCopier(ctx, want, docker.ChangeOptions{AllowHostAccess: o.access})
	if err != nil {
		return err
	}
	if len(o.workers) < maxWorkers {
		o.workers[want.Volume] = worker
	} else {
		defer worker.Close()
	}
	return use(worker)
}

func (o *opened) close() {
	for name, worker := range o.workers {
		worker.Close()
		delete(o.workers, name)
	}
	o.transport.close()
	if o.desk != nil {
		o.desk.Close()
	}
}

func (s *Service) imageKey() string { return "backup.image." + strconv.FormatInt(s.Server, 10) }

// image returns the one that has rsync. The first time, the server builds it.
func (s *Service) image(ctx context.Context) (string, error) {
	known, _, err := s.Store.Setting(ctx, s.imageKey())
	if err != nil {
		return "", err
	}
	id, err := s.Engine.CopierImage(ctx, known)
	if err != nil || id == known {
		return id, err
	}
	return id, s.Store.SetSetting(ctx, s.imageKey(), id)
}

// owner is what the containers of the copies of this panel have. The first
// time, it chooses it.
func (s *Service) owner(ctx context.Context) (string, error) {
	s.ownerMu.Lock()
	defer s.ownerMu.Unlock()
	key := "backup.owner." + strconv.FormatInt(s.Server, 10)
	owner, found, err := s.Store.Setting(ctx, key)
	if err != nil || found {
		return owner, err
	}
	owner = strings.ToLower(rand.Text())
	return owner, s.Store.SetSetting(ctx, key, owner)
}

// Reader starts a container that only reads a volume, with the image of the
// copies. Somebody has to close it.
func (s *Service) Reader(ctx context.Context, volume string, access bool) (docker.Copier, error) {
	image, err := s.image(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	return s.Engine.OpenCopier(ctx, docker.CopierSpec{Image: image, Owner: owner, Volume: volume}, docker.ChangeOptions{AllowHostAccess: access})
}

// errand is why somebody opens a place.
type errand struct {
	// writes says that the place changes. owners says that the desk writes files
	// of any user, as the ones of a copy of v1.0.0.
	writes, owners bool
	// volumes says that it also needs the containers of some volumes.
	volumes bool
}

// open prepares the way to a place. access says that the volumes can be the
// ones of who has access to the server.
func (s *Service) open(ctx context.Context, t target, why errand, access bool) (*opened, error) {
	if t.Server != 0 && t.Server != s.Server {
		return nil, problem(problemNoPlace, "the place is only for another server")
	}
	out := &opened{engine: s.Engine, access: access, workers: map[string]docker.Copier{}}
	var err error
	if t.Kind != KindS3 || why.volumes {
		if out.image, err = s.image(ctx); err != nil {
			return nil, err
		}
		if out.owner, err = s.owner(ctx); err != nil {
			return nil, err
		}
	}
	if t.Kind != KindS3 {
		desk := docker.CopierSpec{Image: out.image, Owner: out.owner, Write: why.owners}
		switch t.Kind {
		case KindFolder:
			desk.Folder, desk.Write = t.Path, why.writes
		case KindSSH, KindRsync:
			desk.Network = true
		}
		if out.desk, err = s.Engine.OpenCopier(ctx, desk, docker.ChangeOptions{}); err != nil {
			return nil, err
		}
	}
	if t.Kind == KindS3 {
		out.transport, err = openBucket(t)
	} else {
		out.transport, err = openRsync(ctx, t, out.desk)
	}
	if err != nil {
		if out.desk != nil {
			out.desk.Close()
		}
		return nil, err
	}
	return out, nil
}

func (s *Service) engineKey() string { return "backup.engine." + strconv.FormatInt(s.Server, 10) }

// Moved says whether the Docker is another one than the one of the copies, as
// when somebody brings the panel back in a new server. Its copies wait then:
// the volumes can be empty, and a copy of them would take the place of the good
// ones.
func (s *Service) Moved(ctx context.Context) (bool, error) {
	info, err := s.Engine.Info(ctx)
	if err != nil {
		return false, err
	}
	known, found, err := s.Store.Setting(ctx, s.engineKey())
	if err != nil || info.ID == "" {
		return false, err
	}
	if !found {
		return false, s.Store.SetSetting(ctx, s.engineKey(), info.ID)
	}
	return known != info.ID, nil
}

// Confirm says that the server has its data, so its copies go on.
func (s *Service) Confirm(ctx context.Context) error {
	info, err := s.Engine.Info(ctx)
	if err != nil {
		return s.Explain(err)
	}
	if err := s.Store.SetSetting(ctx, s.engineKey(), info.ID); err != nil {
		return err
	}
	s.notice()
	return nil
}

// --- The places ---

// Check tests a place that somebody writes, from this server. id is zero for a
// new one.
func (s *Service) Check(ctx context.Context, id int64, draft PlaceDraft) (Found, error) {
	_, found, err := s.try(ctx, id, draft)
	return found, err
}

// SavePlace tests a place and stores it.
func (s *Service) SavePlace(ctx context.Context, id int64, draft PlaceDraft) (store.BackupPlace, error) {
	t, found, err := s.try(ctx, id, draft)
	if err != nil {
		return store.BackupPlace{}, err
	}
	return s.Places.save(ctx, t, draft, found)
}

func (s *Service) try(ctx context.Context, id int64, draft PlaceDraft) (target, Found, error) {
	t, err := s.Places.prepare(ctx, id, draft)
	if err != nil {
		return target{}, Found{}, err
	}
	if t.Server != 0 && t.Server != s.Server {
		return target{}, Found{}, spec.Invalid("server", "not_allowed", "the server that tests the place cannot use it")
	}
	if err := s.Engine.Ping(ctx); err != nil {
		return target{}, Found{}, s.Explain(err)
	}
	// It can have another key now, and the person sees it.
	tested := t
	tested.HostKey, tested.Keeps = "", ""
	way, err := s.open(ctx, tested, errand{writes: true, owners: true}, false)
	if err != nil {
		return target{}, Found{}, s.visible(err)
	}
	defer way.close()
	found, err := way.check(ctx)
	return t, found, s.visible(err)
}

// Search looks for the copies that a place has and the panel does not know, as
// the ones of a panel that is gone. It returns how many it found.
func (s *Service) Search(ctx context.Context, id int64) (int, error) {
	t, err := s.Places.open(ctx, id)
	if err != nil {
		return 0, err
	}
	end, err := s.now()
	if err != nil {
		return 0, err
	}
	defer end()
	way, err := s.open(ctx, t, errand{}, false)
	if err != nil {
		return 0, s.visible(err)
	}
	defer way.close()
	added := 0
	err = way.find(ctx, func(copied found) error {
		known, err := s.Store.KeptBackups(ctx, s.Server, id, copied.folder)
		if err != nil || has(known, copied.stamp) {
			return err
		}
		m, err := readManifest(copied.manifest)
		if err != nil {
			// Another program can have files with the same name.
			return nil
		}
		_, err = s.Store.AddBackupRun(ctx, store.BackupRun{
			Server: s.Server, Action: "copy", Place: id, PlanName: m.Name, PlaceName: t.Name, Folder: copied.folder, Stamp: copied.stamp, Kind: m.Kind,
			Origin: "search", State: store.BackupDone, Kept: true, HostAccess: true, Size: m.Size, Content: m.content(copied.manifest).text(),
			CreatedAt: m.Created, StartedAt: m.Created, EndedAt: m.Created,
		})
		if err == nil {
			added++
		}
		return err
	})
	return added, s.visible(err)
}

func has(runs []store.BackupRun, stamp string) bool {
	for _, run := range runs {
		if run.Stamp == stamp {
			return true
		}
	}
	return false
}
