package backups

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func TestAPlaceOfSSH(t *testing.T) {
	f := newFixture(t)
	key, line, err := f.Places.NewKey()
	if err != nil || !strings.HasPrefix(line, "restrict ssh-ed25519 ") {
		t.Fatalf("the line of the key is %q: %v", line, err)
	}
	draft := PlaceDraft{Name: "NAS", Kind: KindSSH, Address: "NAS.example.com", Username: "ana", Path: "/backups"}
	_, err = f.Check(t.Context(), 0, draft)
	refusedWith(t, "without a key", err, "key.required")
	draft.Key = "nothing"
	_, err = f.Check(t.Context(), 0, draft)
	refusedWith(t, "with a key that is gone", err, "backup.key_gone")

	draft.Key = key
	found, err := f.Check(t.Context(), 0, draft)
	if err != nil || found.Fingerprint != remote.Fingerprint(hostKey) || found.Owners != ownersReal {
		t.Fatalf("the test of the place: %+v %v", found, err)
	}
	c := f.engine.Copiers[len(f.engine.Copiers)-1]
	config := string(c.Files[sshConfig])
	for _, want := range []string{"HostName nas.example.com\n", "Port 22\n", "User ana\n", "StrictHostKeyChecking accept-new\n", "PasswordAuthentication no\n"} {
		if !strings.Contains(config, want) {
			t.Errorf("the configuration of SSH does not have %q:\n%s", want, config)
		}
	}
	if !c.Closed || !c.Spec.Network || c.Spec.Folder != "" || c.Spec.Volume != "" {
		t.Errorf("the container of the test: %+v", c.Spec)
	}
	// Only the agent of SSH receives the key.
	for i, command := range c.Commands {
		if agent := slices.Contains(command, "ssh-add"); agent != strings.Contains(c.Inputs[i], "PRIVATE KEY") {
			t.Errorf("the command %v does not read what it should", command)
		}
	}
	_, err = f.SavePlace(t.Context(), 0, draft)
	refusedWith(t, "without looking at the fingerprint", err, "backup.fingerprint")
	draft.Fingerprint = found.Fingerprint
	place, err := f.SavePlace(t.Context(), 0, draft)
	if err != nil {
		t.Fatal(err)
	}
	if place.Public != line || place.HostKey != hostKey || place.Port != 22 || bytes.Contains(place.Secret, []byte("PRIVATE")) || Owners(place) != ownersReal || Fingerprint(place) != found.Fingerprint {
		t.Errorf("the place: %+v", place)
	}
	_, err = f.SavePlace(t.Context(), 0, draft)
	refusedWith(t, "with the key of another place", err, "backup.key_gone")

	// A copy goes only to that server.
	run := f.copied(t, f.plan(t, func(d *PlanDraft) { d.Places, d.Compress = []int64{place.ID}, true }))
	if run.State != store.BackupDone {
		t.Fatalf("the copy: %+v", run)
	}
	c = f.engine.Copiers[len(f.engine.Copiers)-1]
	if got := string(c.Files[sshHosts]); got != "place "+hostKey+"\n" || !strings.Contains(string(c.Files[sshConfig]), "StrictHostKeyChecking yes\n") {
		t.Errorf("the copy trusts %q", got)
	}
	line = strings.Join(f.other.sent[0], "|")
	for _, want := range []string{"|-s|-e|ssh -F /job/ssh/config|", "|-z|", "|place:/backups/" + run.Folder + "/" + run.Stamp + "/volumes/shop_data/"} {
		if !strings.Contains(line, want) {
			t.Errorf("the copy runs %q, without %q", line, want)
		}
	}

	// The kind and the folder stay, because the copies are there.
	changed, err := f.SavePlace(t.Context(), place.ID, PlaceDraft{Name: "Other", Kind: KindFolder, Address: "10.0.0.2", Port: 2222, Username: "eva", Path: "/x", Fingerprint: found.Fingerprint})
	if err != nil || changed.Kind != KindSSH || changed.Path != "/backups" || changed.Address != "10.0.0.2" || changed.Username != "eva" || changed.Public != place.Public {
		t.Errorf("the place after a change: %+v %v", changed, err)
	}
}

