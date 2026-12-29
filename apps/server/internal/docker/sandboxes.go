package docker

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Sandboxes is what the panel needs to try code that nobody read, as the one
// that a program writes. Each one is a container that ends by itself, and that
// reaches nothing of the server nor of the applications. See
// docs/adr/0022-sandboxes.md.
type Sandboxes interface {
	// OpenSandbox starts one. The engine has to have its image.
	OpenSandbox(ctx context.Context, spec SandboxSpec) (Sandbox, error)
	// Sandboxes lists the ones that run, the newest first.
	Sandboxes(ctx context.Context) ([]Sandbox, error)
	// RunInSandbox runs a program in one until it ends, and at most for
	// options.Limit.
	RunInSandbox(ctx context.Context, name string, options SandboxRun) (SandboxResult, error)
	// CloseSandbox deletes one, with everything that it has.
	CloseSandbox(ctx context.Context, name string) error
}

const (
	// sandboxName starts the name of the container of each one, and
	// sandboxNetwork is where the ones that reach the Internet are.
	sandboxName    = "opendeploy-sandbox-"
	sandboxNetwork = "opendeploy-sandboxes"
	// SandboxFolder is where a program starts.
	SandboxFolder = "/workspace"
)

// IsSandbox says whether a name is the one of the container of a sandbox. Only
// who has access to the server can give it to another one.
func IsSandbox(name string) bool { return strings.HasPrefix(name, sandboxName) }

// SandboxContainer is the name of the container of a sandbox.
func SandboxContainer(name string) string { return sandboxName + name }

// IsTemporary says whether a name is the one of a container that the panel
// deletes by itself, so nobody has to know that it ended.
func IsTemporary(name string) bool {
	return IsCopier(name) || IsSandbox(name) || strings.HasPrefix(name, restarterName) || strings.HasPrefix(name, hostName)
}

// ErrSandboxImage says that an image cannot be a sandbox: it does not have the
// programs sh, sleep and timeout.
var ErrSandboxImage = errors.New("docker: the image does not have the programs that a sandbox needs")

// SandboxSpec is a new sandbox.
type SandboxSpec struct {
	// Name is the one that a person sees, without the start of the container.
	Name  string
	Image string
	// Owner is the user that opened it.
	Owner  int64
	CPUs   float64
	Memory int64
	Life   time.Duration
	// Internet lets it reach other computers, also the ones of the network of the
	// server. No other sandbox and no application is in its network.
	Internet bool
	// Runtime is another one of the engine that keeps the container further from
	// the kernel, as gVisor, or empty.
	Runtime string
	Env     []EnvVar
	// Port is one of the sandbox that the engine publishes in a free port of the
	// server, or zero. Only the server itself reaches it, unless it is Public.
	Port   uint16
	Public bool
}

// Sandbox is one that runs.
type Sandbox struct {
	ID       string
	Name     string
	Image    string
	Owner    int64
	CPUs     float64
	Memory   int64
	Internet bool
	Runtime  string
	Created  time.Time
	// Until is when it ends.
	Until time.Time
	// Port is the one of the sandbox, and HostPort the one of the server, or zero.
	Port     uint16
	HostPort uint16
	Public   bool
}

// SandboxRun is a program for a sandbox.
type SandboxRun struct {
	Command []string
	Input   []byte
	// Limit is how long it can take, and Output how much of each of its outputs
	// comes back.
	Limit  time.Duration
	Output int
}

// SandboxResult is what a program did.
type SandboxResult struct {
	ExitCode int
	// Stdout and Stderr have the start and the end of each output when it is
	// longer than what somebody asked for.
	Stdout []byte
	Stderr []byte
	// Cut says that one of them is not complete.
	Cut bool
	// TimedOut says that the program did not end by itself.
	TimedOut bool
	Took     time.Duration
}
