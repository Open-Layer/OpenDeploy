package docker

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest"
)

// elsewhere puts the daemon behind a server of SSH, and connects to it.
func (d *daemon) elsewhere(self string) (*Client, *remotetest.Server, *remote.Link) {
	d.t.Helper()
	text, err := remote.NewKey()
	if err != nil {
		d.t.Fatal(err)
	}
	key, err := remote.ParseKey(text)
	if err != nil {
		d.t.Fatal(err)
	}
	socket := d.listen()
	server := remotetest.New(d.t, key.Public())
	server.Docker(func() (net.Conn, error) { return net.Dial("unix", socket) })
	link := remote.NewLink(remote.LinkOptions{
		Target: remote.Target{Host: "127.0.0.1", Port: server.Port(), User: "root"}, Login: remote.Login{Key: key},
		Timing: remote.Timing{Ask: 100 * time.Millisecond, Answer: 3 * time.Second, FirstWait: 10 * time.Millisecond, LastWait: 50 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { link.Run(ctx) })
	d.t.Cleanup(func() {
		cancel()
		running.Wait()
	})
	c, err := NewRemote(link, "opendeploy/test", self)
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { _ = c.Close() })
	return c, server, link
}

// changed is another version of the stack: a new image, one service less and
// another one more.
func changed() StackSpec {
	spec := shop()
	spec.Services[1].Container.Image, spec.Services[2].Container.Image = "nginx:2", "nginx:2"
	spec.Services[1].Files = []StackFile{{Path: "/run/secrets/key", Content: "word", Mode: 0o400}}
	spec.Services[0] = StackService{Name: "mail", Replicas: 1, Container: ContainerSpec{Image: "nginx:2"}, Networks: spec.Services[0].Networks}
	spec.Networks = append(spec.Networks, StackNetwork{Key: "back", NetworkSpec: NetworkSpec{Name: "shop_back"}})
	spec.Services[2].Networks = append(spec.Services[2].Networks, StackConnection{Network: "shop_back"})
	return spec
}

var afterTheChange = []string{"shop-db-1 running nginx:2", "shop-mail-1 running nginx:2", "shop-web-1 running nginx:2"}

func TestAnotherServer(t *testing.T) {
	impatient(t)
	d := newDaemon(t)
	c, server, link := d.elsewhere("feedfeedfeed")
	d.ready(c, shop())
	if steps, err := deploy(t, c, changed(), ChangeOptions{}); err != nil || !slices.Equal(d.names(), afterTheChange) {
		t.Fatalf("containers %q, %v (%v)", d.names(), err, steps)
	}

	// Who only looks does not wait for a server that is not there.
	server.Close()
	for link.Status().State == remote.Connected {
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	_, err := c.Containers(t.Context())
	if remote.ProblemOf(err) == "" || !isUnavailable(err) || time.Since(start) > time.Second {
		t.Errorf("after %s, the error is %v", time.Since(start), err)
	}
}

func isUnavailable(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), ErrUnavailable.Error())
}

// The panel protects its own container also when somebody adds its server
// again.
func TestTheServerOfThePanelAddedAgain(t *testing.T) {
	d := newDaemon(t)
	id := d.add("panel", "opendeploy:1", nil)
	c, _, _ := d.elsewhere(id)
	if err := c.RemoveContainer(t.Context(), "panel", RemoveOptions{Force: true, AllowHostAccess: true}); err != ErrSelf {
		t.Errorf("the error is %v", err)
	}
}

