package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func TestImages(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.StoredImages = []docker.Image{
		{
			ImageSummary: docker.ImageSummary{ID: "sha256:aaa", Tags: []string{"nginx:alpine", "registry.example.com/team/web:1"}, Size: 100, UsedBy: []string{"web"}},
			Env:          []docker.EnvVar{{Name: "KEY", Value: "hunter2"}}, Command: []string{"nginx"}, Ports: []string{"80/tcp"},
			Layers: []docker.ImageLayer{{Command: "ENV KEY=hunter2", Size: 5}},
		},
		{ImageSummary: docker.ImageSummary{ID: "sha256:bbb"}},
	}

	var images []ImageSummary
	got := p.do("GET", here+"/images", nil, viewer)
	got.decode(t, &images)
	if got.Code != http.StatusOK || len(images) != 2 || images[0].UsedBy[0] != "web" || !strings.Contains(got.Body.String(), `"tags":[]`) {
		t.Fatalf("list: %d %s", got.Code, got.Body)
	}

	// A name with slashes is one part of the address. The commands of the
	// layers can have the values of the environment too.
	named := here + "/images/" + url.PathEscape("registry.example.com/team/web:1")
	for name, tc := range map[string]struct {
		as   *caller
		sees bool
	}{"viewer": {viewer, false}, "operator": {operator, true}} {
		var detail ImageDetail
		got := p.do("GET", named, nil, tc.as)
		got.decode(t, &detail)
		if got.Code != http.StatusOK || detail.ID != "sha256:aaa" || detail.Env[0].Name != "KEY" || !slices.Equal(detail.Ports, []string{"80/tcp"}) {
			t.Fatalf("%s: %d %s", name, got.Code, got.Body)
		}
		if sees := strings.Contains(got.Body.String(), "hunter2"); sees != tc.sees || (len(detail.Layers) > 0) != tc.sees {
			t.Errorf("a user that is %s sees the values: %v: %s", name, sees, got.Body)
		}
	}

	if refused := p.do("POST", here+"/images/sha256:bbb/tags", ImageTag{Name: "old:1"}, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer tagged an image: %d", refused.Code)
	}
	if tagged := p.do("POST", here+"/images/sha256:bbb/tags", ImageTag{Name: "old:1"}, operator); tagged.Code != http.StatusNoContent || !slices.Equal(p.engine.StoredImages[1].Tags, []string{"old:1"}) {
		t.Errorf("tag: %d %s", tagged.Code, tagged.Body)
	}

	// The name that a container with access to the server uses.
	p.engine.Add(docker.Container{Name: "agent", Spec: docker.ContainerSpec{Image: "team/agent:1"}, HostAccess: []string{docker.HostPaths}})
	if refused := p.do("POST", here+"/images/sha256:aaa/tags", ImageTag{Name: "team/agent:1"}, operator); refused.Code != http.StatusForbidden || refused.code(t) != "image.name_reserved" {
		t.Errorf("an operator chose the image of a container with access to the server: %d %s", refused.Code, refused.Body)
	}

	var removal ImageRemoval
	got = p.do("DELETE", named, nil, operator)
	got.decode(t, &removal)
	if got.Code != http.StatusOK || removal.Deleted || !slices.Equal(removal.Untagged, []string{"registry.example.com/team/web:1"}) {
		t.Errorf("delete a name: %d %s", got.Code, got.Body)
	}
	if used := p.do("DELETE", here+"/images/sha256:aaa", nil, operator); used.Code != http.StatusConflict || used.code(t) != "engine.conflict" {
		t.Errorf("delete an image in use: %d %s", used.Code, used.Body)
	}
	got = p.do("DELETE", here+"/images/sha256:aaa?force=true", nil, operator)
	got.decode(t, &removal)
	if got.Code != http.StatusOK || !removal.Deleted {
		t.Errorf("force: %d %s", got.Code, got.Body)
	}
	if missing := p.do("GET", here+"/images/nothing", nil, viewer); missing.Code != http.StatusNotFound || missing.code(t) != "image.not_found" {
		t.Errorf("an image that does not exist: %d %s", missing.Code, missing.Body)
	}
	if !strings.Contains(p.logs.String(), "event=image.delete user=operator@example.com image=nginx:alpine") {
		t.Errorf("the deletion is not in the log: %s", p.logs)
	}
}

