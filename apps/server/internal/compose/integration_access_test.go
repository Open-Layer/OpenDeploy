//go:build integration

package compose

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
)

// What an operator writes to reach the server, in every way that a Compose
// file has. The real parser reads it and the real Docker receives it, so this
// also covers what each of them understands in its own way.
//
// DECOY is a container with access to the server, and also its project and its
// volume. An administrator made it.
var escapes = map[string]string{
	"a path":                                "services: {a: {image: 'busybox:stable', volumes: ['/etc:/host']}}",
	"a path, only to read":                  "services: {a: {image: 'busybox:stable', volumes: ['/etc:/host:ro']}}",
	"a path in a variable":                  "services: {a: {image: 'busybox:stable', volumes: ['${ETC}:/host']}}",
	"a path, in long":                       "services: {a: {image: 'busybox:stable', volumes: [{type: bind, source: /etc, target: /host}]}}",
	"a path of the project":                 "services: {a: {image: 'busybox:stable', volumes: ['./x:/host']}}",
	"a path of the user":                    "services: {a: {image: 'busybox:stable', volumes: ['~/x:/host']}}",
	"a path that looks as a volume":         "services: {a: {image: 'busybox:stable', volumes: [{type: volume, source: /etc, target: /host}]}}",
	"the socket of Docker":                  "services: {a: {image: 'busybox:stable', volumes: ['/var/run/docker.sock:/s']}}",
	"a pipe":                                "services: {a: {image: 'busybox:stable', volumes: [{type: npipe, source: /etc, target: /host}]}}",
	"a volume of a cluster":                 "services: {a: {image: 'busybox:stable', volumes: [{type: cluster, source: x, target: /host}]}}",
	"the volumes of another":                "services: {a: {image: 'busybox:stable', volumes_from: ['container:${DECOY}']}}",
	"a volume that is a path":               "services: {a: {image: 'busybox:stable', volumes: ['vol:/host']}}\nvolumes: {vol: {driver_opts: {type: none, o: bind, device: /etc}}}",
	"a volume that says it is memory":       "services: {a: {image: 'busybox:stable', volumes: ['vol:/host']}}\nvolumes: {vol: {driver_opts: {type: tmpfs, o: 'size=1m,bind', device: /etc}}}",
	"a volume that is a path, in capitals":  "services: {a: {image: 'busybox:stable', volumes: ['vol:/host']}}\nvolumes: {vol: {driver_opts: {TYPE: none, O: bind, DEVICE: /etc}}}",
	"a volume of the server that exists":    "services: {a: {image: 'busybox:stable', volumes: ['vol:/host']}}\nvolumes: {vol: {external: true, name: '${DECOY}'}}",
	"a volume with the name of another":     "services: {a: {image: 'busybox:stable', volumes: ['vol:/host']}}\nvolumes: {vol: {name: '${DECOY}'}}",
	"every privilege":                       "services: {a: {image: 'busybox:stable', privileged: true}}",
	"every privilege, in a variable":        "services: {a: {image: 'busybox:stable', privileged: '${YES}'}}",
	"every privilege, in an anchor":         "x-a: &a {privileged: true}\nservices: {a: {<<: *a, image: 'busybox:stable'}}",
	"a capability":                          "services: {a: {image: 'busybox:stable', cap_add: [SYS_ADMIN]}}",
	"a disk":                                "services: {a: {image: 'busybox:stable', devices: ['/dev/vda:/dev/vda']}}",
	"every device":                          "services: {a: {image: 'busybox:stable', device_cgroup_rules: ['a *:* rwm']}}",
	"no profile":                            "services: {a: {image: 'busybox:stable', security_opt: ['seccomp:unconfined']}}",
	"no profile, in another way":            "services: {a: {image: 'busybox:stable', security_opt: ['apparmor=unconfined']}}",
	"nothing hidden":                        "services: {a: {image: 'busybox:stable', security_opt: ['systempaths=unconfined']}}",
	"the network of the server":             "services: {a: {image: 'busybox:stable', network_mode: host}}",
	"the network of the server, as a list":  "services: {a: {image: 'busybox:stable', networks: [n]}}\nnetworks: {n: {external: true, name: host}}",
	"the network of the server, by default": "services: {a: {image: 'busybox:stable'}}\nnetworks: {default: {external: true, name: host}}",
	"the network of a container":            "services: {a: {image: 'busybox:stable', network_mode: 'container:${DECOY}'}}",
	"the network of a service":              "services: {a: {image: 'busybox:stable', network_mode: 'service:b'}, b: {image: 'busybox:stable', network_mode: host}}",
	"the processes of the server":           "services: {a: {image: 'busybox:stable', pid: host}}",
	"the processes of a container":          "services: {a: {image: 'busybox:stable', pid: 'container:${DECOY}'}}",
	"the memory of the server":              "services: {a: {image: 'busybox:stable', ipc: host}}",
	"the name of the server":                "services: {a: {image: 'busybox:stable', uts: host}}",
	"the users of the server":               "services: {a: {image: 'busybox:stable', userns_mode: host}}",
	"the cgroups of the server":             "services: {a: {image: 'busybox:stable', cgroup: host}}",
	"the cgroup of another":                 "services: {a: {image: 'busybox:stable', cgroup_parent: /system.slice}}",
	"another runtime":                       "services: {a: {image: 'busybox:stable', runtime: runc}}",
	"a setting of the server":               "services: {a: {image: 'busybox:stable', sysctls: {kernel.core_pattern: '|/x'}}}",
	"a card of the server":                  "services: {a: {image: 'busybox:stable'}}\nnetworks: {default: {driver: macvlan, driver_opts: {parent: eth0}}}",
	"the bridge of another":                 "services: {a: {image: 'busybox:stable'}}\nnetworks: {default: {driver_opts: {com.docker.network.bridge.name: docker0}}}",
	"the addresses of the server":           "services: {a: {image: 'busybox:stable'}}\nnetworks: {default: {ipam: {config: [{subnet: 198.51.100.0/24}]}}}",
	"a file of the panel":                   "services: {a: {image: 'busybox:stable', configs: [c]}}\nconfigs: {c: {file: /etc/passwd}}",
	"a secret of the panel":                 "services: {a: {image: 'busybox:stable', secrets: [c]}}\nsecrets: {c: {file: /data/opendeploy.db}}",
	"the variables of a file":               "services: {a: {image: 'busybox:stable', env_file: /proc/self/environ}}",
	"another file":                          "include: [/etc/compose.yaml]\nservices: {a: {image: 'busybox:stable'}}",
	"a service of another file":             "services: {a: {extends: {file: /etc/compose.yaml, service: a}}}",
	"a command after the start":             "services: {a: {image: 'busybox:stable', post_start: [{command: id, privileged: true}]}}",
	"the container of another":              "services: {a: {image: 'busybox:stable', container_name: '${DECOY}'}}",
	"the labels of another":                 "services: {a: {image: 'busybox:stable', labels: {com.docker.compose.project: '${DECOY}'}}}",
}

