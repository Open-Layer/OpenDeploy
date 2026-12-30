package stacks

import (
	"context"
	"crypto/hmac"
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

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/compose"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/source"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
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
	// Builder says who builds what has no Dockerfile: docker.BuilderRailpack,
	// docker.BuilderHeroku or an image with Buildpacks. Empty is the second one.
	Builder string
	// Code is the hash of an upload, in the place of a repository. Message is
	// what changed in it, for who sees the releases.
	Code    string
	Message string
}

func invalidField(field, code, detail string) error {
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: []spec.FieldError{{Field: field, Code: code, Detail: detail}}}
}

// locate checks what a person chose, and returns what the panel stores.
func (s *Service) locate(ctx context.Context, in Repository) (store.StackRepository, error) {
	out := store.StackRepository{Kind: store.KindUpload}
	if in.Code != "" {
		if in.Account != 0 || in.Path != "" || in.Branch != "" {
			return store.StackRepository{}, invalidField("repository.code", "not_together", "it takes the place of the account, the path and the branch")
		}
	} else {
		if strings.TrimSpace(in.Path) == "" {
			return store.StackRepository{}, invalidField("repository.path", "required", "it is the repository, unless there is code")
		}
		found, err := s.Repositories.Find(ctx, in.Account, in.Path)
		if err != nil {
			return store.StackRepository{}, err
		}
		out = store.StackRepository{Account: found.Account, Kind: string(found.Kind), Address: found.Address, Repository: found.Path, Branch: strings.TrimSpace(in.Branch)}
		if !git.ValidBranch(out.Branch) {
			return store.StackRepository{}, invalidField("repository.branch", "invalid_format", "it is not the name of a branch")
		}
	}
	out.Builder = strings.TrimSpace(in.Builder)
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
	// written says that whoever asks wrote the text now, and head that the
	// commit is the last one of the branch.
	written bool
	head    bool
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
	w := &work{request: request, release: store.Release{Origin: request.origin(), User: request.By}}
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
		if stored != nil && located.Kind != store.KindUpload {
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
	w.written = w.repository.File == "" && !request.Latest
	if w.repository.Kind == store.KindUpload {
		if err := s.resolveUpload(ctx, w, id); err != nil {
			return nil, err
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
	w.head = ref == w.repository.Branch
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

// resolveUpload finds out which code a request deploys: the one that it says, the
// one that works now for another text, or the last one.
func (s *Service) resolveUpload(ctx context.Context, w *work, id int64) error {
	var releases []store.Release
	if id != 0 {
		var err error
		if releases, err = s.Store.Releases(ctx, id); err != nil {
			return err
		}
	}
	hash := w.repository.Seen
	if now, found := deployedRelease(releases); found && !w.request.Latest && uploads.ValidHash(now.Hash) {
		hash = now.Hash
	}
	if w.moved {
		hash = w.request.Repository.Code
	}
	if w.request.Commit != "" {
		hash = w.request.Commit
	}
	w.head = true
	w.release.Hash = hash
	if w.moved {
		w.release.Message = strings.TrimSpace(w.request.Repository.Message)
	} else if at := slices.IndexFunc(releases, func(r store.Release) bool { return r.Hash == hash }); at >= 0 {
		w.release.Message = releases[at].Message
	}
	// The code has to be here before the stack changes.
	return s.Uploads.Use(ctx, s.Server, hash, func(code *source.Code) error {
		if w.repository.File == "" {
			return nil
		}
		text, found, err := code.Text(ctx, path.Join(w.repository.Folder, w.repository.File))
		if err != nil {
			return uploads.Explain(err)
		}
		if !found {
			return spec.NewError(http.StatusUnprocessableEntity, "git.no_file", "the code does not have the Compose file")
		}
		w.request.File = text
		return nil
	})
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
	case errors.Is(err, docker.ErrUnknownCode):
		return buildProblem(service, "build.unknown", "the code has no Dockerfile, and nothing knows how to build it")
	case errors.Is(err, docker.ErrNoStart):
		return buildProblem(service, "build.no_start", "the code does not say what starts the application")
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
	// have looks for an image that is still the one that the panel built. With
	// access to the server, it has to be one that nobody else had a part in.
	have := func(images []store.BuiltImage, right func(store.BuiltImage) bool) (store.BuiltImage, bool, error) {
		for _, image := range images {
			if !right(image) || len(w.plan.Access) > 0 && !image.Fresh {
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
	if w.repository.Kind == store.KindUpload {
		d.write(fmt.Sprintf("Reading the code %s\n", short(w.release.Hash)))
	} else {
		d.write(fmt.Sprintf("Downloading the code of %s\n", short(w.release.Hash)))
	}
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
	if w.repository.Kind == store.KindUpload {
		code, err = s.Uploads.Open(ctx, s.Server, w.release.Hash)
		return code, func() {}, err
	}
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
	if code, err = source.Open(ctx, file.Name()); err != nil {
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
	fresh := len(w.plan.Access) > 0
	image := store.BuiltImage{Service: build.Service, Name: imageName(w.request.Name, build.Service, w.release.Number), Inputs: w.inputs(build), Fresh: fresh}
	reserve(image.Name)
	part := source.Part{Folder: build.Context, Dockerfile: build.Dockerfile}
	order := docker.BuildSpec{
		Name: image.Name, Stack: w.request.Name, Service: build.Service, Target: build.Target, Args: build.Args,
		App: w.nameOf(build), Builder: w.repository.Builder, Cache: s.cacheOf(w.request.Name), Fresh: fresh,
		Credentials: func(ctx context.Context, image string) (*docker.Credentials, error) {
			return s.Registries.For(ctx, s.Server, image)
		},
	}
	for _, service := range w.stack.Spec.Services {
		if service.Name == build.Service {
			order.OwnCommand = len(service.Container.Command)+len(service.Container.Entrypoint) > 0
		}
	}
	text, found, err := code.Text(ctx, build.Dockerfile)
	found = found && !w.without(build)
	switch {
	case err != nil:
		return image, err
	case found:
		order.Dockerfile = part.DockerfileIn()
		read, err := source.ReadDockerfile(text, build.Args)
		if err != nil {
			return image, err
		}
		order.Bases = read.Images
		if read.Syntax != "" {
			order.Bases = append(order.Bases, read.Syntax)
		}
	case path.Base(build.Dockerfile) != compose.DefaultDockerfile || build.Target != "":
		return image, buildProblem(build.Service, "build.no_dockerfile", "the repository does not have the Dockerfile that the file names")
	default:
		part.Dockerfile = ""
		if before := slices.IndexFunc(known, func(i store.BuiltImage) bool { return i.Service == build.Service }); before >= 0 && !fresh && order.Builder != docker.BuilderRailpack {
			// Somebody can have given its name to another image. Nobody can
			// from now on, while the build uses it.
			defer s.Engine.ReserveImages([]string{known[before].Name})()
			if now, err := s.Engine.Image(ctx, known[before].Name); err == nil && now.ID == known[before].ID {
				order.Previous = known[before].Name
			}
		}
	}
	order.Code = func(ctx context.Context, out io.Writer, uid, gid int) error {
		part.UID, part.GID = uid, gid
		return code.Write(ctx, out, part)
	}
	how := "Buildpacks"
	switch {
	case found:
		how = build.Dockerfile
	case order.Builder == docker.BuilderRailpack:
		how = "Railpack"
	}
	d.write(fmt.Sprintf("Building %s with %s\n", build.Service, how))
	image.ID, err = s.Engine.BuildImage(ctx, order, w.options, d.write)
	return image, err
}

// nameOf returns the name of the folder that has the code of a service, or the one
// of the repository. An upload has no name, and its stack has one.
func (w *work) nameOf(build compose.Build) string {
	switch {
	case build.Context != "." && build.Context != "":
		return path.Base(build.Context)
	case w.repository.Kind == store.KindUpload:
		return w.request.Name
	}
	return path.Base(w.repository.Repository)
}

// without says that somebody chose another way to build a service, whether its
// code has a Dockerfile or not. The Dockerfile that a Compose file names is the
// one of its service, and the Compose files of the repositories always mean it.
func (w *work) without(build compose.Build) bool {
	chosen := w.repository.Builder == docker.BuilderRailpack || w.repository.Builder == docker.BuilderHeroku
	return chosen && w.repository.File == "" && build.Target == "" && build.Dockerfile == path.Join(build.Context, compose.DefaultDockerfile)
}

// cacheOf is the name of what the builds of a stack keep in the server for the
// next ones. Nobody can guess it, so a Dockerfile of another stack cannot use it.
func (s *Service) cacheOf(name string) string {
	sum := hmac.New(sha256.New, s.Key)
	_, _ = fmt.Fprintf(sum, "the cache of the builds of a stack\x00%d\x00%s", s.Server, name)
	return hex.EncodeToString(sum.Sum(nil))
}

// tidy deletes the releases and the images that a stack does not need anymore.
// A mistake here is not one of the deployment.
func (s *Service) tidy(ctx context.Context, name string, id int64) {
	releases, err := s.Store.Releases(ctx, id)
	if err != nil {
		s.Log.Warn("could not read the releases of a stack", "stack", name, "error", err)
		return
	}
	most := keepReleases
	repository, err := s.Store.StackRepository(ctx, id)
	uploaded := err == nil && repository.Kind == store.KindUpload
	keep, worked := map[string]bool{}, 0
	for i, r := range releases {
		if r.State == store.StackDeployed {
			worked++
		}
		if uploaded && worked == keepImages {
			// The panel has the code of each one of these, and nobody else does.
			most = min(most, i+1)
		}
		if i == 0 || r.State == store.StackDeployed && worked <= keepImages {
			for _, image := range r.Images {
				keep[image.Name] = true
			}
		}
	}
	s.removeImages(ctx, name, releases, keep)

	if len(releases) > most {
		last := releases[most-1].Number
		if now, found := deployedRelease(releases); found {
			last = min(last, now.Number)
		}
		if err := s.Store.DeleteReleases(ctx, id, last); err != nil {
			s.Log.Warn("could not delete the old releases of a stack", "stack", name, "error", err)
		}
	}
	s.CleanUploads(ctx)
}

// CleanUploads deletes the code that no stack needs. A stack needs the one of its
// last release and of the ones that worked: with it, it can go back to them.
func (s *Service) CleanUploads(ctx context.Context) {
	used, err := s.Store.UploadsInUse(ctx, s.Server)
	if err == nil {
		err = s.Uploads.Clean(s.Server, used)
	}
	if err != nil {
		s.Log.Warn("some old code stays in the disk of the panel", "server", s.Server, "error", err)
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

// Renew deploys again what works now, with the newest images. A stack that never
// worked uses its last text.
func (s *Service) Renew(ctx context.Context, name, by string, options docker.ChangeOptions) error {
	texts, err := s.Texts(ctx, name)
	if err != nil {
		return err
	}
	text := texts.Last
	if texts.Deployed != nil {
		text = *texts.Deployed
	}
	id, repository, err := s.repositoryOf(ctx, name)
	if err != nil {
		return err
	}
	if repository != nil {
		releases, err := s.Store.Releases(ctx, id)
		if err != nil {
			return err
		}
		// Only what comes from Git has a branch. With what works in one place and
		// the stack in the other, the code of the stack is one that never worked.
		if now, found := deployedRelease(releases); found && (now.Branch == "") != (repository.Kind == store.KindUpload) {
			return spec.Conflict("stack.other_code", "what works comes from another place than the code that the stack has now: deploy the stack first")
		}
	}
	return s.Deploy(ctx, Request{Source: Source{Name: name, File: text.File, Variables: text.Variables}, By: by, Pull: true}, options)
}

// Return deploys again what a release deployed. accept is the one of a Request.
func (s *Service) Return(ctx context.Context, name string, number int64, by string, accept bool, options docker.ChangeOptions) error {
	old, err := s.release(ctx, name, number)
	if err != nil {
		return err
	}
	if old.File == "" || old.Hash == "" {
		return spec.Conflict("stack.empty_release", "this release failed before it had something to deploy")
	}
	request := Request{Source: Source{Name: name, File: old.File, Variables: old.Variables}, By: by, Accept: accept}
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
			Origin: store.OriginRollback, User: by, GoesBack: number, Branch: old.Branch,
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
