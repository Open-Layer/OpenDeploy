package docker

import (
	"context"
	"errors"
	"io"
)

// ErrBuild says that the code of an application could not become an image. What
// the build wrote says why.
var ErrBuild = errors.New("docker: the build failed")

// ErrUnknownCode says that the panel does not know how to build some code: it
// has no Dockerfile, and neither Railpack nor a Buildpack recognizes it.
var ErrUnknownCode = errors.New("docker: nothing knows how to build the code")

// ErrNoStart says that nothing in the code says what starts the application.
var ErrNoStart = errors.New("docker: the code does not say what starts the application")

// Builds is what the panel needs to build images.
type Builds interface {
	// BuildImage builds an image, with a Dockerfile, with Railpack or with
	// Buildpacks, and returns its identifier. write receives what the build writes, as text
	// with its line breaks. It has the rule of TagImage about the names.
	BuildImage(ctx context.Context, spec BuildSpec, options ChangeOptions, write func(text string)) (id string, err error)
	// CleanBuilds deletes what the builds that did not end left, as when the
	// panel stops in the middle. None of them can be running.
	CleanBuilds(ctx context.Context) error
	// ForgetBuilds deletes what the builds of a stack keep for the next ones.
	ForgetBuilds(ctx context.Context, stack string) error
}

// BuildSpec is an image to build.
type BuildSpec struct {
	// Name is the one that the image gets, as "opendeploy/shop/web:12".
	Name string
	// Stack and Service are who uses the image. What a build keeps for the
	// next one is of them.
	Stack   string
	Service string
	// App is the name of the folder or of the repository that has the code. Some
	// languages give it to the program that they make.
	App string
	// Code writes the code as an archive without compression, with an owner
	// for its files, until the context ends. It can be called more than once.
	Code func(ctx context.Context, out io.Writer, uid, gid int) error
	// Dockerfile is its path in the code. Without one, Builder says who builds.
	Dockerfile string
	// Target is a stage of the Dockerfile, or empty for the last one.
	Target string
	// Args are the ARG of a Dockerfile. Without one, they are environment
	// variables of the build.
	Args map[string]string
	// Bases are the images of others that the Dockerfile uses.
	Bases []string
	// Builder is what builds without a Dockerfile: BuilderRailpack,
	// BuilderHeroku or an image with Buildpacks. Empty is BuilderHeroku.
	Builder string
	// OwnCommand says that the stack chooses what the image runs, so the code
	// does not have to say it.
	OwnCommand bool
	// Previous is the image of the last build, or empty. Buildpacks use its
	// layers again.
	Previous string
	// Cache is a name that nobody can guess, for what a Dockerfile keeps with
	// "--mount=type=cache". Without it, every build of the server shares it.
	Cache string
	// Fresh trusts nothing that is already in the server. It downloads again
	// the images that the build starts from, does not let anybody change them
	// meanwhile, and uses nothing that another build left. It is for a stack
	// with access to the server: anybody who can tag an image, or build one,
	// could put something in this one.
	Fresh bool
	// Credentials returns the ones of the registry of an image, or nil.
	Credentials func(ctx context.Context, image string) (*Credentials, error)
}

// What builds without a Dockerfile, by its name.
const (
	// BuilderRailpack is Railpack. See docs/adr/0034-how-to-build.md.
	BuilderRailpack = "railpack"
	// BuilderHeroku are the Buildpacks of DefaultBuilder.
	BuilderHeroku = "heroku"
)

// DefaultBuilder is the image of BuilderHeroku.
const DefaultBuilder = "heroku/builder:24"

// defaultRunImage is where the applications of DefaultBuilder run, as it says.
const defaultRunImage = "docker.io/heroku/heroku:24"

// buildLabel marks what a build creates and deletes when it ends. Its value is
// the stack.
const buildLabel = "io.opendeploy.build"

// buildCacheLabel marks what a build keeps for the next ones.
const buildCacheLabel = "io.opendeploy.build-cache"
