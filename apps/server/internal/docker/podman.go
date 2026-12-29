package docker

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// Podman answers the API of Docker too, with some differences. This file has
// them, so the rest of the package only knows one engine. See
// docs/adr/0017-podman.md.

// podmanNetwork is the network that Podman has where Docker has "bridge".
const podmanNetwork = "podman"

// adapted is the SDK, for the two engines.
type adapted struct {
	guarded
	kind *kind
}

// kind remembers which engine listens in a socket.
type kind struct {
	mu     sync.Mutex
	socket string
	engine remote.Engine
	// api is the version of the part of the API that only Podman has.
	api string
	// door is where the engine is, or nil for the one of the panel.
	door Door
}

// podmanEngine is how Podman calls itself in its version.
const podmanEngine = "Podman Engine"

// libpodVersion is the version of the part of the API that only Podman has.
func (k *kind) libpodVersion() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return cmp.Or(k.api, podmanAPI)
}

// engineOf reads who answers the API.
func engineOf(version client.ServerVersionResult) remote.Engine {
	for _, component := range version.Components {
		if component.Name == podmanEngine {
			return remote.EnginePodman
		}
	}
	return remote.EngineDocker
}

// engineNow says which engine answers. It asks once.
func (a adapted) engineNow(ctx context.Context) (remote.Engine, error) {
	socket := ""
	if a.kind.door != nil {
		socket = a.kind.door.Socket()
	}
	a.kind.mu.Lock()
	defer a.kind.mu.Unlock()
	if a.kind.engine != "" && a.kind.socket == socket {
		return a.kind.engine, nil
	}
	version, _, err := again(ctx, func() (client.ServerVersionResult, error) {
		return a.guarded.ServerVersion(ctx, client.ServerVersionOptions{})
	})
	if err != nil {
		return "", err
	}
	a.kind.socket, a.kind.engine, a.kind.api = socket, engineOf(version), podmanAPIOf(version)
	return a.kind.engine, nil
}

// podman says whether the engine is Podman. When nobody answers, what comes
// after this fails too.
func (a adapted) podman(ctx context.Context) bool {
	engine, err := a.engineNow(ctx)
	return err == nil && engine == remote.EnginePodman
}

// shortName writes the name of an image as Docker does: Podman writes the whole
// one.
func shortName(name string) string {
	if rest, found := strings.CutPrefix(name, DockerHub+"/"); found {
		return strings.TrimPrefix(rest, "library/")
	}
	return name
}

// wholeName writes the name of an image as Podman does. For Podman, a short one is
// first the one of an image that somebody built in the server, or of any registry,
// so another image could take the place of the one of Docker Hub.
func wholeName(name string) string {
	if strings.HasPrefix(name, "sha256:") || imageID.MatchString(name) {
		return name
	}
	registry, path := splitName(name)
	if registry == DockerHub && !strings.Contains(path, "/") {
		path = "library/" + path
	}
	return registry + "/" + path
}

// imageID is an identifier of an image, or the start of one.
var imageID = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

func shortNames(names []string) {
	for i, name := range names {
		names[i] = shortName(name)
	}
}

// networkName is the one that Podman gives to a network of Docker.
func networkName(name string) string {
	if name == network.NetworkBridge {
		return podmanNetwork
	}
	return name
}

func (a adapted) ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	if a.podman(ctx) {
		if err := readableByPodman(options); err != nil {
			return client.ContainerCreateResult{}, err
		}
		if options.Config != nil {
			copied := *options.Config
			copied.Image = wholeName(copied.Image)
			options.Config = &copied
		}
		if host := options.HostConfig; host != nil {
			copied := *host
			if copied.Init != nil && *copied.Init && copied.PidMode != "" && !copied.PidMode.IsPrivate() {
				// Podman only has a first process in a container with its own.
				copied.Init = nil
			}
			if swap := copied.MemorySwappiness; swap != nil && *swap <= 0 {
				copied.MemorySwappiness = nil
			}
			if options.Config != nil {
				if err := a.foldersExist(ctx, options.Config.Image, copied.Mounts); err != nil {
					return client.ContainerCreateResult{}, err
				}
			}
			copied.Mounts, copied.Binds = withoutCopies(copied.Mounts, copied.Binds)
			options.HostConfig = &copied
		}
		if networking := options.NetworkingConfig; networking != nil {
			if endpoint, found := networking.EndpointsConfig[network.NetworkBridge]; found {
				endpoints := map[string]*network.EndpointSettings{podmanNetwork: endpoint}
				for name, other := range networking.EndpointsConfig {
					if name != network.NetworkBridge {
						endpoints[name] = other
					}
				}
				options.NetworkingConfig = &network.NetworkingConfig{EndpointsConfig: endpoints}
			}
		}
	}
	return a.guarded.ContainerCreate(ctx, options)
}

