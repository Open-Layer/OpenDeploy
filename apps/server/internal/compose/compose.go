// Package compose reads Compose files, and turns them into what the panel
// asks from Docker.
//
// The official parser does the reading, so a file means the same here as for
// Docker Compose. This package is the only one that uses it. It only gives it
// text: a file cannot make the panel open another one, or see the environment
// of the panel.
//
// See docs/adr/0009-docker-compose.md.
package compose

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/dotenv"
	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/template"
	"github.com/compose-spec/compose-go/v2/tree"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/sirupsen/logrus"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

func init() {
	// The parser writes warnings in a log of its own. The panel says them to
	// the person who sent the file, and its log must not have parts of it.
	logrus.SetOutput(io.Discard)
}

// The codes of the problems of a file.
const (
	// CodeUnsupported is a field that the panel does not apply.
	CodeUnsupported = "unsupported"
	// CodeNeedsRepository is a service to build in a stack without a
	// repository.
	CodeNeedsRepository = "needs_repository"
	// CodeUnsupportedValue is a value that the panel does not apply.
	CodeUnsupportedValue = "unsupported_value"
	// CodeUnknown is a field that Compose files do not have, as one with a
	// letter that is wrong.
	CodeUnknown = "unknown_field"
	// CodeUndefined is a service, a network or a volume that the file uses and
	// does not describe. The detail is its name.
	CodeUndefined = "undefined"
	// CodeUnused is a question of a template about a variable that its file
	// does not use.
	CodeUnused = "unused"
	// CodeRelativePath is a path of the server that is not complete. The
	// panel has no folder of the project to start from.
	CodeRelativePath = "relative_path"
	// CodeRequired is something that is missing.
	CodeRequired = "required"
	// CodeInvalid is a value that cannot be right.
	CodeInvalid = "invalid"
	// CodeTooMany is more of something than the panel accepts.
	CodeTooMany = "too_many"
	// CodeTooLarge is a text that needs too much work.
	CodeTooLarge = "too_large"
)

// The most that a stack can have.
const (
	maxServices   = 100
	maxContainers = 200
	maxBuilds     = 20
)

var errTooManyPorts = fmt.Errorf("a stack can have %d ports", maxPorts)

// Problem is something wrong in a file.
type Problem struct {
	// Field is where it is, as "services.web.build". It is empty when the
	// problem is of the whole text.
	Field  string
	Code   string
	Detail string
}

// Error says why a file cannot be used.
type Error struct {
	// InVariables says that the problem is in the variables, and not in the
	// file.
	InVariables bool
	// Detail is what the parser says, when it cannot read the file at all.
	Detail string
	// Problems are the ones that the panel found in a file that it can read.
	Problems []Problem
}

func (e *Error) Error() string {
	switch {
	case len(e.Problems) == 0:
		return "compose: " + e.Detail
	case e.Problems[0].Field == "":
		return "compose: " + e.Problems[0].Detail
	}
	return fmt.Sprintf("compose: %s: %s", e.Problems[0].Field, e.Problems[0].Detail)
}

// Source is a stack as a person writes it.
type Source struct {
	// Name is the one of the stack. It wins over the one inside the file.
	Name string
	// File is the text of the Compose file.
	File string
	// Variables is the text of the .env file.
	Variables string
	// Repository says that the stack has a repository, so its services can say
	// how to build their images from it. See builds.go.
	Repository bool
	// Folder is the one of the file inside of the repository, as "deploy", or
	// empty for the main one.
	Folder string
}

// Stack is what a file says.
type Stack struct {
	// Spec has no image in the services of Builds.
	Spec docker.StackSpec
	// Builds are the images to build from the repository, by service.
	Builds []Build
	// Unset are the variables that the file uses and that have no value. As
	// Docker Compose does, they are empty.
	Unset []string
	// Disabled are the services of a profile that is not in COMPOSE_PROFILES.
	Disabled []string
}

// fileName is what the messages of the parser call the file.
const fileName = "compose.yaml"

// crashed is the detail of an error that is a mistake in the code, of the
// parser or of this package, and not in the file.
const crashed = "the parser of Compose files could not read it"

// alone turns off every option of the parser that lets a file bring another
// one.
func alone(o *loader.Options) {
	o.SkipInclude = true
	o.SkipExtends = true
	o.SkipResolveEnvironment = true
	o.SkipResolveLabels = true
	o.ResolvePaths = false
}

