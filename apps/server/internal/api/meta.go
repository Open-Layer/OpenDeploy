package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/version"
)

// Health is the answer of a panel that works.
type Health struct {
	Status string `json:"status" enum:"ok" doc:"Always \"ok\". A panel that does not work answers with a problem."`
}

// Version says which OpenDeploy is running.
type Version struct {
	Version string `json:"version" example:"1.1.0" doc:"It is dev for a build that is not a release."`
}

func registerMeta(reg *spec.Registry, deps Dependencies) {
	spec.Handle(reg, spec.Operation{
		ID:          "meta.health",
		Method:      http.MethodGet,
		Path:        "/health",
		Tag:         tagMeta,
		Summary:     "Says whether the panel works.",
		Description: "The health check of the image uses it. It answers 503 when the panel cannot reach its database.",
		Permission:  spec.Public,
	}, func(ctx context.Context, _ *struct{}) (Health, error) {
		if err := deps.Store.Ping(ctx); err != nil {
			return Health{}, &spec.Error{
				Status: http.StatusServiceUnavailable,
				Code:   "health.unavailable",
				Detail: "the database does not answer",
				Err:    err,
			}
		}
		return Health{Status: "ok"}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID:         "meta.version",
		Method:     http.MethodGet,
		Path:       "/version",
		Tag:        tagMeta,
		Summary:    "Returns the version of the panel.",
		Permission: spec.Authenticated,
	}, func(context.Context, *struct{}) (Version, error) {
		return Version{Version: version.Version}, nil
	})

	// The contract is the same while the panel runs, so it is written once.
	contract := sync.OnceValue(reg.OpenAPI)
	spec.Handle(reg, spec.Operation{
		ID:          "meta.contract",
		Method:      http.MethodGet,
		Path:        "/openapi.json",
		Tag:         tagMeta,
		Summary:     "Returns this contract.",
		Description: "An OpenAPI 3.1 document. The panel shows it in its section API, and other tools can create a client from it.",
		Permission:  spec.Authenticated,
	}, func(context.Context, *struct{}) (json.RawMessage, error) {
		return contract(), nil
	})
}