func TestVolumes(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.StoredVolumes = []docker.Volume{
		{Name: "used", Driver: "local", UsedBy: []string{"web"}, Created: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)},
		{Name: "share", Driver: "local", Options: map[string]string{"type": "cifs", "device": "//nas/files", "o": "username=ana,password=hunter2,vers=3"}},
	}
	p.engine.Sizes = map[string]int64{"used": 4096}

	var volumes []Volume
	got := p.do("GET", here+"/volumes", nil, viewer)
	got.decode(t, &volumes)
	if got.Code != http.StatusOK || len(volumes) != 2 || volumes[0].Created == nil || volumes[1].Created != nil || volumes[1].UsedBy == nil {
		t.Fatalf("list: %d %s", got.Code, got.Body)
	}
	if volumes[1].Options["o"] != "" || strings.Contains(got.Body.String(), "hunter2") {
		t.Errorf("a viewer sees the options of a shared folder: %s", got.Body)
	}
	// Nobody sees the password, whatever the role is.
	for name, as := range map[string]*caller{"operator": operator, "administrator": admin} {
		got := p.do("GET", here+"/volumes", nil, as)
		got.decode(t, &volumes)
		if volumes[1].Options["o"] != "username=ana,password=***,vers=3" || strings.Contains(got.Body.String(), "hunter2") {
			t.Errorf("the password of a shared folder is in the answer for an %s: %s", name, got.Body)
		}
	}
	var sizes VolumeSizes
	p.do("GET", here+"/system/volume-sizes", nil, viewer).decode(t, &sizes)
	if sizes.Sizes["used"] != 4096 {
		t.Errorf("sizes = %+v", sizes)
	}

	if refused := p.do("POST", here+"/volumes", NewVolume{Name: "mine"}, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer created a volume: %d", refused.Code)
	}
	created := p.do("POST", here+"/volumes", NewVolume{Name: "mine", Labels: map[string]string{"team": "core"}}, operator)
	var volume Volume
	created.decode(t, &volume)
	if created.Code != http.StatusCreated || volume.Name != "mine" || volume.Labels["team"] != "core" {
		t.Errorf("create: %d %s", created.Code, created.Body)
	}
	if again := p.do("POST", here+"/volumes", NewVolume{Name: "mine"}, operator); again.Code != http.StatusConflict || again.code(t) != "volume.name_taken" {
		t.Errorf("the same name twice: %d %s", again.Code, again.Body)
	}
	if bad := p.do("POST", here+"/volumes", NewVolume{Name: "/etc"}, operator); bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("a path as a name: %d %s", bad.Code, bad.Body)
	}
	// A volume can be a path of the server.
	path := NewVolume{Name: "root", Options: map[string]string{"type": "none", "o": "bind", "device": "/"}}
	if refused := p.do("POST", here+"/volumes", path, operator); refused.Code != http.StatusForbidden || refused.code(t) != "container.host_access" {
		t.Errorf("an operator created a volume that is a path of the server: %d %s", refused.Code, refused.Body)
	}
	if allowed := p.do("POST", here+"/volumes", path, admin); allowed.Code != http.StatusCreated {
		t.Errorf("an administrator cannot: %d %s", allowed.Code, allowed.Body)
	}

	if used := p.do("DELETE", here+"/volumes/used", nil, operator); used.Code != http.StatusConflict || used.code(t) != "engine.conflict" {
		t.Errorf("delete a volume in use: %d %s", used.Code, used.Body)
	}
	if deleted := p.do("DELETE", here+"/volumes/mine", nil, operator); deleted.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", deleted.Code, deleted.Body)
	}
	if missing := p.do("GET", here+"/volumes/mine", nil, viewer); missing.Code != http.StatusNotFound || missing.code(t) != "volume.not_found" {
		t.Errorf("a volume that does not exist: %d %s", missing.Code, missing.Body)
	}
}

