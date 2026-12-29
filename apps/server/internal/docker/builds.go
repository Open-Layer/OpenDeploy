package docker

import (
	"context"
	"errors"
	"io"
)

// ErrBuild says that the code of an application could not become an image. What
// the build wrote says why.
var ErrBuild = errors.New("docker: the build failed")

// ErrNoBuildpack says that the panel does not know how to build some code: it
// has no Dockerfile, and no Buildpack recognizes it.
var ErrNoBuildpack = errors.New("docker: no Buildpack knows how to build the code")

// Builds is what the panel needs to build images.
type Builds interface {
	// BuildImage builds an image, with a Dockerfile or with Buildpacks, and
	// returns its identifier. write receives what the build writes, as text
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
	// Code writes the code as an archive without compression, with an owner
	// for its files, until the context ends. It can be called more than once.
	Code func(ctx context.Context, out io.Writer, uid, gid int) error
	// Dockerfile is its path in the code. Without one, Buildpacks build it.
	Dockerfile string
	// Target is a stage of the Dockerfile, or empty for the last one.
	Target string
	// Args are the ARG of a Dockerfile. With Buildpacks, they are environment
	// variables of the build.
	Args map[string]string
	// Bases are the images of others that the Dockerfile uses.
	Bases []string
	// Builder is an image with Buildpacks, or empty for DefaultBuilder.
	Builder string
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

// DefaultBuilder is the image that builds without a Dockerfile.
const DefaultBuilder = "heroku/builder:24"

// defaultRunImage is where the applications of DefaultBuilder run, as it says.
const defaultRunImage = "docker.io/heroku/heroku:24"

// buildLabel marks what a build creates and deletes when it ends. Its value is
// the stack.
const buildLabel = "io.opendeploy.build"

// buildCacheLabel marks what a build keeps for the next ones.
const buildCacheLabel = "io.opendeploy.build-cache"
