package backups

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"strconv"
	"strings"

	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/remote"
)

// The files of a job in its container.
const (
	sshConfig    = docker.CopierJob + "/ssh/config"
	sshKey       = docker.CopierJob + "/ssh/key"
	sshHosts     = docker.CopierJob + "/ssh/known_hosts"
	passwordFile = docker.CopierJob + "/rsync/password"
	probeFolder  = docker.CopierJob + "/probe"
	backFolder   = docker.CopierJob + "/back"
	foundFolder  = docker.CopierJob + "/found"
	emptyFolder  = docker.CopierEmpty + "/"
	// probeOwner is a user that no server has.
	probeOwner = 54321
	probeText  = "OpenDeploy writes this file to test the place, and deletes it.\n"
)

// rsync is a place where rsync writes.
type rsync struct {
	place  target
	copier docker.Copier
	// base is the folder of the place, as rsync writes it.
	base string
	keep []string
}

func (r *rsync) repeats() bool { return true }
func (r *rsync) close()        {}

// openRsync writes the keys of the place in the container.
func openRsync(ctx context.Context, place target, copier docker.Copier) (*rsync, error) {
	r := &rsync{place: place, copier: copier, keep: keepOptions(place.Keeps)}
	put := func(name, text string) error {
		return copier.Put(ctx, name, strings.NewReader(text), int64(len(text)))
	}
	switch place.Kind {
	case KindSSH:
		hosts := ""
		check := "accept-new"
		if place.HostKey != "" {
			hosts, check = "place "+place.HostKey+"\n", "yes"
		}
		// The name of the server is an alias, so what a person writes is only
		// here. Its key is always the one of the place, and not of its address.
		config := fmt.Sprintf(`Host place
HostName %s
Port %d
User %s
IdentityFile %s
IdentitiesOnly yes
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
LogLevel ERROR
`, place.Address, place.Port, place.Username, sshKey, sshHosts, check)
		if err := errors.Join(put(sshConfig, config), put(sshKey, place.secret), put(sshHosts, hosts)); err != nil {
			return nil, err
		}
		r.base = "place:" + folderOf(place.Path)
	case KindRsync:
		user := ""
		if place.Username != "" {
			user = place.Username + "@"
			if err := put(passwordFile, place.secret+"\n"); err != nil {
				return nil, err
			}
		}
		r.base = "rsync://" + user + net.JoinHostPort(place.Address, strconv.Itoa(place.Port)) + "/" + place.Area + "/" + strings.TrimPrefix(folderOf(place.Path), "/")
	default:
		r.base = docker.CopierFolders + "/0/"
	}
	return r, nil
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

// run runs rsync. keep says that it copies files, and not only their names.
func (r *rsync) run(ctx context.Context, keep bool, line func(string), args ...string) error {
	command := []string{"rsync", "--no-h", "--timeout=600"}
	switch r.place.Kind {
	case KindSSH:
		command = append(command, "-s", "-e", "ssh -F "+sshConfig)
	case KindRsync:
		command = append(command, "-s", "--contimeout=20")
		if r.place.Username != "" {
			command = append(command, "--password-file="+passwordFile)
		}
	}
	if keep {
		command = append(command, r.keep...)
	}
	code, said, err := r.copier.Run(ctx, append(command, args...), line)
	if err != nil {
		return err
	}
	return explainRsync(code, said)
}

// explainRsync turns the end of rsync into a problem. 24 is that a file was
// gone before rsync could copy it, as it happens in a volume in use.
func explainRsync(code int, said string) error {
	if code == 0 || code == 24 {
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
	case is("could not resolve", "name does not resolve", "connection refused", "timed out", "no route to host", "network is unreachable", "host is unreachable", "getaddrinfo") || code == 10 || code == 30 || code == 35:
		kind = problemUnreachable
	case is("rsync: not found", "rsync: command not found", "rsync: no such file"):
		kind = problemNoRsync
	case is("no space left", "quota exceeded", "disk full"):
		kind = problemFull
	case is("read-only file system", "read only") || is("permission denied") && !is("send_files", "opendir"):
		kind = problemReadOnly
	case is("no such file or directory", "change_dir", "chdir failed"):
		kind = problemNoFolder
	case code == 23:
		kind = problemPartial
	}
	// The first lines say what happened, and the last one only the code.
	var lines []string
	for line := range strings.Lines(said) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "rsync error:") {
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
	progress func(done int64, percent int)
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

func (r *rsync) options(s send) []string {
	args := []string{"--stats", "--info=progress2"}
	if len(s.exclude) > 0 {
		// The file of the copy that is there goes away in any case.
		args = append(args, "--include=/"+manifestName)
	}
	for _, pattern := range s.exclude {
		args = append(args, "--exclude="+pattern)
	}
	if s.bandwidth > 0 {
		args = append(args, "--bwlimit="+strconv.Itoa(s.bandwidth))
	}
	if s.compress && r.place.Kind != KindFolder {
		args = append(args, "-z")
	}
	return args
}

func (r *rsync) send(ctx context.Context, s send) (sent, error) {
	// Only the user of the place enters the folder of the copies: the volumes
	// can have files that nobody else should run.
	if err := r.run(ctx, false, nil, "-rp", emptyFolder, r.base+s.folder+"/"); err != nil {
		return sent{}, err
	}
	args := append(r.options(s), "--delete")
	if s.mirror {
		// The file that says that it is complete goes first.
		args = append(args, "--delete-before")
	} else if s.previous != "" {
		args = append(args, "--link-dest=../"+s.previous+"/")
	}
	out := &reader{progress: s.progress}
	err := r.run(ctx, true, out.line, append(args, docker.CopierData+"/", r.base+s.folder+"/"+s.stamp+"/")...)
	return out.sent, err
}

func (r *rsync) finish(ctx context.Context, s send, content []byte) error {
	file := docker.CopierJob + "/manifest/" + manifestName
	if err := r.copier.Put(ctx, file, bytes.NewReader(content), int64(len(content))); err != nil {
		return err
	}
	return r.run(ctx, true, nil, file, r.base+s.folder+"/"+s.stamp+"/")
}

// read returns the files that a folder of the container has.
func (r *rsync) read(ctx context.Context, folder string, each func(name string, header *tar.Header, content []byte) error) error {
	content, err := r.copier.Archive(ctx, folder)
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
	err := r.run(ctx, false, nil, "-r", r.base+folder+"/"+stamp+"/"+manifestName, backFolder+"/")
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

func (r *rsync) fetch(ctx context.Context, folder, stamp string, part item, into string, progress func(done int64, percent int)) (sent, error) {
	out := &reader{progress: progress}
	err := r.run(ctx, true, out.line, "--stats", "--info=progress2", "--delete", r.base+folder+"/"+stamp+"/"+part.path+"/", into+"/")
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
	err := r.run(ctx, false, nil, append(args, "--exclude=*", emptyFolder, r.base+folder+"/")...)
	if known := problemOf(err); known != nil && known.Code == problemNoFolder {
		return nil
	}
	return err
}

func (r *rsync) find(ctx context.Context) ([]found, error) {
	err := r.run(ctx, false, nil, "-rm", "--max-size="+strconv.Itoa(maxManifest), "--include=/*/", "--include=/*/*/", "--include=/*/*/"+manifestName, "--exclude=*", r.base, foundFolder+"/")
	if err != nil {
		return nil, err
	}
	var out []found
	err = r.read(ctx, foundFolder, func(name string, _ *tar.Header, content []byte) error {
		if copied, ok := locate(name); ok && len(out) < maxFound {
			copied.manifest = content
			out = append(out, copied)
		}
		return nil
	})
	return out, err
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
	if err := r.copier.Put(ctx, probeFolder+"/.keep", strings.NewReader(""), 0); err != nil {
		return Found{}, err
	}
	if err := r.copier.Extract(ctx, probeFolder, probe); err != nil {
		return Found{}, err
	}
	// This is the first time that it enters, so here it says why it cannot.
	enter := func() error { return r.run(ctx, false, nil, "-rp", emptyFolder, r.base+name+"/") }
	err = enter()
	// Sometimes rsync ends before it brings what the other side said.
	if known := problemOf(err); known != nil && (known.Code == problemNoFolder || known.Code == problemOther) && r.place.Kind != KindFolder {
		// Only here: when a copy does not find its folder, the disk that has it
		// can be missing. An old rsync cannot create it.
		if r.run(ctx, false, nil, "-r", "--mkpath", emptyFolder, r.base) == nil {
			err = enter()
		}
	}
	if err != nil {
		return Found{}, err
	}
	defer func() {
		_ = r.run(context.WithoutCancel(ctx), false, nil, "-r", "--delete", "--include=/"+name+"/***", "--exclude=*", emptyFolder, r.base)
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
		err = r.run(ctx, true, nil, probeFolder+"/", r.base+name+"/a/")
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
		if err := r.run(ctx, true, nil, probeFolder+"/", copied); err != nil {
			continue
		}
		if err := r.run(ctx, true, nil, copied, back+"/"); err != nil {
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
