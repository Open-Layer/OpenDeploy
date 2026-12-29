// Package source reads the code of an application: the archive that a Git
// server gives of a commit, and the files that say how to build it.
//
// The code is of somebody else. This package never writes it to the disk of the
// panel, apart from the archive as it came, and it never follows a link.
//
// See docs/adr/0012-deployments-from-git.md.
package source

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// What an archive can have.
const (
	// maxCode is how much the files of a repository add up to.
	maxCode int64 = 4 << 30
	// maxFiles is how many there are.
	maxFiles = 200_000
	// maxText is the size of a file that the panel reads, as a Dockerfile.
	maxText = 256 << 10
	// maxPath and maxDepth are for one path, as in Linux, and maxPaths is how
	// much all of them add up to: the panel keeps them in its memory.
	maxPath  = 4096
	maxDepth = 255
	maxPaths = 64 << 20
)

var (
	// ErrDamaged says that the archive cannot be read.
	ErrDamaged = errors.New("source: the archive of the repository is damaged")
	// ErrTooLarge says that the code is more than the panel accepts.
	ErrTooLarge = errors.New("source: the repository, or a file that the panel reads, is too large")
	// ErrNoFolder says that the repository does not have a folder.
	ErrNoFolder = errors.New("source: the repository does not have the folder")
)

// Code is the code of a commit, in an archive of the disk.
type Code struct {
	file string
	// folders and files have what the archive has, by its path in the
	// repository.
	folders map[string]bool
	files   map[string]int64
}

