package backups

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// The files of a job in its container. None of them is a secret, because a
// container that has a volume can be made to read any file: see
// docker.CopierSpec. The key of SSH is in the memory of its agent, and rsync
// reads the password from its input.
const (
	sshFolder    = docker.CopierJob + "/ssh"
	sshConfig    = sshFolder + "/config"
	sshHosts     = sshFolder + "/known_hosts"
	sshAgent     = docker.CopierJob + "/agent"
	serviceFile  = docker.CopierJob + "/service/rsyncd.conf"
	serviceUsers = docker.CopierJob + "/service/users"
	panelFolder  = docker.CopierJob + "/" + kindPanel
	newFolder    = docker.CopierJob + "/new"
	probeFolder  = docker.CopierJob + "/probe"
	backFolder   = docker.CopierJob + "/back"
	foundFolder  = docker.CopierJob + "/found"
	foundNames   = docker.CopierJob + "/names"
	emptyFolder  = docker.CopierEmpty + "/"
	// servicePort is only for the containers of one copy.
	servicePort = 8730
	// probeOwner is a user that no server has.
	probeOwner = 54321
	probeText  = "OpenDeploy writes this file to test the place, and deletes it.\n"
)

// rsync is a place where rsync writes.
type rsync struct {
	place target
	// desk is the container that has no volume. For a folder of the server, it is
	// also the only one that has the folder.
	desk docker.Copier
	// base is the folder of the place, as rsync writes it, and way are the
	// options that reach it. password is what rsync reads, or empty.
	base     string
	way      []string
	password string
	keep     []string
}

func (r *rsync) repeats() bool { return true }
func (r *rsync) close()        {}

func openRsync(ctx context.Context, place target, desk docker.Copier) (*rsync, error) {
	r := &rsync{place: place, desk: desk, keep: keepOptions(place.Keeps)}
	switch place.Kind {
	case KindSSH:
		r.base, r.way = "place:"+folderOf(place.Path), []string{"-s", "-e", "ssh -F " + sshConfig}
	case KindRsync:
		user := ""
		if place.Username != "" {
			user, r.password = place.Username+"@", place.secret
		}
		r.base = "rsync://" + user + net.JoinHostPort(place.Address, strconv.Itoa(place.Port)) + "/" + place.Area + "/" + strings.TrimPrefix(folderOf(place.Path), "/")
	default:
		r.base, r.password = fmt.Sprintf("rsync://copy@127.0.0.1:%d/place/", servicePort), rand.Text()
		if err := r.serve(ctx); err != nil {
			return nil, err
		}
	}
	if place.Kind != KindSSH {
		r.way = []string{"-s", "--contimeout=20"}
		if r.password != "" {
			r.way = append(r.way, "--password-file=-")
		}
	}
	return r, r.ready(ctx, desk)
}

