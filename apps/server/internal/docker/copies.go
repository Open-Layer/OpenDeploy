package docker

import (
	"context"
	"errors"
	"io"
	"strings"
)

// ErrNoFolder says that the server does not have a folder that a copy needs.
var ErrNoFolder = errors.New("docker: the server does not have the folder")

// IsCopier says whether a name is the one of a container that the panel opens to
// copy. Only who has access to the server can give it to another one.
func IsCopier(name string) bool { return strings.HasPrefix(name, copierName) }

// Copies is what the panel needs to reach the data of the volumes. rsync and tar
// do it, in a container that exists while the panel needs it. See
// docs/adr/0014-backups.md and docs/adr/0028-one-file-backups.md.
type Copies interface {
	// CopierImage returns the identifier of the image that has rsync. known is
	// the one of the last time, or empty: without it, the engine builds the
	// image. Nobody can put another one in its place, because the panel calls it
	// by its identifier and not by a name.
	CopierImage(ctx context.Context, known string) (string, error)
	// OpenCopier starts a container. Somebody has to close it. The options only
	// speak about its volume: whoever calls it answers for the folder of the
	// server. It never takes a volume of the panel itself.
	OpenCopier(ctx context.Context, spec CopierSpec, options ChangeOptions) (Copier, error)
	// CleanCopiers deletes the containers that the copies of an owner left, as
	// when the panel stops in the middle. None of them can be running.
	CleanCopiers(ctx context.Context, owner string) error
	// VolumeAccess says why each volume is only for who has access to the
	// server: it is a path of it, or it is of a container with that access. One
	// that is not in the answer is for everybody.
	VolumeAccess(ctx context.Context, names []string) (map[string][]string, error)
	// VolumeUsers lists the containers that run with some volumes, apart from
	// the panel. It fails with ErrConflict when one of them cannot stop, because
	// Docker would delete it.
	VolumeUsers(ctx context.Context, volumes []string) (ids []string, err error)
	// StopUsers stops some containers, and StartUsers starts them again, in the
	// order that their stack says. One that does not exist anymore, or that is
	// already as it has to be, is not an error.
	StopUsers(ctx context.Context, ids []string) error
	StartUsers(ctx context.Context, ids []string) error
}

// The folders of a copier.
const (
	// CopierVolume has the volume.
	CopierVolume = "/volume"
	// CopierFolder has the folder of the server.
	CopierFolder = "/place"
	// CopierJob is for the files of the job, as its keys. With a volume, it is in
	// the memory of the server, and it only has room for some small files.
	CopierJob = "/job"
	// CopierEmpty is a folder that has nothing.
	CopierEmpty = "/empty"
)

// CopierSpec is what a copier can use.
//
// Whoever writes in a volume can change one of its folders for a link while a
// program goes through it, and the program follows the link. So a copier has one
// volume at most, and with it nothing that the people of that volume cannot see:
// not the folder of the server, nor another volume, nor a key. It has no network
// either: only the panel receives what it reads.
type CopierSpec struct {
	Image string
	// Owner is the panel that opens it. Another one can use the same server, and
	// neither deletes the containers of the other.
	Owner string
	// Volume is the one that it copies, or empty. With Create, it creates the
	// volume if it does not exist, with these labels.
	Volume string
	Create bool
	Labels map[string]string
	// Write lets it write in the volume, or in the folder, with the owner of each
	// file.
	Write bool
	// Folder is a path of the server, which has to exist, or empty. It is not for
	// a copier with a volume.
	Folder string
	// Network lets it reach other servers. It is not for a copier with a volume.
	Network bool
}

// ErrCopier says that a copier has a volume, and something that it cannot have
// with it.
var ErrCopier = errors.New("docker: the container of a volume cannot have a folder of the server, nor a network")

// Copier is a container with rsync.
type Copier interface {
	// ID is the identifier of the container.
	ID() string
	// Run runs a program, and returns its exit code and the end of what it wrote
	// in its error output. input is what the program reads. line receives each
	// line of the other output, and each time that the program writes over the
	// same one.
	Run(ctx context.Context, command []string, input string, line func(text string)) (code int, problems string, err error)
	// Stream is Run for a program that reads or writes data of any size. Without
	// an input, the program has none. It fails when it cannot read the input.
	Stream(ctx context.Context, command []string, input io.Reader, output io.Writer) (code int, problems string, err error)
	// Put writes a file that only root reads. It creates its folder. It is not
	// for a copier with a volume.
	Put(ctx context.Context, path string, content io.Reader, size int64) error
	// Archive returns what a folder has, as an archive without compression.
	Archive(ctx context.Context, folder string) (io.ReadCloser, error)
	// Extract writes an archive in a folder, with the owner of each file.
	Extract(ctx context.Context, folder string, content io.Reader) error
	// Close deletes the container, and with it everything that runs inside.
	Close()
}
