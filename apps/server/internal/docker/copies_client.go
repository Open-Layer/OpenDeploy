package docker

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

const (
	// copierLabel marks the containers that copy, with their owner.
	copierLabel = "io.opendeploy.copy"
	copierName  = "opendeploy-copy-"
	// copierLife is how long one can work, in seconds. It is only for the ones
	// that a panel that is gone left behind.
	copierLife = 7 * 24 * 60 * 60
	// copierBase is what its image starts from.
	copierBase = "alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2"
	// copierNetwork is for the ones that reach other servers. Without it, they
	// would share the one of Docker with the containers of anybody, and one of
	// those could answer in the place of the other server.
	copierNetwork = "opendeploy-copies"
	// copierAge is when the panel builds the image again, to have the fixes of
	// rsync and of SSH. If it cannot, it tries again after copierRetry.
	copierAge   = 30 * 24 * time.Hour
	copierRetry = 24 * time.Hour
	// maxProblems is how much of the error output of a program the panel keeps.
	maxProblems = 8 << 10
	// maxProgress is the longest line of a program that it reads.
	maxProgress = 4 << 10
)

// copierFile builds the image of rsync, with the client of SSH and two programs
// of GNU: tar, which keeps the lists of access and the attributes of the files,
// and find, which says what a folder has with any name.
const copierFile = "FROM " + copierBase + `
RUN apk add --no-cache rsync openssh-client-default tar findutils && mkdir -m 700 ` + CopierVolume + " " + CopierFolder + " " + CopierJob + " " + CopierEmpty + `
`

// copierVersion changes with that file, so a new version of the panel does not
// go on with an old rsync.
var copierVersion = fmt.Sprintf("%x", sha256.Sum256([]byte(copierFile)))[:16]

// copierVersionLabel is where the image has it.
const copierVersionLabel = "io.opendeploy.copy.version"

// CopierImage builds the image when it is not there, or when it is old.
func (c *Client) CopierImage(ctx context.Context, known string) (string, error) {
	works := false
	if known != "" {
		result, err := c.api.ImageInspect(ctx, known)
		if err = translate(err); err != nil && !errors.Is(err, ErrNotFound) {
			return "", err
		}
		works = err == nil && result.Config != nil && result.Config.Labels[copierVersionLabel] == copierVersion
		if works && !c.renewsCopier(result.Created) {
			return known, nil
		}
	}
	id, err := c.buildCopier(ctx)
	if err != nil && works && ctx.Err() == nil {
		// The server can be without the Internet. The old one still copies.
		return known, nil
	}
	if err == nil && known != "" && id != known {
		// A copy that still uses the old one keeps it.
		_, _ = c.api.ImageRemove(ctx, known, client.ImageRemoveOptions{PruneChildren: true})
	}
	return id, err
}

// renewsCopier says whether an image that works is so old that the panel has to
// build another one, and did not try it already today.
func (c *Client) renewsCopier(created string) bool {
	at, err := time.Parse(time.RFC3339Nano, created)
	if err != nil || time.Since(at) < copierAge {
		return false
	}
	c.changingMu.Lock()
	defer c.changingMu.Unlock()
	if time.Since(c.copierTried) < copierRetry {
		return false
	}
	c.copierTried = time.Now()
	return true
}

