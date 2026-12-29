// Package uploads keeps the code that somebody uploads, for the applications that
// are not in a repository of Git.
//
// Each upload is an archive as the one of a Git server, and what identifies it
// comes from its files, as a commit. The rest of the panel builds it in the same
// way. The panel never runs the code and never writes its files one by one to the
// disk.
//
// See docs/adr/0024-code-without-git.md.
package uploads

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/source"
)

const (
	// MaxSize is how much one upload can have.
	MaxSize int64 = 100 << 20
	// keepFree and keepFor are for the code that no stack uses: how many uploads
	// of a server stay, and for how long.
	keepFree = 10
	keepFor  = 24 * time.Hour
	// receiving is how many uploads of a server the panel receives at the same
	// time, and atOnce how many of all the servers it reads or writes. What an
	// upload has is in the memory meanwhile.
	receiving = 3
	atOnce    = 2

	ending = ".tar.gz"
	// halfDone is how the name of a file that is not complete starts.
	halfDone = "new-"
)

// Folder has the code of every server.
type Folder struct {
	path string
	busy chan struct{}
	now  func() time.Time

	mu sync.Mutex
	// arriving is how many uploads of each server are coming.
	arriving map[int64]int
}

// New returns the uploads of a folder. It deletes what a panel that stopped left
// half done.
func New(path string) (*Folder, error) {
	f := &Folder{path: path, busy: make(chan struct{}, atOnce), now: time.Now, arriving: map[int64]int{}}
	left, err := filepath.Glob(filepath.Join(path, "*", halfDone+"*"))
	for _, name := range left {
		err = errors.Join(err, os.Remove(name))
	}
	return f, err
}

// Code is what somebody uploaded.
type Code struct {
	Hash string
	*source.Code
}

func (f *Folder) of(server int64) string { return filepath.Join(f.path, strconv.FormatInt(server, 10)) }

// Explain turns an error about the code into the one that a person sees.
func Explain(err error) error {
	var visible *spec.Error
	at := func(status int, code string) error {
		return spec.NewError(status, code, strings.TrimPrefix(err.Error(), "source: "))
	}
	switch {
	case err == nil || errors.As(err, &visible):
		return err
	case errors.Is(err, source.ErrFormat):
		return at(http.StatusUnprocessableEntity, "code.format")
	case errors.Is(err, source.ErrPath):
		return at(http.StatusUnprocessableEntity, "code.path")
	case errors.Is(err, source.ErrNoFile), errors.Is(err, source.ErrNoFolder):
		return at(http.StatusNotFound, "code.no_file")
	case errors.Is(err, source.ErrEmpty):
		return at(http.StatusUnprocessableEntity, "code.empty")
	case errors.Is(err, source.ErrTooLarge):
		return spec.NewError(http.StatusUnprocessableEntity, "code.too_large", "the code, or one of its files, is too large for the panel")
	case errors.Is(err, source.ErrDamaged):
		return at(http.StatusUnprocessableEntity, "code.damaged")
	}
	return err
}

func gone() error {
	return spec.NotFound("code.gone", "the panel does not have this code: upload it again")
}

