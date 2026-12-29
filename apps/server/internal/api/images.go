package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// PullRequest names an image to download.
type PullRequest struct {
	Image string `json:"image" minLength:"1" maxLength:"512" pattern:"^\\S+$" example:"nginx:alpine" doc:"Without a tag, it is the tag latest. Without a registry, it is Docker Hub."`
}

// PullProgress is the progress of a layer of an image.
type PullProgress struct {
	Layer   string `json:"layer"`
	Step    string `json:"step" enum:"waiting,downloading,verifying,extracting,done"`
	Current int64  `json:"current" doc:"The bytes that are done in this step. Zero when it does not say."`
	Total   int64  `json:"total" doc:"The bytes of this step. Zero when it does not say."`
}

// ImageSummary is an image in a list.
type ImageSummary struct {
	ID      string    `json:"id"`
	Tags    []string  `json:"tags" doc:"Its names. An image without any is one that a newer one replaced."`
	Digests []string  `json:"digests" doc:"Its names in the registries, with the digest."`
	Created time.Time `json:"createdAt"`
	Size    int64     `json:"size" doc:"In bytes."`
	UsedBy  []string  `json:"usedBy" doc:"The names of the containers that use it."`
}

// ImageLayer is a step of the construction of an image.
type ImageLayer struct {
	Created time.Time `json:"createdAt"`
	Command string    `json:"command" doc:"What made the layer."`
	Size    int64     `json:"size" doc:"In bytes."`
}

// ImageDetail describes an image.
type ImageDetail struct {
	ID       string    `json:"id"`
	Tags     []string  `json:"tags"`
	Digests  []string  `json:"digests"`
	Created  time.Time `json:"createdAt"`
	Size     int64     `json:"size" doc:"In bytes."`
	UsedBy   []string  `json:"usedBy" doc:"The names of the containers that use it."`
	Platform string    `json:"platform" doc:"As \"linux/amd64\"."`
	Author   string    `json:"author"`

	Entrypoint []string          `json:"entrypoint" doc:"Empty for a user without the permission secrets.read."`
	Command    []string          `json:"command" doc:"Empty for a user without the permission secrets.read."`
	Env        []EnvVar          `json:"env" doc:"Their values are null for a user without the permission secrets.read."`
	WorkingDir string            `json:"workingDir"`
	User       string            `json:"user"`
	Ports      []string          `json:"ports" doc:"The ports that it says that it uses, as \"80/tcp\"."`
	Volumes    []string          `json:"volumes" doc:"The paths where it keeps data."`
	Labels     map[string]string `json:"labels" doc:"Their values are empty for a user without the permission secrets.read."`
	Layers     []ImageLayer      `json:"layers" doc:"From the newest one. It is empty for a user without the permission secrets.read, because the commands can have the values of the environment."`
}

// ImageTag is another name for an image.
type ImageTag struct {
	Name string `json:"name" minLength:"1" maxLength:"512" pattern:"^\\S+$" example:"registry.example.com/team/web:1.2" doc:"With a tag after a colon. Without one, it is latest."`
}

// ImageRemoval says what deleting an image did.
type ImageRemoval struct {
	Untagged []string `json:"untagged" doc:"The names that Docker does not have anymore."`
	Deleted  bool     `json:"deleted" doc:"Whether the image itself is gone. It stays while it has other names."`
}

type imageInput struct {
	ID string `path:"id" doc:"The identifier of the image, or one of its names."`
}

// list returns the values of a list, and never null.
func list(values []string) []string { return append([]string{}, values...) }

// labels returns the names and values that people wrote. The values are only
// for who can see secrets: some programs read their passwords from there.
func labels(values map[string]string, visible bool) map[string]string {
	return pairs(values, func(string) bool { return visible })
}

// pairs returns some names and their values, and leaves empty the ones that
// are not to be shown.
func pairs(values map[string]string, visible func(name string) bool) map[string]string {
	out := make(map[string]string, len(values))
	for name, value := range values {
		if !visible(name) {
			value = ""
		}
		out[name] = value
	}
	return out
}

