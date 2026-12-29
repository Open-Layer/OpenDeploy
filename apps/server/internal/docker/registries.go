package docker

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
)

// Registries is what the panel needs from the registries of images. The
// engine is the one that talks to them.
type Registries interface {
	// CheckRegistry says whether a registry accepts some credentials.
	CheckRegistry(ctx context.Context, credentials Credentials) error
}

// DockerHub is the address of the registry of the images without one in
// their name.
const DockerHub = "docker.io"

// hubLogin is how Docker names Docker Hub in the credentials.
const hubLogin = "https://index.docker.io/v1/"

// Credentials open a registry.
type Credentials struct {
	// Address is a host, as RegistryOf returns it.
	Address  string
	Username string
	Password string
}

func (c Credentials) auth() registry.AuthConfig {
	address := c.Address
	if address == DockerHub {
		address = hubLogin
	}
	return registry.AuthConfig{Username: c.Username, Password: c.Password, ServerAddress: address}
}

// canonicalName writes the name of an image as Docker reads it, with its
// registry and its tag: "nginx" is "docker.io/library/nginx:latest". Two names
// that Docker takes for the same one are equal here.
func canonicalName(reference string) string {
	name, _, _ := strings.Cut(reference, "@")
	registry, path := splitName(name)
	if registry == DockerHub && !strings.Contains(path, "/") {
		path = "library/" + path
	}
	if !strings.Contains(path[strings.LastIndexByte(path, '/')+1:], ":") {
		path += ":latest"
	}
	return registry + "/" + path
}

// RegistryOf returns the address of the registry of an image. "nginx" and
// "team/web" are in Docker Hub, and "ghcr.io/team/web" is in "ghcr.io".
func RegistryOf(reference string) string {
	registry, _ := splitName(reference)
	return registry
}

// splitName divides the name of an image in its registry and the rest, with
// the rules of Docker. They have to be the same ones: the panel gives Docker
// the password of the registry that it finds here, and Docker sends it to the
// one that it finds.
func splitName(reference string) (registry, path string) {
	first, rest, found := strings.Cut(reference, "/")
	if !found {
		return DockerHub, reference
	}
	host := strings.ToLower(first)
	switch {
	case first == "index.docker.io":
		return DockerHub, rest
	case first != "localhost" && !strings.ContainsAny(first, ".:") && first == host:
		return DockerHub, reference
	case first != DockerHub && host == DockerHub:
		// For Docker this one is another registry.
		return first, rest
	}
	// A capital letter is enough: the names of the images have none.
	return host, rest
}

// RegistryAddress writes the address of a registry in one way: a host in
// lower case, without a protocol or a path. Docker Hub has several.
func RegistryAddress(address string) string {
	address = strings.ToLower(strings.TrimSpace(address))
	address = strings.TrimPrefix(strings.TrimPrefix(address, "https://"), "http://")
	address, _, _ = strings.Cut(address, "/")
	switch address {
	case "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com", "hub.docker.com", "docker.com", "www.docker.com":
		return DockerHub
	}
	return address
}

// CheckRegistry says whether a registry accepts some credentials.
func (c *Client) CheckRegistry(ctx context.Context, credentials Credentials) error {
	auth := credentials.auth()
	_, err := c.api.RegistryLogin(ctx, client.RegistryLoginOptions{Username: auth.Username, Password: auth.Password, ServerAddress: auth.ServerAddress})
	return registryError(err)
}

// registryError translates an error of an operation where Docker talks to a
// registry. Docker answers with a failure of its own for most of what a
// registry says, so the reason is in the text.
func registryError(err error) error {
	translated := translate(err)
	if errdefs.IsPermissionDenied(err) {
		return fmt.Errorf("%w: %v", ErrDenied, err)
	}
	if !errors.Is(translated, ErrFailed) {
		return translated
	}
	return fmt.Errorf("%w: %v", registryKind(err.Error()), err)
}

// registryKind reads why something failed in a registry.
func registryKind(text string) error {
	text = strings.ToLower(text)
	has := func(parts ...string) bool {
		for _, part := range parts {
			if strings.Contains(text, part) {
				return true
			}
		}
		return false
	}
	// A file that Docker could not write is not about the registry.
	text = strings.TrimSuffix(text, ": permission denied")
	switch {
	case has("does not exist or may require"):
		return ErrNotFound
	case has("unauthorized", "denied", "authentication required", "no basic auth credentials", "authorization failed", "403 forbidden"):
		return ErrDenied
	case has("not found", "manifest unknown", "does not exist"):
		return ErrNotFound
	}
	return ErrFailed
}

// encodeAuth writes credentials for the header of a download. Nil is no
// credentials.
func encodeAuth(credentials *Credentials) (string, error) {
	if credentials == nil {
		return "", nil
	}
	return authconfig.Encode(credentials.auth())
}