// serve starts the service of rsync that gives a folder of the server to the
// containers of the volumes, which share the network of this one and have
// nothing else of it.
func (r *rsync) serve(ctx context.Context) error {
	config := fmt.Sprintf(`uid = 0
gid = 0
use chroot = yes
munge symlinks = no
numeric ids = yes
list = no
reverse lookup = no
[place]
path = %s
read only = no
auth users = copy
secrets file = %s
`, docker.CopierFolder, serviceUsers)
	for name, text := range map[string]string{serviceFile: config, serviceUsers: "copy:" + r.password + "\n"} {
		if err := r.desk.Put(ctx, name, strings.NewReader(text), int64(len(text))); err != nil {
			return err
		}
	}
	if err := r.program(ctx, r.desk, "", "rsync", "--daemon", "--address=127.0.0.1", "--port="+strconv.Itoa(servicePort), "--config="+serviceFile); err != nil {
		return err
	}
	// It takes a moment to answer.
	var err error
	for range 50 {
		if err = r.program(ctx, r.desk, "", "rsync", "--contimeout=5", fmt.Sprintf("rsync://127.0.0.1:%d/", servicePort)); err == nil || ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return err
}

// program runs something that is not a copy.
func (r *rsync) program(ctx context.Context, in docker.Copier, input string, command ...string) error {
	code, said, err := in.Run(ctx, command, input, nil)
	if err != nil {
		return err
	}
	return explainRsync(code, said, false)
}

func (r *rsync) needs() docker.CopierSpec {
	if r.place.Kind == KindFolder {
		return docker.CopierSpec{Beside: r.desk.ID()}
	}
	return docker.CopierSpec{Network: true}
}

// ready gives the key of the place to a container. Only the memory of a program
// has it.
func (r *rsync) ready(ctx context.Context, copier docker.Copier) error {
	if r.place.Kind != KindSSH {
		return nil
	}
	hosts, check := "", "accept-new"
	if r.place.HostKey != "" {
		hosts, check = "place "+r.place.HostKey+"\n", "yes"
	}
	// The name of the server is an alias, so what a person writes is only here.
	// Its key is always the one of the place, and not of its address.
	config := fmt.Sprintf(`Host place
HostName %s
Port %d
User %s
IdentityFile none
IdentityAgent %s
UserKnownHostsFile %s
GlobalKnownHostsFile /dev/null
StrictHostKeyChecking %s
HostKeyAlias place
CheckHostIP no
UpdateHostKeys no
HashKnownHosts no
BatchMode yes
PasswordAuthentication no
KbdInteractiveAuthentication no
ConnectTimeout 20
ServerAliveInterval 15
ServerAliveCountMax 4
LogLevel INFO
`, r.place.Address, r.place.Port, r.place.Username, sshAgent, sshHosts, check)
	for _, step := range []struct {
		input   string
		command []string
	}{
		{"", []string{"mkdir", "-p", "-m", "700", sshFolder}},
		{config, []string{"dd", "of=" + sshConfig}},
		{hosts, []string{"dd", "of=" + sshHosts}},
		{"", []string{"ssh-agent", "-a", sshAgent}},
		{r.place.secret, []string{"env", "SSH_AUTH_SOCK=" + sshAgent, "ssh-add", "-q", "-"}},
	} {
		if err := r.program(ctx, copier, step.input, step.command...); err != nil {
			return err
		}
	}
	return nil
}

// folderOf ends a path with a slash, and leaves an empty one as it is.
func folderOf(text string) string {
	if text == "" || strings.HasSuffix(text, "/") {
		return text
	}
	return text + "/"
}

// keepOptions are the options of rsync for what a place can keep of each file.
func keepOptions(keeps string) []string {
	words := strings.Fields(keeps)
	letters := "aH"
	var out []string
	for i, word := range words {
		switch {
		case i == 0 && word == ownersSaved:
			// The other side writes the owner of each file next to it.
			out = append(out, "-M--fake-super")
		case word == "acl":
			letters += "A"
		case word == "xattr":
			letters += "X"
		}
	}
	return append([]string{"-" + letters, "--numeric-ids"}, out...)
}

// how says what a run of rsync is.
type how struct {
	// files says that it copies files with all that they have, and not only their
	// names.
	files bool
	// moves says that a file that is gone in the middle is not a problem, as it
	// happens in a volume in use.
	moves bool
	line  func(string)
}

// run runs rsync in a container.
func (r *rsync) run(ctx context.Context, in docker.Copier, how how, args ...string) error {
	command := append([]string{"rsync", "--no-h", "--timeout=600"}, r.way...)
	if how.files {
		command = append(command, r.keep...)
	}
	input := ""
	if r.password != "" {
		input = r.password + "\n"
	}
	code, said, err := in.Run(ctx, append(command, args...), input, how.line)
	if err != nil {
		return err
	}
	return explainRsync(code, said, how.moves)
}

// explainRsync turns the end of rsync into a problem. 24 is that a file was
// gone before rsync could copy it.
func explainRsync(code int, said string, moves bool) error {
	if code == 0 || code == 24 && moves {
		return nil
	}
	is := func(texts ...string) bool {
		for _, text := range texts {
			if strings.Contains(strings.ToLower(said), text) {
				return true
			}
		}
		return false
	}
	kind := problemOther
	switch {
	case is("host key verification failed", "remote host identification has changed"):
		kind = problemFingerprint
	case is("permission denied (publickey", "permission denied (password", "permission denied (keyboard", "permission denied (gssapi", "auth failed on module", "too many authentication failures"):
		kind = problemDenied
	case is("unknown module"):
		kind = problemNoModule
	case is("could not resolve", "name does not resolve", "connection refused", "timed out", "not responding", "no route to host", "network is unreachable", "host is unreachable", "getaddrinfo") || code == 10 || code == 30 || code == 35:
		kind = problemUnreachable
	case is("rsync: not found", "rsync: command not found", "rsync: no such file"):
		kind = problemNoRsync
	case is("no space left", "quota exceeded", "disk full"):
		kind = problemFull
	case is("read-only file system", "read only") || is("permission denied") && !is("send_files", "opendir"):
		kind = problemReadOnly
	case is("no such file or directory", "change_dir", "chdir failed"):
		kind = problemNoFolder
	case code == 23, code == 24:
		kind = problemPartial
	}
	// The first lines say what happened, and the last one only the code. ssh also
	// says that it keeps the key of the place, which is what the panel gave it.
	var lines []string
	for line := range strings.Lines(said) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "rsync error:") && !strings.HasPrefix(line, "Warning: Permanently added") {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		lines = []string{cmp.Or(strings.TrimSpace(said), fmt.Sprintf("rsync ended with the code %d", code))}
	}
	return problem(kind, strings.Join(lines[max(0, len(lines)-4):], "\n"))
}

