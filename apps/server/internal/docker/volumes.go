package docker

import (
	"context"
	"time"
)

// Volumes is what the panel needs to manage volumes.
type Volumes interface {
	// Volumes lists the volumes.
	Volumes(ctx context.Context) ([]Volume, error)
	// VolumeSizes measures the volumes, in bytes, by their name. It can take
	// a while when they are large.
	VolumeSizes(ctx context.Context) (map[string]int64, error)
	// Volume describes a volume.
	Volume(ctx context.Context, name string) (Volume, error)
	// CreateVolume creates a volume.
	CreateVolume(ctx context.Context, spec VolumeSpec, options ChangeOptions) error
	// RemoveVolume deletes a volume that no container uses, with its data.
	RemoveVolume(ctx context.Context, name string, options ChangeOptions) error
}

// Volume is a place where containers keep data.
type Volume struct {
	Name string
	// Anonymous says that nobody gave it a name: its name is a long number.
	Anonymous  bool
	Driver     string
	Mountpoint string
	Scope      string
	Created    time.Time
	Labels     map[string]string
	Options    map[string]string
	Project    string
	// UsedBy are the names of the containers that use it.
	UsedBy []string
	// OnHost says that it is a path or a device of the server.
	OnHost bool
	// Panel says that it holds the data of the panel.
	Panel bool
	// Internal says that it is of the panel, of its proxy or of its builds. No
	// copy has it.
	Internal bool
}

// VolumeSpec is what a person decides about a volume.
type VolumeSpec struct {
	Name    string
	Driver  string
	Options map[string]string
	Labels  map[string]string
}
