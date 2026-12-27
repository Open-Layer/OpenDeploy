package api

import (
	"context"
	"net/http"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/auth"
	"github.com/Open-Layer/OpenDeploy/internal/rbac"
)

// RoleInfo is a role and what it can do.
type RoleInfo struct {
	Name        string   `json:"name" enum:"admin,operator,viewer"`
	Permissions []string `json:"permissions"`
}

// AccessModel is the roles of the panel and their permissions.
type AccessModel struct {
	Permissions []string   `json:"permissions" doc:"Every permission, in the order of the table of the security model."`
	Roles       []RoleInfo `json:"roles" doc:"The roles, from the one that can do everything to the one that only sees."`
}

// NewUser creates a user.
type NewUser struct {
	Username    string `json:"username" maxLength:"64" doc:"3 to 32 characters: lower case letters, digits, dots, dashes and underscores."`
	DisplayName string `json:"displayName,omitempty" maxLength:"64"`
	Password    string `json:"password" maxLength:"512" format:"password" doc:"12 to 128 characters."`
	Role        string `json:"role" enum:"admin,operator,viewer"`
}

// UserUpdate changes a user. A field that is left out stays as it is.
type UserUpdate struct {
	DisplayName *string `json:"displayName,omitempty" maxLength:"64"`
	Role        *string `json:"role,omitempty" enum:"admin,operator,viewer"`
	Disabled    *bool   `json:"disabled,omitempty"`
}

// NewPassword gives a user a new password.
type NewPassword struct {
	Password string `json:"password" maxLength:"512" format:"password" doc:"12 to 128 characters."`
}

type userInput struct {
	ID int64 `path:"id" doc:"The identifier of the user."`
}

func registerUsers(reg *spec.Registry, deps Dependencies) {
	spec.Handle(reg, spec.Operation{
		ID:         "roles.list",
		Method:     http.MethodGet,
		Path:       "/roles",
		Tag:        tagAccess,
		Summary:    "Returns the roles of the panel and what each one can do.",
		Permission: spec.Authenticated,
	}, func(context.Context, *struct{}) (AccessModel, error) {
		model := AccessModel{Permissions: []string{}, Roles: []RoleInfo{}}
		for _, permission := range rbac.Permissions {
			model.Permissions = append(model.Permissions, string(permission))
		}
		for _, role := range rbac.Roles {
			info := RoleInfo{Name: string(role), Permissions: []string{}}
			for _, permission := range rbac.Of(role) {
				info.Permissions = append(info.Permissions, string(permission))
			}
			model.Roles = append(model.Roles, info)
		}
		return model, nil
	})

	manage := string(rbac.UsersManage)

	spec.Handle(reg, spec.Operation{
		ID:         "users.list",
		Method:     http.MethodGet,
		Path:       "/users",
		Tag:        tagUsers,
		Summary:    "Lists the users.",
		Permission: manage,
	}, func(ctx context.Context, _ *struct{}) ([]User, error) {
		stored, err := deps.Auth.Users(ctx)
		if err != nil {
			return nil, err
		}
		users := make([]User, 0, len(stored))
		for _, user := range stored {
			users = append(users, userOf(user))
		}
		return users, nil
	})

	spec.Handle(reg, spec.Operation{
		ID:         "users.create",
		Method:     http.MethodPost,
		Path:       "/users",
		Tag:        tagUsers,
		Summary:    "Creates a user.",
		Permission: manage,
		Status:     http.StatusCreated,
	}, func(ctx context.Context, in *struct{ Body NewUser }) (User, error) {
		user, err := deps.Auth.CreateUser(ctx, auth.NewUser{
			Username:    in.Body.Username,
			DisplayName: in.Body.DisplayName,
			Password:    in.Body.Password,
			Role:        rbac.Role(in.Body.Role),
		})
		if err != nil {
			return User{}, err
		}
		return userOf(user), nil
	})

	spec.Handle(reg, spec.Operation{
		ID:         "users.get",
		Method:     http.MethodGet,
		Path:       "/users/{id}",
		Tag:        tagUsers,
		Summary:    "Returns a user.",
		Permission: manage,
	}, func(ctx context.Context, in *userInput) (User, error) {
		user, err := deps.Auth.User(ctx, in.ID)
		if err != nil {
			return User{}, err
		}
		return userOf(user), nil
	})

	spec.Handle(reg, spec.Operation{
		ID:      "users.update",
		Method:  http.MethodPatch,
		Path:    "/users/{id}",
		Tag:     tagUsers,
		Summary: "Changes the name, the role or the state of a user.",
		Description: "A change of role, or disabling the user, ends its sessions. Nobody changes its own role or disables itself, " +
			"and the panel always keeps an administrator that can log in.",
		Permission: manage,
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the user."`
		Body UserUpdate
	}) (User, error) {
		change := auth.UserChange{DisplayName: in.Body.DisplayName, Disabled: in.Body.Disabled}
		if in.Body.Role != nil {
			role := rbac.Role(*in.Body.Role)
			change.Role = &role
		}
		user, err := deps.Auth.UpdateUser(ctx, in.ID, change)
		if err != nil {
			return User{}, err
		}
		return userOf(user), nil
	})

	spec.Handle(reg, spec.Operation{
		ID:          "users.setPassword",
		Method:      http.MethodPost,
		Path:        "/users/{id}/password",
		Tag:         tagUsers,
		Summary:     "Gives a user a new password.",
		Description: "It ends every session of the user.",
		Permission:  manage,
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the user."`
		Body NewPassword
	}) (spec.None, error) {
		return spec.None{}, deps.Auth.SetUserPassword(ctx, in.ID, in.Body.Password)
	})

	spec.Handle(reg, spec.Operation{
		ID:          "users.delete",
		Method:      http.MethodDelete,
		Path:        "/users/{id}",
		Tag:         tagUsers,
		Summary:     "Deletes a user and its sessions.",
		Description: "Nobody deletes itself, and the panel always keeps an administrator that can log in.",
		Permission:  manage,
	}, func(ctx context.Context, in *userInput) (spec.None, error) {
		return spec.None{}, deps.Auth.DeleteUser(ctx, in.ID)
	})
}
