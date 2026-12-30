package docker

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// Buildpacks build an application without a Dockerfile. Their specification
// divides the work in phases, which are programs. The panel runs each one in
// its own container, as the specification asks from whoever does not trust the
// builder:
//
//	analyzer   looks at the image of before           the socket of Docker
//	detector   finds out what the application is      the code, as a user
//	restorer   brings back what the last build kept   the socket of Docker
//	builder    builds                                 the code, as a user
//	exporter   makes the image                        the socket of Docker
//
// The code of the application only runs in the ones without the socket, whose
// image is the one of the builder. The others only run lifecycleImage.
//
// See https://buildpacks.io and docs/adr/0012-deployments-from-git.md.

// launcher runs a process of an image that Buildpacks made, and needs its name when
// the image has none.
const launcher = "/cnb/lifecycle/launcher"

// lifecycleImage has the programs of the project of Buildpacks. It receives the
// socket of Docker, so it has a digest: nobody can give the name to another
// image.
const lifecycleImage = "buildpacksio/lifecycle:0.21.32@sha256:6b6846a64f27ef0a6b1db26248f0c38a30c4b00f90a1e813962aa610c9c431b5"

// platformAPI is the version of the agreement between the panel and those
// programs.
const platformAPI = "0.12"

const (
	layersFolder      = "/layers"
	codeFolder        = "/workspace"
	cacheFolder       = "/cache"
	launchCacheFolder = "/launch-cache"
	// noBuildpack is how the detector ends when it does not know the code.
	noBuildpack = 20
	// brokenBuildpack is how it ends when it does not either, and one of them
	// failed.
	brokenBuildpack = 21
)

// builderFacts are what the image of a builder says about itself.
type builderFacts struct {
	uid, gid int
	runImage string
}

func readBuilder(env []string, labels map[string]string) (builderFacts, error) {
	var out builderFacts
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		number, err := strconv.Atoi(value)
		switch name {
		case "CNB_USER_ID":
			out.uid = number
		case "CNB_GROUP_ID":
			out.gid = number
		default:
			err = nil
		}
		if err != nil || number < 0 {
			return builderFacts{}, fmt.Errorf("%w: the user of the builder is not a number", ErrBuild)
		}
	}
	var metadata struct {
		Stack struct {
			RunImage struct {
				Image string `json:"image"`
			} `json:"runImage"`
		} `json:"stack"`
		Images []struct {
			Image string `json:"image"`
		} `json:"images"`
	}
	if err := json.Unmarshal([]byte(labels["io.buildpacks.builder.metadata"]), &metadata); err != nil {
		return builderFacts{}, fmt.Errorf("%w: the image is not a builder of Buildpacks", ErrBuild)
	}
	out.runImage = metadata.Stack.RunImage.Image
	if len(metadata.Images) > 0 {
		out.runImage = cmp.Or(metadata.Images[0].Image, out.runImage)
	}
	if out.runImage == "" || out.uid == 0 {
		// The programs refuse to run the code as root.
		return builderFacts{}, fmt.Errorf("%w: the builder does not say its user, or the image to run the application", ErrBuild)
	}
	return out, nil
}