// Load reads a stack. The error is an *Error when the file is the problem.
func Load(ctx context.Context, source Source) (stack Stack, err error) {
	// The text is of anybody, and the parser is large. A mistake in it must
	// not stop a deployment without saying why.
	defer func() {
		if problem := recover(); problem != nil {
			stack, err = Stack{}, &Error{Detail: crashed}
		}
	}()

	done, err := turn(ctx)
	if err != nil {
		return Stack{}, err
	}
	defer done()
	environment, err := variables(source.Variables)
	if err != nil {
		return Stack{}, err
	}
	if len(source.File) > maxText {
		return Stack{}, tooLarge(false, fmt.Sprintf("the file has more than %d KB", maxText>>10))
	}
	found, err := survey(source.File)
	if err != nil {
		return Stack{}, err
	}
	if _, set := environment["COMPOSE_PROJECT_NAME"]; !set {
		environment["COMPOSE_PROJECT_NAME"] = source.Name
	}

	details := types.ConfigDetails{
		// Nothing resolves against it. If something ever did, it would not
		// find a file.
		WorkingDir:  "/nonexistent",
		ConfigFiles: []types.ConfigFile{{Filename: fileName, Content: []byte(source.File)}},
		Environment: environment,
	}
	growth, ports := newAllowance(), 0
	options := []func(*loader.Options){func(o *loader.Options) {
		alone(o)
		o.SetProjectName(source.Name, true)
		o.Profiles = splitList(environment["COMPOSE_PROFILES"])
		ports = 0
		o.Interpolate.LookupValue = growth.lookup(environment)
		// The parser calls this for each line of ports, before it reads them.
		count := func(line string) (any, error) {
			if ports += countPorts(line); ports > maxPorts {
				return nil, errTooManyPorts
			}
			return line, nil
		}
		for _, kind := range []string{"services", "jobs"} {
			o.Interpolate.TypeCastMapping[tree.NewPath(kind, tree.PathMatchAll, "ports", tree.PathMatchList)] = count
		}
	}}

	model, err := loader.LoadModelWithContext(ctx, details, options...)
	// What the parser says after this is about values that are missing.
	if growth.spent {
		return Stack{}, tooLarge(false, fmt.Sprintf("the variables of the file add up to more than %d MB", maxGrowth>>20))
	}
	if ports > maxPorts {
		return Stack{}, tooLarge(false, errTooManyPorts.Error())
	}
	if err != nil {
		return Stack{}, unreadable(ctx, err)
	}
	// First what the panel does not support. The parser ignores some of it.
	allowed := supported
	if source.Repository {
		allowed = supportedWithBuilds
	}
	if problems := unsupported(model, allowed, ""); len(problems) > 0 {
		return Stack{}, &Error{Problems: withoutRepository(problems)}
	}
	project, err := loader.ModelToProject(model, loader.ToOptions(&details, options), details)
	if err != nil {
		return Stack{}, unreadable(ctx, err)
	}

	spec, builds, problems := convert(project, source.Folder)
	if len(problems) > 0 {
		return Stack{}, &Error{Problems: problems}
	}
	return Stack{
		Spec:     spec,
		Builds:   builds,
		Unset:    unset(found.texts, environment),
		Disabled: slices.Sorted(maps.Keys(project.DisabledServices)),
	}, nil
}

func unreadable(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	detail := strings.TrimPrefix(err.Error(), "failed to parse "+fileName+": ")
	if problem, known := explain(detail); known {
		return &Error{Problems: []Problem{problem}}
	}
	return &Error{Detail: detail}
}

// variables reads the text of a .env file.
func variables(text string) (types.Mapping, error) {
	if len(text) > maxText {
		return nil, tooLarge(true, fmt.Sprintf("the variables have more than %d KB", maxText>>10))
	}
	if searchCost(text) > maxSearch {
		return nil, tooLarge(true, "the variables use other variables too many times")
	}
	// The variables that the text uses only come from the text.
	values, growth := map[string]string{}, newAllowance()
	err := dotenv.ParseWithFormat(strings.NewReader(text), variablesFile, values, growth.lookup(values), dotenv.DotEnv)
	switch {
	case growth.spent:
		return nil, tooLarge(true, fmt.Sprintf("the variables add up to more than %d MB", maxGrowth>>20))
	case err != nil:
		return nil, &Error{InVariables: true, Detail: strings.TrimPrefix(err.Error(), "failed to read "+variablesFile+": ")}
	case len(values) > maxVariables:
		return nil, tooLarge(true, fmt.Sprintf("a stack can have %d variables", maxVariables))
	}
	return values, nil
}

// unset returns the variables that some texts use, and that have no value and
// no default.
func unset(texts []any, environment types.Mapping) []string {
	var out []string
	for name, variable := range template.ExtractVariables(map[string]any{"": texts}, template.DefaultPattern) {
		if _, found := environment[name]; !found && variable.DefaultValue == "" && variable.PresenceValue == "" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func splitList(text string) []string {
	var out []string
	for part := range strings.SplitSeq(text, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// IsInvalid says whether an error is about the text of a stack.
func IsInvalid(err error) bool {
	var invalid *Error
	return errors.As(err, &invalid)
}
