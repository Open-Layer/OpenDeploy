package remote_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestOnlyThisPackageUsesSSH goes through the code of the panel and fails if
// another package imports SSH, or one that runs programs. What the panel does
// on another server is then only what this package lets it do. See
// docs/adr/0011-several-servers.md.
func TestOnlyThisPackageUsesSSH(t *testing.T) {
	root := filepath.Join("..", "..")
	checked := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			relative, _ := filepath.Rel(root, path)
			relative = filepath.ToSlash(relative)
			// The tools of the project run on the computer of who builds it.
			if strings.HasSuffix(relative, "_test.go") || strings.HasPrefix(relative, "internal/tools/") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			checked++
			for _, spec := range file.Imports {
				imported, _ := strconv.Unquote(spec.Path.Value)
				switch {
				case strings.HasPrefix(imported, "golang.org/x/crypto/ssh") && !strings.HasPrefix(relative, "internal/remote/"):
					t.Errorf("%s imports %s: only internal/remote uses SSH", relative, imported)
				case imported == "os/exec":
					t.Errorf("%s imports %s: the panel does not run programs", relative, imported)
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
