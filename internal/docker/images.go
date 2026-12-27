package docker

import "context"

// Images is what the panel needs to manage images.
type Images interface {
	// PullImage downloads an image and sends its progress. It returns when
	// the image is in the engine.
	PullImage(ctx context.Context, reference string, send func(PullProgress) error) error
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
