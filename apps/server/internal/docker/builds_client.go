package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// BuildImage builds an image.
func (c *Client) BuildImage(ctx context.Context, spec BuildSpec, options ChangeOptions, write func(text string)) (string, error) {
	if err := c.mayTake(ctx, spec.Name, options); err != nil {
		return "", err
	}
	var err error
	switch {
	case spec.Dockerfile != "":
		err = c.buildWithDockerfile(ctx, spec, options, write)
	case spec.Builder == BuilderRailpack:
		err = c.buildWithRailpack(ctx, spec, options, write)
	default:
		err = c.buildWithBuildpacks(ctx, spec, options, write)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	result, err := c.api.ImageInspect(ctx, spec.Name)
	if err != nil {
		return "", translate(err)
	}
	return result.ID, nil
}

// credentials returns the ones of the registry of an image.
func (spec BuildSpec) credentials(ctx context.Context, image string) (*Credentials, error) {
	if spec.Credentials == nil {
		return nil, nil
	}
	return spec.Credentials(ctx, image)
}

// fetch downloads an image that a build needs.
func (c *Client) fetch(ctx context.Context, spec BuildSpec, image string, options ChangeOptions, write func(string)) error {
	credentials, err := spec.credentials(ctx, image)
	if err != nil {
		return err
	}
	name, _, _ := strings.Cut(image, "@")
	write("Downloading " + name + "\n")
	if err := c.PullImage(ctx, image, credentials, options, func(PullProgress) error { return nil }); err != nil {
		write("ERROR: " + Message(err) + "\n")
		return fmt.Errorf("%w: %s: %w", ErrBuild, name, err)
	}
	return nil
}

// buildWithDockerfile builds with BuildKit, the builder that Docker has, or with
// the one of Podman.
func (c *Client) buildWithDockerfile(ctx context.Context, spec BuildSpec, options ChangeOptions, write func(string)) error {
	// BuildKit does not receive the credentials of the registries this way. So
	// the panel downloads first the images that need them, and BuildKit finds
	// them in the server.
	private, given := false, options
	engine, err := c.api.engineNow(ctx)
	if err != nil {
		return translate(err)
	}
	if spec.Fresh {
		defer c.ReserveImages(spec.Bases)()
		// Whoever reserved the names can also use them.
		options.AllowHostAccess = true
	}
	for _, image := range spec.Bases {
		credentials, err := spec.credentials(ctx, image)
		if err != nil {
			return err
		}
		if credentials != nil || spec.Fresh {
			if err := c.fetch(ctx, spec, image, options, write); err != nil {
				return err
			}
		}
		private = private || credentials != nil
	}

	args := map[string]*string{}
	for name, value := range spec.Args {
		args[name] = &value
	}
	cache := spec.Cache
	if spec.Fresh {
		// NoCache only is about the steps, and not about what they mount.
		cache = randomSuffix() + randomSuffix() + randomSuffix()
	}
	writeCode := spec.Code
	switch {
	case engine == remote.EnginePodman:
		if spec.Fresh {
			cache = ""
		}
		writeCode = func(ctx context.Context, out io.Writer, uid, gid int) error {
			reader, writer := io.Pipe()
			go func() { _ = writer.CloseWithError(spec.Code(ctx, writer, uid, gid)) }()
			err := changeDockerfile(out, reader, spec.Dockerfile, func(text string) (string, error) { return spec.forPodman(text, cache, given) })
			_ = reader.CloseWithError(err)
			return err
		}
	case cache != "":
		args["BUILDKIT_CACHE_MOUNT_NS"] = &cache
	}
	// Only some versions of Docker need the session, so a build goes on without
	// it, and Docker says what is wrong.
	session := ""
	if engine != remote.EnginePodman {
		if id, end, err := c.openSession(ctx); err == nil {
			defer end()
			session = id
		}
	}
	reader, writer := io.Pipe()
	written := make(chan error, 1)
	reading, stop := context.WithCancel(ctx)
	go func() {
		err := writeCode(reading, writer, 0, 0)
		_ = writer.CloseWithError(err)
		written <- err
	}()
	// The build ends before this does, and with it whoever reads the code.
	defer func() {
		stop()
		_ = reader.Close()
	}()

	ctx, again := perMessage(ctx)
	result, err := c.api.ImageBuild(ctx, reader, client.ImageBuildOptions{
		Version: build.BuilderBuildKit, Tags: []string{spec.Name}, Dockerfile: spec.Dockerfile, Target: spec.Target, BuildArgs: args,
		Remove: true, PullParent: spec.Fresh && !private, NoCache: spec.Fresh, SessionID: session,
	})
	if err != nil {
		stop()
		_ = reader.Close()
		if problem := <-written; problem != nil && !errors.Is(problem, io.ErrClosedPipe) && !errors.Is(problem, context.Canceled) {
			if access := (*HostAccessError)(nil); errors.As(problem, &access) || errors.Is(problem, ErrBuild) {
				write("ERROR: " + strings.TrimPrefix(problem.Error(), "docker: ") + "\n")
			}
			return problem
		}
		return translate(err)
	}
	defer func() { _ = result.Body.Close() }()

	text := newBuildWriter(write)
	decoder := json.NewDecoder(result.Body)
	for {
		var message struct {
			ID     string          `json:"id"`
			Stream string          `json:"stream"`
			Aux    json.RawMessage `json:"aux"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if err := decoder.Decode(&message); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return translate(err)
		}
		again()
		switch {
		case message.Error != nil:
			problem := secretFree(message.Error.Message, spec.Args)
			if text.problem == "" || !strings.HasSuffix(message.Error.Message, text.problem) {
				write("ERROR: " + problem + "\n")
			}
			return fmt.Errorf("%w: %s", ErrBuild, problem)
		case message.ID == "moby.buildkit.trace":
			if err := text.trace(message.Aux); err != nil {
				return err
			}
		case message.Stream != "":
			write(message.Stream)
		}
	}
}

// cleanTime is how long deleting what a build used can take.
const cleanTime = time.Minute

// CleanBuilds deletes the containers and the volumes of the builds that did
// not end. An image and a person can write the label of the builds too, but only
// the panel has their names.
func (c *Client) CleanBuilds(ctx context.Context) error {
	filter := make(client.Filters).Add("label", buildLabel)
	containers, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filter})
	if err != nil {
		return translate(err)
	}
	for _, item := range containers.Items {
		if strings.HasPrefix(ownName(item.Names), buildVolumes) {
			c.discard(ctx, item.ID)
		}
	}
	volumes, err := c.api.VolumeList(ctx, client.VolumeListOptions{Filters: filter})
	if err != nil {
		return translate(err)
	}
	for _, item := range volumes.Items {
		if !strings.HasPrefix(item.Name, buildVolumes) {
			continue
		}
		if _, err := c.api.VolumeRemove(ctx, item.Name, client.VolumeRemoveOptions{}); err != nil {
			return translate(err)
		}
	}
	return nil
}

// ForgetBuilds deletes the volumes where the builds of a stack keep what they
// can use again.
func (c *Client) ForgetBuilds(ctx context.Context, stack string) error {
	volumes, err := c.api.VolumeList(ctx, client.VolumeListOptions{Filters: make(client.Filters).Add("label", buildCacheLabel+"="+stack)})
	if err != nil {
		return translate(err)
	}
	for _, item := range volumes.Items {
		if !strings.HasPrefix(item.Name, cacheVolumes) {
			continue
		}
		if _, err := c.api.VolumeRemove(ctx, item.Name, client.VolumeRemoveOptions{}); err != nil {
			return translate(err)
		}
	}
	return nil
}
