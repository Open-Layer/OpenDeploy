package docker

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestNewestDigests(t *testing.T) {
	one, two := "sha256:"+strings.Repeat("1", 64), "sha256:"+strings.Repeat("2", 64)
	for name, tc := range map[string]struct {
		component string
		image     string
		want      []string
		err       error
	}{
		"docker":                              {image: "nginx", want: []string{one}},
		"another registry":                    {image: "ghcr.io/a/b:3", want: []string{two}},
		"one that does not exist":             {image: "nothing:1", err: ErrNotFound},
		"podman, with one for each platform":  {component: podmanEngine, image: "nginx:latest", want: []string{one, two}},
		"podman, with only one":               {component: podmanEngine, image: "single:1", err: ErrNoDigest},
		"podman, one without a list":          {component: podmanEngine, image: "empty:1", err: ErrNoDigest},
		"podman, one that does not exist":     {component: podmanEngine, image: "nothing:1", err: ErrNotFound},
		"a name that is another operation":    {image: "../../containers/web", err: ErrNotFound},
		"podman, the name of another request": {component: podmanEngine, image: "../../containers/web", err: ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDaemon(t)
			d.component = tc.component
			d.newest = map[string][]string{
				"docker.io/library/nginx:latest": {one, two, "sha256:short"},
				"ghcr.io/a/b:3":                  {two},
				"docker.io/library/empty:1":      {},
			}
			got, err := d.client("").NewestDigests(t.Context(), tc.image, nil)
			if !errors.Is(err, tc.err) || !slices.Equal(got, tc.want) {
				t.Errorf("%q, %v", got, err)
			}
			if tc.err != nil {
				return
			}
			if _, err := d.client("").NewestDigests(t.Context(), tc.image, &Credentials{Address: "docker.io", Username: "ana", Password: "secret"}); err != nil || d.auth == "" {
				t.Errorf("the credentials did not arrive: %q, %v", d.auth, err)
			}
			if tc.component != "" {
				// Podman wants to know the registry of each one.
				var sent map[string]struct{ Username, Password string }
				text, err := base64.URLEncoding.DecodeString(d.auth)
				if err == nil {
					err = json.Unmarshal(text, &sent)
				}
				if one := sent[hubLogin]; err != nil || one.Username != "ana" || one.Password != "secret" {
					t.Errorf("the credentials are %s, %v", text, err)
				}
			}
		})
	}
}

func TestTaggedName(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":                          "nginx:latest",
		"docker.io/library/nginx:1":      "nginx:1",
		"ghcr.io/a/b":                    "ghcr.io/a/b:latest",
		"localhost:5000/a":               "localhost:5000/a:latest",
		"opendeploy:0.9":                 "opendeploy:0.9",
		"opendeploy/shop/web:12":         "",
		"opendeploy/rsync:a1b2":          "",
		"opendeploy/restart:a1b2":        "",
		"nginx@sha256:abc":               "",
		"sha256:abc":                     "",
		"0123456789ab":                   "",
		"":                               "",
		"ghcr.io/opendeploy/shop/web:12": "ghcr.io/opendeploy/shop/web:12",
	} {
		if got, ok := TaggedName(in); got != want || ok != (want != "") {
			t.Errorf("TaggedName(%q) = %q, %t", in, got, ok)
		}
	}
	if got := DigestsOf([]string{"nginx@sha256:a", "docker.io/library/nginx@sha256:b", "nginx:1"}); !slices.Equal(got, []string{"sha256:a", "sha256:b"}) {
		t.Errorf("%q", got)
	}
}