func TestTheFilesOfAVolume(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.StoredVolumes = []docker.Volume{{Name: "data", Driver: "local"}, {Name: "root", Driver: "local", OnHost: true}}
	content := "\x00the data"
	p.engine.CopierStream = func(_ context.Context, _ *dockertest.Copier, command []string, _ io.Reader, output io.Writer) (int, string, error) {
		kind, inside := "d", ""
		switch {
		case command[0] == "head":
			_, err := io.WriteString(output, content)
			return 0, "", err
		case command[1] == "/volume/gone":
			return 1, "find: No such file or directory", nil
		case command[1] != "/volume":
			kind = "f"
		case command[3] == "1":
			inside = "f\x009\x001798416000.5\x00640\x001\x002\x00a \"b\".bin\x00\x00"
		}
		_, err := io.WriteString(output, kind+"\x009\x001798416000.5\x00755\x000\x000\x00\x00\x00"+inside)
		return 0, "", err
	}
	var folder VolumeFolder
	p.do("GET", here+"/volumes/data/files?path=//", nil, operator).decode(t, &folder)
	if folder.Path != "/" || len(folder.Entries) != 1 || folder.Entries[0].Name != `a "b".bin` || folder.Entries[0].Mode != "0640" || folder.Entries[0].Size != 9 {
		t.Errorf("the folder is %+v", folder)
	}
	var file VolumeFile
	p.do("GET", here+"/volumes/data/file?path=/a", nil, operator).decode(t, &file)
	if !file.Binary || file.Text != "" || file.Size != 9 {
		t.Errorf("the file is %+v", file)
	}
	got := p.do("GET", here+"/volumes/data/download?path="+url.QueryEscape(`/a "b".bin`), nil, operator)
	if got.Code != http.StatusOK || got.Body.String() != content || got.Header().Get("Content-Length") != "9" || got.Header().Get("Content-Disposition") != `attachment; filename="a \"b\".bin"` || got.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the download is %d %q %v", got.Code, got.Body, got.Header())
	}
	for path, code := range map[string]string{
		"/volumes/data/files?path=/gone": "volume_file.not_found", "/volumes/data/download?path=/gone": "volume_file.not_found", "/volumes/data/files?path=/a": "volume_file.not_a_folder", "/volumes/data/file": "volume_file.not_a_file",
		"/volumes/other/files": "volume.not_found", "/volumes/root/files": "container.host_access",
	} {
		if refused := p.do("GET", here+path, nil, operator); refused.Code < 400 || refused.code(t) != code {
			t.Errorf("%s: %d %s, want %s", path, refused.Code, refused.Body, code)
		}
	}
	if allowed := p.do("GET", here+"/volumes/root/files", nil, admin); allowed.Code != http.StatusOK {
		t.Errorf("an administrator does not see a volume with access: %d %s", allowed.Code, allowed.Body)
	}
	for _, name := range []string{"files", "file", "download"} {
		if refused := p.do("GET", here+"/volumes/data/"+name, nil, viewer); refused.Code != http.StatusForbidden {
			t.Errorf("a viewer sees the %s of a volume: %d", name, refused.Code)
		}
	}
	entries, err := p.store.Audit(t.Context(), store.AuditFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, e := range entries {
		seen[e.Action+" "+e.Outcome]++
	}
	if seen["volumes.file done"] != 1 || seen["volumes.download done"] != 1 || seen["volumes.file refused"] != 1 || seen["volumes.download refused"] != 1 {
		t.Errorf("the audit log has %v", seen)
	}
}

