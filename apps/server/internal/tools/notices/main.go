// Command notices writes THIRD_PARTY_NOTICES.txt: the licenses of the
// third-party software in the image of OpenDeploy. Those licenses ask for
// their text to go with every copy.
//
// Run it with "make notices", which starts it in apps/server, before a
// release. The file has no versions, so an update of a dependency does not
// change it. A test fails when something new is in the image, and the file does
// not have it.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const output = "THIRD_PARTY_NOTICES.txt"

//go:embed musl-COPYRIGHT.txt
var musl string

const authorities = `The file /etc/ssl/certs/ca-certificates.crt is subject to the terms of the
Mozilla Public License, v. 2.0. You can obtain a copy of it at
https://mozilla.org/MPL/2.0/.

It comes from certdata.txt, of the source code of Mozilla. The package
ca-certificates of Alpine Linux has that source and the programs that turn it
into this file: https://gitlab.alpinelinux.org/alpine/ca-certificates.`

// component is a piece of software with its license.
type component struct {
	name string
	// dir has the files of the license. Without it, text is the license.
	dir  string
	text string
}

func main() {
	// The root of the repository.
	root := filepath.Join("..", "..")
	content, err := notices(root)
	if err == nil {
		err = os.WriteFile(filepath.Join(root, output), []byte(content), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
	fmt.Println("wrote", output)
}

// components lists what the image contains, besides the code of the project.
func components(root string) ([]component, error) {
	server := filepath.Join(root, "apps", "server")
	found := []component{
		{name: "musl, the C library", text: musl},
		{name: "The certificate authorities of Mozilla, as Alpine Linux packages them", text: authorities},
		{name: "SQLite", text: "SQLite is in the public domain. See https://sqlite.org/copyright.html."},
	}
	goroot, err := run(server, "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	found = append(found, component{name: "Go, its standard library and its runtime", dir: strings.TrimSpace(goroot)})

	// The modules of the binary of the image, whatever system this runs on.
	modules, err := run(server, "list", "-deps", "-f", `{{with .Module}}{{if not .Main}}{{.Path}}{{"\t"}}{{.Dir}}{{end}}{{end}}`, "./cmd/opendeploy")
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(modules) {
		name, dir, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if name != "" && !slices.ContainsFunc(found, func(c component) bool { return c.name == name }) {
			found = append(found, component{name: name, dir: dir})
		}
	}

	packages, err := webPackages(root)
	if err != nil {
		return nil, err
	}
	found = append(found, packages...)
	slices.SortFunc(found, func(a, b component) int { return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)) })
	return found, nil
}

// webPackages lists the packages whose code is in the interface.
func webPackages(root string) ([]component, error) {
	content, err := os.ReadFile(filepath.Join(root, "apps", "web", "package-lock.json"))
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]struct {
			Dev bool `json:"dev"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(content, &lock); err != nil {
		return nil, err
	}
	var found []component
	for path, p := range lock.Packages {
		name, isPackage := strings.CutPrefix(path, "node_modules/")
		// Tailwind CSS only runs in the build, but its base styles are in
		// the interface.
		if isPackage && (!p.Dev || name == "tailwindcss") {
			found = append(found, component{name: name, dir: filepath.Join(root, "apps", "web", path)})
		}
	}
	return found, nil
}

// license reads the license of a component.
func (c component) license() (string, error) {
	if c.dir == "" {
		return strings.TrimSpace(c.text), nil
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return "", err
	}
	var texts []string
	for _, entry := range entries {
		name := strings.ToUpper(entry.Name())
		// LICENSE.docs is the license of a documentation that is not here.
		if entry.IsDir() || name == "LICENSE.DOCS" {
			continue
		}
		if strings.HasPrefix(name, "LICENSE") || strings.HasPrefix(name, "NOTICE") || strings.HasPrefix(name, "PATENTS") {
			content, err := os.ReadFile(filepath.Join(c.dir, entry.Name()))
			if err != nil {
				return "", err
			}
			texts = append(texts, strings.TrimSpace(strings.ReplaceAll(string(content), "\r\n", "\n")))
		}
	}
	if len(texts) == 0 {
		return "", fmt.Errorf("%s has no license in %s", c.name, c.dir)
	}
	return strings.Join(texts, "\n\n"), nil
}

// notices writes the document. Components with the same text share it.
func notices(root string) (string, error) {
	found, err := components(root)
	if err != nil {
		return "", err
	}
	names := map[string][]string{}
	var order []string
	for _, c := range found {
		text, err := c.license()
		if err != nil {
			return "", err
		}
		if names[text] == nil {
			order = append(order, text)
		}
		names[text] = append(names[text], c.name)
	}
	var out strings.Builder
	out.WriteString("The image of OpenDeploy contains the software below, each one with its own\nlicense. \"make notices\" writes this file.\n")
	for _, text := range order {
		out.WriteString("\n" + strings.Repeat("=", 80) + "\n")
		for _, name := range names[text] {
			out.WriteString("* " + name + "\n")
		}
		out.WriteString(strings.Repeat("-", 80) + "\n\n" + text + "\n")
	}
	return out.String(), nil
}

func run(root string, args ...string) (string, error) {
	command := exec.Command("go", args...)
	command.Dir = root
	command.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=1")
	result, err := command.Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		return "", fmt.Errorf("go %s: %s", strings.Join(args, " "), failed.Stderr)
	}
	return string(result), err
}
