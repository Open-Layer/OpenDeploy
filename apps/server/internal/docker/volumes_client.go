package docker

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

var longID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// volumesIn returns the names of the volumes of a container.
func volumesIn(item container.Summary) []string {
	var out []string
	for _, m := range item.Mounts {
		if m.Type == mount.TypeVolume {
			out = append(out, m.Name)
		}
	}
	return out
}

func (c *Client) volumeOf(ctx context.Context, v volume.Volume, usedBy []string) Volume {
	out := Volume{
		Name:       v.Name,
		Anonymous:  longID.MatchString(v.Name),
		Driver:     v.Driver,
		Mountpoint: v.Mountpoint,
		Scope:      v.Scope,
		Created:    parseTime(v.CreatedAt),
		Labels:     v.Labels,
		Options:    v.Options,
		Project:    v.Labels[composeProject],
		UsedBy:     usedBy,
		OnHost:     onHost(v.Driver, v.Options),
	}
	// Not knowing is not a reason to fail: this is only for showing it.
	// Docker does not delete a volume that the panel uses.
	if own, err := c.panelVolumes(ctx); err == nil {
		out.Panel = slices.Contains(own, v.Name)
	}
	out.Internal = out.Panel || ofThePanel(v.Name)
	return out
}

// Volumes lists the volumes.
func (c *Client) Volumes(ctx context.Context) ([]Volume, error) {
	result, err := c.api.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, translate(err)
	}
	usedBy, err := c.usage(ctx, volumesIn)
	if err != nil {
		return nil, err
	}
	out := make([]Volume, 0, len(result.Items))
	for _, item := range result.Items {
		out = append(out, c.volumeOf(ctx, item, usedBy[item.Name]))
	}
	slices.SortFunc(out, func(a, b Volume) int {
		// The ones without a name go last.
		if a.Anonymous != b.Anonymous {
			if a.Anonymous {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

// VolumeSizes measures the volumes.
func (c *Client) VolumeSizes(ctx context.Context) (map[string]int64, error) {
	result, err := c.api.DiskUsage(ctx, client.DiskUsageOptions{Volumes: true, Verbose: true})
	if err != nil {
		return nil, translate(err)
	}
	out := map[string]int64{}
	for _, item := range result.Volumes.Items {
		// Docker writes -1 for a driver that does not say.
		if item.UsageData != nil && item.UsageData.Size >= 0 {
			out[item.Name] = item.UsageData.Size
		}
	}
	return out, nil
}

// Volume describes a volume.
func (c *Client) Volume(ctx context.Context, name string) (Volume, error) {
	result, err := c.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	if err != nil {
		return Volume{}, translate(err)
	}
	usedBy, err := c.usage(ctx, volumesIn)
	if err != nil {
		return Volume{}, err
	}
	return c.volumeOf(ctx, result.Volume, usedBy[result.Volume.Name]), nil
}

// CreateVolume creates a volume. Docker answers with the one that exists when
// the name is in use, so this looks for it first.
func (c *Client) CreateVolume(ctx context.Context, spec VolumeSpec, options ChangeOptions) error {
	if err := joinsStack(spec.Labels, nil, options); err != nil {
		return err
	}
	return c.createVolume(ctx, spec, options)
}

func (c *Client) createVolume(ctx context.Context, spec VolumeSpec, options ChangeOptions) error {
	if onHost(spec.Driver, spec.Options) && !options.AllowHostAccess {
		return &HostAccessError{Reasons: []string{HostVolume}}
	}
	if ofThePanel(spec.Name) && !options.AllowHostAccess {
		return &HostAccessError{Reasons: []string{HostPanel}}
	}
	if _, err := c.api.VolumeInspect(ctx, spec.Name, client.VolumeInspectOptions{}); err == nil {
		return fmt.Errorf("%w: a volume with the name %s exists", ErrNameTaken, spec.Name)
	}
	_, err := c.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: spec.Name, Driver: spec.Driver, DriverOpts: spec.Options, Labels: spec.Labels})
	return translate(err)
}

// RemoveVolume deletes a volume. The ones of the panel can have the only copy of
// something, as the keys of the proxy.
func (c *Client) RemoveVolume(ctx context.Context, name string, options ChangeOptions) error {
	if ofThePanel(name) && !options.AllowHostAccess {
		return &HostAccessError{Reasons: []string{HostPanel}}
	}
	_, err := c.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{})
	return translate(err)
}
