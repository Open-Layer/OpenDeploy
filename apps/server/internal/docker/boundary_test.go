package docker_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The SDK of Docker and the libraries that come with it.
var sdk = []string{
	"github.com/moby/",
	"github.com/docker/",
	"github.com/containerd/",
	"github.com/opencontainers/",
	"github.com/distribution/",
}

// TestOnlyThisPackageTalksToDocker goes through the code of the panel and
// fails if a package other than this one imports the SDK of Docker. The rest
// of the code uses the Engine interface, so its tests need no Docker, and
// another engine can take its place.
//
// See docs/adr/0004-architecture-and-repository-layout.md.
func TestOnlyThisPackageTalksToDocker(t *testing.T) {
	root := filepath.Join("..", "..")
	checked := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			relative, _ := filepath.Rel(root, path)
			relative = filepath.ToSlash(relative)
			// This package is the one that may use the SDK. Its fake, for
			// the tests of the others, must not.
			if filepath.ToSlash(filepath.Dir(relative)) == "internal/docker" {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			checked++
			for _, spec := range file.Imports {
				imported, _ := strconv.Unquote(spec.Path.Value)
				for _, prefix := range sdk {
					if strings.HasPrefix(imported, prefix) {
						t.Errorf("%s imports %s: only internal/docker talks to Docker", relative, imported)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked < 10 {
		t.Fatalf("only %d files were checked: the test is looking in the wrong place", checked)
	}
}