// reader understands what rsync writes: its progress, and what it says at the
// end.
type reader struct {
	sent     sent
	progress reporter
}

func (o *reader) line(text string) {
	number := func(text string) int64 {
		text, _, _ = strings.Cut(strings.TrimSpace(text), " ")
		value, _ := strconv.ParseInt(strings.ReplaceAll(text, ",", ""), 10, 64)
		return value
	}
	if value, found := strings.CutPrefix(text, "Total file size: "); found {
		o.sent.size = number(value)
		return
	}
	if value, found := strings.CutPrefix(text, "Total transferred file size: "); found {
		o.sent.moved = number(value)
		return
	}
	fields := strings.Fields(text)
	if o.progress == nil || len(fields) < 2 || !strings.HasSuffix(fields[1], "%") {
		return
	}
	if percent, err := strconv.Atoi(strings.TrimSuffix(fields[1], "%")); err == nil {
		o.progress(number(fields[0]), percent)
	}
}

func (r *rsync) begin(ctx context.Context, s send) error {
	// The folder has every part, empty, and only the user of the place enters it:
	// the volumes can have files that nobody else should run.
	folders := []string{newFolder}
	args := []string{"-rp", "--delete-before"}
	for _, p := range s.parts {
		at := newFolder
		for name := range strings.SplitSeq(p.path, "/") {
			if at += "/" + name; !slices.Contains(folders, at) {
				folders = append(folders, at)
			}
		}
		// What the part has stays for the one who copies it.
		args = append(args, "--filter=P /"+p.path+"/**")
	}
	if err := r.program(ctx, r.desk, "", append([]string{"mkdir", "-p", "-m", "700"}, folders...)...); err != nil {
		return err
	}
	if err := r.run(ctx, r.desk, how{}, "-rp", emptyFolder, r.base+s.folder+"/"); err != nil {
		return err
	}
	return r.run(ctx, r.desk, how{}, append(args, newFolder+"/", r.base+s.folder+"/"+s.stamp+"/")...)
}

func (r *rsync) send(ctx context.Context, s send, p part, from docker.Copier, folder string, progress reporter) (sent, error) {
	args := []string{"--stats", "--info=progress2", "--delete"}
	for _, pattern := range s.exclude {
		args = append(args, "--exclude="+pattern)
	}
	if s.bandwidth > 0 {
		args = append(args, "--bwlimit="+strconv.Itoa(s.bandwidth))
	}
	if s.compress && r.place.Kind != KindFolder {
		args = append(args, "-z")
	}
	if s.previous != "" && !s.mirror {
		// It starts from the folder of the part.
		up := strings.Repeat("../", strings.Count(p.path, "/")+2)
		args = append(args, "--link-dest="+up+s.previous+"/"+p.path+"/")
	}
	out := &reader{progress: progress}
	err := r.run(ctx, from, how{files: true, moves: true, line: out.line}, append(args, folder+"/", r.base+s.folder+"/"+s.stamp+"/"+p.path+"/")...)
	return out.sent, err
}

func (r *rsync) finish(ctx context.Context, s send, content []byte) error {
	file := docker.CopierJob + "/manifest/" + manifestName
	if err := r.desk.Put(ctx, file, bytes.NewReader(content), int64(len(content))); err != nil {
		return err
	}
	return r.run(ctx, r.desk, how{files: true}, file, r.base+s.folder+"/"+s.stamp+"/")
}