// enter waits for its turn to read or write code.
func (f *Folder) enter(ctx context.Context) (leave func(), err error) {
	select {
	case f.busy <- struct{}{}:
		return func() { <-f.busy }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// arrive takes one of the places of a server. Who sends its code slowly only
// makes the ones of the same server wait.
func (f *Folder) arrive(server int64) (leave func(), err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.arriving[server] >= receiving {
		return nil, spec.TooManyRequests("code.busy", "the panel is receiving other code: try again in a moment", 5*time.Second)
	}
	f.arriving[server]++
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.arriving[server]--; f.arriving[server] == 0 {
			delete(f.arriving, server)
		}
	}, nil
}

// tooLarge reads until a limit, and says when there was more.
type tooLarge struct {
	in   io.Reader
	left int64
}

func (r *tooLarge) Read(into []byte) (int, error) {
	n, err := r.in.Read(into)
	if r.left -= int64(n); r.left < 0 {
		return 0, source.ErrTooLarge
	}
	return n, err
}

// Receive stores the code of a .zip or a .tar.gz file.
func (f *Folder) Receive(ctx context.Context, server int64, in io.Reader) (Code, error) {
	leave, err := f.arrive(server)
	if err != nil {
		return Code{}, err
	}
	defer leave()
	file, err := f.temporary(server)
	if err != nil {
		return Code{}, err
	}
	defer func() { _, _ = file.Close(), os.Remove(file.Name()) }()
	if _, err := io.Copy(file, &tooLarge{in: in, left: MaxSize}); err != nil {
		return Code{}, Explain(err)
	}
	done, err := f.enter(ctx)
	if err != nil {
		return Code{}, err
	}
	defer done()
	return f.store(ctx, server, func(out io.Writer) (source.Packed, error) { return source.Pack(ctx, out, file) })
}

// Change stores code with other files. Without a base, it is new code.
func (f *Folder) Change(ctx context.Context, server int64, base string, files []source.File, removed []string) (Code, error) {
	leave, err := f.enter(ctx)
	if err != nil {
		return Code{}, err
	}
	defer leave()
	var before *source.Code
	if base != "" {
		if before, err = f.open(ctx, server, base); err != nil {
			return Code{}, err
		}
	}
	return f.store(ctx, server, func(out io.Writer) (source.Packed, error) { return source.Change(ctx, out, before, files, removed) })
}

// temporary creates a file for something that is not complete.
func (f *Folder) temporary(server int64) (*os.File, error) {
	if err := os.MkdirAll(f.of(server), 0o700); err != nil {
		return nil, fmt.Errorf("uploads: %w", err)
	}
	file, err := os.CreateTemp(f.of(server), halfDone+"*")
	if err != nil {
		return nil, fmt.Errorf("uploads: %w", err)
	}
	return file, nil
}

// store writes the code, and gives it its name when it is complete.
func (f *Folder) store(ctx context.Context, server int64, write func(io.Writer) (source.Packed, error)) (Code, error) {
	file, err := f.temporary(server)
	if err != nil {
		return Code{}, err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	packed, err := write(&limitedFile{out: file, left: MaxSize + MaxSize/4})
	if err = errors.Join(err, file.Close()); err != nil {
		return Code{}, Explain(err)
	}
	name := f.file(server, packed.Hash)
	if _, err := os.Stat(name); err != nil {
		if err := os.Rename(file.Name(), name); err != nil {
			return Code{}, fmt.Errorf("uploads: %w", err)
		}
	}
	code, err := f.open(ctx, server, packed.Hash)
	return Code{Hash: packed.Hash, Code: code}, err
}

// limitedFile does not let code grow with each change more than an upload can.
type limitedFile struct {
	out  io.Writer
	left int64
}

func (w *limitedFile) Write(content []byte) (int, error) {
	if w.left -= int64(len(content)); w.left < 0 {
		return 0, source.ErrTooLarge
	}
	return w.out.Write(content)
}

func (f *Folder) file(server int64, hash string) string {
	return filepath.Join(f.of(server), hash+ending)
}

// ValidHash says whether a text can identify an upload.
func ValidHash(text string) bool { return len(text) == 64 && git.ValidHash(text) }

// Use reads what an upload has, and gives it to use, that has its turn until it
// ends. The upload stays for a while from then on, also when no stack uses it.
func (f *Folder) Use(ctx context.Context, server int64, hash string, use func(*source.Code) error) error {
	leave, err := f.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	code, err := f.open(ctx, server, hash)
	if err != nil {
		return err
	}
	return use(code)
}

// Open is Use for a build, which needs the code for a long time. There is one
// build at once.
func (f *Folder) Open(ctx context.Context, server int64, hash string) (code *source.Code, err error) {
	err = f.Use(ctx, server, hash, func(found *source.Code) error { code = found; return nil })
	return code, err
}

func (f *Folder) open(ctx context.Context, server int64, hash string) (*source.Code, error) {
	if !ValidHash(hash) {
		return nil, gone()
	}
	name := f.file(server, hash)
	now := f.now()
	if err := os.Chtimes(name, now, now); errors.Is(err, os.ErrNotExist) {
		return nil, gone()
	} else if err != nil {
		return nil, fmt.Errorf("uploads: %w", err)
	}
	code, err := source.Open(ctx, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, gone()
	}
	return code, Explain(err)
}

// Look says what a folder of an upload has.
func Look(ctx context.Context, code *source.Code, folder string) (repositories.Content, error) {
	folder, valid := git.CleanPath(folder)
	if !valid || !code.HasFolder(folder) {
		return repositories.Content{}, spec.Invalid("folder", "not_found", "the code does not have this folder")
	}
	var files []git.File
	for _, entry := range code.Entries(folder) {
		files = append(files, git.File{Name: entry.Name, Folder: entry.Folder})
	}
	content, err := repositories.ContentOf(files, func() (string, error) {
		text, _, err := code.Text(ctx, filepath.ToSlash(filepath.Join(folder, "Dockerfile")))
		if errors.Is(err, source.ErrTooLarge) {
			return "", nil
		}
		return text, err
	})
	return content, Explain(err)
}

// Clean deletes the code that no stack of a server uses, except the last uploads.
func (f *Folder) Clean(server int64, used map[string]bool) error {
	entries, err := os.ReadDir(f.of(server))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("uploads: %w", err)
	}
	var free []os.FileInfo
	for _, entry := range entries {
		hash, complete := strings.CutSuffix(entry.Name(), ending)
		if !complete || used[hash] {
			continue
		}
		if info, err := entry.Info(); err == nil {
			free = append(free, info)
		}
	}
	slices.SortFunc(free, func(a, b os.FileInfo) int { return cmp.Compare(b.ModTime().UnixNano(), a.ModTime().UnixNano()) })
	for i, info := range free {
		if i < keepFree && f.now().Sub(info.ModTime()) < keepFor {
			continue
		}
		if failed := os.Remove(filepath.Join(f.of(server), info.Name())); failed != nil && !errors.Is(failed, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("uploads: %w", failed))
		}
	}
	return err
}

// Forget deletes everything of a server that the panel does not have anymore.
func (f *Folder) Forget(server int64) error {
	if err := os.RemoveAll(f.of(server)); err != nil {
		return fmt.Errorf("uploads: %w", err)
	}
	return nil
}
