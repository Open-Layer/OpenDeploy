package docker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// Docker has no pods, so its SDK does not know them. Podman has them in another
// part of its API, that answers in the same socket. See docs/adr/0017-podman.md.

// podAnswer is a pod, as the list of Podman has it.
type podAnswer struct {
	ID         string `json:"Id"`
	Name       string
	Status     string
	InfraID    string `json:"InfraId"`
	Created    time.Time
	Networks   []string
	Containers []struct {
		ID     string `json:"Id"`
		Names  string
		Status string
	}
}

// podmanError is what Podman says when it does not do something.
type podmanError struct {
	status  int
	message string
}

func (e *podmanError) Error() string { return daemonPrefix + e.message }

// Is says which of the errors of the SDK it is.
func (e *podmanError) Is(target error) bool {
	switch {
	case e.status == http.StatusNotFound:
		return target == errdefs.ErrNotFound
	case e.status == http.StatusBadRequest:
		return target == errdefs.ErrInvalidArgument
	case e.status == http.StatusConflict, strings.Contains(e.message, "state improper"):
		return target == errdefs.ErrConflict
	}
	return false
}

// podmanAPI is the version of the API of Podman that every version from 4.0
// answers.
const podmanAPI = "4.0.0"

var podmanVersion = regexp.MustCompile(`^[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$`)

// podmanAPIOf reads the version of the API of Podman.
func podmanAPIOf(version client.ServerVersionResult) string {
	for _, component := range version.Components {
		if said := component.Details["APIVersion"]; component.Name == podmanEngine && podmanVersion.MatchString(said) {
			return said
		}
	}
	return podmanAPI
}

// libpod asks Podman for something that Docker does not have. The path starts
// after "/libpod", and the caller checked the names that it has. It writes the
// answer in out, if there is one.
func (a adapted) libpod(ctx context.Context, method, path string, query url.Values, in, out any) error {
	return a.libpodWith(ctx, method, path, query, http.Header{}, in, out)
}

func (a adapted) libpodWith(ctx context.Context, method, path string, query url.Values, header http.Header, in, out any) error {
	if engine, err := a.engineNow(ctx); err != nil {
		return err
	} else if engine != remote.EnginePodman {
		return ErrNoPods
	}
	dial := a.Dialer()
	transport := &http.Transport{
		DialContext:            func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 64 << 10,
	}
	defer transport.CloseIdleConnections()
	address := url.URL{Scheme: "http", Host: "podman", Path: "/v" + a.kind.libpodVersion() + "/libpod" + path, RawQuery: query.Encode()}
	var body io.Reader = http.NoBody
	if in != nil {
		content, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(content)
	}
	request, err := http.NewRequestWithContext(ctx, method, address.String(), body)
	if err != nil {
		return err
	}
	request.Header = header
	if in != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	said, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	switch {
	case err != nil:
		return err
	case len(said) > maxAnswer:
		return errTooLong
	case response.StatusCode == http.StatusNotModified:
		// It already was like that.
		return nil
	case response.StatusCode >= http.StatusBadRequest:
		return &podmanError{status: response.StatusCode, message: podmanMessage(response.StatusCode, said)}
	case out == nil:
		return nil
	}
	if err := json.Unmarshal(said, out); err != nil {
		return fmt.Errorf("the answer of Podman is not the one that the panel knows: %w", err)
	}
	return nil
}

// podmanMessage reads why Podman did not do something. For a pod it can say one
// thing for each container.
func podmanMessage(status int, body []byte) string {
	var said struct {
		Message string `json:"message"`
		Errs    []any
	}
	_ = json.Unmarshal(body, &said)
	if said.Message != "" {
		return said.Message
	}
	var lines []string
	for _, item := range said.Errs {
		if text, ok := item.(string); ok && text != "" {
			lines = append(lines, text)
		}
	}
	if len(lines) == 0 {
		return http.StatusText(status)
	}
	return strings.Join(lines, "\n")
}

// podsNow lists the pods as Podman has them.
func (c *Client) podsNow(ctx context.Context) ([]podAnswer, error) {
	pods, _, err := again(ctx, func() ([]podAnswer, error) {
		var pods []podAnswer
		err := c.api.libpod(ctx, http.MethodGet, "/pods/json", nil, nil, &pods)
		return pods, err
	})
	return pods, translate(err)
}

// Pods lists every pod.
func (c *Client) Pods(ctx context.Context) ([]Pod, error) {
	answers, err := c.podsNow(ctx)
	if err != nil {
		return nil, err
	}
	// The list of the pods does not have their ports.
	listed, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, translate(err)
	}
	ports := map[string][]PublishedPort{}
	for _, item := range listed.Items {
		ports[item.ID] = c.summaryOf(item).Ports
	}
	pods := make([]Pod, 0, len(answers))
	for _, answer := range answers {
		pods = append(pods, c.podOf(answer, ports))
	}
	slices.SortFunc(pods, func(a, b Pod) int { return cmp.Compare(a.Name, b.Name) })
	return pods, nil
}

