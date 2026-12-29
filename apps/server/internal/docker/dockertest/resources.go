package dockertest

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// Images lists StoredImages.
func (f *Fake) Images(ctx context.Context) ([]docker.ImageSummary, error) {
	if err := f.call(ctx, "Images"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.ImageSummary
	for _, image := range f.StoredImages {
		out = append(out, image.ImageSummary)
	}
	return out, nil
}

func (f *Fake) image(id string) (int, error) {
	at := slices.IndexFunc(f.StoredImages, func(image docker.Image) bool { return image.ID == id || slices.Contains(image.Tags, id) })
	if at < 0 {
		return 0, fmt.Errorf("%w: No such image: %s", docker.ErrNotFound, id)
	}
	return at, f.ChangeErr
}

// Image returns one of StoredImages.
func (f *Fake) Image(_ context.Context, id string) (docker.Image, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return docker.Image{}, f.Err
	}
	at, err := f.image(id)
	if err != nil {
		return docker.Image{}, err
	}
	return f.StoredImages[at], nil
}

// TagImage adds a name to an image.
func (f *Fake) TagImage(_ context.Context, id, reference string, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, err := f.image(id)
	if err != nil {
		return err
	}
	for _, c := range f.stored {
		if c.Spec.Image == reference && len(c.HostAccess) > 0 && !options.AllowHostAccess {
			return docker.ErrNameReserved
		}
	}
	f.record("TagImage", id, reference)
	f.StoredImages[at].Tags = append(f.StoredImages[at].Tags, reference)
	return nil
}

// ReserveImages only writes down that somebody asked for it, and that it ended.
func (f *Fake) ReserveImages(references []string) (release func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("ReserveImages", "", references)
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.record("ReleaseImages", "", references)
	}
}

// RemoveImage takes a name away, or the image.
func (f *Fake) RemoveImage(_ context.Context, id string, force bool) (docker.ImageRemoval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, err := f.image(id)
	if err != nil {
		return docker.ImageRemoval{}, err
	}
	f.record("RemoveImage", id, force)
	image := &f.StoredImages[at]
	if image.ID != id && len(image.Tags) > 1 {
		image.Tags = slices.DeleteFunc(image.Tags, func(tag string) bool { return tag == id })
		return docker.ImageRemoval{Untagged: []string{id}}, nil
	}
	if len(image.UsedBy) > 0 && !force {
		return docker.ImageRemoval{}, fmt.Errorf("%w: conflict: unable to delete %s, a container uses it", docker.ErrConflict, id)
	}
	removal := docker.ImageRemoval{Untagged: image.Tags, Deleted: true}
	f.StoredImages = slices.Delete(f.StoredImages, at, at+1)
	return removal, nil
}

// NewestDigests returns the ones of Newest.
func (f *Fake) NewestDigests(ctx context.Context, reference string, _ *docker.Credentials) ([]string, error) {
	if err := f.call(ctx, "NewestDigests"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.NewestErr[reference]; err != nil {
		return nil, err
	}
	if f.Newest[reference] == nil {
		return nil, fmt.Errorf("%w: manifest unknown", docker.ErrNotFound)
	}
	return f.Newest[reference], nil
}

// CheckRegistry accepts any credentials, unless ChangeErr is set.
func (f *Fake) CheckRegistry(_ context.Context, credentials docker.Credentials) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	f.record("CheckRegistry", credentials.Address, credentials)
	return f.ChangeErr
}

// Volumes lists StoredVolumes.
func (f *Fake) Volumes(ctx context.Context) ([]docker.Volume, error) {
	if err := f.call(ctx, "Volumes"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.StoredVolumes), nil
}

// VolumeSizes returns Sizes.
func (f *Fake) VolumeSizes(ctx context.Context) (map[string]int64, error) {
	if err := f.call(ctx, "VolumeSizes"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.Sizes), nil
}

func (f *Fake) volume(name string) (int, error) {
	at := slices.IndexFunc(f.StoredVolumes, func(volume docker.Volume) bool { return volume.Name == name })
	if at < 0 {
		return 0, fmt.Errorf("%w: get %s: no such volume", docker.ErrNotFound, name)
	}
	return at, nil
}

// Volume returns one of StoredVolumes.
func (f *Fake) Volume(_ context.Context, name string) (docker.Volume, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return docker.Volume{}, f.Err
	}
	at, err := f.volume(name)
	if err != nil {
		return docker.Volume{}, err
	}
	return f.StoredVolumes[at], nil
}

