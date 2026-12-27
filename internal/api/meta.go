package api

import (
	"context"
	"net/http"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
)

// Health is the answer of a panel that works.
type Health struct {
	Status string `json:"status" enum:"ok" doc:"Always \"ok\". A panel that does not work answers with a problem."`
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
}