func (c *Client) podOf(answer podAnswer, ports map[string][]PublishedPort) Pod {
	pod := Pod{ID: answer.ID, Name: answer.Name, State: strings.ToLower(answer.Status), Created: answer.Created.UTC(), Networks: slices.Sorted(slices.Values(answer.Networks))}
	if !slices.Contains(PodStates, pod.State) {
		pod.State = PodError
	}
	for _, item := range answer.Containers {
		pod.Self = pod.Self || c.isSelf(item.ID)
		pod.Ports = append(pod.Ports, ports[item.ID]...)
		if item.ID != answer.InfraID {
			pod.Containers = append(pod.Containers, PodContainer{ID: item.ID, Name: ownName(strings.Split(item.Names, ",")), State: stateLikeDocker(item.Status)})
		}
	}
	// Every container of a pod has the ports of the pod.
	pod.Ports = sortedPorts(pod.Ports)
	slices.SortFunc(pod.Containers, func(a, b PodContainer) int { return cmp.Compare(a.Name, b.Name) })
	return pod
}

// Pod describes a pod.
func (c *Client) Pod(ctx context.Context, name string) (Pod, error) {
	pods, err := c.Pods(ctx)
	if err != nil {
		return Pod{}, err
	}
	for _, pod := range pods {
		if pod.ID == name || pod.Name == name {
			return pod, nil
		}
	}
	return Pod{}, fmt.Errorf("%w: there is no pod with the name %q", ErrNotFound, name)
}

// members finds a pod that a request wants to change, and its containers. It
// refuses the one of the panel.
func (c *Client) members(ctx context.Context, name string) (id string, containers []container.InspectResponse, err error) {
	pods, err := c.podsNow(ctx)
	if err != nil {
		return "", nil, err
	}
	at := slices.IndexFunc(pods, func(pod podAnswer) bool { return pod.ID == name || pod.Name == name })
	if at < 0 {
		return "", nil, fmt.Errorf("%w: there is no pod with the name %q", ErrNotFound, name)
	}
	for _, item := range pods[at].Containers {
		found, err := c.ours(ctx, item.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		containers = append(containers, found)
	}
	// The identifier goes in a path.
	if err := checkName(pods[at].ID); err != nil {
		return "", nil, translate(err)
	}
	return pods[at].ID, containers, nil
}

// ControlPod starts, stops or restarts the containers of a pod.
func (c *Client) ControlPod(ctx context.Context, name string, action Action, options ChangeOptions) error {
	if !slices.Contains(PodActions, action) {
		return fmt.Errorf("%w: unknown action %q", ErrInvalid, action)
	}
	id, containers, err := c.members(ctx, name)
	if err != nil {
		return err
	}
	if action != ActionStop {
		if err := c.startable(options, containers...); err != nil {
			return err
		}
	}
	if action != ActionStart {
		if !options.AllowHostAccess && slices.ContainsFunc(containers, isProxy) {
			return &HostAccessError{Reasons: []string{HostPanel}}
		}
		// A container that ends with itself is deleted when it stops.
		var leaving []container.InspectResponse
		for _, item := range containers {
			if endsWithItself(item) {
				leaving = append(leaving, item)
			}
		}
		if err := c.deletable(ctx, options, leaving...); err != nil {
			return err
		}
	}
	if action != ActionStart {
		if err := c.stopPod(ctx, id); err != nil || action == ActionStop {
			return err
		}
	}
	return c.startPod(ctx, id)
}

// stopPod stops every container of a pod. Podman does nothing with a pod where
// one of them is stopped already, and says that it is all right.
func (c *Client) stopPod(ctx context.Context, id string) error {
	if err := c.api.libpod(ctx, http.MethodPost, "/pods/"+id+"/stop", nil, nil, nil); err != nil {
		return translate(err)
	}
	pods, err := c.podsNow(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(pods, func(pod podAnswer) bool { return pod.ID == id })
	if at < 0 {
		// Its containers deleted themselves, and the pod with them.
		return nil
	}
	// The one of Podman has the network of the others, so it is the last.
	for _, last := range []bool{false, true} {
		for _, item := range pods[at].Containers {
			state := stateLikeDocker(item.Status)
			if (item.ID == pods[at].InfraID) != last || state != StateRunning && state != StatePaused {
				continue
			}
			if _, err := c.api.ContainerStop(ctx, item.ID, client.ContainerStopOptions{}); err != nil && !errors.Is(translate(err), ErrNotFound) {
				return translate(err)
			}
		}
	}
	return nil
}

// portPause is how long the panel waits for the ports of a pod that stopped. The
// tests make it shorter.
var portPause = time.Second

// startPod starts every container of a pod. Without root, the ports of one that
// just stopped can take an instant to be free. That is also why the panel does
// not use the restart of Podman, which does not wait and leaves the pod halfway.
func (c *Client) startPod(ctx context.Context, id string) error {
	for try := 0; ; try++ {
		err := translate(c.api.libpod(ctx, http.MethodPost, "/pods/"+id+"/start", nil, nil, nil))
		if !errors.Is(err, ErrPortTaken) || try == 5 {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(portPause):
		}
	}
}

// RemovePod deletes a pod with its containers.
func (c *Client) RemovePod(ctx context.Context, name string, options RemoveOptions) error {
	id, containers, err := c.members(ctx, name)
	if err != nil {
		return err
	}
	if err := c.deletable(ctx, ChangeOptions{AllowHostAccess: options.AllowHostAccess}, containers...); err != nil {
		return err
	}
	return translate(c.api.libpod(ctx, http.MethodDelete, "/pods/"+id, url.Values{"force": {strconv.FormatBool(options.Force)}}, nil, nil))
}