// readableByPodman fails when Podman would read in another way what a container
// asks for. It writes its mounts and its labels as the options of a command, and
// reads them again: a "," in a path starts another option, as the name of a
// volume, and a "=" in the name of a label ends it.
func readableByPodman(options client.ContainerCreateOptions) error {
	if options.Config != nil {
		for name := range options.Config.Labels {
			if strings.Contains(name, "=") {
				return refusal{fmt.Errorf("%sthe name of a label of Podman cannot have a =: %s", daemonPrefix, name), errdefs.ErrInvalidArgument}
			}
		}
	}
	if options.HostConfig == nil {
		return nil
	}
	for _, m := range options.HostConfig.Mounts {
		if text := m.Source + m.Target; strings.ContainsFunc(text, func(letter rune) bool { return letter == ',' || letter == '"' || unicode.IsControl(letter) }) {
			return refusal{fmt.Errorf("%sthe paths of a mount of Podman cannot have a comma or a quote: %s", daemonPrefix, m.Target), errdefs.ErrInvalidArgument}
		}
		if m.VolumeOptions != nil && m.VolumeOptions.Subpath != "" {
			// Podman would mount the whole volume, and say nothing.
			return refusal{fmt.Errorf("%sPodman does not mount a folder of a volume: %s", daemonPrefix, m.Target), errdefs.ErrInvalidArgument}
		}
	}
	return nil
}

// podmanObeys says whether Podman does what a label says.
func podmanObeys(label string) bool {
	return label == "PODMAN_SYSTEMD_UNIT" || strings.HasPrefix(label, "io.containers.")
}

// withoutCopies moves the volumes that do not start with what the image has in
// their folder. Podman only reads that option in the short way to write a volume,
// where a name with a "/" would be a path of the server, so such a one stays.
func withoutCopies(mounts []mount.Mount, binds []string) ([]mount.Mount, []string) {
	var left []mount.Mount
	short := slices.Clone(binds)
	for _, m := range mounts {
		if m.Type != mount.TypeVolume || m.VolumeOptions == nil || !m.VolumeOptions.NoCopy || m.VolumeOptions.Subpath != "" ||
			!nameOfVolume.MatchString(m.Source) || strings.Contains(m.Target, ":") {
			left = append(left, m)
			continue
		}
		options := "nocopy"
		if m.ReadOnly {
			options += ",ro"
		}
		short = append(short, m.Source+":"+m.Target+":"+options)
	}
	return left, short
}

// nameOfVolume is what an engine accepts as the name of a volume.
var nameOfVolume = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func (a adapted) VolumePrune(ctx context.Context, options client.VolumePruneOptions) (client.VolumePruneResult, error) {
	result, err := a.guarded.VolumePrune(ctx, options)
	if err != nil && options.All && strings.Contains(err.Error(), "invalid volume filter") && a.podman(ctx) {
		// Podman always deleted the ones with a name too, and only its later
		// versions know that somebody can say so.
		options.All = false
		return a.guarded.VolumePrune(ctx, options)
	}
	return result, err
}

// BuildCachePrune deletes nothing with Podman, which keeps no cache apart from
// its images.
func (a adapted) BuildCachePrune(ctx context.Context, options client.BuildCachePruneOptions) (client.BuildCachePruneResult, error) {
	if a.podman(ctx) {
		return client.BuildCachePruneResult{}, nil
	}
	return a.guarded.BuildCachePrune(ctx, options)
}