func registerImages(reg *spec.Registry, deps Dependencies) {
	read, write := string(rbac.ResourcesRead), string(rbac.ResourcesWrite)

	spec.Handle(reg, spec.Operation{
		ID: "images.list", Method: http.MethodGet, Path: onServer + "/images", Tag: tagImages, Permission: read,
		Summary: "Lists the images.",
	}, func(ctx context.Context, _ *struct{}) ([]ImageSummary, error) {
		images, err := on(ctx).Engine.Images(ctx)
		if err != nil {
			return nil, dockerError(err, kindImage)
		}
		out := make([]ImageSummary, 0, len(images))
		for _, i := range images {
			out = append(out, ImageSummary{ID: i.ID, Tags: list(i.Tags), Digests: list(i.Digests), Created: i.Created, Size: i.Size, UsedBy: list(i.UsedBy)})
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "images.get", Method: http.MethodGet, Path: onServer + "/images/{id}", Tag: tagImages, Permission: read,
		Summary: "Describes an image.",
	}, func(ctx context.Context, in *imageInput) (ImageDetail, error) {
		i, err := on(ctx).Engine.Image(ctx, in.ID)
		if err != nil {
			return ImageDetail{}, dockerError(err, kindImage)
		}
		secrets := can(ctx, rbac.SecretsRead)
		out := ImageDetail{
			ID: i.ID, Tags: list(i.Tags), Digests: list(i.Digests), Created: i.Created, Size: i.Size, UsedBy: list(i.UsedBy),
			Platform: i.Platform, Author: i.Author, Entrypoint: []string{}, Command: []string{}, Env: envVars(i.Env, secrets),
			WorkingDir: i.WorkingDir, User: i.User, Ports: list(i.Ports), Volumes: list(i.Volumes), Labels: labels(i.Labels, secrets), Layers: []ImageLayer{},
		}
		if secrets {
			out.Entrypoint, out.Command = list(i.Entrypoint), list(i.Command)
			for _, layer := range i.Layers {
				out.Layers = append(out.Layers, ImageLayer{Created: layer.Created, Command: layer.Command, Size: layer.Size})
			}
		}
		return out, nil
	})

	stream(reg, deps, spec.Operation{
		ID: "images.pull", Method: http.MethodPost, Path: onServer + "/images/pull", Tag: tagImages, Permission: write,
		Summary: "Downloads an image and follows its progress.",
		Description: "The stream ends when the image is in the engine. Closing it stops the download. " +
			"An image of a registry of the panel is downloaded with the credentials of that registry.",
	}, func(ctx context.Context, in *struct{ Body PullRequest }) (func(context.Context, func(PullProgress) error) error, error) {
		note(ctx, "image", in.Body.Image)
		// Fail with a normal answer when Docker does not answer at all.
		if err := on(ctx).Engine.Ping(ctx); err != nil {
			return nil, dockerError(err, kindImage)
		}
		credentials, err := deps.Registries.For(ctx, on(ctx).ID, in.Body.Image)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, send func(PullProgress) error) error {
			err := on(ctx).Engine.PullImage(ctx, in.Body.Image, credentials, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)}, func(p docker.PullProgress) error {
				return send(PullProgress{Layer: p.Layer, Step: p.Step, Current: p.Current, Total: p.Total})
			})
			deps.audit(ctx, "image.pull", "image", in.Body.Image, "credentials", credentials != nil, "failed", err != nil)
			return dockerError(err, kindImage)
		}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "images.tag", Method: http.MethodPost, Path: onServer + "/images/{id}/tags", Tag: tagImages, Permission: write,
		Summary: "Gives an image another name.",
		Description: "If another image has the name, it loses it. " +
			"A name that a container with access to the server uses, as the one of the panel, needs the permission `host.access` too: " +
			"without it, the answer has the code `image.name_reserved`.",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" doc:"The identifier of the image, or one of its names."`
		Body ImageTag
	}) (spec.None, error) {
		image := noteImage(ctx, in.ID)
		err := on(ctx).Engine.TagImage(ctx, in.ID, in.Body.Name, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "image.tag", "image", image, "name", in.Body.Name, "failed", err != nil)
		return spec.None{}, dockerError(err, kindImage)
	})

	spec.Handle(reg, spec.Operation{
		ID: "images.delete", Method: http.MethodDelete, Path: onServer + "/images/{id}", Tag: tagImages, Permission: write,
		Timeout: 2 * time.Minute,
		Summary: "Deletes an image, or one of its names.",
		Description: "With a name, the image loses it, and it is only deleted when it has no other. " +
			"Docker refuses to delete an image that a container uses.",
	}, func(ctx context.Context, in *struct {
		ID    string `path:"id" doc:"The identifier of the image, or one of its names."`
		Force bool   `query:"force" doc:"Deletes it also if it has several names, or if stopped containers use it."`
	}) (ImageRemoval, error) {
		image := noteImage(ctx, in.ID)
		removal, err := on(ctx).Engine.RemoveImage(ctx, in.ID, in.Force)
		deps.audit(ctx, "image.delete", "image", image, "failed", err != nil)
		if err != nil {
			return ImageRemoval{}, dockerError(err, kindImage)
		}
		return ImageRemoval{Untagged: list(removal.Untagged), Deleted: removal.Deleted}, nil
	})
}
