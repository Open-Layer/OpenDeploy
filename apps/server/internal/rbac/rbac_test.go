package rbac

import (
	"slices"
	"testing"
)

// The table of docs/adr/0006-security-model.md, row by row. A change of the
// roles has to change this table and that document together.
var table = []struct {
	permission Permission
	admin      bool
	operator   bool
	viewer     bool
}{
	{ResourcesRead, true, true, true},
	{SecretsRead, true, true, false},
	{ResourcesWrite, true, true, false},
	{ContainersRun, true, true, false},
	{ContainersExec, true, true, false},
	{SandboxesUse, true, true, false},
	{HostAccess, true, false, false},
	{DomainsManage, true, true, false},
	{BackupsManage, true, true, false},
	{ChecksManage, true, true, false},
	{SystemPrune, true, false, false},
	{ServersManage, true, false, false},
	{ServersRestart, true, false, false},
	{RegistriesManage, true, false, false},
	{GitManage, true, false, false},
	{DestinationsManage, true, false, false},
	{NotificationsManage, true, false, false},
	{TemplatesManage, true, false, false},
	{UsersManage, true, false, false},
	{AuditRead, true, false, false},
	{SettingsManage, true, false, false},
}

func TestTheRolesMatchTheTable(t *testing.T) {
	if len(table) != len(Permissions) {
		t.Fatalf("the table has %d permissions and the package %d", len(table), len(Permissions))
	}
	for i, row := range table {
		if Permissions[i] != row.permission {
			t.Errorf("permission %d is %q, and the table says %q", i, Permissions[i], row.permission)
		}
		for role, want := range map[Role]bool{Admin: row.admin, Operator: row.operator, Viewer: row.viewer} {
			if got := Allows(role, row.permission); got != want {
				t.Errorf("Allows(%s, %s) = %v, want %v", role, row.permission, got, want)
			}
		}
	}
}

func TestAnAdministratorCanDoEverything(t *testing.T) {
	for _, permission := range Permissions {
		if !Allows(Admin, permission) {
			t.Errorf("an administrator cannot %s", permission)
		}
	}
}

func TestEachRoleCanDoWhatTheNextOneCan(t *testing.T) {
	for i := 1; i < len(Roles); i++ {
		stronger, weaker := Roles[i-1], Roles[i]
		for _, permission := range Of(weaker) {
			if !Allows(stronger, permission) {
				t.Errorf("%s can %s and %s cannot", weaker, permission, stronger)
			}
		}
	}
}

func TestUnknownRolesAndPermissionsAreRefused(t *testing.T) {
	for _, permission := range Permissions {
		if Allows("", permission) || Allows("root", permission) || Allows("ADMIN", permission) {
			t.Errorf("an unknown role can %s", permission)
		}
	}
	for _, role := range Roles {
		for _, permission := range []Permission{"", "everything", "public", "authenticated", "Resources.Read"} {
			if Allows(role, permission) {
				t.Errorf("%s has the unknown permission %q", role, permission)
			}
		}
	}
	if Of("root") != nil {
		t.Error("an unknown role has permissions")
	}
}

// A role on one server never has what is about the whole panel.
func TestOfPanel(t *testing.T) {
	for _, permission := range Permissions {
		if permission.OfPanel() && (Allows(Operator, permission) || Allows(Viewer, permission)) {
			t.Errorf("a role on one server has %s", permission)
		}
	}
	if HostAccess.OfPanel() || SystemPrune.OfPanel() || !ServersManage.OfPanel() || !ServersRestart.OfPanel() || !DestinationsManage.OfPanel() {
		t.Error("the permissions about the panel are not the ones of ADR 0006")
	}
}

func TestOfReturnsACopy(t *testing.T) {
	permissions := Of(Viewer)
	permissions[0] = UsersManage
	if Allows(Viewer, UsersManage) || !Allows(Viewer, ResourcesRead) {
		t.Error("changing the result of Of changed the roles")
	}
	all := Of(Admin)
	all[0] = "broken"
	if Permissions[0] != ResourcesRead {
		t.Error("changing the result of Of changed the list of permissions")
	}
}

func TestValid(t *testing.T) {
	for _, role := range Roles {
		if !role.Valid() {
			t.Errorf("%s is not valid", role)
		}
	}
	if Role("root").Valid() || Role("").Valid() {
		t.Error("an unknown role is valid")
	}
	if !ResourcesRead.Valid() || Permission("public").Valid() {
		t.Error("unexpected validity of a permission")
	}
	if !slices.Equal(Roles, []Role{Admin, Operator, Viewer}) {
		t.Errorf("unexpected roles: %v", Roles)
	}
}