// have downloads an image if the engine does not have it, or always if the
// build is a fresh one.
func (c *Client) have(ctx context.Context, spec BuildSpec, image string, options ChangeOptions, write func(string)) error {
	if !spec.Fresh || strings.Contains(image, "@") {
		_, err := c.api.ImageInspect(ctx, image)
		if err = translate(err); err == nil {
			return nil
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return c.fetch(ctx, spec, image, options, write)
}

// firstImages are the ones to download before reading what the builder says. Some
// versions of Docker, as 29.4, only keep a part of an image when another one
// already has the same layers, and the exporter needs the whole image where the
// application runs. So that one goes before its builder, if its name is known.
func firstImages(builder string) []string {
	if builder == DefaultBuilder {
		return []string{defaultRunImage, builder}
	}
	return []string{builder}
}

func (c *Client) buildWithBuildpacks(ctx context.Context, spec BuildSpec, options ChangeOptions, write func(string)) error {
	builder := spec.Builder
	if builder == "" || builder == BuilderHeroku {
		builder = DefaultBuilder
	}
	first := firstImages(builder)
	if spec.Fresh {
		defer c.ReserveImages(first)()
		options.AllowHostAccess = true
		// Anybody who builds in the server could have made it.
		spec.Previous = ""
	}
	for _, name := range first {
		if err := c.have(ctx, spec, name, options, write); err != nil {
			return err
		}
	}
	image, err := c.api.ImageInspect(ctx, builder)
	if err != nil {
		return translate(err)
	}
	if image.Config == nil {
		return fmt.Errorf("%w: the image is not a builder of Buildpacks", ErrBuild)
	}
	facts, err := readBuilder(image.Config.Env, image.Config.Labels)
	if err != nil {
		write("ERROR: " + strings.TrimPrefix(err.Error(), ErrBuild.Error()+": ") + "\n")
		return err
	}
	if spec.Fresh {
		defer c.ReserveImages([]string{facts.runImage})()
	}
	for _, name := range []string{lifecycleImage, facts.runImage} {
		if slices.Contains(first, name) {
			continue
		}
		if err := c.have(ctx, spec, name, options, write); err != nil {
			return err
		}
	}
	socket, err := c.socketPath(ctx)
	if err != nil {
		return err
	}

	b := &packing{
		Client: c, spec: spec, write: write, builder: image.ID, labels: image.Config.Labels, socket: socket, facts: facts,
		id: randomSuffix() + randomSuffix(),
	}
	defer b.clean(ctx)
	if err := b.run(ctx); err != nil || spec.OwnCommand {
		return err
	}
	return b.starts(ctx)
}

// packing is a build with Buildpacks.
type packing struct {
	*Client
	spec    BuildSpec
	write   func(string)
	builder string
	// labels are the ones of the builder.
	labels map[string]string
	socket string
	facts  builderFacts
	id     string

	containers []string
	volumes    []string
}

func (b *packing) temporary(part string) string { return buildVolumes + b.id + "-" + part }

// cache is the name of the volume where the builds of a service keep something.
// A fresh build starts with nothing, and leaves nothing.
func (b *packing) cache(part string) string {
	if b.spec.Fresh {
		return b.temporary("cache-" + part)
	}
	return cacheVolumes + b.spec.Stack + "-" + part + "-" + shortHash(b.spec.Stack+"\x00"+b.spec.Service)
}

// phase is one of the programs.
type phase struct {
	name string
	args []string
	// root says that it is one of the project of Buildpacks, with the socket
	// of Docker and the volumes of before. Otherwise it sees the code.
	root bool
}

// starts says whether the image that is ready has something to run. Without it, the
// project of Buildpacks leaves its launcher alone, and each container of the image
// ends right away.
func (b *packing) starts(ctx context.Context) error {
	image, err := b.api.ImageInspect(ctx, b.spec.Name)
	if err != nil {
		return translate(err)
	}
	if image.Config == nil || !slices.Equal(image.Config.Entrypoint, []string{launcher}) || len(image.Config.Cmd) > 0 {
		return nil
	}
	b.write("ERROR: nothing in the code says what starts the application, as a Procfile or the script \"start\" of package.json. Railpack also builds sites of static files.\n")
	if _, err := b.RemoveImage(ctx, b.spec.Name, false); err != nil {
		return err
	}
	return ErrNoStart
}

func (b *packing) run(ctx context.Context) error {
	volumes := map[string]string{b.temporary("layers"): buildLabel, b.temporary("code"): buildLabel}
	for _, part := range []string{"build", "launch"} {
		volumes[b.cache(part)] = buildCacheLabel
		if b.spec.Fresh {
			volumes[b.cache(part)] = buildLabel
		}
	}
	for _, name := range slices.Sorted(maps.Keys(volumes)) {
		label := volumes[name]
		created, err := b.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: map[string]string{label: b.spec.Stack}})
		if err != nil {
			return translate(err)
		}
		// Docker answers with the one that has the name, whoever created it.
		if found := created.Volume; found.Labels[label] != b.spec.Stack || len(found.Options) > 0 {
			return fmt.Errorf("%w: the volume %s is not of the panel", ErrNameTaken, name)
		}
		if label == buildLabel {
			b.volumes = append(b.volumes, name)
		}
	}

	owner := []string{"-uid", strconv.Itoa(b.facts.uid), "-gid", strconv.Itoa(b.facts.gid)}
	layers, code, caches := []string{"-layers", layersFolder}, []string{"-app", codeFolder}, []string{"-cache-dir", cacheFolder}
	analyzer := slices.Concat([]string{"-daemon", "-launch-cache", launchCacheFolder, "-run-image", b.facts.runImage}, layers, owner)
	if b.spec.Previous != "" {
		analyzer = append(analyzer, "-previous-image", b.spec.Previous)
	}
	phases := []phase{
		{name: "detector", args: slices.Concat(layers, code)},
		{name: "analyzer", args: append(analyzer, b.spec.Name), root: true},
		{name: "restorer", args: slices.Concat([]string{"-daemon"}, layers, caches, owner), root: true},
		{name: "builder", args: slices.Concat(layers, code)},
		{name: "exporter", args: slices.Concat([]string{"-daemon", "-launch-cache", launchCacheFolder}, layers, code, caches, owner, []string{b.spec.Name}), root: true},
	}
	// The containers of the code are first: Docker gives a new volume the owner
	// that its folder has in the image of the first one that uses it.
	ids := map[string]string{}
	for _, p := range phases {
		if p.root {
			continue
		}
		id, err := b.create(ctx, p)
		if err != nil {
			return err
		}
		ids[p.name] = id
		if err := b.variables(ctx, id); err != nil {
			return err
		}
	}
	if err := b.putCode(ctx, ids["detector"], codeFolder, b.spec.Code, b.facts.uid, b.facts.gid); err != nil {
		return err
	}
	for _, name := range []string{"analyzer", "detector", "restorer", "builder", "exporter"} {
		p := phases[slices.IndexFunc(phases, func(p phase) bool { return p.name == name })]
		id := ids[name]
		if id == "" {
			var err error
			if id, err = b.create(ctx, p); err != nil {
				return err
			}
		}
		if err := b.start(ctx, p, id); err != nil {
			return err
		}
	}
	return nil
}

