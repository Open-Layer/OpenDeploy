package remote

import (
	"cmp"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The script and the panel offer an engine on the same systems. The panel asks less
// from the Podman of another server than from its own.
func TestTheScriptHasTheSameSystems(t *testing.T) {
	script, err := os.ReadFile("../../../../deploy/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, list, found := strings.Cut(string(script), "\noffers_podman() {\n")
	list, _, ends := strings.Cut(list, "\n}\n")
	if !found || !ends {
		t.Fatal("the script has no list of systems")
	}
	line := regexp.MustCompile(`(?m)^  ([a-z |]+)\) oldest=(\d+)(?: && \{ .* \|\| oldest=(\d+); \})? ;;$`)
	got := map[string]int{}
	for _, match := range line.FindAllStringSubmatch(list, -1) {
		number, _ := strconv.Atoi(cmp.Or(match[3], match[2]))
		for _, id := range strings.Split(match[1], " | ") {
			got[id] = number
		}
	}
	want := map[string]int{}
	for id, from := range offers {
		want[id] = from.podman
	}
	if !maps.Equal(got, want) {
		t.Errorf("the script offers Podman from %v, and the panel from %v", got, want)
	}
}

// The commands that install an engine are constants, and every shell gives them to
// sh as they are. They only give the script to root.
func TestInstallCommands(t *testing.T) {
	tools := t.TempDir()
	tool := func(name, content string) {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\n"+content+"\n"), 0o755); err != nil { //nolint:gosec // it has to run
			t.Fatal(err)
		}
	}
	run := func(shell, text string) (string, int) {
		cmd := exec.CommandContext(t.Context(), shell, "-c", command(text))
		cmd.Stdin = strings.NewReader("main() { echo \"it runs with $*\"; echo oops >&2; exit 3; }\nmain \"$@\"\n")
		cmd.Env = append(os.Environ(), "PATH="+tools+":"+os.Getenv("PATH"))
		output, err := cmd.Output()
		var ended *exec.ExitError
		if err != nil && !errors.As(err, &ended) {
			t.Fatal(err)
		}
		return string(output), cmd.ProcessState.ExitCode()
	}
	shells := slices.DeleteFunc([]string{"/bin/sh", "/bin/bash", "/bin/zsh", "/bin/dash", "/bin/tcsh"}, func(shell string) bool {
		_, err := os.Stat(shell)
		return err != nil
	})
	if len(installs) != 2 {
		t.Fatalf("there are %d engines", len(installs))
	}
	for engine, languages := range installs {
		for language, text := range languages {
			if strings.ContainsAny(text, "'\\!\n") {
				t.Errorf("a shell can change this text: %s", text)
			}
			want := "it runs with --only-engine " + string(engine) + " --lang " + language + "\noops\n"
			for _, shell := range shells {
				for _, user := range []struct {
					name, id, sudo string
					output         string
					code           int
				}{
					{"root", "echo 0", "echo nobody asks for sudo; exit 9", want, 3},
					{"a user with sudo", "echo 1000", `[ "$1" = -n ] && shift && echo "as root" >>` + tools + `/log && exec "$@"`, want, 3},
					{"a user without it", "echo 1000", "echo a password is required >&2; exit 1", "", needsRoot},
				} {
					tool("id", user.id)
					tool("sudo", user.sudo)
					if output, code := run(shell, text); output != user.output || code != user.code {
						t.Errorf("%s, %s: it wrote %q and ended with %d", shell, user.name, output, code)
					}
				}
			}
		}
	}
	if log, err := os.ReadFile(filepath.Join(tools, "log")); err != nil || !strings.HasPrefix(string(log), "as root\n") { //nolint:gosec // it is ours
		t.Error("sudo did not run the script")
	}
}

func TestInstall(t *testing.T) {
	server, target, key := newServer(t)
	conn := open(t, target, key, "")
	script := []byte("the script\n" + strings.Repeat("# a long line of the script\n", 20_000))
	var (
		mu     sync.Mutex
		asked  string
		got    []byte
		code   int
		listen = true
	)
	server.Run(func(command string, in io.Reader, out io.Writer) int {
		mu.Lock()
		defer mu.Unlock()
		asked, got = command, nil
		if listen {
			got, _ = io.ReadAll(in)
		}
		_, _ = io.WriteString(out, "one\n")
		_, _ = io.WriteString(out, "two\n")
		return code
	})
	said := ""
	install := func(engine Engine, language string) error {
		said = ""
		return conn.Install(t.Context(), engine, language, script, func(text string) { said += text })
	}
	if err := install(EnginePodman, "es"); err != nil || said != "one\ntwo\n" {
		t.Fatalf("it said %q, and %v", said, err)
	}
	mu.Lock()
	if string(got) != string(script) || !strings.Contains(asked, "--only-engine podman --lang es") {
		t.Errorf("the server received %d bytes for %q", len(got), asked)
	}
	code = 1
	mu.Unlock()
	if err := install(EngineDocker, "en"); !errors.Is(err, ErrNotInstalled) || said != "one\ntwo\n" {
		t.Errorf("a script that failed said %q, and %v", said, err)
	}
	// A user without root does not listen to the script.
	mu.Lock()
	code, listen = needsRoot, false
	mu.Unlock()
	if err := install(EngineDocker, "en"); !errors.Is(err, ErrNeedsRoot) {
		t.Errorf("a user without root: %v", err)
	}
	for _, wrong := range []Engine{"", "docker; reboot", "containerd"} {
		if err := install(wrong, "en"); !errors.Is(err, ErrNotOffered) {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	if err := install(EngineDocker, "fr"); !errors.Is(err, ErrNotOffered) {
		t.Errorf("another language: %v", err)
	}
	// The connection ends in the middle.
	server.Run(func(string, io.Reader, io.Writer) int {
		server.Cut()
		return 0
	})
	if err := install(EngineDocker, "en"); ProblemOf(err) != Lost {
		t.Errorf("a connection that ended: %v", err)
	}
}

// Podman is only for the systems whose packages have one that is new enough.
func TestOffers(t *testing.T) {
	both, docker, none := "docker podman", "docker", ""
	for _, test := range []struct{ lines, want string }{
		{"ID=ubuntu\nVERSION_ID=\"24.04\"", both},
		{"ID=ubuntu\nVERSION_ID=\"22.04\"", docker},
		{"ID=debian\nVERSION_ID=\"12\"", both},
		{"ID=debian\nVERSION_ID=\"11\"", docker},
		{"ID=\"rocky\"\nVERSION_ID=\"9.6\"", both},
		{"ID=\"almalinux\"\nVERSION_ID=\"8.10\"", docker},
		{"ID=fedora\nVERSION_ID=43", both},
		{"ID=alpine\nVERSION_ID=3.23.0", none},
		{"ID=debian", none},
		{"", none},
	} {
		system := parseSystem("docker=missing\npodman=missing\nPRETTY_NAME=\"Some Linux\"\n"+test.lines+"\n", "")
		names := []string{}
		for _, engine := range system.Offers {
			names = append(names, string(engine))
			if !system.CanInstall(engine) {
				t.Errorf("%q: it does not install %s", test.lines, engine)
			}
		}
		if got := strings.Join(names, " "); got != test.want {
			t.Errorf("%q offers %q", test.lines, got)
		}
	}
	if system := parseSystem("docker=stopped\npodman=missing\nID=debian\nVERSION_ID=13\n", ""); system.CanInstall(EnginePodman) || system.CanInstall(EngineDocker) {
		t.Error("a server with an engine offers another one")
	}
}

// The script has the same list of systems with a Podman that is new enough.
func TestTheScriptHasTheSameList(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for id, from := range offers {
		if id != "rhel" && id != "centos" && id != "rocky" && id != "almalinux" && id != "ol" {
			line := id + ") oldest="
			_, after, found := strings.Cut(text, line)
			after, _, _ = strings.Cut(after, ";;")
			if !found || !strings.Contains("oldest="+after, "oldest="+strconv.Itoa(from.podman)) {
				t.Errorf("the script does not have %d for %s", from.podman, id)
			}
		} else if !strings.Contains(text, "rhel | centos | rocky | almalinux | ol) oldest="+strconv.Itoa(from.podman)+" ;;") {
			t.Errorf("the script does not have %d for %s", from.podman, id)
		}
	}
}