// read returns the files that a folder of the desk has.
func (r *rsync) read(ctx context.Context, folder string, each func(name string, header *tar.Header, content []byte) error) error {
	content, err := r.desk.Archive(ctx, folder)
	if err != nil {
		return err
	}
	defer func() { _ = content.Close() }()
	return archived(content, func(header *tar.Header, content io.Reader) error {
		if header.Typeflag != tar.TypeReg {
			return nil
		}
		if header.Size > maxManifest {
			return problem(problemStrange, "the file of the copy is too large")
		}
		text, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		return each(path.Clean(strings.TrimPrefix(header.Name, "/")), header, text)
	})
}

func (r *rsync) manifest(ctx context.Context, folder, stamp string) ([]byte, error) {
	err := r.run(ctx, r.desk, how{}, "-r", "--max-size="+strconv.Itoa(maxManifest), r.base+folder+"/"+stamp+"/"+manifestName, backFolder+"/")
	if known := problemOf(err); known != nil {
		if known.Code == problemNoFolder {
			return nil, problem(problemGone, known.Detail)
		}
		return nil, err
	}
	var out []byte
	err = r.read(ctx, backFolder, func(name string, _ *tar.Header, content []byte) error {
		if path.Base(name) == manifestName {
			out = content
		}
		return nil
	})
	if err == nil && out == nil {
		err = problem(problemGone, "the place does not have the file of the copy")
	}
	return out, err
}

func (r *rsync) fetch(ctx context.Context, folder, stamp string, p part, into docker.Copier, path string, progress reporter) (sent, error) {
	out := &reader{progress: progress}
	err := r.run(ctx, into, how{files: true, line: out.line}, "--stats", "--info=progress2", "--delete", r.base+folder+"/"+stamp+"/"+p.path+"/", path+"/")
	return out.sent, err
}

// remove deletes some folders. rsync makes the folder of the copies equal to an
// empty one, and only looks at those.
func (r *rsync) remove(ctx context.Context, folder string, stamps []string) error {
	if len(stamps) == 0 {
		return nil
	}
	args := []string{"-r", "--delete"}
	for _, stamp := range stamps {
		args = append(args, "--include=/"+stamp+"/***")
	}
	err := r.run(ctx, r.desk, how{}, append(args, "--exclude=*", emptyFolder, r.base+folder+"/")...)
	if known := problemOf(err); known != nil && known.Code == problemNoFolder {
		return nil
	}
	return err
}

// find asks first for the names, and then for the files that it is going to read.
func (r *rsync) find(ctx context.Context, each func(found) error) error {
	var (
		names strings.Builder
		count int
		size  int64
	)
	list := func(text string) {
		// As "-rw------- 1,204 2026/12/28 01:00:00 nightly-abcd/20261228T010000Z/opendeploy.json".
		fields := strings.Fields(text)
		if len(fields) != 5 || count == maxFound {
			return
		}
		n, err := strconv.ParseInt(strings.ReplaceAll(fields[1], ",", ""), 10, 64)
		if _, ok := locate(fields[4]); !ok || err != nil || n > maxManifest || size+n > maxFoundSize {
			return
		}
		count, size = count+1, size+n
		names.WriteString(fields[4] + "\n")
	}
	err := r.run(ctx, r.desk, how{line: list}, "-rm", "--list-only", "--include=/*/", "--include=/*/*/", "--include=/*/*/"+manifestName, "--exclude=*", r.base)
	if err != nil || count == 0 {
		return err
	}
	if err := r.desk.Put(ctx, foundNames, strings.NewReader(names.String()), int64(names.Len())); err != nil {
		return err
	}
	if err := r.run(ctx, r.desk, how{moves: true}, "-r", "--max-size="+strconv.Itoa(maxManifest), "--files-from="+foundNames, r.base, foundFolder+"/"); err != nil {
		return err
	}
	return r.read(ctx, foundFolder, func(name string, _ *tar.Header, content []byte) error {
		copied, ok := locate(name)
		if !ok {
			return nil
		}
		copied.manifest = content
		return each(copied)
	})
}

