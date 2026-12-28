package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

const (
	// sandboxLabel marks the containers of the sandboxes, and has their
	// description.
	sandboxLabel = "io.opendeploy.sandbox"
	// sandboxProcesses is how many processes and threads one can have.
	sandboxProcesses = 1024
	// sandboxGrace is how long the panel waits for a program after its limit: the
	// sandbox ends it, and the answer can take a moment.
	sandboxGrace = 5 * time.Second
)

// sandboxDrops are the capabilities of a normal container that no sandbox has.
// With the rest, its root installs packages and changes the owner of its files,
// and nothing else.
var sandboxDrops = []string{"AUDIT_WRITE", "FSETID", "MKNOD", "NET_RAW", "SETFCAP", "SETPCAP", "SYS_CHROOT"}

// sandboxNote is the description of a sandbox, in the label of its container.
type sandboxNote struct {
	Owner    int64     `json:"owner"`
	Until    time.Time `json:"until"`
	CPUs     float64   `json:"cpus"`
	Memory   int64     `json:"memory"`
	Internet bool      `json:"internet"`
	Runtime  string    `json:"runtime,omitempty"`
	Port     uint16    `json:"port,omitempty"`
	Public   bool      `json:"public,omitempty"`
}

// sandboxPlan is the container of a sandbox. It has no volume, no path of the
// server and no network with an application.
func sandboxPlan(spec SandboxSpec, where string, until time.Time) (blueprint, error) {
	note, err := json.Marshal(sandboxNote{
		Owner: spec.Owner, Until: until, CPUs: spec.CPUs, Memory: spec.Memory, Internet: spec.Internet, Runtime: spec.Runtime, Port: spec.Port, Public: spec.Public,
	})
	if err != nil {
		return blueprint{}, err
	}
	config := &container.Config{
		Image: spec.Image, User: "0:0", WorkingDir: SandboxFolder, Hostname: "sandbox", Labels: map[string]string{sandboxLabel: string(note)},
		// It ends by itself, also when the panel is gone.
		Entrypoint: []string{"sleep"}, Cmd: []string{strconv.Itoa(int(math.Ceil(spec.Life.Seconds())))},
		Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
	}
	for _, variable := range spec.Env {
		config.Env = append(config.Env, variable.Name+"="+variable.Value)
	}
	host := &container.HostConfig{
		Init: ptr(true), AutoRemove: true, NetworkMode: "none", Runtime: spec.Runtime,
		CapDrop: sandboxDrops, SecurityOpt: []string{"no-new-privileges"},
		LogConfig: container.LogConfig{Type: "none"},
		// When the server has no memory left, this ends before an application.
		OomScoreAdj: 500,
		Resources: container.Resources{
			Memory: spec.Memory, MemorySwap: spec.Memory, NanoCPUs: int64(spec.CPUs * 1e9), PidsLimit: ptr(int64(sandboxProcesses)),
		},
	}
	if where != "" {
		host.NetworkMode = container.NetworkMode(where)
	}
	if spec.Port != 0 {
		port, err := network.ParsePort(fmt.Sprintf("%d/tcp", spec.Port))
		if err != nil {
			return blueprint{}, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		// The engine chooses the one of the server.
		binding := network.PortBinding{HostIP: netip.MustParseAddr("127.0.0.1")}
		if spec.Public {
			binding.HostIP = netip.Addr{}
		}
		config.ExposedPorts = network.PortSet{port: {}}
		host.PortBindings = network.PortMap{port: {binding}}
	}
	return blueprint{name: SandboxContainer(spec.Name), config: config, host: host}, nil
}

// OpenSandbox starts a sandbox.
func (c *Client) OpenSandbox(ctx context.Context, spec SandboxSpec) (Sandbox, error) {
	where, leave, err := c.sandboxNetworkFor(ctx, spec)
	if err != nil {
		return Sandbox{}, err
	}
	defer leave()
	plan, err := sandboxPlan(spec, where, time.Now().Add(spec.Life).UTC().Truncate(time.Second))
	if err != nil {
		return Sandbox{}, err
	}
	image, release, err := c.startsFrom(ctx, spec.Image, plan.host)
	if err != nil {
		return Sandbox{}, err
	}
	defer release()
	plan.config.Labels = withoutStackOf(image.labels, plan.config.Labels, nil)

	ctx, cancel := detached(ctx, time.Minute)
	defer cancel()
	created, err := c.create(ctx, plan)
	if err != nil {
		return Sandbox{}, noPrograms(err)
	}
	if _, err := c.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		c.discard(ctx, created.ID)
		return Sandbox{}, noPrograms(translate(err))
	}
	return c.sandbox(ctx, spec.Name)
}

