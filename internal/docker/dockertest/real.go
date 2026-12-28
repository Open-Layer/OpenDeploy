//go:build integration

package dockertest

import (
	"os"
	"testing"

	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/remote/remotetest/openssh"
)

// Real connects to the Docker of the integration tests, directly or as the
// one of another server. See internal/docker/integration_test.go.
func Real(t testing.TB) *docker.Client {
	t.Helper()
	return RealAs(t, "")
}

// RealAs connects as a panel that runs in a container of that Docker.
func RealAs(t testing.TB, self string) *docker.Client {
	t.Helper()
	const agent = "opendeploy/integration-test"
	host := os.Getenv("ODTEST_DOCKER_HOST")
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	engine, err := docker.New(host, agent, self)
	if openssh.Asked() {
		link, failed := openssh.Link(host)
		if failed != nil {
			t.Fatal(failed)
		}
		engine, err = docker.NewRemote(link.DialDocker, agent, self)
	}
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

// Run runs the tests of a package, and ends what Real started.
func Run(m *testing.M) int {
	defer openssh.Stop()
	return m.Run()
}
