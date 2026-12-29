// Package files shows what a volume has. It only reads, in a container that has
// that volume and nothing else, and that exists while the panel needs it. See
// docs/adr/0029-files-of-the-volumes.md.
package files

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

const (
	// maxEntries is how much of a folder an answer has.
	maxEntries = 2000
	// maxText is how much of a file the panel shows.
	maxText = 512 << 10
	// maxOpen is how many volumes of a server it reads at the same time.
	maxOpen = 4
	// maxListing is a limit for what a folder says. A name has 255 bytes at most.
	maxListing = 16 << 20
)

var (
	// ErrMissing says that the volume does not have that path.
	ErrMissing = errors.New("files: the volume does not have this path")
	// ErrNotFolder and ErrNotFile say that it is another thing.
	ErrNotFolder = errors.New("files: it is not a folder")
	ErrNotFile   = errors.New("files: it is not a file")
	// ErrFailed has what the program said.
	ErrFailed = errors.New("files: the volume could not be read")
)

// The kinds of what a folder has.
const (
	Folder = "folder"
	File   = "file"
	Link   = "link"
	Other  = "other"
)

// Entry is something that a folder has.
type Entry struct {
	Name string
	Kind string
	// Size is the one of a file, in bytes.
	Size    int64
	Changed time.Time
	// Mode has the permissions, as 0644.
	Mode     string
	UID, GID int64
	// Target is where a link goes. Nobody follows it.
	Target string
}

// Text is the start of a file.
type Text struct {
	Entry
	Content string
	// Binary says that it is not text, so there is no content.
	Binary bool
	// Cut says that the file has more.
	Cut bool
}

// Opener starts the container that reads a volume. access lets it be one of who
// has access to the server.
type Opener func(ctx context.Context, volume string, access bool) (docker.Copier, error)

// Service reads the volumes of a server.
type Service struct {
	open  Opener
	slots chan struct{}
}

// New returns the service of a server.
func New(open Opener) *Service {
	return &Service{open: open, slots: make(chan struct{}, maxOpen)}
}

// Place is a path in a volume.
type Place struct {
	Volume string
	// Path is from the main folder of the volume, which is /.
	Path string
	// Access lets it be a volume of who has access to the server.
	Access bool
}

// Clean returns the path as the volume has it. Nothing goes out of the volume:
// the container has nothing else, and the path never goes up.
func Clean(text string) string { return path.Clean("/" + text) }

// inside is the path in the container.
func (p Place) inside() string { return docker.CopierVolume + strings.TrimSuffix(Clean(p.Path), "/") }

func (s *Service) with(ctx context.Context, p Place, use func(ctx context.Context, in docker.Copier) error) error {
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.slots }()
	in, err := s.open(ctx, p.Volume, p.Access)
	if err != nil {
		return err
	}
	defer in.Close()
	return use(ctx, in)
}

// fields is what find says of each file. A name can have any letter except the
// one with the number zero, so that one is between them.
const fields = `%y\0%s\0%T@\0%m\0%U\0%G\0%P\0%l\0`

var fieldCount = strings.Count(fields, `\0`)

// errEnough stops a folder that is too large.
var errEnough = errors.New("files: there are enough")

// parser reads what find says.
type parser struct {
	rest  []byte
	parts []string
	read  int
	found func(Entry) error
}

func (p *parser) Write(content []byte) (int, error) {
	if p.read += len(content); p.read > maxListing {
		return 0, errEnough
	}
	p.rest = append(p.rest, content...)
	for {
		at := bytes.IndexByte(p.rest, 0)
		if at < 0 {
			return len(content), nil
		}
		p.parts, p.rest = append(p.parts, string(p.rest[:at])), p.rest[at+1:]
		if len(p.parts) < fieldCount {
			continue
		}
		entry, err := entryFrom(p.parts)
		if err != nil {
			return 0, err
		}
		p.parts = p.parts[:0]
		if err := p.found(entry); err != nil {
			return 0, err
		}
	}
}

func entryFrom(parts []string) (Entry, error) {
	e := Entry{Name: parts[6], Kind: Other, Mode: "0" + strings.TrimLeft(parts[3], "0"), Target: parts[7]}
	switch parts[0] {
	case "d":
		e.Kind = Folder
	case "f":
		e.Kind = File
	case "l":
		e.Kind = Link
	}
	var problems [4]error
	seconds, _, _ := strings.Cut(parts[2], ".")
	at, err := strconv.ParseInt(seconds, 10, 64)
	problems[0] = err
	e.Changed = time.Unix(at, 0).UTC()
	e.UID, problems[1] = strconv.ParseInt(parts[4], 10, 64)
	e.GID, problems[2] = strconv.ParseInt(parts[5], 10, 64)
	if e.Kind == File {
		e.Size, problems[3] = strconv.ParseInt(parts[1], 10, 64)
	}
	if err := errors.Join(problems[:]...); err != nil {
		return Entry{}, fmt.Errorf("%w: %v", ErrFailed, err)
	}
	return e, nil
}