// images returns how many images there are, for what the engine says of itself.
func (a adapted) images(ctx context.Context, said int) (int, error) {
	if !a.podman(ctx) {
		return said, nil
	}
	// Podman also counts the steps of a build, which no list shows.
	list, err := a.guarded.ImageList(ctx, client.ImageListOptions{})
	return len(list.Items), err
}

// ImagePrune says itself which images are gone. Podman says some of them, without
// the ones that only other images used.
func (a adapted) ImagePrune(ctx context.Context, options client.ImagePruneOptions) (client.ImagePruneResult, error) {
	if !a.podman(ctx) {
		return a.guarded.ImagePrune(ctx, options)
	}
	ids := func() (map[string]bool, error) {
		list, err := a.guarded.ImageList(ctx, client.ImageListOptions{All: true})
		out := map[string]bool{}
		for _, item := range list.Items {
			out[item.ID] = true
		}
		return out, err
	}
	before, err := ids()
	if err != nil {
		return client.ImagePruneResult{}, err
	}
	result, err := a.guarded.ImagePrune(ctx, options)
	if err == nil && options.Filters["dangling"]["false"] {
		// For Docker these are all the images, and for Podman only the ones with
		// a name.
		var more client.ImagePruneResult
		more, err = a.guarded.ImagePrune(ctx, client.ImagePruneOptions{Filters: make(client.Filters).Add("dangling", "true")})
		result.Report.SpaceReclaimed += more.Report.SpaceReclaimed
	}
	if err != nil {
		return result, err
	}
	after, err := ids()
	result.Report.ImagesDeleted = nil
	for _, id := range slices.Sorted(maps.Keys(before)) {
		if !after[id] {
			result.Report.ImagesDeleted = append(result.Report.ImagesDeleted, image.DeleteResponse{Deleted: id})
		}
	}
	return result, err
}

func (a adapted) ContainerInspect(ctx context.Context, name string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	result, err := a.guarded.ContainerInspect(ctx, name, options)
	if err == nil && a.podman(ctx) {
		likeDocker(&result.Container)
	}
	return result, err
}

func (a adapted) ContainerUpdate(ctx context.Context, id string, options client.ContainerUpdateOptions) (client.ContainerUpdateResult, error) {
	if options.Resources != nil && options.Resources.NanoCPUs > 0 && a.podman(ctx) {
		// Podman takes this limit when it creates a container, and not here.
		resources := *options.Resources
		resources.CPUPeriod, resources.CPUQuota = cpuPeriod, resources.NanoCPUs*cpuPeriod/1e9
		resources.NanoCPUs = 0
		options.Resources = &resources
	}
	return a.guarded.ContainerUpdate(ctx, id, options)
}

// cpuPeriod is the time that the limit of the processors is about, in
// microseconds.
const cpuPeriod = 100_000

// likeDocker writes the description of a container as Docker would.
func likeDocker(c *container.InspectResponse) {
	if host := c.HostConfig; host.NanoCPUs == 0 && host.CPUQuota > 0 && host.CPUPeriod > 0 {
		host.NanoCPUs = host.CPUQuota * 1e9 / host.CPUPeriod
		host.CPUQuota, host.CPUPeriod = 0, 0
	}
	c.Config.Image = shortName(c.Config.Image)
	if c.State != nil {
		c.State.Status = container.ContainerState(stateLikeDocker(string(c.State.Status)))
	}
	// Podman only says the capabilities that a container has over the ones of every
	// container. The one of the proxy and the ones of a copy are of these, and the
	// panel protects both for having them.
	if c.Config.Labels[proxyLabel] != "" {
		c.HostConfig.CapAdd = append(c.HostConfig.CapAdd, proxyCapability)
	}
	if isCopierNamed(c.Name, c.Config.Labels) {
		c.HostConfig.CapAdd = append(c.HostConfig.CapAdd, copierCapability)
	}
	// Podman adds these variables to the ones that somebody chose. In another
	// container they would be the ones of this one.
	home := "/"
	if user, _, _ := strings.Cut(c.Config.User, ":"); user == "" || user == "root" || user == "0" {
		home = "/root"
	}
	c.Config.Env = slices.DeleteFunc(c.Config.Env, func(entry string) bool {
		return entry == "container=podman" || entry == "HOSTNAME="+c.Config.Hostname || entry == "HOME="+home
	})
}

