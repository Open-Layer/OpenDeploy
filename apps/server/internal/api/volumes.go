package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/files"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// Volume is a place where containers keep data.
type Volume struct {
	Name       string            `json:"name"`
	Anonymous  bool              `json:"anonymous" doc:"Whether nobody gave it a name. Then its name is a long number."`
	Driver     string            `json:"driver"`
	Mountpoint string            `json:"mountpoint" doc:"Where it is in the server."`
	Scope      string            `json:"scope"`
	Created    *time.Time        `json:"createdAt" doc:"Null when its driver does not say."`
	Labels     map[string]string `json:"labels" doc:"Their values are empty for a user without the permission secrets.read."`
	Options    map[string]string `json:"options" doc:"The options of its driver. For a user without the permission secrets.read, only type, device and size have their values."`
	Stack      string            `json:"stack" doc:"The name of the stack that has the volume, or nothing."`
	UsedBy     []string          `json:"usedBy" doc:"The names of the containers that use it."`
	OnHost     bool              `json:"onHost" doc:"Whether it is a path or a device of the server, or could be one. A container that uses it needs the permission host.access."`
	Panel      bool              `json:"panel" doc:"Whether it holds the data of the panel."`
	Internal   bool              `json:"internal" doc:"Whether it is of the panel or of its proxy. No backup of volumes can have it."`
}

// NewVolume is what a person decides about a volume.
type NewVolume struct {
	Name    string            `json:"name" pattern:"^[a-zA-Z0-9][a-zA-Z0-9_.-]+$" maxLength:"255" example:"site-data"`
	Driver  string            `json:"driver,omitempty" maxLength:"255" doc:"Without it, local."`
	Options map[string]string `json:"options,omitempty" doc:"The options of the driver. They need the permission host.access, except the ones that are known to be of memory or of a folder of another server."`
	Labels  map[string]string `json:"labels,omitempty"`
}

// VolumeSizes are the sizes of the volumes.
type VolumeSizes struct {
	Sizes map[string]int64 `json:"sizes" doc:"In bytes, by the name of the volume. The volumes of some drivers have no size."`
}

func volumeFrom(v docker.Volume, secrets bool) Volume {
	out := Volume{
		Name: v.Name, Anonymous: v.Anonymous, Driver: v.Driver, Mountpoint: v.Mountpoint, Scope: v.Scope, Created: moment(v.Created),
		Labels: labels(v.Labels, secrets), Stack: v.Project, UsedBy: list(v.UsedBy), OnHost: v.OnHost, Panel: v.Panel, Internal: v.Internal,
	}
	out.Options = pairs(v.Options, func(name string) bool {
		return secrets || name == "type" || name == "device" || name == "size"
	})
	// The options of mount go together in this one, and for a shared folder
	// of Windows they have the password.
	if options, ok := out.Options["o"]; ok {
		out.Options["o"] = hidePassword(options)
	}
	return out
}

type volumeInput struct {
	Name string `path:"name" doc:"The name of the volume."`
}

// VolumeEntry is something that a folder of a volume has.
type VolumeEntry struct {
	Name    string    `json:"name"`
	Kind    string    `json:"kind" enum:"folder,file,link,other"`
	Size    int64     `json:"size" doc:"In bytes. Only for a file."`
	Changed time.Time `json:"changedAt"`
	Mode    string    `json:"mode" example:"0644" doc:"Its permissions, in octal."`
	User    int64     `json:"user" doc:"The number of its owner."`
	Group   int64     `json:"group"`
	Target  string    `json:"target" doc:"Where a link goes. The panel does not follow it."`
}

// VolumeFolder is what a folder of a volume has.
type VolumeFolder struct {
	Path    string        `json:"path"`
	Entries []VolumeEntry `json:"entries" doc:"First the folders, and each group by its names."`
	More    bool          `json:"more" doc:"Whether the folder has more than what an answer can have."`
}

