package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

const (
	// proxyLabel marks the container of the proxy, and has the way in which it
	// was created. With another one, the panel creates it again.
	proxyLabel = "io.opendeploy.proxy"
	// proxyCapability lets it open the ports of the web without being root.
	proxyCapability = "NET_BIND_SERVICE"
	// proxyUser is who runs it. Its volume belongs to them.
	proxyUser = 10002
	// proxyConfig is where its configuration is.
	proxyConfig = ProxyFiles + "/config.json"
	// proxyNext is where the panel leaves a new one until the proxy accepts it.
	proxyNext = ProxyFiles + "/next.json"
	// proxyTime is how long a change of the proxy can take, with the download
	// of its image apart.
	proxyTime = 3 * time.Minute
	// maxProxyFile is the largest file that the panel reads from its volume.
	maxProxyFile = 4 << 20
)

// theProxy returns the container of the proxy. One that somebody else created
// with its name is not it, whatever its labels say: the proxy receives private
// keys. It has a capability and a label, and only the panel and an administrator
// can create a container with one of them.
func (c *Client) theProxy(ctx context.Context) (container.InspectResponse, error) {
	result, err := c.api.ContainerInspect(ctx, ProxyName, client.ContainerInspectOptions{})
	if err != nil {
		return container.InspectResponse{}, translate(err)
	}
	if !isProxy(result.Container) {
		return container.InspectResponse{}, fmt.Errorf("%w: %s", ErrNameTaken, ProxyName)
	}
	return result.Container, nil
}

func isProxy(found container.InspectResponse) bool {
	return found.Config != nil && found.Config.Labels[proxyLabel] != "" && found.HostConfig != nil && len(found.HostConfig.CapAdd) > 0
}

// Proxy describes the proxy of the server.
func (c *Client) Proxy(ctx context.Context) (ProxyStatus, error) {
	found, err := c.theProxy(ctx)
	if err != nil {
		return ProxyStatus{}, err
	}
	out := ProxyStatus{ID: found.ID, Version: proxyVersion(), Networks: proxyNetworks(found)}
	if found.State != nil {
		out.State = string(found.State.Status)
	}
	return out, nil
}

func proxyVersion() string {
	_, version, _ := strings.Cut(ProxyImage, ":")
	version, _, _ = strings.Cut(version, "@")
	return version
}

