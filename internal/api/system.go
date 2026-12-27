package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/auth"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/internal/rbac"
)

// dockerError turns an error of the engine into one that the client sees.
// What Docker said goes in the detail, because it explains the refusal
// better than the panel can.
func dockerError(err error, notFound string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, docker.ErrUnavailable):
		// The engine writes to the log when it stops answering, once. Every
		// page asks again while it is down, and must not add a line each time.
		return &spec.Error{Status: http.StatusServiceUnavailable, Code: "docker.unavailable", Detail: "Docker does not answer", Err: err, Quiet: true}
	case errors.Is(err, docker.ErrNotFound):
		return spec.NotFound(notFound, docker.Message(err))
	case errors.Is(err, docker.ErrConflict):
		return spec.Conflict("docker.conflict", docker.Message(err))
	case errors.Is(err, docker.ErrInvalid):
		return spec.BadRequest("docker.invalid", docker.Message(err))
	}
	return err
}

// HostCPU is the use of the processors of the server.
type HostCPU struct {
	Percent float64 `json:"percent" doc:"From 0 to 100, for all the processors together."`
	Cores   int     `json:"cores"`
}

// HostMemory is the memory of the server, in bytes.
type HostMemory struct {
	Total     int64 `json:"total"`
	Used      int64 `json:"used" doc:"What programs hold and the system cannot give to others."`
	Available int64 `json:"available"`
	SwapTotal int64 `json:"swapTotal"`
	SwapUsed  int64 `json:"swapUsed"`
}

// HostStorage is the space of the disk that holds the data of Docker, in
// bytes.
type HostStorage struct {
	Total     int64 `json:"total"`
	Used      int64 `json:"used"`
	Available int64 `json:"available"`
}

// HostLoad is the load average of the server.
type HostLoad struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
}

// HostSample is the state of the server at one moment.
type HostSample struct {
	Time          time.Time    `json:"time"`
	CPU           *HostCPU     `json:"cpu" doc:"Null in the first sample, and where the system does not report it."`
	Memory        *HostMemory  `json:"memory" doc:"Null where the system does not report it."`
	Storage       *HostStorage `json:"storage" doc:"Null where the system does not report it."`
	Load          *HostLoad    `json:"load" doc:"Null where the system does not report it."`
	UptimeSeconds int64        `json:"uptimeSeconds" doc:"Zero when it is unknown."`
}

func hostSampleOf(s hostinfo.Sample) HostSample {
	out := HostSample{Time: s.Time, UptimeSeconds: int64(s.Uptime / time.Second)}
	if s.CPU != nil {
		out.CPU = &HostCPU{Percent: s.CPU.Percent, Cores: s.CPU.Cores}
	}
	if s.Memory != nil {
		out.Memory = &HostMemory{
			Total:     int64(s.Memory.Total),
			Used:      int64(s.Memory.Used),
			Available: int64(s.Memory.Available),
			SwapTotal: int64(s.Memory.SwapTotal),
			SwapUsed:  int64(s.Memory.SwapUsed),
		}
	}
	if s.Storage != nil {
		out.Storage = &HostStorage{Total: int64(s.Storage.Total), Used: int64(s.Storage.Used), Available: int64(s.Storage.Available)}
	}
	if s.Load != nil {
		out.Load = &HostLoad{One: s.Load.One, Five: s.Load.Five, Fifteen: s.Load.Fifteen}
	}
	return out
}

// ResourceCounts counts the resources of Docker.
type ResourceCounts struct {
	Containers        int `json:"containers"`
	ContainersRunning int `json:"containersRunning"`
	ContainersPaused  int `json:"containersPaused"`
	ContainersStopped int `json:"containersStopped"`
	Images            int `json:"images"`
	Volumes           int `json:"volumes"`
	Networks          int `json:"networks"`
}

// Overview is the state of the server and the counts of Docker.
type Overview struct {
	Host   HostSample      `json:"host" doc:"The last sample of the server."`
	Docker *ResourceCounts `json:"docker" doc:"Null when Docker does not answer."`
}

// eventsInput is the input of the stream of events.
type eventsInput struct {
	Since string `query:"since" format:"date-time" example:"2026-12-26T12:00:00Z" doc:"Sends first the events after this moment that Docker still remembers. Without it, the stream only has the new events."`
}

