package docker

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/moby/moby/api/pkg/authconfig"
)

func TestRegistryOf(t *testing.T) {
	for reference, want := range map[string]string{
		"nginx":                              "docker.io",
		"nginx:1.29":                         "docker.io",
		"team/web":                           "docker.io",
		"docker.io/library/nginx":            "docker.io",
		"index.docker.io/team/web:1":         "docker.io",
		"ghcr.io/team/web@sha256:abc":        "ghcr.io",
		"Registry.Example.com:5000/a/b/c:v1": "registry.example.com:5000",
		"localhost/web":                      "localhost",
		"localhost:5000/web":                 "localhost:5000",
		// Docker takes a capital letter for the name of a server.
		"LOCALHOST/team/web":            "localhost",
		"Server/team/web":               "server",
		"Docker.io/team/web":            "Docker.io",
		"registry-1.docker.io/team/web": "registry-1.docker.io",
	} {
		if got := RegistryOf(reference); got != want {
			t.Errorf("RegistryOf(%q) = %q, want %q", reference, got, want)
		}
	}
	for address, want := range map[string]string{
		" https://GHCR.io/ ":              "ghcr.io",
		"https://index.docker.io/v1/":     "docker.io",
		"http://registry.local:5000/path": "registry.local:5000",
		"hub.docker.com":                  "docker.io",
	} {
		if got := RegistryAddress(address); got != want {
			t.Errorf("RegistryAddress(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestThePasswordOfARegistryReachesDocker(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	d.pulls = `{"status":"Pull complete","id":"aaa"}` + "\n"
	c := d.client("")
	ignore := func(PullProgress) error { return nil }
	if err := c.PullImage(ctx, "ghcr.io/team/web:1", &Credentials{Address: "ghcr.io", Username: "ana", Password: "hunter2"}, everything, ignore); err != nil {
		t.Fatal(err)
	}
	sent, err := authconfig.Decode(d.auth)
	if err != nil || sent.Username != "ana" || sent.Password != "hunter2" || sent.ServerAddress != "ghcr.io" {
		t.Errorf("Docker received %+v, %v", sent, err)
	}
	if err := c.PullImage(ctx, "nginx", nil, everything, ignore); err != nil {
		t.Fatal(err)
	}
	if d.auth != "" {
		t.Errorf("a download without credentials sent %q", d.auth)
	}

	if err := c.CheckRegistry(ctx, Credentials{Address: DockerHub, Username: "ana", Password: "hunter2"}); err != nil {
		t.Errorf("credentials that are right: %v", err)
	}
	if d.login.ServerAddress != "https://index.docker.io/v1/" || d.login.Password != "hunter2" {
		t.Errorf("Docker received %+v", d.login)
	}
}

// Docker does not have a kind of error for what a registry says. These are
// the answers of a real one.
func TestWhyARegistryIsRefused(t *testing.T) {
	ctx := context.Background()
	d := newDaemon(t)
	c := d.client("")
	ignore := func(PullProgress) error { return nil }
	credentials := &Credentials{Address: "ghcr.io", Username: "ana", Password: "wrong"}

	for text, tc := range map[string]struct {
		status      int
		want        error
		withoutThem error
	}{
		"Get https://ghcr.io/v2/: denied: denied":                                                                         {http.StatusUnauthorized, ErrDenied, ErrNotFound},
		"login attempt to http://localhost:5000/v2/ failed with status: 401 Unauthorized":                                 {http.StatusInternalServerError, ErrDenied, ErrNotFound},
		`Get "http://localhost:5000/v2/": no basic auth credentials`:                                                      {http.StatusInternalServerError, ErrDenied, ErrNotFound},
		"the plan of the registry does not allow it":                                                                      {http.StatusForbidden, ErrDenied, ErrNotFound},
		"pull access denied, repository does not exist or may require authorization: authorization failed: no basic auth": {http.StatusInternalServerError, ErrNotFound, ErrNotFound},
		"pull access denied for x, repository does not exist or may require 'docker login'":                               {http.StatusNotFound, ErrNotFound, ErrNotFound},
		`Get "https://registry.example.com/v2/": dial tcp: lookup registry.example.com: no such host`:                     {http.StatusInternalServerError, ErrFailed, ErrFailed},
		`Get "https://registry.example.com/v2/": dial tcp 10.0.0.9:443: connect: connection refused`:                      {http.StatusInternalServerError, ErrFailed, ErrFailed},
		"failed to register layer: open /var/lib/docker/overlay2/x: permission denied":                                    {http.StatusInternalServerError, ErrFailed, ErrFailed},
		"toomanyrequests: You have reached your unauthenticated pull rate limit":                                          {http.StatusInternalServerError, ErrFailed, ErrFailed},
	} {
		d.fail["login"] = failure{tc.status, text}
		if err := c.CheckRegistry(ctx, *credentials); !errors.Is(err, tc.want) || Message(err) != text {
			t.Errorf("check, %q: %v", text, err)
		}
		d.fail["pull"] = failure{tc.status, text}
		if err := c.PullImage(ctx, "ghcr.io/x", credentials, everything, ignore); !errors.Is(err, tc.want) || Message(err) != text {
			t.Errorf("download, %q: %v", text, err)
		}
		if err := c.PullImage(ctx, "ghcr.io/x", nil, everything, ignore); !errors.Is(err, tc.withoutThem) || Message(err) != text {
			t.Errorf("download without credentials, %q: %v", text, err)
		}
	}
}