func TestNetworks(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.web()
	p.engine.Add(docker.Container{Name: "panel", Self: true})
	p.engine.StoredNetworks = []docker.Network{
		{ID: "n1", Name: "bridge", Driver: "bridge", Predefined: true, UsedBy: []string{"web"}, Subnets: []docker.Subnet{{Range: "172.17.0.0/16", Gateway: "172.17.0.1"}}},
	}

	var networks []NetworkSummary
	got := p.do("GET", here+"/networks", nil, viewer)
	got.decode(t, &networks)
	if got.Code != http.StatusOK || len(networks) != 1 || !networks[0].Predefined || networks[0].Subnets[0].Gateway != "172.17.0.1" {
		t.Fatalf("list: %d %s", got.Code, got.Body)
	}

	if refused := p.do("POST", here+"/networks", NewNetwork{Name: "back"}, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer created a network: %d", refused.Code)
	}
	if created := p.do("POST", here+"/networks", NewNetwork{Name: "plain"}, operator); created.Code != http.StatusCreated {
		t.Errorf("an operator cannot create a network: %d %s", created.Code, created.Body)
	}
	back := NewNetwork{Name: "back", Internal: true, Subnets: []Subnet{{Range: "172.28.0.0/16", Gateway: "172.28.0.1", IPRange: "172.28.5.0/24"}}}
	if refused := p.do("POST", here+"/networks", back, operator); refused.Code != http.StatusForbidden || refused.code(t) != "container.host_access" {
		t.Errorf("an operator chose the addresses of a network: %d %s", refused.Code, refused.Body)
	}
	created := p.do("POST", here+"/networks", back, admin)
	var network NetworkDetail
	created.decode(t, &network)
	if created.Code != http.StatusCreated || network.Name != "back" || !network.Internal || network.Subnets[0].IPRange != "172.28.5.0/24" || network.Members == nil {
		t.Errorf("create: %d %s", created.Code, created.Body)
	}
	if again := p.do("POST", here+"/networks", NewNetwork{Name: "back"}, operator); again.Code != http.StatusConflict || again.code(t) != "network.name_taken" {
		t.Errorf("the same name twice: %d %s", again.Code, again.Body)
	}
	lan := NewNetwork{Name: "lan", Driver: "macvlan", Parent: "eth0"}
	if refused := p.do("POST", here+"/networks", lan, operator); refused.Code != http.StatusForbidden || refused.code(t) != "container.host_access" {
		t.Errorf("an operator created a network on a card of the server: %d %s", refused.Code, refused.Body)
	}
	if allowed := p.do("POST", here+"/networks", lan, admin); allowed.Code != http.StatusCreated {
		t.Errorf("an administrator cannot: %d %s", allowed.Code, allowed.Body)
	}

	for name, tc := range map[string]struct {
		body  NewNetwork
		wrong string
	}{
		"a range that is not one":        {NewNetwork{Name: "x1", Subnets: []Subnet{{Range: "172.28.0.0"}}}, "subnets[0].range"},
		"a gateway outside of the range": {NewNetwork{Name: "x1", Subnets: []Subnet{{Range: "172.28.0.0/16", Gateway: "10.0.0.1"}}}, "subnets[0].gateway"},
		"a part that is larger":          {NewNetwork{Name: "x1", Subnets: []Subnet{{Range: "172.28.0.0/16", IPRange: "172.0.0.0/8"}}}, "subnets[0].ipRange"},
		"a bridge with a network card":   {NewNetwork{Name: "x1", Parent: "eth0"}, "parent"},
		"a driver that is not offered":   {NewNetwork{Name: "x1", Driver: "host"}, "driver"},
	} {
		got := p.do("POST", here+"/networks", tc.body, admin)
		var problem struct{ Errors []struct{ Field string } }
		got.decode(t, &problem)
		if got.Code != http.StatusUnprocessableEntity || len(problem.Errors) != 1 || problem.Errors[0].Field != tc.wrong {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}

	if refused := p.do("POST", here+"/networks/back/containers", NetworkConnection{Container: "web"}, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer connected a container: %d", refused.Code)
	}
	connection := NetworkConnection{Container: "web", Aliases: []string{"site"}, IPv4: "172.28.5.9"}
	if connected := p.do("POST", here+"/networks/back/containers", connection, operator); connected.Code != http.StatusNoContent {
		t.Errorf("connect: %d %s", connected.Code, connected.Body)
	}
	if asked, _ := p.engine.LastChange().Detail.(docker.NetworkConnection); asked.Container != "web" || !slices.Equal(asked.Aliases, []string{"site"}) || asked.IPv4 != "172.28.5.9" {
		t.Errorf("Docker received %+v", asked)
	}
	if again := p.do("POST", here+"/networks/back/containers", connection, operator); again.Code != http.StatusConflict {
		t.Errorf("connect it again: %d %s", again.Code, again.Body)
	}
	if bad := p.do("POST", here+"/networks/back/containers", NetworkConnection{Container: "web", IPv4: "fe80::1"}, operator); bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("an address of another kind: %d %s", bad.Code, bad.Body)
	}
	for _, attempt := range []answer{
		p.do("POST", here+"/networks/back/containers", NetworkConnection{Container: "panel"}, admin),
		p.do("DELETE", here+"/networks/bridge/containers/panel", nil, admin),
	} {
		if attempt.Code != http.StatusConflict || attempt.code(t) != "container.is_panel" {
			t.Errorf("the networks of the panel changed: %d %s", attempt.Code, attempt.Body)
		}
	}

	p.engine.Add(docker.Container{Name: "agent", HostAccess: []string{docker.HostPaths}})
	for _, attempt := range []answer{
		p.do("POST", here+"/networks/back/containers", NetworkConnection{Container: "agent"}, operator),
		p.do("DELETE", here+"/networks/back/containers/agent", nil, operator),
	} {
		if attempt.Code != http.StatusForbidden || attempt.code(t) != "container.host_access" {
			t.Errorf("an operator changed the networks of a container with access to the server: %d %s", attempt.Code, attempt.Body)
		}
	}
	for _, allowed := range []answer{
		p.do("POST", here+"/networks/back/containers", NetworkConnection{Container: "agent"}, admin),
		p.do("DELETE", here+"/networks/back/containers/agent", nil, admin),
	} {
		if allowed.Code != http.StatusNoContent {
			t.Errorf("an administrator cannot: %d %s", allowed.Code, allowed.Body)
		}
	}

	if used := p.do("DELETE", here+"/networks/back", nil, operator); used.Code != http.StatusConflict || used.code(t) != "engine.conflict" {
		t.Errorf("delete a network in use: %d %s", used.Code, used.Body)
	}
	if gone := p.do("DELETE", here+"/networks/back/containers/web", nil, operator); gone.Code != http.StatusNoContent {
		t.Errorf("disconnect: %d %s", gone.Code, gone.Body)
	}
	if deleted := p.do("DELETE", here+"/networks/back", nil, operator); deleted.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", deleted.Code, deleted.Body)
	}
	if own := p.do("DELETE", here+"/networks/bridge", nil, admin); own.Code != http.StatusConflict || own.code(t) != "network.predefined" {
		t.Errorf("delete a network of Docker: %d %s", own.Code, own.Body)
	}
	if missing := p.do("GET", here+"/networks/back", nil, viewer); missing.Code != http.StatusNotFound || missing.code(t) != "network.not_found" {
		t.Errorf("a network that does not exist: %d %s", missing.Code, missing.Body)
	}
}