// sandboxNetworkFor returns the network of a new sandbox, or nothing. leave goes
// after the sandbox started, or not.
//
// In Docker, no container of sandboxNetwork reaches another one. Podman does not
// have such a network, and its usual ones reach some of the others: there, each
// sandbox has its own, which is away from all of them.
func (c *Client) sandboxNetworkFor(ctx context.Context, spec SandboxSpec) (name string, leave func(), err error) {
	if !spec.Internet {
		return "", func() {}, nil
	}
	if !c.api.podman(ctx) {
		return sandboxNetwork, func() {}, c.havePanelNetwork(ctx, sandboxNetwork)
	}
	c.sandboxesMu.Lock()
	c.cleanSandboxNetworks(ctx)
	name = SandboxContainer(spec.Name)
	err = c.api.libpod(ctx, http.MethodPost, "/networks/create", nil, map[string]any{"name": name, "driver": "bridge", "options": map[string]string{networkIsolated: "strict"}}, nil)
	if err != nil {
		c.sandboxesMu.Unlock()
		if strings.Contains(err.Error(), "already") {
			return "", nil, ErrNameTaken
		}
		return "", nil, translate(err)
	}
	return name, func() {
		defer c.sandboxesMu.Unlock()
		ctx, cancel := detached(ctx, cleanTime)
		defer cancel()
		// If it did not start, nobody is there.
		c.cleanSandboxNetworks(ctx)
	}, nil
}

// cleanSandboxNetworks deletes the networks of the sandboxes that ended, in
// Podman. It needs sandboxesMu.
func (c *Client) cleanSandboxNetworks(ctx context.Context) {
	open, err := c.Sandboxes(ctx)
	if err != nil {
		return
	}
	found, err := c.api.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return
	}
	for _, one := range found.Items {
		if IsSandbox(one.Name) && !slices.ContainsFunc(open, func(s Sandbox) bool { return SandboxContainer(s.Name) == one.Name }) {
			// Podman keeps the one of a container that is still there.
			_, _ = c.api.NetworkRemove(ctx, one.Name, client.NetworkRemoveOptions{})
		}
	}
}

// noPrograms recognizes what an engine says when an image does not have the
// program that keeps a sandbox.
func noPrograms(err error) error {
	if text := err.Error(); strings.Contains(text, "executable file") && strings.Contains(text, "not found") {
		return fmt.Errorf("%w: %v", ErrSandboxImage, err)
	}
	return err
}

