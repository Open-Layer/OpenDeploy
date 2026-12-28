package compose

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

func TestBuilds(t *testing.T) {
	const file = `
services:
  web:
    build: .
    pull_policy: build
    ports: ["8080:80"]
  api:
    image: registry.example.com/api
    build:
      context: ../api
      dockerfile: ../docker/Dockerfile.api
      target: run
      args: {VERSION: "1", TOKEN: "${SECRET}", FROM_VARIABLES: null, NOWHERE: null}
  database:
    image: postgres:18
`
	stack, err := Load(context.Background(), Source{Name: "shop", File: file, Variables: "SECRET=x\nFROM_VARIABLES=y\n", Repository: true, Folder: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Build{
		{Service: "api", Context: "api", Dockerfile: "docker/Dockerfile.api", Target: "run", Args: map[string]string{"VERSION": "1", "TOKEN": "x", "FROM_VARIABLES": "y"}},
		{Service: "web", Context: "deploy", Dockerfile: "deploy/Dockerfile"},
	}
	if !reflect.DeepEqual(stack.Builds, want) {
		t.Errorf("the builds are %+v", stack.Builds)
	}
	for i, image := range []string{"", "postgres:18", ""} {
		service := stack.Spec.Services[i]
		if service.Container.Image != image || (service.PullPolicy == docker.PullNever) != (image == "") {
			t.Errorf("%s has the image %q and the policy %s", service.Name, service.Container.Image, service.PullPolicy)
		}
	}

	stack, err = Load(context.Background(), Source{Name: "shop", File: "services: {web: {build: ..}}", Repository: true, Folder: "deploy"})
	if err != nil || !reflect.DeepEqual(stack.Builds, []Build{{Service: "web", Context: ".", Dockerfile: "Dockerfile"}}) {
		t.Errorf("the main folder: %+v, %v", stack.Builds, err)
	}
}

func TestBuildsThatAreNotPossible(t *testing.T) {
	for file, want := range map[string]string{
		"services: {web: {build: ../../etc}}":                                          "services.web.build.context invalid",
		"services: {web: {build: /etc}}":                                               "services.web.build.context invalid",
		"services: {web: {build: 'https://example.com/a.git'}}":                        "services.web.build.context unsupported_value",
		"services: {web: {build: 'git@example.com:a/b.git'}}":                          "services.web.build.context unsupported_value",
		"services: {web: {build: {context: a, dockerfile: ../../../x}}}":               "services.web.build.dockerfile invalid",
		"services: {web: {build: {dockerfile: /etc/passwd}}}":                          "services.web.build.dockerfile invalid",
		"services: {web: {build: {dockerfile_inline: 'FROM a'}}}":                      "services.web.build.dockerfile_inline unsupported",
		"services: {web: {build: {network: host}}}":                                    "services.web.build.network unsupported",
		"services: {web: {build: {privileged: true}}}":                                 "services.web.build.privileged unsupported",
		"services: {web: {build: {entitlements: [security.insecure]}}}":                "services.web.build.entitlements unsupported",
		"services: {web: {build: {ssh: [default]}}}":                                   "services.web.build.ssh unsupported",
		"services: {web: {build: {additional_contexts: {a: /etc}}}}":                   "services.web.build.additional_contexts unsupported",
		"services: {web: {build: {secrets: [a]}}}\nsecrets: {a: {file: /etc/passwd}}":  "services.web.build.secrets unsupported",
		"services: {web: {build: {cache_from: ['type=local,src=/etc']}}}":              "services.web.build.cache_from unsupported",
		"services: {web: {build: {tags: ['a/b']}}}":                                    "services.web.build.tags unsupported",
		"services: {web: {build: {context: ., args: {HTTP_PROXY: 'http://a'}}}}":       "services.web.build.args.HTTP_PROXY unsupported_value",
		"services: {web: {build: {context: ., args: {no_proxy: a}}}}":                  "services.web.build.args.no_proxy unsupported_value",
		"services: {web: {build: {context: ., args: [BUILDKIT_CACHE_MOUNT_NS=shop]}}}": "services.web.build.args.BUILDKIT_CACHE_MOUNT_NS unsupported_value",
		"services: {web: {}}": "services.web.image required",
	} {
		_, err := Load(context.Background(), Source{Name: "shop", File: file, Repository: true, Folder: "x"})
		var invalid *Error
		if !errors.As(err, &invalid) || !slices.Contains(fields(invalid), want) {
			t.Errorf("%s: %v, want %s", file, err, want)
		}
	}
}
