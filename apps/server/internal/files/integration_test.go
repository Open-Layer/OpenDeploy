//go:build integration

package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
)

func TestMain(m *testing.M) { os.Exit(dockertest.Run(m)) }

// The programs of a real container say what a volume has, with any name.
func TestIntegrationFiles(t *testing.T) {
	engine := dockertest.Real(t)
	defer func() { _ = engine.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	image, err := engine.CopierImage(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	name := "opendeploy-test-files-" + strings.ToLower(rand.Text()[:8])
	defer func() {
		_ = engine.RemoveVolume(ctx, name, docker.ChangeOptions{AllowHostAccess: true})
		_, _ = engine.RemoveImage(ctx, image, true)
	}()
	writer, err := engine.OpenCopier(ctx, docker.CopierSpec{Image: image, Owner: "tests", Volume: name, Create: true, Write: true}, docker.ChangeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	const fill = `cd /volume && mkdir -p sub/deep empty && printf 'a = 1\n' > sub/app.conf && printf '\000\001' > data.bin && ln -s /etc/passwd out && ln -s sub in && mkfifo queue && printf x > "$(printf 'new\nline')" && printf y > "it's; \$(id) & \"q\"" && printf z > -n
mkdir many && cd many && seq 1 2100 | xargs touch && cd .. && head -c 3000000 /dev/urandom > large && chown 999:998 sub/app.conf && chmod 0400 sub/app.conf && touch -d '2020-01-02 03:04:05' sub/app.conf && md5sum large`
	var sum bytes.Buffer
	code, said, err := writer.Stream(ctx, []string{"sh", "-c", fill}, nil, &sum)
	writer.Close()
	if err != nil || code != 0 {
		t.Fatalf("the files of the test: %d %s %v", code, said, err)
	}

	s := New(func(ctx context.Context, volume string, access bool) (docker.Copier, error) {
		return engine.OpenCopier(ctx, docker.CopierSpec{Image: image, Owner: "tests", Volume: volume}, docker.ChangeOptions{AllowHostAccess: access})
	})
	at := func(path string) Place { return Place{Volume: name, Path: path} }
	entries, more, err := s.List(ctx, at("/"))
	if err != nil || more {
		t.Fatal(more, err)
	}
	kinds := map[string]string{}
	for _, e := range entries {
		kinds[e.Name] = e.Kind + e.Target
	}
	for file, want := range map[string]string{
		"sub": Folder, "empty": Folder, "data.bin": File, "out": Link + "/etc/passwd", "in": Link + "sub", "queue": Other, "new\nline": File, "it's; $(id) & \"q\"": File, "-n": File, "large": File, "many": Folder,
	} {
		if kinds[file] != want {
			t.Errorf("%q is %q, want %q", file, kinds[file], want)
		}
	}
	if len(entries) != 11 {
		t.Errorf("the main folder has %d: %v", len(entries), kinds)
	}
	if entries, more, err := s.List(ctx, at("/many")); err != nil || !more || len(entries) != maxEntries {
		t.Errorf("a large folder has %d, more %v: %v", len(entries), more, err)
	}
	if entries, _, err := s.List(ctx, at("/empty")); err != nil || len(entries) != 0 {
		t.Errorf("an empty folder has %v: %v", entries, err)
	}

	conf, err := s.Read(ctx, at("/sub/app.conf"))
	if err != nil || conf.Content != "a = 1\n" || conf.UID != 999 || conf.GID != 998 || conf.Mode != "0400" || conf.Changed.Year() != 2020 {
		t.Errorf("a file is %+v: %v", conf, err)
	}
	for file, want := range map[string]string{"/new\nline": "x", "/it's; $(id) & \"q\"": "y", "/-n": "z"} {
		if got, err := s.Read(ctx, at(file)); err != nil || got.Content != want {
			t.Errorf("%q has %q: %v", file, got.Content, err)
		}
	}
	if got, err := s.Read(ctx, at("/data.bin")); err != nil || !got.Binary {
		t.Errorf("a binary file is %+v: %v", got, err)
	}
	for file, want := range map[string]error{"/queue": ErrNotFile, "/out": ErrNotFile, "/nothing": ErrMissing, "/data.bin/x": ErrMissing, "/../etc/passwd": ErrMissing} {
		if got, err := s.Read(ctx, at(file)); !errors.Is(err, want) {
			t.Errorf("%s is %+v: %v, want %v", file, got, err, want)
		}
	}
	var content bytes.Buffer
	if err := s.Download(ctx, at("/large"), func(Entry) io.Writer { return &content }); err != nil || content.Len() != 3000000 {
		t.Errorf("the download has %d bytes: %v", content.Len(), err)
	}
	if err := engine.RemoveVolume(ctx, name, docker.ChangeOptions{}); err != nil {
		t.Errorf("something still uses the volume: %v", err)
	}
}
