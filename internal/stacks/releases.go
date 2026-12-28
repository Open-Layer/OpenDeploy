package stacks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/compose"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/git"
	"github.com/Open-Layer/OpenDeploy/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/internal/source"
	"github.com/Open-Layer/OpenDeploy/internal/store"
)

// A stack can have a repository. Then each deployment is a release: it has a
// number, a commit, the texts that it deployed and the images that the panel
// built for it. Going back to a release is another one, with the same things.
//
// See docs/adr/0012-deployments-from-git.md.

const (
	// keepReleases is how many releases of a stack the panel keeps, and
	// keepImages the images of how many of the ones that worked.
	keepReleases = 20
	keepImages   = 5
	// buildTime is how long the builds of a release can take.
	buildTime = time.Hour
)

// Repository is where the code of a stack is, as a person chooses it.
type Repository struct {
	// Account is an account of Git, or zero for a public repository.
	Account int64
	// Path is as "Open-Layer/OpenDeploy", or the whole address of a public
	// one.
	Path   string
	Branch string
	// Folder is where the application is, or empty for the main one.
	Folder string
	// File is the Compose file, from that folder. Without it, the panel has
	// the file.
	File string
	// Builder is an image of Buildpacks, or empty for the one of the panel.
	Builder string
}

func invalidField(field, code, detail string) error {
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: []spec.FieldError{{Field: field, Code: code, Detail: detail}}}
}

// locate checks what a person chose, and returns what the panel stores.
func (s *Service) locate(ctx context.Context, in Repository) (store.StackRepository, error) {
	found, err := s.Repositories.Find(ctx, in.Account, in.Path)
	if err != nil {
		return store.StackRepository{}, err
	}
	out := store.StackRepository{Account: found.Account, Kind: string(found.Kind), Address: found.Address, Repository: found.Path, Branch: strings.TrimSpace(in.Branch), Builder: strings.TrimSpace(in.Builder)}
	if !git.ValidBranch(out.Branch) {
		return store.StackRepository{}, invalidField("repository.branch", "invalid_format", "it is not the name of a branch")
	}
	var valid bool
	if out.Folder, valid = git.CleanPath(in.Folder); !valid {
		return store.StackRepository{}, invalidField("repository.folder", "invalid_format", "it is a folder of the repository, as web")
	}
	if out.File, valid = git.CleanPath(in.File); !valid {
		return store.StackRepository{}, invalidField("repository.file", "invalid_format", "it is a file of the repository, as compose.yaml")
	}
	return out, nil
}

// work is a deployment that is about to start.
type work struct {
	request Request
	stack   compose.Stack
	plan    docker.StackPlan
	options docker.ChangeOptions
	// repository is nil for a stack without one. moved says that somebody chose
	// it now, and before is the one of before, if there was one.
	repository *store.StackRepository
	moved      bool
	before     *store.StackRepository
	release    store.Release
	// images are the ones that a rollback uses again.
	images []store.BuiltImage
	// refused is why it cannot be deployed, when nobody waits for the answer.
	refused error
}

