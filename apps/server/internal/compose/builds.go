package compose

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
)

// Build says how to build the image of a service from the repository of its
// stack. See docs/adr/0012-deployments-from-git.md.
type Build struct {
	Service string
	// Context is a folder of the repository, or "." for the main one. The
	// build only sees what is inside.
	Context string
	// Dockerfile is a file of the repository. It can be outside of the
	// context.
	Dockerfile string
	// Target is the stage of the Dockerfile to stop at, or empty for the last
	// one.
	Target string
	// Args are the values of ARG. They stay in the history of the image.
	Args map[string]string
}

// DefaultDockerfile is the name that a Dockerfile has when nobody gives
// another one.
const DefaultDockerfile = "Dockerfile"

// withoutRepository explains better the fields that say how to build an image,
// where they are not supported because there is no code to build.
func withoutRepository(problems []Problem) []Problem {
	for i, problem := range problems {
		if parts := strings.Split(problem.Field, "."); len(parts) > 2 && parts[0] == "services" && parts[len(parts)-1] == "build" {
			problems[i].Code, problems[i].Detail = CodeNeedsRepository, "only a stack with a repository can build its images"
		}
	}
	return problems
}

// inside returns a path of the repository, from the folder of the file, or
// false if it is not one.
func inside(folder, name string) (string, bool) {
	if name = strings.TrimSpace(name); name == "" || path.IsAbs(name) || strings.Contains(name, "\\") || strings.ContainsRune(name, 0) {
		return "", false
	}
	out := path.Join(folder, name)
	return out, out != ".." && !strings.HasPrefix(out, "../")
}

// builderArg says whether an argument is for the builder of Docker, and not for
// the Dockerfile. What a step does through a proxy stays in the cache of the
// server as if there were none, and another stack would use it.
func builderArg(name string) bool {
	switch strings.ToLower(name) {
	case "http_proxy", "https_proxy", "ftp_proxy", "no_proxy", "all_proxy":
		return true
	}
	return strings.HasPrefix(strings.ToUpper(name), "BUILDKIT_")
}

func (s *serviceConverter) build(in *types.BuildConfig) {
	out := Build{Service: s.out.Name, Target: strings.TrimSpace(in.Target)}
	// Whatever name the file gives to the image, the panel gives it another
	// one for each deployment, to go back to it.
	s.out.Container.Image = ""

	where := strings.TrimSpace(in.Context)
	if strings.Contains(where, "://") || strings.HasPrefix(where, "git@") || strings.HasPrefix(where, "github.com/") {
		s.fail("build.context", CodeUnsupportedValue, "the code comes from the repository of the stack, and from no other place")
		return
	}
	var valid bool
	if out.Context, valid = inside(s.folder, in.Context); !valid {
		s.fail("build.context", CodeInvalid, "it is a folder of the repository, as . or ./web")
		return
	}
	if out.Dockerfile, valid = inside(out.Context, in.Dockerfile); !valid {
		s.fail("build.dockerfile", CodeInvalid, "it is a file of the repository, as Dockerfile")
		return
	}
	for _, name := range slices.Sorted(maps.Keys(in.Args)) {
		if builderArg(name) {
			s.fail("build.args."+name, CodeUnsupportedValue, "it changes how the builder of Docker works, and with it the builds of the other stacks")
			continue
		}
		// One without a value takes the one of the variables of the stack. If
		// they do not have it, the Dockerfile has its own.
		if value := in.Args[name]; value != nil {
			if out.Args == nil {
				out.Args = map[string]string{}
			}
			out.Args[name] = *value
		}
	}
	s.builds = append(s.builds, out)
}