func (a adapted) ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	result, err := a.guarded.ContainerList(ctx, options)
	if err == nil && a.podman(ctx) {
		for i := range result.Items {
			item := &result.Items[i]
			item.Image, item.State = shortName(item.Image), container.ContainerState(stateLikeDocker(string(item.State)))
		}
	}
	return result, err
}

// stateLikeDocker writes the state of a container as Docker does.
func stateLikeDocker(state string) string {
	switch state = strings.ToLower(state); state {
	case "configured", "initialized":
		return StateCreated
	case "stopped":
		return StateExited
	case "stopping":
		return StateRunning
	}
	if !slices.Contains(ContainerStates, state) {
		return StateDead
	}
	return state
}

// podmanContainer is what only Podman says about a container.
type podmanContainer struct {
	ID string `json:"Id"`
	// PodName is empty for one that is not in a pod.
	PodName string
	// Status is the result of its health check, or empty.
	Status string
}

// onlyPodman has what only Podman says about its containers, by their
// identifier. It has nothing with Docker.
func (c *Client) onlyPodman(ctx context.Context) (map[string]podmanContainer, error) {
	if !c.api.podman(ctx) {
		return nil, nil
	}
	var list []podmanContainer
	if err := c.api.libpod(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"true"}}, nil, &list); err != nil {
		return nil, translate(err)
	}
	out := make(map[string]podmanContainer, len(list))
	for _, item := range list {
		out[item.ID] = item
	}
	return out, nil
}

// stoppedByUser says whether somebody stopped a container. Docker only says it
// in its events, and Podman does not say it always there.
func (c *Client) stoppedByUser(ctx context.Context, id string) (bool, error) {
	if !c.api.podman(ctx) {
		return false, nil
	}
	var answer struct{ State struct{ StoppedByUser bool } }
	err := checkName(id)
	if err == nil {
		err = c.api.libpod(ctx, http.MethodGet, "/containers/"+id+"/json", nil, nil, &answer)
	}
	return answer.State.StoppedByUser, translate(err)
}

// startsAgain says whether a container that ended is about to start again.
// Podman starts it in an instant, and until then it only says that it ended.
func startsAgain(c Container, now time.Time) bool {
	if c.StoppedByUser || now.Sub(c.FinishedAt).Abs() > 5*time.Second {
		return false
	}
	switch c.Spec.RestartPolicy {
	case RestartAlways, RestartUnlessStopped:
		return true
	case RestartOnFailure:
		return c.ExitCode != 0 && (c.Spec.MaxRetries == 0 || c.RestartCount < c.Spec.MaxRetries)
	}
	return false
}

// sampleLikeDocker writes the time that all the processors had. Podman says the
// one that somebody used, and the measures need the other one.
func sampleLikeDocker(sample *container.StatsResponse) {
	of := func(at time.Time, stats *container.CPUStats) {
		if cpus := max(uint64(stats.OnlineCPUs), 1); !at.IsZero() {
			stats.SystemUsage = uint64(max(at.UnixNano(), 0)) * cpus
		}
	}
	of(sample.Read, &sample.CPUStats)
}

func (a adapted) ImageList(ctx context.Context, options client.ImageListOptions) (client.ImageListResult, error) {
	result, err := a.guarded.ImageList(ctx, options)
	if err == nil && a.podman(ctx) {
		for _, item := range result.Items {
			shortNames(item.RepoTags)
			shortNames(item.RepoDigests)
		}
	}
	return result, err
}

func (a adapted) ImageInspect(ctx context.Context, name string, options ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	podman := a.podman(ctx)
	if podman {
		name = wholeName(name)
	}
	result, err := a.guarded.ImageInspect(ctx, name, options...)
	if err == nil && podman {
		shortNames(result.RepoTags)
		shortNames(result.RepoDigests)
	}
	return result, err
}

