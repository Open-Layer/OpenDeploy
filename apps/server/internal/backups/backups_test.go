package backups

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// other is a place, and what the programs of the containers do with it. It
// understands the commands of the panel.
type other struct {
	mu sync.Mutex
	// files are the ones of the place, by their name in it.
	files map[string][]byte
	// volumes is the text of the only file of each volume.
	volumes map[string]string
	// read, sent and fetched are the commands that read a volume, and the ones that
	// took something to the place and back.
	read    [][]string
	sent    [][]string
	fetched [][]string
	// refuse makes the commands with this text fail.
	refuse string
	code   int
	says   string
	// during runs while a volume is read or written.
	during func(ctx context.Context)
}

func (o *other) refused(command []string) (int, string, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.refuse != "" && strings.Contains(strings.Join(command, " ")+" ", o.refuse) {
		return o.code, o.says, true
	}
	return 0, "", false
}

func (o *other) pause(ctx context.Context) {
	o.mu.Lock()
	during := o.during
	o.mu.Unlock()
	if during != nil {
		during(ctx)
	}
}

// inPlace is the name of something in the place, however the panel reaches it.
func inPlace(text string) (string, bool) {
	for _, base := range []string{docker.CopierFolder + "/", "place:/backups/"} {
		if name, found := strings.CutPrefix(text, base); found {
			return name, true
		}
	}
	if rest, found := strings.CutPrefix(text, "rsync://"); found {
		parts := strings.SplitN(rest, "/", 3)
		return parts[2], true
	}
	return "", false
}

// disk returns the files that a path is in: the ones of the place, or the ones of
// the container.
func (o *other) disk(c *dockertest.Copier, text string) (map[string][]byte, string) {
	if name, found := inPlace(text); found {
		return o.files, name
	}
	return c.Files, text
}