func (c *Client) buildCopier(ctx context.Context) (string, error) {
	file := copierFile + "LABEL " + copierVersionLabel + "=" + copierVersion + "\n"
	spec := BuildSpec{
		// Each image has its own name. Otherwise, another panel on the same server
		// would take it from this one.
		Name: "opendeploy/rsync:" + randomSuffix() + randomSuffix(), Dockerfile: "Dockerfile", Bases: []string{copierBase},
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

// copierCapability is the one that every copy has: to read the files of any user.
const copierCapability = "DAC_OVERRIDE"

// copierPlan is the container of a copy. It has no socket of Docker, and only
// the capabilities to read the files of any user, or to write them. They also
// make the panel protect it: see hostAccess.
func copierPlan(spec CopierSpec) blueprint {
	host := &container.HostConfig{
		Init: ptr(true), AutoRemove: true, NetworkMode: "none",
		CapDrop: []string{"ALL"}, CapAdd: []string{copierCapability}, SecurityOpt: []string{"no-new-privileges"},
		LogConfig: container.LogConfig{Type: "none"},
	}
	if spec.Network {
		host.NetworkMode = copierNetwork
	}
	if spec.Write {
		host.CapAdd = append(host.CapAdd, "CHOWN", "FOWNER", "FSETID", "MKNOD", "SETFCAP")
	}
	if spec.Volume != "" {
		host.Mounts = append(host.Mounts, mount.Mount{
			Type: mount.TypeVolume, Source: spec.Volume, Target: CopierVolume, ReadOnly: !spec.Write,
			VolumeOptions: &mount.VolumeOptions{NoCopy: true},
		})
		// Nothing that a copy writes can change the programs.
		host.ReadonlyRootfs = true
		host.Tmpfs = map[string]string{CopierJob: "size=1m,mode=700"}
	}
	if spec.Folder != "" {
		host.Mounts = append(host.Mounts, mount.Mount{
			Type: mount.TypeBind, Source: spec.Folder, Target: CopierFolder, ReadOnly: !spec.Write,
			// Otherwise a disk that is not there becomes a folder of the main one.
			BindOptions: &mount.BindOptions{CreateMountpoint: false},
		})
	}
	return blueprint{
		name: copierName + randomSuffix() + randomSuffix(),
		config: &container.Config{
			Image: spec.Image, User: "0:0", WorkingDir: "/", Entrypoint: []string{"sleep"}, Cmd: []string{strconv.Itoa(copierLife)},
			Labels: map[string]string{copierLabel: spec.Owner},
		},
		host: host,
	}
}

func ptr[T any](value T) *T { return &value }

// OpenCopier starts the container of a copy.
func (c *Client) OpenCopier(ctx context.Context, spec CopierSpec, options ChangeOptions) (Copier, error) {
	if spec.Volume != "" {
		if spec.Folder != "" || spec.Network {
			return nil, ErrCopier
		}
		if err := c.copiable(ctx, spec, options); err != nil {
			return nil, err
		}
	}
	if spec.Network {
		if err := c.havePanelNetwork(ctx, copierNetwork); err != nil {
			return nil, err
		}
	}
	created, err := c.create(ctx, copierPlan(spec))
	if err != nil {
		return nil, noFolder(err)
	}
	copier := &copier{c: c, id: created.ID}
	if _, err := c.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		copier.Close()
		return nil, noFolder(translate(err))
	}
	return copier, nil
}

// copiable fails when a copier cannot have its volume, and creates it if it has
// to.
func (c *Client) copiable(ctx context.Context, spec CopierSpec, options ChangeOptions) error {
	own, err := c.panelVolumes(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(own, spec.Volume) || ofThePanel(spec.Volume) {
		return &HostAccessError{Reasons: []string{HostPanel}}
	}
	if !options.AllowHostAccess {
		access, err := c.VolumeAccess(ctx, []string{spec.Volume})
		if err != nil {
			return err
		}
		if reasons := access[spec.Volume]; len(reasons) > 0 {
			return &HostAccessError{Reasons: reasons}
		}
	}
	_, err = c.api.VolumeInspect(ctx, spec.Volume, client.VolumeInspectOptions{})
	if err = translate(err); spec.Create && errors.Is(err, ErrNotFound) {
		// Only the panel says of which stack a volume is.
		return c.createVolume(ctx, VolumeSpec{Name: spec.Volume, Labels: spec.Labels}, options)
	}
	return err
}

// havePanelNetwork creates a network where no container reaches another one, if it
// is not there.
func (c *Client) havePanelNetwork(ctx context.Context, name string) error {
	_, err := c.api.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	if err = translate(err); !errors.Is(err, ErrNotFound) {
		return err
	}
	_, err = c.createNetwork(ctx, NetworkSpec{Name: name}, map[string]string{"com.docker.network.bridge.enable_icc": "false"}, ChangeOptions{AllowHostAccess: true})
	if errors.Is(err, ErrNameTaken) {
		// Somebody else created it at the same time.
		return nil
	}
	return err
}

// noFolder recognizes what Docker says about a path that is not there.
func noFolder(err error) error {
	if text := err.Error(); strings.Contains(text, "bind source path does not exist") {
		return fmt.Errorf("%w: %v", ErrNoFolder, err)
	}
	return err
}

// isCopier recognizes the container of a copy. Only who has access to the server
// gives that name to another one: see nearProxy.
func isCopier(item container.Summary) bool {
	return slices.ContainsFunc(item.Names, func(name string) bool { return isCopierNamed(name, item.Labels) })
}

func isCopierNamed(name string, labels map[string]string) bool {
	_, marked := labels[copierLabel]
	return marked && IsCopier(strings.TrimPrefix(name, "/"))
}

// CleanCopiers deletes the containers that the copies of an owner left.
func (c *Client) CleanCopiers(ctx context.Context, owner string) error {
	found, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", copierLabel+"="+owner)})
	if err != nil {
		return translate(err)
	}
	for _, item := range found.Items {
		if isCopier(item) {
			c.discard(ctx, item.ID)
		}
	}
	return nil
}

// VolumeAccess says which volumes are only for who has access to the server.
func (c *Client) VolumeAccess(ctx context.Context, names []string) (map[string][]string, error) {
	out, around := map[string][]string{}, &neighbours{c: c}
	for _, name := range names {
		reasons, err := around.accessOf(ctx, "", &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: name}}})
		if err != nil {
			return nil, err
		}
		if len(reasons) > 0 {
			out[name] = reasons
		}
	}
	return out, nil
}

