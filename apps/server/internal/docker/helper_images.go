package docker

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/moby/moby/client"
)

const (
	// helperBase is what the images of the panel start from.
	helperBase = "alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2"
	// helperAge is when the panel builds an image again, to have the fixes of its
	// programs. If it cannot, it tries again after helperRetry.
	helperAge   = 30 * 24 * time.Hour
	helperRetry = 24 * time.Hour
)

// helper is an image that the panel builds on a server for containers of its own.
type helper struct {
	name, file string
	// label is where the image has its version, which changes with the file. So a
	// new version of the panel does not go on with an old program.
	label, version string
	// renews says that the panel builds it again when it is old.
	renews bool
}

func newHelper(name, label, file string, renews bool) helper {
	return helper{name: name, file: file, label: label, version: fmt.Sprintf("%x", sha256.Sum256([]byte(file)))[:16], renews: renews}
}

// helperImage returns the identifier of an image, and builds it when the known
// one is not there or is old.
func (c *Client) helperImage(ctx context.Context, h helper, known string) (string, error) {
	works := false
	if known != "" {
		result, err := c.api.ImageInspect(ctx, known)
		if err = translate(err); err != nil && !errors.Is(err, ErrNotFound) {
			return "", err
		}
		works = err == nil && result.Config != nil && result.Config.Labels[h.label] == h.version
		if works && (!h.renews || !c.renewsHelper(result.Created)) {
			return known, nil
		}
	}
	id, err := c.buildHelper(ctx, h)
	if err != nil && works && ctx.Err() == nil {
		// The server can be without the Internet. The old one still works.
		return known, nil
	}
	if err == nil && known != "" && id != known {
		// A container that still uses the old one keeps it.
		_, _ = c.api.ImageRemove(ctx, known, client.ImageRemoveOptions{PruneChildren: true})
	}
	return id, err
}

// renewsHelper says whether an image that works is so old that the panel has to
// build another one, and did not try it already today.
func (c *Client) renewsHelper(created string) bool {
	at, err := time.Parse(time.RFC3339Nano, created)
	if err != nil || time.Since(at) < helperAge {
		return false
	}
	c.changingMu.Lock()
	defer c.changingMu.Unlock()
	if time.Since(c.helperTried) < helperRetry {
		return false
	}
	c.helperTried = time.Now()
	return true
}

func (c *Client) buildHelper(ctx context.Context, h helper) (string, error) {
	file := h.file + "LABEL " + h.label + "=" + h.version + "\n"
	spec := BuildSpec{
		// Each image has its own name. Otherwise, another panel on the same server
		// would take it from this one.
		Name: h.name + ":" + randomSuffix() + randomSuffix(), Dockerfile: "Dockerfile", Bases: []string{helperBase},
		// Nobody else can have left something in it.
		Fresh: true,
		Code: func(_ context.Context, out io.Writer, _, _ int) error {
			w := tar.NewWriter(out)
			if err := w.WriteHeader(&tar.Header{Name: "Dockerfile", Mode: 0o644, Size: int64(len(file))}); err != nil {
				return err
			}
			if _, err := io.WriteString(w, file); err != nil {
				return err
			}
			return w.Close()
		},
	}
	// The panel asks for the identifier by this name when the image is ready.
	defer c.ReserveImages([]string{spec.Name})()
	var said strings.Builder
	id, err := c.BuildImage(ctx, spec, ChangeOptions{AllowHostAccess: true}, func(text string) {
		if said.Len() < 64<<10 {
			said.WriteString(text)
		}
	})
	if errors.Is(err, ErrBuild) {
		return "", fmt.Errorf("%w: %s", ErrBuild, lastLine(said.String()))
	}
	return id, err
}