// under lists the names of a folder, which ends with /.
func under(files map[string][]byte, folder string) []string {
	var out []string
	for name := range files {
		if strings.HasPrefix(name, folder) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (o *other) run(ctx context.Context, c *dockertest.Copier, command []string) ([]string, int, string) {
	if code, says, refused := o.refused(command); refused {
		return nil, code, says
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	from, to := "", command[len(command)-1]
	if len(command) > 1 {
		from = command[len(command)-2]
	}
	switch command[0] {
	case "dd":
		c.Files[strings.TrimPrefix(command[1], "of=")] = []byte(c.Inputs[len(c.Inputs)-1])
		return nil, 0, ""
	case "rm":
		files, name := o.disk(c, to)
		for _, other := range under(files, name+"/") {
			delete(files, other)
		}
		return nil, 0, ""
	case "mv":
		files, old := o.disk(c, from)
		_, name := o.disk(c, to)
		moved := under(files, old+"/")
		if len(moved) == 0 {
			return nil, 1, "mv: can't rename: No such file or directory"
		}
		if len(under(files, name+"/")) > 0 {
			return nil, 1, "mv: can't rename: Directory not empty"
		}
		for _, other := range moved {
			files[name+strings.TrimPrefix(other, old)] = files[other]
			delete(files, other)
		}
		return nil, 0, ""
	case "rsync":
	default:
		return nil, 0, ""
	}
	switch {
	case strings.HasPrefix(from, probeFolder), strings.Contains(from, "opendeploy-test-"):
		if strings.HasPrefix(to, backFolder) {
			c.Files[strings.TrimSuffix(to, "/")+"/probe"] = []byte(probeText)
		}
	case from == newFolder+"/":
		o.sent = append(o.sent, command)
		name, _ := inPlace(to)
		for _, old := range under(o.files, name) {
			delete(o.files, old)
		}
		for _, file := range under(c.Files, from) {
			o.files[name+strings.TrimPrefix(file, from)] = c.Files[file]
		}
		return []string{"   512  50%  1.00MB/s    0:00:01"}, 0, ""
	case strings.HasPrefix(to, backFolder+"/"):
		name, _ := inPlace(from)
		o.fetched = append(o.fetched, command)
		if text, found := o.files[name]; found {
			c.Files[backFolder+"/"+path.Base(name)] = text
			return nil, 0, ""
		}
		found := under(o.files, name)
		if !strings.HasSuffix(name, "/") || len(found) == 0 {
			return nil, 23, `rsync: [sender] link_stat "x" failed: No such file or directory (2)`
		}
		for _, file := range found {
			c.Files[to+strings.TrimPrefix(file, name)] = o.files[file]
		}
	case slices.Contains(command, "--list-only"):
		out := []string{"drwxr-xr-x          4,096 2026/12/28 01:00:00 ."}
		for name, text := range o.files {
			if strings.HasSuffix(name, "/"+manifestName) {
				out = append(out, fmt.Sprintf("-rw------- %14d 2026/12/28 01:00:00 %s", len(text), name))
			}
		}
		return out, 0, ""
	case strings.HasPrefix(to, foundFolder):
		for name := range strings.Lines(string(c.Files[foundNames])) {
			name = strings.TrimSpace(name)
			c.Files[foundFolder+"/"+name] = o.files[name]
		}
	case to == docker.CopierVolume+"/":
		o.volumes[c.Spec.Volume] = ""
	case from == emptyFolder && !slices.Contains(command, "--delete"):
		// This is the first command, so here SSH learns the key.
		if text, ssh := c.Files[sshHosts]; ssh && len(text) == 0 {
			c.Files[sshHosts] = []byte("place " + hostKey + "\n")
		}
	case from == emptyFolder:
		name, _ := inPlace(to)
		for _, arg := range command {
			if stamp, found := strings.CutPrefix(arg, "--include=/"); found {
				for _, file := range under(o.files, name+strings.TrimSuffix(stamp, "***")) {
					delete(o.files, file)
				}
			}
		}
	}
	return nil, 0, ""
}

// packed is a volume with one file, as tar writes it.
func packed(files map[string][]byte) []byte {
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	_ = w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./", Mode: 0o2750, Uid: 999, Gid: 998, ModTime: time.Unix(1, 5), Format: tar.FormatPAX})
	for _, name := range slices.Sorted(maps.Keys(files)) {
		_ = w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./" + name, Mode: 0o640, Uid: 999, Gid: 998, Size: int64(len(files[name])), ModTime: time.Unix(2, 7), Format: tar.FormatPAX,
			PAXRecords: map[string]string{"SCHILY.acl.access": "user::rw-\nuser:33:r--\n"}})
		_, _ = w.Write(files[name])
	}
	_ = w.Close()
	// tar fills its last block.
	out.Write(make([]byte, 10240-out.Len()%10240))
	return out.Bytes()
}

func (o *other) stream(ctx context.Context, c *dockertest.Copier, command []string, input io.Reader, output io.Writer) (int, string, error) {
	if code, says, refused := o.refused(command); refused {
		return code, says, nil
	}
	option := func(name string) string {
		for _, arg := range command {
			if value, found := strings.CutPrefix(arg, name); found {
				return value
			}
		}
		return ""
	}
	switch {
	case command[0] == "dd":
		content, err := io.ReadAll(input)
		if err != nil {
			return 0, "", err
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		files, name := o.disk(c, option("of="))
		files[name] = content
		return 0, "", nil
	case command[0] == "cat":
		o.mu.Lock()
		files, name := o.disk(c, command[1])
		content, found := files[name]
		o.mu.Unlock()
		if !found {
			return 1, "cat: can't open 'x': No such file or directory", nil
		}
		_, err := output.Write(content)
		return 0, "", err
	case slices.Contains(command, "--create"):
		folder := option("--directory=")
		has := map[string][]byte{}
		if folder == docker.CopierVolume {
			o.pause(ctx)
			if ctx.Err() != nil {
				return 0, "", ctx.Err()
			}
		}
		o.mu.Lock()
		if folder == docker.CopierVolume {
			o.read = append(o.read, command)
			has["data"] = []byte(cmp.Or(o.volumes[c.Spec.Volume], "the data of "+c.Spec.Volume))
		} else {
			files, name := o.disk(c, folder)
			for _, file := range under(files, name) {
				has[strings.TrimPrefix(file, name)] = files[file]
			}
		}
		o.mu.Unlock()
		_, err := output.Write(packed(has))
		return 0, "", err
	case slices.Contains(command, "--extract"):
		o.pause(ctx)
		r, text := tar.NewReader(input), ""
		for {
			header, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return 0, "", err
			}
			if header.Typeflag == tar.TypeReg && (header.Uid != 999 || header.PAXRecords["SCHILY.acl.access"] == "") {
				return 2, "tar: " + header.Name + " lost its owner", nil
			}
			content, err := io.ReadAll(r)
			if err != nil {
				return 0, "", err
			}
			text += string(content)
		}
		if _, err := io.Copy(io.Discard, input); err != nil {
			return 0, "", err
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		o.volumes[c.Spec.Volume] = text
	}
	return 0, "", nil
}

// names lists the copies that are complete.
func (o *other) names() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []string
	for name := range o.files {
		if folder, found := strings.CutSuffix(name, "/"+manifestName); found {
			out = append(out, path.Base(folder))
		}
	}
	slices.Sort(out)
	return out
}

// manifest is the file of a copy.
func (o *other) manifest(name string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return string(o.files[name+"/"+manifestName])
}

func (o *other) put(name, text string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.files[name] = []byte(text)
}

func (o *other) has(volume string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.volumes[volume]
}

func (o *other) fails(refuse string, code int, says string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.refuse, o.code, o.says = refuse, code, says
}

// inside lists what an archive has.
func inside(t *testing.T, archive []byte) map[string]string {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	if err := archived(z, func(header *tar.Header, content io.Reader) error {
		text, err := io.ReadAll(content)
		out[header.Name] = string(text)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

const hostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIU4s2jq0hZ1nKkBqXWQm8Vq7m0cM0hKk5Zc0xJvC0Zt"

// fakeStacks has some stacks, and remembers the ones that somebody deployed.
type fakeStacks struct {
	mu       sync.Mutex
	texts    map[string]store.StackText
	deployed []stacks.Request
	access   []bool
	refuse   error
	ends     stacks.Deployment
}

func (f *fakeStacks) List(context.Context) ([]stacks.Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []stacks.Summary{{Name: "outside"}}
	for name := range f.texts {
		out = append(out, stacks.Summary{Name: name, Managed: true})
	}
	return out, nil
}

func (f *fakeStacks) Texts(_ context.Context, name string) (store.StackTexts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return store.StackTexts{Last: store.StackText{File: "wrong"}, Deployed: new(f.texts[name])}, nil
}

func (f *fakeStacks) Manages(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, found := f.texts[name]
	return found, nil
}

func (f *fakeStacks) Deploy(_ context.Context, request stacks.Request, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deployed, f.access = append(f.deployed, request), append(f.access, options.AllowHostAccess)
	return f.refuse
}

func (f *fakeStacks) Follow(_ context.Context, _ string, send func(stacks.Deployment) error) error {
	return send(f.ends)
}

type fixture struct {
	*Service
	engine *dockertest.Fake
	db     *store.Store
	other  *other
	stacks *fakeStacks
	place  int64
	// dir is the folder of the panel.
	dir string

	mu  sync.Mutex
	now time.Time
	// restart starts the service again, as when the panel starts.
	restart func()
}

func (f *fixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fixture) pass(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
	f.notice()
}

func uses(volumes ...string) docker.ContainerSpec {
	var out docker.ContainerSpec
	for _, name := range volumes {
		out.Mounts = append(out.Mounts, docker.MountSpec{Type: "volume", Source: name, Target: "/" + name})
	}
	return out
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(context.Background(), dir, log)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		db: db, dir: dir, other: &other{files: map[string][]byte{}, volumes: map[string]string{}}, now: time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC),
		stacks: &fakeStacks{texts: map[string]store.StackText{"shop": {File: "services: {}", Variables: "PASSWORD=secret"}}, ends: stacks.Deployment{State: store.StackDeployed}},
	}
	f.engine = &dockertest.Fake{CopierRun: f.other.run, CopierStream: f.other.stream, CopierOwner: probeOwner, InfoValue: docker.Info{ID: "one"}}
	project := map[string]string{"com.docker.compose.project": "shop", "com.docker.compose.volume": "data", "mine": "x"}
	f.engine.StoredVolumes = []docker.Volume{
		{Name: "shop_data", Project: "shop", Labels: project, UsedBy: []string{"shop-db-1"}},
		{Name: "files", UsedBy: []string{"shop-web-1"}},
		{Name: "alone"},
		{Name: "strong", UsedBy: []string{"strong"}},
		{Name: "mounted", OnHost: true},
		{Name: "panel", Panel: true, Internal: true, UsedBy: []string{"panel"}},
		{Name: docker.ProxyName, Internal: true},
		{Name: strings.Repeat("a", 64), Anonymous: true},
	}
	f.engine.Add(docker.Container{Name: "shop-db-1", Project: "shop", Service: "db", Spec: uses("shop_data")})
	f.engine.Add(docker.Container{Name: "shop-web-1", Project: "shop", Service: "web", Spec: uses("files")})
	f.engine.Add(docker.Container{Name: "off", State: docker.StateExited, Spec: uses("shop_data")})
	f.engine.Add(docker.Container{Name: "strong", HostAccess: []string{docker.HostPrivileged}, Spec: uses("strong")})
	f.engine.Add(docker.Container{Name: "panel", Self: true, Spec: uses("panel")})
	// The stacks are also in the database, which knows whether they come from Git.
	if _, err := db.CreateStack(t.Context(), store.LocalServer, "shop", "services: {}", ""); err != nil {
		t.Fatal(err)
	}

	places := NewPlaces(db, box)
	stop := func() {}
	f.restart = func() {
		stop()
		ctx, cancel := context.WithCancel(context.Background())
		f.Service = New(ctx, Options{
			Store: db, Places: places, Server: store.LocalServer, Engine: f.engine, Stacks: f.stacks, Log: log,
			Panel:   &PanelFiles{Folder: dir, Folders: map[string]string{"code": path.Join(dir, "code"), "none": path.Join(dir, "none")}, Files: map[string]string{secrets.KeyFile: path.Join(dir, secrets.KeyFile), "tls/cert.pem": path.Join(dir, "nothing")}},
			Change:  func() (func(), error) { return func() {}, nil },
			Explain: func(err error) error { return spec.Conflict("docker", docker.Message(err)) },
			Now:     f.clock,
		})
		service := f.Service
		stop = func() {
			cancel()
			service.Wait(5 * time.Second)
		}
	}
	f.restart()
	t.Cleanup(func() {
		stop()
		_ = db.Close()
	})
	place, err := f.SavePlace(t.Context(), 0, PlaceDraft{Name: "Disk", Kind: KindFolder, Server: store.LocalServer, Path: "/mnt/disk/"})
	if err != nil {
		t.Fatal(err)
	}
	f.place = place.ID
	return f
}

func (f *fixture) draft(change ...func(d *PlanDraft)) PlanDraft {
	d := PlanDraft{Name: "Every night", Kind: kindVolumes, Volumes: []string{"shop_data"}, Places: []int64{f.place}, Mode: modeVersions, Keep: 2, Zone: "UTC"}
	for _, apply := range change {
		apply(&d)
	}
	return d
}

func (f *fixture) plan(t *testing.T, change ...func(d *PlanDraft)) store.BackupPlan {
	t.Helper()
	plan, err := f.SetPlan(t.Context(), 0, f.draft(change...), true)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// ended waits until a run ends.
func (f *fixture) ended(t *testing.T, id int64) Run {
	t.Helper()
	for range 1000 {
		run, err := f.Run(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if !run.EndedAt.IsZero() && len(run.Stopped) == 0 {
			return run
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the run %d did not end", id)
	return Run{}
}

// copied runs a plan, some time after the last one.
func (f *fixture) copied(t *testing.T, plan store.BackupPlan) Run {
	t.Helper()
	f.pass(time.Minute)
	runs, err := f.Start(t.Context(), plan.ID, "ana", true)
	if err != nil {
		t.Fatal(err)
	}
	return f.ended(t, runs[0].ID)
}

func (f *fixture) state(name string) string {
	list, _ := f.engine.Containers(context.Background())
	for _, c := range list {
		if c.Name == name {
			return c.State
		}
	}
	return ""
}

func codeOf(err error) (code string, fields []string) {
	var known *spec.Error
	if !errors.As(err, &known) {
		return "", nil
	}
	for _, field := range known.Fields {
		fields = append(fields, field.Field+"."+field.Code)
	}
	return known.Code, fields
}

func refusedWith(t *testing.T, what string, err error, code string) {
	t.Helper()
	if got, fields := codeOf(err); got != code && !slices.Contains(fields, code) {
		t.Errorf("%s: %q %v (%v), want %q", what, got, fields, err, code)
	}
}

func TestACopyKeepsTheLastOnes(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t)
	if !strings.HasPrefix(plan.Folder, "every-night-") || !folderPattern.MatchString(plan.Folder) {
		t.Errorf("the folder of the plan is %q", plan.Folder)
	}
	first := f.copied(t, plan)
	data := "the data of shop_data"
	archive := plan.Folder + "/" + first.Stamp + "/" + archiveName
	if first.State != store.BackupDone || !first.Kept || first.Size != int64(len(data)) || first.Sent != int64(len(f.other.files[archive])) || first.HostAccess || first.User != "ana" || first.PlaceName != "Disk" {
		t.Fatalf("the first copy: %+v", first)
	}
	var m manifest
	if err := json.Unmarshal([]byte(f.other.manifest(plan.Folder+"/"+first.Stamp)), &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != 2 || m.Name != "Every night" || len(m.Volumes) != 1 || m.Volumes[0].Name != "shop_data" || m.Volumes[0].Labels["com.docker.compose.project"] != "shop" || m.Volumes[0].Labels["mine"] != "" {
		t.Errorf("the file of the copy: %+v", m)
	}
	if v := m.Volumes[0]; len(v.Sum) != 64 || v.Size != int64(len(data)) || m.Size != v.Size {
		t.Errorf("the volume of the copy: %+v", v)
	}
	// One file has everything, also what describes it.
	if got, want := inside(t, f.other.files[archive]), map[string]string{"volumes/shop_data/": "", "volumes/shop_data/data": data, manifestName: f.other.manifest(plan.Folder + "/" + first.Stamp)}; !maps.Equal(got, want) {
		t.Errorf("the archive has %q, want %q", got, want)
	}
	if got := under(f.other.files, plan.Folder+"/"); len(got) != 2 {
		t.Errorf("the place has %q, and a copy is two files", got)
	}
	second, third := f.copied(t, plan), f.copied(t, plan)
	if got := f.other.names(); !slices.Equal(got, []string{second.Stamp, third.Stamp}) {
		t.Errorf("the place has %v, want the last two", got)
	}
	if old, _ := f.Run(t.Context(), first.ID); old.Kept || old.State != store.BackupDone {
		t.Errorf("the first copy is %+v, and the place does not have it", old)
	}
	// One that fails keeps what the place had, and the next one cleans it.
	f.other.fails(manifestName+" ", 1, "dd: error writing '/x': No space left on device")
	failed := f.copied(t, plan)
	if failed.State != store.BackupFailed || failed.Problem != problemFull || !strings.Contains(failed.Detail, "No space left") || !failed.Kept {
		t.Errorf("a full place: %+v", failed)
	}
	if got := f.other.names(); !slices.Equal(got, []string{second.Stamp, third.Stamp}) {
		t.Errorf("after a failure the place has %v", got)
	}
	f.other.fails("", 0, "")
	fourth := f.copied(t, plan)
	if got := f.other.names(); !slices.Equal(got, []string{third.Stamp, fourth.Stamp}) {
		t.Errorf("the place has %v, want the last two good ones", got)
	}

	plans, err := f.Plans(t.Context())
	if err != nil || len(plans) != 1 || plans[0].Last == nil || plans[0].Last.ID != fourth.ID {
		t.Errorf("the plans: %+v %v", plans, err)
	}
	// Deleting the plan leaves its copies, which a person deletes one by one.
	if err := f.DeletePlan(t.Context(), plan.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := f.Forget(t.Context(), third.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := f.other.names(); !slices.Equal(got, []string{fourth.Stamp}) {
		t.Errorf("after deleting one the place has %v", got)
	}
	_, err = f.Run(t.Context(), third.ID)
	refusedWith(t, "a copy that is gone", err, "backup.no_run")
}

func TestAMirrorOnlyHasTheLastOne(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t, func(d *PlanDraft) {
		d.Mode, d.Keep, d.Exclude = modeMirror, 9, []string{"*.log", " ", "/tmp/", "a/**/b"}
	})
	if plan.Keep != 1 {
		t.Errorf("a mirror keeps %d", plan.Keep)
	}
	first, second := f.copied(t, plan), f.copied(t, plan)
	if second.State != store.BackupDone || second.Stamp != latest || !slices.Equal(f.other.names(), []string{latest}) {
		t.Errorf("the second one is %+v, and the place has %v", second, f.other.names())
	}
	if old, _ := f.Run(t.Context(), first.ID); old.Kept {
		t.Error("the first one is not in the place anymore")
	}
	line := strings.Join(f.other.read[1], " ")
	for _, want := range []string{
		"--no-anchored --no-wildcards-match-slash --exclude=*.log ", "--anchored --no-wildcards-match-slash --exclude=./tmp/* ", "--no-anchored --wildcards-match-slash --exclude=a/**/b .",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("a mirror reads its volume with %q, without %q", line, want)
		}
	}

	// The old one is good until there is another one.
	f.other.fails("backup.tar.gz ", 1, "dd: error writing '/x': No space left on device")
	failed := f.copied(t, plan)
	if failed.State != store.BackupFailed || failed.Kept || !slices.Equal(f.other.names(), []string{latest}) {
		t.Errorf("a mirror that failed is %+v, and the place has %v", failed, f.other.names())
	}
	f.other.fails("", 0, "")
	if back := f.restored(t, second.ID, RestoreRequest{Targets: []Target{{Volume: "shop_data"}}}); back.State != store.BackupDone {
		t.Errorf("the one of before: %+v", back)
	}
	third := f.copied(t, plan)
	if got := under(f.other.files, plan.Folder+"/"); third.State != store.BackupDone || len(got) != 2 {
		t.Errorf("after another one the place has %v", got)
	}
}

func TestTheApplicationsStopWhileTheirVolumesAreRead(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t, func(d *PlanDraft) { d.Stop = true })
	var states []string
	f.other.during = func(context.Context) { states = append(states, f.state("shop-db-1")) }
	run := f.copied(t, plan)
	if run.State != store.BackupDone {
		t.Fatalf("the copy: %+v", run)
	}
	if !slices.Equal(states, []string{docker.StateExited}) {
		t.Errorf("while it copied, the database was %v", states)
	}
	if f.state("shop-db-1") != docker.StateRunning || f.state("off") != docker.StateExited || f.state("shop-web-1") != docker.StateRunning {
		t.Error("the containers are not as they were")
	}

	// Also when it fails, and when somebody cancels it.
	for _, how := range []string{"fails", "canceled"} {
		f.other.during = func(ctx context.Context) {
			if how == "fails" {
				f.other.fails(manifestName, 1, "dd: error writing '/x': No space left on device")
				return
			}
			runs, _ := f.Runs(context.Background())
			if runs[0].Progress == nil || runs[0].Progress.Phase != phaseStopped {
				t.Errorf("the progress is %+v", runs[0].Progress)
			}
			if err := f.Cancel(context.Background(), runs[0].ID, false); err != nil {
				t.Error(err)
			}
			<-ctx.Done()
		}
		run := f.copied(t, plan)
		if want := map[string]string{"fails": store.BackupFailed, "canceled": store.BackupCanceled}[how]; run.State != want {
			t.Errorf("%s: %+v", how, run)
		}
		if f.state("shop-db-1") != docker.StateRunning {
			t.Errorf("%s: the database stays stopped", how)
		}
		f.other.fails("", 0, "")
	}
}

func TestWhatAPanelThatStoppedLeft(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t, func(d *PlanDraft) { d.Stop = true })
	id := ""
	list, _ := f.engine.Containers(t.Context())
	for _, c := range list {
		if c.Name == "off" {
			id = c.ID
		}
	}
	left, err := f.db.AddBackupRun(t.Context(), store.BackupRun{
		Server: store.LocalServer, Action: "copy", Plan: plan.ID, Place: f.place, PlanName: "Every night", PlaceName: "Disk", Folder: plan.Folder, Stamp: "20261228T010000Z",
		Kind: kindVolumes, Origin: "person", State: store.BackupRunning, Kept: true, Stopped: []string{id},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.engine.Fail(docker.ErrUnavailable)
	f.restart()
	time.Sleep(20 * time.Millisecond)
	if run, _ := f.Run(t.Context(), left.ID); run.State != store.BackupFailed || run.Problem != problemInterrupted || len(run.Stopped) != 1 {
		t.Errorf("without Docker, the run is %+v", run)
	}
	f.engine.Fail(nil)
	f.notice()
	run := f.ended(t, left.ID)
	if run.State != store.BackupFailed || f.state("off") != docker.StateRunning {
		t.Errorf("the run is %+v, and its container %s", run, f.state("off"))
	}
}

func TestTheScheduleRunsWhatItMissed(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t, func(d *PlanDraft) {
		d.Enabled, d.Every, d.Hour, d.Minute, d.Zone = true, everyDay, 3, 30, "America/Mexico_City"
	})
	if want := time.Date(2026, 12, 28, 9, 30, 0, 0, time.UTC); !plan.Due.Equal(want) {
		t.Fatalf("it runs at %v, want %v", plan.Due, want)
	}
	count := func() int {
		runs, err := f.Runs(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return len(runs)
	}
	f.pass(3 * time.Hour)
	time.Sleep(20 * time.Millisecond)
	if count() != 0 {
		t.Fatal("it ran before its time")
	}
	// The panel was off for three days: it runs once.
	f.pass(72 * time.Hour)
	for range 400 {
		if count() > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	runs, _ := f.Runs(t.Context())
	if len(runs) != 1 || runs[0].Origin != "schedule" {
		t.Fatalf("the runs: %+v", runs)
	}
	f.ended(t, runs[0].ID)
	next, err := f.db.BackupPlan(t.Context(), store.LocalServer, plan.ID)
	if want := time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC); err != nil || !next.Due.Equal(want) {
		t.Errorf("then it runs at %v (%v), want %v", next.Due, err, want)
	}
	// Without a schedule it only runs by hand.
	off, err := f.SetPlan(t.Context(), plan.ID, f.draft(func(d *PlanDraft) { d.Every = everyDay }), true)
	if err != nil || !off.Due.IsZero() || off.Folder != plan.Folder {
		t.Errorf("a plan that is off: %+v %v", off, err)
	}
}

func TestNext(t *testing.T) {
	at := func(text string) time.Time {
		value, err := time.Parse(time.RFC3339, text)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, test := range []struct {
		plan        store.BackupPlan
		after, want string
	}{
		{store.BackupPlan{Every: everyHour, Minute: 15}, "2026-12-28T06:15:00Z", "2026-12-28T07:15:00Z"},
		{store.BackupPlan{Every: everyHour, Minute: 15}, "2026-12-28T06:14:59Z", "2026-12-28T06:15:00Z"},
		// This zone is half an hour apart.
		{store.BackupPlan{Every: everyHour, Minute: 15, Zone: "Asia/Kolkata"}, "2026-12-28T06:00:00Z", "2026-12-28T06:45:00Z"},
		{store.BackupPlan{Every: everyDay, Hour: 2, Minute: 30, Zone: "Europe/Madrid"}, "2026-12-28T01:30:00Z", "2026-12-29T01:30:00Z"},
		// On the 28th of March of 2027 the clock goes from 2 to 3.
		{store.BackupPlan{Every: everyDay, Hour: 2, Minute: 30, Zone: "Europe/Madrid"}, "2027-03-27T12:00:00Z", "2027-03-28T01:30:00Z"},
		{store.BackupPlan{Every: everyDay, Hour: 2, Minute: 30, Zone: "Europe/Madrid"}, "2027-03-28T12:00:00Z", "2027-03-29T00:30:00Z"},
		{store.BackupPlan{Every: everyWeek, Weekday: 0, Hour: 4}, "2026-12-28T06:00:00Z", "2027-01-03T04:00:00Z"},
		{store.BackupPlan{Every: everyWeek, Weekday: 1, Hour: 7}, "2026-12-28T06:00:00Z", "2026-12-28T07:00:00Z"},
		{store.BackupPlan{Every: everyMonth, Day: 31, Hour: 1}, "2027-01-31T01:00:00Z", "2027-02-28T01:00:00Z"},
		{store.BackupPlan{Every: everyMonth, Day: 1, Hour: 1}, "2026-12-28T06:00:00Z", "2027-01-01T01:00:00Z"},
	} {
		test.plan.Enabled = true
		if got := next(test.plan, at(test.after)); !got.Equal(at(test.want)) {
			t.Errorf("%s at %02d:%02d %s after %s: %v, want %s", test.plan.Every, test.plan.Hour, test.plan.Minute, test.plan.Zone, test.after, got, test.want)
		}
	}
}

func (f *fixture) restored(t *testing.T, id int64, request RestoreRequest) Run {
	t.Helper()
	f.pass(time.Minute)
	run, err := f.Restore(t.Context(), id, request)
	if err != nil {
		t.Fatal(err)
	}
	return f.ended(t, run.ID)
}

func TestRestoring(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t, func(d *PlanDraft) { d.Kind, d.Stack = kindStack, "shop" })
	run := f.copied(t, plan)
	if run.State != store.BackupDone || len(run.Content.Volumes) != 2 || !slices.Equal(run.Content.Stacks, []string{"shop"}) {
		t.Fatalf("the copy of the stack: %+v", run)
	}
	if strings.Contains(run.BackupRun.Content, "secret") {
		t.Error("the history has the variables of the stack")
	}
	if !strings.Contains(f.other.manifest(plan.Folder+"/"+run.Stamp), "PASSWORD=secret") {
		t.Error("the copy does not have the variables of the stack")
	}

	state := ""
	f.other.volumes["shop_data"], f.other.volumes["files"] = "something else", "something newer"
	f.other.during = func(context.Context) { state = f.state("shop-db-1") }
	back := f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "shop_data"}}, By: "ana"})
	if back.State != store.BackupDone || back.Size != int64(len("the data of shop_data")) || back.Kept || state != docker.StateExited || f.state("shop-db-1") != docker.StateRunning {
		t.Errorf("the restoration: %+v; the database was %s and is %s", back, state, f.state("shop-db-1"))
	}
	desk, worker := f.engine.Copiers[len(f.engine.Copiers)-2], f.engine.Copiers[len(f.engine.Copiers)-1]
	if desk.Spec.Write || desk.Spec.Folder != "/mnt/disk" || !worker.Spec.Write || worker.Spec.Volume != "shop_data" || worker.Spec.Network {
		t.Errorf("the containers of the restoration: %+v, %+v", desk.Spec, worker.Spec)
	}
	if f.other.has("shop_data") != "the data of shop_data" || f.other.has("files") != "something newer" {
		t.Errorf("the volumes have %q", f.other.volumes)
	}
	// The same volume can come back twice, with other names.
	back = f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "files", As: "files-old"}, {Volume: "shop_data", As: "data-old"}, {Volume: "files", As: "files-other"}}})
	if back.State != store.BackupDone || f.other.has("files-old") != "the data of files" || f.other.has("files-other") != "the data of files" || f.other.has("data-old") != "the data of shop_data" || f.other.has("files") != "something newer" {
		t.Errorf("with another name: %+v, %q", back, f.other.volumes)
	}
	volume := func(name string) *docker.Volume {
		list, _ := f.engine.Volumes(t.Context())
		for _, v := range list {
			if v.Name == name {
				return &v
			}
		}
		return nil
	}
	if v := volume("files-old"); v == nil || len(v.Labels) != 0 {
		t.Errorf("the volume with another name is %+v", v)
	}

	// The stack is gone, with its volume.
	refusedBy := func(what string, request RestoreRequest, code string) {
		t.Helper()
		_, err := f.Restore(t.Context(), run.ID, request)
		refusedWith(t, what, err, code)
	}
	refusedBy("a stack that exists", RestoreRequest{Stack: "shop"}, "stack.name_taken")
	refusedBy("a stack that the copy does not have", RestoreRequest{Stack: "blog"}, "stack.not_found")
	refusedBy("a volume that the copy does not have", RestoreRequest{Targets: []Target{{Volume: "alone"}}}, "volumes.not_found")
	refusedBy("the volume of the panel", RestoreRequest{Targets: []Target{{Volume: "files", As: "panel"}}, Access: true}, "backup.of_the_panel")
	refusedBy("a volume with access", RestoreRequest{Targets: []Target{{Volume: "files", As: "strong"}}}, "backup.needs_access")
	refusedBy("a volume of the host", RestoreRequest{Targets: []Target{{Volume: "files", As: "mounted"}}}, "backup.needs_access")
	refusedBy("twice the same", RestoreRequest{Targets: []Target{{Volume: "files"}, {Volume: "shop_data", As: "files"}}}, "volumes.repeated")
	refusedBy("a path", RestoreRequest{Targets: []Target{{Volume: "files", As: "../x"}}}, "volumes.invalid_format")
	refusedBy("nothing", RestoreRequest{}, "volumes.required")
	f.stacks.mu.Lock()
	text := f.stacks.texts["shop"]
	delete(f.stacks.texts, "shop")
	f.stacks.mu.Unlock()
	f.engine.Set(func(e *dockertest.Fake) { e.StoredVolumes = e.StoredVolumes[1:] })
	back = f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "shop_data"}}, Stack: "shop", By: "ana"})
	if back.State != store.BackupDone || len(f.stacks.deployed) != 1 {
		t.Fatalf("the stack again: %+v", back)
	}
	request := f.stacks.deployed[0]
	if !request.New || request.File != text.File || request.Variables != text.Variables || request.By != "ana" || f.stacks.access[0] {
		t.Errorf("the panel deployed %+v with access %v", request, f.stacks.access)
	}
	if v := volume("shop_data"); v == nil || v.Labels["com.docker.compose.project"] != "shop" {
		t.Errorf("the volume of the stack is %+v", v)
	}
	f.stacks.refuse = spec.Forbidden("container.host_access", "privileged")
	if back = f.restored(t, run.ID, RestoreRequest{Stack: "shop"}); back.State != store.BackupFailed || back.Problem != problemStackAccess || !strings.Contains(back.Detail, "privileged") {
		t.Errorf("a stack that cannot be deployed: %+v", back)
	}
}

