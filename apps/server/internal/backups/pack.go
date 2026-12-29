package backups

import (
	"archive/tar"
	"bufio"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// A copy is one archive, with a folder for each volume and another one for the
// panel. A container without a network reads each volume with tar, and the panel
// puts what they say together and compresses it.

const (
	// archiveName is the archive of a copy. Next to it there is only the file that
	// describes it, which the archive also has.
	archiveName = "backup.tar.gz"
	// databaseName is the name of the database in a copy of the panel.
	databaseName = "opendeploy.db"
	// block is how much the panel reads at a time.
	block = 256 << 10
)

// errStopped ends what writes for somebody who does not read anymore.
var errStopped = errors.New("backups: nobody reads it")

// tarKeeps makes tar keep all that a file has.
var tarKeeps = []string{"--numeric-owner", "--acls", "--xattrs", "--xattrs-include=user.*", "--xattrs-include=security.capability"}

// reads is the command that writes a folder as an archive.
func reads(folder string, exclude []string) []string {
	command := append([]string{"tar", "--create", "--file=-", "--format=posix", "--pax-option=delete=atime,delete=ctime", "--directory=" + folder}, tarKeeps...)
	for _, pattern := range exclude {
		command = append(command, excluded(pattern)...)
	}
	return append(command, ".")
}

// writes is the command that reads an archive, and leaves it in a folder.
func writes(folder string) []string {
	return append([]string{"tar", "--extract", "--file=-", "--same-owner", "--same-permissions", "--directory=" + folder}, tarKeeps...)
}

// excluded turns a pattern into options of tar. It means the same as for rsync,
// which made the copies of v1.0.0: one that starts with / is only for the main
// folder, one that ends with it is what a folder has, and only ** goes through
// several folders.
func excluded(pattern string) []string {
	where, stars := "--no-anchored", "--no-wildcards-match-slash"
	if inside, found := strings.CutPrefix(pattern, "/"); found {
		where, pattern = "--anchored", "./"+inside
	}
	if strings.Contains(pattern, "**") {
		stars = "--wildcards-match-slash"
	}
	if strings.HasSuffix(pattern, "/") {
		pattern += "*"
	}
	return []string{where, stars, "--exclude=" + pattern}
}

// explainTar turns the end of tar into a problem. When it reads, one is that a
// file changed in the middle, as it happens in a volume in use.
func explainTar(code int, said string, reads bool) error {
	if code == 0 || code == 1 && reads {
		return nil
	}
	kind, lower := problemPartial, strings.ToLower(said)
	switch {
	case strings.Contains(lower, "no space left"), strings.Contains(lower, "quota exceeded"):
		kind = problemNoRoom
	case strings.Contains(lower, "read-only file system"):
		kind = problemReadOnly
	}
	var lines []string
	for line := range strings.Lines(said) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "tar: Exiting with failure") {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		lines = []string{fmt.Sprintf("tar ended with the code %d", code)}
	}
	return problem(kind, strings.Join(lines[max(0, len(lines)-4):], "\n"))
}

// counter counts what goes through it.
type counter struct {
	from io.Reader
	n    int64
	each func(n int64)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.from.Read(p)
	c.n += int64(n)
	if c.each != nil {
		c.each(c.n)
	}
	return n, err
}

// percentOf says how much of the whole is ready. An archive is somewhat larger
// than its files.
func percentOf(done, total int64) int {
	if total <= 0 {
		return -1
	}
	return int(min(99, done*100/total))
}

// output gives what a program of a container writes. Closing it stops the
// program.
type output struct {
	*io.PipeReader
	stop context.CancelFunc
	done chan struct{}
}

func (o *output) Close() error {
	_ = o.CloseWithError(errStopped)
	o.stop()
	<-o.done
	return nil
}

