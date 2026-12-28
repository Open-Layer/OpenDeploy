//go:build integration

package catalog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/compose"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/registries"
	"github.com/Open-Layer/OpenDeploy/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/internal/store"
)

// probeImage is small and can ask over the network.
const probeImage = "busybox:stable"

// TestIntegrationTemplates installs every template of the project, as an
// operator does, and waits until it works. It downloads about 3 GB, so it
// only runs with ODTEST_TEMPLATES=1, which "make templates" sets. See internal/docker/integration_test.go
// for the rest of what it needs.
func TestIntegrationTemplates(t *testing.T) {
	if os.Getenv("ODTEST_TEMPLATES") != "1" {
		t.Skip("it downloads about 3 GB: set ODTEST_TEMPLATES=1")
	}
	host := os.Getenv("ODTEST_DOCKER_HOST")
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	engine, err := docker.New(host, "opendeploy/integration-test", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	t.Cleanup(cancel)
	if err := engine.PullImage(ctx, probeImage, nil, docker.ChangeOptions{}, func(docker.PullProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(ctx, dir, logger)
	if err != nil {
		t.Fatal(err)
	}
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	service, err := stacks.New(ctx, stacks.Options{
		Store: db, Server: store.LocalServer, Engine: engine, Registries: registries.NewService(db, box), Key: []byte("only for the tests"), Log: logger,
		Explain: func(err error) error { return err },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		service.Wait(time.Minute)
		_ = db.Close()
	})
	catalog, err := New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for i, template := range catalog.project {
		t.Run(template.ID, func(t *testing.T) {
			t.Parallel()
			installs(ctx, t, engine, service, template, 21000+10*i)
		})
	}
}

// labelled adds to what a template creates the label that everything of a
// test has.
func labelled(file string) string {
	const labels = "labels: {io.opendeploy.test: '1'}"
	file = strings.ReplaceAll(file, "    restart: unless-stopped\n", "    restart: unless-stopped\n    "+labels+"\n")
	head, volumes, found := strings.Cut(file, "\nvolumes:\n")
	if found {
		names, block, _ := strings.Cut(volumes, "\n\n")
		file = head + "\nvolumes:\n" + strings.ReplaceAll(names+"\n", ":\n", ": {"+labels+"}\n") + "\n" + block
	}
	return file + "\nnetworks: {default: {" + labels + "}}\n"
}

// logins are the users that a template says that exist, asked from another
// container. %s is the password that the panel generated.
var logins = map[string]string{
	"grafana": `wget -T 20 -q -O /dev/null http://admin:%s@web:3000/api/org && echo it answers`,
	"umami":   `wget -T 20 -q -O /dev/null --header 'Content-Type: application/json' --post-data '{"username":"admin","password":"umami"}' http://web:3000/api/auth/login && echo it answers # %s`,
}

func installs(ctx context.Context, t *testing.T, engine docker.Engine, service *stacks.Service, template Template, port int) {
	var random [4]byte
	_, _ = rand.Read(random[:])
	name := "opendeploy-test-" + hex.EncodeToString(random[:])
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_ = engine.RemoveContainer(ctx, name+"-probe", docker.RemoveOptions{Force: true})
		if err := engine.RemoveStack(ctx, name, true, docker.ChangeOptions{}); err != nil {
			t.Errorf("clean up: %v", err)
		}
	})

	// Its own ports, that only the server reaches.
	var variables strings.Builder
	password, secrets := "", []string{}
	for _, q := range template.About.Questions {
		value := q.Default
		switch {
		case q.Type == compose.TypePort:
			value = fmt.Sprint(port)
			port++
		case q.Type == compose.TypeAddress:
			value = "127.0.0.1"
		case q.Generate > 0:
			value = rand.Text()
			password = value
			secrets = append(secrets, value)
		}
		variables.WriteString(q.Name + "=" + value + "\n")
	}
	source := stacks.Source{Name: name, File: labelled(template.File), Variables: variables.String()}

	// The zero options are the ones of an operator.
	began := time.Now()
	if err := service.Deploy(ctx, stacks.Request{Source: source, New: true, Pull: true}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	var last stacks.Deployment
	if err := service.Follow(ctx, name, func(d stacks.Deployment) error { last = d; return nil }); err != nil {
		t.Fatal(err)
	}
	if last.State != store.StackDeployed {
		t.Fatalf("it was not deployed: %+v", last.Problem)
	}
	deployed := time.Since(began)

	// Every service has a health check, and says that it works.
	var stack stacks.Detail
	for {
		var err error
		if stack, err = service.Get(ctx, name); err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(stack.Containers, func(c docker.ContainerSummary) bool { return c.Health != "healthy" }) {
			break
		}
		for _, member := range stack.Containers {
			if member.Health == "unhealthy" || member.State != "running" {
				t.Fatalf("%s is %s and %s", member.Service, member.State, member.Health)
			}
		}
		if time.Since(began) > 10*time.Minute {
			t.Fatalf("it does not work yet: %+v", stack.Containers)
		}
		time.Sleep(time.Second)
	}
	t.Logf("deployed in %s, and working after %s", deployed.Round(time.Second), time.Since(began).Round(time.Second))

	// Another container reaches each port that it publishes.
	if _, err := engine.CreateContainer(ctx, docker.ContainerSpec{
		Name: name + "-probe", Image: probeImage, Command: []string{"sleep", "600"}, Init: true, Networks: []string{name + "_default"},
	}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	pages := map[int]bool{}
	if stack.About != nil {
		for _, page := range stack.About.Pages {
			pages[page.Port] = true
		}
	}
	for _, member := range stack.Containers {
		for _, published := range member.Ports {
			command := fmt.Sprintf("nc -w 5 %s %d < /dev/null > /dev/null && echo it answers", member.Service, published.ContainerPort)
			if pages[int(published.HostPort)] {
				command = fmt.Sprintf("wget -T 20 -q -O /dev/null http://%s:%d/ && echo it answers", member.Service, published.ContainerPort)
				delete(pages, int(published.HostPort))
			}
			if got := output(ctx, t, engine, name+"-probe", "sh", "-c", command); !strings.HasSuffix(got, "it answers") {
				t.Errorf("the port %d of %s: %s", published.ContainerPort, member.Service, got)
			}
		}
	}
	if len(pages) > 0 {
		t.Errorf("no container has the pages %v", pages)
	}
	if command := logins[template.ID]; command != "" {
		if got := output(ctx, t, engine, name+"-probe", "sh", "-c", fmt.Sprintf(command, password)); !strings.HasSuffix(got, "it answers") {
			t.Errorf("nobody can enter: %s", got)
		}
	}

	// Everybody who sees a container reads its log.
	for _, member := range stack.Containers {
		var text strings.Builder
		// It follows a container that runs, so it ends with the time.
		reading, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := engine.ContainerLogs(reading, member.ID, docker.LogOptions{Tail: 5000}, func(lines []docker.LogLine) error {
			for _, line := range lines {
				text.WriteString(line.Text + "\n")
			}
			return nil
		})
		cancel()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the log of %s: %v", member.Service, err)
		}
		if text.Len() == 0 {
			t.Errorf("the log of %s is empty", member.Service)
		}
		for _, secret := range append(secrets, "GENERATED ROOT PASSWORD") {
			if strings.Contains(text.String(), secret) {
				t.Errorf("the log of %s has a password", member.Service)
			}
		}
	}

	// A volume without a name goes away with its container, and the data too.
	for _, member := range stack.Containers {
		container, err := engine.Container(ctx, member.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, mount := range container.Mounts {
			if mount.Type == docker.MountVolume && !strings.HasPrefix(mount.Name, name+"_") {
				t.Errorf("%s keeps %s in a volume without a name", member.Service, mount.Target)
			}
		}
	}
}

func output(ctx context.Context, t *testing.T, engine docker.Engine, container string, command ...string) string {
	t.Helper()
	terminal, err := engine.OpenTerminal(ctx, container, docker.TerminalOptions{Command: command, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	content, _ := io.ReadAll(terminal)
	return strings.TrimSpace(string(content))
}
