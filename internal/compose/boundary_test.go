package compose_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestOnlyThisPackageUsesTheParser goes through the code of the panel and
// fails if another package imports the parser of Compose files. The parser
// can open files and read the environment, and this package is where all of
// that is turned off.
//
// See docs/adr/0009-docker-compose.md.
func TestOnlyThisPackageUsesTheParser(t *testing.T) {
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
			if filepath.ToSlash(filepath.Dir(relative)) == "internal/compose" {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			checked++
			for _, spec := range file.Imports {
				imported, _ := strconv.Unquote(spec.Path.Value)
				if strings.HasPrefix(imported, "github.com/compose-spec/") {
					t.Errorf("%s imports %s: only internal/compose reads Compose files", relative, imported)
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