func (b *packing) create(ctx context.Context, p phase) (string, error) {
	volume := func(name, target string) mount.Mount {
		return mount.Mount{Type: mount.TypeVolume, Source: name, Target: target}
	}
	config := &container.Config{
		Image: b.builder, Entrypoint: []string{"/cnb/lifecycle/" + p.name}, Cmd: p.args, User: fmt.Sprintf("%d:%d", b.facts.uid, b.facts.gid),
		Env: []string{"CNB_PLATFORM_API=" + platformAPI}, Labels: map[string]string{buildLabel: b.spec.Stack},
	}
	host := &container.HostConfig{
		SecurityOpt: []string{"no-new-privileges"},
		Mounts:      []mount.Mount{volume(b.temporary("layers"), layersFolder), volume(b.temporary("code"), codeFolder)},
		LogConfig:   container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "16m", "max-file": "1"}},
	}
	if p.root {
		config.Image, config.User = lifecycleImage, "0:0"
		// It only talks with Docker.
		host.NetworkMode = "none"
		host.Mounts = append(host.Mounts,
			volume(b.cache("build"), cacheFolder), volume(b.cache("launch"), launchCacheFolder),
			mount.Mount{Type: mount.TypeBind, Source: b.socket, Target: remote.Socket},
		)
	}
	// The image can have labels that put its containers in a stack.
	config.Labels = withoutStackOf(b.labels, config.Labels, nil)
	created, err := b.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: b.temporary(p.name), Config: config, HostConfig: host})
	if err != nil {
		return "", translate(err)
	}
	b.containers = append(b.containers, created.ID)
	return created.ID, onlyItsLabels(ctx, b.api, created.ID, config.Labels)
}