func readFrom(ctx context.Context, in docker.Copier, command []string, explain func(code int, said string) error) *output {
	ctx, stop := context.WithCancel(ctx)
	r, w := io.Pipe()
	out := &output{PipeReader: r, stop: stop, done: make(chan struct{})}
	go func() {
		defer close(out.done)
		code, said, err := in.Stream(ctx, command, nil, w)
		if err == nil {
			err = explain(code, said)
		}
		_ = w.CloseWithError(err)
	}()
	return out
}

// passed gives what write writes to read, and waits for both. The first one that
// fails says why.
func passed(write func(io.Writer) error, read func(io.Reader) error) error {
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := write(w)
		_ = w.CloseWithError(err)
		done <- err
	}()
	err := read(r)
	_ = r.CloseWithError(errStopped)
	if failed := <-done; failed != nil && !errors.Is(failed, errStopped) {
		return failed
	}
	return err
}

// --- What an archive says of a file ---

// kept leaves what a copy keeps of a file. The name is the one that it has
// inside of its folder, and before is that folder.
func kept(header *tar.Header, before string) (*tar.Header, error) {
	name, ok := within(header.Name)
	link, size := header.Linkname, header.Size
	// Only a folder can be the main one.
	ok = ok && (name != "" || header.Typeflag == tar.TypeDir)
	switch header.Typeflag {
	case tar.TypeReg:
	case tar.TypeLink:
		// It is the name of another file of the archive.
		var inside bool
		link, inside = within(link)
		link, ok, size = before+link, ok && inside, 0
	case tar.TypeDir:
		if name += "/"; name == "/" && before == "" {
			name = "./"
		}
		size = 0
	case tar.TypeSymlink, tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
		size = 0
	default:
		ok = false
	}
	if !ok {
		return nil, problem(problemStrange, fmt.Sprintf("the archive has something that is not of a volume: %q", header.Name))
	}
	out := &tar.Header{
		Typeflag: header.Typeflag, Name: before + strings.TrimPrefix(name, "/"), Linkname: link, Size: size, Mode: header.Mode & 0o7777, Uid: header.Uid, Gid: header.Gid,
		ModTime: header.ModTime, Devmajor: header.Devmajor, Devminor: header.Devminor, Format: tar.FormatPAX,
	}
	for key, value := range header.PAXRecords {
		if strings.HasPrefix(key, "SCHILY.xattr.") || strings.HasPrefix(key, "SCHILY.acl.") {
			if out.PAXRecords == nil {
				out.PAXRecords = map[string]string{}
			}
			out.PAXRecords[key] = value
		}
	}
	return out, nil
}

// within cleans the name of a file of an archive: "./a/b" is "a/b", and the main
// folder is empty.
func within(name string) (string, bool) {
	name = path.Clean(name)
	if name == "." {
		return "", true
	}
	return name, !path.IsAbs(name) && name != ".." && !strings.HasPrefix(name, "../")
}

// seal is the sum of what a volume has. It does not depend on how the archive
// writes it, so another version of the panel finds the same one.
type seal struct{ hash.Hash }

func newSeal() seal { return seal{sha256.New()} }

func (s seal) file(name string, h *tar.Header) {
	_, _ = fmt.Fprintf(s, "%q %c %o %d %d %d %q %d %d %d %d\n", name, h.Typeflag, h.Mode, h.Uid, h.Gid, h.Size, h.Linkname, h.ModTime.Unix(), h.ModTime.Nanosecond(), h.Devmajor, h.Devminor)
	for _, key := range slices.Sorted(maps.Keys(h.PAXRecords)) {
		_, _ = fmt.Fprintf(s, "%q %q\n", key, h.PAXRecords[key])
	}
}

func (s seal) text() string { return hex.EncodeToString(s.Sum(nil)) }

// relay writes the files of an archive in another one, and remembers what they
// were.
type relay struct {
	out    *tar.Writer
	seal   seal
	size   int64
	files  int
	buffer []byte
}