func (a adapted) ImageRemove(ctx context.Context, name string, options client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	podman := a.podman(ctx)
	if podman {
		name = wholeName(name)
	}
	result, err := a.guarded.ImageRemove(ctx, name, options)
	if err == nil && podman {
		for i := range result.Items {
			result.Items[i].Untagged = shortName(result.Items[i].Untagged)
		}
	}
	return result, err
}

func (a adapted) ImageHistory(ctx context.Context, name string, options ...client.ImageHistoryOption) (client.ImageHistoryResult, error) {
	if a.podman(ctx) {
		name = wholeName(name)
	}
	return a.guarded.ImageHistory(ctx, name, options...)
}

func (a adapted) ImageTag(ctx context.Context, options client.ImageTagOptions) (client.ImageTagResult, error) {
	if a.podman(ctx) {
		options.Source = wholeName(options.Source)
	}
	return a.guarded.ImageTag(ctx, options)
}

// noImage is a name that no registry has.
const noImage = "/opendeploy-asks-whether-this-registry-answers:none"

// RegistryLogin says whether a registry accepts some credentials. Podman only
// does it with a user: without one, a registry answers when it says that it does
// not have an image.
func (a adapted) RegistryLogin(ctx context.Context, options client.RegistryLoginOptions) (client.RegistryLoginResult, error) {
	if options.Username != "" || !a.podman(ctx) {
		return a.guarded.RegistryLogin(ctx, options)
	}
	address := RegistryAddress(options.ServerAddress)
	pulled, err := a.ImagePull(ctx, address+noImage, client.ImagePullOptions{})
	if err == nil {
		defer func() { _ = pulled.Close() }()
		err = pulled.Wait(ctx)
	}
	if err == nil {
		return client.RegistryLoginResult{}, nil
	}
	text := strings.ToLower(err.Error())
	asks := strings.Contains(text, "authentication required") || strings.Contains(text, "basic auth")
	if kind := registryKind(text); !asks && (kind == ErrNotFound || kind == ErrDenied) { //nolint:errorlint // it is one of the three
		return client.RegistryLoginResult{}, nil
	}
	return client.RegistryLoginResult{}, err
}

