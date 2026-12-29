//go:build integration

package docker

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"golang.org/x/crypto/bcrypt"
)

// registryImage is the registry that the distribution project publishes.
const registryImage = "registry:3"

// testRegistry starts a private registry that only the server of the tests
// can reach, and returns its address and its credentials.
func testRegistry(ctx context.Context, t *testing.T, c *Client) Credentials {
	t.Helper()
	if _, err := c.Image(ctx, registryImage); errors.Is(err, ErrNotFound) {
		if err := c.PullImage(ctx, registryImage, nil, everything, func(PullProgress) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	// The credentials exist for this container and for the seconds that it
	// lives.
	password := testName(t)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	port := network.MustParsePort("5000/tcp")
	created, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: testName(t),
		Config: &container.Config{
			Image:      registryImage,
			Labels:     testLabels,
			Entrypoint: []string{"sh", "-c", `printf '%s' "$USERS" > /tmp/htpasswd && exec registry serve /etc/distribution/config.yml`},
			Env: []string{
				"USERS=tester:" + string(hash), "REGISTRY_AUTH=htpasswd",
				"REGISTRY_AUTH_HTPASSWD_REALM=test", "REGISTRY_AUTH_HTPASSWD_PATH=/tmp/htpasswd",
			},
			ExposedPorts: network.PortSet{port: {}},
		},
		HostConfig: &container.HostConfig{PortBindings: network.PortMap{port: {{HostIP: netip.MustParseAddr("127.0.0.1")}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	})
	if _, err := c.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		t.Fatal(err)
	}
	inspected, err := c.api.ContainerInspect(ctx, created.ID, client.ContainerInspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	credentials := Credentials{Address: "localhost:" + inspected.Container.NetworkSettings.Ports[port][0].HostPort, Username: "tester", Password: password}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		err := c.CheckRegistry(ctx, credentials)
		if err == nil {
			return credentials
		}
		if time.Now().After(deadline) {
			t.Fatalf("the private registry does not answer: %v", err)
		}
	}
}

func TestIntegrationPrivateRegistry(t *testing.T) {
	c, ctx := engine(t)
	credentials := testRegistry(ctx, t, c)
	ignore := func(PullProgress) error { return nil }

	wrong := credentials
	wrong.Password = "not-the-password"
	if err := c.CheckRegistry(ctx, wrong); !errors.Is(err, ErrDenied) || strings.Contains(Message(err), wrong.Password) {
		t.Errorf("a wrong password: %v", err)
	}
	if err := c.CheckRegistry(ctx, Credentials{Address: credentials.Address}); !errors.Is(err, ErrDenied) {
		t.Errorf("without credentials: %v", err)
	}
	if err := c.CheckRegistry(ctx, Credentials{Address: "localhost:1", Username: "a", Password: "b"}); !errors.Is(err, ErrFailed) {
		t.Errorf("a registry that is not there: %v", err)
	}

	// An image that only the private registry has.
	reference := credentials.Address + "/" + testName(t) + ":one"
	id := testImage(ctx, t, c, reference)
	auth, err := encodeAuth(&credentials)
	if err != nil {
		t.Fatal(err)
	}
	pushed, err := c.api.ImagePush(ctx, reference, client.ImagePushOptions{RegistryAuth: auth})
	if err != nil {
		t.Fatal(err)
	}
	if err := pushed.Wait(ctx); err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("push: %v", err)
	}
	if removal, err := c.RemoveImage(ctx, id, true); err != nil || !removal.Deleted {
		t.Fatalf("remove: %+v, %v", removal, err)
	}

	for name, given := range map[string]*Credentials{"no credentials": nil, "wrong credentials": &wrong} {
		if err := c.PullImage(ctx, reference, given, everything, ignore); !errors.Is(err, ErrDenied) && !errors.Is(err, ErrNotFound) {
			t.Errorf("a download with %s: %v", name, err)
		}
	}
	if err := c.PullImage(ctx, reference, &credentials, everything, ignore); err != nil {
		t.Errorf("a download with the credentials: %v", err)
	}
	cleanup(t, func(ctx context.Context) { _, _ = c.RemoveImage(ctx, reference, true) })
	if found, err := c.Image(ctx, reference); err != nil || found.Labels[testLabel] != "1" {
		t.Errorf("the image is %+v, %v", found, err)
	}
}

// The registry says which image has a name now, and the one that the engine
// downloaded is that one until somebody publishes another.
func TestIntegrationNewestDigests(t *testing.T) {
	c, ctx := engine(t)
	ignore := func(PullProgress) error { return nil }
	newest := func(reference string, credentials *Credentials) bool {
		t.Helper()
		found, err := c.NewestDigests(ctx, reference, credentials)
		if err != nil {
			t.Fatalf("%s: %v", reference, err)
		}
		image, err := c.Image(ctx, reference)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(DigestsOf(image.Digests), func(one string) bool { return slices.Contains(found, one) })
	}
	// This one is for several platforms.
	if err := c.PullImage(ctx, shellImage, nil, everything, ignore); err != nil {
		t.Fatal(err)
	}
	if !newest(shellImage, nil) {
		t.Errorf("the image that was just downloaded is not the newest %s", shellImage)
	}
	if _, err := c.NewestDigests(ctx, "opendeploy.invalid/nothing:1", nil); err == nil {
		t.Error("a registry that does not exist answered")
	}

	credentials := testRegistry(ctx, t, c)
	reference := credentials.Address + "/" + testName(t) + ":one"
	auth, err := encodeAuth(&credentials)
	if err != nil {
		t.Fatal(err)
	}
	publish := func() {
		t.Helper()
		testImage(ctx, t, c, reference)
		pushed, err := c.api.ImagePush(ctx, reference, client.ImagePushOptions{RegistryAuth: auth})
		if err != nil {
			t.Fatal(err)
		}
		if err := pushed.Wait(ctx); err != nil && !errors.Is(err, io.EOF) {
			t.Fatalf("push: %v", err)
		}
	}
	publish()
	if _, err := c.NewestDigests(ctx, reference, &credentials); errors.Is(err, ErrNoDigest) {
		t.Skip("this Podman only knows the images for several platforms")
	}
	if err := c.PullImage(ctx, reference, &credentials, everything, ignore); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _, _ = c.RemoveImage(ctx, reference, true) })
	if !newest(reference, &credentials) {
		t.Error("the image that was just published is not the newest")
	}
	if _, err := c.NewestDigests(ctx, reference, nil); !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrDenied) {
		t.Errorf("without the credentials: %v", err)
	}
}