// EngineComponent is a part of Docker Engine and its version.
type EngineComponent struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// EngineInfo describes Docker Engine and the server that it runs on.
type EngineInfo struct {
	ID              string            `json:"id"`
	Name            string            `json:"name" doc:"The name of the host."`
	Version         string            `json:"version"`
	APIVersion      string            `json:"apiVersion"`
	MinAPIVersion   string            `json:"minApiVersion"`
	Components      []EngineComponent `json:"components"`
	OperatingSystem string            `json:"operatingSystem"`
	OSType          string            `json:"osType"`
	Architecture    string            `json:"architecture"`
	KernelVersion   string            `json:"kernelVersion"`
	CPUs            int               `json:"cpus"`
	MemoryBytes     int64             `json:"memoryBytes"`
	StorageDriver   string            `json:"storageDriver"`
	LoggingDriver   string            `json:"loggingDriver"`
	CgroupDriver    string            `json:"cgroupDriver"`
	CgroupVersion   string            `json:"cgroupVersion"`
	DefaultRuntime  string            `json:"defaultRuntime"`
	Runtimes        []string          `json:"runtimes"`
	FirewallBackend string            `json:"firewallBackend"`
	RootDir         string            `json:"rootDir"`
	SecurityOptions []string          `json:"securityOptions"`
	LiveRestore     bool              `json:"liveRestore"`
	Experimental    bool              `json:"experimental"`
	Warnings        []string          `json:"warnings" doc:"What Docker reports about its own configuration."`
}

// ResourceUsage is the space that one kind of resource uses, in bytes.
type ResourceUsage struct {
	Count       int64 `json:"count"`
	Active      int64 `json:"active" doc:"How many are in use."`
	Size        int64 `json:"size"`
	Reclaimable int64 `json:"reclaimable" doc:"What deleting the unused ones would free."`
}

// DiskUsage is the space that the resources of Docker use.
type DiskUsage struct {
	Images     ResourceUsage `json:"images"`
	Containers ResourceUsage `json:"containers"`
	Volumes    ResourceUsage `json:"volumes"`
	BuildCache ResourceUsage `json:"buildCache"`
}

func usageOf(u docker.Usage) ResourceUsage {
	return ResourceUsage{Count: u.Count, Active: u.Active, Size: u.Size, Reclaimable: u.Reclaimable}
}

// EngineEvent is something that happened in Docker.
type EngineEvent struct {
	Time     time.Time `json:"time"`
	Type     string    `json:"type" doc:"What it happened to: container, image, volume, network..."`
	Action   string    `json:"action" doc:"What happened: create, start, die, pull, destroy... The action of an exec comes without its command, which can hold a secret."`
	ID       string    `json:"id"`
	Name     string    `json:"name" doc:"Empty when it has no name."`
	Image    string    `json:"image" doc:"The image of a container. Empty for the rest."`
	ExitCode string    `json:"exitCode" doc:"The exit code of a container that stopped. Empty for the rest."`
}

// PruneRequest says what a prune deletes. Everything that it deletes is
// unused: nothing that a running container needs.
type PruneRequest struct {
	Containers bool   `json:"containers,omitempty" doc:"The stopped containers."`
	Networks   bool   `json:"networks,omitempty" doc:"The networks that no container uses."`
	Volumes    bool   `json:"volumes,omitempty" doc:"The volumes that no container uses, with their data."`
	Images     string `json:"images,omitempty" enum:"dangling,unused" doc:"\"dangling\" deletes the images without a name that nothing uses, and \"unused\" every image that no container uses."`
	BuildCache bool   `json:"buildCache,omitempty" doc:"The cache of the image builds."`
}

// PruneReport says what a prune deleted.
type PruneReport struct {
	Containers     int   `json:"containers"`
	Networks       int   `json:"networks"`
	Volumes        int   `json:"volumes"`
	Images         int   `json:"images"`
	BuildCache     int   `json:"buildCache"`
	SpaceReclaimed int64 `json:"spaceReclaimed" doc:"In bytes."`
}

