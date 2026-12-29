package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// What the copies need from Podman, and it does in another way.

// foldersExist fails, as Docker does, when the server does not have a folder that
// nobody asked to create. The part of Podman that answers as Docker always
// creates it, so a copy to a disk that is not there would fill the main one. Its
// own part does not, so the panel creates a container there, which never starts.
func (a adapted) foldersExist(ctx context.Context, image string, mounts []mount.Mount) error {
	type folder struct {
		Type        string   `json:"type"`
		Source      string   `json:"source"`
		Destination string   `json:"destination"`
		Options     []string `json:"options"`
	}
	var folders []folder
	for _, m := range mounts {
		if m.Type == mount.TypeBind && (m.BindOptions == nil || !m.BindOptions.CreateMountpoint) {
			folders = append(folders, folder{Type: "bind", Source: m.Source, Destination: fmt.Sprintf("/%d", len(folders)), Options: []string{"ro"}})
		}
	}
	if len(folders) == 0 {
		return nil
	}
	var created struct{ ID string }
	err := a.libpod(ctx, http.MethodPost, "/containers/create", nil, map[string]any{"image": image, "mounts": folders}, &created)
	if err != nil {
		if strings.Contains(err.Error(), "no such file or directory") {
			return refusal{fmt.Errorf("%sbind source path does not exist: %w", daemonPrefix, err), errdefs.ErrInvalidArgument}
		}
		return err
	}
	cleaning, cancel := detached(ctx, cleanTime)
	defer cancel()
	_, err = a.guarded.ContainerRemove(cleaning, created.ID, client.ContainerRemoveOptions{Force: true})
	return err
}

// pack reads a folder with tar. When somebody downloads one from Podman, every
// file is of the user of the container, and the folders that are called dev, proc
// or sys are not there.
func (o *copier) pack(ctx context.Context, folder string) (io.ReadCloser, error) {
	folder = strings.TrimSuffix(folder, "/")
	// Docker leaves the sockets out, and tar fails with them.
	var sockets strings.Builder
	if _, _, err := o.Run(ctx, []string{"find", folder, "-type", "s"}, "", func(name string) {
		sockets.WriteString("." + literally.Replace(strings.TrimPrefix(name, folder)) + "\n")
	}); err != nil {
		return nil, err
	}
	command := []string{"busybox", "tar", "-c", "-f", "-", "-C", folder}
	if sockets.Len() > 0 {
		if err := o.Put(ctx, socketsFile, strings.NewReader(sockets.String()), int64(sockets.Len())); err != nil {
			return nil, err
		}
		command = append(command, "-X", socketsFile)
	}
	created, err := o.c.api.ExecCreate(ctx, o.id, client.ExecCreateOptions{AttachStdout: true, AttachStderr: true, Cmd: append(command, ".")})
	if err != nil {
		return nil, translate(err)
	}
	attached, err := o.c.api.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		return nil, translate(err)
	}
	r, w := io.Pipe()
	stop := context.AfterFunc(ctx, attached.Close)
	go func() {
		defer stop()
		defer attached.Close()
		problems := &tarProblems{}
		err := separate(w, problems, attached.Reader)
		if err == nil {
			var code int
			if code, err = (&terminal{client: o.c, id: created.ID}).ExitCode(ctx); err == nil && (code > 1 || code != 0 && problems.first != "") {
				err = fmt.Errorf("%w: tar ended with %d: %s", ErrFailed, code, problems.first)
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		_ = w.CloseWithError(err)
	}()
	return tarOutput{r, attached.Close}, nil
}

const socketsFile = CopierJob + "/sockets"

// literally writes a name for a list of tar, where some letters mean others.
var literally = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

type tarOutput struct {
	*io.PipeReader
	end func()
}

func (p tarOutput) Close() error {
	p.end()
	return p.PipeReader.Close()
}

// tarProblems keeps the first thing that tar could not do. A file that goes away
// in the middle is not one: Docker does not say it either.
type tarProblems struct {
	first string
	rest  []byte
}

func (p *tarProblems) Write(content []byte) (int, error) {
	p.rest = append(p.rest, content...)
	for {
		line, rest, found := bytes.Cut(p.rest, []byte{'\n'})
		if !found {
			p.rest = p.rest[:min(len(p.rest), maxProgress)]
			return len(content), nil
		}
		p.rest = rest
		text := string(line)
		if p.first == "" && !strings.HasSuffix(text, "No such file or directory") && !strings.Contains(text, "error exit delayed") {
			p.first = text[:min(len(text), maxProgress)]
		}
	}
}

// errCut says that an archive is not complete.
var errCut = errors.New("docker: a file changed while the engine read it, so the archive is not complete")

// wholeArchive fails when an archive ends without its two empty blocks. Docker
// says nothing when a file becomes smaller while it reads it, and what comes
// after that file is lost.
type wholeArchive struct {
	io.ReadCloser
	last [1024]byte
	n    int64
}

func (w *wholeArchive) Read(p []byte) (int, error) {
	n, err := w.ReadCloser.Read(p)
	w.n += int64(n)
	if tail := p[max(0, n-len(w.last)):n]; len(tail) > 0 {
		copy(w.last[:], w.last[len(tail):])
		copy(w.last[len(w.last)-len(tail):], tail)
	}
	if err == io.EOF && (w.n < int64(len(w.last)) || w.last != [1024]byte{}) {
		return n, errCut
	}
	return n, err
}
