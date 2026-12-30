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
	"log/slog"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/backups"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/catalog"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/monitor"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/sandboxes"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/updates"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/upgrade"
)

const (
	// BasePath is the prefix of every path of the API.
	BasePath = "/api/v1"
	// HealthPath is the path that says whether the panel works.
	HealthPath = BasePath + "/health"
	// HooksPath is where the servers of Git say that somebody pushed. The key of
	// each webhook comes after it.
	HooksPath = BasePath + "/hooks/git/"
	// ContractVersion is the version of the API in its contract. It changes
	// with the releases of the panel, and not with each build.
	ContractVersion = "1.2.0"
	// SessionCookie is the name of the cookie of the session. The prefix
	// makes browsers refuse it unless it is secure, has no domain and its
	// path is the root.
	SessionCookie = "__Host-opendeploy_session"
)

// The groups of the operations in the contract.
const (
	tagMeta    = "Meta"
	tagAccess  = "Access"
	tagUsers   = "Users"
	tagServers = "Servers"
	tagSystem  = "System"

	tagTemplates  = "Templates"
	tagStacks     = "Stacks"
	tagContainers = "Containers"
	tagImages     = "Images"
	tagVolumes    = "Volumes"
	tagPods       = "Pods"
	tagNetworks   = "Networks"
	tagRegistries = "Registries"
	tagGit        = "Git"
	tagCode       = "Code"
	tagDomains    = "Domains"
	tagBackups    = "Backups"
	tagAudit      = "Audit"

	tagAlerts        = "Alerts"
	tagNotifications = "Notifications"
	tagProjects      = "Projects"
	tagUpdates       = "Updates"
	tagSandboxes     = "Sandboxes"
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
	// Auth is the authentication. It also decides whether a request can run
	// an operation.
	Auth *auth.Service
	// Servers has the servers, with the Docker and the stacks of each one.
	Servers *servers.Service
	// Registries keeps the registries of images and their credentials.
	Registries *registries.Service
	// Repositories keeps the accounts of Git, and finds their repositories.
	Repositories *repositories.Service
	// Places are where the backups go. The backups are of each server.
	Places *backups.Places
	// Monitor looks at the servers, and Notify tells people what it finds.
	Monitor *monitor.Service
	Notify  *notify.Service
	// Catalog has the templates of applications.
	Catalog *catalog.Service
	// Projects has the projects of the servers.
	Projects Projects
	// Updates says which images are old.
	Updates *updates.Service
	// Upgrade changes the version of the panel.
	Upgrade *upgrade.Service
	// Sandboxes opens the places to try code.
	Sandboxes *sandboxes.Service
	// Log receives the security events of the operations.
	Log *slog.Logger
	// Audit keeps what people do.
	Audit *audit.Recorder

	// streams counts the streams that are open.
	streams *streamLimits
	// sessionCheck is how often a stream asks whether its session is still
	// valid. The tests make it shorter than the constant of the same name.
	sessionCheck time.Duration
	// terminalPing is how often a terminal asks whether its client is still
	// there, and how long the answer can take.
	terminalPing time.Duration
}

