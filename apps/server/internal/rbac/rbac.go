// Package rbac defines the roles of the panel and what each one can do.
//
// The roles are fixed. Each operation of the API declares one permission,
// and a role either has it or not. An administrator is one of the whole panel.
// The other two are roles of a user on one server. See
// docs/adr/0006-security-model.md and docs/adr/0011-several-servers.md.
package rbac

import "slices"

// Role is one of the fixed roles of a user.
type Role string

// The roles, from the one that can do everything to the one that only sees.
const (
	Admin    Role = "admin"
	Operator Role = "operator"
	Viewer   Role = "viewer"
)

// Roles lists every role, from the most powerful to the least.
var Roles = []Role{Admin, Operator, Viewer}

// Valid says whether a text is the name of a role.
func (r Role) Valid() bool { return slices.Contains(Roles, r) }

// Permission is something that a role can do.
type Permission string

// The permissions. They are the rows of the table of ADR 0006.
const (
	// ResourcesRead sees containers, images, volumes, networks, their logs
	// and their statistics.
	ResourcesRead Permission = "resources.read"
	// SecretsRead sees the values of the environment variables of the
	// containers, which often hold passwords.
	SecretsRead Permission = "secrets.read"
	// ResourcesWrite creates, edits and deletes containers, images, volumes
	// and networks.
	ResourcesWrite Permission = "resources.write"
	// ContainersRun starts, stops, restarts and pauses containers.
	ContainersRun Permission = "containers.run"
	// ContainersExec opens a terminal inside a container.
	ContainersExec Permission = "containers.exec"
	// SandboxesUse opens sandboxes, and runs programs in them.
	SandboxesUse Permission = "sandboxes.use"
	// HostAccess uses the options of Docker that reach the host: privileged
	// mode, paths of the host, its namespaces, devices and capabilities.
	HostAccess Permission = "host.access"
	// DomainsManage gives domains to the applications, and brings their
	// certificates. The proxy itself needs HostAccess.
	DomainsManage Permission = "domains.manage"
	// BackupsManage makes copies of the data of the applications, and brings
	// them back.
	BackupsManage Permission = "backups.manage"
	// ChecksManage chooses what the panel visits to know whether it works. A
	// private network needs HostAccess too.
	ChecksManage Permission = "checks.manage"
	// SystemPrune deletes every unused resource at once.
	SystemPrune Permission = "system.prune"
	// ServersManage adds, edits and deletes the servers that the panel manages.
	// The panel has the power of root on all of them.
	ServersManage Permission = "servers.manage"
	// ServersRestart restarts a whole server. It is apart because a token can have
	// it without the rest of what an administrator can do.
	ServersRestart Permission = "servers.restart"
	// RegistriesManage manages the registries and their credentials.
	RegistriesManage Permission = "registries.manage"
	// GitManage manages the accounts of Git and their tokens.
	GitManage Permission = "git.manage"
	// DestinationsManage manages the places where the backups go, with their
	// passwords, and looks for copies in them.
	DestinationsManage Permission = "destinations.manage"
	// NotificationsManage chooses when there is an alert, and who receives it.
	// Its passwords and tokens are there.
	NotificationsManage Permission = "notifications.manage"
	// TemplatesManage creates, edits and deletes the custom templates of the
	// catalog. Whoever can change a template chooses what an administrator
	// installs with it.
	TemplatesManage Permission = "templates.manage"
	// UsersManage manages the users and their roles.
	UsersManage Permission = "users.manage"
	// AuditRead sees what everybody did in the panel.
	AuditRead Permission = "audit.read"
	// SettingsManage changes the settings of the panel.
	SettingsManage Permission = "settings.manage"
)

// Permissions lists every permission, in the order of the table.
var Permissions = []Permission{
	ResourcesRead,
	SecretsRead,
	ResourcesWrite,
	ContainersRun,
	ContainersExec,
	SandboxesUse,
	HostAccess,
	DomainsManage,
	BackupsManage,
	ChecksManage,
	SystemPrune,
	ServersManage,
	ServersRestart,
	RegistriesManage,
	GitManage,
	DestinationsManage,
	NotificationsManage,
	TemplatesManage,
	UsersManage,
	AuditRead,
	SettingsManage,
}

// ofPanel are the permissions about what every server shares, as the servers
// themselves or the passwords of the places of the backups.
var ofPanel = []Permission{
	ServersManage,
	ServersRestart,
	RegistriesManage,
	GitManage,
	DestinationsManage,
	NotificationsManage,
	TemplatesManage,
	UsersManage,
	AuditRead,
	SettingsManage,
}

// OfPanel says whether a permission is about the whole panel, and not about one
// server.
func (p Permission) OfPanel() bool { return slices.Contains(ofPanel, p) }

// Valid says whether a text is the name of a permission.
func (p Permission) Valid() bool { return slices.Contains(Permissions, p) }

// granted is what each role can do. A role that is not here, or a permission
// that is not in its list, means no.
var granted = map[Role][]Permission{
	Admin: Permissions,
	Operator: {
		ResourcesRead,
		SecretsRead,
		ResourcesWrite,
		ContainersRun,
		ContainersExec,
		SandboxesUse,
		DomainsManage,
		BackupsManage,
		ChecksManage,
	},
	Viewer: {
		ResourcesRead,
	},
}

// Allows says whether a role has a permission.
func Allows(role Role, permission Permission) bool {
	return slices.Contains(granted[role], permission)
}

// Least returns the role that can do less of two. An empty limit is no limit, and
// no role stays as no role.
func Least(role, limit Role) Role {
	at, most := slices.Index(Roles, role), slices.Index(Roles, limit)
	if at < 0 || most <= at {
		return role
	}
	return limit
}

// Of lists the permissions of a role, in the order of the table.
func Of(role Role) []Permission {
	return slices.Clone(granted[role])
}