// variables gives a phase the environment of the build, as files.
func (b *packing) variables(ctx context.Context, id string) error {
	if len(b.spec.Args) == 0 {
		return nil
	}
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	for _, name := range slices.Sorted(maps.Keys(b.spec.Args)) {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
			return fmt.Errorf("%w: the variable %q has a name that is not valid", ErrInvalid, name)
		}
		value := b.spec.Args[name]
		if err := w.WriteHeader(&tar.Header{Name: "platform/env/" + name, Mode: 0o444, Size: int64(len(value))}); err != nil {
			return fmt.Errorf("%w: the variable %s: %v", ErrInvalid, name, err)
		}
		_, _ = w.Write([]byte(value))
	}
	_ = w.Close()
	_, err := b.api.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: &archive})
	return translate(err)
}

// putCode writes some code in a folder of a container, with an owner.
func (c *Client) putCode(ctx context.Context, id, folder string, code func(context.Context, io.Writer, int, int) error, uid, gid int) error {
	reader, writer := io.Pipe()
	written := make(chan error, 1)
	reading, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		err := code(reading, writer, uid, gid)
		_ = writer.CloseWithError(err)
		written <- err
	}()
	_, err := c.api.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: folder, Content: reader})
	if err != nil {
		stop()
	}
	_ = reader.Close()
	if problem := <-written; problem != nil && !errors.Is(problem, io.ErrClosedPipe) && !errors.Is(problem, context.Canceled) {
		return problem
	}
	return translate(err)
}

// start runs a phase until it ends.
func (b *packing) start(ctx context.Context, p phase, id string) error {
	b.write("===> " + p.name + "\n")
	ended, err := b.runToEnd(ctx, id, b.write)
	switch {
	case err != nil || ended == 0:
		return err
	case p.name == "detector" && (ended == noBuildpack || ended == brokenBuildpack):
		return ErrUnknownCode
	}
	b.write(fmt.Sprintf("ERROR: the %s ended with the code %d\n", p.name, ended))
	return fmt.Errorf("%w: the %s ended with the code %d", ErrBuild, p.name, ended)
}

// runToEnd starts a container of a build, writes what it says, and returns the
// code that it ends with.
func (c *Client) runToEnd(ctx context.Context, id string, write func(string)) (int64, error) {
	if _, err := c.api.ContainerStart(ctx, id, client.ContainerStartOptions{}); err != nil {
		return 0, translate(err)
	}
	err := c.readLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Follow: true, Tail: "all"}, func(lines []LogLine) error {
		var text strings.Builder
		for _, line := range lines {
			text.WriteString(line.Text + "\n")
		}
		write(text.String())
		return nil
	})
	if err != nil {
		return 0, err
	}
	// The log ends with the container.
	wait := c.api.ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case err := <-wait.Error:
		return 0, translate(err)
	case result := <-wait.Result:
		return result.StatusCode, nil
	}
}

// clean deletes the containers of the build and its two volumes, also when
// somebody stopped it.
func (b *packing) clean(ctx context.Context) {
	ctx, cancel := detached(ctx, cleanTime)
	defer cancel()
	for _, id := range b.containers {
		b.discard(ctx, id)
	}
	for _, name := range b.volumes {
		_, _ = b.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{Force: true})
	}
}

// socketPath returns where the socket of Docker is in its server. The panel can
// have it in another place of its own container.
func (c *Client) socketPath(ctx context.Context) (string, error) {
	if c.door != nil {
		return c.door.Socket(), nil
	}
	if c.self == "" {
		return remote.Socket, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result, err := c.api.ContainerInspect(ctx, c.self, client.ContainerInspectOptions{})
	if err != nil {
		return "", translate(err)
	}
	inside := strings.TrimPrefix(c.api.DaemonHost(), "unix://")
	for _, m := range result.Container.Mounts {
		if m.Type == mount.TypeBind && m.Destination == inside {
			return m.Source, nil
		}
	}
	return remote.Socket, nil
}
