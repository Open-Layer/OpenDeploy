package repositories

import (
	"context"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/source"
)

// Look is what a repository has, for the first deployment of it.
type Look struct {
	// Path is the repository, without an address, and Kind and Address its
	// server.
	Path    string
	Kind    git.Kind
	Address string
	// Branch is the one that somebody asked for, or the main one.
	Branch string
	Commit git.Commit
	Content
}

// Content is what a folder has, to know how to deploy it.
type Content struct {
	// Folders are the ones inside of the folder that somebody asked for.
	Folders []string
	// Compose is its Compose file, or empty.
	Compose string
	// Dockerfile says that it has one, and Ports the ones that it exposes.
	Dockerfile bool
	Ports      []int
	// Language is what the application is written in, as "node", or empty when
	// the panel does not recognize it.
	Language string
	// Builders are the ones that would build it without a Dockerfile, by the
	// names of its files. Another one can still know it.
	Builders []string
}

// composeNames are the names of a Compose file, in the order of Docker Compose.
var composeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}

// languages are the files that say how an application is written.
var languages = []struct{ language, file string }{
	{"go", "go.mod"},
	{"python", "requirements.txt"},
	{"python", "pyproject.toml"},
	{"python", "poetry.lock"},
	{"python", "uv.lock"},
	{"ruby", "Gemfile"},
	{"php", "composer.json"},
	{"java", "pom.xml"},
	{"java", "build.gradle"},
	{"java", "build.gradle.kts"},
	{"scala", "build.sbt"},
	{"node", "package.json"},
}

// railpackKnows are the files that Railpack looks for. It builds more languages
// than the ones that the API can name: the clients of v1.0.0 know all of those.
var railpackKnows = []string{
	"composer.json", "index.php",
	"go.mod", "go.work", "main.go",
	"pom.xml", "gradlew",
	"Cargo.toml",
	"Gemfile",
	"mix.exs",
	"requirements.txt", "pyproject.toml", "Pipfile", "main.py", "app.py", "start.py", "bot.py", "hello.py", "server.py",
	"deno.json", "deno.jsonc",
	"package.json", "package.json5",
	"gleam.toml",
	"CMakeLists.txt", "meson.build",
	"build.zig",
	"index.html",
	"start.sh",
}

// Projects of .NET have the name that their author wants.
var dotnet = []string{".csproj", ".fsproj", ".vbproj", ".sln"}

func languageOf(files []git.File) string {
	has := func(name string) bool {
		return slices.ContainsFunc(files, func(f git.File) bool { return !f.Folder && f.Name == name })
	}
	for _, known := range languages {
		if has(known.file) {
			return known.language
		}
	}
	if slices.ContainsFunc(files, func(f git.File) bool { return !f.Folder && slices.Contains(dotnet, strings.ToLower(path.Ext(f.Name))) }) {
		return "dotnet"
	}
	return ""
}

// ContentOf says what a folder has. dockerfile reads its Dockerfile, and it only
// runs when there is one.
func ContentOf(files []git.File, dockerfile func() (string, error)) (out Content, err error) {
	for _, f := range files {
		if f.Folder && !strings.HasPrefix(f.Name, ".") {
			out.Folders = append(out.Folders, f.Name)
		}
	}
	for _, name := range composeNames {
		if slices.Contains(files, git.File{Name: name}) {
			out.Compose = name
			break
		}
	}
	if slices.ContainsFunc(files, func(f git.File) bool {
		if f.Folder {
			// A site is in this folder, or next to its index.html.
			return f.Name == "public"
		}
		return slices.Contains(railpackKnows, f.Name) || path.Ext(f.Name) == ".csproj"
	}) {
		out.Builders = append(out.Builders, docker.BuilderRailpack)
	}
	if out.Language = languageOf(files); out.Language != "" {
		out.Builders = append(out.Builders, docker.BuilderHeroku)
	}
	if out.Dockerfile = slices.Contains(files, git.File{Name: "Dockerfile"}); !out.Dockerfile {
		return out, nil
	}
	text, err := dockerfile()
	if err != nil {
		return Content{}, err
	}
	read, _ := source.ReadDockerfile(text, nil)
	for _, port := range read.Ports {
		if number, protocol, _ := strings.Cut(port, "/"); protocol == "tcp" {
			if n, err := strconv.Atoi(number); err == nil {
				out.Ports = append(out.Ports, n)
			}
		}
	}
	return out, nil
}

// Inspect looks inside a repository. Without a branch, it is the main one.
func (s *Service) Inspect(ctx context.Context, account int64, text, branch, folder string) (Look, error) {
	folder, valid := git.CleanPath(folder)
	if !valid {
		return Look{}, invalid("folder", "invalid_format", "it is a folder of the repository, as web")
	}
	from, err := s.Find(ctx, account, text)
	if err != nil {
		return Look{}, err
	}
	host, err := s.Host(ctx, from)
	if err != nil {
		return Look{}, err
	}
	out := Look{Path: from.Path, Kind: from.Kind, Address: from.Address, Branch: strings.TrimSpace(branch)}
	if out.Branch == "" {
		found, err := s.Git.Repository(ctx, host, from.Path)
		if err != nil {
			return Look{}, Explain(err)
		}
		// A repository without a commit has no branch.
		if out.Path, out.Branch = found.Path, found.Branch; out.Branch == "" {
			return Look{}, Explain(git.ErrNotFound)
		}
	}
	if !git.ValidBranch(out.Branch) {
		return Look{}, invalid("branch", "invalid_format", "it is not the name of a branch")
	}
	if out.Commit, err = s.Git.Commit(ctx, host, from.Path, out.Branch); err != nil {
		return Look{}, Explain(err)
	}
	files, err := s.Git.Files(ctx, host, from.Path, out.Commit.Hash, folder)
	if errors.Is(err, git.ErrNotFound) && folder != "" {
		return Look{}, invalid("folder", "not_found", "the repository does not have this folder")
	}
	if err != nil {
		return Look{}, Explain(err)
	}
	out.Content, err = ContentOf(files, func() (string, error) {
		content, err := s.Git.File(ctx, host, from.Path, out.Commit.Hash, path.Join(folder, "Dockerfile"))
		if errors.Is(err, git.ErrTooLarge) {
			// It has no ports to propose. The build says it.
			return "", nil
		}
		return string(content), Explain(err)
	})
	if err != nil {
		return Look{}, err
	}
	return out, nil
}

// Repositories lists what an account reaches.
func (s *Service) Repositories(ctx context.Context, account int64) ([]git.Repository, error) {
	host, err := s.Account(ctx, account)
	if err != nil {
		return nil, err
	}
	found, err := s.Git.Repositories(ctx, host)
	return found, Explain(err)
}

// Branches lists the branches of a repository.
func (s *Service) Branches(ctx context.Context, account int64, text string) ([]string, error) {
	from, err := s.Find(ctx, account, text)
	if err != nil {
		return nil, err
	}
	host, err := s.Host(ctx, from)
	if err != nil {
		return nil, err
	}
	found, err := s.Git.Branches(ctx, host, from.Path)
	return found, Explain(err)
}