// locate reads the name of the file of a copy, as nightly-abcd/20261228T010000Z/opendeploy.json.
func locate(name string) (found, bool) {
	parts := strings.Split(name, "/")
	if len(parts) != 3 || parts[2] != manifestName || !folderPattern.MatchString(parts[0]) || !stampPattern.MatchString(parts[1]) {
		return found{}, false
	}
	return found{folder: parts[0], stamp: parts[1]}, true
}

// check writes a file of another user, and looks at how it comes back.
func (r *rsync) check(ctx context.Context) (Found, error) {
	name := "opendeploy-test-" + strings.ToLower(rand.Text()[:12])
	probe, err := oneFile("probe", probeOwner, []byte(probeText))
	if err != nil {
		return Found{}, err
	}
	// Its folder exists after this.
	if err := r.desk.Put(ctx, probeFolder+"/.keep", strings.NewReader(""), 0); err != nil {
		return Found{}, err
	}
	if err := r.desk.Extract(ctx, probeFolder, probe); err != nil {
		return Found{}, err
	}
	// This is the first time that it enters, so here it says why it cannot.
	enter := func() error { return r.run(ctx, r.desk, how{}, "-rp", emptyFolder, r.base+name+"/") }
	err = enter()
	// Sometimes rsync ends before it brings what the other side said.
	if known := problemOf(err); known != nil && (known.Code == problemNoFolder || known.Code == problemOther) && r.place.Kind != KindFolder {
		// Only here: when a copy does not find its folder, the disk that has it
		// can be missing. An old rsync cannot create it.
		if r.run(ctx, r.desk, how{}, "-r", "--mkpath", emptyFolder, r.base) == nil {
			err = enter()
		}
	}
	if err != nil {
		return Found{}, err
	}
	defer func() {
		_ = r.run(context.WithoutCancel(ctx), r.desk, how{}, "-r", "--delete", "--include=/"+name+"/***", "--exclude=*", emptyFolder, r.base)
	}()
	out := Found{Owners: ownersLost, keeps: ownersLost}
	if r.place.Kind == KindSSH {
		if out.hostKey, err = r.hostKey(ctx); err != nil {
			return Found{}, err
		}
		out.Fingerprint = remote.Fingerprint(out.hostKey)
	}

	// What it can keep besides the usual, from the most to the least.
	extras := ""
	for _, try := range []string{" acl xattr", " xattr", " acl", ""} {
		r.keep = keepOptions(ownersReal + try)
		err = r.run(ctx, r.desk, how{files: true}, probeFolder+"/", r.base+name+"/a/")
		if err == nil {
			extras = try
			break
		}
		if ctx.Err() != nil {
			return Found{}, ctx.Err()
		}
	}
	if err != nil {
		return Found{}, err
	}
	candidates := []string{ownersReal}
	if r.place.Kind == KindSSH && strings.Contains(extras, "xattr") {
		candidates = append(candidates, ownersSaved)
	}
	for i, owners := range candidates {
		copied := r.base + name + "/" + strconv.Itoa(i) + "/"
		back := backFolder + strconv.Itoa(i)
		r.keep = keepOptions(owners + extras)
		if err := r.run(ctx, r.desk, how{files: true}, probeFolder+"/", copied); err != nil {
			continue
		}
		if err := r.run(ctx, r.desk, how{files: true}, copied, back+"/"); err != nil {
			return Found{}, err
		}
		owner := -1
		err := r.read(ctx, back, func(name string, header *tar.Header, content []byte) error {
			if name == "probe" && string(content) == probeText {
				owner = header.Uid
			}
			return nil
		})
		if err != nil {
			return Found{}, err
		}
		if owner < 0 {
			return Found{}, problem(problemStrange, "the file of the test did not come back")
		}
		if owner == probeOwner {
			out.Owners = owners
			break
		}
	}
	out.keeps = out.Owners + extras
	return out, nil
}

// hostKey is the key that the server showed.
func (r *rsync) hostKey(ctx context.Context) (string, error) {
	key := ""
	err := r.read(ctx, path.Dir(sshHosts), func(name string, _ *tar.Header, content []byte) error {
		if path.Base(name) != path.Base(sshHosts) {
			return nil
		}
		line, _, _ := strings.Cut(string(content), "\n")
		if fields := strings.Fields(line); len(fields) >= 3 {
			key = fields[1] + " " + fields[2]
		}
		return nil
	})
	if err == nil && remote.Fingerprint(key) == "" {
		err = problem(problemStrange, "the server did not show its key")
	}
	return key, err
}
