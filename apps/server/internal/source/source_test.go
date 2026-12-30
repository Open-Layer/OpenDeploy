package source

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git/gittest"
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
	code, err := Open(t.Context(), write(t, gittest.Archive("shop-abc", files)))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// read returns the files of a part.
func read(t *testing.T, code *Code, part Part) map[string]string {
	t.Helper()
	var archive bytes.Buffer
	if err := code.Write(t.Context(), &archive, part); err != nil {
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
	if text, found, err := code.Text(t.Context(), "./web/index.html"); text != "hello" || !found || err != nil {
		t.Errorf("a file is %q, %v, %v", text, found, err)
	}
	if _, found, err := code.Text(t.Context(), "nothing"); found || err != nil {
		t.Errorf("a file that is not there: %v, %v", found, err)
	}
	if got := read(t, code, Part{Folder: "web", UID: 7, GID: 8}); !maps.Equal(got, map[string]string{"index.html": "hello", "deep/a.sh": "echo"}) {
		t.Errorf("a folder has %v", got)
	}
	if err := code.Write(t.Context(), io.Discard, Part{Folder: "nothing"}); !errors.Is(err, ErrNoFolder) {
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
		rules, err := ReadIgnore(pattern)
		if err != nil {
			t.Error(err)
		}
		for name, want := range paths {
			if rules.LeavesOut(name) != want {
				t.Errorf("%q leaves %s out: %v", pattern, name, !want)
			}
		}
	}
	// A pattern of somebody else cannot take forever.
	rules, err := ReadIgnore(strings.Repeat("**/", maxPieces-1) + "x")
	if err != nil {
		t.Fatal(err)
	}
	rules.LeavesOut(strings.Repeat("a/", 1000) + "b")
	// And one that has too many is not used in part: the image could have what
	// the rest leaves out.
	if _, err := ReadIgnore(strings.Repeat("**/a\n", maxPieces)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too many lines: %v", err)
	}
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
		if _, err := Open(t.Context(), file); !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	code, err := Open(t.Context(), archive(t,
		tar.Header{Typeflag: tar.TypeSymlink, Name: "x/link", Linkname: "/etc/passwd"},
		tar.Header{Typeflag: tar.TypeLink, Name: "x/hard", Linkname: "x/link"},
		tar.Header{Typeflag: tar.TypeChar, Name: "x/device"},
	))
	if err != nil || len(code.files) != 0 || code.HasFile("link") {
		t.Errorf("%+v, %v", code, err)
	}
	if _, found, err := code.Text(t.Context(), "link"); found || err != nil {
		t.Errorf("the panel followed a link: %v", err)
	}
	var out bytes.Buffer
	if err := code.Write(t.Context(), &out, Part{Folder: "."}); err != nil || bytes.Contains(out.Bytes(), []byte("hard")) || bytes.Contains(out.Bytes(), []byte("device")) || !bytes.Contains(out.Bytes(), []byte("/etc/passwd")) {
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
	got, err := ReadDockerfile(text, map[string]string{"VERSION": "26"})
	want := Dockerfile{
		Syntax: "docker/dockerfile:1", Images: []string{"node:26-alpine", "ghcr.io/other/tools:1", "nginx:1.29", "busybox:stable"},
		Ports: []string{"8080/tcp", "8443/tcp", "53/udp"}, Stages: []string{"build", "test"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v, %v\nwant %+v", got, err, want)
	}
	if got, _ := ReadDockerfile("FROM scratch\r\nEXPOSE 80\r\n", nil); len(got.Images) != 0 || !slices.Equal(got.Ports, []string{"80/tcp"}) {
		t.Errorf("read %+v", got)
	}
	if _, err := ReadDockerfile("", nil); err != nil {
		t.Error(err)
	}
}

// What only looks like the start of a text, or a text that does not end, hides no
// image from the panel.
func TestTheTextsOfADockerfile(t *testing.T) {
	for _, test := range []struct {
		step string
		want []string
	}{
		{"RUN echo $((1 << SHIFT))", []string{"base:1", "last:1"}},
		{"RUN cat <<< \"text\" > /x", []string{"base:1", "last:1"}},
		{"RUN cat <<EOF", []string{"base:1", "last:1"}},
		{"RUN echo '<<EOF'\nFROM other:1\nEOF", []string{"base:1", "other:1", "last:1"}},
		{"RUN cat <<EOF > /x\nFROM no:1\nEOF", []string{"base:1", "last:1"}},
		{"COPY <<-'EOF' /x\nFROM no:1\n\tEOF", []string{"base:1", "last:1"}},
		{"RUN cat <<EOF\nFROM no:1\n\tEOF\nEOF", []string{"base:1", "last:1"}},
		{"RUN 3<<one cat <<\"two\"\nFROM no:1\none\nFROM no:2\ntwo", []string{"base:1", "last:1"}},
		{"RUN --mount=type=bind,FROM=tools:1,target=/x true", []string{"base:1", "tools:1", "last:1"}},
		{`RUN --mount="type=bind","from=tools:1",target=/x true`, []string{"base:1", "tools:1", "last:1"}},
	} {
		got, err := ReadDockerfile("FROM base:1 AS first\n"+test.step+"\nFROM last:1\nEXPOSE 80\n", nil)
		if err != nil || !slices.Equal(got.Images, test.want) || !slices.Equal(got.Ports, []string{"80/tcp"}) {
			t.Errorf("%q: %q %q, %v, want %q", test.step, got.Images, got.Ports, err, test.want)
		}
	}
}

// A few lines of a Dockerfile cannot fill the memory of the panel.
func TestDockerfileThatGrows(t *testing.T) {
	text := "FROM a\nENV A0=xxxxxxxxxx\n"
	for i := 1; i <= 30; i++ {
		text += fmt.Sprintf("ENV A%d=%s\n", i, strings.Repeat(fmt.Sprintf("${A%d}", i-1), 10))
	}
	text += "EXPOSE ${A30:-80}\n"
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got, err := ReadDockerfile(text, nil)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; err != nil || !slices.Equal(got.Ports, []string{"80/tcp"}) || used > 32<<20 {
		t.Errorf("read %+v, %v, with %d bytes", got, err, used)
	}
	if _, err := ReadDockerfile(strings.Repeat("FROM a AS b\n", 1000), nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a thousand stages: %v", err)
	}
}

// Archives that a server makes to fill the memory of the panel, or to keep it
// busy.
func TestArchivesThatAreTooLarge(t *testing.T) {
	file := func(name string) tar.Header {
		return tar.Header{Typeflag: tar.TypeReg, Name: "x/" + name, Format: tar.FormatPAX}
	}
	var folders []tar.Header
	for i := range 1000 {
		folders = append(folders, file(fmt.Sprintf("%d/%sf", i, strings.Repeat("a/", 250))))
	}
	for name, headers := range map[string][]tar.Header{
		"a long path":       {file(strings.Repeat("a", maxPath))},
		"a deep path":       {file(strings.Repeat("a/", maxDepth+1) + "f")},
		"a long link":       {{Typeflag: tar.TypeSymlink, Name: "x/link", Linkname: strings.Repeat("a", maxPath+1), Format: tar.FormatPAX}},
		"too many folders":  folders,
		"one that is large": {{Typeflag: tar.TypeReg, Name: "x/f", Size: 0}, file("a"), file(strings.Repeat("b", maxPath+1))},
	} {
		if _, err := Open(t.Context(), archive(t, headers...)); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Reading the code ends when somebody stops the build.
func TestCodeStops(t *testing.T) {
	name := write(t, gittest.Archive("shop-abc", map[string]string{"a": "1", "b": "2"}))
	code, err := Open(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Open(ctx, name); !errors.Is(err, context.Canceled) {
		t.Errorf("open: %v", err)
	}
	if _, _, err := code.Text(ctx, "a"); !errors.Is(err, context.Canceled) {
		t.Errorf("text: %v", err)
	}
	if err := code.Write(ctx, io.Discard, Part{Folder: "."}); !errors.Is(err, context.Canceled) {
		t.Errorf("write: %v", err)
	}
}

func FuzzDockerfile(f *testing.F) {
	f.Add("FROM a\nRUN <<A\n", "x\n!y")
	f.Add("ARG A=${A:-${B}}\nFROM $A\\\n", "[")
	f.Fuzz(func(_ *testing.T, dockerfile, ignore string) {
		_, _ = ReadDockerfile(dockerfile, nil)
		rules, _ := ReadIgnore(ignore)
		rules.LeavesOut("a/b/c")
	})
}