// ExecAttach starts a command, with the size of its terminal. Podman only takes
// the size once it runs.
func (a adapted) ExecAttach(ctx context.Context, id string, options client.ExecAttachOptions) (client.ExecAttachResult, error) {
	result, err := a.guarded.ExecAttach(ctx, id, options)
	if err != nil || !options.TTY || options.ConsoleSize == (client.ConsoleSize{}) || !a.podman(ctx) {
		return result, err
	}
	for range 40 {
		if _, err := a.ExecResize(ctx, id, client.ExecResizeOptions{Height: options.ConsoleSize.Height, Width: options.ConsoleSize.Width}); err == nil || ctx.Err() != nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	return result, nil
}

func (a adapted) NetworkConnect(ctx context.Context, name string, options client.NetworkConnectOptions) (client.NetworkConnectResult, error) {
	if a.podman(ctx) {
		name = networkName(name)
	}
	return a.guarded.NetworkConnect(ctx, name, options)
}

func (a adapted) NetworkDisconnect(ctx context.Context, name string, options client.NetworkDisconnectOptions) (client.NetworkDisconnectResult, error) {
	if a.podman(ctx) {
		name = networkName(name)
	}
	return a.guarded.NetworkDisconnect(ctx, name, options)
}

// The networks that Docker has for the containers that use the one of the
// server, or none. For Podman they are only names.
var onlyNames = []network.Summary{
	{Network: network.Network{Name: network.NetworkHost, ID: network.NetworkHost, Driver: "host", Scope: "local"}},
	{Network: network.Network{Name: network.NetworkNone, ID: network.NetworkNone, Driver: "null", Scope: "local"}},
}

func (a adapted) NetworkList(ctx context.Context, options client.NetworkListOptions) (client.NetworkListResult, error) {
	result, err := a.guarded.NetworkList(ctx, options)
	if err != nil || !a.podman(ctx) {
		return result, err
	}
	for i := range result.Items {
		networkLikeDocker(&result.Items[i].Network)
	}
	if len(options.Filters) == 0 {
		result.Items = append(result.Items, onlyNames...)
	}
	return result, nil
}

// networkMTU is the option of a network with the size of its packets, and
// networkIsolated the one with which Podman keeps the networks of the API of
// Docker apart, as Docker always does.
const (
	networkMTU      = "com.docker.network.driver.mtu"
	networkIsolated = "isolate"
)

// networkLikeDocker writes the options of a network as Docker would. Podman calls
// its main network as Docker does in some answers, and by its own name in the
// others, as the ones about a container: here it always has its own.
func networkLikeDocker(n *network.Network) {
	n.Name = networkName(n.Name)
	delete(n.Options, networkIsolated)
	if mtu, found := n.Options["mtu"]; found {
		delete(n.Options, "mtu")
		n.Options[networkMTU] = mtu
	}
}

// refusal is an error of Podman that Docker says with another kind.
type refusal struct {
	error
	kind error
}

func (r refusal) Unwrap() []error { return []error{r.error, r.kind} }

func (a adapted) NetworkRemove(ctx context.Context, name string, options client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	if !a.podman(ctx) {
		return a.guarded.NetworkRemove(ctx, name, options)
	}
	// With an identifier, Podman does not see that containers use it: it deletes
	// it, and they do not start again.
	found, err := a.guarded.NetworkInspect(ctx, networkName(name), client.NetworkInspectOptions{})
	if err != nil {
		return client.NetworkRemoveResult{}, err
	}
	result, err := a.guarded.NetworkRemove(ctx, networkName(found.Network.Name), options)
	if err != nil && (strings.Contains(err.Error(), "network is being used") || strings.Contains(err.Error(), "cannot be removed")) {
		err = refusal{err, errdefs.ErrPermissionDenied}
	}
	return result, err
}

// volumeLikeDocker writes the options of a volume as Docker would. Podman reads
// the size of one in memory, and keeps it apart too.
func volumeLikeDocker(v *volume.Volume) {
	delete(v.Options, "SIZE")
	delete(v.Options, "INODES")
}

func (a adapted) VolumeList(ctx context.Context, options client.VolumeListOptions) (client.VolumeListResult, error) {
	result, err := a.guarded.VolumeList(ctx, options)
	if err == nil && a.podman(ctx) {
		for i := range result.Items {
			volumeLikeDocker(&result.Items[i])
		}
	}
	return result, err
}

func (a adapted) VolumeInspect(ctx context.Context, name string, options client.VolumeInspectOptions) (client.VolumeInspectResult, error) {
	result, err := a.guarded.VolumeInspect(ctx, name, options)
	if err == nil && a.podman(ctx) {
		volumeLikeDocker(&result.Volume)
	}
	return result, err
}

// ofPodman are the events of a container that only say what Podman does inside.
var ofPodman = []string{"init", "sync", "mount", "unmount", "cleanup", "exited"}

// eventLikeDocker writes an event as Docker would. It is false for one that
// Docker does not have.
func eventLikeDocker(event *Event) bool {
	if event.Action == "remove" {
		event.Action = "destroy"
	}
	// A volume has no other identifier.
	event.ID = cmp.Or(event.ID, event.Name)
	if event.Type != "container" {
		return true
	}
	// Podman says the last two before the container ends, and Docker after.
	event.Asked = event.Action == "kill" || event.Action == "stop" || event.Action == "restart"
	return !slices.Contains(ofPodman, event.Action)
}

func (a adapted) NetworkInspect(ctx context.Context, name string, options client.NetworkInspectOptions) (client.NetworkInspectResult, error) {
	if a.podman(ctx) {
		for _, item := range onlyNames {
			if item.Name == name {
				return client.NetworkInspectResult{Network: network.Inspect{Network: item.Network}}, nil
			}
		}
		name = networkName(name)
	}
	result, err := a.guarded.NetworkInspect(ctx, name, options)
	if err == nil && a.podman(ctx) {
		networkLikeDocker(&result.Network.Network)
	}
	return result, err
}

// mainNetwork is the one where the engine puts a container that says nothing
// about networks.
func (a adapted) mainNetwork(ctx context.Context) string {
	if a.podman(ctx) {
		return podmanNetwork
	}
	return network.NetworkBridge
}