// look reads what a path is, and what is in it when it is a folder and deep says
// so. The first entry is the path itself, and it has no name.
func look(ctx context.Context, in docker.Copier, p Place, deep bool) (own Entry, inside []Entry, more bool, err error) {
	depth := "0"
	if deep {
		depth = "1"
	}
	first := true
	out := &parser{found: func(e Entry) error {
		switch {
		case first:
			first, own = false, e
			own.Name = path.Base(Clean(p.Path))
		case len(inside) == maxEntries:
			return errEnough
		default:
			inside = append(inside, e)
		}
		return nil
	}}
	code, said, err := in.Stream(ctx, []string{"find", p.inside(), "-maxdepth", depth, "-printf", fields}, nil, out)
	switch {
	case errors.Is(err, errEnough):
		more, err = true, nil
	case err != nil:
		return own, nil, false, err
	case first:
		return own, nil, false, explain(code, said)
	}
	// A file that goes away in the middle is not a problem of the folder.
	return own, inside, more, nil
}

// explain says why a program did not read a path.
func explain(code int, said string) error {
	if strings.Contains(said, "No such file or directory") || strings.Contains(said, "Not a directory") || strings.Contains(said, "File name too long") {
		return ErrMissing
	}
	return fmt.Errorf("%w: the program ended with %d: %s", ErrFailed, code, strings.TrimSpace(said))
}

// List returns what a folder has, with the folders first. more says that there
// is something else.
func (s *Service) List(ctx context.Context, p Place) (entries []Entry, more bool, err error) {
	err = s.with(ctx, p, func(ctx context.Context, in docker.Copier) error {
		var own Entry
		if own, entries, more, err = look(ctx, in, p, true); err == nil && own.Kind != Folder {
			err = ErrNotFolder
		}
		return err
	})
	if err != nil {
		return nil, false, err
	}
	slices.SortFunc(entries, func(a, b Entry) int {
		if a.Kind != b.Kind && (a.Kind == Folder || b.Kind == Folder) {
			if a.Kind == Folder {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	return entries, more, nil
}

// file looks for a path that has to be a file. A queue waits for who writes in
// it, so nobody opens another thing.
func file(ctx context.Context, in docker.Copier, p Place) (Entry, error) {
	own, _, _, err := look(ctx, in, p, false)
	if err == nil && own.Kind != File {
		err = ErrNotFile
	}
	return own, err
}

// send writes the first bytes of a file.
func send(ctx context.Context, in docker.Copier, p Place, size int64, to io.Writer) error {
	code, said, err := in.Stream(ctx, []string{"head", "-c", strconv.FormatInt(size, 10), p.inside()}, nil, to)
	if err == nil && code != 0 {
		err = explain(code, said)
	}
	return err
}

// Read returns the start of a file, when it is text.
func (s *Service) Read(ctx context.Context, p Place) (Text, error) {
	var out Text
	err := s.with(ctx, p, func(ctx context.Context, in docker.Copier) error {
		var err error
		if out.Entry, err = file(ctx, in, p); err != nil {
			return err
		}
		var content bytes.Buffer
		// One more byte says whether there is more.
		if err := send(ctx, in, p, maxText+1, &content); err != nil {
			return err
		}
		out.Content, out.Binary, out.Cut = textOf(content.Bytes())
		return nil
	})
	return out, err
}

func textOf(content []byte) (text string, binary, cut bool) {
	if cut = len(content) > maxText; cut {
		content = content[:maxText]
		// The last letter can have lost a part.
		for range utf8.UTFMax - 1 {
			if r, size := utf8.DecodeLastRune(content); r != utf8.RuneError || size != 1 {
				break
			}
			content = content[:len(content)-1]
		}
	}
	if bytes.IndexByte(content, 0) >= 0 || !utf8.Valid(content) {
		return "", true, cut
	}
	return string(content), false, cut
}

// Download sends a complete file. begin receives what it is, and returns where it
// goes.
func (s *Service) Download(ctx context.Context, p Place, begin func(Entry) io.Writer) error {
	return s.with(ctx, p, func(ctx context.Context, in docker.Copier) error {
		own, err := file(ctx, in, p)
		if err != nil {
			return err
		}
		to := &counted{to: begin(own)}
		if err := send(ctx, in, p, own.Size, to); err != nil {
			return err
		}
		if to.n != own.Size {
			return fmt.Errorf("%w: it changed while somebody read it", ErrFailed)
		}
		return nil
	})
}

type counted struct {
	to io.Writer
	n  int64
}

func (c *counted) Write(p []byte) (int, error) {
	n, err := c.to.Write(p)
	c.n += int64(n)
	return n, err
}