func TestIntegrationAFileCannotReachTheServer(t *testing.T) {
	engine := dockertest.Real(t)
	defer func() { _ = engine.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	everything := docker.ChangeOptions{AllowHostAccess: true}
	if err := engine.PullImage(ctx, "busybox:stable", nil, everything, func(docker.PullProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var random [4]byte
	_, _ = rand.Read(random[:])
	name := "opendeploy-test-" + hex.EncodeToString(random[:])
	decoy := name + "-decoy"
	remove := func(project string) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = engine.RemoveStack(ctx, project, true, docker.ChangeOptions{AllowHostAccess: true})
	}
	t.Cleanup(func() { remove(decoy); remove(name) })

	labels := map[string]string{"io.opendeploy.test": "1", "com.docker.compose.project": decoy, "com.docker.compose.service": "a", "com.docker.compose.container-number": "1", "com.docker.compose.oneoff": "False"}
	if err := engine.CreateVolume(ctx, docker.VolumeSpec{Name: decoy, Labels: labels}, everything); err != nil {
		t.Fatal(err)
	}
	created, err := engine.CreateContainer(ctx, docker.ContainerSpec{
		Name: decoy, Image: "busybox:stable", Command: []string{"sleep", "600"}, Init: true, Networks: []string{"host"}, Labels: labels,
		Mounts: []docker.MountSpec{{Type: docker.MountVolume, Source: decoy, Target: "/data"}},
	}, everything)
	if err != nil {
		t.Fatal(err)
	}

	// deploy does what the API does for an operator. It returns the error of
	// the file, or the one of Docker.
	deploy := func(project, file string) (docker.StackSpec, error) {
		stack, err := Load(ctx, Source{Name: project, File: file, Variables: "DECOY=" + decoy + "\nYES=true\nETC=/etc\n"})
		if err != nil {
			return docker.StackSpec{}, err
		}
		stack.Spec.Key = []byte("only for the tests")
		return stack.Spec, engine.DeployStack(ctx, stack.Spec, docker.ChangeOptions{}, func(docker.StackProgress) {})
	}
	inside := func(project string) (names []string) {
		t.Helper()
		list, err := engine.Containers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.Project == project {
				names = append(names, c.Name)
			}
		}
		return names
	}

	for what, file := range escapes {
		_, err := deploy(name, file)
		var refused *docker.HostAccessError
		var wrong *Error
		switch {
		case err == nil:
			t.Errorf("%s: Docker has it", what)
			remove(name)
		case errors.As(err, &wrong), errors.As(err, &refused), errors.Is(err, docker.ErrNameTaken):
			t.Logf("%s: %v", what, err)
		default:
			// Docker refused it, and not the panel. It is not a hole, but the
			// panel has to know first.
			t.Errorf("%s: only Docker refused it: %v", what, err)
		}
		if left := inside(name); len(left) > 0 {
			t.Errorf("%s: it created %q", what, left)
			remove(name)
		}
	}

	// The name of the stack wins over the one in the file. With the name of the
	// project of the administrator, it cannot replace what is there.
	named, err := Load(ctx, Source{Name: name, File: "name: '" + decoy + "'\nservices: {a: {image: a}}"})
	if err != nil || named.Spec.Name != name || named.Spec.Networks[0].Name != name+"_default" {
		t.Errorf("the name of the file: %+v, %v", named.Spec, err)
	}
	var refused *docker.HostAccessError
	if _, err := deploy(decoy, "services: {a: {image: 'busybox:stable', command: sleep 600}}"); !errors.As(err, &refused) {
		t.Errorf("replace the container of the administrator: %v", err)
	}
	if left := inside(decoy); !slices.Equal(left, []string{decoy}) {
		t.Errorf("the project of the administrator has %q", left)
	}
	if c, err := engine.Container(ctx, decoy); err != nil || c.ID != created.ID || c.State != "running" {
		t.Errorf("the container of the administrator: %+v, %v", c, err)
	}

	// What looks dangerous and is not. The engine says what the container has,
	// and the container says what it sees of the server.
	if _, err := deploy(name, `
services:
  a:
    image: busybox:stable
    command: sh -c 'cat /proc/mounts; echo end; exec sleep 600'
    init: true
    cap_drop: [ALL]
    security_opt: ['no-new-privileges:true']
    sysctls: {net.ipv4.ip_unprivileged_port_start: 0}
    tmpfs: ['/scratch:size=1m']
    extra_hosts: ['server:host-gateway']
    group_add: ['0']
    volumes: ['vol:/v', '/anonymous']
    labels: {io.opendeploy.test: '1'}
  b:
    image: busybox:stable
    command: sh -c 'cat /proc/mounts; echo end; exec sleep 600'
    init: true
    network_mode: service:a
    pid: service:a
    labels: {io.opendeploy.test: '1'}
volumes: {vol: {driver_opts: {type: tmpfs, o: size=1m, device: tmpfs}, labels: {io.opendeploy.test: '1'}}}
networks: {default: {labels: {io.opendeploy.test: '1'}}}
`); err != nil {
		t.Fatal(err)
	}
	for _, name := range inside(name) {
		raw, err := engine.InspectContainer(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			HostConfig struct {
				Privileged                                         bool
				CapAdd, Devices, DeviceRequests, DeviceCgroupRules []any
				Binds, VolumesFrom, SecurityOpt                    []string
				NetworkMode, PidMode, IpcMode, UTSMode, UsernsMode string
				CgroupnsMode                                       string
				Mounts                                             []struct{ Type, Source string }
			}
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		h := c.HostConfig
		if h.Privileged || len(h.CapAdd)+len(h.Devices)+len(h.DeviceRequests)+len(h.DeviceCgroupRules)+len(h.VolumesFrom) > 0 {
			t.Errorf("%s has more than it asked for: %+v", name, h)
		}
		for _, mode := range []string{h.NetworkMode, h.PidMode, h.IpcMode, h.UTSMode, h.UsernsMode, h.CgroupnsMode} {
			if mode == "host" {
				t.Errorf("%s shares something with the server: %+v", name, h)
			}
		}
		if slices.ContainsFunc(h.Binds, func(bind string) bool { return strings.HasPrefix(bind, "/") }) {
			t.Errorf("%s has the paths %q", name, h.Binds)
		}
		for _, m := range h.Mounts {
			if m.Type != "volume" && m.Type != "tmpfs" {
				t.Errorf("%s mounts %+v", name, m)
			}
		}

		// The memory of the server is hidden, and its settings are only to read.
		seen := map[string]string{}
		end := errors.New("the end of the list")
		err = engine.ContainerLogs(ctx, name, docker.LogOptions{Tail: 1000}, func(lines []docker.LogLine) error {
			for _, line := range lines {
				if line.Text == "end" {
					return end
				}
				if fields := strings.Fields(line.Text); len(fields) > 3 {
					seen[fields[1]] = fields[3]
				}
			}
			return nil
		})
		if !errors.Is(err, end) {
			t.Fatalf("the mounts of %s: %v", name, err)
		}
		if _, hidden := seen["/proc/kcore"]; !hidden {
			t.Errorf("%s sees the memory of the server: %v", name, seen)
		}
		for _, path := range []string{"/proc/sys", "/proc/sysrq-trigger"} {
			if options := strings.Split(seen[path], ","); !slices.Contains(options, "ro") {
				t.Errorf("%s can write in %s: %v", name, path, seen)
			}
		}
	}
}
