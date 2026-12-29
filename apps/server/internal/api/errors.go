package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
)

// The kinds of resources, for the codes of the errors about them.
const (
	kindContainer = "container"
	kindImage     = "image"
	kindVolume    = "volume"
	kindNetwork   = "network"
	kindPod       = "pod"
	// kindEngine is for what is not about one resource.
	kindEngine = "docker"
)

// ExplainStack turns an error of the engine about a stack into one that the
// client sees. The field of the problem says which service, network or volume
// it is about, as "services.web". The deployments use it too, because they end
// after the request that started them.
func ExplainStack(err error) error {
	var (
		service    *docker.ServiceError
		resource   *docker.ResourceError
		dependency *docker.DependencyError
		rollback   *docker.RollbackError
		start      *docker.StartError
	)
	if err == nil {
		return nil
	}
	field := ""
	isService, isResource := errors.As(err, &service), errors.As(err, &resource)
	switch {
	case isService:
		field = "services." + service.Service
	case isResource:
		field = resource.Kind + "s." + resource.Name
	}

	out := err
	switch {
	case errors.As(err, &rollback):
		out = dockerError(err, kindContainer)
	case errors.As(err, &dependency):
		field = "services." + dependency.Service
		detail := dependency.Output
		if detail == "" {
			detail = docker.Message(dependency)
		}
		out = spec.Conflict("stack."+dependency.Problem, detail)
	case errors.As(err, &start):
		// The code of a container says that the previous one is back, and a
		// new service has none.
		out = spec.Conflict("stack.start_failed", startDetail(start))
	case isResource && errors.Is(err, docker.ErrResourceUsed):
		out = spec.Conflict("stack.resource_used", strings.Join(resource.UsedBy, ", "))
	case isResource && errors.Is(err, docker.ErrResourceChanged):
		out = spec.Conflict("stack.resource_changed", "it exists with other options, and Docker cannot change them")
	case isResource && errors.Is(err, docker.ErrResourceMissing):
		out = spec.Conflict("stack.resource_missing", "the stack needs it, and it does not exist")
	case isResource:
		out = dockerError(err, resource.Kind)
	case !isService && errors.Is(err, docker.ErrBusy):
		out = spec.Conflict("stack.busy", "another change of this stack is running")
	case !isService && errors.Is(err, docker.ErrNotFound):
		out = spec.NotFound("stack.not_found", "there is no such stack")
	default:
		out = dockerError(err, kindContainer)
	}
	var visible *spec.Error
	if errors.As(out, &visible) && field != "" {
		visible.Fields = []spec.FieldError{{Field: field, Code: visible.Code, Detail: visible.Detail}}
	}
	return out
}

// ExplainProxy turns an error of the engine about the proxy into one that the
// client sees. The panel uses it also for what it does by itself.
func ExplainProxy(err error) error {
	switch {
	case errors.Is(err, docker.ErrProxyConfig):
		return spec.Conflict("proxy.refused", docker.Message(err))
	case errors.Is(err, docker.ErrNameTaken):
		return spec.Conflict("proxy.name_taken", docker.Message(err))
	case errors.Is(err, docker.ErrPortTaken):
		return spec.Conflict("proxy.port_taken", docker.Message(err))
	case errors.Is(err, docker.ErrPortNeedsRoot):
		return spec.Conflict("proxy.port_needs_root", docker.Message(err))
	case errors.Is(err, docker.ErrBusy):
		return spec.Conflict("proxy.busy", "another change of the proxy is running")
	}
	return dockerError(err, kindImage)
}

// startDetail says how a container that did not stay up ended.
func startDetail(start *docker.StartError) string {
	detail := "exit code " + strconv.Itoa(start.ExitCode)
	if start.Output != "" {
		detail += "\n" + start.Output
	}
	return detail
}

