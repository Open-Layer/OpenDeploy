package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
)

// Updates is what the panel needs to know whether an image is old.
type Updates interface {
	// NewestDigests asks the registry of an image for the one that has its name
	// now, without downloading it. An image of the engine is that one when it
	// has one of these digests. The credentials are the ones of the registry, or
	// nil. It fails with ErrNoDigest when the engine cannot ask.
	NewestDigests(ctx context.Context, reference string, credentials *Credentials) ([]string, error)
}

// ErrNoDigest says that the engine cannot ask a registry for the digest of an
// image. A Podman without that part of the API of Docker only knows the images
// that are for several platforms.
var ErrNoDigest = errors.New("docker: the engine cannot ask the registry for this image")

// maxDigests is how many platforms of an image count.
const maxDigests = 100

var digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// TaggedName returns the name of an image with its tag, as "nginx:latest" for
// "nginx". It is false for one that never changes, as an identifier or a name
// with a digest, and for one that the panel built, for a stack or for itself.
func TaggedName(reference string) (string, bool) {
	if reference == "" || strings.Contains(reference, "@") || strings.HasPrefix(reference, "sha256:") || imageID.MatchString(reference) {
		return "", false
	}
	name := shortName(canonicalName(reference))
	// "opendeploy/shop/web:12". Nobody publishes one with this name: see
	// internal/stacks.
	if parts := strings.Split(name, "/"); len(parts) == 3 && parts[0] == "opendeploy" {
		return "", false
	}
	if repository, _, _ := strings.Cut(name, ":"); repository == copierHelper.name || repository == restarterHelper.name || repository == hostHelper.name {
		return "", false
	}
	return name, true
}

// DigestsOf returns the digests of the names of an image, as
// "nginx@sha256:...".
func DigestsOf(names []string) []string {
	var out []string
	for _, name := range names {
		if _, value, found := strings.Cut(name, "@"); found {
			out = append(out, value)
		}
	}
	return out
}

func (c *Client) NewestDigests(ctx context.Context, reference string, credentials *Credentials) ([]string, error) {
	auth, err := encodeAuth(credentials)
	if err != nil {
		return nil, err
	}
	name := canonicalName(reference)
	result, err := c.api.DistributionInspect(ctx, name, client.DistributionInspectOptions{EncodedRegistryAuth: auth})
	found := []string{string(result.Descriptor.Digest)}
	if errors.Is(translate(err), ErrNotFound) && c.api.podman(ctx) {
		// The versions without that part of the API say it as if the image did
		// not exist.
		found, err = c.api.platforms(ctx, name, credentials)
	}
	switch {
	case errors.Is(err, ErrNoDigest):
		return nil, err
	case err != nil:
		err = registryError(err)
		if credentials == nil && errors.Is(err, ErrDenied) {
			// A registry does not say whether an image is private or does not
			// exist.
			err = fmt.Errorf("%w: %s", ErrNotFound, Message(err))
		}
		return nil, err
	}
	var out []string
	for _, value := range found[:min(len(found), maxDigests)] {
		if digest.MatchString(value) {
			out = append(out, value)
		}
	}
	if len(out) == 0 {
		return nil, ErrNoDigest
	}
	return out, nil
}

func (g guarded) DistributionInspect(ctx context.Context, name string, options client.DistributionInspectOptions) (client.DistributionInspectResult, error) {
	if err := checkName(name); err != nil {
		return client.DistributionInspectResult{}, err
	}
	return g.Client.DistributionInspect(ctx, name, options)
}

// platforms asks Podman for the images of each platform that a name has in its
// registry. An image that Podman downloaded has the digest of the one of its
// platform. It answers nothing useful about a name with only one image.
func (a adapted) platforms(ctx context.Context, name string, credentials *Credentials) ([]string, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	header := http.Header{}
	if credentials != nil {
		// It ignores the ones that do not say of which registry they are.
		auth := credentials.auth()
		text, err := json.Marshal(map[string]registry.AuthConfig{auth.ServerAddress: auth})
		if err != nil {
			return nil, err
		}
		header.Set("X-Registry-Auth", base64.URLEncoding.EncodeToString(text))
	}
	var list struct {
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	err := a.libpodWith(ctx, http.MethodGet, "/manifests/"+name+"/json", url.Values{}, header, nil, &list)
	if err != nil && strings.Contains(err.Error(), "parsing manifest blob") {
		return nil, ErrNoDigest
	}
	out := make([]string, 0, len(list.Manifests))
	for _, one := range list.Manifests {
		out = append(out, one.Digest)
	}
	return out, err
}