func TestAPlaceHasToMakeSense(t *testing.T) {
	f := newFixture(t)
	for want, draft := range map[string]PlaceDraft{
		"name.invalid_format":     {Kind: KindFolder, Server: 1, Path: "/x"},
		"kind.not_allowed":        {Name: "a", Kind: "ftp"},
		"server.required":         {Name: "a", Kind: KindFolder, Path: "/x"},
		"server.not_found":        {Name: "a", Kind: KindFolder, Server: 9, Path: "/x"},
		"path.invalid_format":     {Name: "a", Kind: KindFolder, Server: 1, Path: "/"},
		"address.invalid_format":  {Name: "a", Kind: KindSSH, Address: "a b\nProxyCommand x", Username: "x"},
		"username.invalid_format": {Name: "a", Kind: KindSSH, Address: "a", Username: "x\nProxyCommand y"},
		"area.invalid_format":     {Name: "a", Kind: KindRsync, Address: "a", Area: "x/../y"},
		"secret.required":         {Name: "a", Kind: KindRsync, Address: "a", Area: "x", Username: "ana"},
		"secret.invalid_format":   {Name: "a", Kind: KindRsync, Address: "a", Area: "x", Username: "ana", Secret: "a\nb"},
		"backup.place_name":       {Name: "disk", Kind: KindFolder, Server: 1, Path: "/x"},
	} {
		_, err := f.SavePlace(t.Context(), 0, draft)
		refusedWith(t, want, err, want)
	}
	for _, path := range []string{"relative", "/a/../b", "/a*", "/a\nb", "~", "-x", "/a b'c"} {
		_, err := f.SavePlace(t.Context(), 0, PlaceDraft{Name: "a", Kind: KindFolder, Server: 1, Path: path})
		refusedWith(t, path, err, "path.invalid_format")
	}
	for _, address := range []string{"s3.example.com", "https://s3.example.com/x", "ftp://a", "https://a@b"} {
		_, err := f.SavePlace(t.Context(), 0, PlaceDraft{Name: "a", Kind: KindS3, Address: address, Area: "bucket", Username: "x", Secret: "y"})
		refusedWith(t, address, err, "address.invalid_format")
	}
}

func TestThePasswordIsOnlyForItsAddress(t *testing.T) {
	f := newFixture(t)
	draft := PlaceDraft{Name: "NAS", Kind: KindRsync, Address: "2001:db8::1", Area: "copies", Username: "ana", Secret: "hidden"}
	place, err := f.SavePlace(t.Context(), 0, draft)
	if err != nil {
		t.Fatal(err)
	}
	c := f.engine.Copiers[len(f.engine.Copiers)-1]
	if len(c.Inputs) == 0 || slices.ContainsFunc(c.Inputs, func(text string) bool { return text != "hidden\n" }) {
		t.Errorf("rsync reads %q", c.Inputs)
	}
	line := strings.Join(c.Commands[0], " ")
	if !strings.Contains(line, "--password-file=-") || !strings.Contains(line, "rsync://ana@[2001:db8::1]:873/copies/opendeploy-test-") || strings.Contains(line, "hidden") {
		t.Errorf("the test runs %q", line)
	}
	draft.Secret, draft.Name = "", "Other"
	if _, err := f.SavePlace(t.Context(), place.ID, draft); err != nil {
		t.Errorf("another name: %v", err)
	}
	for _, change := range []func(d *PlaceDraft){
		func(d *PlaceDraft) { d.Address = "evil.example.com" }, func(d *PlaceDraft) { d.Port = 874 }, func(d *PlaceDraft) { d.Username = "eva" },
	} {
		other := draft
		change(&other)
		_, err := f.Check(t.Context(), place.ID, other)
		refusedWith(t, "another address without the password", err, "secret.required")
	}

	// A folder that belongs to another server.
	if _, err := f.SavePlace(t.Context(), place.ID, PlaceDraft{Name: "x", Server: store.LocalServer, Address: draft.Address, Username: "ana"}); err != nil {
		t.Errorf("only for this server: %v", err)
	}
}

func TestWhatAPlaceKeeps(t *testing.T) {
	f := newFixture(t)
	var tried []string
	run := f.other.run
	f.engine.Set(func(e *dockertest.Fake) {
		e.CopierOwner = 1000
		e.CopierRun = func(ctx context.Context, c *dockertest.Copier, command []string) ([]string, int, string) {
			line := strings.Join(command, " ")
			if strings.Contains(line, "-aHAX") {
				return nil, 23, "rsync: ACLs are not supported on this server"
			}
			tried = append(tried, line)
			return run(ctx, c, command)
		}
	})
	draft := PlaceDraft{Name: "NAS", Kind: KindRsync, Address: "nas", Area: "copies"}
	place, err := f.SavePlace(t.Context(), 0, draft)
	if err != nil || Owners(place) != ownersLost || place.Keeps != "lost xattr" {
		t.Errorf("a place that forgets the owners: %+v %v", place, err)
	}
	if got := keepOptions(place.Keeps); !slices.Equal(got, []string{"-aHX", "--numeric-ids"}) {
		t.Errorf("its options are %v", got)
	}
	if got := keepOptions("saved acl xattr"); !slices.Equal(got, []string{"-aHAX", "--numeric-ids", "-M--fake-super"}) {
		t.Errorf("the options of the owners in another file are %v", got)
	}
	if len(tried) == 0 {
		t.Error("the test tried nothing")
	}
}

