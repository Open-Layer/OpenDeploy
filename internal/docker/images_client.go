package docker

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// progressEvery limits how often the download of a layer reports.
const progressEvery = 200 * time.Millisecond

// PullImage downloads an image and sends its progress.
func (c *Client) PullImage(ctx context.Context, reference string, send func(PullProgress) error) error {
	response, err := c.api.ImagePull(ctx, reference, client.ImagePullOptions{})
	if err != nil {
		if errdefs.IsPermissionDenied(err) {
			return fmt.Errorf("%w: %v", ErrDenied, err)
		}
		return translate(err)
	}
	defer func() { _ = response.Close() }()

	type last struct {
		step string
		at   time.Time
	}
	reported := map[string]last{}
	for message, err := range response.JSONMessages(ctx) {
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return translate(err)
		}
		if message.Error != nil {
			return pullError(message.Error.Message)
		}
		step := stepOf(message.Status)
		if step == "" || message.ID == "" {
			continue
		}
		previous := reported[message.ID]
		if previous.step == step && time.Since(previous.at) < progressEvery {
			continue
		}
		reported[message.ID] = last{step: step, at: time.Now()}
		progress := PullProgress{Layer: message.ID, Step: step}
		if message.Progress != nil {
			progress.Current, progress.Total = message.Progress.Current, message.Progress.Total
		}
		if err := send(progress); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// pullError reads the reason of a download that failed after it started.
// Then Docker only sends a text, and not the kind of the error.
func pullError(text string) error {
	kind := ErrFailed
	switch lower := strings.ToLower(text); {
	case strings.Contains(lower, "unauthorized"), strings.Contains(lower, "denied"), strings.Contains(lower, "authentication required"):
		kind = ErrDenied
	case strings.Contains(lower, "not found"), strings.Contains(lower, "manifest unknown"), strings.Contains(lower, "does not exist"):
		kind = ErrNotFound
	}
	return fmt.Errorf("%w: %s", kind, text)
}

// stepOf reads the text that Docker writes about a layer. It is empty for a
// text that is not about one.
func stepOf(status string) string {
	if strings.HasPrefix(status, "Retrying") {
		return PullWaiting
	}
	switch status {
	case "Pulling fs layer", "Waiting":
		return PullWaiting
	case "Downloading":
		return PullDownloading
	case "Verifying Checksum", "Download complete":
		return PullVerifying
	case "Extracting":
		return PullExtracting
	case "Pull complete", "Already exists":
		return PullDone
	}
	return ""
}