// proxyNetworks are the networks of the applications where the proxy is.
func proxyNetworks(found container.InspectResponse) []string {
	var out []string
	if found.NetworkSettings != nil {
		for name := range found.NetworkSettings.Networks {
			if name != ProxyName {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return out
}

// proxyPlan is the container of the proxy. It has no path of the server and no
// socket of Docker. The capability is only what its program asks for to start,
// and it also makes the panel protect the container and its volume: see
// hostAccess.
func proxyPlan(spec ProxySpec) (blueprint, error) {
	ports := network.PortMap{}
	for _, port := range []struct {
		inside   string
		outside  uint16
		protocol network.IPProtocol
	}{{"80", spec.HTTPPort, network.TCP}, {"443", spec.HTTPSPort, network.TCP}, {"443", spec.HTTPSPort, network.UDP}} {
		inside, err := network.ParsePort(port.inside + "/" + string(port.protocol))
		if err != nil {
			return blueprint{}, err
		}
		binding := network.PortBinding{HostPort: strconv.Itoa(int(port.outside))}
		if spec.Address != "" {
			if binding.HostIP, err = netip.ParseAddr(spec.Address); err != nil {
				return blueprint{}, fmt.Errorf("%w: %q is not an address", ErrInvalid, spec.Address)
			}
		}
		ports[inside] = []network.PortBinding{binding}
	}
	exposed := network.PortSet{}
	for port := range ports {
		exposed[port] = struct{}{}
	}
	plan := blueprint{
		name: ProxyName,
		config: &container.Config{
			Image: ProxyImage, User: fmt.Sprintf("%d:%d", proxyUser, proxyUser), ExposedPorts: exposed, WorkingDir: ProxyData,
			Cmd: []string{"caddy", "run", "--config", proxyConfig},
		},
		host: &container.HostConfig{
			PortBindings:   ports,
			RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
			ReadonlyRootfs: true,
			CapDrop:        []string{"ALL"},
			CapAdd:         []string{proxyCapability},
			SecurityOpt:    []string{"no-new-privileges"},
			Mounts:         []mount.Mount{{Type: mount.TypeVolume, Source: ProxyName, Target: ProxyData}},
			// The image has a volume there, and the program does not need it. The
			// other one has the socket of ProxyAdmin.
			Tmpfs:       map[string]string{"/config": "", "/tmp": ""},
			NetworkMode: ProxyName,
		},
		// What leaves the server goes through its own network, whatever the
		// ones of the applications are.
		main: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{ProxyName: {GwPriority: 100}}},
	}
	described, err := json.Marshal([]any{plan.config, plan.host})
	if err != nil {
		return blueprint{}, err
	}
	plan.config.Labels = map[string]string{proxyLabel: shortHash(string(described))}
	return plan, nil
}

// SetProxy makes the proxy of the server be as somebody describes it.
func (c *Client) SetProxy(ctx context.Context, spec ProxySpec) error {
	unlock, ok := c.lock(ProxyName)
	if !ok {
		return ErrBusy
	}
	defer unlock()
	plan, err := proxyPlan(spec)
	if err != nil {
		return err
	}
	old, err := c.theProxy(ctx)
	missing := errors.Is(err, ErrNotFound)
	if err != nil && !missing {
		return err
	}
	if spec.Networks, err = c.networksThatExist(ctx, spec.Networks); err != nil {
		return err
	}
	home := false
	if !missing {
		if home, err = c.atHome(ctx, old); err != nil {
			return err
		}
	}
	if !home || old.Config.Labels[proxyLabel] != plan.config.Labels[proxyLabel] {
		return c.createProxy(ctx, spec, plan, old, missing)
	}

	ctx, cancel := detached(ctx, proxyTime)
	defer cancel()
	before := proxyNetworks(old)
	if err := c.joinNetworks(ctx, old.ID, before, spec.Networks); err != nil {
		return err
	}
	if old.State == nil || !old.State.Running {
		// It does not start with a network that is gone.
		if err := c.leaveNetworks(ctx, old.ID, before, spec.Networks); err != nil {
			return err
		}
		if err := c.putConfig(ctx, old.ID, proxyConfig, spec); err != nil {
			return err
		}
		if _, err := c.api.ContainerStart(ctx, old.ID, client.ContainerStartOptions{}); err != nil {
			return translate(err)
		}
		return c.proxyReady(ctx, old.ID)
	}
	if err := c.reloadProxy(ctx, old.ID, spec); err != nil {
		return err
	}
	return c.leaveNetworks(ctx, old.ID, before, spec.Networks)
}

// createProxy creates the container, or puts a new one in the place of the one
// that there is. When the new one does not work, the old one comes back.
func (c *Client) createProxy(ctx context.Context, spec ProxySpec, plan blueprint, old container.InspectResponse, missing bool) error {
	if _, err := c.api.ImageInspect(ctx, ProxyImage); errors.Is(translate(err), ErrNotFound) {
		quiet := func(PullProgress) error { return nil }
		if err := c.PullImage(ctx, ProxyImage, nil, ChangeOptions{AllowHostAccess: true}, quiet); err != nil {
			return err
		}
	} else if err != nil {
		return translate(err)
	}
	ctx, cancel := detached(ctx, proxyTime)
	defer cancel()
	if found, err := c.api.NetworkInspect(ctx, ProxyName, client.NetworkInspectOptions{}); errors.Is(translate(err), ErrNotFound) {
		if _, err := c.createNetwork(ctx, NetworkSpec{Name: ProxyName, Labels: map[string]string{proxyLabel: "network"}}, nil, ChangeOptions{AllowHostAccess: true}); err != nil {
			return err
		}
	} else if err != nil {
		return translate(err)
	} else if found.Network.Labels[proxyLabel] == "" {
		// It could be one where nobody from outside reaches it.
		return fmt.Errorf("%w: the network %s is not of the panel", ErrNameTaken, ProxyName)
	}

	created, err := c.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: ProxyName, Labels: map[string]string{proxyLabel: "data"}})
	if err != nil {
		return translate(err)
	}
	// Docker answers with the one that has the name, whoever created it.
	if found := created.Volume; found.Labels[proxyLabel] == "" || len(found.Options) > 0 {
		return fmt.Errorf("%w: the volume %s is not of the panel", ErrNameTaken, ProxyName)
	}

	prepare := func(ctx context.Context, id string) error {
		if err := c.putConfig(ctx, id, proxyConfig, spec); err != nil {
			return err
		}
		return c.joinNetworks(ctx, id, nil, spec.Networks)
	}
	if !missing {
		_, err := c.swap(ctx, old, plan, swapping{start: true, prepare: prepare, ready: c.proxyReady, wait: time.Minute})
		return err
	}
	change, err := c.create(ctx, plan)
	if err != nil {
		return err
	}
	if err = prepare(ctx, change.ID); err == nil {
		if _, err = c.api.ContainerStart(ctx, change.ID, client.ContainerStartOptions{}); err == nil {
			err = c.proxyReady(ctx, change.ID)
		}
	}
	if err != nil {
		c.discard(ctx, change.ID)
		return translate(err)
	}
	return nil
}

