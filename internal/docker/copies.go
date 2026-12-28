package docker

import (
	"context"
	"errors"
	"io"
)

// ErrNoFolder says that the server does not have a folder that a copy needs.
var ErrNoFolder = errors.New("docker: the server does not have the folder")

// Copies is what the panel needs to copy the data of the volumes. rsync does
// it, in a container that exists while a copy runs. See
// docs/adr/0014-backups.md.
type Copies interface {
	// CopierImage returns the identifier of the image that has rsync. known is
	// the one of the last time, or empty: without it, the engine builds the
	// image. Nobody can put another one in its place, because the panel calls it
	// by its identifier and not by a name.
	CopierImage(ctx context.Context, known string) (string, error)
	// OpenCopier starts a container with some volumes. Somebody has to close it.
	// The options only speak about the volumes: whoever calls it answers for the
	// folders of the server. It never takes a volume of the panel itself.
	OpenCopier(ctx context.Context, spec CopierSpec, options ChangeOptions) (Copier, error)
	// CleanCopiers deletes the containers that a copy of an owner left, as when the panel
	// stops in the middle. None of them can be running.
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
	// CopierData has what is copied: each volume is in the folder with its name
	// inside of CopierVolumes.
	CopierData    = "/copy"
	CopierVolumes = CopierData + "/volumes"
	// CopierFolders has the folders of the server, by their position.
	CopierFolders = "/places"
	// CopierJob is for the files of the job, as its keys. It has an empty folder
	// with the name of CopierEmpty.
	CopierJob   = "/job"
	CopierEmpty = CopierJob + "/empty"
)

// CopierSpec is what a copier can use.
type CopierSpec struct {
	Image string
	// Owner is the panel that opens it. Another one can use the same server, and
	// neither deletes the containers of the other.
	Owner   string
	Volumes []string
	// Create are the volumes that it creates if they do not exist, with their
	// labels.
	Create map[string]map[string]string
	// Write lets it write in the volumes, with the owner of each file.
	Write bool
	// Folders are paths of the server, where it can write. They have to exist.
	Folders []string
	// Network lets it reach other servers.
	Network bool
}

// Copier is a container with rsync.
type Copier interface {
	// Run runs a program, and returns its exit code and the end of what it wrote
	// in its error output. line receives each line of the other output, and each
	// time that the program writes over the same one.
	Run(ctx context.Context, command []string, line func(text string)) (code int, problems string, err error)
	// Put writes a file that only root reads. It creates its folder.
	Put(ctx context.Context, path string, content io.Reader, size int64) error
	// Archive returns what a folder has, as an archive without compression.
	Archive(ctx context.Context, folder string) (io.ReadCloser, error)
	// Extract writes an archive in a folder, with the owner of each file.
	Extract(ctx context.Context, folder string, content io.Reader) error
	// Close deletes the container, and with it everything that runs inside.
	Close()
}
