package docker

import (
	"context"
	"time"
)

// Images is what the panel needs to manage images. An image is named by its
// identifier or by one of its names, as "nginx:alpine".
type Images interface {
	// Images lists the images, also the ones without a name.
	Images(ctx context.Context) ([]ImageSummary, error)
	// Image describes an image.
	Image(ctx context.Context, id string) (Image, error)
	// PullImage downloads an image and sends its progress. It returns when
	// the image is in the engine. The credentials are the ones of its
	// registry, or nil.
	PullImage(ctx context.Context, reference string, credentials *Credentials, options ChangeOptions, send func(PullProgress) error) error
	// TagImage gives an image another name, which the image that had it
	// loses. It fails with ErrNameReserved when a container with access to
	// the server uses that name, and the options do not allow that access.
	TagImage(ctx context.Context, id, reference string, options ChangeOptions) error
	// ReserveImages keeps the names of some images until release is called:
	// meanwhile, nobody without access to the server can give them to another
	// image. It is for the time between the download of an image and the
	// container that uses it, which protects the name from then on.
	ReserveImages(references []string) (release func())
	// RemoveImage takes a name away from an image. With its identifier, or
	// with its last name, it deletes the image. force deletes one that has
	// several names, or that stopped containers use.
	RemoveImage(ctx context.Context, id string, force bool) (ImageRemoval, error)
}

// The steps of the download of a layer of an image.
const (
	PullWaiting     = "waiting"
	PullDownloading = "downloading"
	PullVerifying   = "verifying"
	PullExtracting  = "extracting"
	PullDone        = "done"
)

// PullSteps lists the steps of the download of a layer.
var PullSteps = []string{PullWaiting, PullDownloading, PullVerifying, PullExtracting, PullDone}

// PullProgress is the progress of a layer of an image.
type PullProgress struct {
	Layer string
	Step  string
	// Current and Total are bytes. They are zero when the step has no
	// progress.
	Current int64
	Total   int64
}

// ImageSummary is an image in a list.
type ImageSummary struct {
	ID string
	// Tags are its names. An image without any is a dangling one.
	Tags    []string
	Digests []string
	Created time.Time
	Size    int64
	// UsedBy are the names of the containers that use it.
	UsedBy []string
}

// Image describes an image.
type Image struct {
	ImageSummary
	Platform string
	Author   string

	Entrypoint []string
	Command    []string
	Env        []EnvVar
	WorkingDir string
	User       string
	// Ports are the ones that it says that it uses, as "80/tcp".
	Ports []string
	// Volumes are the paths where it keeps data.
	Volumes []string
	Labels  map[string]string
	Layers  []ImageLayer
}

// ImageLayer is a step of the construction of an image.
type ImageLayer struct {
	Created time.Time
	// Command is what made the layer. It can have values of the
	// environment of the image.
	Command string
	Size    int64
}

// ImageRemoval says what taking an image away did.
type ImageRemoval struct {
	// Untagged are the names that the engine does not have anymore.
	Untagged []string
	// Deleted says whether the image itself is gone.
	Deleted bool
}