// repositoryOf returns the repository of a stack, or nil.
func (s *Service) repositoryOf(ctx context.Context, name string) (id int64, r *store.StackRepository, err error) {
	stored, err := s.Store.Stack(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	found, err := s.Store.StackRepository(ctx, stored.ID)
	if errors.Is(err, store.ErrNotFound) {
		return stored.ID, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	return stored.ID, &found, nil
}

// deployedRelease returns the release that works now, or false.
func deployedRelease(releases []store.Release) (store.Release, bool) {
	at := slices.IndexFunc(releases, func(r store.Release) bool { return r.State == store.StackDeployed })
	if at < 0 {
		return store.Release{}, false
	}
	return releases[at], true
}

// resolve finds out what a request deploys: the repository, the commit and the
// file. It changes nothing.
func (s *Service) resolve(ctx context.Context, request Request) (*work, error) {
	w := &work{request: request, release: store.Release{Origin: request.origin(), Username: request.By}}
	id, stored, err := s.repositoryOf(ctx, request.Name)
	if err != nil {
		return nil, err
	}
	w.repository, w.before = stored, stored
	if request.Repository != nil {
		located, err := s.locate(ctx, *request.Repository)
		if err != nil {
			return nil, err
		}
		if stored != nil {
			located.Hook, located.HookURL, located.HookSecret, located.HookID = stored.Hook, stored.HookURL, stored.HookSecret, stored.HookID
		}
		w.repository, w.moved = &located, true
	}
	if w.repository == nil {
		if request.Latest || request.Commit != "" {
			return nil, spec.Conflict("stack.no_repository", "the stack does not have a repository")
		}
		return w, s.read(ctx, w)
	}

	from := repositories.SourceOf(*w.repository)
	host, err := s.Repositories.Host(ctx, from)
	if err != nil {
		return nil, err
	}
	ref := w.repository.Branch
	switch {
	case request.Commit != "":
		if !git.ValidHash(request.Commit) {
			return nil, invalidField("commit", "invalid_format", "it is the whole hash of a commit")
		}
		ref = request.Commit
	case !request.Latest && !w.moved && id != 0:
		// Another text for what is deployed does not bring other code.
		releases, err := s.Store.Releases(ctx, id)
		if err != nil {
			return nil, err
		}
		if now, found := deployedRelease(releases); found && now.Hash != "" {
			ref = now.Hash
		}
	}
	commit, err := s.Repositories.Git.Commit(ctx, host, from.Path, ref)
	if err != nil {
		return nil, repositories.Explain(err)
	}
	w.release.Branch, w.release.Hash, w.release.Message, w.release.Author, w.release.CommitAt = w.repository.Branch, commit.Hash, commit.Message, commit.Author, commit.At
	if w.repository.File != "" {
		text, err := s.Repositories.Git.File(ctx, host, from.Path, commit.Hash, path.Join(w.repository.Folder, w.repository.File))
		if errors.Is(err, git.ErrNotFound) {
			return nil, spec.NewError(http.StatusUnprocessableEntity, "git.no_file", "the repository does not have the Compose file")
		}
		if err != nil {
			return nil, repositories.Explain(err)
		}
		w.request.File = string(text)
	}
	return w, s.read(ctx, w)
}

// read turns the texts of a request into what the engine needs.
func (s *Service) read(ctx context.Context, w *work) error {
	from := compose.Source{Name: w.request.Name, File: w.request.File, Variables: w.request.Variables}
	if w.repository != nil {
		from.Repository, from.Folder = true, w.repository.Folder
		if w.repository.File != "" {
			from.Folder = path.Dir(path.Join(w.repository.Folder, w.repository.File))
		}
	}
	if strings.TrimSpace(from.File) == "" {
		return invalidField("file", "required", "the stack needs a Compose file")
	}
	stack, err := compose.Load(ctx, from)
	if err != nil {
		return Unusable(err)
	}
	stack.Spec.Key = s.Key
	w.stack = stack
	// The engine checks the stack before the images exist. Their names are the
	// ones of a release that never does.
	for _, build := range stack.Builds {
		w.setImage(build.Service, imageName(stack.Spec.Name, build.Service, 0))
	}
	return nil
}

func (w *work) setImage(service, image string) {
	for i := range w.stack.Spec.Services {
		if w.stack.Spec.Services[i].Name == service {
			w.stack.Spec.Services[i].Container.Image = image
		}
	}
}

// builds says whether the image of a service comes from the repository.
func (w *work) builds(service string) bool {
	return slices.ContainsFunc(w.stack.Builds, func(b compose.Build) bool { return b.Service == service })
}

var imagePart = regexp.MustCompile(`^[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*$`)

// imageName is the name of the image that a release builds for a service, as
// "opendeploy/shop/web:12". Two services never have the same one.
func imageName(stack, service string, number int64) string {
	clean := func(name string) string {
		if len(name) < 60 && imagePart.MatchString(name) {
			return name
		}
		// A name that an image cannot have. A stack cannot be called this way
		// by chance.
		sum := sha256.Sum256([]byte(name))
		return "x-" + hex.EncodeToString(sum[:10])
	}
	return "opendeploy/" + clean(stack) + "/" + clean(service) + ":" + strconv.FormatInt(number, 10)
}

// inputs says what an image is built from. Two builds with the same ones would
// give the same image.
func (w *work) inputs(build compose.Build) string {
	content, _ := json.Marshal([]any{w.repository.Address, w.repository.Repository, w.release.Hash, build.Context, build.Dockerfile, build.Target, build.Args, w.repository.Builder})
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func buildProblem(service, code, detail string) error {
	return &spec.Error{Status: http.StatusConflict, Code: code, Detail: detail, Fields: []spec.FieldError{{Field: "services." + service, Code: code, Detail: detail}}}
}

// explainBuild turns an error of a build into the one that a person sees. What
// the build wrote is not in it: not everybody can see that.
func explainBuild(service string, err error) error {
	var visible *spec.Error
	switch {
	case errors.As(err, &visible):
		return err
	case errors.Is(err, docker.ErrNoBuildpack):
		return buildProblem(service, "build.unknown", "the code has no Dockerfile, and no Buildpack knows how to build it")
	case errors.Is(err, docker.ErrBuild):
		return buildProblem(service, "build.failed", "the image could not be built: the log of the build says why")
	case errors.Is(err, source.ErrNoFolder):
		return buildProblem(service, "build.no_folder", "the repository does not have the folder of the build")
	case errors.Is(err, source.ErrTooLarge):
		return buildProblem(service, "git.too_large", "the repository, or one of its files, is too large for the panel")
	case errors.Is(err, source.ErrDamaged):
		return buildProblem(service, "git.strange", "the archive of the repository cannot be read")
	}
	return err
}

// build makes the images of a release that the server does not have. The names
// of all of them stay reserved until release is called.
func (s *Service) build(d *deployment, w *work, id int64) (release func(), err error) {
	var reserved []func()
	release = func() {
		for _, free := range reserved {
			free()
		}
	}
	defer func() {
		if err != nil {
			release()
			release = func() {}
		}
	}()
	// Nobody can put another image in the place of one that will have access
	// to the server.
	reserve := func(image string) {
		if len(w.plan.Access) > 0 {
			reserved = append(reserved, s.Engine.ReserveImages([]string{image}))
		}
	}

	var known []store.BuiltImage
	releases, err := s.Store.Releases(d.ctx, id)
	if err != nil {
		return release, err
	}
	for _, r := range releases {
		known = append(known, r.Images...)
	}
	// have looks for an image that is still the one that the panel built.
	have := func(images []store.BuiltImage, right func(store.BuiltImage) bool) (store.BuiltImage, bool, error) {
		for _, image := range images {
			if !right(image) {
				continue
			}
			reserve(image.Name)
			found, err := s.Engine.Image(d.ctx, image.Name)
			if err != nil && !errors.Is(err, docker.ErrNotFound) {
				return image, false, err
			}
			if err == nil && found.ID == image.ID {
				return image, true, nil
			}
		}
		return store.BuiltImage{}, false, nil
	}

	var missing []compose.Build
	for _, build := range w.stack.Builds {
		image, found, err := have(w.images, func(i store.BuiltImage) bool { return i.Service == build.Service })
		if inputs := w.inputs(build); err == nil && !found && !w.request.Pull {
			image, found, err = have(known, func(i store.BuiltImage) bool { return i.Service == build.Service && i.Inputs == inputs })
		}
		if err != nil {
			return release, err
		}
		if !found {
			missing = append(missing, build)
			continue
		}
		d.write(fmt.Sprintf("%s: the image %s is already here\n", build.Service, image.Name))
		w.setImage(build.Service, image.Name)
		w.release.Images = append(w.release.Images, image)
	}
	if err := s.Store.UpdateRelease(d.ctx, id, w.release); err != nil {
		return release, err
	}
	if len(missing) == 0 {
		return release, nil
	}

	names := make([]string, 0, len(missing))
	for _, build := range missing {
		names = append(names, build.Service)
	}
	// One at a time: a build uses all the processor that there is.
	select {
	case s.building <- struct{}{}:
	default:
		d.write("Waiting for another build of this server\n")
		select {
		case s.building <- struct{}{}:
		case <-d.ctx.Done():
			return release, d.ctx.Err()
		}
	}
	defer func() { <-s.building }()
	ctx, cancel := context.WithTimeoutCause(d.ctx, buildTime, errSlowBuild)
	defer cancel()
	if !s.cleaned {
		// The ones of before the last start.
		if err := s.Engine.CleanBuilds(ctx); err != nil {
			return release, err
		}
		s.cleaned = true
	}

	d.step(Progress{Step: docker.StepBuilding}, names...)
	d.write(fmt.Sprintf("Downloading the code of %s\n", short(w.release.Hash)))
	code, remove, err := s.download(ctx, w)
	if err != nil {
		return release, err
	}
	defer remove()
	for _, build := range missing {
		image, err := s.buildOne(ctx, d, w, code, build, known, reserve)
		if err != nil {
			d.step(Progress{Step: docker.StepFailed}, build.Service)
			if d.ctx.Err() == nil && errors.Is(context.Cause(ctx), errSlowBuild) {
				d.write("ERROR: it took more than an hour\n")
				err = buildProblem(build.Service, "build.slow", "the builds of the release took more than an hour")
			}
			return release, explainBuild(build.Service, err)
		}
		w.setImage(build.Service, image.Name)
		w.release.Images = append(w.release.Images, image)
		if err := s.Store.UpdateRelease(d.ctx, id, w.release); err != nil {
			return release, err
		}
		d.step(Progress{Step: docker.StepWaiting}, build.Service)
	}
	return release, nil
}

var errSlowBuild = errors.New("the build takes too long")

func short(hash string) string { return hash[:min(len(hash), 7)] }

// download brings the code of a release to the disk of the panel.
func (s *Service) download(ctx context.Context, w *work) (code *source.Code, remove func(), err error) {
	from := repositories.SourceOf(*w.repository)
	host, err := s.Repositories.Host(ctx, from)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(s.Builds, 0o700); err != nil {
		return nil, nil, fmt.Errorf("stacks: %w", err)
	}
	file, err := os.CreateTemp(s.Builds, "code-*.tar.gz")
	if err != nil {
		return nil, nil, fmt.Errorf("stacks: %w", err)
	}
	remove = func() { _ = os.Remove(file.Name()) }
	err = s.Repositories.Git.Archive(ctx, host, from.Path, w.release.Hash, file)
	err = errors.Join(err, file.Close())
	if err != nil {
		remove()
		return nil, nil, repositories.Explain(err)
	}
	if code, err = source.Open(file.Name()); err != nil {
		remove()
		return nil, nil, explainBuild(w.stack.Builds[0].Service, err)
	}
	return code, remove, nil
}

// CleanCode deletes the archives that a panel that stopped left behind.
func CleanCode(folder string) error {
	files, err := filepath.Glob(filepath.Join(folder, "code-*.tar.gz"))
	for _, file := range files {
		err = errors.Join(err, os.Remove(file))
	}
	return err
}

// buildOne makes the image of a service.
func (s *Service) buildOne(ctx context.Context, d *deployment, w *work, code *source.Code, build compose.Build, known []store.BuiltImage, reserve func(string)) (store.BuiltImage, error) {
	image := store.BuiltImage{Service: build.Service, Name: imageName(w.request.Name, build.Service, w.release.Number), Inputs: w.inputs(build)}
	reserve(image.Name)
	part := source.Part{Folder: build.Context, Dockerfile: build.Dockerfile}
	order := docker.BuildSpec{
		Name: image.Name, Stack: w.request.Name, Service: build.Service, Target: build.Target, Args: build.Args,
		Builder: w.repository.Builder, Fresh: len(w.plan.Access) > 0,
		Credentials: func(ctx context.Context, image string) (*docker.Credentials, error) {
			return s.Registries.For(ctx, s.Server, image)
		},
	}
	text, found, err := code.Text(build.Dockerfile)
	switch {
	case err != nil:
		return image, err
	case found:
		order.Dockerfile = part.DockerfileIn()
		read := source.ReadDockerfile(text, build.Args)
		order.Bases = read.Images
		if read.Syntax != "" {
			order.Bases = append(order.Bases, read.Syntax)
		}
	case path.Base(build.Dockerfile) != compose.DefaultDockerfile || build.Target != "":
		return image, buildProblem(build.Service, "build.no_dockerfile", "the repository does not have the Dockerfile that the file names")
	default:
		part.Dockerfile = ""
		if before := slices.IndexFunc(known, func(i store.BuiltImage) bool { return i.Service == build.Service }); before >= 0 {
			order.Previous = known[before].Name
		}
	}
	order.Code = func(out io.Writer, uid, gid int) error {
		part.UID, part.GID = uid, gid
		return code.Write(out, part)
	}
	how := "Buildpacks"
	if found {
		how = build.Dockerfile
	}
	d.write(fmt.Sprintf("Building %s with %s\n", build.Service, how))
	image.ID, err = s.Engine.BuildImage(ctx, order, w.options, d.write)
	return image, err
}

// tidy deletes the releases and the images that a stack does not need anymore.
// A mistake here is not one of the deployment.
func (s *Service) tidy(ctx context.Context, name string, id int64) {
	releases, err := s.Store.Releases(ctx, id)
	if err != nil {
		s.Log.Warn("could not read the releases of a stack", "stack", name, "error", err)
		return
	}
	keep, worked := map[string]bool{}, 0
	for i, r := range releases {
		if r.State == store.StackDeployed {
			worked++
		}
		if i == 0 || r.State == store.StackDeployed && worked <= keepImages {
			for _, image := range r.Images {
				keep[image.Name] = true
			}
		}
	}
	s.removeImages(ctx, name, releases, keep)

	if len(releases) <= keepReleases {
		return
	}
	last := releases[keepReleases-1].Number
	if now, found := deployedRelease(releases); found {
		last = min(last, now.Number)
	}
	if err := s.Store.DeleteReleases(ctx, id, last); err != nil {
		s.Log.Warn("could not delete the old releases of a stack", "stack", name, "error", err)
	}
}

// removeImages deletes the images of some releases, except the ones to keep and
// the ones that are not the one that the panel built.
func (s *Service) removeImages(ctx context.Context, name string, releases []store.Release, keep map[string]bool) {
	seen := map[string]bool{}
	for _, r := range releases {
		for _, image := range r.Images {
			if keep[image.Name] || seen[image.Name] {
				continue
			}
			seen[image.Name] = true
			found, err := s.Engine.Image(ctx, image.Name)
			if err == nil && found.ID == image.ID {
				_, err = s.Engine.RemoveImage(ctx, image.Name, false)
			}
			// A container of somebody else can use it.
			if err != nil && !errors.Is(err, docker.ErrNotFound) && !errors.Is(err, docker.ErrConflict) {
				s.Log.Warn("could not delete an old image of a stack", "stack", name, "image", image.Name, "error", err)
				return
			}
		}
	}
}

// Releases lists the releases of a stack, from the last one.
func (s *Service) Releases(ctx context.Context, name string) ([]store.Release, error) {
	stored, err := s.Store.Stack(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return nil, s.unmanaged(ctx, name)
	}
	if err != nil {
		return nil, err
	}
	return s.Store.Releases(ctx, stored.ID)
}

// release returns a release of a stack with its texts.
func (s *Service) release(ctx context.Context, name string, number int64) (store.Release, error) {
	stored, err := s.Store.Stack(ctx, s.Server, name)
	if errors.Is(err, store.ErrNotFound) {
		return store.Release{}, s.unmanaged(ctx, name)
	}
	if err != nil {
		return store.Release{}, err
	}
	found, err := s.Store.Release(ctx, stored.ID, number)
	if errors.Is(err, store.ErrNotFound) {
		return store.Release{}, spec.NotFound("stack.no_release", "the stack does not have this release")
	}
	return found, err
}

// RequireRelease returns an error when a stack does not have a release.
func (s *Service) RequireRelease(ctx context.Context, name string, number int64) error {
	_, err := s.release(ctx, name, number)
	return err
}

// Update deploys the last commit of the branch of a stack, or the one of the
// request, with the texts that the stack has.
func (s *Service) Update(ctx context.Context, request Request, options docker.ChangeOptions) error {
	texts, err := s.Texts(ctx, request.Name)
	if err != nil {
		return err
	}
	request.File, request.Variables, request.Latest = texts.Last.File, texts.Last.Variables, true
	return s.Deploy(ctx, request, options)
}

// Return deploys again what a release deployed.
func (s *Service) Return(ctx context.Context, name string, number int64, by string, options docker.ChangeOptions) error {
	old, err := s.release(ctx, name, number)
	if err != nil {
		return err
	}
	if old.File == "" || old.Hash == "" {
		return spec.Conflict("stack.empty_release", "this release failed before it had something to deploy")
	}
	request := Request{Source: Source{Name: name, File: old.File, Variables: old.Variables}, By: by}
	free, err := s.reserve(name)
	if err != nil {
		return err
	}
	_, repository, err := s.repositoryOf(ctx, name)
	if err == nil && repository == nil {
		err = spec.Conflict("stack.no_repository", "the stack does not have a repository")
	}
	w := &work{
		request: request, repository: repository, before: repository, options: options, images: old.Images,
		release: store.Release{
			Origin: store.OriginRollback, Username: by, GoesBack: number, Branch: old.Branch,
			Hash: old.Hash, Message: old.Message, Author: old.Author, CommitAt: old.CommitAt,
		},
	}
	if err == nil {
		err = s.read(ctx, w)
	}
	if err == nil {
		err = s.begin(ctx, w, free)
	}
	if err != nil {
		free()
	}
	return err
}

// Stop ends the deployment that is running. What it was changing goes back to
// how it was.
func (s *Service) Stop(ctx context.Context, name string) error {
	if err := s.Require(ctx, name); err != nil {
		return err
	}
	s.mu.Lock()
	d := s.last[name]
	s.mu.Unlock()
	if d != nil {
		if value, _ := d.look(); value.State == store.StackDeploying {
			d.stop(errStopped)
			return nil
		}
	}
	return spec.Conflict("stack.not_deploying", "nothing is being deployed in this stack")
}

var errStopped = errors.New("somebody stopped the deployment")

// noticeWaits is how long the panel waits before it looks again for a commit
// that somebody pushed. A server can say that before its own API knows it, and
// it can be down for a moment.
var noticeWaits = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 45 * time.Second}

// Pushed deploys a stack because somebody pushed the commit hash to its branch.
// It returns at once. During another change of the stack, it waits for it.
func (s *Service) Pushed(name, hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return
	}
	if s.busy[name] {
		s.pushed[name] = hash
		return
	}
	s.busy[name] = true
	s.jobs.Go(func() { s.automatic(name, hash) })
}

// automatic deploys a stack that is reserved for it.
//
// Whoever can push is not always an administrator of the server. So this never
// gives access to it, whoever deployed the stack before.
func (s *Service) automatic(name, hash string) {
	free := s.freeing(name)
	fail := func(what string, err error) {
		s.Log.Warn("an automatic deployment did not start", "server", s.Server, "stack", name, "why", what, "error", err)
		free()
	}
	var (
		w   *work
		err error
	)
	for attempt := 0; ; attempt++ {
		id, repository, failed := s.repositoryOf(s.ctx, name)
		if failed != nil {
			fail("the database", failed)
			return
		}
		if repository == nil || repository.Hook == "" {
			// Somebody turned it off meanwhile.
			free()
			return
		}
		texts, failed := s.Store.StackTexts(s.ctx, s.Server, name)
		if failed != nil {
			fail("the database", failed)
			return
		}
		releases, failed := s.Store.Releases(s.ctx, id)
		if failed != nil {
			fail("the database", failed)
			return
		}
		request := Request{Source: Source{Name: name, File: texts.Last.File, Variables: texts.Last.Variables}, Latest: true, pushed: true}
		w, err = s.resolve(s.ctx, request)
		more := attempt < len(noticeWaits)
		switch {
		case err == nil && w.release.Hash != hash && more:
			// Not yet the commit of the notice, or already a newer one.
			if len(releases) == 0 || w.release.Hash != releases[0].Hash {
				more = false
			}
		case err == nil:
			more = false
		default:
			var visible *spec.Error
			more = more && errors.As(err, &visible) && slices.Contains([]string{"git.unreachable", "git.limited", "git.strange", "git.not_found"}, visible.Code)
		}
		if !more {
			if err == nil && known(releases, w.release.Hash) {
				free()
				return
			}
			if err != nil {
				w = &work{request: request, repository: repository, before: repository, refused: err, release: store.Release{Origin: store.OriginPush, Branch: repository.Branch}}
			}
			break
		}
		select {
		case <-s.ctx.Done():
			free()
			return
		case <-time.After(noticeWaits[attempt]):
		}
	}
	w.options = docker.ChangeOptions{}
	err = s.begin(s.ctx, w, free)
	if err != nil && w.refused == nil {
		// Nobody waits for the answer: the history says it.
		w.refused = err
		err = s.begin(s.ctx, w, free)
	}
	if err != nil {
		fail("it could not be stored", err)
	}
}

// known says whether the last code that came from the branch is a commit, and
// it works. Then a notice about it says nothing new, also after going back to
// another release.
func known(releases []store.Release, hash string) bool {
	for _, r := range releases {
		if r.Origin != store.OriginRollback {
			return r.Hash == hash && r.State == store.StackDeployed
		}
	}
	return false
}

// Webhook is what a Git server needs to say to the panel that somebody pushed.
type Webhook struct {
	Enabled bool
	// Created says that the panel created it in the server of the repository.
	// Otherwise a person has to do it, with the address and the secret.
	Created bool
	URL     string
	Secret  string
	// Problem is why the panel could not create it, as one of the codes of the
	// API.
	Problem string
}

func random() string {
	content := make([]byte, 32)
	_, _ = rand.Read(content)
	return hex.EncodeToString(content)
}

// HookPath is the operation of the API that receives the notices.
const HookPath = "/api/v1/hooks/git/"

func (s *Service) withRepository(ctx context.Context, name string) (int64, store.StackRepository, error) {
	id, repository, err := s.repositoryOf(ctx, name)
	switch {
	case err != nil:
		return 0, store.StackRepository{}, err
	case id == 0:
		return 0, store.StackRepository{}, s.unmanaged(ctx, name)
	case repository == nil:
		return 0, store.StackRepository{}, spec.Conflict("stack.no_repository", "the stack does not have a repository")
	}
	return id, *repository, nil
}

// Webhook returns the webhook of a stack.
func (s *Service) Webhook(ctx context.Context, name string) (Webhook, error) {
	_, repository, err := s.withRepository(ctx, name)
	if err != nil || repository.Hook == "" {
		return Webhook{}, err
	}
	secret, err := s.Repositories.HookSecret(repository)
	if err != nil {
		return Webhook{}, err
	}
	return Webhook{Enabled: true, Created: repository.HookID != "", URL: repository.HookURL, Secret: secret}, nil
}

// SetWebhook turns the automatic deployment of a stack on or off. origin is the
// address of the panel for the server of the repository, as
// "https://panel.example.com". It creates the webhook there, if the token of
// the account can do it.
func (s *Service) SetWebhook(ctx context.Context, name string, on bool, origin string, anyCertificate bool) (Webhook, error) {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	id, repository, err := s.withRepository(ctx, name)
	if err != nil {
		return Webhook{}, err
	}
	address, valid := repositories.CleanAddress(origin)
	if on && !valid {
		return Webhook{}, invalidField("address", "invalid_format", "it is the address of the panel, as https://panel.example.com")
	}
	s.deleteHook(ctx, name, repository)
	if !on {
		return Webhook{}, s.Store.SetStackHook(ctx, id, store.StackRepository{})
	}
	key, secret := random(), random()
	repository.Hook, repository.HookURL, repository.HookID, repository.HookAny = key, address+HookPath+key, "", anyCertificate
	if repository.HookSecret, err = s.Repositories.SealHook(key, secret); err != nil {
		return Webhook{}, err
	}
	// The panel knows it before the server uses it.
	if err := s.Store.SetStackHook(ctx, id, repository); err != nil {
		return Webhook{}, err
	}
	out := Webhook{Enabled: true, URL: repository.HookURL, Secret: secret}
	out.Created, out.Problem, err = s.createHook(ctx, id, repository, secret)
	return out, err
}

// createHook creates a webhook in the server of the repository. A server that
// refuses it is not an error: a person can do it there.
func (s *Service) createHook(ctx context.Context, id int64, repository store.StackRepository, secret string) (created bool, problem string, err error) {
	from := repositories.SourceOf(repository)
	host, err := s.Repositories.Host(ctx, from)
	if err == nil && host.Token == "" {
		return false, "git.no_token", nil
	}
	if err == nil {
		repository.HookID, err = s.Repositories.Git.CreateHook(ctx, host, from.Path, git.Hook{URL: repository.HookURL, Secret: secret, Branch: repository.Branch, AnyCertificate: repository.HookAny})
		err = repositories.Explain(err)
	}
	if err != nil {
		var visible *spec.Error
		if !errors.As(err, &visible) {
			return false, "", err
		}
		return false, visible.Code, nil
	}
	return true, "", s.Store.SetStackHook(context.WithoutCancel(ctx), id, repository)
}

// deleteHook deletes a webhook from the server of its repository, if the panel
// created it. Its address stops working in any case.
func (s *Service) deleteHook(ctx context.Context, name string, repository store.StackRepository) {
	if repository.HookID == "" {
		return
	}
	from := repositories.SourceOf(repository)
	host, err := s.Repositories.Host(ctx, from)
	if err == nil {
		err = s.Repositories.Git.DeleteHook(ctx, host, from.Path, repository.HookID)
	}
	if err != nil && !errors.Is(err, git.ErrNotFound) {
		s.Log.Warn("could not delete a webhook from the server of its repository", "stack", name, "repository", repository.Repository, "error", err)
	}
}

// moveHook puts the webhook of a stack in its new repository, with the same
// address and secret.
func (s *Service) moveHook(ctx context.Context, name string, before store.StackRepository) {
	s.hooks.Lock()
	defer s.hooks.Unlock()
	id, now, err := s.withRepository(ctx, name)
	if err != nil || before.Hook == "" || before.Hook != now.Hook ||
		before.Account == now.Account && before.Address == now.Address && before.Repository == now.Repository && before.Branch == now.Branch {
		return
	}
	created := before.HookID != ""
	s.deleteHook(ctx, name, before)
	now.HookID = ""
	if err := s.Store.SetStackHook(ctx, id, now); err != nil {
		s.Log.Warn("could not store the webhook of a stack", "stack", name, "error", err)
		return
	}
	if !created {
		// A person created the one of before, and has to do the same again.
		return
	}
	secret, err := s.Repositories.HookSecret(now)
	if err == nil {
		_, _, err = s.createHook(ctx, id, now, secret)
	}
	if err != nil {
		s.Log.Warn("could not move the webhook of a stack", "stack", name, "error", err)
	}
}

// forget deletes what a stack with a repository has outside of its own
// resources: its webhook, its images and what its builds keep.
func (s *Service) forget(ctx context.Context, name string, id int64, repository store.StackRepository) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	s.hooks.Lock()
	s.deleteHook(ctx, name, repository)
	s.hooks.Unlock()
	releases, err := s.Store.Releases(ctx, id)
	if err == nil {
		s.removeImages(ctx, name, releases, nil)
		err = s.Engine.ForgetBuilds(ctx, name)
	}
	if err != nil {
		s.Log.Warn("something of the builds of a stack stays in the server", "stack", name, "error", err)
	}
}