// Sandboxes lists the sandboxes.
func (c *Client) Sandboxes(ctx context.Context) ([]Sandbox, error) {
	found, err := c.api.ContainerList(ctx, client.ContainerListOptions{Filters: make(client.Filters).Add("label", sandboxLabel)})
	if err != nil {
		return nil, translate(err)
	}
	var out []Sandbox
	for _, item := range found.Items {
		if one, ok := sandboxOf(item); ok {
			out = append(out, one)
		}
	}
	slices.SortFunc(out, func(a, b Sandbox) int {
		return cmp.Or(b.Created.Compare(a.Created), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

func sandboxOf(item container.Summary) (Sandbox, bool) {
	var name string
	for _, one := range item.Names {
		if rest, found := strings.CutPrefix(strings.TrimPrefix(one, "/"), sandboxName); found {
			name = rest
		}
	}
	var note sandboxNote
	// Another tool can write the label, and not the name.
	if name == "" || json.Unmarshal([]byte(item.Labels[sandboxLabel]), &note) != nil {
		return Sandbox{}, false
	}
	out := Sandbox{
		ID: item.ID, Name: name, Image: shortName(item.Image), Owner: note.Owner, CPUs: note.CPUs, Memory: note.Memory, Internet: note.Internet, Runtime: note.Runtime,
		Created: time.Unix(item.Created, 0).UTC(), Until: note.Until, Port: note.Port, Public: note.Public,
	}
	for _, port := range item.Ports {
		if note.Port != 0 && port.PrivatePort == note.Port && port.PublicPort != 0 {
			out.HostPort = port.PublicPort
		}
	}
	return out, true
}

func (c *Client) sandbox(ctx context.Context, name string) (Sandbox, error) {
	all, err := c.Sandboxes(ctx)
	if err != nil {
		return Sandbox{}, err
	}
	for _, one := range all {
		if one.Name == name {
			return one, nil
		}
	}
	return Sandbox{}, fmt.Errorf("%w: there is no sandbox %s", ErrNotFound, name)
}

// CloseSandbox deletes a sandbox.
func (c *Client) CloseSandbox(ctx context.Context, name string) error {
	one, err := c.sandbox(ctx, name)
	if err != nil {
		return err
	}
	ctx, cancel := detached(ctx, cleanTime)
	defer cancel()
	_, err = c.api.ContainerRemove(ctx, one.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	if err = translate(err); errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) {
		// It was ending by itself.
		err = nil
	}
	if err == nil && one.Internet && c.api.podman(ctx) {
		c.sandboxesMu.Lock()
		defer c.sandboxesMu.Unlock()
		c.cleanSandboxNetworks(ctx)
	}
	return err
}

// RunInSandbox runs a program in a sandbox.
func (c *Client) RunInSandbox(ctx context.Context, name string, options SandboxRun) (SandboxResult, error) {
	one, err := c.sandbox(ctx, name)
	if err != nil {
		return SandboxResult{}, err
	}
	target, err := c.ours(ctx, one.ID)
	if err != nil {
		return SandboxResult{}, err
	}
	// Somebody with access to the server can have changed it outside of the
	// panel. Then it is not a sandbox anymore.
	if err := c.allowed(ctx, target.ID, target.HostConfig, ChangeOptions{}); err != nil {
		return SandboxResult{}, err
	}
	// The engine cannot end a program that runs in a container, so the sandbox
	// does it.
	limit := max(1, int(math.Ceil(options.Limit.Seconds())))
	command := append([]string{"timeout", "-s", "KILL", strconv.Itoa(limit)}, options.Command...)
	created, err := c.api.ExecCreate(ctx, target.ID, client.ExecCreateOptions{AttachStdin: len(options.Input) > 0, AttachStdout: true, AttachStderr: true, Cmd: command})
	if err != nil {
		return SandboxResult{}, translate(err)
	}
	started := time.Now()
	waiting, cancel := context.WithTimeout(ctx, time.Duration(limit)*time.Second+sandboxGrace)
	defer cancel()
	attached, err := c.api.ExecAttach(waiting, created.ID, client.ExecAttachOptions{})
	if err != nil {
		return SandboxResult{}, noPrograms(translate(err))
	}
	defer attached.Close()
	defer context.AfterFunc(waiting, attached.Close)()
	if len(options.Input) > 0 {
		go func() {
			// A program that ends before it reads everything says why by itself.
			_, _ = attached.Conn.Write(options.Input)
			_ = attached.CloseWrite()
		}()
	}
	stdout, stderr := &bothEnds{size: options.Output}, &bothEnds{size: options.Output}
	err = separate(stdout, stderr, attached.Reader)
	took := time.Since(started)
	out := SandboxResult{Stdout: stdout.content(), Stderr: stderr.content(), Cut: stdout.lost > 0 || stderr.lost > 0, Took: took, TimedOut: took >= time.Duration(limit)*time.Second}
	switch {
	case ctx.Err() != nil:
		return SandboxResult{}, ctx.Err()
	case waiting.Err() != nil:
		// Something that the program left behind still has its output.
		out.ExitCode, out.TimedOut = killed, true
		return out, nil
	case err != nil:
		return SandboxResult{}, translate(err)
	}
	out.ExitCode, err = (&terminal{client: c, id: created.ID}).ExitCode(waiting)
	if errors.Is(err, ErrNotFound) {
		// The sandbox ended in the middle, and the program with it.
		out.ExitCode, err = killed, nil
	}
	if err != nil {
		return SandboxResult{}, noPrograms(err)
	}
	return out, nil
}

// killed is the code of a program that somebody ended.
const killed = 137

// bothEnds keeps the start and the end of what a program writes: the first
// problem is in one of them, and what happened is in the other.
type bothEnds struct {
	size       int
	start, end []byte
	lost       int
}

func (b *bothEnds) Write(content []byte) (int, error) {
	written := len(content)
	if free := b.size/2 - len(b.start); free > 0 {
		n := min(free, len(content))
		b.start = append(b.start, content[:n]...)
		content = content[n:]
	}
	b.end = append(b.end, content...)
	if extra := len(b.end) - (b.size - b.size/2); extra > 0 {
		b.lost += extra
		b.end = b.end[:copy(b.end, b.end[extra:])]
	}
	return written, nil
}

func (b *bothEnds) content() []byte {
	if b.lost == 0 {
		return append(b.start, b.end...)
	}
	return slices.Concat(b.start, fmt.Appendf(nil, "\n[… %d bytes …]\n", b.lost), b.end)
}
