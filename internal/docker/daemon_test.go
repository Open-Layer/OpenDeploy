package docker

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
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
	created    int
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
	// auth is the header with the credentials of the last download, and login
	// the last credentials that somebody checked.
	auth  string
	login registry.AuthConfig
	// unexpected receives a request that the daemon does not know, and every
	// one that names something that it does not have.
	unexpected func(r *http.Request)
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
	socket := filepath.Join(shortDir(d.t), "d.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		d.t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(d.serve))
	server.Listener = listener
	server.Start()
	d.t.Cleanup(server.Close)
	c, err := New("unix://"+socket, "opendeploy/test", self)
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { _ = c.Close() })
	return c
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
		if image, found := d.images[name]; found {
			d.answer(w, http.StatusOK, image)
			return
		}
		d.refuse(w, http.StatusNotFound, "No such image: "+name)
	case parts[0] == "volumes":
		if volume, found := d.volumes[parts[1]]; found {
			d.answer(w, http.StatusOK, volume)
			return
		}
		d.refuse(w, http.StatusNotFound, "get "+parts[1]+": no such volume")
	case path == "/containers/json":
		list := []container.Summary{}
		for _, c := range d.containers {
			if r.URL.Query().Get("all") != "1" && !c.State.Running {
				continue
			}
			list = append(list, container.Summary{ID: c.ID, Names: []string{c.Name}, Image: cmp.Or(d.shown[strings.TrimPrefix(c.Name, "/")], c.Config.Image), ImageID: c.Image, State: c.State.Status, Mounts: c.Mounts})
		}
		d.answer(w, http.StatusOK, list)
	case path == "/info":
		d.answer(w, http.StatusOK, map[string]any{"MemTotal": 8000})
	case path == "/containers/create":
		d.create(w, r)
	case path == "/networks/create":
		var request network.CreateRequest
		_ = json.NewDecoder(r.Body).Decode(&request)
		if d.step(w, "create network "+request.Name) {
			d.answer(w, http.StatusCreated, network.CreateResponse{ID: request.Name})
		}
	case parts[0] == "networks" && parts[len(parts)-1] == "connect":
		var request struct{ Container string }
		_ = json.NewDecoder(r.Body).Decode(&request)
		if d.step(w, "connect "+parts[1]) {
			d.find(request.Container).NetworkSettings.Networks[parts[1]] = &network.EndpointSettings{}
			d.answer(w, http.StatusOK, nil)
		}
	case parts[0] == "networks" && parts[len(parts)-1] == "disconnect":
		if d.step(w, "disconnect "+parts[1]) {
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
	if other := d.find(name); other != nil {
		d.refuse(w, http.StatusConflict, fmt.Sprintf(`Conflict. The container name "/%s" is already in use by container "%s".`, name, other.ID))
		return
	}
	id := d.add(name, request.Config.Image, func(c *container.InspectResponse) {
		c.State = &container.State{Status: container.StateCreated}
		c.Config, c.HostConfig = request.Config, request.HostConfig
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
		d.answer(w, http.StatusOK, c)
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