// CreateVolume adds a volume. One with a device is a path of the server.
func (f *Fake) CreateVolume(_ context.Context, spec docker.VolumeSpec, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	f.record("CreateVolume", spec.Name, spec)
	if spec.Options["device"] != "" && !options.AllowHostAccess {
		return &docker.HostAccessError{Reasons: []string{docker.HostVolume}}
	}
	if _, err := f.volume(spec.Name); err == nil {
		return fmt.Errorf("%w: a volume with the name %s exists", docker.ErrNameTaken, spec.Name)
	}
	f.StoredVolumes = append(f.StoredVolumes, docker.Volume{Name: spec.Name, Driver: spec.Driver, Options: spec.Options, Labels: spec.Labels})
	return f.ChangeErr
}

// RemoveVolume deletes a volume that nobody uses.
func (f *Fake) RemoveVolume(_ context.Context, name string, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, err := f.volume(name)
	if err != nil {
		return err
	}
	f.record("RemoveVolume", name, options)
	if len(f.StoredVolumes[at].UsedBy) > 0 {
		return fmt.Errorf("%w: remove %s: volume is in use", docker.ErrConflict, name)
	}
	f.StoredVolumes = slices.Delete(f.StoredVolumes, at, at+1)
	return nil
}

// Networks lists StoredNetworks.
func (f *Fake) Networks(ctx context.Context) ([]docker.Network, error) {
	if err := f.call(ctx, "Networks"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.StoredNetworks), nil
}

func (f *Fake) network(id string) (int, error) {
	at := slices.IndexFunc(f.StoredNetworks, func(network docker.Network) bool { return network.ID == id || network.Name == id })
	if at < 0 {
		return 0, fmt.Errorf("%w: network %s not found", docker.ErrNotFound, id)
	}
	return at, nil
}

// Network returns one of StoredNetworks.
func (f *Fake) Network(_ context.Context, id string) (docker.Network, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return docker.Network{}, f.Err
	}
	at, err := f.network(id)
	if err != nil {
		return docker.Network{}, err
	}
	return f.StoredNetworks[at], nil
}

// CreateNetwork adds a network.
func (f *Fake) CreateNetwork(_ context.Context, spec docker.NetworkSpec, options docker.ChangeOptions) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	f.record("CreateNetwork", spec.Name, spec)
	if spec.Parent != "" && !options.AllowHostAccess {
		return "", &docker.HostAccessError{Reasons: []string{docker.HostNetwork}}
	}
	if len(spec.Subnets) > 0 && !options.AllowHostAccess {
		return "", &docker.HostAccessError{Reasons: []string{docker.HostRange}}
	}
	if _, err := f.network(spec.Name); err == nil {
		return "", fmt.Errorf("%w: a network with the name %s exists", docker.ErrNameTaken, spec.Name)
	}
	f.sequence++
	network := docker.Network{ID: fmt.Sprintf("%064x", 0xd0d000+f.sequence), Name: spec.Name, Driver: spec.Driver, Internal: spec.Internal, Subnets: spec.Subnets, Labels: spec.Labels}
	f.StoredNetworks = append(f.StoredNetworks, network)
	return network.ID, f.ChangeErr
}

// RemoveNetwork deletes a network that nobody uses.
func (f *Fake) RemoveNetwork(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, err := f.network(id)
	if err != nil {
		return err
	}
	f.record("RemoveNetwork", id, nil)
	switch network := f.StoredNetworks[at]; {
	case network.Predefined:
		return docker.ErrPredefined
	case len(network.UsedBy) > 0:
		return fmt.Errorf("%w: network %s has active endpoints", docker.ErrConflict, id)
	}
	f.StoredNetworks = slices.Delete(f.StoredNetworks, at, at+1)
	return nil
}

// ConnectNetwork adds a container to a network.
func (f *Fake) ConnectNetwork(_ context.Context, id string, connection docker.NetworkConnection, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.ours(connection.Container)
	if err != nil {
		return err
	}
	if len(c.HostAccess) > 0 && !options.AllowHostAccess {
		return &docker.HostAccessError{Reasons: c.HostAccess}
	}
	at, err := f.network(id)
	if err != nil {
		return err
	}
	f.record("ConnectNetwork", id, connection)
	if slices.Contains(f.StoredNetworks[at].UsedBy, c.Name) {
		return fmt.Errorf("%w: endpoint with name %s already exists in network %s", docker.ErrConflict, c.Name, id)
	}
	f.StoredNetworks[at].UsedBy = append(f.StoredNetworks[at].UsedBy, c.Name)
	return nil
}

// DisconnectNetwork takes a container out of a network.
func (f *Fake) DisconnectNetwork(_ context.Context, id, container string, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.ours(container)
	if err != nil {
		return err
	}
	if len(c.HostAccess) > 0 && !options.AllowHostAccess {
		return &docker.HostAccessError{Reasons: c.HostAccess}
	}
	at, err := f.network(id)
	if err != nil {
		return err
	}
	f.record("DisconnectNetwork", id, container)
	f.StoredNetworks[at].UsedBy = slices.DeleteFunc(f.StoredNetworks[at].UsedBy, func(name string) bool { return name == c.Name })
	return nil
}