func TestARestorationThatEndsInTheMiddle(t *testing.T) {
	f := newFixture(t)
	run := f.copied(t, f.plan(t, func(d *PlanDraft) { d.Volumes = []string{"files", "shop_data"} }))

	// Before it writes anything, the applications go on.
	name := run.Folder + "/" + run.Stamp
	text, archive := f.other.manifest(name), string(f.other.files[name+"/"+archiveName])
	f.other.put(name+"/"+manifestName, strings.Replace(text, "shop_data", "shop_evil", 1))
	back := f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "files"}}})
	if back.State != store.BackupFailed || back.Problem != problemChanged || back.Content.Incomplete || f.state("shop-web-1") != docker.StateRunning {
		t.Errorf("a copy that somebody changed: %+v", back)
	}
	f.other.mu.Lock()
	delete(f.other.files, name+"/"+manifestName)
	f.other.mu.Unlock()
	if back = f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "files"}}}); back.Problem != problemGone {
		t.Errorf("a copy that is gone: %+v", back)
	}

	// The archive has the volumes by their order, and one of them is another one.
	evil := f.copied(t, f.plan(t, func(d *PlanDraft) { d.Name, d.Volumes = "Evil", []string{"alone", "files"} }))
	f.other.put(name+"/"+manifestName, text)
	f.other.put(name+"/"+archiveName, string(f.other.files[evil.Folder+"/"+evil.Stamp+"/"+archiveName]))
	back = f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "files"}, {Volume: "shop_data"}}})
	if back.State != store.BackupFailed || back.Problem != problemChanged || !back.Content.Incomplete {
		t.Errorf("a restoration that ended in the middle: %+v", back)
	}
	if f.state("shop-web-1") != docker.StateExited || f.state("shop-db-1") != docker.StateExited {
		t.Error("the applications of a volume that is not complete run")
	}

	// What is not complete is not copied, and the volume that came back is.
	f.other.put(name+"/"+archiveName, archive)
	good, bad := f.plan(t, func(d *PlanDraft) { d.Name, d.Volumes = "Good", []string{"files"} }), f.plan(t, func(d *PlanDraft) { d.Name = "Bad" })
	if run := f.copied(t, good); run.State != store.BackupDone {
		t.Errorf("the copy of the volume that came back: %+v", run)
	}
	if run := f.copied(t, bad); run.State != store.BackupFailed || run.Problem != problemHalf || run.Detail != "shop_data" || run.Kept {
		t.Errorf("the copy of the one that did not: %+v", run)
	}
	if again := f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "shop_data"}}}); again.State != store.BackupDone || again.Content.Incomplete {
		t.Errorf("restoring it again: %+v", again)
	}
	if run := f.copied(t, bad); run.State != store.BackupDone {
		t.Errorf("the copy after that: %+v", run)
	}

	// An archive that is cut is not good either.
	f.other.put(name+"/"+archiveName, archive[:100])
	back = f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "files"}}})
	if back.State != store.BackupFailed || !back.Content.Incomplete {
		t.Errorf("an archive that is cut: %+v", back)
	}
	if run := f.copied(t, good); run.Problem != problemHalf {
		t.Errorf("the copy of a volume with a part of another: %+v", run)
	}
	// Who deletes that restoration says that the volume is good.
	if err := f.Forget(t.Context(), back.ID, false); err != nil {
		t.Fatal(err)
	}
	if run := f.copied(t, good); run.State != store.BackupDone {
		t.Errorf("the copy after deleting the restoration: %+v", run)
	}
}

