package api

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
)

// The files that come from the declarations, relative to this directory.
var generated = map[string]func(*spec.Registry) []byte{
	"../../../../docs/openapi.json":  (*spec.Registry).OpenAPI,
	"../../../web/src/api/schema.ts": (*spec.Registry).TypeScript,
}

// TestGeneratedFilesAreUpToDate fails when the contract or the types of the
// interface are not what the declarations produce. A change of the API then
// always shows in the contract of the same commit.
func TestGeneratedFilesAreUpToDate(t *testing.T) {
	for path, produce := range generated {
		want := produce(New(Dependencies{}))
		got, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			t.Errorf("%s: %v; run \"make generate\"", path, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is not what the declarations of the API produce; run \"make generate\"", path)
		}
	}
}

// TestEveryOperationDeclaresItsPermission is the deny-by-default rule of
// docs/adr/0006-security-model.md: nothing answers without a permission.
func TestEveryOperationDeclaresItsPermission(t *testing.T) {
	operations := New(Dependencies{}).Operations()
	if len(operations) == 0 {
		t.Fatal("the API has no operations")
	}
	for _, op := range operations {
		if op.Permission == "" {
			t.Errorf("%s has no permission", op.ID)
		}
	}
}