// VolumeFile is the start of a file of a volume.
type VolumeFile struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size" doc:"In bytes."`
	Changed time.Time `json:"changedAt"`
	Text    string    `json:"text" doc:"At most its first 512 KiB."`
	Binary  bool      `json:"binary" doc:"Whether it is not text. Then text is empty."`
	Cut     bool      `json:"cut" doc:"Whether the file has more than the answer."`
}

type volumePathInput struct {
	Name string `path:"name" doc:"The name of the volume."`
	Path string `query:"path" maxLength:"4096" example:"/config/app.conf" doc:"From the main folder of the volume, which is /."`
}

// filesTime is for the first time, when the server builds the image that reads.
const filesTime = 3 * time.Minute

func (in *volumePathInput) place(ctx context.Context) files.Place {
	return files.Place{Volume: in.Name, Path: in.Path, Access: can(ctx, rbac.HostAccess)}
}

func filesError(err error) error {
	switch {
	case errors.Is(err, files.ErrMissing):
		return spec.NotFound("volume_file.not_found", "the volume does not have this path")
	case errors.Is(err, files.ErrNotFolder):
		return spec.Conflict("volume_file.not_a_folder", "it is not a folder")
	case errors.Is(err, files.ErrNotFile):
		return spec.Conflict("volume_file.not_a_file", "it is not a file")
	case errors.Is(err, files.ErrFailed):
		// What the program said names files of the volume, so it does not go to
		// the log.
		return &spec.Error{Status: http.StatusBadGateway, Code: "volume_file.failed", Detail: err.Error(), Err: files.ErrFailed, Quiet: true}
	case errors.Is(err, docker.ErrBuild):
		return spec.Conflict("backup.image", docker.Message(err))
	}
	return dockerError(err, kindVolume)
}