// dockerError turns an error of the engine into one that the client sees.
//
// kind is what the request was about, so something that the engine does not
// have gets a code as "container.not_found". What Docker said goes in the
// detail, because it explains the refusal better than the panel can. The
// interface shows it next to its own text.
func dockerError(err error, kind string) error {
	var (
		access   *docker.HostAccessError
		start    *docker.StartError
		rollback *docker.RollbackError
	)
	message := docker.Message(err)
	switch {
	case err == nil:
		return nil
	case remote.ProblemOf(err) == remote.NoSocket:
		return &spec.Error{Status: http.StatusServiceUnavailable, Code: "server.no_docker", Detail: "the server is connected, and its Docker does not answer", Err: err, Quiet: true}
	case remote.ProblemOf(err) != "":
		return &spec.Error{Status: http.StatusServiceUnavailable, Code: "server.not_connected", Detail: "the panel is not connected to the server", Err: err, Quiet: true}
	case errors.Is(err, docker.ErrUnavailable):
		// The engine writes to the log when it stops answering, once. Every
		// page asks again while it is down, and must not add a line each time.
		return &spec.Error{Status: http.StatusServiceUnavailable, Code: "engine.unavailable", Detail: "Docker does not answer", Err: err, Quiet: true}
	case errors.Is(err, context.DeadlineExceeded):
		return &spec.Error{Status: http.StatusGatewayTimeout, Code: "engine.timeout", Detail: "Docker took too long", Err: err, Quiet: true}

	case errors.As(err, &rollback):
		// The panel could not leave things as they were, so this one goes to
		// the log too.
		return &spec.Error{
			Status: http.StatusInternalServerError, Code: "container.rollback_failed",
			Detail: "the previous container is called " + rollback.Container + ": " + rollback.Problem, Err: err,
		}
	case errors.As(err, &start):
		return spec.Conflict("container.start_failed", startDetail(start))
	case errors.As(err, &access):
		return spec.Forbidden("container.host_access", strings.Join(access.Reasons, ", "))
	case errors.Is(err, docker.ErrSelf):
		return spec.Conflict("container.is_panel", "the panel does not change its own container")
	case errors.Is(err, docker.ErrImageMissing):
		return spec.NotFound("image.missing", message)
	case errors.Is(err, docker.ErrImageUnsure):
		return spec.Conflict("image.unsure", message)
	case errors.Is(err, docker.ErrNameTaken):
		return spec.Conflict(kind+".name_taken", message)
	case errors.Is(err, docker.ErrNameReserved):
		return spec.Forbidden("image.name_reserved", "a container with access to the server uses this name")
	case errors.Is(err, docker.ErrPredefined):
		return spec.Conflict("network.predefined", "Docker needs this network, and it cannot be deleted")
	case errors.Is(err, docker.ErrPortTaken):
		return spec.Conflict("container.port_taken", message)
	case errors.Is(err, docker.ErrPortNeedsRoot):
		return spec.Conflict("container.port_needs_root", message)
	case errors.Is(err, docker.ErrBusy):
		return spec.Conflict("container.busy", "another change of this container is running")
	case errors.Is(err, docker.ErrAutoRemove):
		return spec.Conflict("container.auto_remove", "the container deletes itself when it stops, so it cannot be replaced")
	case errors.Is(err, docker.ErrInPod):
		return spec.Conflict("container.in_pod", "the container is part of a pod, and the change needs a new container, that would be out of it")
	case errors.Is(err, docker.ErrNoPods):
		return spec.Conflict("pod.not_supported", "only Podman has pods")
	case errors.Is(err, docker.ErrNotRunning):
		return spec.Conflict("container.not_running", "the container is not running")

	case errors.Is(err, docker.ErrNoRestart):
		return spec.Conflict("server.no_restart", message)
	case errors.Is(err, docker.ErrNoHost):
		return spec.Conflict("server.no_terminal", message)
	case errors.Is(err, docker.ErrNoInstaller):
		return spec.Conflict("panel.no_installer", message)
	case errors.Is(err, docker.ErrRestartBlocked):
		return spec.Conflict("server.restart_blocked", message)

	case errors.Is(err, docker.ErrNotFound):
		return spec.NotFound(kind+".not_found", message)
	case errors.Is(err, docker.ErrConflict):
		return spec.Conflict("engine.conflict", message)
	case errors.Is(err, docker.ErrInvalid):
		return spec.BadRequest("engine.invalid", message)
	case errors.Is(err, docker.ErrDenied):
		return spec.Forbidden("registry.denied", message)
	case errors.Is(err, docker.ErrFailed):
		// The person who asked sees the reason. It can name what is inside a
		// container, so it does not go to the log.
		return &spec.Error{Status: http.StatusBadGateway, Code: "engine.failed", Detail: message, Err: docker.ErrFailed, Quiet: true}
	}
	return err
}
