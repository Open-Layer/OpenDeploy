package api

import (
	"archive/tar"
	"context"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// disk answers the commands of a copy as a folder that keeps its files.
type disk struct {
	mu     sync.Mutex
	files  map[string][]byte
	refuse string
}

func (d *disk) run(_ context.Context, c *dockertest.Copier, command []string) ([]string, int, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(command) < 3 {
		return nil, 0, ""
	}
	from, to := command[len(command)-2], command[len(command)-1]
	switch {
	case command[0] == "mv":
		for name, content := range d.files {
			if rest, found := strings.CutPrefix(name, from+"/"); found {
				d.files[to+"/"+rest] = content
				delete(d.files, name)
			}
		}
	case command[0] != "rsync":
	case slices.Contains(command, "--list-only"):
		return []string{"-rw-------            200 2026/12/28 01:00:00 old-abcd2345/20260102T030405Z/opendeploy.json"}, 0, ""
	case strings.HasPrefix(to, docker.CopierJob+"/found"):
		c.Files[path.Clean(to)+"/old-abcd2345/20260102T030405Z/opendeploy.json"] = []byte(`{"version":1,"name":"Of another panel","kind":"volumes","server":"x","created":"2026-01-02T03:04:05Z","volumes":[{"name":"private"}]}`)
	case strings.HasPrefix(to, docker.CopierJob+"/back") && strings.Contains(from, "opendeploy-test-"):
		c.Files[path.Clean(to)+"/probe"] = []byte("OpenDeploy writes this file to test the place, and deletes it.\n")
	case strings.HasPrefix(to, docker.CopierJob+"/back"):
		content, found := d.files[from]
		if !found {
			return nil, 23, `rsync: [sender] link_stat "x" failed: No such file or directory (2)`
		}
		c.Files[path.Clean(to)+"/"+path.Base(from)] = content
	}
	return nil, 0, ""
}

func (d *disk) stream(_ context.Context, _ *dockertest.Copier, command []string, input io.Reader, output io.Writer) (int, string, error) {
	switch {
	case slices.Contains(command, "--create"):
		w := tar.NewWriter(output)
		_ = w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./", Mode: 0o755})
		_ = w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./file", Mode: 0o644, Size: 2048})
		_, _ = w.Write(make([]byte, 2048))
		return 0, "", w.Close()
	case command[0] == "cat":
		d.mu.Lock()
		content := d.files[command[1]]
		d.mu.Unlock()
		_, err := output.Write(content)
		return 0, "", err
	}
	content, err := io.ReadAll(input)
	d.mu.Lock()
	defer d.mu.Unlock()
	if command[0] == "dd" {
		if d.refuse != "" {
			return 1, d.refuse, nil
		}
		d.files[strings.TrimPrefix(command[1], "of=")] = content
	}
	return 0, "", err
}

// ended waits for the end of a copy or of a restoration.
func (p *panel) ended(t *testing.T, id int64, as *caller) BackupRun {
	t.Helper()
	for limit := time.Now().Add(10 * time.Second); time.Now().Before(limit); time.Sleep(5 * time.Millisecond) {
		var run BackupRun
		p.do("GET", here+"/backup-runs/"+itoa(id), nil, as).decode(t, &run)
		if run.State != "waiting" && run.State != "running" {
			return run
		}
	}
	t.Fatalf("the run %d does not end", id)
	return BackupRun{}
}

func TestBackups(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "oscar", rbac.Operator)
	_, viewer := p.member(admin, "vera", rbac.Viewer)
	there := &disk{files: map[string][]byte{}}
	p.engine.InfoValue.ID = "first"
	p.engine.CopierRun, p.engine.CopierStream = there.run, there.stream
	p.engine.StoredVolumes = []docker.Volume{{Name: "data", Driver: "local"}, {Name: "strong", Driver: "local", OnHost: true}}

	folder := BackupPlaceFields{Name: "Disk", Kind: "folder", Server: 1, Path: "/srv/copies"}
	for name, as := range map[string]*caller{"an operator": operator, "a viewer": viewer} {
		for _, address := range []string{"/backup-places", "/backup-places/check", "/backup-places/keys"} {
			if got := p.do("POST", address, folder, as); got.Code != http.StatusForbidden {
				t.Errorf("%s used %s: %d %s", name, address, got.Code, got.Body)
			}
		}
		if got := p.do("GET", "/backup-places", nil, as); got.Code != http.StatusForbidden {
			t.Errorf("%s saw the places: %d %s", name, got.Code, got.Body)
		}
	}
	var place BackupPlace
	got := p.do("POST", "/backup-places", folder, admin)
	got.decode(t, &place)
	if got.Code != http.StatusCreated || place.Name != "Disk" || place.Owners == "" {
		t.Fatalf("a place: %d %s", got.Code, got.Body)
	}

	wanted := BackupFields{Name: "Night", Kind: "volumes", Volumes: []string{"data"}, Places: []int64{place.ID}, Mode: "versions", Keep: 2, Schedule: "0 3 * * *", Enabled: true}
	if got := p.do("POST", here+"/backups", wanted, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer created a backup: %d %s", got.Code, got.Body)
	}
	var plan Backup
	got = p.do("POST", here+"/backups", wanted, operator)
	got.decode(t, &plan)
	if got.Code != http.StatusCreated || plan.Protected || plan.Last != nil || plan.NextAt == nil || plan.NextAt.Hour() != 3 || plan.Every != "cron" || plan.Schedule != "0 3 * * *" {
		t.Fatalf("a backup: %d %s", got.Code, got.Body)
	}

	// An operator does not see where the place is, and cannot copy what is of
	// the server.
	if got := p.do("GET", here+"/backup-places", nil, operator); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "/srv/copies") {
		t.Errorf("the places for an operator: %d %s", got.Code, got.Body)
	}
	for name, change := range map[string]func(f *BackupFields){
		"a volume of the server": func(f *BackupFields) { f.Volumes = []string{"data", "strong"} },
		"everything":             func(f *BackupFields) { f.Kind, f.Volumes = "server", nil },
	} {
		fields := wanted
		fields.Name = "Other"
		change(&fields)
		if got := p.do("POST", here+"/backups", fields, operator); got.Code != http.StatusForbidden || got.code(t) != "backup.needs_access" {
			t.Errorf("an operator copied %s: %d %s", name, got.Code, got.Body)
		}
	}

	// A copy, and its restoration in another volume.
	var runs []BackupRun
	got = p.do("POST", here+"/backups/"+itoa(plan.ID)+"/run", nil, operator)
	got.decode(t, &runs)
	if got.Code != http.StatusAccepted || len(runs) != 1 || runs[0].User != "oscar@example.com" || runs[0].Origin != "person" {
		t.Fatalf("running it: %d %s", got.Code, got.Body)
	}
	done := p.ended(t, runs[0].ID, viewer)
	if done.State != "done" || !done.Kept || done.Problem != "" || done.Size != 2048 || len(done.Volumes) != 1 || done.Volumes[0].Name != "data" {
		t.Fatalf("the copy ended as %+v", done)
	}
	if got := p.do("POST", here+"/backup-runs/"+itoa(done.ID)+"/restore", BackupRestore{Volumes: []BackupTarget{{Volume: "data"}}}, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer restored: %d %s", got.Code, got.Body)
	}
	var back BackupRun
	got = p.do("POST", here+"/backup-runs/"+itoa(done.ID)+"/restore", BackupRestore{Volumes: []BackupTarget{{Volume: "data", As: "data-old"}}}, operator)
	got.decode(t, &back)
	if got.Code != http.StatusAccepted || back.Action != "restore" {
		t.Fatalf("restoring it: %d %s", got.Code, got.Body)
	}
	if ended := p.ended(t, back.ID, operator); ended.State != "done" || ended.Problem != "" {
		t.Errorf("the restoration ended as %+v", ended)
	}
	if !slices.ContainsFunc(p.engine.StoredVolumes, func(v docker.Volume) bool { return v.Name == "data-old" }) {
		t.Error("the volume with the other name is not there")
	}
	if got := p.do("POST", here+"/backup-runs/"+itoa(done.ID)+"/restore", BackupRestore{Volumes: []BackupTarget{{Volume: "data", As: "strong"}}}, operator); got.Code != http.StatusForbidden {
		t.Errorf("an operator wrote in a volume of the server: %d %s", got.Code, got.Body)
	}

	// What the other side says is not for a viewer: it can have paths.
	there.mu.Lock()
	there.refuse = "rsync: mkdir /srv/copies/secret-name failed: No space left on device (28)"
	there.mu.Unlock()
	p.do("POST", here+"/backups/"+itoa(plan.ID)+"/run", nil, operator).decode(t, &runs)
	if failed := p.ended(t, runs[0].ID, operator); failed.State != "failed" || failed.Problem != "full" || !strings.Contains(failed.Detail, "secret-name") {
		t.Errorf("the copy without space ended as %+v", failed)
	}
	for _, address := range []string{"/backup-runs/" + itoa(runs[0].ID), "/backup-runs", "/backups"} {
		if got := p.do("GET", here+address, nil, viewer); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "secret-name") {
			t.Errorf("%s says to a viewer what the place said: %d %s", address, got.Code, got.Body)
		}
	}

	// What an administrator finds in the place can be of another panel.
	if got := p.do("POST", here+"/backup-places/"+itoa(place.ID)+"/search", nil, admin); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"found":1`) {
		t.Errorf("looking for copies: %d %s", got.Code, got.Body)
	}
	var all []BackupRun
	p.do("GET", here+"/backup-runs", nil, admin).decode(t, &all)
	at := slices.IndexFunc(all, func(r BackupRun) bool { return r.Origin == "search" })
	if at < 0 {
		t.Fatalf("an administrator does not see what the search found: %+v", all)
	}
	for _, as := range []*caller{operator, viewer} {
		if got := p.do("GET", here+"/backup-runs", nil, as); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "another panel") {
			t.Errorf("the history says what the search found: %d %s", got.Code, got.Body)
		}
		if got := p.do("GET", here+"/backup-runs/"+itoa(all[at].ID), nil, as); got.Code != http.StatusNotFound || got.code(t) != "backup.no_run" {
			t.Errorf("a copy that the search found: %d %s", got.Code, got.Body)
		}
	}

	// The panel is in a new server: only who has access to it says that the
	// copies can go on.
	moved := func() bool {
		var state BackupState
		p.do("GET", here+"/backup-state", nil, viewer).decode(t, &state)
		return state.Moved
	}
	if moved() {
		t.Error("the server is another one")
	}
	p.engine.Set(func(e *dockertest.Fake) { e.InfoValue.ID = "another" })
	if !moved() {
		t.Error("the panel does not say that the server is another one")
	}
	if got := p.do("POST", here+"/backups/"+itoa(plan.ID)+"/run", nil, operator); got.Code != http.StatusConflict || got.code(t) != "backup.moved" {
		t.Errorf("a copy of another server: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/backup-state/confirm", nil, operator); got.Code != http.StatusForbidden {
		t.Errorf("an operator confirmed it: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/backup-state/confirm", nil, admin); got.Code != http.StatusNoContent || moved() {
		t.Errorf("confirming it: %d %s", got.Code, got.Body)
	}

	if got := p.do("DELETE", "/backup-places/"+itoa(place.ID), nil, admin); got.Code != http.StatusConflict || got.code(t) != "backup.place_used" {
		t.Errorf("deleting a place that is used: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", here+"/backup-runs/"+itoa(done.ID), nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("deleting the copy: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", here+"/backups/"+itoa(plan.ID), nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("deleting the backup: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", "/backup-places/"+itoa(place.ID), nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("deleting the place: %d %s", got.Code, got.Body)
	}
}

func TestAnOperatorDoesNotTouchTheBackupsOfAnAdministrator(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "oscar", rbac.Operator)
	there := &disk{files: map[string][]byte{}}
	p.engine.CopierRun, p.engine.CopierStream = there.run, there.stream
	p.engine.StoredVolumes = []docker.Volume{{Name: "data", Driver: "local"}, {Name: "strong", Driver: "local", OnHost: true}}
	var place BackupPlace
	p.do("POST", "/backup-places", BackupPlaceFields{Name: "Disk", Kind: "folder", Server: 1, Path: "/srv/copies"}, admin).decode(t, &place)

	fields := BackupFields{Name: "Everything", Kind: "server", Places: []int64{place.ID}, Mode: "versions", Keep: 2}
	var plan Backup
	got := p.do("POST", here+"/backups", fields, admin)
	got.decode(t, &plan)
	if got.Code != http.StatusCreated || !plan.Protected {
		t.Fatalf("the backup of the server: %d %s", got.Code, got.Body)
	}
	var runs []BackupRun
	p.do("POST", here+"/backups/"+itoa(plan.ID)+"/run", nil, admin).decode(t, &runs)
	done := p.ended(t, runs[0].ID, admin)
	if done.State != "done" || !done.Protected {
		t.Fatalf("the copy ended as %+v", done)
	}
	there.mu.Lock()
	there.refuse = "dd: error writing 'a file of the server': No space left on device"
	there.mu.Unlock()
	p.do("POST", here+"/backups/"+itoa(plan.ID)+"/run", nil, admin).decode(t, &runs)
	if failed := p.ended(t, runs[0].ID, admin); !strings.Contains(failed.Detail, "a file of the server") {
		t.Errorf("an administrator sees %+v", failed)
	}
	if failed := p.ended(t, runs[0].ID, operator); failed.Problem != "full" || failed.Detail != "" {
		t.Errorf("an operator sees %+v", failed)
	}
	there.mu.Lock()
	there.refuse = ""
	there.mu.Unlock()

	weaker := fields
	weaker.Kind, weaker.Volumes = "volumes", []string{"data"}
	run, copied := here+"/backups/"+itoa(plan.ID), here+"/backup-runs/"+itoa(done.ID)
	for _, try := range []struct {
		method, path string
		body         any
	}{
		{"PUT", run, weaker}, {"DELETE", run, nil}, {"POST", run + "/run", nil}, {"DELETE", copied, nil},
		{"POST", copied + "/restore", BackupRestore{Volumes: []BackupTarget{{Volume: "strong", As: "mine"}}}},
	} {
		if got := p.do(try.method, try.path, try.body, operator); got.Code != http.StatusForbidden || got.code(t) != "backup.needs_access" {
			t.Errorf("%s %s: %d %s", try.method, try.path, got.Code, got.Body)
		}
	}
	// The rest of that copy is only what an operator already reaches.
	if got := p.do("POST", copied+"/restore", BackupRestore{Volumes: []BackupTarget{{Volume: "data", As: "data-old"}}}, operator); got.Code != http.StatusAccepted {
		t.Errorf("a volume without access: %d %s", got.Code, got.Body)
	}
}
