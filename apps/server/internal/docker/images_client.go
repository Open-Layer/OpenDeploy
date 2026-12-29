package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// Images lists the images.
func (c *Client) Images(ctx context.Context) ([]ImageSummary, error) {
	result, err := c.api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, translate(err)
	}
	usedBy, err := c.usage(ctx, func(item container.Summary) []string { return []string{item.ImageID} })
	if err != nil {
		return nil, err
	}
	out := make([]ImageSummary, 0, len(result.Items))
	for _, item := range result.Items {
		out = append(out, ImageSummary{
			ID:      item.ID,
			Tags:    realNames(item.RepoTags),
			Digests: realNames(item.RepoDigests),
			Created: time.Unix(item.Created, 0).UTC(),
			Size:    item.Size,
			UsedBy:  usedBy[item.ID],
		})
	}
	slices.SortFunc(out, func(a, b ImageSummary) int {
		// The ones without a name go last.
		return cmp.Or(cmp.Compare(min(len(b.Tags), 1), min(len(a.Tags), 1)), cmp.Compare(firstOf(a.Tags), firstOf(b.Tags)), b.Created.Compare(a.Created))
	})
	return out, nil
}

// realNames leaves out what some versions of Docker write for an image
// without a name, as "<none>:<none>".
func realNames(names []string) []string {
	out := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return strings.Contains(name, "<none>") })
	slices.Sort(out)
	return out
}

func firstOf(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// usage says which containers use each resource. of returns the resources of
// a container.
func (c *Client) usage(ctx context.Context, of func(item container.Summary) []string) (map[string][]string, error) {
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, translate(err)
	}
	out := map[string][]string{}
	for _, item := range list.Items {
		name := c.summaryOf(item).Name
		for _, resource := range of(item) {
			if resource != "" && !slices.Contains(out[resource], name) {
				out[resource] = append(out[resource], name)
			}
		}
	}
	for _, names := range out {
		slices.Sort(names)
	}
	return out, nil
}

// Image describes an image.
func (c *Client) Image(ctx context.Context, id string) (Image, error) {
	result, err := c.api.ImageInspect(ctx, id)
	if err != nil {
		return Image{}, translate(err)
	}
	usedBy, err := c.usage(ctx, func(item container.Summary) []string { return []string{item.ImageID} })
	if err != nil {
		return Image{}, err
	}
	history, err := c.api.ImageHistory(ctx, id)
	if err != nil {
		return Image{}, translate(err)
	}

	out := Image{
		ImageSummary: ImageSummary{
			ID: result.ID, Tags: realNames(result.RepoTags), Digests: realNames(result.RepoDigests), Created: parseTime(result.Created),
			Size: result.Size, UsedBy: usedBy[result.ID],
		},
		Platform: strings.Trim(strings.Join([]string{result.Os, result.Architecture, result.Variant}, "/"), "/"),
		Author:   result.Author,
	}
	if config := result.Config; config != nil {
		out.Entrypoint, out.Command = config.Entrypoint, config.Cmd
		out.WorkingDir, out.User, out.Labels = config.WorkingDir, config.User, config.Labels
		out.Ports = slices.Sorted(maps.Keys(config.ExposedPorts))
		out.Volumes = slices.Sorted(maps.Keys(config.Volumes))
		for _, entry := range config.Env {
			name, value, _ := strings.Cut(entry, "=")
			out.Env = append(out.Env, EnvVar{Name: name, Value: value})
		}
	}
	for _, item := range history.Items {
		out.Layers = append(out.Layers, ImageLayer{Created: time.Unix(item.Created, 0).UTC(), Command: item.CreatedBy, Size: item.Size})
	}
	return out, nil
}

// TagImage gives an image another name.
//
// A container that is created again, as in an upgrade, uses the image that has
// its name by then. So whoever cannot give a container access to the server
// cannot choose the image of one that has it either.
func (c *Client) TagImage(ctx context.Context, id, reference string, options ChangeOptions) error {
	if err := c.mayTake(ctx, reference, options); err != nil {
		return err
	}
	_, err := c.api.ImageTag(ctx, client.ImageTagOptions{Source: id, Target: reference})
	return translate(err)
}

// ReserveImages keeps the names of some images for whoever is about to use
// them.
func (c *Client) ReserveImages(references []string) (release func()) {
	add := func(count int) {
		c.changingMu.Lock()
		defer c.changingMu.Unlock()
		for _, reference := range references {
			name := canonicalName(reference)
			if c.reserved[name] += count; c.reserved[name] <= 0 {
				delete(c.reserved, name)
			}
		}
	}
	add(1)
	return sync.OnceFunc(func() { add(-1) })
}

// mayTake fails when a change would give to an image a name that it must not
// have.
func (c *Client) mayTake(ctx context.Context, reference string, options ChangeOptions) error {
	if options.AllowHostAccess {
		return nil
	}
	if RegistryOf(reference) == "localhost" && c.api.podman(ctx) {
		// These are the images that somebody built in the server, as the one of the
		// panel. The units of systemd start them again by their name.
		return ErrNameReserved
	}
	c.changingMu.Lock()
	taken := c.reserved[canonicalName(reference)] > 0
	c.changingMu.Unlock()
	if taken {
		return ErrNameReserved
	}
	reserved, err := c.reservedName(ctx, reference)
	if err != nil {
		return err
	}
	if reserved {
		return ErrNameReserved
	}
	return nil
}

