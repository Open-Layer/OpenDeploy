//go:build integration

package dockertest

import (
	"os"
	"strconv"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote/remotetest/openssh"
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
		engine, err = docker.NewRemote(link, agent, self)
	}
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

// Port is the one of 127.0.0.1 of the machine of the tests where they reach a
// container: ODTEST_SERVER_PORT, or 19822.
func Port() int {
	if port, err := strconv.Atoi(os.Getenv("ODTEST_SERVER_PORT")); err == nil {
		return port
	}
	return 19822
}

// Published publishes there a port of a container. The tests of its package run
// with RunWithPort.
func Published(port uint16) []docker.PublishedPort {
	published := docker.PublishedPort{HostIP: "127.0.0.1", HostPort: uint16(Port()), ContainerPort: port, Protocol: "tcp"}
	if openssh.Engine() != openssh.Docker {
		// It is the port of a server that is a container itself.
		published.HostIP = ""
	}
	return []docker.PublishedPort{published}
}

// RunWithPort is Run for the tests that use Published.
func RunWithPort(m *testing.M) int {
	openssh.Port = Port()
	return Run(m)
}

// Run runs the tests of a package, and ends what Real started.
func Run(m *testing.M) int {
	defer openssh.Stop()
	return m.Run()
}
