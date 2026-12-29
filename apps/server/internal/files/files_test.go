package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
)

// volume answers as find and head do in a container. Its names are from the main
// folder, and a folder has no content.
type volume map[string]string

const folder = "\x00folder"

func line(kind, size, name, target string) string {
	return strings.Join([]string{kind, size, "1798416000.1234567890", "644", "999", "998", name, target}, "\x00") + "\x00"
}

func (v volume) stream(_ context.Context, _ *dockertest.Copier, command []string, _ io.Reader, output io.Writer) (int, string, error) {
	describe := func(name, content string) string {
		target, isLink := strings.CutPrefix(content, "\x00link:")
		switch {
		case content == folder:
			return line("d", "4096", name, "")
		case isLink:
			return line("l", "9", name, target)
		case content == "\x00queue":
			return line("p", "0", name, "")
		}
		return line("f", strconv.Itoa(len(content)), name, "")
	}
	if command[0] == "head" {
		content, size := v[command[3]], 0
		_, _ = fmt.Sscan(command[2], &size)
		_, err := io.WriteString(output, content[:min(size, len(content))])
		return 0, "", err
	}
	own, found := v[command[1]]
	if !found {
		return 1, "find: ‘" + command[1] + "’: No such file or directory", nil
	}
	if _, err := io.WriteString(output, describe("", own)); err != nil {
		return 0, "", err
	}
	for name, content := range v {
		rest, below := strings.CutPrefix(name, command[1]+"/")
		if command[3] == "0" || !below || strings.Contains(rest, "/") {
			continue
		}
		if _, err := io.WriteString(output, describe(rest, content)); err != nil {
			return 0, "", err
		}
	}
	return 0, "", nil
}

func newFixture(v volume) (*Service, *dockertest.Fake) {
	engine := &dockertest.Fake{CopierStream: v.stream, StoredVolumes: []docker.Volume{{Name: "data"}, {Name: "root", OnHost: true}}}
	return New(func(ctx context.Context, name string, access bool) (docker.Copier, error) {
		return engine.OpenCopier(ctx, docker.CopierSpec{Volume: name}, docker.ChangeOptions{AllowHostAccess: access})
	}), engine
}

func TestList(t *testing.T) {
	s, engine := newFixture(volume{
		"/volume": folder, "/volume/b.txt": "two", "/volume/A.txt": "one", "/volume/zoo": folder, "/volume/zoo/x": "in", "/volume/link": "\x00link:/etc/passwd", "/volume/queue": "\x00queue", "/volume/odd\nname": "",
	})
	for _, path := range []string{"", "/", ".", "../..", "/zoo/.."} {
		entries, more, err := s.List(t.Context(), Place{Volume: "data", Path: path})
		var names []string
		for _, e := range entries {
			names = append(names, e.Kind+" "+e.Name)
		}
		if want := []string{"folder zoo", "file A.txt", "file b.txt", "link link", "file odd\nname", "other queue"}; err != nil || more || !slices.Equal(names, want) {
			t.Fatalf("%q has %q, %v: %v", path, names, more, err)
		}
		if e := entries[1]; e.Size != 3 || e.Mode != "0644" || e.UID != 999 || e.GID != 998 || !e.Changed.Equal(time.Unix(1798416000, 0)) {
			t.Errorf("a file is %+v", e)
		}
		if entries[0].Size != 0 || entries[3].Target != "/etc/passwd" {
			t.Errorf("a folder and a link are %+v and %+v", entries[0], entries[3])
		}
	}
	for path, want := range map[string]error{"/nothing": ErrMissing, "/b.txt": ErrNotFolder, "/link": ErrNotFolder} {
		if _, _, err := s.List(t.Context(), Place{Volume: "data", Path: path}); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
	var access *docker.HostAccessError
	if _, _, err := s.List(t.Context(), Place{Volume: "root"}); !errors.As(err, &access) {
		t.Errorf("a volume with access to the server: %v", err)
	}
	for _, c := range engine.Copiers {
		if !c.Closed || c.Spec.Write || c.Spec.Network || c.Spec.Folder != "" {
			t.Errorf("the container is %+v, closed %v", c.Spec, c.Closed)
		}
	}
}

func TestAFolderThatIsTooLarge(t *testing.T) {
	large := volume{"/volume": folder}
	for i := range maxEntries + 5 {
		large[fmt.Sprintf("/volume/%d", i)] = ""
	}
	s, _ := newFixture(large)
	entries, more, err := s.List(t.Context(), Place{Volume: "data"})
	if err != nil || !more || len(entries) != maxEntries {
		t.Errorf("it has %d, more %v: %v", len(entries), more, err)
	}
}

func TestRead(t *testing.T) {
	long := strings.Repeat("a", maxText-1) + "ñ and more"
	s, _ := newFixture(volume{
		"/volume": folder, "/volume/a.conf": "port = 1\n", "/volume/empty": "", "/volume/image": "\x89PNG\x00\x01", "/volume/latin": "a\xf1o", "/volume/long": long, "/volume/queue": "\x00queue", "/volume/-n": "minus",
	})
	for path, want := range map[string]Text{
		"/a.conf": {Content: "port = 1\n"}, "/empty": {}, "/image": {Binary: true}, "/latin": {Binary: true}, "/long": {Content: long[:maxText-1], Cut: true}, "/-n": {Content: "minus"},
	} {
		got, err := s.Read(t.Context(), Place{Volume: "data", Path: path})
		if err != nil || got.Content != want.Content || got.Binary != want.Binary || got.Cut != want.Cut || got.Name != path[1:] {
			t.Errorf("%s is %q (%d bytes), %+v: %v", path, got.Name, len(got.Content), got.Binary, err)
		}
	}
	for path, want := range map[string]error{"/": ErrNotFile, "/queue": ErrNotFile, "/other": ErrMissing} {
		if _, err := s.Read(t.Context(), Place{Volume: "data", Path: path}); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
}

func TestDownload(t *testing.T) {
	content := "\x00\x01" + strings.Repeat("b", 2*maxText)
	files := volume{"/volume": folder, "/volume/a b": content}
	s, engine := newFixture(files)
	var got bytes.Buffer
	begun := Entry{}
	begin := func(e Entry) io.Writer { begun = e; return &got }
	if err := s.Download(t.Context(), Place{Volume: "data", Path: "/a b"}, begin); err != nil || got.String() != content || begun.Name != "a b" || begun.Size != int64(len(content)) {
		t.Errorf("%+v has %d bytes: %v", begun, got.Len(), err)
	}
	begun = Entry{}
	if err := s.Download(t.Context(), Place{Volume: "data", Path: "/"}, begin); !errors.Is(err, ErrNotFile) || begun.Name != "" {
		t.Errorf("a folder: %v, and it began with %+v", err, begun)
	}
	// It loses a part between the two programs.
	engine.Set(func(f *dockertest.Fake) {
		f.CopierStream = func(ctx context.Context, c *dockertest.Copier, command []string, input io.Reader, output io.Writer) (int, string, error) {
			if command[0] == "head" {
				files["/volume/a b"] = "short"
			}
			return files.stream(ctx, c, command, input, output)
		}
	})
	if err := s.Download(t.Context(), Place{Volume: "data", Path: "/a b"}, begin); !errors.Is(err, ErrFailed) {
		t.Errorf("a file that changed: %v", err)
	}
}

func TestOnlySomeVolumesAreOpenAtTheSameTime(t *testing.T) {
	s, _ := newFixture(volume{"/volume": folder})
	for range maxOpen {
		s.slots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := s.List(ctx, Place{Volume: "data"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("one more: %v", err)
	}
}