// putConfig writes a configuration in the volume of the proxy, with the files
// that it names. It can have private keys, so only the proxy reads it.
func (c *Client) putConfig(ctx context.Context, id, file string, spec ProxySpec) error {
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	inside := func(header *tar.Header) *tar.Header {
		header.Uid, header.Gid, header.ModTime = proxyUser, proxyUser, time.Now()
		return header
	}
	_ = w.WriteHeader(inside(&tar.Header{Typeflag: tar.TypeDir, Name: "./opendeploy/", Mode: 0o700}))
	write := func(name string, content []byte) {
		_ = w.WriteHeader(inside(&tar.Header{Name: "./opendeploy/" + path.Base(name), Mode: 0o600, Size: int64(len(content))}))
		_, _ = w.Write(content)
	}
	for name, content := range spec.Files {
		write(name, content)
	}
	write(file, spec.Config)
	if err := w.Close(); err != nil {
		return err
	}
	_, err := c.api.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: ProxyData, Content: &archive})
	return translate(err)
}

// reloadProxy gives the proxy that runs another configuration, if it is not the
// one that it has.
func (c *Client) reloadProxy(ctx context.Context, id string, spec ProxySpec) error {
	if current, err := c.readFile(ctx, id, proxyConfig, maxProxyFile); err == nil && bytes.Equal(current, spec.Config) {
		return nil
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err := c.putConfig(ctx, id, proxyNext, spec); err != nil {
		return err
	}
	text, code, err := c.runInProxy(ctx, id, "caddy", "reload", "--config", proxyNext, "--address", ProxyAdmin)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("%w: %s", ErrProxyConfig, lastLine(text))
	}
	// From here on, it also starts with this one.
	return c.putConfig(ctx, id, proxyConfig, spec)
}

// lastLine is the one where a program says what went wrong.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// runInProxy runs one of the programs of the proxy, and returns what it wrote.
func (c *Client) runInProxy(ctx context.Context, id string, command ...string) (text string, code int, err error) {
	created, err := c.api.ExecCreate(ctx, id, client.ExecCreateOptions{TTY: true, AttachStdout: true, AttachStderr: true, Cmd: command})
	if err != nil {
		return "", 0, translate(err)
	}
	attached, err := c.api.ExecAttach(ctx, created.ID, client.ExecAttachOptions{TTY: true})
	if err != nil {
		return "", 0, translate(err)
	}
	defer attached.Close()
	stop := context.AfterFunc(ctx, attached.Close)
	defer stop()
	said, _ := io.ReadAll(io.LimitReader(attached.Reader, 64<<10))
	code, err = (&terminal{client: c, id: created.ID}).ExitCode(ctx)
	return string(said), code, err
}

// proxyReady waits until the proxy uses its configuration.
func (c *Client) proxyReady(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		result, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return translate(err)
		}
		state := result.Container.State
		if state == nil || !state.Running || result.Container.RestartCount > 0 {
			return fmt.Errorf("%w: %s", ErrProxyConfig, c.lastWords(ctx, id))
		}
		// It answers when it has a configuration, and the same one again changes
		// nothing.
		if _, code, err := c.runInProxy(ctx, id, "caddy", "reload", "--config", proxyConfig, "--address", ProxyAdmin); err == nil && code == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: it does not answer", ErrProxyConfig)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// lastWords is the last line that the proxy wrote.
func (c *Client) lastWords(ctx context.Context, id string) string {
	last := "it ended"
	_ = c.readLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Tail: "1"}, func(found []LogLine) error {
		for _, line := range found {
			last = line.Text
		}
		return nil
	})
	return last
}

// networksThatExist leaves out the networks that are gone. So are their
// applications.
func (c *Client) networksThatExist(ctx context.Context, names []string) ([]string, error) {
	result, err := c.api.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, translate(err)
	}
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return !slices.ContainsFunc(result.Items, func(n network.Summary) bool { return n.Name == name })
	}), nil
}

