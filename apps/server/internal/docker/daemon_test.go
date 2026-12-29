package docker

import (
	"archive/tar"
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
)

// daemon is a small Docker for the tests of the client: it speaks its API on
// a socket and keeps its containers in memory. A test can make a step fail,
// which a real Docker does not do when a test needs it.
type daemon struct {
	t *testing.T

	mu         sync.Mutex
	containers map[string]*container.InspectResponse
	images     map[string]map[string]any
	volumes    map[string]map[string]any
	networks   map[string]*network.Network
	created    int
	// health are the next answers of the health check of each image. The last
	// one stays.
	health map[string][]container.HealthStatus
	// loops is how many times more a container of an image ends, and starts
	// again by itself, before it stays up.
	loops map[string]int
	// files are the ones that somebody put in a container, as "web /etc/x".
	files map[string]string
	// steps are the changes that the daemon received, as "stop web".
	steps []string
	// fail answers a step with an error: the status and the message of
	// Docker, by the start of the step, as "stop web", or by the action and
	// the image, as "start nginx:2".
	fail map[string]failure
	// exits makes a container end with a code right after it starts, by its
	// image.
	exits map[string]int
	// shown is what the list says that is the image of a container, by its
	// name. Without it, the list has the image that the container asked for.
	shown map[string]string
	logs  []byte
	stats string
	// samples are the next statistics of each container, by its name. Each
	// request takes one, and stats is the answer after the last.
	samples map[string][]string
	pulls   string
	// newest are the digests of the images in their registries, by their whole
	// name.
	newest map[string][]string
	// auth is the header with the credentials of the last download, and login
	// the last credentials that somebody checked.
	auth  string
	login registry.AuthConfig
	// unexpected receives a request that the daemon does not know, and every
	// one that names something that it does not have.
	unexpected func(r *http.Request)
	// component is the first one of its version. Podman says that it is one.
	component string
	// security are the options that the daemon says that it has.
	security []string
	// pods are the ones of Podman, as its list has them.
	pods []map[string]any
	// stoppedByUser are the containers that somebody stopped, by their
	// identifier. Only Podman says it.
	stoppedByUser map[string]bool
	// before runs before each request. When it returns false, the daemon does
	// nothing for that one.
	before func(r *http.Request) bool
}

type failure struct {
	status  int
	message string
}

func newDaemon(t *testing.T) *daemon {
	t.Helper()
	d := &daemon{
		t:          t,
		containers: map[string]*container.InspectResponse{},
		images:     map[string]map[string]any{},
		volumes:    map[string]map[string]any{},
		networks:   map[string]*network.Network{},
		health:     map[string][]container.HealthStatus{},
		loops:      map[string]int{},
		files:      map[string]string{},
		fail:       map[string]failure{},
		exits:      map[string]int{},
		shown:      map[string]string{},
	}
	d.image("nginx:1", map[string]any{"Env": []string{"PATH=/bin"}, "Cmd": []string{"nginx"}})
	d.image("nginx:2", map[string]any{"Env": []string{"PATH=/sbin"}, "Cmd": []string{"nginx", "-2"}})
	return d
}

// client starts the daemon and returns a client of it.
func (d *daemon) client(self string) *Client {
	d.t.Helper()
	c, err := New("unix://"+d.listen(), "opendeploy/test", self)
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { _ = c.Close() })
	return c
}

// listen starts the daemon, and returns its socket.
func (d *daemon) listen() string {
	d.t.Helper()
	socket := filepath.Join(shortDir(d.t), "d.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		d.t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(d.serve))
	server.Listener = listener
	server.Start()
	d.t.Cleanup(server.Close)
	return socket
}

// imageOf returns the name that an image has in the daemon. Podman looks first
// among the ones that somebody built there, unless the name is whole.
func (d *daemon) imageOf(name string) string {
	if d.component != podmanEngine {
		return name
	}
	if d.images["localhost/"+name] != nil {
		return "localhost/" + name
	}
	return shortName(name)
}

func (d *daemon) image(name string, config map[string]any) {
	d.images[name] = map[string]any{"Id": "sha256:" + name, "Config": config}
	d.images["sha256:"+name] = d.images[name]
}

// add puts a container that runs in the daemon.
func (d *daemon) add(name, image string, change func(c *container.InspectResponse)) string {
	d.created++
	// The start of an identifier is enough to find a container, as in Docker.
	id := fmt.Sprintf("%08x%056x", 0xc0de0000+d.created, 0)
	c := &container.InspectResponse{
		ID: id, Name: "/" + name, Image: "sha256:" + image,
		State:           &container.State{Status: container.StateRunning, Running: true},
		Config:          &container.Config{Image: image, Hostname: id[:12], Env: []string{"PATH=/bin"}, Cmd: []string{"nginx"}},
		HostConfig:      &container.HostConfig{NetworkMode: "bridge", RestartPolicy: container.RestartPolicy{Name: "no"}},
		NetworkSettings: &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{"bridge": {NetworkID: "b"}}},
	}
	if change != nil {
		change(c)
	}
	d.containers[id] = c
	return id
}

