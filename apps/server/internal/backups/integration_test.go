//go:build integration

package backups

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func TestMain(m *testing.M) { os.Exit(dockertest.RunWithPort(m)) }

const (
	alpine = "alpine:3.23"
	// gateway is a server of S3 that keeps its files in a folder.
	gateway = "versity/versitygw:v1.12.0@sha256:6c597c8e9f7aa4ea25ebc1c414349949d1b385a08eac84705e1ec2a876bb8158"
)

// others is a server with SSH and with the daemon of rsync. root keeps the
// owner of each file, and ana cannot.
const others = `set -e
apk add --no-cache openssh-server rsync >/dev/null
ssh-keygen -A >/dev/null
adduser -D ana
sed -i 's/^ana:!/ana:*/' /etc/shadow
for home in /root /home/ana; do mkdir -p -m 700 $home/.ssh; done
echo "$ROOT_KEY" > /root/.ssh/authorized_keys
echo "$ANA_KEY" > /home/ana/.ssh/authorized_keys
chown -R ana /home/ana/.ssh
mkdir -p /srv/daemon /srv/closed
printf 'ana:%s\n' "$PASSWORD" > /etc/rsyncd.secrets
chmod 600 /etc/rsyncd.secrets
cat > /etc/rsyncd.conf <<END
uid = root
gid = root
use chroot = yes
numeric ids = yes
[copies]
path = /srv/daemon
read only = no
auth users = ana
secrets file = /etc/rsyncd.secrets
[closed]
path = /srv/closed
END
rsync --daemon
touch /ready
exec /usr/sbin/sshd -D -o PermitRootLogin=prohibit-password`

type real struct {
	*Service
	engine *docker.Client
	ctx    context.Context
	name   string
}

func everything() docker.ChangeOptions { return docker.ChangeOptions{AllowHostAccess: true} }

