package source

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

// maxUploaded is how much the files that somebody uploads add up to.
const maxUploaded int64 = 1 << 30

// maxUploadedPaths is how much their paths add up to. It is less than in a
// repository, because everybody who deploys can upload code again and again.
const maxUploadedPaths = 8 << 20

var (
	// ErrFormat says that a file is not an archive that the panel knows.
	ErrFormat = errors.New("source: it is not a .zip or a .tar.gz file")
	// ErrPath says that a file has a path that the code cannot have.
	ErrPath = errors.New("source: it is not the path of a file")
	// ErrNoFile says that the code does not have a file.
	ErrNoFile = errors.New("source: the code does not have the file")
	// ErrEmpty says that there is no code.
	ErrEmpty = errors.New("source: there are no files")
)

// Packed is code that Pack or Change wrote.
type Packed struct {
	// Hash identifies what the files have. The same files have the same one.
	Hash  string
	Files int
	Size  int64
}

// File is a file that somebody writes.
type File struct {
	Path       string
	Content    []byte
	Executable bool
}

// packedFolder is the one that has everything, as in an archive of Git.
const packedFolder = "code/"

// packer writes an archive as the one of a Git server.
type packer struct {
	ctx        context.Context
	compressed *gzip.Writer
	archive    *tar.Writer
	written    map[string]byte
	lines      []string
	out        Packed
	paths      int
}

func newPacker(ctx context.Context, out io.Writer) *packer {
	compressed := gzip.NewWriter(out)
	return &packer{ctx: ctx, compressed: compressed, archive: tar.NewWriter(compressed), written: map[string]byte{}}
}

// fromOutside keeps the error of what is read, to tell it from one of the disk.
type fromOutside struct {
	in  io.Reader
	err error
}

