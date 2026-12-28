package source

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/internal/git/gittest"
)

func write(t *testing.T, content []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "code.tar.gz")
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func open(t *testing.T, files map[string]string) *Code {
	t.Helper()
	code, err := Open(write(t, gittest.Archive("shop-abc", files)))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// read returns the files of a part.
func read(t *testing.T, code *Code, part Part) map[string]string {
	t.Helper()
	var archive bytes.Buffer
	if err := code.Write(&archive, part); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	reader := tar.NewReader(&archive)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Uid != part.UID || header.Gid != part.GID {
			t.Errorf("%s is of %d:%d", header.Name, header.Uid, header.Gid)
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		out[header.Name] = string(content)
	}
}

func TestCode(t *testing.T) {
	code := open(t, map[string]string{"Dockerfile": "FROM a", "web/index.html": "hello", "web/deep/a.sh": "echo", "api/main.go": "package main"})
	if !code.HasFolder(".") || !code.HasFolder("web/deep") || !code.HasFolder("./web/") || code.HasFolder("webs") || code.HasFolder("Dockerfile") {
		t.Errorf("the folders are %v", code.folders)
	}
	if !code.HasFile("web/deep/a.sh") || code.HasFile("web") || code.HasFile("../Dockerfile") {
		t.Errorf("the files are %v", code.files)
	}
	if text, found, err := code.Text("./web/index.html"); text != "hello" || !found || err != nil {
		t.Errorf("a file is %q, %v, %v", text, found, err)
	}
	if _, found, err := code.Text("nothing"); found || err != nil {
		t.Errorf("a file that is not there: %v, %v", found, err)
	}
	if got := read(t, code, Part{Folder: "web", UID: 7, GID: 8}); !maps.Equal(got, map[string]string{"index.html": "hello", "deep/a.sh": "echo"}) {
		t.Errorf("a folder has %v", got)
	}
	if err := code.Write(io.Discard, Part{Folder: "nothing"}); !errors.Is(err, ErrNoFolder) {
		t.Errorf("a folder that is not there: %v", err)
	}
}

func TestDockerignore(t *testing.T) {
	files := map[string]string{
		".dockerignore": "# comment\n\n  node_modules  \n**/*.log\n/secret.txt\ndocs/**\n!docs/keep.md\nDockerfile\n.git*\n",
		"Dockerfile":    "FROM a", "app.js": "", "debug.log": "", "a/b/other.log": "", "node_modules/x/index.js": "", "web/node_modules/y.js": "",
		"secret.txt": "", "web/secret.txt": "", "docs/a.md": "", "docs/deep/b.md": "", "docs/keep.md": "", ".gitignore": "",
	}
	got := slices.Sorted(maps.Keys(read(t, open(t, files), Part{Folder: ".", Dockerfile: "Dockerfile"})))
	want := []string{".dockerignore", "Dockerfile", "app.js", "docs/keep.md", "web/node_modules/y.js", "web/secret.txt"}
	if !slices.Equal(got, want) {
		t.Errorf("the build receives %q\nwant %q", got, want)
	}
	// Buildpacks do not have it.
	if got := read(t, open(t, files), Part{Folder: "."}); len(got) != len(files) {
		t.Errorf("without a Dockerfile, it receives %d of %d", len(got), len(files))
	}

	// The one of the Dockerfile wins, and a Dockerfile can be outside.
	files = map[string]string{"docker/web": "FROM a", "docker/web.dockerignore": "*\n!src", "web/.dockerignore": "src", "web/src/a.js": "a", "web/b.js": "b"}
	part := Part{Folder: "web", Dockerfile: "docker/web"}
	if got := read(t, open(t, files), part); !maps.Equal(got, map[string]string{part.DockerfileIn(): "FROM a", "src/a.js": "a"}) {
		t.Errorf("it receives %v", got)
	}
	if in := (Part{Folder: "web", Dockerfile: "web/docker/Dockerfile"}).DockerfileIn(); in != "docker/Dockerfile" {
		t.Errorf("the Dockerfile is in %s", in)
	}
}

func TestIgnorePatterns(t *testing.T) {
	for pattern, paths := range map[string]map[string]bool{
		"**":           {"a": true, "a/b": true},
		"**/b":         {"b": true, "a/b": true, "a/c/b": true, "a/bc": false},
		"a/**/z":       {"a/z": true, "a/b/c/z": true, "z": false},
		"*/temp*":      {"a/temporary.txt": true, "temporary.txt": false, "a/b/temp": false},
		"temp?":        {"tempa": true, "temp": false},
		"[ab].txt":     {"a.txt": true, "c.txt": false},
		"./a":          {"a": true, "b/a": false},
		"../a":         {"a": true},
		"a/":           {"a/b": true},
		"[":            {"[": false},
		"!a":           {"a": false},
		".":            {"a": false},
		"a\n!a/b\na/b": {"a/b": true, "a/c": true},
	} {
		rules := readIgnore(pattern)
		for name, want := range paths {
			if rules.leaveOut(name) != want {
				t.Errorf("%q leaves %s out: %v", pattern, name, !want)
			}
		}
	}
	// A pattern of somebody else cannot take forever.
	readIgnore(strings.Repeat("**/", 5000) + "x").leaveOut(strings.Repeat("a/", 1000) + "b")
}

func archive(t *testing.T, headers ...tar.Header) string {
	t.Helper()
	var out bytes.Buffer
	compressed := gzip.NewWriter(&out)
	writer := tar.NewWriter(compressed)
	for _, header := range headers {
		if err := writer.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
	}
	_ = writer.Close()
	_ = compressed.Close()
	return write(t, out.Bytes())
}

func TestArchivesThatAreNotOfGit(t *testing.T) {
	for name, file := range map[string]string{
		"nothing":       write(t, nil),
		"another thing": write(t, []byte("<html>")),
		"above":         archive(t, tar.Header{Typeflag: tar.TypeReg, Name: "x/../../etc/passwd"}),
		"absolute":      archive(t, tar.Header{Typeflag: tar.TypeReg, Name: "/etc/passwd"}),
	} {
		if _, err := Open(file); !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	code, err := Open(archive(t,
		tar.Header{Typeflag: tar.TypeSymlink, Name: "x/link", Linkname: "/etc/passwd"},
		tar.Header{Typeflag: tar.TypeLink, Name: "x/hard", Linkname: "x/link"},
		tar.Header{Typeflag: tar.TypeChar, Name: "x/device"},
	))
	if err != nil || len(code.files) != 0 || code.HasFile("link") {
		t.Errorf("%+v, %v", code, err)
	}
	if _, found, err := code.Text("link"); found || err != nil {
		t.Errorf("the panel followed a link: %v", err)
	}
	var out bytes.Buffer
	if err := code.Write(&out, Part{Folder: "."}); err != nil || bytes.Contains(out.Bytes(), []byte("hard")) || bytes.Contains(out.Bytes(), []byte("device")) || !bytes.Contains(out.Bytes(), []byte("/etc/passwd")) {
		t.Errorf("the build receives %d bytes, %v", out.Len(), err)
	}
}

func TestReadDockerfile(t *testing.T) {
	const text = `# syntax=docker/dockerfile:1
# escape=\
ARG VERSION=24
ARG BASE="node:${VERSION}-alpine"
FROM --platform=$BUILDPLATFORM ${BASE} AS Build
WORKDIR /app
RUN <<EOF
FROM not-an-image
EOF
RUN --mount=type=bind,from=ghcr.io/other/tools:1,target=/x npm ci && \
    # a comment
    npm run build
EXPOSE 9999
FROM build AS test
from nginx:${NGINX:-1.29}
COPY --from=build /app /usr/share/nginx/html
COPY --from=0 /app /x
COPY --from=busybox:stable /bin/busybox /b
ENV PORT=8080
EXPOSE $PORT 8443/TCP 53/udp nothing
`
	got := ReadDockerfile(text, map[string]string{"VERSION": "26"})
	want := Dockerfile{
		Syntax: "docker/dockerfile:1", Images: []string{"node:26-alpine", "ghcr.io/other/tools:1", "nginx:1.29", "busybox:stable"},
		Ports: []string{"8080/tcp", "8443/tcp", "53/udp"}, Stages: []string{"build", "test"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v\nwant %+v", got, want)
	}
	if got := ReadDockerfile("FROM scratch\r\nEXPOSE 80\r\n", nil); len(got.Images) != 0 || !slices.Equal(got.Ports, []string{"80/tcp"}) {
		t.Errorf("read %+v", got)
	}
	ReadDockerfile("", nil)
}

func FuzzDockerfile(f *testing.F) {
	f.Add("FROM a\nRUN <<A\n", "x\n!y")
	f.Add("ARG A=${A:-${B}}\nFROM $A\\\n", "[")
	f.Fuzz(func(_ *testing.T, dockerfile, ignore string) {
		ReadDockerfile(dockerfile, nil)
		readIgnore(ignore).leaveOut("a/b/c")
	})
}
