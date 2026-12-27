// Package api declares the operations of the REST API of the panel.
//
// Each operation is declared once, with its types, its texts and the
// permission that it needs. The routes, docs/openapi.json and the TypeScript
// types of the interface come from these declarations. After changing them,
// run "make generate".
//
// See docs/adr/0005-rest-api-contract.md.
package api

import (
	"context"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
)

const (
	// BasePath is the prefix of every path of the API.
	BasePath = "/api/v1"
	// HealthPath is the path that says whether the panel works.
	HealthPath = BasePath + "/health"
	// ContractVersion is the version of the API in its contract. It changes
	// with the releases of the panel, and not with each build.
	ContractVersion = "0.1.0"
	// SessionCookie is the name of the cookie of the session. The prefix
	// makes browsers refuse it unless it is secure, has no domain and its
	// path is the root.
	SessionCookie = "__Host-opendeploy_session"
)

// The groups of the operations in the contract.
const (
	tagMeta = "Meta"
)

// Pinger says whether something answers.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Dependencies is what the operations use. The contract is produced without
// them, because it only needs the declarations.
type Dependencies struct {
	// Store is the database of the panel.
	Store Pinger
}

// New declares the operations of the API.
func New(deps Dependencies) *spec.Registry {
	reg := spec.NewRegistry(spec.Info{
		Title:   "OpenDeploy API",
		Version: ContractVersion,
		Description: "The REST API of OpenDeploy.\n\n" +
			"Every operation says which permission it needs in `x-permission`: `public` needs no session, " +
			"`authenticated` needs a session with any role, and the rest are permissions of the roles.\n\n" +
			"Errors are problem details (RFC 9457) with a stable `code`.\n\n" +
			"The API can change between minor versions until v1.0.0.",
	}, BasePath)
	reg.SessionCookie(SessionCookie)
	reg.Tags = []spec.Tag{
		{Name: tagMeta, Description: "The panel itself."},
	}

	registerMeta(reg, deps)
	return reg
}