func TestListsAreNeverNull(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	for _, path := range []string{here + "/containers", here + "/images", here + "/volumes", here + "/networks"} {
		got := p.do("GET", path, nil, admin)
		var values []json.RawMessage
		got.decode(t, &values)
		if got.Code != http.StatusOK || values == nil {
			t.Errorf("%s without anything: %d %s", path, got.Code, got.Body)
		}
	}
	p.engine.Fail(docker.ErrUnavailable)
	for _, path := range []string{here + "/containers", here + "/images", here + "/volumes", here + "/networks", here + "/system/volume-sizes", here + "/containers/x", here + "/images/x", here + "/volumes/x", here + "/networks/x"} {
		if got := p.do("GET", path, nil, admin); got.Code != http.StatusServiceUnavailable || got.code(t) != "engine.unavailable" {
			t.Errorf("%s without Docker: %d %s", path, got.Code, got.Body)
		}
	}
}

func TestHidePassword(t *testing.T) {
	for in, want := range map[string]string{
		"addr=10.0.0.9,rw":                     "addr=10.0.0.9,rw",
		"username=a,password=b=c,vers=3":       "username=a,password=***,vers=3",
		"PASSWORD=x":                           "PASSWORD=***",
		"password2=x,rw":                       "password2=***,rw",
		"password=a,,b,rw":                     "password=***,rw",
		"credentials=/etc/secret,pass=y,uid=1": "credentials=***,pass=***,uid=1",
	} {
		if got := hidePassword(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// People write passwords in many places. A viewer sees the names, and the
// values only of what is known to have none.
func TestAViewerSeesNoSecrets(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	const secret = "hunter2"
	secrets := map[string]string{"proxy.users": "ana:" + secret}
	p.engine.Add(docker.Container{Name: "cache", Error: `exec: "--password=` + secret + `": executable file not found in $PATH`, Spec: docker.ContainerSpec{
		Image: "cache:1", Command: []string{"cache-server", "--password", secret}, Entrypoint: []string{"start", "--key=" + secret}, Labels: secrets,
	}})
	p.engine.StoredImages = []docker.Image{{ID: "sha256:aaa", Tags: []string{"cache:1"}, Command: []string{"run", secret}, Entrypoint: []string{"start", secret}, Labels: secrets}}
	p.engine.StoredVolumes = []docker.Volume{
		{Name: "bucket", Driver: "cloud", Options: map[string]string{"secret-key": secret, "size": "10G"}, Labels: secrets},
		{Name: "share", Driver: "local", Options: map[string]string{"type": "cifs", "device": "//nas/files", "o": "username=ana,vers=3"}},
	}
	p.engine.StoredNetworks = []docker.Network{
		{ID: "n1", Name: "mesh", Driver: "mesh", Options: map[string]string{"key": secret, "com.docker.network.driver.mtu": "1400"}, Labels: secrets},
	}

	for _, path := range []string{here + "/containers", here + "/containers/cache", here + "/images", here + "/images/sha256:aaa", here + "/volumes", here + "/volumes/bucket", here + "/networks", here + "/networks/n1"} {
		got := p.do("GET", path, nil, viewer)
		if got.Code != http.StatusOK || strings.Contains(got.Body.String(), secret) {
			t.Errorf("a viewer in %s: %d %s", path, got.Code, got.Body)
		}
	}
	for _, path := range []string{here + "/containers/cache", here + "/images/sha256:aaa", here + "/volumes/bucket", here + "/networks/n1"} {
		if got := p.do("GET", path, nil, viewer); !strings.Contains(got.Body.String(), "proxy.users") {
			t.Errorf("a viewer does not see the names of the labels in %s: %s", path, got.Body)
		}
		if got := p.do("GET", path, nil, operator); strings.Count(got.Body.String(), secret) < 2 {
			t.Errorf("an operator does not see the values in %s: %s", path, got.Body)
		}
	}
	var cache ContainerDetail
	if p.do("GET", here+"/containers/cache", nil, operator).decode(t, &cache); !strings.Contains(cache.Error, secret) {
		t.Errorf("an operator does not see why it did not start: %q", cache.Error)
	}
	var volume Volume
	p.do("GET", here+"/volumes/share", nil, viewer).decode(t, &volume)
	if want := map[string]string{"type": "cifs", "device": "//nas/files", "o": ""}; !maps.Equal(volume.Options, want) {
		t.Errorf("the options of a volume are %v, want %v", volume.Options, want)
	}
	var network NetworkDetail
	p.do("GET", here+"/networks/n1", nil, viewer).decode(t, &network)
	if want := map[string]string{"key": "", "com.docker.network.driver.mtu": "1400"}; !maps.Equal(network.Options, want) {
		t.Errorf("the options of a network are %v, want %v", network.Options, want)
	}
}

func TestPorts(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	http80 := docker.PublishedPort{HostPort: 8080, ContainerPort: 80, Protocol: "tcp"}
	local := docker.PublishedPort{HostIP: "127.0.0.1", HostPort: 5432, ContainerPort: 5432, Protocol: "tcp"}
	p.engine.Add(docker.Container{Name: "shop-web-1", Project: "shop", Service: "web", Ports: []docker.PublishedPort{http80, {ContainerPort: 9000, Protocol: "tcp"}}})
	p.engine.Add(docker.Container{Name: "db", Ports: []docker.PublishedPort{local}})
	p.engine.Add(docker.Container{Name: "old", State: docker.StateExited, Spec: docker.ContainerSpec{Ports: []docker.PublishedPort{http80}}})

	var ports []Port
	got := p.do("GET", here+"/ports", nil, viewer)
	got.decode(t, &ports)
	if got.Code != http.StatusOK || len(ports) != 3 {
		t.Fatalf("list: %d %s", got.Code, got.Body)
	}
	if db := ports[0]; db.Port != 5432 || db.Address != "127.0.0.1" || db.State != "in_use" || db.Stack != "" || len(db.ClashesWith) != 0 || !strings.Contains(got.Body.String(), `"clashesWith":[]`) {
		t.Errorf("db: %+v", db)
	}
	if old := ports[1]; old.Container != "old" || old.State != "reserved" || !slices.Equal(old.ClashesWith, []string{"shop-web-1"}) {
		t.Errorf("old: %+v", old)
	}
	if web := ports[2]; web.Stack != "shop" || web.Service != "web" || web.State != "in_use" || web.ContainerPort != 80 || !slices.Equal(web.ClashesWith, []string{"old"}) {
		t.Errorf("web: %+v", web)
	}

	// Many containers that want the same port are not all in each answer.
	for i := range 2 * maxClashes {
		p.engine.Add(docker.Container{Name: fmt.Sprint("copy-", i), State: docker.StateExited, Spec: docker.ContainerSpec{Ports: []docker.PublishedPort{http80}}})
	}
	p.do("GET", here+"/ports", nil, viewer).decode(t, &ports)
	if len(ports) != 3+2*maxClashes || slices.ContainsFunc(ports, func(one Port) bool { return one.Port == 8080 && len(one.ClashesWith) != maxClashes }) {
		t.Errorf("with many: %+v", ports)
	}

	p.engine.Err = docker.ErrUnavailable
	if down := p.do("GET", here+"/ports", nil, viewer); down.Code != http.StatusServiceUnavailable || down.code(t) != "engine.unavailable" {
		t.Errorf("without the engine: %d %s", down.Code, down.Body)
	}
}