func (d *daemon) find(name string) *container.InspectResponse {
	for id, c := range d.containers {
		if id == name || c.Name == "/"+name || (len(name) >= 12 && strings.HasPrefix(id, name)) {
			return c
		}
	}
	return nil
}

// names lists the containers with their state, as "web running".
func (d *daemon) names() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for _, c := range d.containers {
		state := string(c.State.Status)
		if c.State.Paused {
			state = "paused"
		}
		out = append(out, strings.TrimPrefix(c.Name, "/")+" "+state+" "+c.Config.Image)
	}
	slices.Sort(out)
	return out
}

func (d *daemon) answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body != nil {
		_ = json.NewEncoder(w).Encode(body)
	}
}

func (d *daemon) refuse(w http.ResponseWriter, status int, message string) {
	d.answer(w, status, map[string]string{"message": message})
}

func (d *daemon) serve(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.before != nil {
		// Docker does nothing before it has the whole request, and what comes
		// before can cut the connection.
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if !d.before(r) {
			d.refuse(w, http.StatusInternalServerError, "the server is off")
			return
		}
	}
	w.Header().Set("Api-Version", "1.57")
	w.Header().Set("Ostype", "linux")
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		path = path[strings.Index(path[1:], "/")+1:]
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")

	switch {
	case path == "/_ping":
		_, _ = w.Write([]byte("OK"))
	case path == "/version":
		d.answer(w, http.StatusOK, map[string]any{"Components": []map[string]any{{"Name": cmp.Or(d.component, "Engine"), "Details": map[string]string{"APIVersion": "5.4.2"}}}})
	case len(parts) > 3 && parts[1] == "libpod" && parts[2] == "pods":
		d.libpod(w, r, parts[0], parts[3:])
	case len(parts) == 4 && parts[1] == "libpod" && parts[2] == "containers" && parts[3] == "create":
		var request struct {
			Mounts []struct{ Source string }
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		for _, m := range request.Mounts {
			if m.Source == "/gone" {
				d.refuse(w, http.StatusInternalServerError, "statfs /gone: no such file or directory")
				return
			}
		}
		d.answer(w, http.StatusCreated, map[string]any{"Id": d.add("probe", "nginx:1", nil)})
	case len(parts) == 4 && parts[1] == "libpod" && parts[2] == "containers":
		d.answer(w, http.StatusOK, d.libpodContainers())
	case len(parts) == 5 && parts[1] == "libpod" && parts[2] == "containers":
		d.answer(w, http.StatusOK, map[string]any{"State": map[string]any{"StoppedByUser": d.stoppedByUser[parts[3]]}})
	case parts[0] == "distribution":
		name := strings.Join(parts[1:len(parts)-1], "/")
		d.auth = r.Header.Get("X-Registry-Auth")
		if d.component != "" {
			d.refuse(w, http.StatusNotFound, "Not Found")
		} else if d.newest[name] == nil {
			d.refuse(w, http.StatusUnauthorized, "errors:\ndenied: requested access to the resource is denied\nunauthorized: authentication required")
		} else {
			d.answer(w, http.StatusOK, map[string]any{"Descriptor": map[string]any{"digest": d.newest[name][0]}, "Platforms": []any{}})
		}
	case len(parts) > 4 && parts[1] == "libpod" && parts[2] == "manifests":
		name := strings.Join(parts[3:len(parts)-1], "/")
		d.auth = r.Header.Get("X-Registry-Auth")
		if name == "docker.io/library/single:1" {
			d.refuse(w, http.StatusNotFound, `parsing manifest blob "{}" as a "application/vnd.oci.image.manifest.v1+json"`)
			return
		} else if d.newest[name] == nil {
			d.refuse(w, http.StatusNotFound, "reading manifest 1 in "+name+": manifest unknown")
			return
		}
		list := []map[string]any{}
		for _, one := range d.newest[name] {
			list = append(list, map[string]any{"digest": one, "platform": map[string]string{"os": "linux"}})
		}
		d.answer(w, http.StatusOK, map[string]any{"schemaVersion": 2, "manifests": list})
	case path == "/auth":
		_ = json.NewDecoder(r.Body).Decode(&d.login)
		if d.step(w, "login "+d.login.ServerAddress) {
			d.answer(w, http.StatusOK, map[string]string{"Status": "Login Succeeded"})
		}
	case path == "/images/create":
		d.auth = r.Header.Get("X-Registry-Auth")
		d.pull(w, r.URL.Query().Get("fromImage")+":"+r.URL.Query().Get("tag"))
	case parts[0] == "images" && parts[len(parts)-1] == "tag":
		if d.step(w, "tag "+r.URL.Query().Get("repo")+":"+r.URL.Query().Get("tag")) {
			d.answer(w, http.StatusCreated, nil)
		}
	case parts[0] == "images" && r.Method == http.MethodDelete:
		if d.step(w, "delete image "+strings.TrimPrefix(path, "/images/")) {
			d.answer(w, http.StatusOK, []any{})
		}
	case parts[0] == "images":
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/images/"), "/json")
		if image, found := d.images[d.imageOf(name)]; found {
			d.answer(w, http.StatusOK, image)
			return
		}
		d.refuse(w, http.StatusNotFound, "No such image: "+name)
	case path == "/volumes":
		list := []any{}
		for _, item := range d.volumes {
			if labels, _ := item["Labels"].(map[string]string); hasLabels(r, labels) {
				list = append(list, item)
			}
		}
		d.answer(w, http.StatusOK, map[string]any{"Volumes": list})
	case path == "/volumes/create":
		var request struct {
			Name, Driver string
			DriverOpts   map[string]string
			Labels       map[string]string
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		// Docker answers with the one that has the name.
		if existing := d.volumes[request.Name]; existing != nil {
			d.answer(w, http.StatusCreated, existing)
			return
		}
		if d.step(w, "create volume "+request.Name) {
			d.volumes[request.Name] = map[string]any{"Name": request.Name, "Driver": cmp.Or(request.Driver, "local"), "Options": request.DriverOpts, "Labels": request.Labels}
			d.answer(w, http.StatusCreated, d.volumes[request.Name])
		}
	case parts[0] == "volumes" && r.Method == http.MethodDelete && d.volumes[parts[1]] != nil:
		if d.step(w, "delete volume "+parts[1]) {
			delete(d.volumes, parts[1])
			w.WriteHeader(http.StatusNoContent)
		}
	case parts[0] == "volumes":
		if volume, found := d.volumes[parts[1]]; found {
			d.answer(w, http.StatusOK, volume)
			return
		}
		d.refuse(w, http.StatusNotFound, "get "+parts[1]+": no such volume")
	case path == "/containers/json":
		list := []container.Summary{}
		for _, c := range d.containers {
			if r.URL.Query().Get("all") != "1" && !c.State.Running || !hasLabels(r, c.Config.Labels) {
				continue
			}
			list = append(list, container.Summary{Labels: c.Config.Labels, NetworkSettings: &container.NetworkSettingsSummary{Networks: c.NetworkSettings.Networks}, ID: c.ID, Names: []string{c.Name}, Image: cmp.Or(d.shown[strings.TrimPrefix(c.Name, "/")], c.Config.Image), ImageID: c.Image, State: c.State.Status, Mounts: c.Mounts, Ports: publishedBy(c)})
		}
		d.answer(w, http.StatusOK, list)
	case path == "/info":
		d.answer(w, http.StatusOK, map[string]any{"MemTotal": 8000, "SecurityOptions": d.security})
	case path == "/containers/create":
		d.create(w, r)
	case path == "/networks/create":
		var request network.CreateRequest
		_ = json.NewDecoder(r.Body).Decode(&request)
		if d.step(w, "create network "+request.Name) {
			d.networks[request.Name] = &network.Network{ID: request.Name, Name: request.Name, Driver: request.Driver, Internal: request.Internal, Attachable: request.Attachable, Options: request.Options, Labels: request.Labels}
			d.answer(w, http.StatusCreated, network.CreateResponse{ID: request.Name})
		}
	case path == "/networks":
		list := []network.Summary{}
		for _, item := range d.networks {
			if hasLabels(r, item.Labels) {
				list = append(list, network.Summary{Network: *item})
			}
		}
		d.answer(w, http.StatusOK, list)
	case parts[0] == "networks" && r.Method == http.MethodGet && d.networks[parts[1]] != nil:
		d.answer(w, http.StatusOK, network.Inspect{Network: *d.networks[parts[1]], Containers: d.inside(d.networks[parts[1]].Name)})
	case parts[0] == "networks" && r.Method == http.MethodGet && len(parts) == 2:
		d.refuse(w, http.StatusNotFound, "network "+parts[1]+" not found")
	case parts[0] == "networks" && r.Method == http.MethodDelete && d.networks[parts[1]] != nil:
		// Podman looks for the containers with what it receives, and never with
		// the name that belongs to an identifier.
		if len(d.inside(parts[1])) > 0 || d.component != podmanEngine && len(d.inside(d.networks[parts[1]].Name)) > 0 {
			d.refuse(w, http.StatusForbidden, "network "+parts[1]+" has active endpoints")
			return
		}
		if d.step(w, "delete network "+parts[1]) {
			delete(d.networks, parts[1])
			w.WriteHeader(http.StatusNoContent)
		}
	case parts[0] == "networks" && parts[len(parts)-1] == "connect":
		var request struct{ Container string }
		_ = json.NewDecoder(r.Body).Decode(&request)
		if d.step(w, "connect "+parts[1]) {
			d.find(request.Container).NetworkSettings.Networks[parts[1]] = &network.EndpointSettings{}
			d.answer(w, http.StatusOK, nil)
		}
	case parts[0] == "networks" && parts[len(parts)-1] == "disconnect":
		var request struct{ Container string }
		_ = json.NewDecoder(r.Body).Decode(&request)
		if d.step(w, "disconnect "+parts[1]) {
			if c := d.find(request.Container); c != nil {
				delete(c.NetworkSettings.Networks, parts[1])
				if found := d.networks[parts[1]]; found != nil {
					delete(c.NetworkSettings.Networks, found.Name)
				}
			}
			d.answer(w, http.StatusOK, nil)
		}
	case parts[0] == "containers":
		c := d.find(parts[1])
		if c == nil {
			d.refuse(w, http.StatusNotFound, "No such container: "+parts[1])
			return
		}
		action := "remove"
		if len(parts) > 2 {
			action = parts[2]
		}
		d.act(w, r, c, action)
	default:
		if d.unexpected == nil {
			d.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		} else {
			d.unexpected(r)
		}
		d.refuse(w, http.StatusNotImplemented, "not in this test")
	}
}

// libpod answers about the pods, as Podman does.
func (d *daemon) libpod(w http.ResponseWriter, r *http.Request, version string, parts []string) {
	switch {
	case version != "v5.4.2":
		d.refuse(w, http.StatusBadRequest, "wrong version of the API: "+version)
	case r.Method == http.MethodGet && parts[0] == "json":
		d.answer(w, http.StatusOK, d.pods)
	case r.Method == http.MethodDelete:
		if d.step(w, "delete pod "+parts[0]+" "+r.URL.Query().Get("force")) {
			d.answer(w, http.StatusOK, map[string]any{"Id": parts[0]})
		}
	default:
		// Podman only stops a pod where everything runs.
		status := map[string]string{"stop": "Exited", "start": "Running"}[parts[1]]
		if parts[1] == "stop" && d.pods[0]["Status"] != "Running" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if !d.step(w, parts[1]+" pod "+parts[0]) {
			return
		}
		d.pods[0]["Status"] = status
		for _, item := range d.pods[0]["Containers"].([]map[string]string) {
			item["Status"] = strings.ToLower(status)
		}
		d.answer(w, http.StatusOK, map[string]any{"Id": parts[0]})
	}
}

// publishedBy lists the ports that a container has now, as a list does. The
// engine says twice the ones of every address, for IPv4 and for IPv6.
func publishedBy(c *container.InspectResponse) []container.PortSummary {
	var out []container.PortSummary
	if !c.State.Running || c.HostConfig == nil {
		return nil
	}
	for port, hosts := range c.HostConfig.PortBindings {
		for _, host := range hosts {
			number, _ := strconv.ParseUint(host.HostPort, 10, 16)
			for _, address := range []netip.Addr{netip.IPv4Unspecified(), netip.IPv6Unspecified()} {
				if host.HostIP.IsValid() {
					address = host.HostIP
				}
				out = append(out, container.PortSummary{IP: address, PublicPort: uint16(number), PrivatePort: port.Num(), Type: string(port.Proto())})
			}
		}
	}
	return out
}

// libpodContainers lists the containers as Podman does in its own API.
func (d *daemon) libpodContainers() []map[string]any {
	pods := map[string]any{}
	for _, pod := range d.pods {
		for _, item := range pod["Containers"].([]map[string]string) {
			pods[item["Id"]] = pod["Name"]
		}
	}
	list := []map[string]any{}
	for id, c := range d.containers {
		item := map[string]any{"Id": id, "PodName": cmp.Or(pods[id], any("")), "Status": ""}
		if c.State.Health != nil {
			item["Status"] = c.State.Health.Status
		}
		list = append(list, item)
	}
	return list
}

// inside lists the containers that run in a network.
func (d *daemon) inside(name string) map[string]network.EndpointResource {
	out := map[string]network.EndpointResource{}
	for id, c := range d.containers {
		if _, found := c.NetworkSettings.Networks[name]; found && c.State.Running {
			out[id] = network.EndpointResource{Name: strings.TrimPrefix(c.Name, "/")}
		}
	}
	return out
}

// hasLabels says whether something has the labels that a list asks for.
func hasLabels(r *http.Request, labels map[string]string) bool {
	var filters map[string]map[string]bool
	_ = json.Unmarshal([]byte(r.URL.Query().Get("filters")), &filters)
	for wanted := range filters["label"] {
		name, value, exact := strings.Cut(wanted, "=")
		if got, found := labels[name]; !found || exact && got != value {
			return false
		}
	}
	return true
}

// next changes the state of a container a little each time that somebody
// looks at it.
func (d *daemon) next(c *container.InspectResponse) {
	image := c.Config.Image
	if c.State.Restarting {
		if d.loops[image]--; d.loops[image] <= 0 {
			c.State.Restarting, c.State.StartedAt = false, "later"
		}
	}
	if list := d.health[image]; c.State.Running && len(list) > 0 {
		c.State.Health = &container.Health{Status: list[0], Log: []*container.HealthcheckResult{{Output: "the check says " + string(list[0]) + "\n"}}}
		if len(list) > 1 {
			d.health[image] = list[1:]
		}
	}
}

// pull answers a download: with an error, or with the text of the test.
func (d *daemon) pull(w http.ResponseWriter, reference string) {
	if d.step(w, "pull "+reference) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(d.pulls))
	}
}

