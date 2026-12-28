package docker

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

// withVolume makes a container use a volume.
func withVolume(name string, more func(c *container.InspectResponse)) func(c *container.InspectResponse) {
	return func(c *container.InspectResponse) {
		c.HostConfig.Mounts = append(c.HostConfig.Mounts, mount.Mount{Type: mount.TypeVolume, Source: name, Target: "/data"})
		c.Mounts = append(c.Mounts, container.MountPoint{Type: mount.TypeVolume, Name: name, Destination: "/data", RW: true})
		if more != nil {
			more(c)
		}
	}
}

func (d *daemon) volume(names ...string) {
	for _, name := range names {
		d.volumes[name] = map[string]any{"Name": name, "Driver": "local"}
	}
}

func TestCopierPlanOnlyHasWhatItsCopyNeeds(t *testing.T) {
	reads := copierPlan(CopierSpec{Image: "sha256:rsync", Owner: "me", Volumes: []string{"data"}})
	if host := reads.host; host.NetworkMode != "none" || host.Privileged || !slices.Equal(host.CapAdd, []string{"DAC_READ_SEARCH"}) || !slices.Equal(host.CapDrop, []string{"ALL"}) {
		t.Errorf("the container that reads has too much: %+v", host)
	}
	if got := reads.host.Mounts; len(got) != 1 || !got[0].ReadOnly || got[0].Source != "data" || got[0].Type != mount.TypeVolume {
		t.Errorf("the volumes are %+v", got)
	}

	writes := copierPlan(CopierSpec{Image: "sha256:rsync", Volumes: []string{"data"}, Write: true, Network: true})
	if host := writes.host; host.NetworkMode != "bridge" || slices.Contains(host.CapAdd, "SYS_ADMIN") || host.Mounts[0].ReadOnly {
		t.Errorf("the container that writes is %+v", host)
	}

	folder := copierPlan(CopierSpec{Image: "sha256:rsync", Volumes: []string{"data"}, Folders: []string{"/srv/copies"}})
	if got := folder.host.Mounts; len(got) != 2 || !got[0].ReadOnly || got[1].Type != mount.TypeBind || got[1].Source != "/srv/copies" || got[1].BindOptions.CreateMountpoint {
		t.Errorf("the folder is %+v", got)
	}
	for _, plan := range []blueprint{reads, writes, folder} {
		for _, m := range plan.host.Mounts {
			if strings.Contains(m.Source, "docker.sock") {
				t.Error("a copy never has the socket of Docker")
			}
		}
		if plan.config.Image != "sha256:rsync" || !strings.HasPrefix(plan.name, copierName) || !slices.Contains([]string{"me", ""}, plan.config.Labels[copierLabel]) {
			t.Errorf("the container is %q, %+v", plan.name, plan.config)
		}
	}
}

func TestOpenCopierNeedsAccessForWhatIsOfTheServer(t *testing.T) {
	d := newDaemon(t)
	d.image("rsync:1", nil)
	d.volume("free", "taken", "panel", ProxyName)
	d.add("root", "nginx:1", withVolume("taken", func(c *container.InspectResponse) { c.HostConfig.Privileged = true }))
	self := d.add("panel", "nginx:1", withVolume("panel", nil))
	c := d.client(self)
	open := func(name string, options ChangeOptions) error {
		copier, err := c.OpenCopier(t.Context(), CopierSpec{Image: "rsync:1", Volumes: []string{name}}, options)
		if err == nil {
			copier.Close()
		}
		return err
	}

	var access *HostAccessError
	if err := open("taken", ChangeOptions{}); !errors.As(err, &access) {
		t.Errorf("the volume of a privileged container answered %v", err)
	}
	if err := open("taken", ChangeOptions{AllowHostAccess: true}); err != nil {
		t.Errorf("who has access could not copy it: %v", err)
	}
	if err := open("free", ChangeOptions{}); err != nil {
		t.Error(err)
	}
	// These hold the keys of the panel and the ones of the domains.
	for _, name := range []string{"panel", ProxyName} {
		if err := open(name, ChangeOptions{AllowHostAccess: true}); !errors.As(err, &access) || !slices.Contains(access.Reasons, HostPanel) {
			t.Errorf("the volume %s answered %v", name, err)
		}
	}
	if got := d.names(); len(got) != 2 {
		t.Errorf("a container stayed: %v", got)
	}
}