func (r *fromOutside) Read(into []byte) (int, error) {
	n, err := r.in.Read(into)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

// add writes an entry. Its header has the kind, the size, the link, the mode and
// the time.
func (p *packer) add(name string, header tar.Header, content io.Reader) error {
	if before, found := p.written[name]; found {
		if before == tar.TypeDir && header.Typeflag == tar.TypeDir {
			return nil
		}
		return fmt.Errorf("%w: %.100q is there twice", ErrPath, name)
	}
	p.written[name] = header.Typeflag
	// What is inside of something is inside of a folder, and never of a link to
	// another place.
	for above := path.Dir(name); above != "."; above = path.Dir(above) {
		if kind, found := p.written[above]; found && kind == tar.TypeDir {
			break
		} else if found {
			return fmt.Errorf("%w: %.100q is not a folder", ErrPath, above)
		}
		p.written[above] = tar.TypeDir
	}
	p.paths += len(name) + len(header.Linkname)
	if len(p.written) > maxFiles || p.paths > maxUploadedPaths || len(name) > maxPath-len(packedFolder) || len(header.Linkname) > maxPath || strings.Count(name, "/") >= maxDepth {
		return ErrTooLarge
	}
	clean := tar.Header{Typeflag: header.Typeflag, Name: packedFolder + name, Mode: 0o644, ModTime: header.ModTime}
	// Some tools refuse a file from before the time of the .zip files.
	if clean.ModTime.Year() < 1980 {
		clean.ModTime = time.Now()
	}
	content = untilDone{p.ctx, content}
	sum := ""
	switch header.Typeflag {
	case tar.TypeDir:
		clean.Name, clean.Mode = clean.Name+"/", 0o755
	case tar.TypeSymlink:
		clean.Linkname, clean.Mode, sum = header.Linkname, 0o777, header.Linkname
	case tar.TypeReg:
		if clean.Size = header.Size; clean.Size < 0 || clean.Size > maxUploaded-p.out.Size {
			return ErrTooLarge
		}
		if header.Mode&0o100 != 0 {
			clean.Mode = 0o755
		}
		p.out.Files, p.out.Size = p.out.Files+1, p.out.Size+clean.Size
	}
	if err := p.archive.WriteHeader(&clean); err != nil {
		return fmt.Errorf("source: %w", err)
	}
	if header.Typeflag == tar.TypeReg {
		hash, in := sha256.New(), &fromOutside{in: content}
		count, err := io.Copy(io.MultiWriter(p.archive, hash), in)
		switch {
		case p.ctx.Err() != nil:
			return p.ctx.Err()
		case in.err != nil || errors.Is(err, tar.ErrWriteTooLong) || err == nil && count != clean.Size:
			return fmt.Errorf("%w: %q does not have the size that it says", ErrDamaged, name)
		case err != nil:
			return fmt.Errorf("source: %w", err)
		}
		sum = hex.EncodeToString(hash.Sum(nil))
	}
	p.lines = append(p.lines, fmt.Sprintf("%q %c %o %q\n", name, clean.Typeflag, clean.Mode, sum))
	return nil
}

func (p *packer) end() (Packed, error) {
	if err := errors.Join(p.archive.Close(), p.compressed.Close()); err != nil {
		return Packed{}, fmt.Errorf("source: %w", err)
	}
	if p.out.Files == 0 {
		return Packed{}, ErrEmpty
	}
	slices.Sort(p.lines)
	sum := sha256.New()
	_, _ = io.WriteString(sum, "the code of an application\n")
	for _, line := range p.lines {
		_, _ = io.WriteString(sum, line)
	}
	p.out.Hash = hex.EncodeToString(sum.Sum(nil))
	return p.out, nil
}

// cleanName returns the path of an entry in the code, or "" for one that is not
// a part of it: what the system of a person adds, and the history of Git, which
// can have what somebody deleted, and a token.
func cleanName(name string) (string, error) {
	if strings.ContainsRune(name, 0) || path.IsAbs(name) || len(name) > maxPath {
		return "", fmt.Errorf("%w: %.100q", ErrPath, name)
	}
	parts := strings.Split(path.Clean(name), "/")
	if slices.Contains(strings.Split(name, "/"), "..") {
		return "", fmt.Errorf("%w: %.100q", ErrPath, name)
	}
	last := parts[len(parts)-1]
	if last == "." || last == ".DS_Store" || strings.HasPrefix(last, "._") || parts[0] == "__MACOSX" || slices.Contains(parts, ".git") {
		return "", nil
	}
	return strings.Join(parts, "/"), nil
}

// uploaded reads what an archive has. each receives the path as it is there.
type uploaded func(each func(name string, header tar.Header, content io.Reader) error) error

// Pack writes the code that a .zip or a .tar.gz file has. When all of it is
// inside of one folder, that folder is the main one.
func Pack(ctx context.Context, out io.Writer, file *os.File) (Packed, error) {
	start := make([]byte, 4)
	if _, err := file.ReadAt(start, 0); err != nil && !errors.Is(err, io.EOF) {
		return Packed{}, fmt.Errorf("source: %w", err)
	}
	var (
		in  uploaded
		err error
	)
	switch {
	case bytes.HasPrefix(start, []byte("PK\x03\x04")):
		in, err = fromZip(ctx, file)
	case bytes.HasPrefix(start, []byte{0x1f, 0x8b}):
		in = fromTar(ctx, file)
	default:
		err = ErrFormat
	}
	if err != nil {
		return Packed{}, err
	}

	top, only := "", true
	err = in(func(name string, header tar.Header, _ io.Reader) error {
		first, _, inside := strings.Cut(name, "/")
		if top == "" {
			top = first
		}
		only = only && first == top && (inside || header.Typeflag == tar.TypeDir)
		return nil
	})
	if err != nil {
		return Packed{}, err
	}
	p := newPacker(ctx, out)
	err = in(func(name string, header tar.Header, content io.Reader) error {
		if only {
			if name = strings.TrimPrefix(strings.TrimPrefix(name, top), "/"); name == "" {
				return nil
			}
		}
		return p.add(name, header, content)
	})
	if err != nil {
		return Packed{}, err
	}
	return p.end()
}

func fromTar(ctx context.Context, file *os.File) uploaded {
	return func(each func(string, tar.Header, io.Reader) error) error {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("source: %w", err)
		}
		damaged := func(err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		compressed, err := gzip.NewReader(untilDone{ctx, bufio.NewReader(file)})
		if err != nil {
			return damaged(err)
		}
		limited := &io.LimitedReader{R: compressed, N: maxUploaded + maxFiles*4096}
		reader := tar.NewReader(limited)
		for {
			header, err := reader.Next()
			switch {
			case limited.N <= 0:
				return ErrTooLarge
			case ctx.Err() != nil:
				return ctx.Err()
			case errors.Is(err, io.EOF):
				return nil
			case err != nil:
				return damaged(err)
			}
			switch header.Typeflag {
			case tar.TypeReg, tar.TypeDir, tar.TypeSymlink:
			case tar.TypeXGlobalHeader:
				continue
			default:
				return fmt.Errorf("%w: %.100q is not a file, a folder or a symbolic link", ErrDamaged, header.Name)
			}
			name, err := cleanName(header.Name)
			if err != nil {
				return err
			}
			if name == "" {
				continue
			}
			if strings.ContainsRune(header.Linkname, 0) {
				return fmt.Errorf("%w: %.100q", ErrPath, header.Name)
			}
			if err := each(name, *header, reader); err != nil {
				return err
			}
		}
	}
}

// countEntries counts the files that the list of a .zip says, before anything
// keeps all of them in the memory.
func countEntries(ctx context.Context, file *os.File) (int, error) {
	mark, count := []byte("PK\x01\x02"), 0
	buffer := make([]byte, 1<<20)
	for at := int64(0); ; at += int64(len(buffer) - len(mark) + 1) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n, err := file.ReadAt(buffer, at)
		count += bytes.Count(buffer[:n], mark)
		if errors.Is(err, io.EOF) {
			return count, nil
		}
		if err != nil {
			return 0, fmt.Errorf("source: %w", err)
		}
	}
}