// Whatever Docker was doing when the connection was lost, the deployment ends
// well when the server is back, and nothing else stays.
func TestADeploymentThatLosesTheConnection(t *testing.T) {
	impatient(t)
	// run deploys the change, and loses the connection at one of the requests.
	// applied says that Docker did what it was asked, and only the answer was
	// lost.
	run := func(t *testing.T, at int, applied bool) (requests int, lost string) {
		d := newDaemon(t)
		c, server, _ := d.elsewhere("")
		d.ready(c, shop())
		d.mu.Lock()
		d.before = func(r *http.Request) bool {
			if requests++; requests != at {
				return true
			}
			lost = r.Method + " " + r.URL.Path
			server.Cut()
			return applied
		}
		d.mu.Unlock()
		if _, err := deploy(t, c, changed(), ChangeOptions{}); err != nil {
			t.Errorf("at %s: %v", lost, err)
		}
		if !slices.Equal(d.names(), afterTheChange) {
			t.Errorf("at %s: the containers are %q", lost, d.names())
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		d.before = nil
		if web := d.find("shop-web-1"); web != nil && len(web.NetworkSettings.Networks) != 2 {
			t.Errorf("at %s: web is in %d networks", lost, len(web.NetworkSettings.Networks))
		}
		if len(d.networks) != 2 || d.files["shop-db-1 /run/secrets/key"] == "" {
			t.Errorf("at %s: networks %d, files %v", lost, len(d.networks), d.files)
		}
		return requests, lost
	}
	total, _ := run(t, 0, true)
	if total < 30 {
		t.Fatalf("the change only needed %d requests", total)
	}
	t.Run("each request", func(t *testing.T) {
		for at := 1; at <= total; at++ {
			for _, applied := range []bool{true, false} {
				t.Run(fmt.Sprintf("%d %v", at, applied), func(t *testing.T) {
					t.Parallel()
					run(t, at, applied)
				})
			}
		}
	})
}

// A server that does not come back leaves the deployment in the middle. The
// next one puts everything in its place.
func TestADeploymentWhoseServerDoesNotComeBack(t *testing.T) {
	impatient(t)
	old := serverPatience
	serverPatience = 300 * time.Millisecond
	t.Cleanup(func() { serverPatience = old })

	for _, step := range []string{"/rename", "/containers/create", "/archive", "/stop", "/start"} {
		t.Run(step, func(t *testing.T) {
			d := newDaemon(t)
			c, server, _ := d.elsewhere("")
			d.ready(c, shop())
			d.mu.Lock()
			d.before = func(r *http.Request) bool {
				if strings.HasSuffix(r.URL.Path, step) && d.before != nil {
					server.Accept()
					server.Cut()
				}
				return true
			}
			d.mu.Unlock()
			start := time.Now()
			_, err := deploy(t, c, changed(), ChangeOptions{})
			if remote.ProblemOf(err) == "" || time.Since(start) > 20*time.Second {
				t.Fatalf("after %s, the error is %v", time.Since(start), err)
			}
			d.mu.Lock()
			d.before = nil
			d.mu.Unlock()

			// Somebody turns the server on again, and deploys again.
			again, _, _ := d.elsewhere("")
			if _, err := deploy(t, again, changed(), ChangeOptions{}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(d.names(), afterTheChange) {
				t.Errorf("the containers are %q", d.names())
			}
		})
	}
}

// Two containers can be the same one only when nobody used the second.
func TestSameCreation(t *testing.T) {
	wanted := &container.Config{Image: "nginx:1", Labels: map[string]string{"a": "1"}, Env: []string{"B=2"}}
	found := func(change func(*container.InspectResponse)) container.InspectResponse {
		out := container.InspectResponse{
			State:  &container.State{Status: container.StateCreated},
			Config: &container.Config{Image: "nginx:1", Labels: map[string]string{"a": "1", "image": "x"}, Env: []string{"PATH=/bin", "B=2"}},
		}
		if change != nil {
			change(&out)
		}
		return out
	}
	if !sameCreation(found(nil), wanted) {
		t.Error("it is the same one")
	}
	for name, change := range map[string]func(*container.InspectResponse){
		"it started":     func(c *container.InspectResponse) { c.State.Status = container.StateExited },
		"another image":  func(c *container.InspectResponse) { c.Config.Image = "nginx:2" },
		"another label":  func(c *container.InspectResponse) { c.Config.Labels["a"] = "2" },
		"another value":  func(c *container.InspectResponse) { c.Config.Env = []string{"B=3"} },
		"without config": func(c *container.InspectResponse) { c.Config = nil },
	} {
		if sameCreation(found(change), wanted) {
			t.Errorf("%s, and it is taken for the same one", name)
		}
	}
}