func registerSystem(reg *spec.Registry, deps Dependencies) {
	read := string(rbac.ResourcesRead)

	spec.Handle(reg, spec.Operation{
		ID:      "system.overview",
		Method:  http.MethodGet,
		Path:    "/system/overview",
		Tag:     tagSystem,
		Summary: "Returns the state of the server and the counts of Docker.",
		Description: "It is what the dashboard shows first. It answers also when Docker does not: " +
			"then `docker` is null, and the state of the server is still there.",
		Permission: read,
	}, func(ctx context.Context, _ *struct{}) (Overview, error) {
		overview := Overview{Host: hostSampleOf(deps.Host.Latest())}
		summary, err := deps.Engine.Summary(ctx)
		switch {
		case errors.Is(err, docker.ErrUnavailable):
		case err != nil:
			return Overview{}, dockerError(err, "")
		default:
			overview.Docker = &ResourceCounts{
				Containers:        summary.Containers,
				ContainersRunning: summary.ContainersRunning,
				ContainersPaused:  summary.ContainersPaused,
				ContainersStopped: summary.ContainersStopped,
				Images:            summary.Images,
				Volumes:           summary.Volumes,
				Networks:          summary.Networks,
			}
		}
		return overview, nil
	})

	stream(reg, deps, spec.Operation{
		ID:      "system.metrics",
		Method:  http.MethodGet,
		Path:    "/system/metrics",
		Tag:     tagSystem,
		Summary: "Follows the processor, the memory and the storage of the server.",
		Description: "It sends first the samples of the last minutes, from the oldest one, and then a new one every few seconds. " +
			"A client that connects again gets samples that it already has, and tells them apart by their time.",
		Permission: read,
	}, func(context.Context, *struct{}) (func(context.Context, func(HostSample) error) error, error) {
		return func(ctx context.Context, send func(HostSample) error) error {
			// Follow first, so no sample falls between the history and the
			// new ones.
			samples, stop := deps.Host.Follow()
			defer stop()
			var last time.Time
			for _, sample := range deps.Host.History() {
				if err := send(hostSampleOf(sample)); err != nil {
					return err
				}
				last = sample.Time
			}
			for {
				select {
				case <-ctx.Done():
					return nil
				case sample := <-samples:
					if !sample.Time.After(last) {
						continue
					}
					if err := send(hostSampleOf(sample)); err != nil {
						return err
					}
				}
			}
		}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID:         "system.info",
		Method:     http.MethodGet,
		Path:       "/system/info",
		Tag:        tagSystem,
		Summary:    "Describes Docker Engine and the server that it runs on.",
		Permission: read,
	}, func(ctx context.Context, _ *struct{}) (EngineInfo, error) {
		info, err := deps.Engine.Info(ctx)
		if err != nil {
			return EngineInfo{}, dockerError(err, "")
		}
		out := EngineInfo{
			ID:              info.ID,
			Name:            info.Name,
			Version:         info.Version,
			APIVersion:      info.APIVersion,
			MinAPIVersion:   info.MinAPIVersion,
			Components:      []EngineComponent{},
			OperatingSystem: info.OperatingSystem,
			OSType:          info.OSType,
			Architecture:    info.Architecture,
			KernelVersion:   info.KernelVersion,
			CPUs:            info.CPUs,
			MemoryBytes:     info.MemoryBytes,
			StorageDriver:   info.StorageDriver,
			LoggingDriver:   info.LoggingDriver,
			CgroupDriver:    info.CgroupDriver,
			CgroupVersion:   info.CgroupVersion,
			DefaultRuntime:  info.DefaultRuntime,
			Runtimes:        append([]string{}, info.Runtimes...),
			FirewallBackend: info.FirewallBackend,
			RootDir:         info.RootDir,
			SecurityOptions: append([]string{}, info.SecurityOptions...),
			LiveRestore:     info.LiveRestore,
			Experimental:    info.Experimental,
			Warnings:        append([]string{}, info.Warnings...),
		}
		for _, component := range info.Components {
			out.Components = append(out.Components, EngineComponent{Name: component.Name, Version: component.Version})
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID:          "system.diskUsage",
		Method:      http.MethodGet,
		Path:        "/system/disk-usage",
		Tag:         tagSystem,
		Summary:     "Returns the space that the resources of Docker use.",
		Description: "Docker measures it when it is asked, which can take a moment on a server with many resources.",
		Permission:  read,
	}, func(ctx context.Context, _ *struct{}) (DiskUsage, error) {
		usage, err := deps.Engine.DiskUsage(ctx)
		if err != nil {
			return DiskUsage{}, dockerError(err, "")
		}
		return DiskUsage{
			Images:     usageOf(usage.Images),
			Containers: usageOf(usage.Containers),
			Volumes:    usageOf(usage.Volumes),
			BuildCache: usageOf(usage.BuildCache),
		}, nil
	})

	stream(reg, deps, spec.Operation{
		ID:      "system.events",
		Method:  http.MethodGet,
		Path:    "/system/events",
		Tag:     tagSystem,
		Summary: "Follows what happens in Docker.",
		Description: "It sends the events as they happen: containers that start or stop, images that are pulled, and so on. " +
			"Docker remembers its last events, and `since` brings them back. A client that connects again sends the time of the last event that it has.",
		Permission: read,
	}, func(ctx context.Context, in *eventsInput) (func(context.Context, func(EngineEvent) error) error, error) {
		var since time.Time
		if in.Since != "" {
			parsed, err := time.Parse(time.RFC3339Nano, in.Since)
			if err != nil {
				return nil, spec.Invalid("since", "invalid_format", "it must be a moment, as 2026-12-26T12:00:00Z")
			}
			since = parsed
		}
		// Fail with a normal answer when Docker does not answer at all.
		if err := deps.Engine.Ping(ctx); err != nil {
			return nil, dockerError(err, "")
		}
		return func(ctx context.Context, send func(EngineEvent) error) error {
			events, failed := deps.Engine.Events(ctx, since)
			for {
				select {
				case <-ctx.Done():
					return nil
				case err := <-failed:
					return dockerError(err, "")
				case event, open := <-events:
					if !open {
						// The engine closed the stream. Say why, if it did.
						select {
						case err := <-failed:
							return dockerError(err, "")
						default:
							return dockerError(docker.ErrUnavailable, "")
						}
					}
					err := send(EngineEvent{
						Time:     event.Time,
						Type:     event.Type,
						Action:   event.Action,
						ID:       event.ID,
						Name:     event.Name,
						Image:    event.Image,
						ExitCode: event.ExitCode,
					})
					if err != nil {
						return err
					}
				}
			}
		}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID:      "system.prune",
		Method:  http.MethodPost,
		Path:    "/system/prune",
		Tag:     tagSystem,
		Summary: "Deletes unused resources.",
		Description: "It deletes what the request names: stopped containers, networks, volumes, images and build cache that nothing uses. " +
			"It cannot be undone. Deleting volumes deletes their data.",
		Permission: string(rbac.SystemPrune),
	}, func(ctx context.Context, in *struct{ Body PruneRequest }) (PruneReport, error) {
		options := docker.PruneOptions{
			Containers: in.Body.Containers,
			Networks:   in.Body.Networks,
			Volumes:    in.Body.Volumes,
			Images:     in.Body.Images,
			BuildCache: in.Body.BuildCache,
		}
		if options == (docker.PruneOptions{}) {
			return PruneReport{}, spec.Invalid("containers", "required", "the request has to name something to delete")
		}
		report, err := deps.Engine.Prune(ctx, options)
		deps.audit(ctx, "system.prune",
			"containers", options.Containers, "networks", options.Networks, "volumes", options.Volumes,
			"images", options.Images, "build_cache", options.BuildCache, "failed", err != nil)
		if err != nil {
			return PruneReport{}, dockerError(err, "")
		}
		return PruneReport{
			Containers:     report.Containers,
			Networks:       report.Networks,
			Volumes:        report.Volumes,
			Images:         report.Images,
			BuildCache:     report.BuildCache,
			SpaceReclaimed: int64(report.SpaceReclaimed),
		}, nil
	})
}

// audit writes a security event to the log, with the user of the request.
func (deps Dependencies) audit(ctx context.Context, event string, attrs ...any) {
	if deps.Log == nil {
		return
	}
	user := ""
	if principal := auth.PrincipalFrom(ctx); principal != nil {
		user = principal.Username
	}
	deps.Log.InfoContext(ctx, "security event", append([]any{"event", event, "user", user}, attrs...)...)
}