func TestOpenCopierOnlyCreatesTheVolumesOfARestoration(t *testing.T) {
	d := newDaemon(t)
	d.image("rsync:1", nil)
	c := d.client("")
	if _, err := c.OpenCopier(t.Context(), CopierSpec{Image: "rsync:1", Volumes: []string{"new"}}, ChangeOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a volume that is not there answered %v", err)
	}
	copier, err := c.OpenCopier(t.Context(), CopierSpec{Image: "rsync:1", Volumes: []string{"new"}, Write: true, Create: map[string]map[string]string{"new": {"a": "b"}}}, ChangeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	copier.Close()
	if d.volumes["new"] == nil || d.volumes["new"]["Labels"].(map[string]string)["a"] != "b" {
		t.Errorf("the volume is %v", d.volumes["new"])
	}
}

func TestOpenCopierSaysThatAFolderIsNotThere(t *testing.T) {
	d := newDaemon(t)
	d.image("rsync:1", nil)
	d.fail["create opendeploy-copy-"] = failure{http.StatusBadRequest, "invalid mount config for type \"bind\": bind source path does not exist: /mnt/disk"}
	_, err := d.client("").OpenCopier(t.Context(), CopierSpec{Image: "rsync:1", Folders: []string{"/mnt/disk"}}, ChangeOptions{AllowHostAccess: true})
	if !errors.Is(err, ErrNoFolder) {
		t.Errorf("it answered %v", err)
	}
}

func TestCleanCopiersOnlyDeletesTheOnesOfThePanel(t *testing.T) {
	d := newDaemon(t)
	labelled := func(c *container.InspectResponse) { c.Config.Labels = map[string]string{copierLabel: "1"} }
	d.add(copierName+"aaa", "nginx:1", labelled)
	// Anybody can write a label, and it is not enough to lose a container.
	d.add("shop", "nginx:1", labelled)
	d.add(copierName+"bbb", "nginx:1", nil)
	d.add(copierName+"ccc", "nginx:1", func(c *container.InspectResponse) { c.Config.Labels = map[string]string{copierLabel: "2"} })
	if err := d.client("").CleanCopiers(t.Context(), "1"); err != nil {
		t.Fatal(err)
	}
	if got, want := d.names(), []string{copierName + "bbb running nginx:1", copierName + "ccc running nginx:1", "shop running nginx:1"}; !slices.Equal(got, want) {
		t.Errorf("it left %v, want %v", got, want)
	}
}

func TestVolumeUsersAreTheOnesThatCanWrite(t *testing.T) {
	d := newDaemon(t)
	d.volume("data", "other")
	web := d.add("web", "nginx:1", withVolume("data", nil))
	d.add("elsewhere", "nginx:1", withVolume("other", nil))
	d.add("off", "nginx:1", withVolume("data", func(c *container.InspectResponse) {
		c.State = &container.State{Status: container.StateExited}
	}))
	d.add(copierName+"aaa", "nginx:1", withVolume("data", func(c *container.InspectResponse) {
		c.Config.Labels = map[string]string{copierLabel: "1"}
	}))
	c := d.client("")
	got, err := c.VolumeUsers(t.Context(), []string{"data"})
	if err != nil || !slices.Equal(got, []string{web}) {
		t.Errorf("they are %v, %v", got, err)
	}

	d.add("once", "nginx:1", withVolume("data", func(c *container.InspectResponse) { c.HostConfig.AutoRemove = true }))
	if _, err := c.VolumeUsers(t.Context(), []string{"data"}); !errors.Is(err, ErrConflict) {
		t.Errorf("a container that Docker deletes when it stops answered %v", err)
	}
}

func TestStopUsersStopsAStackInItsOrder(t *testing.T) {
	d := newDaemon(t)
	d.volume("data")
	service := func(name, needs string) func(c *container.InspectResponse) {
		return withVolume("data", func(c *container.InspectResponse) {
			c.Config.Labels = map[string]string{composeProject: "shop", composeService: name, composeDependsOn: needs}
		})
	}
	database := d.add("database", "nginx:1", service("database", ""))
	web := d.add("web", "nginx:1", service("web", "database:service_started:false"))
	c := d.client("")
	if err := c.StopUsers(t.Context(), []string{database, web}); err != nil {
		t.Fatal(err)
	}
	if err := c.StartUsers(t.Context(), []string{web, database}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"stop web", "stop database", "start database", "start web"}; !slices.Equal(d.steps, want) {
		t.Errorf("the steps are %v, want %v", d.steps, want)
	}
}

func TestCopierImageKeepsTheOneOfThisVersion(t *testing.T) {
	d := newDaemon(t)
	d.image("current", map[string]any{"Labels": map[string]string{copierVersionLabel: copierVersion}})
	d.image("old", map[string]any{"Labels": map[string]string{copierVersionLabel: "another"}})
	c := d.client("")
	if id, err := c.CopierImage(t.Context(), "sha256:current"); err != nil || id != "sha256:current" {
		t.Errorf("it answered %q, %v", id, err)
	}
	// The daemon of the tests does not build: it is enough that the panel asks
	// for the base, and does not go on with the old one.
	d.unexpected = func(*http.Request) {}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, known := range []string{"", "sha256:old", "sha256:gone"} {
		if id, err := c.CopierImage(ctx, known); err == nil || id != "" {
			t.Errorf("with %q it answered %q, %v", known, id, err)
		}
	}
	if slices.ContainsFunc(d.steps, func(step string) bool { return strings.HasPrefix(step, "delete image") }) {
		t.Error("it deleted the old image without a new one")
	}
}
