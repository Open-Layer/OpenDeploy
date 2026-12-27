package api

import (
	"context"
	"net/http"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/rbac"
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

func registerImages(reg *spec.Registry, deps Dependencies) {
	stream(reg, deps, spec.Operation{
		ID: "images.pull", Method: http.MethodPost, Path: "/images/pull", Tag: tagImages, Permission: string(rbac.ResourcesWrite),
		Summary:     "Downloads an image and follows its progress.",
		Description: "The stream ends when the image is in the engine. Closing it stops the download.",
	}, func(ctx context.Context, in *struct{ Body PullRequest }) (func(context.Context, func(PullProgress) error) error, error) {
		// Fail with a normal answer when Docker does not answer at all.
		if err := deps.Engine.Ping(ctx); err != nil {
			return nil, dockerError(err, "image.not_found")
		}
		return func(ctx context.Context, send func(PullProgress) error) error {
			err := deps.Engine.PullImage(ctx, in.Body.Image, func(p docker.PullProgress) error {
				return send(PullProgress{Layer: p.Layer, Step: p.Step, Current: p.Current, Total: p.Total})
			})
			deps.audit(ctx, "image.pull", "image", in.Body.Image, "failed", err != nil)
			return dockerError(err, "image.not_found")
		}, nil
	})
}
