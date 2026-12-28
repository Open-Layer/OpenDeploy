// Command apigen writes the files that come from the declarations of the
// API: the OpenAPI contract and the TypeScript types of the interface.
//
// Run it with "make generate", which starts it in apps/server.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api"
)

func main() {
	openapi := flag.String("openapi", "../../docs/openapi.json", "where to write the OpenAPI contract")
	typescript := flag.String("typescript", "../web/src/api/schema.ts", "where to write the TypeScript types")
	flag.Parse()

	reg := api.New(api.Dependencies{})
	files := map[string][]byte{
		*openapi:    reg.OpenAPI(),
		*typescript: reg.TypeScript(),
	}
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			fail(err)
		}
		fmt.Println("wrote", path)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "apigen:", err)
	os.Exit(1)
}