// step records a change, and answers with an error if the test asked for it.
func (d *daemon) step(w http.ResponseWriter, step string) bool {
	d.steps = append(d.steps, step)
	for start, problem := range d.fail {
		if strings.HasPrefix(step, start) {
			d.refuse(w, problem.status, problem.message)
			return false
		}
	}
	return true
}

func (d *daemon) create(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	var request container.CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		d.refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	if !d.step(w, "create "+name) {
		return
	}
	request.Config.Image = d.imageOf(request.Config.Image)
	if other := d.find(name); other != nil {
		d.refuse(w, http.StatusConflict, fmt.Sprintf(`Conflict. The container name "/%s" is already in use by container "%s".`, name, other.ID))
		return
	}
	id := d.add(name, request.Config.Image, func(c *container.InspectResponse) {
		c.State = &container.State{Status: container.StateCreated}
		c.Config, c.HostConfig = request.Config, request.HostConfig
		// Docker adds the labels of the image that the container does not have.
		config, _ := d.images[request.Config.Image]["Config"].(map[string]any)
		labels, _ := config["Labels"].(map[string]string)
		for label, value := range labels {
			if _, written := c.Config.Labels[label]; !written {
				if c.Config.Labels == nil {
					c.Config.Labels = map[string]string{}
				}
				c.Config.Labels[label] = value
			}
		}
		c.NetworkSettings.Networks = map[string]*network.EndpointSettings{}
		if request.NetworkingConfig != nil {
			c.NetworkSettings.Networks = request.NetworkingConfig.EndpointsConfig
		}
	})
	d.answer(w, http.StatusCreated, container.CreateResponse{ID: id, Warnings: []string{}})
}