func TestExplainRsync(t *testing.T) {
	for _, test := range []struct {
		code       int
		said, want string
	}{
		{0, "", ""},
		{255, "Host key verification failed.\nrsync: connection unexpectedly closed", problemFingerprint},
		{255, "ana@nas: Permission denied (publickey).", problemDenied},
		{5, "@ERROR: auth failed on module copies", problemDenied},
		{5, "@ERROR: Unknown module 'x'", problemNoModule},
		{10, "rsync: [sender] failed to connect to nas (10.0.0.1): Connection refused (111)", problemUnreachable},
		{255, "ssh: Could not resolve hostname nas: Name does not resolve", problemUnreachable},
		{255, "Timeout, server nas not responding.\r\nrsync: connection unexpectedly closed (167 bytes received so far) [sender]", problemUnreachable},
		{127, "bash: line 1: rsync: command not found", problemNoRsync},
		{11, `rsync: [receiver] write failed on "/x": No space left on device (28)`, problemFull},
		{11, `rsync: [Receiver] mkdir "/x/y" failed: Permission denied (13)`, problemReadOnly},
		{11, `rsync: [Receiver] mkdir "/x/y" failed: Read-only file system (30)`, problemReadOnly},
		{11, `rsync: [Receiver] mkdir "/x/y" failed: No such file or directory (2)`, problemNoFolder},
		{23, `rsync: [sender] send_files failed to open "/volume/a": Permission denied (13)`, problemPartial},
		{12, "", problemOther},
	} {
		got := ""
		if known := problemOf(explainRsync(test.code, test.said, false)); known != nil {
			got = known.Code
		}
		if got != test.want {
			t.Errorf("%d %q is %q, want %q", test.code, test.said, got, test.want)
		}
		if got != "" && !slices.Contains(Problems, got) {
			t.Errorf("%q is not in the list", got)
		}
	}
	// What ssh says of the key of the place is not the problem.
	noise := "Warning: Permanently added 'place' (ED25519) to the list of known hosts.\r\nConnection to nas closed by remote host.\r\nrsync error: unexplained error (code 255) at io.c(232)"
	if known := problemOf(explainRsync(255, noise, false)); known == nil || known.Detail != "Connection to nas closed by remote host." {
		t.Errorf("a connection that ends: %v", known)
	}
	// A volume in use loses files while rsync reads it. A copy does not.
	vanished := "rsync warning: some files vanished before they could be transferred"
	if err := explainRsync(24, vanished, true); err != nil {
		t.Errorf("a file that is gone in a volume: %v", err)
	}
	if known := problemOf(explainRsync(24, vanished, false)); known == nil || known.Code != problemPartial {
		t.Errorf("a file that is gone in a copy: %v", known)
	}
}

// storage is a server that speaks S3, with the files of one bucket.
type storage struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (s *storage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/bucket/")
	switch {
	case r.Method == http.MethodPut:
		s.files[key], _ = io.ReadAll(r.Body)
	case r.Method == http.MethodDelete:
		delete(s.files, key)
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Query().Get("list-type") == "2":
		type object struct {
			Key  string
			Size int
		}
		var out struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []object
		}
		for name, content := range s.files {
			if strings.HasPrefix(name, r.URL.Query().Get("prefix")) {
				out.Contents = append(out.Contents, object{name, len(content)})
			}
		}
		_ = xml.NewEncoder(w).Encode(out)
	default:
		content, found := s.files[key]
		if !found {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<Error><Code>NoSuchKey</Code></Error>")
			return
		}
		_, _ = w.Write(content)
	}
}

