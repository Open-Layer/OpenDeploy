package source

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type entry struct {
	name, content string
	mode          fs.FileMode
}

func zipped(t *testing.T, entries ...entry) string {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, e := range entries {
		header := &zip.FileHeader{Name: e.name, Method: zip.Deflate, Modified: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}
		if e.mode != 0 {
			header.SetMode(e.mode)
		}
		part, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, e.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return write(t, out.Bytes())
}

func tarred(t *testing.T, entries ...entry) string {
	t.Helper()
	var out bytes.Buffer
	compressed := gzip.NewWriter(&out)
	writer := tar.NewWriter(compressed)
	for _, e := range entries {
		header := &tar.Header{Typeflag: tar.TypeReg, Name: e.name, Size: int64(len(e.content)), Mode: int64(e.mode.Perm())}
		switch {
		case e.mode.IsDir():
			header.Typeflag = tar.TypeDir
		case e.mode&fs.ModeSymlink != 0:
			header.Typeflag, header.Linkname, header.Size = tar.TypeSymlink, e.content, 0
		case e.mode&fs.ModeDevice != 0:
			header.Typeflag = tar.TypeBlock
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			if _, err := io.WriteString(writer, e.content); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(writer.Close(), compressed.Close()); err != nil {
		t.Fatal(err)
	}
	return write(t, out.Bytes())
}

func pack(t *testing.T, name string) (*Code, Packed, error) {
	t.Helper()
	in, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	return packed(t, func(out io.Writer) (Packed, error) { return Pack(t.Context(), out, in) })
}

func packed(t *testing.T, do func(io.Writer) (Packed, error)) (*Code, Packed, error) {
	t.Helper()
	name := filepath.Join(t.TempDir(), "packed.tar.gz")
	out, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	info, err := do(out)
	_ = out.Close()
	if err != nil {
		return nil, info, err
	}
	code, err := Open(t.Context(), name)
	if err != nil {
		t.Fatalf("the panel cannot read what it wrote: %v", err)
	}
	return code, info, nil
}

func TestPack(t *testing.T) {
	want := map[string]string{"Dockerfile": "FROM alpine", "web/run.sh": "#!/bin/sh"}
	hashes := map[string]bool{}
	for name, file := range map[string]string{
		"a zip":                  zipped(t, entry{"Dockerfile", "FROM alpine", 0}, entry{"web/run.sh", "#!/bin/sh", 0o755}),
		"a zip of one folder":    zipped(t, entry{"shop-main/Dockerfile", "FROM alpine", 0o600}, entry{"shop-main/web/run.sh", "#!/bin/sh", 0o755}),
		"a zip of a Mac":         zipped(t, entry{"shop/Dockerfile", "FROM alpine", 0o644}, entry{"__MACOSX/shop/._Dockerfile", "x", 0o644}, entry{"shop/.DS_Store", "x", 0o644}, entry{"shop/web/run.sh", "#!/bin/sh", 0o755}),
		"a zip of Windows":       zipped(t, entry{`shop\web\run.sh`, "#!/bin/sh", 0o755}, entry{`shop\Dockerfile`, "FROM alpine", 0}),
		"a tar":                  tarred(t, entry{"./Dockerfile", "FROM alpine", 0o644}, entry{"./web/run.sh", "#!/bin/sh", 0o755}),
		"a tar with its history": tarred(t, entry{"shop/.git/config", "a token", 0o644}, entry{"shop/web/run.sh", "#!/bin/sh", 0o755}, entry{"shop/Dockerfile", "FROM alpine", 0o644}),
	} {
		code, info, err := pack(t, file)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := read(t, code, Part{Folder: "."}); !maps.Equal(got, want) || info.Files != 2 || info.Size != 20 || code.Size() != 20 || len(info.Hash) != 64 {
			t.Errorf("%s: %v, %+v", name, got, info)
		}
		hashes[info.Hash] = true
	}
	if len(hashes) != 1 {
		t.Errorf("the same files have several hashes: %v", hashes)
	}

	_, other, err := pack(t, zipped(t, entry{"Dockerfile", "FROM alpine", 0}, entry{"web/run.sh", "#!/bin/sh", 0o644}))
	if err != nil || hashes[other.Hash] {
		t.Errorf("a file that cannot be executed is another one: %v", err)
	}
	// One file is not inside of anything.
	code, _, err := pack(t, zipped(t, entry{"Dockerfile", "FROM alpine", 0}))
	if err != nil || !code.HasFile("Dockerfile") {
		t.Errorf("only one file: %v", err)
	}
	code, _, err = pack(t, tarred(t, entry{"a", "", fs.ModeDir}, entry{"a/empty", "", fs.ModeDir}, entry{"a/link", "/etc/passwd", fs.ModeSymlink}, entry{"a/b", "x", 0o644}))
	if err != nil || !code.HasFolder("empty") || code.HasFile("link") || !code.HasFile("b") {
		t.Errorf("a folder and a link: %+v, %v", code, err)
	}
}

func TestFilesThatAreNotCode(t *testing.T) {
	short := zipped(t, entry{"a", strings.Repeat("x", 5000), 0})
	content, _ := os.ReadFile(short)
	for name, test := range map[string]struct {
		file string
		want error
	}{
		"nothing":                {write(t, nil), ErrFormat},
		"a page":                 {write(t, []byte("<html>")), ErrFormat},
		"an empty zip":           {zipped(t), ErrFormat},
		"half a zip":             {write(t, content[:len(content)-30]), ErrDamaged},
		"half a tar":             {write(t, []byte{0x1f, 0x8b, 8, 0}), ErrDamaged},
		"only folders":           {tarred(t, entry{"a", "", fs.ModeDir}, entry{"b", "", fs.ModeDir}), ErrEmpty},
		"only what is left out":  {zipped(t, entry{".git/config", "x", 0}), ErrEmpty},
		"above":                  {zipped(t, entry{"a/../../b", "x", 0}), ErrPath},
		"above, inside of a tar": {tarred(t, entry{"../b", "x", 0}), ErrPath},
		"absolute":               {zipped(t, entry{"/etc/passwd", "x", 0}), ErrPath},
		"above in Windows":       {zipped(t, entry{`a\..\..\b`, "x", 0}), ErrPath},
		"twice":                  {zipped(t, entry{"a", "x", 0}, entry{"b", "x", 0}, entry{"a", "y", 0}), ErrPath},
		"through a link":         {tarred(t, entry{"a", "/etc", fs.ModeSymlink}, entry{"a/passwd", "x", 0}, entry{"b", "", 0}), ErrPath},
		"a link over a folder":   {tarred(t, entry{"a/passwd", "x", 0}, entry{"a", "/etc", fs.ModeSymlink}, entry{"b", "", 0}), ErrPath},
		"a device":               {tarred(t, entry{"disk", "", fs.ModeDevice}), ErrDamaged},
		"a long path":            {tarred(t, entry{strings.Repeat("a/", 300) + "b", "x", 0}, entry{"b", "", 0}), ErrTooLarge},
	} {
		if _, _, err := pack(t, test.file); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnArchiveOfNothingThatGrows(t *testing.T) {
	var out bytes.Buffer
	compressed, _ := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	writer := tar.NewWriter(compressed)
	// The header is enough to know it.
	if err := writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "zeros", Size: maxUploaded + 1}); err != nil {
		t.Fatal(err)
	}
	_ = writer.Flush()
	_ = compressed.Close()
	if _, _, err := pack(t, write(t, out.Bytes())); !errors.Is(err, ErrTooLarge) && !errors.Is(err, ErrDamaged) {
		t.Errorf("a tar: %v", err)
	}
	var list bytes.Buffer
	list.WriteString("PK\x03\x04")
	list.Write(bytes.Repeat([]byte("PK\x01\x02"), 2*maxFiles+1))
	if _, _, err := pack(t, write(t, list.Bytes())); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a zip with too many files: %v", err)
	}
}

// A small archive can have names that fill the memory of the panel.
func TestAnArchiveOfNames(t *testing.T) {
	name := strings.Repeat("\x01", 200) + "/"
	name = strings.Repeat(name, 19)
	var entries []entry
	for i := range maxUploadedPaths/len(name) + 1 {
		entries = append(entries, entry{fmt.Sprintf("%06d%s", i, name), "", fs.ModeDir})
	}
	file := tarred(t, entries...)
	info, err := os.Stat(file)
	if err != nil || info.Size() > 1<<20 {
		t.Fatalf("the file is not small: %d, %v", info.Size(), err)
	}
	if _, _, err := pack(t, file); !errors.Is(err, ErrTooLarge) {
		t.Errorf("%v", err)
	}
}

func TestChange(t *testing.T) {
	change := func(base *Code, files []File, removed ...string) (*Code, Packed, error) {
		return packed(t, func(out io.Writer) (Packed, error) { return Change(t.Context(), out, base, files, removed) })
	}
	first, one, err := change(nil, []File{{Path: "Dockerfile", Content: []byte("FROM alpine")}, {Path: "./src/main.go", Content: []byte("package main")}, {Path: "src/run", Executable: true}, {Path: "old/a"}, {Path: "old/b"}})
	if err != nil || one.Files != 5 || !slices.Equal(first.Files(), []string{"Dockerfile", "old/a", "old/b", "src/main.go", "src/run"}) {
		t.Fatalf("new code: %+v, %v", one, err)
	}
	if got := first.Entries("."); !slices.Equal(got, []Entry{{Name: "Dockerfile"}, {Name: "old", Folder: true}, {Name: "src", Folder: true}}) {
		t.Errorf("the main folder has %v", got)
	}
	if got := first.Entries("src"); !slices.Equal(got, []Entry{{Name: "main.go"}, {Name: "run"}}) {
		t.Errorf("a folder has %v", got)
	}
	second, two, err := change(first, []File{{Path: "src/main.go", Content: []byte("package other")}, {Path: "old", Content: []byte("a file now")}}, "old")
	if err != nil || two.Hash == one.Hash || !maps.Equal(read(t, second, Part{Folder: "."}), map[string]string{"Dockerfile": "FROM alpine", "src/main.go": "package other", "src/run": "", "old": "a file now"}) {
		t.Fatalf("changed code: %+v, %v", two, err)
	}
	_, back, err := change(second, []File{{Path: "src/main.go", Content: []byte("package main")}, {Path: "old/a"}, {Path: "old/b"}}, "old")
	if err != nil || back.Hash != one.Hash {
		t.Errorf("the same files have another hash: %v", err)
	}

	for name, test := range map[string]struct {
		base    *Code
		files   []File
		removed []string
		want    error
	}{
		"nothing":                   {nil, nil, nil, ErrEmpty},
		"everything goes":           {first, nil, []string{"Dockerfile", "src", "old"}, ErrEmpty},
		"above":                     {nil, []File{{Path: "../a"}}, nil, ErrPath},
		"absolute":                  {nil, []File{{Path: "/etc/a"}}, nil, ErrPath},
		"a folder":                  {nil, []File{{Path: "a/"}}, nil, ErrPath},
		"the history of Git":        {nil, []File{{Path: ".git/config"}}, nil, ErrPath},
		"twice":                     {nil, []File{{Path: "a"}, {Path: "./a"}}, nil, ErrPath},
		"over a folder":             {first, []File{{Path: "src"}}, nil, ErrPath},
		"inside of a file":          {first, []File{{Path: "Dockerfile/a"}}, nil, ErrPath},
		"without what is not there": {first, nil, []string{"nothing"}, ErrNoFile},
		"without nothing":           {nil, []File{{Path: "a"}}, []string{"a"}, ErrNoFile},
		"without everything":        {first, []File{{Path: "a"}}, []string{"."}, ErrNoFile},
	} {
		if _, _, err := change(test.base, test.files, test.removed...); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
