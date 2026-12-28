package backups

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/s3"
)

// The problems of a copy. The interface has a text for each one.
const (
	problemDenied      = "denied"
	problemFingerprint = "fingerprint"
	problemUnreachable = "unreachable"
	problemNoRsync     = "no_rsync"
	problemNoModule    = "no_module"
	problemNoBucket    = "no_bucket"
	problemNoFolder    = "no_folder"
	problemReadOnly    = "not_writable"
	problemFull        = "full"
	problemPartial     = "partial"
	problemGone        = "gone"
	problemChanged     = "changed"
	problemStrange     = "strange"
	problemSecret      = "secret_lost"
	problemNoPlace     = "no_place"
	problemNoData      = "nothing"
	problemNoVolume    = "volume_missing"
	problemNoStack     = "stack_missing"
	problemStack       = "stack_failed"
	problemStackAccess = "stack_access"
	problemAccess      = "access"
	problemStops       = "cannot_stop"
	problemStart       = "not_started"
	problemPrune       = "not_pruned"
	problemImage       = "image"
	problemDocker      = "docker"
	problemInterrupted = "interrupted"
	problemHalf        = "half_restored"
	problemReplaced    = "replaced"
	problemMoved       = "moved"
	problemOther       = "other"
)

// Problems lists every one of them.
var Problems = []string{
	problemDenied, problemFingerprint, problemUnreachable, problemNoRsync, problemNoModule, problemNoBucket, problemNoFolder, problemReadOnly, problemFull,
	problemPartial, problemGone, problemChanged, problemStrange, problemSecret, problemNoPlace, problemNoData, problemNoVolume, problemNoStack, problemStack, problemStackAccess,
	problemAccess, problemStops, problemStart, problemPrune, problemImage, problemDocker, problemInterrupted, problemHalf, problemReplaced, problemMoved, problemOther,
}

// Problem is why something of a copy failed.
type Problem struct {
	Code   string
	Detail string
	Err    error
}

func (p *Problem) Error() string { return "backups: " + p.Code + ": " + p.Detail }
func (p *Problem) Unwrap() error { return p.Err }

const maxDetail = 500

func problem(code, detail string) *Problem {
	detail = strings.TrimSpace(strings.ToValidUTF8(detail, ""))
	if runes := []rune(detail); len(runes) > maxDetail {
		detail = string(runes[len(runes)-maxDetail:])
	}
	return &Problem{Code: code, Detail: detail}
}

// problemOf finds out what an error is about.
func problemOf(err error) *Problem {
	var known *Problem
	if err == nil || errors.As(err, &known) {
		return known
	}
	var access *docker.HostAccessError
	code, detail := problemOther, docker.Message(err)
	switch {
	case errors.Is(err, s3.ErrDenied):
		code = problemDenied
	case errors.Is(err, s3.ErrBucket):
		code = problemNoBucket
	case errors.Is(err, s3.ErrUnreachable):
		code = problemUnreachable
	case errors.Is(err, s3.ErrNotFound):
		code = problemGone
	case errors.Is(err, s3.ErrRegion), errors.Is(err, s3.ErrStrange), errors.Is(err, s3.ErrTooLarge):
		code = problemStrange
	case errors.As(err, &access):
		code, detail = problemAccess, strings.Join(access.Reasons, ", ")
	case errors.Is(err, docker.ErrNoFolder):
		code = problemNoFolder
	case errors.Is(err, docker.ErrBuild), errors.Is(err, docker.ErrImageMissing), errors.Is(err, docker.ErrDenied):
		code = problemImage
	case errors.Is(err, docker.ErrUnavailable), remote.ProblemOf(err) != "":
		code, detail = problemDocker, ""
	}
	out := problem(code, detail)
	out.Err = err
	return out
}

// part is something that a copy has, in a folder of its own.
type part struct {
	// path is that folder, inside of the one of the copy, as volumes/data.
	path string
	// size is how much it has, or zero when nobody knows.
	size int64
}

const volumesFolder = "volumes"

func volumePart(name string) part { return part{path: volumesFolder + "/" + name} }

// send is how something is copied.
type send struct {
	folder, stamp string
	// previous is the copy that the files that did not change are taken from, or
	// empty. mirror writes over the one that is there.
	previous string
	mirror   bool
	// parts are all of them, also the ones that are not copied yet.
	parts []part

	exclude   []string
	bandwidth int
	compress  bool
}

// sent is what a copy moved.
type sent struct{ size, moved int64 }

// found is a copy that a place has.
type found struct {
	folder, stamp string
	manifest      []byte
}

// reporter receives the bytes that are ready, and how much it is of the whole,
// from 0 to 100, or -1 when nobody knows.
type reporter func(done int64, percent int)