func newReal(t *testing.T) *real {
	t.Helper()
	engine := dockertest.Real(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	var random [4]byte
	_, _ = rand.Read(random[:])
	r := &real{engine: engine, ctx: ctx, name: "opendeploy-test-" + hex.EncodeToString(random[:])}
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(ctx, dir, log)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	background, stop := context.WithCancel(ctx)
	r.Service = New(background, Options{
		Store: db, Places: NewPlaces(db, box), Server: store.LocalServer, Engine: engine, Stacks: &fakeStacks{}, Log: log,
		Panel:   &PanelFiles{Folder: dir},
		Change:  func() (func(), error) { return func() {}, nil },
		Explain: func(err error) error { return spec.Conflict("docker", docker.Message(err)) }, Now: time.Now,
	})
	t.Cleanup(func() {
		stop()
		r.Wait(time.Minute)
		cancel()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if image, _, err := r.Store.Setting(ctx, r.imageKey()); err == nil && image != "" {
			_, _ = engine.RemoveImage(ctx, image, true)
		}
		if list, err := engine.Containers(ctx); err == nil {
			for _, c := range list {
				if strings.HasPrefix(c.Name, r.name) {
					_ = engine.RemoveContainer(ctx, c.ID, docker.RemoveOptions{Force: true, Volumes: true, AllowHostAccess: true})
				}
			}
		}
		if list, err := engine.Volumes(ctx); err == nil {
			for _, v := range list {
				if strings.HasPrefix(v.Name, r.name) {
					if err := engine.RemoveVolume(ctx, v.Name, everything()); err != nil {
						t.Errorf("clean up: %v", err)
					}
				}
			}
		}
		_ = db.Close()
		_ = engine.Close()
	})
	return r
}

// elsewhere starts the other server, and returns its address and the ports of
// SSH and of rsync. The network of the copies does not reach the containers of
// another one, so they go through ports that only the server itself has.
func (r *real) elsewhere(t *testing.T, root, ana, password string) (address string, ssh, service int) {
	t.Helper()
	bridge, err := r.engine.Network(r.ctx, "bridge")
	if err != nil || len(bridge.Subnets) == 0 {
		t.Fatalf("the network of Docker: %+v, %v", bridge, err)
	}
	address = bridge.Subnets[0].Gateway
	published := address
	if info, err := r.engine.Info(r.ctx); err != nil {
		t.Fatal(err)
	} else if info.Rootless {
		// The server does not have the networks of who is not root: this is how
		// the containers of Podman reach it.
		address, published = "169.254.1.2", ""
	}
	r.start(t, docker.ContainerSpec{
		Name: "others", Image: alpine, Command: []string{"sh", "-c", others},
		Env: []docker.EnvVar{{Name: "ROOT_KEY", Value: root}, {Name: "ANA_KEY", Value: ana}, {Name: "PASSWORD", Value: password}},
		// Docker chooses the ones of the server.
		Ports: []docker.PublishedPort{{HostIP: published, ContainerPort: 22, Protocol: "tcp"}, {HostIP: published, ContainerPort: 873, Protocol: "tcp"}},
	})
	r.until(t, "the other server is not ready", func() bool { return r.run(t, "others", "test -e /ready && echo yes") == "yes" })
	list, err := r.engine.Containers(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Name != r.name+"-others" {
			continue
		}
		for _, port := range c.Ports {
			switch port.ContainerPort {
			case 22:
				ssh = int(port.HostPort)
			case 873:
				service = int(port.HostPort)
			}
		}
	}
	if ssh == 0 || service == 0 {
		t.Fatalf("the other server has the ports %d and %d", ssh, service)
	}
	return address, ssh, service
}

func (r *real) start(t *testing.T, spec docker.ContainerSpec) {
	t.Helper()
	if err := r.engine.PullImage(r.ctx, spec.Image, nil, everything(), func(docker.PullProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}
	spec.Name, spec.Init, spec.Labels = r.name+"-"+spec.Name, true, map[string]string{"io.opendeploy.test": "1"}
	if _, err := r.engine.CreateContainer(r.ctx, spec, everything()); err != nil {
		t.Fatal(err)
	}
}

// run runs a command in a container of the test, and returns what it wrote.
func (r *real) run(t *testing.T, container, script string) string {
	t.Helper()
	return r.inside(t, r.name+"-"+container, script)
}

// inside runs a command in any container.
func (r *real) inside(t *testing.T, container, script string) string {
	t.Helper()
	terminal, err := r.engine.OpenTerminal(r.ctx, container, docker.TerminalOptions{Command: []string{"sh", "-c", script}, Cols: 400, Rows: 24, AllowHostAccess: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	content, _ := io.ReadAll(terminal)
	return strings.ReplaceAll(strings.TrimSpace(string(content)), "\r\n", "\n")
}

// disk creates a folder in the server, and returns what deletes it.
func (r *real) disk(t *testing.T) func() {
	t.Helper()
	r.start(t, docker.ContainerSpec{Name: "disk", Image: alpine, Command: []string{"sleep", "1800"}, Mounts: []docker.MountSpec{{Type: "bind", Source: "/tmp", Target: "/server"}}})
	if said := r.run(t, "disk", "mkdir /server/"+r.name); said != "" {
		t.Fatal(said)
	}
	return func() { r.run(t, "disk", "rm -rf /server/"+r.name) }
}

func (r *real) until(t *testing.T, what string, ready func() bool) {
	t.Helper()
	for !ready() {
		select {
		case <-r.ctx.Done():
			t.Fatal(what)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (r *real) ended(t *testing.T, id int64) Run {
	t.Helper()
	var run Run
	r.until(t, "the run did not end", func() bool {
		var err error
		if run, err = r.Run(r.ctx, id); err != nil {
			t.Fatal(err)
		}
		return !run.EndedAt.IsZero() && len(run.Stopped) == 0
	})
	return run
}

func (r *real) copied(t *testing.T, plan store.BackupPlan) Run {
	t.Helper()
	// The folder of a copy is its second.
	time.Sleep(1100 * time.Millisecond)
	runs, err := r.Start(r.ctx, plan.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	run := r.ended(t, runs[0].ID)
	if run.State != store.BackupDone || run.Problem != "" {
		t.Fatalf("the copy ended as %s: %s %s", run.State, run.Problem, run.Detail)
	}
	return run
}

func (r *real) restored(t *testing.T, id int64, targets ...Target) {
	t.Helper()
	run, err := r.Restore(r.ctx, id, RestoreRequest{Targets: targets, Access: true})
	if err != nil {
		t.Fatal(err)
	}
	if run := r.ended(t, run.ID); run.State != store.BackupDone || run.Problem != "" {
		t.Fatalf("the restoration ended as %s: %s %s", run.State, run.Problem, run.Detail)
	}
}

// list says everything that matters of the files of a folder: the kind, the
// mode, the owners, the links, the moment and the sum. A socket is only of the
// program that made it, and nobody copies its content.
const list = `cd /data && stat -c '%a %u:%g' . && find . -mindepth 1 ! -type s | sort | while read -r f; do stat -c '%n %F %a %u:%g %h %Y' "$f"; [ -L "$f" ] && readlink "$f"; [ -f "$f" ] && [ ! -L "$f" ] && md5sum < "$f"; done; true`

// extras says what the archives of Docker do not have, so neither do the copies
// in S3.
const extras = `cd /data && getfattr -h -d -m user. -R . 2>/dev/null; getfacl -P -R -n . 2>/dev/null; true`

const fill = `apk add --no-cache attr acl socat >/dev/null
cd /data && mkdir -p -m 750 a/b private && echo one > a/one && echo two > a/b/two && echo secret > private/secret && ln -s ../one a/b/link && ln a/one a/hard && mkfifo pipe
head -c 3000000 /dev/urandom > a/big && echo 'with spaces' > "a/a name with spaces" && echo log > a/x.log
mkdir dev && echo device > dev/one && chmod 2751 . && chown 999:998 . a a/one private && chown 70:70 private/secret && chmod 400 private/secret && chmod 4755 a/b/two && chmod 0000 a/b
setfattr -n user.color -v blue a/one && setfacl -m u:1234:r a/one
socat UNIX-LISTEN:a/socket,unlink-close=0 /dev/null & sleep 0.5; kill $!; test -S a/socket || echo no socket
touch -d '2020-01-02 03:04:05' a/one private/secret a/b/two
echo filled`

// The copies are made with the real rsync, in every kind of place, and come
// back as they were. The servers are containers of that Docker.
func TestIntegrationBackups(t *testing.T) {
	// Each place has its own panel, so all of them go at the same time.
	names := []string{"folder", "root", "ana", "daemon", "s3"}
	panels, keys, lines := map[string]*real{}, map[string]string{}, map[string]string{}
	for _, name := range names {
		panels[name] = newReal(t)
		var err error
		if keys[name], lines[name], err = panels[name].Places.NewKey(); err != nil {
			t.Fatal(err)
		}
	}
	r := panels["folder"]
	password, access, secret := rand.Text(), "opendeploy", rand.Text()
	defer r.disk(t)()
	address, ssh, service := r.elsewhere(t, lines["root"], lines["ana"], password)
	r.start(t, docker.ContainerSpec{
		Name: "s3", Image: gateway, Entrypoint: []string{"sh", "-c"}, Command: []string{"mkdir -p /files/copies && exec versitygw --port :7070 posix /files"},
		Env:   []docker.EnvVar{{Name: "ROOT_ACCESS_KEY", Value: access}, {Name: "ROOT_SECRET_KEY", Value: secret}},
		Ports: dockertest.Published(7070),
	})
	storage := fmt.Sprintf("http://127.0.0.1:%d", dockertest.Port())
	r.until(t, "the storage is not ready", func() bool {
		answer, err := http.Get(storage)
		if err == nil {
			_ = answer.Body.Close()
		}
		return err == nil
	})

	places := map[string]PlaceDraft{
		"folder": {Kind: KindFolder, Server: store.LocalServer, Path: "/tmp/" + r.name},
		"root":   {Kind: KindSSH, Address: address, Port: ssh, Username: "root", Path: "/srv/root/a b", Key: keys["root"]},
		"ana":    {Kind: KindSSH, Address: address, Port: ssh, Username: "ana", Path: "/home/ana/copies", Key: keys["ana"]},
		"daemon": {Kind: KindRsync, Address: address, Port: service, Area: "copies", Username: "ana", Secret: password, Path: "servers/one"},
		"s3":     {Kind: KindS3, Address: storage, Area: "copies", Username: access, Secret: secret, Path: "servers"},
	}
	owners := map[string]string{"folder": ownersReal, "root": ownersReal, "ana": ownersSaved, "daemon": ownersReal, "s3": ownersReal}
	// What is not right is said, before anything is copied.
	wrong := map[string]map[string]PlaceDraft{
		"folder": {problemNoFolder: {Kind: KindFolder, Server: store.LocalServer, Path: "/tmp/" + r.name + "-nothing"}},
		"root": {
			problemDenied:      {Kind: KindSSH, Address: address, Port: ssh, Username: "nobody", Path: "/x", Key: keys["root"]},
			problemUnreachable: {Kind: KindSSH, Address: address, Port: 2, Username: "root", Path: "/x", Key: keys["root"]},
		},
		"ana": {problemReadOnly: {Kind: KindSSH, Address: address, Port: ssh, Username: "ana", Path: "/srv/daemon", Key: keys["ana"]}},
		"daemon": {
			problemDenied:   {Kind: KindRsync, Address: address, Port: service, Area: "copies", Username: "ana", Secret: "wrong"},
			problemNoModule: {Kind: KindRsync, Address: address, Port: service, Area: "nothing"},
			problemReadOnly: {Kind: KindRsync, Address: address, Port: service, Area: "closed"},
		},
		"s3": {
			problemDenied:   {Kind: KindS3, Address: storage, Area: "copies", Username: access, Secret: "wrong"},
			problemNoBucket: {Kind: KindS3, Address: storage, Area: "nothing", Username: access, Secret: secret},
		},
	}
	t.Run("places", func(t *testing.T) {
		for _, name := range names {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				for want, draft := range wrong[name] {
					draft.Name = "Wrong"
					_, err := panels[name].Check(panels[name].ctx, 0, draft)
					refusedWith(t, want, err, "place.backup."+want)
				}
				draft := places[name]
				draft.Name = name
				panels[name].comesBack(t, draft, owners[name])
			})
		}
	})

	// Nobody else enters the folder of the copies.
	if got := r.run(t, "others", "stat -c %a /home/ana/copies/ana-*"); got != "700" {
		t.Errorf("the mode of the folder of the copies is %s", got)
	}
	if got := r.run(t, "others", "find / -xdev -name 'opendeploy-test-*' 2>/dev/null"); got != "" {
		t.Errorf("the tests of the places left something:\n%s", got)
	}
	for _, panel := range panels {
		panel.noCopiers(t)
	}
}

// comesBack copies a volume to a place, brings it back and looks at every file.
func (r *real) comesBack(t *testing.T, draft PlaceDraft, owners string) {
	data := r.name + "-data"
	if err := r.engine.CreateVolume(r.ctx, docker.VolumeSpec{Name: data}, everything()); err != nil {
		t.Fatal(err)
	}
	r.start(t, docker.ContainerSpec{Name: "app", Image: alpine, Command: []string{"sleep", "1800"}, Mounts: []docker.MountSpec{{Type: "volume", Source: data, Target: "/data"}}})
	if said := r.run(t, "app", fill); !strings.HasSuffix(said, "filled") {
		t.Fatalf("the files of the test: %s", said)
	}
	look := func(container string) string {
		if draft.Kind == KindS3 {
			return r.run(t, container, list)
		}
		return r.run(t, container, list) + "\n" + r.run(t, container, extras)
	}
	want := look("app")
	if draft.Kind != KindS3 && (!strings.Contains(want, "user.color") || !strings.Contains(want, "user:1234")) {
		t.Fatalf("the files of the test:\n%s", want)
	}

	found, err := r.Check(r.ctx, 0, draft)
	if err != nil || found.Owners != owners || draft.Kind == KindSSH && found.Fingerprint == "" {
		t.Fatalf("the test of the place: %+v %v", found, err)
	}
	draft.Fingerprint = found.Fingerprint
	place, err := r.SavePlace(r.ctx, 0, draft)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := r.SetPlan(r.ctx, 0, PlanDraft{Name: draft.Name, Kind: kindVolumes, Volumes: []string{data}, Places: []int64{place.ID}, Mode: modeVersions, Keep: 2, Compress: true, Stop: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	r.copied(t, plan)
	first := r.copied(t, plan)
	if first.Size < 3000000 || draft.Kind != KindS3 && first.Sent > first.Size/10 {
		t.Errorf("the second copy sent %d of %d", first.Sent, first.Size)
	}
	if first.HostAccess {
		t.Error("a volume of an application counts as one with access to the server")
	}
	r.run(t, "app", "echo new > /data/new; rm /data/a/big; echo changed > /data/a/one")
	second := r.copied(t, plan)
	if n, err := r.Search(r.ctx, place.ID); err != nil || n != 0 {
		t.Errorf("the panel knows every copy, and found %d: %v", n, err)
	}
	kept, err := r.Store.KeptBackups(r.ctx, store.LocalServer, place.ID, plan.Folder)
	if err != nil || len(kept) != 2 {
		t.Errorf("the place keeps %d copies: %v", len(kept), err)
	}

	// With another name, and over the one that is there.
	other := r.name + "-other"
	r.restored(t, first.ID, Target{Volume: data, As: other})
	r.start(t, docker.ContainerSpec{Name: "look", Image: alpine, Command: []string{"sleep", "600"}, Mounts: []docker.MountSpec{{Type: "volume", Source: other, Target: "/data"}}})
	r.run(t, "look", "apk add --no-cache attr acl")
	if got := look("look"); got != want {
		t.Errorf("the copy came back as\n%s\nand it was\n%s", got, want)
	}
	r.restored(t, first.ID, Target{Volume: data})
	if got := look("app"); got != want {
		t.Errorf("the volume came back as\n%s\nand it was\n%s", got, want)
	}

	// A panel that does not know them finds them.
	for _, run := range []Run{first, second} {
		if err := r.Store.DeleteBackupRun(r.ctx, store.LocalServer, run.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := r.Search(r.ctx, place.ID); err != nil || n != 2 {
		t.Fatalf("the panel found %d copies: %v", n, err)
	}
	runs, err := r.Runs(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	runs = slices.DeleteFunc(runs, func(run Run) bool { return run.Origin != "search" })
	if len(runs) != 2 || runs[1].Size != first.Size || runs[1].Content.Volumes[0].Name != data {
		t.Fatalf("the copies that it found: %+v", runs)
	}
	for _, run := range runs {
		if err := r.Forget(r.ctx, run.ID, true); err != nil {
			t.Error(err)
		}
	}
	if n, err := r.Search(r.ctx, place.ID); err != nil || n != 0 {
		t.Errorf("the place still has %d copies: %v", n, err)
	}
}

func (r *real) noCopiers(t *testing.T) {
	t.Helper()
	list, err := r.engine.Containers(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := r.owner(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if !strings.HasPrefix(c.Name, "opendeploy-copy-") {
			continue
		}
		// Another panel can use this server at the same time.
		if found, err := r.engine.Container(r.ctx, c.ID); err == nil && found.Spec.Labels["io.opendeploy.copy"] == owner {
			t.Errorf("the container %s of a copy is still there", c.Name)
		}
	}
}

// follow is what a program that goes out of a volume could read in the container
// of a copy: its files, apart from the ones of the system, and its programs.
const follow = `for f in /proc/[0-9]*; do cat $f/cmdline $f/environ 2>/dev/null | tr '\0' ' '; echo; done
find / \( -path /proc -o -path /sys -o -path /dev -o -path /usr -o -path /lib -o -path /bin -o -path /sbin -o -path /volume \) -prune -o -type f -size -100k -print -exec cat {} \; 2>/dev/null
echo; find /place /job /empty; true`

// An application changes a folder of its volume for a link while rsync copies
// it. Not every rsync refuses to follow it, so there cannot be anything of
// others behind it.
func TestIntegrationBackupsDoNotLeaveTheirVolume(t *testing.T) {
	names := []string{"folder", "ssh", "daemon"}
	panels := map[string]*real{}
	for _, name := range names {
		panels[name] = newReal(t)
	}
	r := panels["folder"]
	defer r.disk(t)()
	key, line, err := panels["ssh"].Places.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	// One line of the middle of the private key is enough to know it.
	private := strings.Split(strings.TrimSpace(panels["ssh"].Places.keys[key].text), "\n")
	password, others2 := rand.Text(), "others-"+rand.Text()
	address, ssh, service := r.elsewhere(t, line, line, password)
	// Each place has something of somebody else.
	r.run(t, "disk", "echo "+others2+" > /server/"+r.name+"/private")
	r.run(t, "others", "mkdir -p /srv/root && echo "+others2+" | tee /srv/root/private > /srv/daemon/private")

	for name, place := range map[string]struct {
		draft PlaceDraft
		// at is where the files of the place are, in a container of the test.
		container, at string
		secrets       []string
	}{
		"folder": {PlaceDraft{Kind: KindFolder, Server: store.LocalServer, Path: "/tmp/" + r.name}, "disk", "/server/" + r.name, nil},
		"ssh":    {PlaceDraft{Kind: KindSSH, Address: address, Port: ssh, Username: "root", Path: "/srv/root", Key: key}, "others", "/srv/root", private[1 : len(private)-1]},
		"daemon": {PlaceDraft{Kind: KindRsync, Address: address, Port: service, Area: "copies", Username: "ana", Secret: password}, "others", "/srv/daemon", []string{password}},
	} {
		panel := panels[name]
		t.Run(name, func(t *testing.T) {
			data := panel.name + "-data"
			if err := panel.engine.CreateVolume(panel.ctx, docker.VolumeSpec{Name: data}, everything()); err != nil {
				t.Fatal(err)
			}
			panel.start(t, docker.ContainerSpec{Name: "app", Image: alpine, Command: []string{"sleep", "1800"}, Mounts: []docker.MountSpec{{Type: "volume", Source: data, Target: "/data"}}})
			// The large file goes first, so the change comes after rsync looked at
			// the folders and before it reads them.
			panel.run(t, "app", `cd /data && head -c 4000000 /dev/urandom > a-large && mkdir etc ssh service place
for f in etc/alpine-release ssh/config ssh/known_hosts service/users service/rsyncd.conf place/private; do echo mine > $f; done`)
			draft := place.draft
			draft.Name = name
			found, err := panel.Check(panel.ctx, 0, draft)
			if err != nil {
				t.Fatal(err)
			}
			draft.Fingerprint = found.Fingerprint
			saved, err := panel.SavePlace(panel.ctx, 0, draft)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := panel.SetPlan(panel.ctx, 0, PlanDraft{Name: name, Kind: kindVolumes, Volumes: []string{data}, Places: []int64{saved.ID}, Mode: modeVersions, Keep: 2, Bandwidth: 400}, true)
			if err != nil {
				t.Fatal(err)
			}
			runs, err := panel.Start(panel.ctx, plan.ID, "", true)
			if err != nil {
				t.Fatal(err)
			}
			worker := ""
			panel.until(t, "the copy does not read the volume", func() bool {
				run, err := panel.Run(panel.ctx, runs[0].ID)
				if err != nil || !run.EndedAt.IsZero() {
					t.Fatalf("the copy ended too early: %+v %v", run, err)
				}
				worker = panel.workerOf(t, data)
				return worker != "" && strings.Contains(panel.inside(t, worker, "cat /proc/[0-9]*/cmdline | tr '\\0' ' '"), "progress2")
			})
			panel.run(t, "app", "cd /data && mkdir old && mv etc ssh service place old/ && ln -s /etc etc && ln -s /job/ssh ssh && ln -s /job/service service && ln -s /place place")
			reachable := panel.inside(t, worker, follow)
			if run, err := panel.Run(panel.ctx, runs[0].ID); err != nil || !run.EndedAt.IsZero() {
				t.Fatalf("the copy ended before the test looked at it: %+v %v", run, err)
			}
			if !strings.Contains(reachable, "/etc/alpine-release") {
				t.Fatalf("the test did not read the container of the copy: %s", reachable)
			}
			ended := panel.ended(t, runs[0].ID)
			copied := r.run(t, place.container, "cd "+place.at+"/"+plan.Folder+" && find . -type f ! -name a-large -print -exec cat {} \\;")
			// A new rsync can see the link and refuse it, and an old one follows it.
			t.Logf("the copy ended as %s %s %s, and has\n%s", ended.State, ended.Problem, ended.Detail, copied)
			if ended.State == store.BackupDone && !strings.Contains(copied, "alpine-release") {
				t.Errorf("the copy does not have the files of the test:\n%s", copied)
			}
			for what, text := range map[string]string{"the container of the copy": reachable, "the copy": copied} {
				for _, secret := range append(place.secrets, others2) {
					if strings.Contains(text, secret) {
						t.Errorf("%s has something that is not of the volume", what)
					}
				}
			}
			panel.noCopiers(t)
		})
	}
}

// workerOf returns the container that copies a volume of this panel, or nothing.
func (r *real) workerOf(t *testing.T, volume string) string {
	t.Helper()
	list, err := r.engine.Containers(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if !strings.HasPrefix(c.Name, "opendeploy-copy-") {
			continue
		}
		// It can be of another panel, and already gone.
		found, err := r.engine.Container(r.ctx, c.ID)
		if err == nil && slices.ContainsFunc(found.Spec.Mounts, func(m docker.MountSpec) bool { return m.Source == volume }) {
			return c.ID
		}
	}
	return ""
}

// A mirror leaves out what the plan says, and the panel copies its own data.
func TestIntegrationBackupsOfThePanel(t *testing.T) {
	r := newReal(t)
	data := r.name + "-data"
	if err := r.engine.CreateVolume(r.ctx, docker.VolumeSpec{Name: data}, everything()); err != nil {
		t.Fatal(err)
	}
	defer r.disk(t)()
	r.start(t, docker.ContainerSpec{Name: "app", Image: alpine, Command: []string{"sleep", "1800"}, Mounts: []docker.MountSpec{
		{Type: "volume", Source: data, Target: "/data"}, {Type: "bind", Source: "/tmp/" + r.name, Target: "/disk"},
	}})
	r.run(t, "app", "mkdir /data/logs; echo a > /data/a; echo b > /data/logs/b.log; echo c > /data/opendeploy.json")
	place, err := r.SavePlace(r.ctx, 0, PlaceDraft{Name: "Disk", Kind: KindFolder, Server: store.LocalServer, Path: "/tmp/" + r.name})
	if err != nil {
		t.Fatal(err)
	}
	// The volume belongs now to a container with access to the server.
	_, err = r.SetPlan(r.ctx, 0, PlanDraft{Name: "Mirror", Kind: kindVolumes, Volumes: []string{data}, Places: []int64{place.ID}, Mode: modeMirror}, false)
	refusedWith(t, "a volume with access", err, "backup.needs_access")
	mirror, err := r.SetPlan(r.ctx, 0, PlanDraft{Name: "Mirror", Kind: kindVolumes, Volumes: []string{data}, Places: []int64{place.ID}, Mode: modeMirror, Exclude: []string{"*.log"}, Bandwidth: 5000}, true)
	if err != nil {
		t.Fatal(err)
	}
	r.copied(t, mirror)
	r.run(t, "app", "rm /data/a; echo d > /data/d")
	if run := r.copied(t, mirror); !run.HostAccess {
		t.Error("the copy does not say that it has something with access")
	}
	if got := r.run(t, "app", "cd /disk/mirror-* && find . | sort"); strings.Join(strings.Fields(got), " ") != ". ./latest ./latest/opendeploy.json ./latest/volumes ./latest/volumes/"+data+" ./latest/volumes/"+data+"/d ./latest/volumes/"+data+"/logs ./latest/volumes/"+data+"/opendeploy.json" {
		t.Errorf("the mirror has\n%s", got)
	}

	panel, err := r.SetPlan(r.ctx, 0, PlanDraft{Name: "Panel", Kind: kindPanel, Places: []int64{place.ID}, Mode: modeVersions, Keep: 3}, true)
	if err != nil {
		t.Fatal(err)
	}
	r.copied(t, panel)
	if got := r.run(t, "app", "cd /disk/panel-*/*/panel && ls --color=never && head -c 15 opendeploy.db && stat -c ' %a' opendeploy.db"); got != "opendeploy.db\nSQLite format 3 600" {
		t.Errorf("the copy of the panel has %q", got)
	}
}
