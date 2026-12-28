package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/sandboxes"
)

const (
	// openTime is how long a sandbox can take to start, with the download of its
	// image, and runTime how long a command can take.
	openTime = 10 * time.Minute
	runTime  = 10 * time.Minute
	// usualRun is how long one can take when nobody says it.
	usualRun = time.Minute
	// The usual sandbox.
	usualCPUs    = 1
	usualMemory  = 512 << 20
	usualMinutes = 30
	kindSandbox  = "sandbox"
)

// SandboxTemplate is an image that is good for a sandbox.
type SandboxTemplate struct {
	ID    string `json:"id" example:"python"`
	Name  string `json:"name" example:"Python 3.14"`
	Image string `json:"image" example:"python:3.14-slim"`
}

// SandboxOptions is what a sandbox of a server can have.
type SandboxOptions struct {
	Templates []SandboxTemplate `json:"templates"`
	CPUs      int               `json:"cpus" doc:"The processors of the server."`
	Memory    int64             `json:"memory" doc:"The memory of the server, in bytes."`
	Runtimes  []string          `json:"runtimes" doc:"The runtimes of the engine that keep a sandbox further from the kernel of the server, as gVisor. Usually there is none."`
	Limit     int               `json:"limit" doc:"How many sandboxes can run at once on the server."`
}

// NewSandbox is what a new sandbox needs.
type NewSandbox struct {
	Name     string   `json:"name,omitempty" maxLength:"40" pattern:"^([a-z0-9][a-z0-9-]*)?$" example:"try-the-parser" doc:"Without it, the panel chooses one."`
	Template string   `json:"template,omitempty" maxLength:"32" example:"python" doc:"One of the templates of the options. It is not needed with an image."`
	Image    string   `json:"image,omitempty" maxLength:"512" example:"python:3.14" doc:"Another image, which needs the permission \"resources.write\" too. It needs the programs sh, sleep and timeout."`
	CPUs     float64  `json:"cpus,omitempty" minimum:"0" maximum:"1024" example:"1" doc:"How many processors it can use. Without it, one."`
	Memory   int64    `json:"memory,omitempty" minimum:"0" example:"536870912" doc:"Its memory, in bytes, from 64 MiB. Without it, 512 MiB."`
	Minutes  int      `json:"minutes,omitempty" minimum:"0" maximum:"1440" example:"30" doc:"How long it lives. After them, it is deleted with everything that it has. Without it, 30."`
	Internet bool     `json:"internet,omitempty" doc:"Whether it reaches other computers. It also reaches the ones of the network of the server, and what the server publishes. Without it, it has no network."`
	Runtime  string   `json:"runtime,omitempty" maxLength:"64" doc:"One of the runtimes of the options."`
	Env      []EnvVar `json:"env,omitempty" maxItems:"100"`
	Port     uint16   `json:"port,omitempty" example:"8000" doc:"A port of the sandbox that the server publishes in one of its own that is free. It needs internet, and the permission \"resources.write\" too."`
	Public   bool     `json:"public,omitempty" doc:"Whether everybody that reaches the server reaches the port. Without it, only the server itself does."`
}

// Sandbox is one that runs.
type Sandbox struct {
	Name      string    `json:"name"`
	Container string    `json:"container" doc:"The name of its container."`
	Image     string    `json:"image"`
	Mine      bool      `json:"mine" doc:"Whether the user of the request opened it."`
	CPUs      float64   `json:"cpus"`
	Memory    int64     `json:"memory"`
	Internet  bool      `json:"internet"`
	Runtime   string    `json:"runtime" doc:"Empty for the usual one."`
	Port      uint16    `json:"port" doc:"The port of the sandbox that is published, or zero."`
	HostPort  uint16    `json:"hostPort" doc:"The port of the server where it is."`
	Public    bool      `json:"public"`
	CreatedAt time.Time `json:"createdAt"`
	EndsAt    time.Time `json:"endsAt"`
}

// SandboxCommand is what to run in a sandbox.
type SandboxCommand struct {
	Command string `json:"command" minLength:"1" maxLength:"65536" example:"pip install pytest && pytest" doc:"For sh, as root of the sandbox, in /workspace. What it leaves running in the background goes on."`
	Input   string `json:"input,omitempty" maxLength:"524288" doc:"What the command reads."`
	Seconds int    `json:"seconds,omitempty" minimum:"0" maximum:"600" example:"60" doc:"How long it can take. Without it, 60."`
}