// transport moves copies to a place and back.
type transport interface {
	// check writes something in the place, reads it and deletes it.
	check(ctx context.Context) (Found, error)
	// repeats says that copying again only takes what changed.
	repeats() bool
	// begin makes the folder of a copy ready. The file that makes it complete goes
	// away, and also what is not one of its parts.
	begin(ctx context.Context, s send) error
	// needs is what the container of a volume has to be able to do, and ready
	// lets it reach the place.
	needs() docker.CopierSpec
	ready(ctx context.Context, copier docker.Copier) error
	// send copies a folder of a container.
	send(ctx context.Context, s send, p part, from docker.Copier, folder string, progress reporter) (sent, error)
	// finish writes the file that makes a copy complete.
	finish(ctx context.Context, s send, manifest []byte) error
	manifest(ctx context.Context, folder, stamp string) ([]byte, error)
	// fetch brings a part of a copy to a folder of a container, and deletes what
	// the folder has besides it.
	fetch(ctx context.Context, folder, stamp string, p part, into docker.Copier, path string, progress reporter) (sent, error)
	remove(ctx context.Context, folder string, stamps []string) error
	// find goes through the copies of the place.
	find(ctx context.Context, each func(found) error) error
	close()
}

const (
	manifestName = "opendeploy.json"
	// maxManifest is the largest one that the panel writes and reads. When it
	// looks for copies, it finds at most maxFound, whose files have at most
	// maxFoundSize together, and it looks at maxSeen names.
	maxManifest  = 8 << 20
	maxFound     = 2000
	maxFoundSize = 64 << 20
	maxSeen      = 500_000
	// latest is the folder of the only copy of a mirror.
	latest = "latest"
	// stampFormat is the folder of the others.
	stampFormat = "20060102T150405Z"
	// version is the one of the format of the copies.
	version = 1
)

var (
	folderPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,80}$`)
	stampPattern  = regexp.MustCompile(`^(\d{8}T\d{6}Z|` + latest + `)$`)
	volumePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
)

// manifest is the file that says what a copy has. It is the last one that the
// panel writes.
type manifest struct {
	Version int       `json:"version"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Server  string    `json:"server"`
	Created time.Time `json:"created"`
	Size    int64     `json:"size"`
	Volumes []Volume  `json:"volumes,omitempty"`
	Stacks  []stack   `json:"stacks,omitempty"`
	Panel   bool      `json:"panel,omitempty"`
}

// stack is the text of a stack, to create it again.
type stack struct {
	Name      string `json:"name"`
	File      string `json:"file"`
	Variables string `json:"variables,omitempty"`
	// Repository is where its code is, for one from Git. The panel does not
	// create that one again.
	Repository string `json:"repository,omitempty"`
}

// readManifest reads the file of a copy. A place can have anything there.
func readManifest(content []byte) (manifest, error) {
	var m manifest
	if err := json.Unmarshal(content, &m); err != nil || m.Version < 1 {
		return manifest{}, problem(problemStrange, "the file of the copy cannot be read")
	}
	if m.Version > version {
		return manifest{}, problem(problemStrange, "a newer version of the panel made the copy")
	}
	bad := !printable(m.Name, maxName) || !printable(m.Server, 256) || !isKind(m.Kind)
	for i, v := range m.Volumes {
		bad = bad || !volumePattern.MatchString(v.Name)
		m.Volumes[i].Labels = composeLabels(v.Labels)
	}
	if bad {
		return manifest{}, problem(problemStrange, "the file of the copy cannot be read")
	}
	return m, nil
}

// composeLabels are the labels that say of which stack a volume is. The others
// can be anything.
func composeLabels(labels map[string]string) map[string]string {
	var out map[string]string
	for _, name := range []string{"com.docker.compose.project", "com.docker.compose.volume", "com.docker.compose.version", "com.docker.compose.config-hash"} {
		if value, found := labels[name]; found && printable(value, 256) {
			if out == nil {
				out = map[string]string{}
			}
			out[name] = value
		}
	}
	return out
}

// archived goes through the files of an archive.
func archived(content io.Reader, each func(header *tar.Header, content io.Reader) error) error {
	r := tar.NewReader(content)
	for {
		header, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := each(header, r); err != nil {
			return err
		}
	}
}

// oneFile makes an archive with one file of somebody.
func oneFile(name string, owner int, content []byte) (io.Reader, error) {
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o640, Uid: owner, Gid: owner, Size: int64(len(content)), ModTime: time.Now()}); err != nil {
		return nil, err
	}
	if _, err := w.Write(content); err != nil {
		return nil, err
	}
	return &out, w.Close()
}