// reservedName says whether a container with access to the server was created
// with the name of an image. The one of the panel has that access.
func (c *Client) reservedName(ctx context.Context, reference string) (bool, error) {
	wanted := canonicalName(reference)
	list, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return false, translate(err)
	}
	for _, item := range list.Items {
		// Docker shows the identifier of the image when another one has the
		// name now.
		if canonicalName(item.Image) != wanted && !strings.HasPrefix(item.Image, "sha256:") {
			continue
		}
		result, err := c.api.ContainerInspect(ctx, item.ID, client.ContainerInspectOptions{})
		err = translate(err)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		found := result.Container
		if found.Config == nil || canonicalName(found.Config.Image) != wanted {
			continue
		}
		reasons, err := c.hostAccess(ctx, found.ID, found.HostConfig)
		if err != nil {
			return false, err
		}
		if len(reasons) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// RemoveImage takes a name away from an image, or deletes it.
func (c *Client) RemoveImage(ctx context.Context, id string, force bool) (ImageRemoval, error) {
	result, err := c.api.ImageRemove(ctx, id, client.ImageRemoveOptions{Force: force, PruneChildren: true})
	if err != nil {
		return ImageRemoval{}, translate(err)
	}
	var out ImageRemoval
	for _, item := range result.Items {
		if item.Deleted != "" {
			out.Deleted = true
		}
		if item.Untagged != "" && !strings.Contains(item.Untagged, "@") {
			out.Untagged = append(out.Untagged, item.Untagged)
		}
	}
	return out, nil
}

// progressEvery limits how often the download of a layer reports.
const progressEvery = 200 * time.Millisecond

// isSure says whether nobody without access to the server could have given its
// name to an image that is there, with its identifier.
func (c *Client) isSure(ctx context.Context, reference, id string) (bool, error) {
	if strings.HasPrefix(reference, "sha256:") || strings.Contains(reference, "@") || longID.MatchString(reference) {
		// It is not a name.
		return true, nil
	}
	if RegistryOf(reference) == "localhost" && c.api.podman(ctx) {
		// See mayTake.
		return true, nil
	}
	c.changingMu.Lock()
	downloaded := c.downloaded[canonicalName(reference)]
	c.changingMu.Unlock()
	if downloaded != "" && downloaded == id {
		return true, nil
	}
	return c.reservedName(ctx, reference)
}

// PullImage downloads an image and sends its progress. The image gets the
// name, so the rule of TagImage is also for this.
func (c *Client) PullImage(ctx context.Context, reference string, credentials *Credentials, options ChangeOptions, send func(PullProgress) error) error {
	if err := c.mayTake(ctx, reference, options); err != nil {
		return err
	}
	if !options.AllowHostAccess {
		return c.pull(ctx, reference, credentials, send)
	}
	defer c.ReserveImages([]string{reference})()
	if err := c.pull(ctx, reference, credentials, send); err != nil {
		return err
	}
	// Without the identifier, the name only is not a sure one.
	if image, err := c.imageDefaults(ctx, reference); err == nil {
		c.changingMu.Lock()
		defer c.changingMu.Unlock()
		c.downloaded[canonicalName(reference)] = image.id
	}
	return nil
}

func (c *Client) pull(ctx context.Context, reference string, credentials *Credentials, send func(PullProgress) error) error {
	auth, err := encodeAuth(credentials)
	if err != nil {
		return fmt.Errorf("docker: %w", err)
	}
	// A registry does not say whether an image is private or does not exist.
	// Without credentials, "denied" means one of the two.
	refused := func(err error) error {
		if credentials == nil && errors.Is(err, ErrDenied) {
			return fmt.Errorf("%w: %s", ErrNotFound, Message(err))
		}
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	ctx, again := perMessage(ctx)
	silent := time.AfterFunc(pullSilence, func() { cancel(errSilentPull) })
	defer silent.Stop()
	response, err := c.api.ImagePull(ctx, reference, client.ImagePullOptions{RegistryAuth: auth})
	if errors.Is(context.Cause(ctx), errSilentPull) {
		return errSilentPull
	}
	if err != nil {
		return refused(registryError(err))
	}
	defer func() { _ = response.Close() }()

	type last struct {
		step string
		at   time.Time
	}
	reported := map[string]last{}
	for message, err := range response.JSONMessages(ctx) {
		if errors.Is(context.Cause(ctx), errSilentPull) {
			return errSilentPull
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return translate(err)
		}
		silent.Reset(pullSilence)
		again()
		if message.Error != nil {
			return refused(fmt.Errorf("%w: %s", registryKind(message.Error.Message), message.Error.Message))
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
	if errors.Is(context.Cause(ctx), errSilentPull) {
		return errSilentPull
	}
	return ctx.Err()
}

// pullSilence is how long a download can say nothing. It is not how long it can
// take: Docker says how each layer goes many times each second.
var pullSilence = 10 * time.Minute

var errSilentPull = fmt.Errorf("%w: the registry does not answer", ErrFailed)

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
