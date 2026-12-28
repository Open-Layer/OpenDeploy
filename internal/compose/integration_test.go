//go:build integration

package compose

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/docker"
)

// The whole way: from the text of a file to containers that work. See
// internal/docker/integration_test.go for when these tests run.
func TestIntegrationFileToContainers(t *testing.T) {
	host := os.Getenv("ODTEST_DOCKER_HOST")
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	engine, err := docker.New(host, "opendeploy/integration-test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = engine.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	everything := docker.ChangeOptions{AllowHostAccess: true}
	if err := engine.PullImage(ctx, "busybox:stable", nil, everything, func(docker.PullProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}

	var random [4]byte
	_, _ = rand.Read(random[:])
	name := "opendeploy-test-" + hex.EncodeToString(random[:])
	source := Source{Name: name, Variables: "GREETING=hello from the file\nTAG=stable\n", File: `
x-common: &common
  image: busybox:${TAG:?a version}
  init: true
  restart: unless-stopped
  labels: {io.opendeploy.test: "1"}
services:
  web:
    <<: *common
    command: httpd -f -p 8080 -h /www
    configs: [{source: page, target: /www/index.html}]
    networks: {front: {aliases: [site]}}
    healthcheck:
      test: wget -q -O /dev/null http://127.0.0.1:8080/
      interval: 1s
      retries: 10
    deploy: {resources: {limits: {memory: 64M}}}
  reader:
    <<: *common
    command: sh -c 'wget -q -O /data/page http://site:8080/ && cat /run/secrets/word >> /data/page && exec sleep 600'
    secrets: [word]
    volumes: [data:/data]
    networks: [front]
    depends_on: {web: {condition: service_healthy}}
configs:
  page: {content: "${GREETING}\n"}
secrets:
  word: {environment: GREETING}
networks:
  front:
    internal: true
    labels: {io.opendeploy.test: "1"}
volumes:
  data:
    labels: {io.opendeploy.test: "1"}
`}
	stack, err := Load(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	stack.Spec.Key = []byte("only for the tests")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = engine.RemoveStack(ctx, name, true, docker.ChangeOptions{AllowHostAccess: true})
	})

	deploy := func() map[string]string {
		t.Helper()
		var mu sync.Mutex
		steps := map[string]string{}
		if err := engine.DeployStack(ctx, stack.Spec, docker.ChangeOptions{}, func(p docker.StackProgress) {
			mu.Lock()
			defer mu.Unlock()
			steps[p.Service] = p.Step
		}); err != nil {
			t.Fatal(err)
		}
		return steps
	}
	if steps := deploy(); steps["web"] != docker.StepCreated || steps["reader"] != docker.StepCreated {
		t.Errorf("steps %v", steps)
	}
	terminal, err := engine.OpenTerminal(ctx, name+"-reader-1", docker.TerminalOptions{Command: []string{"cat", "/data/page"}, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	var page strings.Builder
	for part := make([]byte, 256); ; {
		n, err := terminal.Read(part)
		page.Write(part[:n])
		if err != nil {
			break
		}
	}
	if strings.Count(page.String(), "hello from the file") != 2 {
		t.Errorf("the page is %q", page.String())
	}

	// Reading the same file again gives the same stack.
	if stack, err = Load(ctx, source); err != nil {
		t.Fatal(err)
	}
	stack.Spec.Key = []byte("only for the tests")
	if steps := deploy(); steps["web"] != docker.StepUnchanged || steps["reader"] != docker.StepUnchanged {
		t.Errorf("again: %v", steps)
	}
	if err := engine.RemoveStack(ctx, name, true, docker.ChangeOptions{AllowHostAccess: true}); err != nil {
		t.Error(err)
	}
}