// describe returns the description of some containers, without the ones that do
// not exist anymore.
func (c *Client) describe(ctx context.Context, ids []string) ([]container.InspectResponse, error) {
	var out []container.InspectResponse
	for _, id := range ids {
		result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err = translate(err); errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, result.Container)
	}
	return out, nil
}

// byProject returns some containers in groups, for the order of their stacks.
func byProject(list []container.InspectResponse) [][]container.InspectResponse {
	var names []string
	groups := map[string][]container.InspectResponse{}
	for _, item := range list {
		name := item.Config.Labels[composeProject]
		if groups[name] == nil {
			names = append(names, name)
		}
		groups[name] = append(groups[name], item)
	}
	var out [][]container.InspectResponse
	for _, name := range names {
		for i, layer := range inOrder(groups[name]) {
			if i == len(out) {
				out = append(out, nil)
			}
			out[i] = append(out[i], layer...)
		}
	}
	return out
}

// VolumeUsers lists the containers that run with some volumes.
func (c *Client) VolumeUsers(ctx context.Context, volumes []string) ([]string, error) {
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, translate(err)
	}
	var using []string
	for _, item := range list.Items {
		if !isCopier(item) && slices.ContainsFunc(volumesIn(item), func(name string) bool { return slices.Contains(volumes, name) }) {
			using = append(using, item.ID)
		}
	}
	found, err := c.describe(ctx, using)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, item := range found {
		// One that is paused does not write.
		if c.isSelf(item.ID) || item.State.Paused || !item.State.Running && !item.State.Restarting {
			continue
		}
		if endsWithItself(item) {
			return nil, fmt.Errorf("%w: Docker deletes the container %s when it stops", ErrConflict, strings.TrimPrefix(item.Name, "/"))
		}
		out = append(out, item.ID)
	}
	return out, nil
}