// Open reads what an archive has. The file is a .tar.gz with one folder that
// has everything, as the Git servers write it.
func Open(ctx context.Context, file string) (*Code, error) {
	c := &Code{file: file, folders: map[string]bool{".": true}, files: map[string]int64{}}
	var total int64
	count, paths := 0, 0
	err := c.walk(ctx, func(name string, header *tar.Header, _ io.Reader) error {
		count++
		paths += len(name)
		if count > maxFiles || paths > maxPaths || len(c.folders) > maxFiles {
			return ErrTooLarge
		}
		if total += header.Size; total > maxCode {
			return ErrTooLarge
		}
		if header.Typeflag == tar.TypeReg {
			c.files[name] = header.Size
			name = path.Dir(name)
		} else if header.Typeflag != tar.TypeDir {
			name = path.Dir(name)
		}
		for ; !c.folders[name]; name = path.Dir(name) {
			c.folders[name] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// untilDone reads until a context ends.
type untilDone struct {
	ctx context.Context
	in  io.Reader
}

func (r untilDone) Read(into []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(into)
}

// walk reads the archive. each receives the path of an entry in the repository,
// and it can read its content. It ends when the context does.
func (c *Code) walk(ctx context.Context, each func(name string, header *tar.Header, content io.Reader) error) error {
	file, err := os.Open(c.file)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	defer func() { _ = file.Close() }()
	compressed, err := gzip.NewReader(untilDone{ctx, file})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDamaged, err)
	}
	// Nobody writes files of nothing that take hours to read: a limit for all
	// that comes out, with room for the headers.
	limited := &io.LimitedReader{R: compressed, N: maxCode + maxFiles*4096}
	reader := tar.NewReader(limited)
	for {
		header, err := reader.Next()
		// What is already out of the disk can still have many entries.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, io.EOF) {
			if limited.N <= 0 {
				return ErrTooLarge
			}
			return nil
		}
		if err != nil {
			if limited.N <= 0 {
				return ErrTooLarge
			}
			return fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		switch header.Typeflag {
		case tar.TypeReg, tar.TypeDir, tar.TypeSymlink:
		default:
			// The header with the commit. Git has nothing else.
			continue
		}
		if strings.ContainsRune(header.Name, 0) || strings.ContainsRune(header.Linkname, 0) || path.IsAbs(header.Name) {
			return fmt.Errorf("%w: it has a path that is not valid", ErrDamaged)
		}
		if len(header.Name) > maxPath || len(header.Linkname) > maxPath || strings.Count(header.Name, "/") > maxDepth {
			return fmt.Errorf("%w: it has a path that is too long", ErrTooLarge)
		}
		// The first folder has the name of the repository and its commit.
		_, name, _ := strings.Cut(strings.TrimPrefix(header.Name, "./"), "/")
		name = path.Clean("/" + name)[1:]
		if name == "" {
			continue
		}
		for part := range strings.SplitSeq(header.Name, "/") {
			if part == ".." {
				return fmt.Errorf("%w: it has a path that is not valid", ErrDamaged)
			}
		}
		if err := each(name, header, reader); err != nil {
			return err
		}
	}
}

// HasFolder says whether the repository has a folder.
func (c *Code) HasFolder(name string) bool { return c.folders[path.Clean(name)] }

// HasFile says whether the repository has a file.
func (c *Code) HasFile(name string) bool {
	_, found := c.files[path.Clean(name)]
	return found
}

var errFound = errors.New("found")

// Text returns a file, or false if the repository does not have it.
func (c *Code) Text(ctx context.Context, name string) (string, bool, error) {
	name = path.Clean(name)
	size, found := c.files[name]
	if !found {
		return "", false, nil
	}
	if size > maxText {
		return "", false, fmt.Errorf("%w: %s has more than %d KB", ErrTooLarge, name, maxText>>10)
	}
	var text []byte
	err := c.walk(ctx, func(at string, header *tar.Header, content io.Reader) (err error) {
		if at != name || header.Typeflag != tar.TypeReg {
			return nil
		}
		if text, err = io.ReadAll(io.LimitReader(content, maxText)); ctx.Err() != nil {
			return ctx.Err()
		} else if err != nil {
			return fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		return errFound
	})
	if err != nil && !errors.Is(err, errFound) {
		return "", false, err
	}
	return string(text), true, nil
}

// Part is what a build receives from the code.
type Part struct {
	// Folder is the one of the repository that it sees, or "." for all.
	Folder string
	// Dockerfile is the path of the Dockerfile in the repository. The build
	// always receives it, and DockerfileIn says where. Without one, nothing is
	// left out.
	Dockerfile string
	// UID and GID are who owns the files.
	UID int
	GID int
}

// outsideDockerfile is where a Dockerfile goes when it is not inside of the
// folder.
const outsideDockerfile = ".opendeploy.Dockerfile"

// DockerfileIn returns where the Dockerfile is in what Write writes.
func (p Part) DockerfileIn() string {
	if inside, found := within(path.Clean(p.Folder), path.Clean(p.Dockerfile)); found {
		return inside
	}
	return outsideDockerfile
}

// within returns a path from a folder, or false if it is not inside.
func within(folder, name string) (string, bool) {
	if folder == "." {
		return name, true
	}
	if name == folder {
		return ".", true
	}
	return strings.CutPrefix(name, folder+"/")
}

// Write writes a part of the code as an archive without compression. It leaves
// out what the .dockerignore of the folder says.
func (c *Code) Write(ctx context.Context, out io.Writer, part Part) error {
	folder := path.Clean(part.Folder)
	if !c.folders[folder] {
		return fmt.Errorf("%w %q", ErrNoFolder, folder)
	}
	dockerfile, rules := "", ignoreRules(nil)
	if part.Dockerfile != "" {
		dockerfile = path.Clean(part.Dockerfile)
		// The one next to the Dockerfile wins, as in Docker.
		for _, name := range []string{dockerfile + ".dockerignore", path.Join(folder, ".dockerignore")} {
			text, found, err := c.Text(ctx, name)
			if err != nil {
				return err
			}
			if found {
				if rules, err = readIgnore(text); err != nil {
					return err
				}
				break
			}
		}
	}
	writer := tar.NewWriter(out)
	written := map[string]bool{}
	add := func(name string, header *tar.Header, content io.Reader) error {
		clean := &tar.Header{Typeflag: header.Typeflag, Name: name, Linkname: header.Linkname, Mode: header.Mode & 0o777, Uid: part.UID, Gid: part.GID, ModTime: header.ModTime}
		switch header.Typeflag {
		case tar.TypeDir:
			clean.Name += "/"
		case tar.TypeReg:
			clean.Size = header.Size
		}
		if err := writer.WriteHeader(clean); err != nil {
			return fmt.Errorf("source: %w", err)
		}
		if header.Typeflag == tar.TypeReg {
			if _, err := io.Copy(writer, content); err != nil {
				return fmt.Errorf("source: %w", err)
			}
		}
		written[name] = true
		return nil
	}
	err := c.walk(ctx, func(name string, header *tar.Header, content io.Reader) error {
		inside, found := within(folder, name)
		if name == dockerfile && !found {
			return add(outsideDockerfile, header, content)
		}
		if !found || inside == "." || written[inside] {
			return nil
		}
		if name != dockerfile && rules.leaveOut(inside) {
			// A folder that is left out can have something that is not.
			return nil
		}
		// The folders of a file that stays, when they were left out.
		return add(inside, header, content)
	})
	if err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("source: %w", err)
	}
	return nil
}
