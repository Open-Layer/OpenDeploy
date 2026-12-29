package dockertest

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// BuildImage reads the code, writes a line and adds the image. With BuildGate
// it waits until the test closes it, and with BuildErr it fails.
func (f *Fake) BuildImage(ctx context.Context, spec docker.BuildSpec, _ docker.ChangeOptions, write func(text string)) (string, error) {
	f.mu.Lock()
	gate, failure := f.BuildGate, f.BuildErr
	if f.Err != nil {
		defer f.mu.Unlock()
		return "", f.Err
	}
	recorded := spec
	recorded.Code, recorded.Credentials = nil, nil
	f.record("BuildImage", spec.Name, recorded)
	f.mu.Unlock()

	var code bytes.Buffer
	if err := spec.Code(ctx, &code, 1000, 1000); err != nil {
		return "", err
	}
	write(fmt.Sprintf("building %s\n", spec.Name))
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if failure != nil {
		write("ERROR: " + failure.Error() + "\n")
		return "", failure
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Built = append(f.Built, code.Bytes())
	id := fmt.Sprintf("sha256:built%d", len(f.Built))
	for i := range f.StoredImages {
		f.StoredImages[i].Tags = slices.DeleteFunc(f.StoredImages[i].Tags, func(tag string) bool { return tag == spec.Name })
	}
	f.StoredImages = append(f.StoredImages, docker.Image{ImageSummary: docker.ImageSummary{ID: id, Tags: []string{spec.Name}}})
	f.Pulled = append(f.Pulled, spec.Name)
	return id, nil
}

// CleanBuilds only writes down that somebody asked for it.
func (f *Fake) CleanBuilds(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err == nil {
		f.record("CleanBuilds", "", nil)
	}
	return f.Err
}

// ForgetBuilds only writes down that somebody asked for it.
func (f *Fake) ForgetBuilds(_ context.Context, stack string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err == nil {
		f.record("ForgetBuilds", stack, nil)
	}
	return f.Err
}
