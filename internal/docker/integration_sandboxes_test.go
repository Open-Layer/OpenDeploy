//go:build integration

package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// A sandbox with a real engine: what it can do, and above all what it cannot.
func TestIntegrationSandbox(t *testing.T) {
	c, ctx := engine(t)
	if err := c.PullImage(ctx, shellImage, nil, everything, func(PullProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(testName(t), "opendeploy-test-")
	open := func(name string, change func(s *SandboxSpec)) Sandbox {
		t.Helper()
		spec := SandboxSpec{Name: name, Image: shellImage, Owner: 1, CPUs: 0.5, Memory: 64 << 20, Life: 2 * time.Minute, Env: []EnvVar{{Name: "GREETING", Value: "hello world"}}}
		if change != nil {
			change(&spec)
		}
		one, err := c.OpenSandbox(ctx, spec)
		if err != nil {
			t.Fatal(err)
		}
		cleanup(t, func(ctx context.Context) { _ = c.CloseSandbox(ctx, name) })
		return one
	}
	run := func(name, command string, limit time.Duration) SandboxResult {
		t.Helper()
		result, err := c.RunInSandbox(ctx, name, SandboxRun{Command: []string{"/bin/sh", "-c", command}, Input: []byte("from outside"), Limit: limit, Output: 1000})
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		return result
	}
	open(name, nil)

	if got := run(name, `cat; echo " $GREETING $(id -u) $(pwd)"; echo bad >&2; exit 3`, 10*time.Second); got.ExitCode != 3 || string(got.Stdout) != "from outside hello world 0 /workspace\n" || string(got.Stderr) != "bad\n" || got.TimedOut || got.Cut {
		t.Errorf("a command: %+v %q %q", got, got.Stdout, got.Stderr)
	}
	// What a command writes stays for the next one, also as another user.
	if got := run(name, `echo 1 > file && chown 1000:1000 file && stat -c %u file`, 10*time.Second); strings.TrimSpace(string(got.Stdout)) != "1000" {
		t.Errorf("changing the owner: %q %q", got.Stdout, got.Stderr)
	}
	if got := run(name, "sleep 30", time.Second); !got.TimedOut || got.ExitCode == 0 || got.Took > 6*time.Second {
		t.Errorf("a long command: %+v", got)
	}
	if got := run(name, "seq 1 2000", 10*time.Second); !got.Cut || !strings.HasPrefix(string(got.Stdout), "1\n2\n") || !strings.HasSuffix(string(got.Stdout), "\n2000\n") {
		t.Errorf("a long output: %t %q", got.Cut, got.Stdout)
	}
	if got := run(name, "ls /sys/class/net; wget -T 3 -q -O - http://1.1.1.1", 10*time.Second); strings.Contains(string(got.Stdout), "eth0") || got.ExitCode == 0 {
		t.Errorf("without a network it reaches the Internet: %+v %q", got, got.Stdout)
	}
	// It cannot use what is not of its files.
	for _, command := range []string{"mknod /dev/disk b 8 0", "mount -t tmpfs none /mnt", "echo 1 > /proc/sys/kernel/panic", "chroot / true", "hostname other"} {
		if got := run(name, command, 10*time.Second); got.ExitCode == 0 {
			t.Errorf("%s worked", command)
		}
	}
	// An engine can end all of it when it has no memory left.
	open(name+"-m", nil)
	if got := run(name+"-m", "head -c 90000000 /dev/zero | tail -c 90000000 | wc -c", 20*time.Second); strings.Contains(string(got.Stdout), "90000000") {
		t.Errorf("it used more memory than its limit: %+v %q", got, got.Stdout)
	}

	// Two that reach the Internet do not reach each other.
	first := open(name+"-a", func(s *SandboxSpec) { s.Internet, s.Port = true, 8000 })
	open(name+"-b", func(s *SandboxSpec) { s.Internet = true })
	if first.HostPort == 0 || first.Public {
		t.Errorf("the port of the server is %+v", first)
	}
	run(first.Name, "echo hi > index.html; httpd -p 8000", 10*time.Second)
	if got := run(first.Name, "wget -T 3 -q -O - http://127.0.0.1:8000", 10*time.Second); string(got.Stdout) != "hi\n" {
		t.Fatalf("its own server does not answer: %+v %q %q", got, got.Stdout, got.Stderr)
	}
	address := strings.TrimSpace(string(run(first.Name, "hostname -i", 10*time.Second).Stdout))
	if got := run(name+"-b", "wget -T 3 -q -O - http://"+address+":8000", 10*time.Second); got.ExitCode == 0 || address == "" {
		t.Errorf("a sandbox reaches another one at %q: %q", address, got.Stdout)
	}
	if got := run(name+"-b", "wget -T 10 -q -O /dev/null http://example.com", 15*time.Second); got.ExitCode != 0 {
		t.Errorf("with a network it does not reach the Internet: %+v %q", got, got.Stderr)
	}

	for _, one := range []string{name, name + "-a", name + "-b"} {
		if err := c.CloseSandbox(ctx, one); err != nil {
			t.Error(err)
		}
	}
	if left, err := c.Networks(ctx); err != nil || slices.ContainsFunc(left, func(n Network) bool { return n.Name == SandboxContainer(name+"-a") }) {
		t.Errorf("the network of a sandbox stays: %+v, %v", left, err)
	}
	if _, err := c.RunInSandbox(ctx, name, SandboxRun{Command: []string{"ls"}, Limit: time.Second}); !errors.Is(err, ErrNotFound) {
		t.Errorf("after closing it: %v", err)
	}

	// The code of one can stop its clock, and then somebody has to end it. This
	// is why internal/sandboxes looks at the time too.
	open(name+"-d", func(s *SandboxSpec) { s.Life = 3 * time.Second })
	run(name+"-d", `for p in /proc/[0-9]*; do if [ "$(cat $p/comm)" = sleep ]; then kill -STOP "${p#/proc/}"; fi; done`, 2*time.Second)
	time.Sleep(4 * time.Second)
	if all, err := c.Sandboxes(ctx); err != nil || !slices.ContainsFunc(all, func(s Sandbox) bool { return s.Name == name+"-d" && time.Now().After(s.Until) }) {
		t.Errorf("a sandbox that stopped its clock: %+v, %v", all, err)
	}
	if err := c.CloseSandbox(ctx, name+"-d"); err != nil {
		t.Errorf("closing it: %v", err)
	}

	// One ends by itself, with a command in the middle, and leaves nothing.
	open(name+"-c", func(s *SandboxSpec) { s.Life = 3 * time.Second })
	if got := run(name+"-c", "sleep 20", 20*time.Second); got.ExitCode == 0 || got.Took > 15*time.Second {
		t.Errorf("a command of a sandbox that ended: %+v", got)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if _, err := c.Container(ctx, SandboxContainer(name+"-c")); errors.Is(err, ErrNotFound) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sandbox is still there")
		}
	}
}
