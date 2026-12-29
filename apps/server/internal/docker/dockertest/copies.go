package dockertest

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// Copier is a container of a copy that somebody opened.
type Copier struct {
	Spec docker.CopierSpec
	// Commands are the ones that it ran, and Files what somebody wrote in it.
	Commands [][]string
	Files    map[string][]byte
	// Inputs are what the programs read, in the same order.
	Inputs []string
	// Extracted has the archives that somebody wrote in each folder.
	Extracted map[string][]byte
	Closed    bool

	id     string
	engine *Fake
}

// CopierImage returns the known one, or builds it.
func (f *Fake) CopierImage(_ context.Context, known string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	if known != "" {
		return known, nil
	}
	f.record("CopierImage", "", nil)
	return "sha256:copier", f.BuildErr
}

// OpenCopier has the rules of the engine about the access. CopierRun says what
// its programs do.
func (f *Fake) OpenCopier(ctx context.Context, spec docker.CopierSpec, options docker.ChangeOptions) (docker.Copier, error) {
	access, err := f.VolumeAccess(ctx, []string{spec.Volume})
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if spec.Volume != "" {
		if spec.Folder != "" || spec.Network {
			return nil, docker.ErrCopier
		}
		if reasons := access[spec.Volume]; !options.AllowHostAccess && len(reasons) > 0 {
			return nil, &docker.HostAccessError{Reasons: reasons}
		}
		if !slices.ContainsFunc(f.StoredVolumes, func(v docker.Volume) bool { return v.Name == spec.Volume }) {
			if !spec.Create {
				return nil, fmt.Errorf("%w: volume %s", docker.ErrNotFound, spec.Volume)
			}
			f.StoredVolumes = append(f.StoredVolumes, docker.Volume{Name: spec.Volume, Driver: "local", Labels: spec.Labels, Project: spec.Labels["com.docker.compose.project"]})
		}
	}
	c := &Copier{Spec: spec, Files: map[string][]byte{}, Extracted: map[string][]byte{}, id: fmt.Sprintf("copier-%d", len(f.Copiers)), engine: f}
	f.Copiers = append(f.Copiers, c)
	return c, nil
}

// CleanCopiers only counts that somebody asked for it.
func (f *Fake) CleanCopiers(ctx context.Context, _ string) error { return f.call(ctx, "CleanCopiers") }

// VolumeAccess looks at the volumes and at the containers that use them.
func (f *Fake) VolumeAccess(_ context.Context, names []string) (map[string][]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	out := map[string][]string{}
	for _, name := range names {
		for _, v := range f.StoredVolumes {
			if v.Name == name && v.OnHost {
				out[name] = []string{docker.HostVolume}
			}
		}
		for _, c := range f.stored {
			if uses(c, []string{name}) && (len(c.HostAccess) > 0 || c.Self) {
				out[name] = []string{docker.HostShared}
			}
		}
	}
	return out, nil
}

func uses(c *docker.Container, volumes []string) bool {
	return slices.ContainsFunc(c.Spec.Mounts, func(m docker.MountSpec) bool {
		return m.Type == "volume" && slices.Contains(volumes, m.Source)
	})
}

// VolumeUsers lists the containers that run with some volumes.
func (f *Fake) VolumeUsers(_ context.Context, volumes []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var out []string
	for _, c := range f.stored {
		if c.State == docker.StateRunning && !c.Self && uses(c, volumes) {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

// StopUsers stops them.
func (f *Fake) StopUsers(_ context.Context, ids []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	f.record("StopUsers", "", slices.Clone(ids))
	for _, c := range f.stored {
		if slices.Contains(ids, c.ID) {
			c.State = docker.StateExited
		}
	}
	return f.ChangeErr
}

// StartUsers starts them again.
func (f *Fake) StartUsers(_ context.Context, ids []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	f.record("StartUsers", "", slices.Clone(ids))
	for _, c := range f.stored {
		if slices.Contains(ids, c.ID) {
			c.State = docker.StateRunning
		}
	}
	return nil
}

// ID is its identifier.
func (c *Copier) ID() string { return c.id }

// Run does what CopierRun says. Without it, every program ends well.
func (c *Copier) Run(ctx context.Context, command []string, input string, line func(string)) (int, string, error) {
	c.engine.mu.Lock()
	if c.Closed {
		c.engine.mu.Unlock()
		return 0, "", fmt.Errorf("%w: the container of the copy", docker.ErrNotFound)
	}
	c.Commands, c.Inputs = append(c.Commands, slices.Clone(command)), append(c.Inputs, input)
	run := c.engine.CopierRun
	c.engine.mu.Unlock()
	if run == nil {
		return 0, "", ctx.Err()
	}
	lines, code, problems := run(ctx, c, command)
	if ctx.Err() != nil {
		return 0, "", ctx.Err()
	}
	for _, text := range lines {
		if line != nil {
			line(text)
		}
	}
	return code, problems, nil
}

// Stream does what CopierStream says. Without it, a program reads everything and
// writes nothing.
func (c *Copier) Stream(ctx context.Context, command []string, input io.Reader, output io.Writer) (int, string, error) {
	c.engine.mu.Lock()
	if c.Closed {
		c.engine.mu.Unlock()
		return 0, "", fmt.Errorf("%w: the container of the copy", docker.ErrNotFound)
	}
	c.Commands, c.Inputs = append(c.Commands, slices.Clone(command)), append(c.Inputs, "")
	stream := c.engine.CopierStream
	c.engine.mu.Unlock()
	if stream != nil {
		code, problems, err := stream(ctx, c, command, input, output)
		if err == nil {
			err = ctx.Err()
		}
		return code, problems, err
	}
	if input != nil {
		if _, err := io.Copy(io.Discard, input); err != nil {
			return 0, "", err
		}
	}
	return 0, "", ctx.Err()
}

// Put keeps a file.
func (c *Copier) Put(_ context.Context, path string, content io.Reader, size int64) error {
	found, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	if int64(len(found)) != size {
		return fmt.Errorf("the file %s has %d bytes, and not %d", path, len(found), size)
	}
	c.engine.mu.Lock()
	defer c.engine.mu.Unlock()
	c.Files[path] = found
	return nil
}

// Archive returns the files that are in a folder, in Files.
func (c *Copier) Archive(_ context.Context, folder string) (io.ReadCloser, error) {
	c.engine.mu.Lock()
	defer c.engine.mu.Unlock()
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(c.Files)) {
		if inside, found := strings.CutPrefix(name, strings.TrimSuffix(folder, "/")+"/"); found {
			_ = w.WriteHeader(&tar.Header{Name: "./" + inside, Mode: 0o640, Uid: c.Owner(), Gid: c.Owner(), Size: int64(len(c.Files[name]))})
			_, _ = w.Write(c.Files[name])
		}
	}
	_ = w.Close()
	return io.NopCloser(&out), nil
}

// Owner is who has the files of a place of this engine.
func (c *Copier) Owner() int { return c.engine.CopierOwner }

// Extract keeps an archive.
func (c *Copier) Extract(_ context.Context, folder string, content io.Reader) error {
	found, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	c.engine.mu.Lock()
	defer c.engine.mu.Unlock()
	c.Extracted[folder] = found
	return nil
}

// Close ends it.
func (c *Copier) Close() {
	c.engine.mu.Lock()
	defer c.engine.mu.Unlock()
	c.Closed = true
}