func (r *relay) file(header *tar.Header, before string, content io.Reader) error {
	plain, err := kept(header, "")
	if err != nil {
		return err
	}
	r.seal.file(plain.Name, plain)
	moved := plain
	if before != "" {
		if moved, err = kept(header, before); err != nil {
			return err
		}
	}
	if err := r.out.WriteHeader(moved); err != nil {
		return err
	}
	n, err := io.CopyBuffer(io.MultiWriter(r.out, r.seal), content, r.buffer)
	r.size, r.files = r.size+n, r.files+1
	return err
}

// --- Making an archive ---

// pack writes the archive of a copy, and returns the file that describes it.
// describe makes that file when the panel knows what the volumes have.
func (s *Service) pack(ctx context.Context, way *opened, what *chosen, exclude []string, describe func(size int64) ([]byte, error), to io.Writer, whole *meter) ([]byte, error) {
	slow := bufio.NewWriterSize(to, block)
	// The first level is much faster, and almost as small.
	z, err := gzip.NewWriterLevel(slow, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	out, buffer := tar.NewWriter(z), make([]byte, block)
	var size int64
	if what.panel {
		if size, err = s.packPanel(ctx, out); err != nil {
			return nil, err
		}
	}
	for i := range what.volumes {
		v := &what.volumes[i]
		r := &relay{out: out, seal: newSeal(), buffer: buffer}
		progress := whole.part(v.Size)
		err := way.with(ctx, docker.CopierSpec{Volume: v.Name}, func(worker docker.Copier) error {
			from := readFrom(ctx, worker, reads(docker.CopierVolume, exclude), func(code int, said string) error { return explainTar(code, said, true) })
			defer func() { _ = from.Close() }()
			content := bufio.NewReaderSize(&counter{from: from, each: func(n int64) { progress(n, percentOf(n, v.Size)) }}, block)
			if err := archived(content, func(header *tar.Header, content io.Reader) error {
				return r.file(header, volumesFolder+"/"+v.Name+"/", content)
			}); err != nil {
				return err
			}
			// Only after its last block it says whether it could read everything.
			if _, err := io.Copy(io.Discard, content); err != nil {
				return err
			}
			if r.files == 0 {
				return problem(problemPartial, "tar did not read the volume "+v.Name)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		v.Size, v.Sum, size = r.size, r.seal.text(), size+r.size
	}
	description, err := describe(size)
	if err != nil {
		return nil, err
	}
	if err := out.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: manifestName, Mode: 0o600, Size: int64(len(description)), ModTime: s.Now().Truncate(time.Second)}); err != nil {
		return nil, err
	}
	if _, err := out.Write(description); err != nil {
		return nil, err
	}
	return description, errors.Join(out.Close(), z.Close(), slow.Flush())
}

// packPanel writes the files of the panel, and says how much they have.
func (s *Service) packPanel(ctx context.Context, out *tar.Writer) (int64, error) {
	if s.Panel == nil {
		return 0, problem(problemNoData, "the panel is not on this server")
	}
	folder, err := os.MkdirTemp(s.Panel.Folder, "backup-")
	if err != nil {
		return 0, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	database := filepath.Join(folder, databaseName)
	if err := s.Store.Snapshot(ctx, database); err != nil {
		return 0, err
	}
	var size int64
	put := func(name, from string) error {
		file, err := os.Open(from)
		if errors.Is(err, os.ErrNotExist) && name != databaseName {
			return nil
		}
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		if err := out.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: kindPanel + "/" + name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime().Truncate(time.Second)}); err != nil {
			return err
		}
		n, err := io.CopyN(out, file, info.Size())
		size += n
		return err
	}
	if err := put(databaseName, database); err != nil {
		return size, err
	}
	files := maps.Clone(s.Panel.Files)
	if files == nil {
		files = map[string]string{}
	}
	for name, folder := range s.Panel.Folders {
		err := filepath.WalkDir(folder, func(from string, entry fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil || !entry.Type().IsRegular() {
				return err
			}
			inside, err := filepath.Rel(folder, from)
			files[path.Join(name, filepath.ToSlash(inside))] = from
			return err
		})
		if err != nil {
			return size, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := put(name, files[name]); err != nil {
			return size, err
		}
	}
	return size, nil
}

// CleanPanel deletes what a copy of the panel that did not end left in the
// disk.
func CleanPanel(folder string) error {
	found, err := filepath.Glob(filepath.Join(folder, "backup-*"))
	for _, name := range found {
		err = errors.Join(err, os.RemoveAll(name))
	}
	return err
}

// --- Going through an archive ---

// unpacker reads the volumes of the archive of a copy, in their order.
type unpacker struct {
	content *tar.Reader
	// next is a file that somebody has to read, or nil.
	next *tar.Header
}

func newUnpacker(content io.Reader) (*unpacker, error) {
	z, err := gzip.NewReader(content)
	if err != nil {
		var known *Problem
		if errors.As(err, &known) {
			return nil, err
		}
		return nil, problem(problemStrange, "the archive of the copy cannot be read")
	}
	return &unpacker{content: tar.NewReader(bufio.NewReaderSize(z, block))}, nil
}

// volume says of which volume the next file is, or empty at the end. It leaves
// out what is of no volume.
func (u *unpacker) volume() (string, error) {
	for {
		if u.next == nil {
			header, err := u.content.Next()
			if errors.Is(err, io.EOF) {
				return "", nil
			}
			if err != nil {
				return "", err
			}
			u.next = header
		}
		if name, _, found := ofVolume(u.next.Name); found {
			return name, nil
		}
		u.next = nil
	}
}

// ofVolume divides "volumes/data/a/b" into "data" and "a/b".
func ofVolume(name string) (volume, inside string, found bool) {
	rest, found := strings.CutPrefix(name, volumesFolder+"/")
	if !found {
		return "", "", false
	}
	volume, inside, _ = strings.Cut(rest, "/")
	return volume, inside, volumePattern.MatchString(volume)
}

// each goes through the files of the volume that comes now.
func (u *unpacker) each(use func(header *tar.Header, content io.Reader) error) error {
	name, err := u.volume()
	if err != nil {
		return err
	}
	for {
		now, err := u.volume()
		if err != nil || now != name || now == "" {
			return err
		}
		header := *u.next
		_, header.Name, _ = ofVolume(header.Name)
		header.Name = cmp.Or(header.Name, ".")
		if header.Typeflag == tar.TypeLink {
			other, inside, found := ofVolume(header.Linkname)
			if !found || other != name {
				return problem(problemStrange, fmt.Sprintf("the archive has a link to another volume: %q", header.Name))
			}
			header.Linkname = inside
		}
		if err := use(&header, u.content); err != nil {
			return err
		}
		u.next = nil
	}
}

// write leaves the volume that comes now in a container, and says how much it
// had and its sum. expected is how much it has to have.
func (u *unpacker) write(ctx context.Context, into docker.Copier, expected int64, progress reporter) (int64, string, error) {
	r := &relay{seal: newSeal(), buffer: make([]byte, block)}
	err := passed(func(to io.Writer) error {
		slow := bufio.NewWriterSize(to, block)
		r.out = tar.NewWriter(slow)
		err := u.each(func(header *tar.Header, content io.Reader) error {
			return r.file(header, "", &counter{from: content, each: func(n int64) { progress(r.size+n, percentOf(r.size+n, expected)) }})
		})
		if err != nil {
			return err
		}
		return errors.Join(r.out.Close(), slow.Flush())
	}, func(from io.Reader) error { return extract(ctx, into, from) })
	return r.size, r.seal.text(), err
}

// extract leaves an archive in the volume of a container.
func extract(ctx context.Context, into docker.Copier, content io.Reader) error {
	code, said, err := into.Stream(ctx, writes(docker.CopierVolume), content, io.Discard)
	if err != nil {
		return err
	}
	return explainTar(code, said, false)
}

// empty deletes what the volume of a container has.
func empty(ctx context.Context, in docker.Copier) error {
	return (&rsync{desk: in}).run(ctx, how{}, "-r", "--delete", emptyFolder, docker.CopierVolume+"/")
}