func (d *daemon) act(w http.ResponseWriter, r *http.Request, c *container.InspectResponse, action string) {
	name := strings.TrimPrefix(c.Name, "/")
	switch action {
	case "json":
		d.next(c)
		d.answer(w, http.StatusOK, c)
		return
	case "archive":
		if r.Method == http.MethodGet {
			content, found := d.files[c.Config.Image+" "+r.URL.Query().Get("path")]
			if !found {
				d.refuse(w, http.StatusNotFound, "Could not find the file "+r.URL.Query().Get("path")+" in container "+name)
				return
			}
			w.Header().Set("X-Docker-Container-Path-Stat", "e30=")
			archive := tar.NewWriter(w)
			_ = archive.WriteHeader(&tar.Header{Name: "install.sh", Mode: 0o755, Size: int64(len(content))})
			_, _ = archive.Write([]byte(content))
			_ = archive.Close()
			return
		}
		archive := tar.NewReader(r.Body)
		for header, err := archive.Next(); err == nil; header, err = archive.Next() {
			content, _ := io.ReadAll(archive)
			d.files[name+" /"+header.Name] = fmt.Sprintf("%s %o %d:%d", content, header.Mode, header.Uid, header.Gid)
		}
		if d.step(w, "put "+name) {
			w.WriteHeader(http.StatusOK)
		}
		return
	case "logs":
		w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
		_, _ = w.Write(d.logs)
		return
	case "stats":
		if next := d.samples[name]; len(next) > 0 {
			d.samples[name] = next[1:]
			_, _ = w.Write([]byte(next[0]))
			return
		}
		_, _ = w.Write([]byte(d.stats))
		return
	}
	if !d.step(w, action+" "+name) {
		return
	}
	if problem, found := d.fail[action+" "+c.Config.Image]; found {
		d.refuse(w, problem.status, problem.message)
		return
	}
	run := func(status container.ContainerState, running bool) {
		c.State = &container.State{Status: status, Running: running}
	}
	switch action {
	case "rename":
		wanted := r.URL.Query().Get("name")
		if other := d.find(wanted); other != nil {
			d.refuse(w, http.StatusConflict, `Conflict. The container name "/`+wanted+`" is already in use by container "`+other.ID+`".`)
			return
		}
		c.Name = "/" + wanted
	case "start", "restart":
		if !c.State.Running {
			run(container.StateRunning, true)
			if code, ends := d.exits[c.Config.Image]; ends {
				run(container.StateExited, false)
				c.State.ExitCode = code
			}
			if d.loops[c.Config.Image] > 0 {
				c.State.Restarting, c.State.Status, c.State.ExitCode = true, container.StateRestarting, 1
			}
		}
	case "stop", "kill":
		if c.State.Paused {
			d.refuse(w, http.StatusInternalServerError, "the container is paused")
			return
		}
		run(container.StateExited, false)
	case "pause":
		c.State.Paused, c.State.Status = true, container.StatePaused
	case "unpause":
		c.State.Paused, c.State.Status = false, container.StateRunning
	case "update":
		var request container.UpdateConfig
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.RestartPolicy.Name != "" {
			c.HostConfig.RestartPolicy = request.RestartPolicy
		}
		if request.Memory != 0 {
			c.HostConfig.Memory, c.HostConfig.MemorySwap = request.Memory, request.MemorySwap
		}
		if request.NanoCPUs != 0 {
			c.HostConfig.NanoCPUs = request.NanoCPUs
		}
		d.answer(w, http.StatusOK, container.UpdateResponse{Warnings: []string{}})
		return
	case "remove":
		if c.State.Running && r.URL.Query().Get("force") != "1" {
			d.refuse(w, http.StatusConflict, "cannot remove container: container is running")
			return
		}
		delete(d.containers, c.ID)
	default:
		d.t.Errorf("unexpected action: %s", action)
	}
	w.WriteHeader(http.StatusNoContent)
}

// frame writes a message of a log as Docker does for a container without a
// terminal: 1 is stdout and 2 is stderr.
func frame(stream byte, text string) []byte {
	header := make([]byte, 8)
	header[0] = stream
	binary.BigEndian.PutUint32(header[4:], uint32(len(text)))
	return append(header, text...)
}
