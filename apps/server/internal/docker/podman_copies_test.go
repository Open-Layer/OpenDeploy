package docker

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestAnArchiveIsWhole(t *testing.T) {
	var whole bytes.Buffer
	w := tar.NewWriter(&whole)
	_ = w.WriteHeader(&tar.Header{Name: "one", Size: 3000, Mode: 0o600})
	_, _ = w.Write(bytes.Repeat([]byte{'x'}, 3000))
	_ = w.Close()
	for name, test := range map[string]struct {
		content []byte
		want    error
	}{
		"a whole one":       {whole.Bytes(), nil},
		"nothing":           {nil, errCut},
		"without its end":   {whole.Bytes()[:whole.Len()-1024], errCut},
		"one block too few": {whole.Bytes()[:whole.Len()-512], errCut},
	} {
		// What arrives can come in pieces of any size.
		for _, size := range []int{1, 700, 1024, 5000} {
			got, err := io.ReadAll(&wholeArchive{ReadCloser: io.NopCloser(pieces{bytes.NewReader(test.content), size})})
			if !errors.Is(err, test.want) || !bytes.Equal(got, test.content) {
				t.Errorf("%s, in pieces of %d: %d bytes, %v", name, size, len(got), err)
			}
		}
	}
}

type pieces struct {
	io.Reader
	size int
}

func (p pieces) Read(b []byte) (int, error) { return p.Reader.Read(b[:min(len(b), p.size)]) }

func TestWhatTarCannotDo(t *testing.T) {
	for said, want := range map[string]string{
		"": "",
		"tar: ./a: No such file or directory\ntar: error exit delayed from previous errors\n":     "",
		"tar: ./a: No such file or directory\ntar: ./b: Permission denied\ntar: ./c: I/O error\n": "tar: ./b: Permission denied",
		"tar: short read\n": "tar: short read",
	} {
		p := &tarProblems{}
		for piece := range strings.SplitSeq(strings.ReplaceAll(said, " ", " |"), "|") {
			_, _ = p.Write([]byte(piece))
		}
		if p.first != want {
			t.Errorf("%q says %q", said, p.first)
		}
	}
	if got := literally.Replace(`a*b?[c]\d`); got != `a\*b\?\[c]\\d` {
		t.Errorf("the name is %s", got)
	}
}
