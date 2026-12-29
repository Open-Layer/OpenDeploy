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
	"strconv"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// The files of a job in its container, which never has a volume. The key of SSH
// is in the memory of its agent, and rsync reads the password from its input.
const (
	sshFolder   = docker.CopierJob + "/ssh"
	sshConfig   = sshFolder + "/config"
	sshHosts    = sshFolder + "/known_hosts"
	sshAgent    = docker.CopierJob + "/agent"
	newFolder   = docker.CopierJob + "/new"
	probeFolder = docker.CopierJob + "/probe"
	backFolder  = docker.CopierJob + "/back"
	foundFolder = docker.CopierJob + "/found"
	foundNames  = docker.CopierJob + "/names"
	emptyFolder = docker.CopierEmpty + "/"
	// probeOwner is a user that no server has.
	probeOwner = 54321
	probeText  = "OpenDeploy writes this file to test the place, and deletes it.\n"
)

// rsync is a place where rsync writes.
type rsync struct {
	place target
	// desk is the container that reaches the place, or that has its folder.
	desk docker.Copier
	// base is the folder of the place, as rsync writes it, and way are the
	// options that reach it. password is what rsync reads, or empty.
	base     string
	way      []string
	password string
	keep     []string
}

func (r *rsync) close() {}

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
		r.way = []string{"-s", "--contimeout=20"}
		if r.password != "" {
			r.way = append(r.way, "--password-file=-")
		}
	default:
		r.base = docker.CopierFolder + "/"
	}
	return r, r.ready(ctx)
}

// program runs something that is not rsync.
func (r *rsync) program(ctx context.Context, input string, command ...string) error {
	code, said, err := r.desk.Run(ctx, command, input, nil)
	if err != nil {
		return err
	}
	return explainRsync(code, said, false)
}