// SandboxOutput is what a command did.
type SandboxOutput struct {
	ExitCode int     `json:"exitCode" doc:"Zero when it went well."`
	Stdout   string  `json:"stdout" doc:"Up to 128 KiB. Of a longer one, the start and the end."`
	Stderr   string  `json:"stderr"`
	Cut      bool    `json:"cut" doc:"Whether one of the two is not complete."`
	TimedOut bool    `json:"timedOut" doc:"Whether it did not end in its time, and the sandbox ended it."`
	Seconds  float64 `json:"seconds" doc:"How long it took."`
}

// SandboxFile is a file of a sandbox.
type SandboxFile struct {
	Path       string `json:"path" minLength:"1" maxLength:"4096" example:"src/main.py" doc:"From /workspace, unless it starts with /."`
	Content    string `json:"content,omitempty" maxLength:"800000" doc:"Its text, or its bytes in base64. Without it, the file is empty."`
	Base64     bool   `json:"base64,omitempty" doc:"Whether the content is in base64."`
	Executable bool   `json:"executable,omitempty"`
}

// SandboxFiles are files to write in a sandbox.
type SandboxFiles struct {
	Files []SandboxFile `json:"files" minItems:"1" maxItems:"100"`
}

// SandboxContent is what a file of a sandbox has.
type SandboxContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Base64  bool   `json:"base64" doc:"Whether it is not a text, so the content is in base64."`
}

type sandboxInput struct {
	Name string `path:"name" minLength:"1" maxLength:"40" doc:"The name of the sandbox."`
}

func whoOf(ctx context.Context) sandboxes.Who {
	return sandboxes.Who{ID: auth.PrincipalFrom(ctx).UserID, Everything: can(ctx, rbac.ResourcesWrite)}
}

func sandboxOf(one docker.Sandbox, user int64) Sandbox {
	return Sandbox{
		Name: one.Name, Container: docker.SandboxContainer(one.Name), Image: one.Image, Mine: one.Owner == user, CPUs: one.CPUs, Memory: one.Memory, Internet: one.Internet,
		Runtime: one.Runtime, Port: one.Port, HostPort: one.HostPort, Public: one.Public, CreatedAt: one.Created, EndsAt: one.Until,
	}
}

func sandboxError(err error) error {
	switch {
	case errors.Is(err, sandboxes.ErrTooMany):
		return spec.Conflict("sandbox.too_many", "close one of the sandboxes of the server first")
	case errors.Is(err, sandboxes.ErrTooBusy):
		return spec.TooManyRequests("sandbox.busy", "too many commands are running in the sandboxes", 5*time.Second)
	case errors.Is(err, sandboxes.ErrTemplate):
		return spec.Invalid("template", "not_allowed", "it is not one of the templates")
	case errors.Is(err, sandboxes.ErrImageFree):
		return spec.Forbidden("sandbox.only_templates", "another image needs the permission to create containers: choose a template")
	case errors.Is(err, sandboxes.ErrRuntime):
		return spec.Invalid("runtime", "not_allowed", "the server does not have this runtime for a sandbox")
	case errors.Is(err, sandboxes.ErrCPUs):
		return spec.Invalid("cpus", "too_large", "the server does not have so many processors")
	case errors.Is(err, sandboxes.ErrMemory):
		return spec.Invalid("memory", "too_large", "the server does not have so much memory")
	case errors.Is(err, sandboxes.ErrNoFile):
		return spec.NotFound("sandbox.no_file", "the sandbox does not have this file")
	case errors.Is(err, sandboxes.ErrLongFile):
		return spec.Conflict("sandbox.long_file", "the file has more than 512 KiB: read a part of it with a command")
	case errors.Is(err, sandboxes.ErrFile):
		return spec.Conflict("sandbox.file_failed", strings.TrimPrefix(err.Error(), sandboxes.ErrFile.Error()+": "))
	case errors.Is(err, docker.ErrSandboxImage):
		return spec.Conflict("sandbox.image_unfit", "the image does not have the programs sh, sleep and timeout")
	}
	return dockerError(err, kindSandbox)
}