// joinNetworks puts the proxy in the networks where it is not. One can go away
// meanwhile.
func (c *Client) joinNetworks(ctx context.Context, id string, before, after []string) error {
	for _, name := range after {
		if slices.Contains(before, name) || name == ProxyName {
			continue
		}
		_, err := c.api.NetworkConnect(ctx, name, client.NetworkConnectOptions{Container: id, EndpointConfig: &network.EndpointSettings{}})
		if err = networkError(err); err != nil && !errors.Is(err, ErrNotFound) && !strings.Contains(err.Error(), "already exists") {
			return err
		}
	}
	return nil
}

// leaveNetworks takes the proxy out of the networks where nobody needs it.
func (c *Client) leaveNetworks(ctx context.Context, id string, before, after []string) error {
	for _, name := range before {
		if slices.Contains(after, name) {
			continue
		}
		if err := c.leave(ctx, id, name); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) leave(ctx context.Context, id, name string) error {
	_, err := c.api.NetworkDisconnect(ctx, name, client.NetworkDisconnectOptions{Container: id, Force: true})
	if err = networkError(err); err != nil && !errors.Is(err, ErrNotFound) && !strings.Contains(err.Error(), "is not connected") {
		return err
	}
	return nil
}

// removeNetwork deletes a network. The proxy leaves it before, when nobody else
// is there: Docker does not delete one with somebody inside.
func (c *Client) removeNetwork(ctx context.Context, id string) error {
	_, err := c.api.NetworkRemove(ctx, id, client.NetworkRemoveOptions{})
	if !errdefs.IsPermissionDenied(err) {
		return err
	}
	found, failed := c.api.NetworkInspect(ctx, id, client.NetworkInspectOptions{})
	if failed != nil || found.Network.Name == ProxyName {
		return err
	}
	proxy, failed := c.theProxy(ctx)
	if failed != nil || proxy.NetworkSettings == nil {
		return err
	}
	// The network only has the containers that run, and for Podman a proxy that
	// is stopped uses it too.
	delete(found.Network.Containers, proxy.ID)
	if _, inside := proxy.NetworkSettings.Networks[found.Network.Name]; !inside || len(found.Network.Containers) > 0 {
		return err
	}
	if failed := c.leave(ctx, proxy.ID, id); failed != nil {
		return err
	}
	if _, err = c.api.NetworkRemove(ctx, id, client.NetworkRemoveOptions{}); err != nil && !errdefs.IsNotFound(err) {
		// Somebody else uses it, so its applications still need the proxy.
		_ = c.joinNetworks(ctx, proxy.ID, nil, []string{found.Network.Name})
	}
	return err
}

// RemoveProxy deletes the container of the proxy and its network.
func (c *Client) RemoveProxy(ctx context.Context) error {
	unlock, ok := c.lock(ProxyName)
	if !ok {
		return ErrBusy
	}
	defer unlock()
	ctx, cancel := detached(ctx, proxyTime)
	defer cancel()
	found, err := c.theProxy(ctx)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := c.api.ContainerRemove(ctx, found.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
		if err = translate(err); !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	// Somebody can have put another container there. Then it stays.
	_, _ = c.api.NetworkRemove(ctx, ProxyName, client.NetworkRemoveOptions{})
	return nil
}

// ProxyFile reads a small file of the volume of the proxy.
func (c *Client) ProxyFile(ctx context.Context, file string) ([]byte, error) {
	found, err := c.theProxy(ctx)
	if err != nil {
		return nil, err
	}
	return c.readFile(ctx, found.ID, path.Join(ProxyData, path.Join("/", file)), maxProxyFile)
}

// readFile reads a file of a container that is not larger than most.
func (c *Client) readFile(ctx context.Context, id, file string, most int64) ([]byte, error) {
	result, err := c.api.CopyFromContainer(ctx, id, client.CopyFromContainerOptions{SourcePath: file})
	if err != nil {
		return nil, translate(err)
	}
	defer func() { _ = result.Content.Close() }()
	files := tar.NewReader(result.Content)
	header, err := files.Next()
	if err != nil {
		return nil, translate(err)
	}
	if header.Typeflag != tar.TypeReg || header.Size > most {
		return nil, fmt.Errorf("%w: %s is not a small file", ErrInvalid, file)
	}
	return io.ReadAll(files)
}