// ready gives the key of the place to the container. Only the memory of a
// program has it.
func (r *rsync) ready(ctx context.Context) error {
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
		if err := r.program(ctx, step.input, step.command...); err != nil {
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

// run runs rsync in the container that reaches the place.
func (r *rsync) run(ctx context.Context, how how, args ...string) error {
	command := append([]string{"rsync", "--no-h", "--timeout=600"}, r.way...)
	if how.files {
		command = append(command, r.keep...)
	}
	input := ""
	if r.password != "" {
		input = r.password + "\n"
	}
	code, said, err := r.desk.Run(ctx, append(command, args...), input, how.line)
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

// progressOf reads the progress of rsync, as "1,234,567  45%  1.2MB/s  0:00:03".
func progressOf(progress reporter) func(text string) {
	return func(text string) {
		fields := strings.Fields(text)
		if len(fields) < 2 || !strings.HasSuffix(fields[1], "%") {
			return
		}
		done, err := strconv.ParseInt(strings.ReplaceAll(fields[0], ",", ""), 10, 64)
		if err != nil {
			return
		}
		if percent, err := strconv.Atoi(strings.TrimSuffix(fields[1], "%")); err == nil {
			progress(done, percent)
		}
	}
}

func (r *rsync) store(ctx context.Context, s send, pack func(io.Writer) ([]byte, error), progress reporter) (int64, error) {
	// A place that is not there says it here, before anything stops.
	if err := r.run(ctx, how{}, "-rp", emptyFolder, r.base+s.folder+"/"); err != nil {
		return 0, err
	}
	// rsync needs the whole archive, so it waits in the disk of the server. In a
	// folder of the server, it is written where it stays.
	at := newFolder
	if r.place.Kind == KindFolder {
		at = r.base + s.folder + "/.new"
	}
	if err := r.program(ctx, "", "rm", "-rf", at); err != nil {
		return 0, err
	}
	if err := r.program(ctx, "", "mkdir", "-m", "700", at); err != nil {
		return 0, err
	}
	var description []byte
	moved := &counter{}
	err := passed(func(out io.Writer) (err error) {
		description, err = pack(out)
		return err
	}, func(content io.Reader) error {
		moved.from = content
		return r.keepFile(ctx, at+"/"+archiveName, moved)
	})
	if err != nil {
		if r.place.Kind == KindFolder {
			_ = r.program(context.WithoutCancel(ctx), "", "rm", "-rf", at)
		}
		return moved.n, err
	}
	if err := r.keepFile(ctx, at+"/"+manifestName, bytes.NewReader(description)); err != nil {
		return moved.n, err
	}
	if r.place.Kind == KindFolder {
		return moved.n, r.replace(ctx, at, r.base+s.folder+"/"+s.stamp, r.base+s.folder+"/.old")
	}
	// The two files get their names at the end, one after the other.
	return moved.n, r.run(ctx, how{line: progressOf(progress)}, "-rtpW", "--delay-updates", "--delete-after", "--info=progress2", at+"/", r.base+s.folder+"/"+s.stamp+"/")
}

// keepFile writes a file of any size in the container.
func (r *rsync) keepFile(ctx context.Context, name string, content io.Reader) error {
	code, said, err := r.desk.Stream(ctx, []string{"dd", "of=" + name, "bs=1M", "conv=fsync"}, content, io.Discard)
	if err != nil {
		return err
	}
	err = explainRsync(code, said, false)
	if known := problemOf(err); known != nil && known.Code == problemFull && r.place.Kind != KindFolder {
		// It is not the disk of the place that is full.
		known.Code = problemNoRoom
	}
	return err
}

// replace gives a folder its name. If there is another one with it, that one
// goes away after it.
func (r *rsync) replace(ctx context.Context, from, to, old string) error {
	if err := r.program(ctx, "", "rm", "-rf", old); err != nil {
		return err
	}
	// Usually there is none.
	_ = r.program(ctx, "", "mv", "-T", to, old)
	if err := r.program(ctx, "", "mv", "-T", from, to); err != nil {
		return err
	}
	return r.program(ctx, "", "rm", "-rf", old)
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
	err := r.run(ctx, how{}, "-r", "--max-size="+strconv.Itoa(maxManifest), r.base+folder+"/"+stamp+"/"+manifestName, backFolder+"/")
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

// bring leaves something of the place in the container, and says where. A folder
// of the server is already there.
func (r *rsync) bring(ctx context.Context, name string, progress reporter) (string, error) {
	if r.place.Kind == KindFolder {
		return r.base + name, nil
	}
	to := backFolder + "/"
	if strings.HasSuffix(name, "/") {
		to += "files/"
	}
	// What the last one left takes room.
	if err := r.program(ctx, "", "rm", "-rf", backFolder); err != nil {
		return "", err
	}
	if err := r.program(ctx, "", "mkdir", "-m", "700", backFolder); err != nil {
		return "", err
	}
	err := r.run(ctx, how{files: true, line: progressOf(progress)}, "--info=progress2", r.base+name, to)
	if known := problemOf(err); known != nil {
		switch known.Code {
		case problemNoFolder:
			return "", problem(problemGone, known.Detail)
		case problemFull:
			return "", problem(problemNoRoom, known.Detail)
		}
		return "", err
	}
	if strings.HasSuffix(name, "/") {
		return to, nil
	}
	return to + path.Base(name), nil
}

func (r *rsync) archive(ctx context.Context, folder, stamp string, progress reporter) (io.ReadCloser, error) {
	at, err := r.bring(ctx, folder+"/"+stamp+"/"+archiveName, progress)
	if err != nil {
		return nil, err
	}
	return readFrom(ctx, r.desk, []string{"cat", at}, func(code int, said string) error {
		err := explainRsync(code, said, false)
		if known := problemOf(err); known != nil && known.Code == problemNoFolder {
			return problem(problemGone, known.Detail)
		}
		return err
	}), nil
}

// old has the files of each volume.
func (r *rsync) old(ctx context.Context, folder, stamp, volume string, progress reporter) (io.ReadCloser, error) {
	at, err := r.bring(ctx, folder+"/"+stamp+"/"+volumesFolder+"/"+volume+"/", progress)
	if err != nil {
		return nil, err
	}
	return readFrom(ctx, r.desk, reads(at, nil), func(code int, said string) error { return explainTar(code, said, false) }), nil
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
	err := r.run(ctx, how{}, append(args, "--exclude=*", emptyFolder, r.base+folder+"/")...)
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
	err := r.run(ctx, how{line: list}, "-rm", "--list-only", "--include=/*/", "--include=/*/*/", "--include=/*/*/"+manifestName, "--exclude=*", r.base)
	if err != nil || count == 0 {
		return err
	}
	if err := r.desk.Put(ctx, foundNames, strings.NewReader(names.String()), int64(names.Len())); err != nil {
		return err
	}
	if err := r.run(ctx, how{moves: true}, "-r", "--max-size="+strconv.Itoa(maxManifest), "--files-from="+foundNames, r.base, foundFolder+"/"); err != nil {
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
	enter := func() error { return r.run(ctx, how{}, "-rp", emptyFolder, r.base+name+"/") }
	err = enter()
	// Sometimes rsync ends before it brings what the other side said.
	if known := problemOf(err); known != nil && (known.Code == problemNoFolder || known.Code == problemOther) && r.place.Kind != KindFolder {
		// Only here: when a copy does not find its folder, the disk that has it
		// can be missing. An old rsync cannot create it.
		if r.run(ctx, how{}, "-r", "--mkpath", emptyFolder, r.base) == nil {
			err = enter()
		}
	}
	if err != nil {
		return Found{}, err
	}
	defer func() {
		_ = r.run(context.WithoutCancel(ctx), how{}, "-r", "--delete", "--include=/"+name+"/***", "--exclude=*", emptyFolder, r.base)
	}()
	out, keeps := Found{}, ownersLost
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
		err = r.run(ctx, how{files: true}, probeFolder+"/", r.base+name+"/a/")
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
		if err := r.run(ctx, how{files: true}, probeFolder+"/", copied); err != nil {
			continue
		}
		if err := r.run(ctx, how{files: true}, copied, back+"/"); err != nil {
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
			keeps = owners
			break
		}
	}
	out.keeps = keeps + extras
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