// registerFiles has what a person sees of the files of a volume. Whoever can open
// a terminal in the container of the volume already sees them.
func registerFiles(reg *spec.Registry, deps Dependencies) {
	const about = " A container without a network reads it, and nothing can change in the volume. " +
		"A volume with access to the server needs the permission `host.access` too, and nobody reads the ones of the panel."

	spec.Handle(reg, spec.Operation{
		ID: "volumes.files", Method: http.MethodGet, Path: onServer + "/volumes/{name}/files", Tag: tagVolumes, Permission: string(rbac.ContainersExec),
		Timeout: filesTime,
		Summary: "Lists what a folder of a volume has.", Description: "The first time, the server builds the image that reads." + about,
	}, func(ctx context.Context, in *volumePathInput) (VolumeFolder, error) {
		found, more, err := on(ctx).Files.List(ctx, in.place(ctx))
		if err != nil {
			return VolumeFolder{}, filesError(err)
		}
		out := VolumeFolder{Path: files.Clean(in.Path), Entries: make([]VolumeEntry, 0, len(found)), More: more}
		for _, e := range found {
			out.Entries = append(out.Entries, VolumeEntry{Name: e.Name, Kind: e.Kind, Size: e.Size, Changed: e.Changed, Mode: e.Mode, User: e.UID, Group: e.GID, Target: e.Target})
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "volumes.file", Method: http.MethodGet, Path: onServer + "/volumes/{name}/file", Tag: tagVolumes, Permission: string(rbac.ContainersExec),
		Timeout: filesTime,
		Summary: "Reads a file of a volume, when it is text.", Description: "The audit log says who did it." + about,
	}, func(ctx context.Context, in *volumePathInput) (VolumeFile, error) {
		found, err := on(ctx).Files.Read(ctx, in.place(ctx))
		err = filesError(err)
		deps.Audit.Now(ctx, audit.ActionFile, err, "volume", in.Name, "file", files.Clean(in.Path))
		if err != nil {
			return VolumeFile{}, err
		}
		return VolumeFile{Path: files.Clean(in.Path), Size: found.Size, Changed: found.Changed, Text: found.Content, Binary: found.Binary, Cut: found.Cut}, nil
	})

	spec.Download(reg, spec.Operation{
		ID: "volumes.download", Method: http.MethodGet, Path: onServer + "/volumes/{name}/download", Tag: tagVolumes, Permission: string(rbac.ContainersExec),
		Summary: "Downloads a file of a volume.", Description: "The audit log says who did it." + about,
	}, func(ctx context.Context, in *volumePathInput, begin func(name string, size int64) io.Writer) error {
		noted := func(err error) {
			deps.Audit.Now(ctx, audit.ActionDownload, err, "volume", in.Name, "file", files.Clean(in.Path))
		}
		started := false
		err := filesError(on(ctx).Files.Download(ctx, in.place(ctx), func(e files.Entry) io.Writer {
			started = true
			noted(nil)
			return begin(e.Name, e.Size)
		}))
		if !started {
			noted(err)
		}
		return err
	})
}

func registerVolumes(reg *spec.Registry, deps Dependencies) {
	read, write := string(rbac.ResourcesRead), string(rbac.ResourcesWrite)

	spec.Handle(reg, spec.Operation{
		ID: "volumes.list", Method: http.MethodGet, Path: onServer + "/volumes", Tag: tagVolumes, Permission: read,
		Summary: "Lists the volumes.",
	}, func(ctx context.Context, _ *struct{}) ([]Volume, error) {
		volumes, err := on(ctx).Engine.Volumes(ctx)
		if err != nil {
			return nil, dockerError(err, kindVolume)
		}
		out := make([]Volume, 0, len(volumes))
		for _, v := range volumes {
			out = append(out, volumeFrom(v, can(ctx, rbac.SecretsRead)))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "volumes.sizes", Method: http.MethodGet, Path: onServer + "/system/volume-sizes", Tag: tagVolumes, Permission: read,
		Timeout:     2 * time.Minute,
		Summary:     "Measures the volumes.",
		Description: "Docker goes through their files each time, so it can take a while.",
	}, func(ctx context.Context, _ *struct{}) (VolumeSizes, error) {
		sizes, err := on(ctx).Engine.VolumeSizes(ctx)
		if err != nil {
			return VolumeSizes{}, dockerError(err, kindVolume)
		}
		if sizes == nil {
			sizes = map[string]int64{}
		}
		return VolumeSizes{Sizes: sizes}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "volumes.get", Method: http.MethodGet, Path: onServer + "/volumes/{name}", Tag: tagVolumes, Permission: read,
		Summary: "Describes a volume.",
	}, func(ctx context.Context, in *volumeInput) (Volume, error) {
		v, err := on(ctx).Engine.Volume(ctx, in.Name)
		if err != nil {
			return Volume{}, dockerError(err, kindVolume)
		}
		return volumeFrom(v, can(ctx, rbac.SecretsRead)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "volumes.create", Method: http.MethodPost, Path: onServer + "/volumes", Tag: tagVolumes, Permission: write, Status: http.StatusCreated,
		Summary: "Creates a volume.",
	}, func(ctx context.Context, in *struct{ Body NewVolume }) (Volume, error) {
		wanted := docker.VolumeSpec{Name: in.Body.Name, Driver: in.Body.Driver, Options: in.Body.Options, Labels: in.Body.Labels}
		err := on(ctx).Engine.CreateVolume(ctx, wanted, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "volume.create", "volume", wanted.Name, "failed", err != nil)
		if err != nil {
			return Volume{}, dockerError(err, kindVolume)
		}
		v, err := on(ctx).Engine.Volume(ctx, wanted.Name)
		if err != nil {
			return Volume{}, dockerError(err, kindVolume)
		}
		return volumeFrom(v, can(ctx, rbac.SecretsRead)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "volumes.delete", Method: http.MethodDelete, Path: onServer + "/volumes/{name}", Tag: tagVolumes, Permission: write,
		Timeout: 2 * time.Minute,
		Summary: "Deletes a volume and its data.",
		Description: "It cannot be undone. Docker refuses to delete a volume that a container uses, also when the container is stopped. " +
			"The ones where the panel keeps something of its own need the permission `host.access`.",
	}, func(ctx context.Context, in *volumeInput) (spec.None, error) {
		err := on(ctx).Engine.RemoveVolume(ctx, in.Name, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "volume.delete", "volume", in.Name, "failed", err != nil)
		return spec.None{}, dockerError(err, kindVolume)
	})
}