func (s *storage) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for name := range s.files {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func TestAStorageOfS3(t *testing.T) {
	f := newFixture(t)
	s := &storage{files: map[string][]byte{"apps/mine.txt": []byte("x")}}
	server := httptest.NewServer(s)
	defer server.Close()
	place, err := f.SavePlace(t.Context(), 0, PlaceDraft{Name: "Bucket", Kind: KindS3, Address: server.URL, Area: "bucket", Username: "key", Secret: "hidden", Path: "/apps/"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.engine.Copiers) != 1 || !slices.Equal(s.names(), []string{"apps/mine.txt"}) {
		t.Errorf("the test of the place left %v and %d containers", s.names(), len(f.engine.Copiers))
	}
	// What the volume has, in the container of the copy.
	open := f.other.run
	f.engine.Set(func(e *dockertest.Fake) {
		e.CopierRun = open
		e.Sizes = map[string]int64{"shop_data": 2048}
	})
	plan := f.plan(t, func(d *PlanDraft) { d.Places, d.Stop = []int64{place.ID}, true })
	first, second, third := f.copied(t, plan), f.copied(t, plan), f.copied(t, plan)
	if third.State != store.BackupDone || third.Size == 0 || f.state("shop-db-1") != "running" {
		t.Fatalf("the copy: %+v", third)
	}
	want := []string{"apps/mine.txt"}
	for _, run := range []Run{second, third} {
		want = append(want, "apps/"+run.Folder+"/"+run.Stamp+"/"+manifestName, "apps/"+run.Folder+"/"+run.Stamp+"/volumes/shop_data.tar.gz")
	}
	slices.Sort(want)
	if got := s.names(); !slices.Equal(got, want) {
		t.Errorf("the bucket has %v, want %v", got, want)
	}
	if old, _ := f.Run(t.Context(), first.ID); old.Kept {
		t.Error("the first one is not there anymore")
	}

	back := f.restored(t, third.ID, RestoreRequest{Targets: []Target{{Volume: "shop_data", As: "again"}}})
	if back.State != store.BackupDone {
		t.Fatalf("the restoration: %+v", back)
	}
	c := f.engine.Copiers[len(f.engine.Copiers)-1]
	content, found := c.Extracted[docker.CopierVolume]
	if !found || c.Spec.Network || c.Spec.Volume != "again" {
		t.Errorf("the container of the restoration: %+v", c)
	}
	if _, err := tar.NewReader(bytes.NewReader(content)).Next(); err != nil && err != io.EOF {
		t.Error(err)
	}
	if line := strings.Join(c.Commands[0], " "); !strings.HasSuffix(line, "-r --delete /empty/ /volume/") {
		t.Errorf("before it writes, it runs %q", line)
	}

	// An archive that is cut is not a good copy.
	name := "apps/" + third.Folder + "/" + third.Stamp + "/volumes/shop_data.tar.gz"
	s.mu.Lock()
	s.files[name] = s.files[name][:len(s.files[name])-6]
	s.mu.Unlock()
	if back = f.restored(t, third.ID, RestoreRequest{Targets: []Target{{Volume: "shop_data"}}}); back.State != store.BackupFailed || !back.Content.Incomplete {
		t.Errorf("an archive that is cut: %+v", back)
	}
	if err := f.Forget(t.Context(), third.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := s.names(); len(got) != 3 {
		t.Errorf("after deleting one, the bucket has %v", got)
	}
	if _, err := f.db.BackupRun(t.Context(), store.LocalServer, second.ID); err != nil {
		t.Error(err)
	}
	if err := f.db.DeleteBackupRun(t.Context(), store.LocalServer, second.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := f.Search(t.Context(), place.ID); err != nil || n != 1 {
		t.Errorf("the panel found %d: %v", n, err)
	}
}

func TestPackedPassesTheFailures(t *testing.T) {
	r := packed(io.MultiReader(strings.NewReader("hello"), &failing{}))
	if _, err := io.ReadAll(r); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a volume that cannot be read ends with %v", err)
	}
	z, err := gzip.NewReader(packed(strings.NewReader("hello")))
	if err != nil {
		t.Fatal(err)
	}
	if text, err := io.ReadAll(z); err != nil || string(text) != "hello" {
		t.Errorf("%q %v", text, err)
	}
}

type failing struct{}

func (*failing) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// Docker does not write the owner and the mode of the main folder of an archive,
// so the panel reads them.
func TestTheMainFolderOfAnArchive(t *testing.T) {
	archive := func(headers ...tar.Header) *bufio.Reader {
		var out bytes.Buffer
		w := tar.NewWriter(&out)
		for _, h := range headers {
			if err := w.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
		}
		_ = w.Close()
		return bufio.NewReaderSize(&out, topSize)
	}
	// A moment with a part of a second makes the description longer.
	folder := tar.Header{Typeflag: tar.TypeDir, Name: "./", Uid: 999, Gid: 998, Mode: 0o2751, ModTime: time.Unix(1, 5), Format: tar.FormatPAX}
	file := tar.Header{Typeflag: tar.TypeReg, Name: "a"}
	whole := archive(folder, file)
	if top := topOf(whole); top == nil || top.Uid != 999 || top.Gid != 998 || top.Mode != 0o2751 {
		t.Errorf("%+v", top)
	}
	if first, err := tar.NewReader(whole).Next(); err != nil || first.Name != "./" {
		t.Errorf("the archive lost its start: %+v, %v", first, err)
	}
	inside := folder
	inside.Name = "a/"
	for name, other := range map[string]*bufio.Reader{"a folder inside": archive(inside), "a file": archive(file), "nothing": archive(), "another thing": bufio.NewReader(strings.NewReader("no"))} {
		if top := topOf(other); top != nil {
			t.Errorf("%s: %+v", name, top)
		}
	}
}