func registerSandboxes(reg *spec.Registry, deps Dependencies) {
	const base = onServer + "/sandboxes"
	use := string(rbac.SandboxesUse)

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.options", Method: http.MethodGet, Path: onServer + "/sandbox-options", Tag: tagSandboxes, Permission: use,
		Summary: "Says what a sandbox of the server can have.",
	}, func(ctx context.Context, _ *struct{}) (SandboxOptions, error) {
		offers, err := deps.Sandboxes.Offers(ctx, on(ctx).Engine)
		if err != nil {
			return SandboxOptions{}, dockerError(err, kindSandbox)
		}
		out := SandboxOptions{CPUs: offers.CPUs, Memory: offers.Memory, Runtimes: offers.Runtimes, Limit: sandboxes.MaxOpen}
		for _, one := range sandboxes.Templates {
			out.Templates = append(out.Templates, SandboxTemplate(one))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.list", Method: http.MethodGet, Path: base, Tag: tagSandboxes, Permission: use,
		Summary:     "Lists the sandboxes that run on the server.",
		Description: "Whoever can create containers sees all of them. The rest, and a token that is only for sandboxes, see the ones of their user.",
	}, func(ctx context.Context, _ *struct{}) ([]Sandbox, error) {
		who := whoOf(ctx)
		found, err := deps.Sandboxes.List(ctx, on(ctx).Engine, who)
		out := make([]Sandbox, 0, len(found))
		for _, one := range found {
			out = append(out, sandboxOf(one, who.ID))
		}
		return out, sandboxError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.open", Method: http.MethodPost, Path: base, Tag: tagSandboxes, Permission: use, Status: http.StatusCreated, Timeout: openTime,
		Summary: "Opens a sandbox: a container to try code, which ends by itself.",
		Description: "It has no volume, no path of the server and no network with an application, and its root cannot do more than install packages in it. " +
			"The first time, the server downloads the image, which can take some minutes.",
	}, func(ctx context.Context, in *struct{ Body NewSandbox }) (Sandbox, error) {
		b, who := in.Body, whoOf(ctx)
		note(ctx, "sandbox", b.Name)
		switch {
		case b.Memory != 0 && b.Memory < sandboxes.MinMemory:
			return Sandbox{}, spec.Invalid("memory", "too_small", "it is at least 64 MiB")
		case b.CPUs != 0 && b.CPUs < 0.1:
			return Sandbox{}, spec.Invalid("cpus", "too_small", "it is at least 0.1")
		case b.Port != 0 && !who.Everything:
			return Sandbox{}, spec.Forbidden("sandbox.no_port", "to publish a port needs the permission to create containers")
		case b.Port != 0 && !b.Internet:
			return Sandbox{}, spec.Invalid("port", "needs_internet", "a sandbox without a network cannot publish a port")
		}
		s := sandboxes.Spec{Template: b.Template, SandboxSpec: docker.SandboxSpec{
			Name: b.Name, Image: b.Image, CPUs: b.CPUs, Memory: b.Memory, Life: time.Duration(b.Minutes) * time.Minute, Internet: b.Internet, Runtime: b.Runtime,
			Port: b.Port, Public: b.Port != 0 && b.Public,
		}}
		if s.CPUs == 0 {
			s.CPUs = usualCPUs
		}
		if s.Memory == 0 {
			s.Memory = usualMemory
		}
		if s.Life == 0 {
			s.Life = usualMinutes * time.Minute
		}
		for _, variable := range b.Env {
			if variable.Name == "" || strings.ContainsAny(variable.Name, "=\x00") || variable.Value == nil || strings.Contains(*variable.Value, "\x00") {
				return Sandbox{}, spec.Invalid("env", "invalid_format", "a variable needs a name without =, and a value")
			}
			s.Env = append(s.Env, docker.EnvVar{Name: variable.Name, Value: *variable.Value})
		}
		one, err := deps.Sandboxes.Open(ctx, on(ctx).ID, on(ctx).Engine, who, s)
		if err == nil {
			note(ctx, "sandbox", one.Name, "image", one.Image)
		}
		deps.audit(ctx, "sandbox.open", "sandbox", one.Name, "image", one.Image, "internet", b.Internet, "public", s.Public, "failed", err != nil)
		return sandboxOf(one, who.ID), sandboxError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.get", Method: http.MethodGet, Path: base + "/{name}", Tag: tagSandboxes, Permission: use,
		Summary: "Describes a sandbox.",
	}, func(ctx context.Context, in *sandboxInput) (Sandbox, error) {
		who := whoOf(ctx)
		one, err := deps.Sandboxes.Get(ctx, on(ctx).Engine, who, in.Name)
		return sandboxOf(one, who.ID), sandboxError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.close", Method: http.MethodDelete, Path: base + "/{name}", Tag: tagSandboxes, Permission: use, Timeout: changeTime,
		Summary: "Deletes a sandbox, with everything that it has.",
	}, func(ctx context.Context, in *sandboxInput) (spec.None, error) {
		note(ctx, "sandbox", in.Name)
		err := deps.Sandboxes.Close(ctx, on(ctx).Engine, whoOf(ctx), in.Name)
		deps.audit(ctx, "sandbox.close", "sandbox", in.Name, "failed", err != nil)
		return spec.None{}, sandboxError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.run", Method: http.MethodPost, Path: base + "/{name}/run", Tag: tagSandboxes, Permission: use, Timeout: runTime + time.Minute,
		Summary:     "Runs a command in a sandbox, and answers when it ends.",
		Description: "The audit log says that somebody ran a command, and not which one: it can have a password.",
	}, func(ctx context.Context, in *struct {
		Name string `path:"name" minLength:"1" maxLength:"40" doc:"The name of the sandbox."`
		Body SandboxCommand
	}) (SandboxOutput, error) {
		note(ctx, "sandbox", in.Name)
		limit := time.Duration(in.Body.Seconds) * time.Second
		if limit == 0 {
			limit = usualRun
		}
		result, err := deps.Sandboxes.Run(ctx, on(ctx).Engine, whoOf(ctx), in.Name, in.Body.Command, []byte(in.Body.Input), limit)
		return SandboxOutput{
			ExitCode: result.ExitCode, Stdout: strings.ToValidUTF8(string(result.Stdout), "\uFFFD"), Stderr: strings.ToValidUTF8(string(result.Stderr), "\uFFFD"),
			Cut: result.Cut, TimedOut: result.TimedOut, Seconds: result.Took.Round(time.Millisecond).Seconds(),
		}, sandboxError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.write", Method: http.MethodPut, Path: base + "/{name}/files", Tag: tagSandboxes, Permission: use, Timeout: 5 * time.Minute,
		Summary:     "Writes files in a sandbox, and creates their folders.",
		Description: "They are written in order. If one fails, the ones before it are there.",
	}, func(ctx context.Context, in *struct {
		Name string `path:"name" minLength:"1" maxLength:"40" doc:"The name of the sandbox."`
		Body SandboxFiles
	}) (spec.None, error) {
		note(ctx, "sandbox", in.Name)
		who := whoOf(ctx)
		for _, file := range in.Body.Files {
			content := []byte(file.Content)
			if file.Base64 {
				var err error
				if content, err = base64.StdEncoding.DecodeString(file.Content); err != nil {
					return spec.None{}, spec.Invalid("files", "invalid_format", "the content of "+file.Path+" is not in base64")
				}
			}
			if strings.Contains(file.Path, "\x00") {
				return spec.None{}, spec.Invalid("files", "invalid_format", "a path has a character that is not valid")
			}
			if err := deps.Sandboxes.Write(ctx, on(ctx).Engine, who, in.Name, file.Path, content, file.Executable); err != nil {
				return spec.None{}, sandboxError(err)
			}
		}
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "sandboxes.read", Method: http.MethodGet, Path: base + "/{name}/files", Tag: tagSandboxes, Permission: use,
		Summary: "Reads a file of a sandbox, of up to 512 KiB.",
	}, func(ctx context.Context, in *struct {
		Name string `path:"name" minLength:"1" maxLength:"40" doc:"The name of the sandbox."`
		Path string `query:"path" minLength:"1" maxLength:"4096" doc:"From /workspace, unless it starts with /."`
	}) (SandboxContent, error) {
		if strings.Contains(in.Path, "\x00") {
			return SandboxContent{}, spec.Invalid("path", "invalid_format", "the path has a character that is not valid")
		}
		content, err := deps.Sandboxes.Read(ctx, on(ctx).Engine, whoOf(ctx), in.Name, in.Path)
		if err != nil {
			return SandboxContent{}, sandboxError(err)
		}
		out := SandboxContent{Path: in.Path, Content: string(content)}
		if !utf8.Valid(content) || strings.Contains(out.Content, "\x00") {
			out.Content, out.Base64 = base64.StdEncoding.EncodeToString(content), true
		}
		return out, nil
	})
}