// New declares the operations of the API.
func New(deps Dependencies) *spec.Registry {
	deps.streams = newStreamLimits(maxStreamsPerUser, maxStreams)
	if deps.sessionCheck == 0 {
		deps.sessionCheck = sessionCheck
	}
	if deps.terminalPing == 0 {
		deps.terminalPing = terminalPing
	}
	reg := spec.NewRegistry(spec.Info{
		Title:   "OpenDeploy API",
		Version: ContractVersion,
		Description: "The REST API of OpenDeploy.\n\n" +
			"Every operation says which permission it needs in `x-permission`: `public` needs no session, " +
			"`authenticated` needs a session with any role, and the rest are permissions of the roles. " +
			"In a path with a server, it is the role that the user has on that one.\n\n" +
			"A login sets a cookie and answers with a key. The requests of the session need both, with the key in the header `" + auth.KeyHeader + "`: " +
			"browsers send a cookie to every port of a server, and so to other applications, but only the pages of the panel have the key.\n\n" +
			"A program uses a token instead, in the header `Authorization: Bearer`. A user creates it in the settings of the panel. " +
			"It does what its user can, or less, and never the operations about who enters the panel: those have no `token` in their security, and answer `auth.session_only`.\n\n" +
			"Errors are problem details (RFC 9457) with a stable `code`.\n\n" +
			"Some operations answer with server-sent events (`text/event-stream`) until the client goes away. " +
			"Each event without a name has one value of the operation, as JSON. An event named `problem` has a problem, and it ends the stream. " +
			"An event named `end` says that the stream is over, and that connecting again brings nothing.\n\n" +
			"A program that works with v1.0.0 works with every later version that has the same address. " +
			"An answer can have new fields, a list of values can have new ones, and an operation can have new optional parameters: ignore what you do not know.",
	}, BasePath)
	reg.Session(SessionCookie, auth.KeyHeader)
	reg.Tokens()
	reg.Tags = []spec.Tag{
		{Name: tagMeta, Description: "The panel itself."},
		{Name: tagAccess, Description: "The first administrator, the sessions and the account of each user."},
		{Name: tagUsers, Description: "The users and their role on each server, for administrators."},
		{Name: tagServers, Description: "The servers that the panel manages. The first one is its own, and it enters the others through SSH."},
		{Name: tagTemplates, Deprecated: true, Description: "The catalog of applications, which the interface does not have. Installing one is creating a stack with its file."},
		{Name: tagStacks, Description: "The applications of several containers that a Compose file describes."},
		{Name: tagContainers, Description: "The containers of Docker, with their logs, their statistics and a terminal."},
		{Name: tagImages, Description: "The images that Docker has."},
		{Name: tagVolumes, Description: "The volumes, where the containers keep their data."},
		{Name: tagPods, Description: "The pods of Podman: containers that share their network, and start and stop together."},
		{Name: tagProjects, Description: "Groups of the stacks and the containers of a server."},
		{Name: tagSandboxes, Description: "Containers to try code that nobody read. They end by themselves, and reach nothing of the applications."},
		{Name: tagUpdates, Description: "The images that have a newer one in their registry."},
		{Name: tagNetworks, Description: "The networks, the containers that are in them, and the ports of the server that they use."},
		{Name: tagRegistries, Description: "The registries that the images come from, and their credentials."},
		{Name: tagGit, Description: "The accounts of GitHub, GitLab and Gitea, and the repositories that the stacks come from."},
		{Name: tagCode, Description: "The code of the applications that are not in a repository: somebody uploads it."},
		{Name: tagDomains, Deprecated: true, Description: "The proxy of a server, the domains of its applications, and their certificates, which the interface does not have."},
		{Name: tagBackups, Description: "The copies of the data of a server, the places where they go, and how they come back. They are not encrypted."},
		{Name: tagAlerts, Description: "The problems that the panel finds, and the health checks: the pages and the ports that it visits again and again."},
		{Name: tagNotifications, Description: "Who receives the alerts, by email, through Telegram, or with a webhook."},
		{Name: tagAudit, Description: "What people did in the panel, for administrators."},
		{Name: tagSystem, Description: "The server and Docker Engine: their state, what happens in them, and the cleanup of unused resources."},
	}
	roles := make([]string, len(rbac.Roles))
	for i, role := range rbac.Roles {
		roles[i] = string(role)
	}
	permissions := make([]string, len(rbac.Permissions))
	for i, permission := range rbac.Permissions {
		permissions[i] = string(permission)
	}
	reg.DeclareValues("roles", roles)
	reg.DeclareValues("permissions", permissions)

	// Without an authorizer, the registry only answers public operations.
	if deps.Auth != nil {
		reg.Authorizer = deps.authorize
	}
	spec.DeclareParam[int64](reg, auth.ServerParam, "The identifier of the server. One that the user has no role on does not exist: the answer has the code `server.not_found`.")

	registerMeta(reg, deps)
	registerPanel(reg, deps)
	registerAuth(reg, deps)
	registerAccess(reg, deps)
	registerUsers(reg, deps)
	registerServers(reg, deps)
	registerSystem(reg, deps)
	registerTemplates(reg, deps)
	registerStacks(reg, deps)
	registerContainers(reg, deps)
	registerImages(reg, deps)
	registerVolumes(reg, deps)
	registerFiles(reg, deps)
	registerPods(reg, deps)
	registerNetworks(reg, deps)
	registerPorts(reg)
	registerProjects(reg, deps)
	registerUpdates(reg, deps)
	registerSandboxes(reg, deps)
	registerRegistries(reg, deps)
	registerGit(reg, deps)
	registerCode(reg)
	registerDomains(reg, deps)
	registerBackups(reg, deps)
	registerMonitoring(reg, deps)
	registerNotifications(reg, deps)
	registerTerminal(reg, deps)
	registerAudit(reg, deps)

	actions, areas := auditActions(reg)
	reg.DeclareValues("auditActions", actions)
	reg.DeclareValues("auditAreas", areas)
	reg.DeclareValues("auditFacts", audit.Facts)
	if deps.Audit != nil {
		reg.Watch = deps.Audit.Watch
	}
	return reg
}