// StopUsers stops some containers.
func (c *Client) StopUsers(ctx context.Context, ids []string) error {
	found, err := c.describe(ctx, ids)
	if err != nil {
		return err
	}
	for _, group := range slices.Backward(byProject(found)) {
		err := together(group, func(item container.InspectResponse) error {
			if c.isSelf(item.ID) {
				return ErrSelf
			}
			if !item.State.Running && !item.State.Restarting {
				return nil
			}
			return c.halt(ctx, item)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// StartUsers starts them again.
func (c *Client) StartUsers(ctx context.Context, ids []string) error {
	ctx, cancel := detached(ctx, 15*time.Minute)
	defer cancel()
	found, err := c.describe(ctx, ids)
	if err != nil {
		return err
	}
	var failed error
	for i, group := range byProject(found) {
		failed = errors.Join(failed, together(group, func(item container.InspectResponse) error {
			if item.State.Running {
				return nil
			}
			if _, err := c.api.ContainerStart(ctx, item.ID, client.ContainerStartOptions{}); err != nil {
				return translate(err)
			}
			if i == 0 && item.State.Health != nil {
				// The others can need it. They start in any case.
				waiting, cancel := context.WithTimeout(ctx, time.Minute)
				defer cancel()
				_ = c.reach(waiting, item.Config.Labels[composeService], item.ID, WaitHealthy)
			}
			return nil
		}))
	}
	return failed
}

// copier is the container of a copy.
type copier struct {
	c  *Client
	id string
}

// Close deletes the container.
func (o *copier) Close() {
	ctx, cancel := detached(context.Background(), cleanTime)
	defer cancel()
	o.c.discard(ctx, o.id)
}

// ID is the identifier of the container.
func (o *copier) ID() string { return o.id }

// Run runs a program in the container.
func (o *copier) Run(ctx context.Context, command []string, input string, line func(text string)) (int, string, error) {
	var from io.Reader
	if input != "" {
		from = strings.NewReader(input)
	}
	said := &progressLines{line: line}
	code, problems, err := o.Stream(ctx, command, from, said)
	said.flush()
	return code, problems, err
}

// Stream runs a program in the container, with data of any size.
func (o *copier) Stream(ctx context.Context, command []string, input io.Reader, output io.Writer) (int, string, error) {
	created, err := o.c.api.ExecCreate(ctx, o.id, client.ExecCreateOptions{AttachStdin: input != nil, AttachStdout: true, AttachStderr: true, Cmd: command})
	if err != nil {
		return 0, "", translate(err)
	}
	attached, err := o.c.api.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		return 0, "", translate(err)
	}
	defer attached.Close()
	stop := context.AfterFunc(ctx, attached.Close)
	defer stop()
	fed := make(chan error, 1)
	if input == nil {
		fed <- nil
	} else {
		go func() {
			from := &onlyRead{from: input}
			// A program that ends before it reads everything says why by itself.
			_, _ = io.Copy(attached.Conn, from)
			_ = attached.CloseWrite()
			fed <- from.err
		}()
	}
	problems := &lastBytes{}
	err = separate(output, problems, attached.Reader)
	// What still writes to a program that ended stops here.
	attached.Close()
	unread := <-fed
	if ctx.Err() != nil {
		return 0, "", ctx.Err()
	}
	// The program ended well with a part of its input, and does not know it.
	if err = cmp.Or(unread, translate(err)); err != nil {
		return 0, problems.String(), err
	}
	// The connection to the server can be lost, and then the program goes on:
	// Docker still says that it runs.
	code, err := (&terminal{client: o.c, id: created.ID}).ExitCode(ctx)
	return code, problems.String(), err
}

// onlyRead remembers why a reader failed. The connection would hide it, because
// it could also be the one that fails.
type onlyRead struct {
	from io.Reader
	err  error
}

func (r *onlyRead) Read(p []byte) (int, error) {
	n, err := r.from.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

// progressLines divides what a program writes in lines. A program that draws
// its progress writes over the same one.
type progressLines struct {
	line func(text string)
	rest []byte
}

func (p *progressLines) Write(content []byte) (int, error) {
	for _, b := range content {
		if b == '\r' || b == '\n' {
			p.flush()
		} else if len(p.rest) < maxProgress {
			p.rest = append(p.rest, b)
		}
	}
	return len(content), nil
}

func (p *progressLines) flush() {
	if len(p.rest) > 0 && p.line != nil {
		p.line(string(p.rest))
	}
	p.rest = p.rest[:0]
}

// lastBytes keeps the end of what a program writes: there it says what
// happened.
type lastBytes struct{ content []byte }

func (l *lastBytes) Write(content []byte) (int, error) {
	l.content = append(l.content, content...)
	if extra := len(l.content) - maxProblems; extra > 0 {
		l.content = l.content[:copy(l.content, l.content[extra:])]
	}
	return len(content), nil
}

func (l *lastBytes) String() string { return strings.ToValidUTF8(string(l.content), "") }

// Put writes a file in the container.
func (o *copier) Put(ctx context.Context, file string, content io.Reader, size int64) error {
	var before, after bytes.Buffer
	w := tar.NewWriter(&before)
	folder := ""
	for part := range strings.SplitSeq(strings.Trim(path.Dir(file), "/"), "/") {
		folder += part + "/"
		if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder, Mode: 0o700, ModTime: time.Now()}); err != nil {
			return err
		}
	}
	if err := w.WriteHeader(&tar.Header{Name: strings.TrimPrefix(file, "/"), Mode: 0o600, Size: size, ModTime: time.Now()}); err != nil {
		return err
	}
	// An archive ends with two empty blocks, after what fills the last one.
	after.Write(make([]byte, (512-size%512)%512+1024))
	return o.extract(ctx, "/", io.MultiReader(&before, io.LimitReader(content, size), &after))
}

// Archive returns what a folder has.
func (o *copier) Archive(ctx context.Context, folder string) (io.ReadCloser, error) {
	if o.c.api.podman(ctx) {
		content, err := o.pack(ctx, folder)
		if err != nil {
			return nil, err
		}
		return &wholeArchive{ReadCloser: content}, nil
	}
	result, err := o.c.api.CopyFromContainer(withoutLimit(ctx), o.id, client.CopyFromContainerOptions{SourcePath: strings.TrimSuffix(folder, "/") + "/."})
	if err != nil {
		return nil, translate(err)
	}
	return &wholeArchive{ReadCloser: result.Content}, nil
}

// Extract writes an archive in a folder.
func (o *copier) Extract(ctx context.Context, folder string, content io.Reader) error {
	return o.extract(ctx, folder, content)
}

func (o *copier) extract(ctx context.Context, folder string, content io.Reader) error {
	// It can be of any size, so the panel does not keep it to try again. With
	// CopyUIDGID every file would be of the user of the container.
	_, err := o.c.api.guarded.CopyToContainer(withoutLimit(ctx), o.id, client.CopyToContainerOptions{DestinationPath: folder, Content: content})
	return translate(err)
}
