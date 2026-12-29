package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/updates"
)

// checkTime is how long a person waits for the registries of all the images.
const checkTime = 3 * time.Minute

// ImageUser is a container that uses an image.
type ImageUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Stack    string `json:"stack" doc:"The name of the stack that has the container, or nothing."`
	Service  string `json:"service"`
	Self     bool   `json:"self" doc:"Whether it is the container of the panel. The panel does not change that one."`
	Outdated bool   `json:"outdated" doc:"Whether the registry has a newer image than the one of the container."`
}

// ImageUpdate says whether an image is old.
type ImageUpdate struct {
	Image      string      `json:"image" doc:"The name with its tag, as nginx:latest."`
	ImageID    string      `json:"imageId" doc:"The image of the server that has the name now. Empty when none has it."`
	State      string      `json:"state" enum:"current,outdated,unknown,waiting" doc:"\"outdated\" when the registry has another image with the name, and the server or one of its containers uses the one of before. \"waiting\" until the first check."`
	Problem    string      `json:"problem" enum:",not_found,denied,unsupported,failed" doc:"Why the last check failed, or empty. The state is the one of the last check that worked. \"unsupported\" is for what the engine cannot ask."`
	CheckedAt  *time.Time  `json:"checkedAt" doc:"Null until the first check."`
	Downloaded bool        `json:"downloaded" doc:"Whether the server has the newest one. Then its containers only have to be created again."`
	Containers []ImageUser `json:"containers" doc:"The ones that use the name."`
}

func updatesOf(images []updates.Image) []ImageUpdate {
	out := make([]ImageUpdate, 0, len(images))
	for _, i := range images {
		image := ImageUpdate{Image: i.Name, ImageID: i.ID, State: i.State, Problem: i.Problem, Downloaded: i.Downloaded, Containers: make([]ImageUser, 0, len(i.Containers))}
		if !i.CheckedAt.IsZero() {
			image.CheckedAt = &i.CheckedAt
		}
		for _, c := range i.Containers {
			image.Containers = append(image.Containers, ImageUser{ID: c.ID, Name: c.Name, Stack: c.Project, Service: c.Service, Self: c.Self, Outdated: c.Outdated})
		}
		out = append(out, image)
	}
	return out
}

func registerUpdates(reg *spec.Registry, deps Dependencies) {
	spec.Handle(reg, spec.Operation{
		ID: "updates.list", Method: http.MethodGet, Path: onServer + "/updates", Tag: tagUpdates, Permission: string(rbac.ResourcesRead),
		Summary: "Says which images of a server are old.",
		Description: "The panel asks the registry of each image once a day which one has its name now, and downloads nothing. " +
			"An image without a registry, one that a stack of the panel built and one that is named by its digest are not here.",
	}, func(ctx context.Context, _ *struct{}) ([]ImageUpdate, error) {
		images, err := deps.Updates.List(ctx, on(ctx).ID, on(ctx).Engine)
		return updatesOf(images), dockerError(err, kindImage)
	})

	spec.Handle(reg, spec.Operation{
		ID: "updates.check", Method: http.MethodPost, Path: onServer + "/updates/check", Tag: tagUpdates, Permission: string(rbac.ResourcesWrite),
		Timeout: checkTime,
		Summary: "Asks the registries now which images are old.",
		Description: "The answer comes after the last registry. An image that was checked in the last minute is not checked again. " +
			"With a container or a stack, it asks only about its images, and the answer has no others.",
	}, func(ctx context.Context, in *struct {
		Container string `query:"container" maxLength:"255" doc:"The identifier or the name of a container."`
		Stack     string `query:"stack" maxLength:"255" doc:"The name of a stack."`
	}) ([]ImageUpdate, error) {
		only := updates.Only{Stack: in.Stack}
		if in.Stack != "" {
			note(ctx, "stack", in.Stack)
		}
		if in.Container != "" {
			found, err := on(ctx).Engine.Container(ctx, in.Container)
			if err != nil {
				return nil, dockerError(err, kindContainer)
			}
			note(ctx, "container", found.Name)
			only.Container = found.ID
		}
		images, err := deps.Updates.Check(ctx, on(ctx).ID, on(ctx).Engine, only)
		old := 0
		for _, i := range images {
			if i.State == updates.Outdated {
				old++
			}
		}
		deps.audit(ctx, "updates.check", "images", len(images), "found", old, "failed", err != nil)
		return updatesOf(images), dockerError(err, kindImage)
	})

	spec.Handle(reg, spec.Operation{
		ID: "containers.renew", Method: http.MethodPost, Path: onServer + "/containers/{id}/renew", Tag: tagContainers, Permission: string(rbac.ResourcesWrite),
		Timeout: changeTime,
		Summary: "Creates a container again with the image that has its name now.",
		Description: "Everything else stays: its configuration, its networks and its volumes. `images.pull` downloads the newest image before. " +
			"If the new container does not start, or ends with an error in its first seconds, the old one comes back. " +
			"The containers of a stack of the panel change with their stack: here the answer has the code `container.in_stack`, and `stacks.renew` does it.",
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" doc:"The identifier or the name of the container."`
	}) (ContainerChange, error) {
		current, err := on(ctx).Engine.Container(ctx, in.ID)
		if err != nil {
			return ContainerChange{}, dockerError(err, kindContainer)
		}
		if inStack, err := on(ctx).Stacks.Manages(ctx, current.Project); err != nil {
			return ContainerChange{}, err
		} else if inStack {
			return ContainerChange{}, spec.Conflict("container.in_stack", "the stack "+current.Project+" has this container: change the stack")
		}
		note(ctx, "container", current.Name)
		change, err := on(ctx).Engine.ReplaceContainer(ctx, current.ID, current.Spec, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess), Recreate: true})
		deps.audit(ctx, "container.renew", "container", current.Name, "image", current.Spec.Image, "failed", err != nil)
		return changeOf(change), dockerError(err, kindContainer)
	})
}