func fromZip(ctx context.Context, file *os.File) (uploaded, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	if count, err := countEntries(ctx, file); err != nil {
		return nil, err
	} else if count > 2*maxFiles {
		return nil, ErrTooLarge
	}
	archive, err := zip.NewReader(file, info.Size())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDamaged, err)
	}
	return func(each func(string, tar.Header, io.Reader) error) error {
		for _, entry := range archive.File {
			// Some programs of Windows write the paths in their own way.
			name, err := cleanName(strings.ReplaceAll(entry.Name, `\`, "/"))
			if err != nil {
				return err
			}
			if name == "" {
				continue
			}
			header := tar.Header{Typeflag: tar.TypeReg, Mode: int64(entry.Mode().Perm()), ModTime: entry.Modified, Size: int64(min(entry.UncompressedSize64, uint64(maxUploaded)+1))}
			switch mode := entry.Mode(); {
			case mode.IsDir() || strings.HasSuffix(entry.Name, `\`):
				header.Typeflag, header.Size = tar.TypeDir, 0
			case mode&fs.ModeSymlink != 0:
				header.Typeflag = tar.TypeSymlink
			case !mode.IsRegular():
				return fmt.Errorf("%w: %.100q is not a file, a folder or a symbolic link", ErrDamaged, entry.Name)
			}
			if err := eachOfZip(entry, name, header, each); err != nil {
				return err
			}
		}
		return ctx.Err()
	}, nil
}

func eachOfZip(entry *zip.File, name string, header tar.Header, each func(string, tar.Header, io.Reader) error) error {
	if header.Typeflag == tar.TypeDir {
		return each(name, header, strings.NewReader(""))
	}
	content, err := entry.Open()
	if err != nil {
		// As one with a password.
		return fmt.Errorf("%w: %v", ErrDamaged, err)
	}
	defer func() { _ = content.Close() }()
	if header.Typeflag == tar.TypeSymlink {
		link, err := io.ReadAll(io.LimitReader(content, maxPath+1))
		if err != nil || len(link) == 0 || len(link) > maxPath || bytes.IndexByte(link, 0) >= 0 {
			return fmt.Errorf("%w: %.100q", ErrPath, name)
		}
		header.Linkname, header.Size = string(link), 0
	}
	return each(name, header, content)
}

// Change writes code with some files more, or with another content, and without
// the ones of removed, which can be folders. base is nil for new code.
func Change(ctx context.Context, out io.Writer, base *Code, files []File, removed []string) (Packed, error) {
	changed := map[string]bool{}
	for i, file := range files {
		name, err := cleanName(file.Path)
		if err == nil && (name == "" || strings.HasSuffix(file.Path, "/")) {
			err = fmt.Errorf("%w: %.100q", ErrPath, file.Path)
		}
		if err != nil {
			return Packed{}, err
		}
		if changed[name] {
			return Packed{}, fmt.Errorf("%w: %.100q is twice", ErrPath, name)
		}
		files[i].Path, changed[name] = name, true
	}
	gone := make([]string, 0, len(removed))
	for _, name := range removed {
		clean, err := cleanName(name)
		if err != nil {
			return Packed{}, err
		}
		if base == nil || clean == "" || !base.HasFile(clean) && !base.HasFolder(clean) {
			return Packed{}, fmt.Errorf("%w: %.100q", ErrNoFile, name)
		}
		gone = append(gone, clean)
	}
	p := newPacker(ctx, out)
	if base != nil {
		err := base.walk(ctx, func(name string, header *tar.Header, content io.Reader) error {
			if changed[name] || slices.ContainsFunc(gone, func(folder string) bool { return under(folder, name) }) {
				return nil
			}
			return p.add(name, *header, content)
		})
		if err != nil {
			return Packed{}, err
		}
	}
	now := time.Now()
	for _, file := range files {
		header := tar.Header{Typeflag: tar.TypeReg, Size: int64(len(file.Content)), ModTime: now}
		if file.Executable {
			header.Mode = 0o755
		}
		if err := p.add(file.Path, header, bytes.NewReader(file.Content)); err != nil {
			return Packed{}, err
		}
	}
	return p.end()
}

// under says whether a path is a folder or something inside of it.
func under(folder, name string) bool {
	return name == folder || strings.HasPrefix(name, folder+"/")
}

// Entry is something that a folder of the code has.
type Entry struct {
	Name   string
	Folder bool
}

// Entries lists what a folder has, without what is inside of its folders.
func (c *Code) Entries(folder string) []Entry {
	folder = path.Clean(folder)
	var out []Entry
	for name := range c.folders {
		if name != "." && path.Dir(name) == folder {
			out = append(out, Entry{Name: path.Base(name), Folder: true})
		}
	}
	for name := range c.files {
		if path.Dir(name) == folder {
			out = append(out, Entry{Name: path.Base(name)})
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// Files returns the paths of the files, in order.
func (c *Code) Files() []string {
	out := make([]string, 0, len(c.files))
	for name := range c.files {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Size is how much the files add up to.
func (c *Code) Size() int64 {
	var total int64
	for _, size := range c.files {
		total += size
	}
	return total
}