// Whoever writes in a volume can make rsync read any file of its container.
func TestTheContainerOfAVolumeHasNothingElse(t *testing.T) {
	f := newFixture(t)
	name, _, err := f.Places.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	ssh, err := f.SavePlace(t.Context(), 0, PlaceDraft{Name: "SSH", Kind: KindSSH, Address: "backup.example.com", Port: 22, Username: "ana", Path: "/backups", Key: name, Fingerprint: remote.Fingerprint(hostKey)})
	if err != nil {
		t.Fatal(err)
	}
	service, err := f.SavePlace(t.Context(), 0, PlaceDraft{Name: "Service", Kind: KindRsync, Address: "nas.example.com", Port: 873, Username: "ana", Area: "copies", Secret: "the password"})
	if err != nil {
		t.Fatal(err)
	}
	key, err := f.Places.open(t.Context(), ssh.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan := f.plan(t, func(d *PlanDraft) {
		d.Volumes, d.Places, d.Stop = []string{"alone", "files", "shop_data"}, []int64{f.place, ssh.ID, service.ID}, true
	})
	runs, err := f.Start(t.Context(), plan.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		if run := f.ended(t, run.ID); run.State != store.BackupDone {
			t.Fatalf("the copy in %s: %+v", run.PlaceName, run)
		}
	}
	workers := 0
	for _, c := range f.engine.Copiers {
		if !c.Closed {
			t.Errorf("a container stayed: %+v", c.Spec)
		}
		if c.Spec.Folder != "" && c.Spec.Network {
			t.Errorf("the container with the folder reaches the network: %+v", c.Spec)
		}
		for _, command := range c.Commands {
			for _, text := range []string{"the password", strings.TrimSpace(key.secret)} {
				if strings.Contains(strings.Join(command, " "), text) {
					t.Errorf("a secret is in the command %v", command)
				}
			}
		}
		if c.Spec.Volume == "" {
			continue
		}
		workers++
		if c.Spec.Folder != "" || c.Spec.Write || c.Spec.Network || len(c.Files) != 0 {
			t.Errorf("the container of a volume: %+v with %v", c.Spec, slices.Collect(maps.Keys(c.Files)))
		}
	}
	if workers != 9 {
		t.Errorf("%d containers of the volumes", workers)
	}
}

func TestAnotherServerWaitsForAPerson(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t, func(d *PlanDraft) { d.Mode, d.Enabled, d.Every = modeMirror, true, everyHour })
	run := f.copied(t, plan)
	if run.State != store.BackupDone {
		t.Fatalf("the copy: %+v", run)
	}
	if moved, err := f.Moved(t.Context()); moved || err != nil {
		t.Errorf("the same server moved: %v, %v", moved, err)
	}
	// Somebody brings the panel back in a new server.
	f.engine.Set(func(e *dockertest.Fake) { e.InfoValue.ID = "two" })
	if moved, err := f.Moved(t.Context()); !moved || err != nil {
		t.Errorf("another server did not move: %v, %v", moved, err)
	}
	_, err := f.Start(t.Context(), plan.ID, "", true)
	refusedWith(t, "a copy of another server", err, "backup.moved")
	f.pass(3 * time.Hour)
	time.Sleep(50 * time.Millisecond)
	if runs, _ := f.Runs(t.Context()); len(runs) != 1 {
		t.Fatalf("the schedule ran in another server: %+v", runs)
	}
	// What it is for is to bring the data back.
	if back := f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "shop_data"}}}); back.State != store.BackupDone {
		t.Errorf("the restoration: %+v", back)
	}
	if err := f.Confirm(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 400 {
		if runs, _ := f.Runs(t.Context()); len(runs) == 3 {
			f.ended(t, runs[0].ID)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("the schedule did not go on")
}

func TestACopyOfOtherVolumesDeletesNothing(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t, func(d *PlanDraft) { d.Kind, d.Stack, d.Mode = kindStack, "shop", modeMirror })
	first := f.copied(t, plan)
	if first.State != store.BackupDone {
		t.Fatalf("the copy: %+v", first)
	}
	f.engine.Set(func(e *dockertest.Fake) { e.StoredVolumes = e.StoredVolumes[2:] })
	run := f.copied(t, plan)
	if run.State != store.BackupFailed || run.Problem != problemReplaced || run.Kept {
		t.Errorf("a copy without the volumes of the last one: %+v", run)
	}
	if text := f.other.manifest(plan.Folder + "/" + latest); !strings.Contains(text, "shop_data") {
		t.Errorf("the place has %q", text)
	}
	if first, _ = f.Run(t.Context(), first.ID); !first.Kept {
		t.Error("the history lost the good copy")
	}
	// Without that copy, there is nothing to lose.
	if err := f.Forget(t.Context(), first.ID, true); err != nil {
		t.Fatal(err)
	}
	if run := f.copied(t, plan); run.State != store.BackupDone {
		t.Errorf("the copy after deleting the old one: %+v", run)
	}
}

func TestTheProgressOfTheWhole(t *testing.T) {
	var got []string
	whole := newMeter([]int64{99, 299, 0}, func(done int64, percent int) { got = append(got, fmt.Sprint(done, " ", percent)) })
	first := whole.part(99)
	first(10, 50)
	first(20, 100)
	second := whole.part(299)
	second(0, -1)
	second(30, 100)
	whole.part(0)(1, 100)
	if want := []string{"10 12", "20 24", "20 -1", "50 99", "51 100"}; !slices.Equal(got, want) {
		t.Errorf("it went %q, want %q", got, want)
	}
}

func TestOnlyWhoHasAccessCopiesWhatHasIt(t *testing.T) {
	f := newFixture(t)
	try := func(what, code string, change func(d *PlanDraft)) {
		t.Helper()
		_, err := f.SetPlan(t.Context(), 0, f.draft(change), false)
		refusedWith(t, what, err, code)
	}
	try("a volume with access", "backup.needs_access", func(d *PlanDraft) { d.Volumes = []string{"alone", "strong"} })
	try("a path of the server", "backup.needs_access", func(d *PlanDraft) { d.Volumes = []string{"mounted"} })
	try("the whole server", "backup.needs_access", func(d *PlanDraft) { d.Kind = kindServer })
	try("the panel", "backup.needs_access", func(d *PlanDraft) { d.Kind = kindPanel })
	try("the volume of the panel", "volumes.not_allowed", func(d *PlanDraft) { d.Volumes = []string{"panel"} })
	try("the one of the proxy", "volumes.not_allowed", func(d *PlanDraft) { d.Volumes = []string{docker.ProxyName} })

	plan := f.plan(t, func(d *PlanDraft) { d.Volumes = []string{"alone", "strong"} })
	if !plan.HostAccess {
		t.Fatal("the plan does not say that it needs access")
	}
	_, err := f.SetPlan(t.Context(), plan.ID, f.draft(), false)
	refusedWith(t, "changing it", err, "backup.needs_access")
	_, err = f.Start(t.Context(), plan.ID, "", false)
	refusedWith(t, "running it", err, "backup.needs_access")
	refusedWith(t, "deleting it", f.DeletePlan(t.Context(), plan.ID, false), "backup.needs_access")
	run := f.copied(t, plan)
	if run.State != store.BackupDone || !run.HostAccess {
		t.Fatalf("the copy: %+v", run)
	}
	_, err = f.Restore(t.Context(), run.ID, RestoreRequest{Targets: []Target{{Volume: "strong", As: "mine"}}})
	refusedWith(t, "reading it with another name", err, "backup.needs_access")
	refusedWith(t, "deleting the copy", f.Forget(t.Context(), run.ID, false), "backup.needs_access")
	if back := f.restored(t, run.ID, RestoreRequest{Targets: []Target{{Volume: "alone"}}}); back.State != store.BackupDone {
		t.Errorf("the volume without access: %+v", back)
	}

	// A volume gets access after an operator wrote the plan.
	mine, err := f.SetPlan(t.Context(), 0, f.draft(func(d *PlanDraft) { d.Name, d.Volumes = "Mine", []string{"alone"} }), false)
	if err != nil || mine.HostAccess {
		t.Fatalf("the plan of an operator: %+v %v", mine, err)
	}
	f.engine.Add(docker.Container{Name: "new", HostAccess: []string{docker.HostPrivileged}, Spec: uses("alone")})
	if run := f.copied(t, mine); run.State != store.BackupFailed || run.Problem != problemAccess || run.Detail != "alone" {
		t.Errorf("the copy of a volume that got access: %+v", run)
	}
}

func TestTheWholeServerAndThePanel(t *testing.T) {
	f := newFixture(t)
	run := f.copied(t, f.plan(t, func(d *PlanDraft) { d.Kind = kindServer }))
	var names []string
	for _, v := range run.Content.Volumes {
		names = append(names, v.Name)
	}
	if run.State != store.BackupDone || !slices.Equal(names, []string{"shop_data", "files", "alone", "strong", "mounted"}) || !slices.Equal(run.Content.Stacks, []string{"shop"}) {
		t.Errorf("the copy of the server: %+v with %v", run, names)
	}

	uploaded := path.Join(f.dir, "code", "1")
	if err := errors.Join(os.MkdirAll(uploaded, 0o700), os.WriteFile(path.Join(uploaded, "abc.tar.gz"), []byte("the code"), 0o600), os.Symlink("/etc/hosts", path.Join(uploaded, "link"))); err != nil {
		t.Fatal(err)
	}
	run = f.copied(t, f.plan(t, func(d *PlanDraft) { d.Name, d.Kind = "Panel", kindPanel }))
	if run.State != store.BackupDone || !run.Content.Panel {
		t.Fatalf("the copy of the panel: %+v", run)
	}
	files := inside(t, f.other.files[run.Folder+"/"+run.Stamp+"/"+archiveName])
	if !strings.HasPrefix(files["panel/opendeploy.db"], "SQLite format 3") || files["panel/secret.key"] == "" {
		t.Error("the copy does not have the database and the key of the panel")
	}
	if _, link := files["panel/code/1/link"]; link || files["panel/code/1/abc.tar.gz"] != "the code" {
		t.Error("the copy does not have the uploaded code, or has more than that")
	}
	if _, found := files["panel/tls/cert.pem"]; found {
		t.Error("the copy has a file that does not exist")
	}
	if left, _ := filepath.Glob(filepath.Join(f.dir, "backup-*")); len(left) != 0 {
		t.Errorf("the panel left %v", left)
	}
	_, err := f.Restore(t.Context(), run.ID, RestoreRequest{Targets: []Target{{Volume: "panel"}}, Access: true})
	refusedWith(t, "restoring the panel", err, "backup.by_hand")
}

func TestSearching(t *testing.T) {
	f := newFixture(t)
	plan := f.plan(t)
	run := f.copied(t, plan)
	if n, err := f.Search(t.Context(), f.place); err != nil || n != 0 {
		t.Errorf("the panel knows every copy, and found %d: %v", n, err)
	}
	lost := `{"version":1,"name":"Old","kind":"volumes","server":"gone","created":"2026-01-02T03:04:05Z","size":7,"volumes":[{"name":"old","labels":{"evil":"1"}}],"stacks":[{"name":"evil","file":"services: {}"}]}`
	at := "/20260102T030405Z/"
	f.other.put("old-abcd2345"+at+manifestName, lost)
	f.other.put("old-abcd2345"+at+"volumes/old/data", "what v1.0.0 copied")
	f.other.put(".."+at+manifestName, lost)
	f.other.put("bad-abcd2345"+at+manifestName, strings.Replace(lost, `"old"`, `"../../etc"`, 1))
	f.other.put("new-abcd2345"+at+manifestName, strings.Replace(lost, `"version":1`, `"version":3`, 1))
	f.other.put("other-abcd2345"+at+manifestName, "hello")
	if n, err := f.Search(t.Context(), f.place); err != nil || n != 1 {
		t.Fatalf("the panel found %d: %v", n, err)
	}
	if n, _ := f.Search(t.Context(), f.place); n != 0 {
		t.Errorf("the second time, the panel found %d", n)
	}
	runs, _ := f.Runs(t.Context())
	old := runs[len(runs)-1]
	if len(runs) != 2 || runs[0].ID != run.ID || old.PlanName != "Old" || old.Origin != "search" || !old.HostAccess || old.Size != 7 || len(old.Content.Volumes[0].Labels) != 0 {
		t.Fatalf("the history: %+v", runs)
	}
	_, err := f.Restore(t.Context(), old.ID, RestoreRequest{Targets: []Target{{Volume: "old"}}})
	refusedWith(t, "restoring what somebody found", err, "backup.needs_access")
	if back := f.restored(t, old.ID, RestoreRequest{Targets: []Target{{Volume: "old"}}, Access: true}); back.State != store.BackupDone {
		t.Errorf("an administrator restores it: %+v", back)
	}
	// It is of v1.0.0, which did not have archives.
	if got := f.other.has("old"); got != "what v1.0.0 copied" {
		t.Errorf("the volume has %q", got)
	}
	// The place can have a stack that wants the server.
	for _, access := range []bool{false, true} {
		back := f.restored(t, old.ID, RestoreRequest{Stack: "evil", Access: true, StackAccess: access})
		if got := f.stacks.access[len(f.stacks.access)-1]; back.State != store.BackupDone || got != access {
			t.Errorf("the stack with access %v had %v: %+v", access, got, back)
		}
	}
}

func TestAPlanHasToMakeSense(t *testing.T) {
	f := newFixture(t)
	other, err := f.db.CreateServer(t.Context(), store.Server{Name: "Other", Address: "192.0.2.1", Port: 22, Username: "root", HostKey: hostKey})
	if err != nil {
		t.Fatal(err)
	}
	far, err := f.db.SetBackupPlace(t.Context(), store.BackupPlace{Name: "Far", Kind: KindFolder, Server: other.ID, Path: "/x"})
	if err != nil {
		t.Fatal(err)
	}
	for want, change := range map[string]func(d *PlanDraft){
		"name.invalid_format":     func(d *PlanDraft) { d.Name = " " },
		"kind.not_allowed":        func(d *PlanDraft) { d.Kind = "x" },
		"stack.required":          func(d *PlanDraft) { d.Kind = kindStack },
		"stack.not_found":         func(d *PlanDraft) { d.Kind, d.Stack = kindStack, "nothing" },
		"volumes.required":        func(d *PlanDraft) { d.Volumes = nil },
		"volumes.not_found":       func(d *PlanDraft) { d.Volumes = []string{"nothing"} },
		"places.required":         func(d *PlanDraft) { d.Places = nil },
		"places.not_found":        func(d *PlanDraft) { d.Places = []int64{far.ID} },
		"mode.not_allowed":        func(d *PlanDraft) { d.Mode = "" },
		"keep.too_small":          func(d *PlanDraft) { d.Keep = 0 },
		"every.not_allowed":       func(d *PlanDraft) { d.Every = "year" },
		"hour.too_large":          func(d *PlanDraft) { d.Hour = 24 },
		"zone.invalid_format":     func(d *PlanDraft) { d.Zone = "../../etc/passwd" },
		"exclude.invalid_format":  func(d *PlanDraft) { d.Exclude = []string{"+ x"} },
		"schedule.invalid_format": func(d *PlanDraft) { d.Schedule = "0 25 * * *" },
		"schedule.required":       func(d *PlanDraft) { d.Every = everyCron },
	} {
		_, err := f.SetPlan(t.Context(), 0, f.draft(change), true)
		refusedWith(t, want, err, want)
	}
	plan := f.plan(t)
	_, err = f.SetPlan(t.Context(), 0, f.draft(func(d *PlanDraft) { d.Name = "every NIGHT" }), true)
	refusedWith(t, "the same name", err, "backup.name")
	_, err = f.SetPlan(t.Context(), 99, f.draft(), true)
	refusedWith(t, "a plan that does not exist", err, "backup.not_found")
	refusedWith(t, "deleting a place in use", f.Places.Delete(t.Context(), f.place), "backup.place_used")
	if err := f.DeletePlan(t.Context(), plan.ID, true); err != nil {
		t.Error(err)
	}
	if err := f.Places.Delete(t.Context(), f.place); err != nil {
		t.Error(err)
	}
}

func TestOneAtATime(t *testing.T) {
	f := newFixture(t)
	one, two := f.plan(t), f.plan(t, func(d *PlanDraft) { d.Name = "Two" })
	working, release := make(chan struct{}, 4), make(chan struct{})
	f.other.during = func(context.Context) {
		working <- struct{}{}
		<-release
	}
	first, err := f.Start(t.Context(), one.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	<-working
	_, err = f.Start(t.Context(), one.ID, "", true)
	refusedWith(t, "the same one twice", err, "backup.running")
	second, err := f.Start(t.Context(), two.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Search(t.Context(), f.place)
	refusedWith(t, "looking for copies", err, "backup.busy")
	refusedWith(t, "deleting a plan that waits", f.DeletePlan(t.Context(), two.ID, true), "backup.running")
	if run, _ := f.Run(t.Context(), second[0].ID); run.State != store.BackupWaiting {
		t.Errorf("the second one is %s", run.State)
	}
	if err := f.Cancel(t.Context(), second[0].ID, false); err != nil {
		t.Error(err)
	}
	close(release)
	if run := f.ended(t, first[0].ID); run.State != store.BackupDone {
		t.Errorf("the first one: %+v", run)
	}
	if run := f.ended(t, second[0].ID); run.State != store.BackupCanceled || run.Kept {
		t.Errorf("the one that waited: %+v", run)
	}
	refusedWith(t, "canceling what ended", f.Cancel(t.Context(), first[0].ID, false), "backup.ended")
}
