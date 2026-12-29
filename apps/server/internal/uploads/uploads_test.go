package uploads

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/source"
)

func codeOf(err error) string {
	var visible *spec.Error
	if !errors.As(err, &visible) {
		return "not one of the API"
	}
	return visible.Code
}

func archive(t *testing.T, files map[string]string) *bytes.Reader {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for name, content := range files {
		part, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, content)
	}
	_ = writer.Close()
	return bytes.NewReader(out.Bytes())
}

func left(t *testing.T, folder string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(folder, "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestUploads(t *testing.T) {
	dir := t.TempDir()
	f, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.Receive(t.Context(), 1, archive(t, map[string]string{"shop/Dockerfile": "FROM alpine\nEXPOSE 80 53/udp", "shop/web/package.json": "{}", "shop/compose.yml": "services: {}"}))
	if err != nil || !slices.Equal(first.Files(), []string{"Dockerfile", "compose.yml", "web/package.json"}) {
		t.Fatalf("%+v, %v", first, err)
	}
	look, err := Look(t.Context(), first.Code, "")
	if err != nil || !look.Dockerfile || !slices.Equal(look.Ports, []int{80}) || look.Compose != "compose.yml" || !slices.Equal(look.Folders, []string{"web"}) || look.Language != "" {
		t.Errorf("the main folder: %+v, %v", look, err)
	}
	if look, err := Look(t.Context(), first.Code, "web"); err != nil || look.Dockerfile || look.Language != "node" {
		t.Errorf("a folder: %+v, %v", look, err)
	}
	for _, folder := range []string{"nothing", "../..", "Dockerfile"} {
		if _, err := Look(t.Context(), first.Code, folder); codeOf(err) != "request.invalid" {
			t.Errorf("the folder %q: %v", folder, err)
		}
	}
	again, err := f.Receive(t.Context(), 1, archive(t, map[string]string{"Dockerfile": "FROM alpine\nEXPOSE 80 53/udp", "web/package.json": "{}", "compose.yml": "services: {}"}))
	if err != nil || again.Hash != first.Hash || len(left(t, dir)) != 1 {
		t.Errorf("the same code: %v, %v", left(t, dir), err)
	}
	second, err := f.Change(t.Context(), 1, first.Hash, []source.File{{Path: "main.go", Content: []byte("package main")}}, []string{"web"})
	if err != nil || !slices.Equal(second.Files(), []string{"Dockerfile", "compose.yml", "main.go"}) || len(left(t, dir)) != 2 {
		t.Errorf("%+v, %v", second, err)
	}

	// The code of a server is only of that one.
	for name, try := range map[string]func() error{
		"another server": func() error { _, err := f.Open(t.Context(), 2, first.Hash); return err },
		"another base":   func() error { _, err := f.Change(t.Context(), 2, first.Hash, nil, nil); return err },
		"a path":         func() error { _, err := f.Open(t.Context(), 1, "../1/"+first.Hash); return err },
		"nothing":        func() error { _, err := f.Open(t.Context(), 1, ""); return err },
		"a commit":       func() error { _, err := f.Open(t.Context(), 1, first.Hash[:40]); return err },
	} {
		if err := try(); codeOf(err) != "code.gone" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := f.Forget(1); err != nil || len(left(t, dir)) != 0 {
		t.Errorf("%v stays, %v", left(t, dir), err)
	}
}

// zeros never ends.
type zeros struct{}

func (zeros) Read(into []byte) (int, error) { clear(into); return len(into), nil }

func TestUploadsThatFailLeaveNothing(t *testing.T) {
	dir := t.TempDir()
	f, _ := New(dir)
	for want, in := range map[string]io.Reader{
		"code.format":    strings.NewReader("<html>"),
		"code.empty":     archive(t, map[string]string{".git/config": "x"}),
		"code.path":      archive(t, map[string]string{"a/../../b": "x"}),
		"code.damaged":   strings.NewReader("PK\x03\x04 and nothing else"),
		"code.too_large": zeros{},
	} {
		if _, err := f.Receive(t.Context(), 1, in); codeOf(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := f.Change(t.Context(), 1, "", nil, []string{"a"}); codeOf(err) != "code.no_file" {
		t.Errorf("a file that is not there: %v", err)
	}
	if found := left(t, dir); len(found) != 0 {
		t.Errorf("%v stays", found)
	}
	if err := os.WriteFile(filepath.Join(dir, "1", halfDone+"123"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir); err != nil || len(left(t, dir)) != 0 {
		t.Errorf("the panel started again, and %v stays: %v", left(t, dir), err)
	}
}

// Who sends its code slowly only makes the ones of its server wait.
func TestSlowUploads(t *testing.T) {
	f, _ := New(t.TempDir())
	ended := make(chan error)
	var slow []*io.PipeWriter
	for range receiving {
		in, out := io.Pipe()
		slow = append(slow, out)
		go func() {
			_, err := f.Receive(t.Context(), 7, in)
			ended <- err
		}()
		if _, err := out.Write([]byte{0x1f}); err != nil {
			t.Fatal(err)
		}
	}
	code := func() io.Reader { return archive(t, map[string]string{"a": "x"}) }
	if _, err := f.Receive(t.Context(), 7, code()); codeOf(err) != "code.busy" {
		t.Errorf("one more of the same server: %v", err)
	}
	made, err := f.Receive(t.Context(), 1, code())
	if err != nil {
		t.Errorf("one of another server: %v", err)
	}
	if _, err := f.Change(t.Context(), 7, "", []source.File{{Path: "b"}}, nil); err != nil {
		t.Errorf("files of the same server: %v", err)
	}
	for _, out := range slow {
		_ = out.Close()
	}
	for range receiving {
		if err := <-ended; codeOf(err) != "code.format" {
			t.Errorf("a slow one that ended: %v", err)
		}
	}
	if _, err := f.Receive(t.Context(), 7, code()); err != nil || len(f.arriving) != 0 {
		t.Errorf("after them: %v, %v", err, f.arriving)
	}

	// Reading waits for its turn, and not for ever.
	for range atOnce {
		f.busy <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := f.Use(ctx, 1, made.Hash, func(*source.Code) error { return errors.New("it had no turn") }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("reading with others before: %v", err)
	}
	<-f.busy
	if err := f.Use(t.Context(), 1, made.Hash, func(code *source.Code) error { _, _, err := code.Text(t.Context(), "a"); return err }); err != nil || len(f.busy) != atOnce-1 {
		t.Errorf("with its turn: %v", err)
	}
}

func TestOldCodeGoes(t *testing.T) {
	f, _ := New(t.TempDir())
	var hashes []string
	for i := range keepFree + 3 {
		code, err := f.Change(t.Context(), 1, "", []source.File{{Path: strconv.Itoa(i)}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(time.Duration(i-100) * time.Second)
		if err := os.Chtimes(f.file(1, code.Hash), at, at); err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, code.Hash)
	}
	there := func(hash string) bool {
		_, err := os.Stat(f.file(1, hash))
		return err == nil
	}
	if err := f.Clean(1, map[string]bool{hashes[0]: true}); err != nil {
		t.Fatal(err)
	}
	for i, hash := range hashes {
		if want := i != 1 && i != 2; there(hash) != want {
			t.Errorf("the upload %d is there: %v", i, !want)
		}
	}
	f.now = func() time.Time { return time.Now().Add(keepFor) }
	if err := f.Clean(1, map[string]bool{hashes[0]: true}); err != nil || !there(hashes[0]) || there(hashes[5]) {
		t.Errorf("after a day: %v, %v, %v", there(hashes[0]), there(hashes[5]), err)
	}
	if err := f.Clean(7, nil); err != nil {
		t.Errorf("a server without code: %v", err)
	}
}
