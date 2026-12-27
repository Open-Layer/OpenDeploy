package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
)

// dockerError turns an error of the engine into one that the client sees.
//
// notFound is the code for something that the engine does not have, as
// "container.not_found". What Docker said goes in the detail, because it
// explains the refusal better than the panel can. The interface shows it
// next to its own text.
func dockerError(err error, notFound string) error {
	var (
		access   *docker.HostAccessError
		start    *docker.StartError
		rollback *docker.RollbackError
	)
	message := docker.Message(err)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, docker.ErrUnavailable):
		// The engine writes to the log when it stops answering, once. Every
		// page asks again while it is down, and must not add a line each time.
		return &spec.Error{Status: http.StatusServiceUnavailable, Code: "docker.unavailable", Detail: "Docker does not answer", Err: err, Quiet: true}
	case errors.Is(err, context.DeadlineExceeded):
		return &spec.Error{Status: http.StatusGatewayTimeout, Code: "docker.timeout", Detail: "Docker took too long", Err: err, Quiet: true}

	case errors.As(err, &rollback):
		// The panel could not leave things as they were, so this one goes to
		// the log too.
		return &spec.Error{
			Status: http.StatusInternalServerError, Code: "container.rollback_failed",
			Detail: "the previous container is called " + rollback.Container + ": " + rollback.Problem, Err: err,
		}
	case errors.As(err, &start):
		detail := "exit code " + strconv.Itoa(start.ExitCode)
		if start.Output != "" {
			detail += "\n" + start.Output
		}
		return spec.Conflict("container.start_failed", detail)
	case errors.As(err, &access):
		return spec.Forbidden("container.host_access", strings.Join(access.Reasons, ", "))
	case errors.Is(err, docker.ErrSelf):
		return spec.Conflict("container.is_panel", "the panel does not change its own container")
	case errors.Is(err, docker.ErrImageMissing):
		return spec.NotFound("image.missing", message)
	case errors.Is(err, docker.ErrNameTaken):
		return spec.Conflict("container.name_taken", message)
	case errors.Is(err, docker.ErrPortTaken):
		return spec.Conflict("container.port_taken", message)
	case errors.Is(err, docker.ErrBusy):
		return spec.Conflict("container.busy", "another change of this container is running")
	case errors.Is(err, docker.ErrAutoRemove):
		return spec.Conflict("container.auto_remove", "the container deletes itself when it stops, so it cannot be replaced")
	case errors.Is(err, docker.ErrNotRunning):
		return spec.Conflict("container.not_running", "the container is not running")

	case errors.Is(err, docker.ErrNotFound):
		return spec.NotFound(notFound, message)
	case errors.Is(err, docker.ErrConflict):
		return spec.Conflict("docker.conflict", message)
	case errors.Is(err, docker.ErrInvalid):
		return spec.BadRequest("docker.invalid", message)
	case errors.Is(err, docker.ErrDenied):
		return spec.Forbidden("registry.denied", message)
	case errors.Is(err, docker.ErrFailed):
		// The person who asked sees the reason. It can name what is inside a
		// container, so it does not go to the log.
		return &spec.Error{Status: http.StatusBadGateway, Code: "docker.failed", Detail: message, Err: docker.ErrFailed, Quiet: true}
	}
	return err
}
