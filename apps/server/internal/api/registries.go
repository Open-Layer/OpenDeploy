package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
)

// Registry is a place where images come from.
type Registry struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Address    string    `json:"address" doc:"A host, with its port if it has one. Docker Hub is docker.io."`
	Server     int64     `json:"server" doc:"The only server that uses it, or zero when all of them do."`
	Username   string    `json:"username" doc:"Empty for a registry without credentials. The API never returns the password."`
	Unreadable bool      `json:"unreadable" doc:"Whether the panel cannot read the stored password, as after losing its key. Then it has to be written again."`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// NewRegistry is what a new registry needs.
type NewRegistry struct {
	Name     string `json:"name" minLength:"1" maxLength:"64" example:"GitHub"`
	Address  string `json:"address" minLength:"1" maxLength:"255" example:"ghcr.io" doc:"A host, with its port if it has one. An image uses the registry when its name starts with this address. Docker Hub is docker.io."`
	Server   int64  `json:"server,omitempty" minimum:"0" doc:"The only server that uses it. Zero, or nothing, is every server. An address as localhost is another registry on each server, so it needs one."`
	Username string `json:"username,omitempty" maxLength:"255" doc:"Without it, the registry has no credentials."`
	Password string `json:"password,omitempty" maxLength:"16384" format:"password" doc:"The password or an access token. A token that can only read is the best choice."`
}

// RegistryUpdate changes a registry. A field that is left out stays as it is.
type RegistryUpdate struct {
	Name     *string `json:"name,omitempty" minLength:"1" maxLength:"64"`
	Address  *string `json:"address,omitempty" minLength:"1" maxLength:"255" doc:"Another address needs the password again."`
	Server   *int64  `json:"server,omitempty" minimum:"0" doc:"Zero is every server."`
	Username *string `json:"username,omitempty" maxLength:"255" doc:"An empty one deletes the credentials."`
	Password *string `json:"password,omitempty" maxLength:"16384" format:"password" doc:"An empty one is the same as leaving it out."`
}

// RegistryCheck is what to try against a registry.
type RegistryCheck struct {
	ID       int64  `json:"id,omitempty" doc:"A stored registry. Without a password in the request, its own one is tried, if the address is the same."`
	Address  string `json:"address" minLength:"1" maxLength:"255" example:"ghcr.io"`
	Server   int64  `json:"server,omitempty" minimum:"0" doc:"The server that tries it. Zero, or nothing, is the one of the panel."`
	Username string `json:"username,omitempty" maxLength:"255"`
	Password string `json:"password,omitempty" maxLength:"16384" format:"password"`
}

type registryInput struct {
	ID int64 `path:"id" doc:"The identifier of the registry."`
}

func registryOf(r registries.Registry) Registry {
	return Registry{
		ID: r.ID, Name: r.Name, Address: r.Address, Server: r.Server, Username: r.Username, Unreadable: r.Unreadable,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// checkError explains why a registry could not be used. What a registry
// answers is not what Docker answers about a resource of its own.
func checkError(err error, anonymous bool) error {
	switch {
	case errors.Is(err, docker.ErrDenied) && anonymous:
		return spec.Forbidden("registry.private", docker.Message(err))
	case errors.Is(err, docker.ErrDenied):
		return spec.Forbidden("registry.refused", docker.Message(err))
	case errors.Is(err, docker.ErrFailed), errors.Is(err, docker.ErrInvalid), errors.Is(err, docker.ErrNotFound):
		return &spec.Error{Status: http.StatusBadGateway, Code: "registry.unreachable", Detail: docker.Message(err), Err: err, Quiet: true}
	}
	return dockerError(err, kindEngine)
}

func registerRegistries(reg *spec.Registry, deps Dependencies) {
	manage := string(rbac.RegistriesManage)

	spec.Handle(reg, spec.Operation{
		ID: "registries.list", Method: http.MethodGet, Path: "/registries", Tag: tagRegistries, Permission: manage,
		Summary: "Lists the registries.",
	}, func(ctx context.Context, _ *struct{}) ([]Registry, error) {
		stored, err := deps.Registries.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Registry, 0, len(stored))
		for _, r := range stored {
			out = append(out, registryOf(r))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "registries.create", Method: http.MethodPost, Path: "/registries", Tag: tagRegistries, Permission: manage, Status: http.StatusCreated,
		Summary:     "Adds a registry.",
		Description: "The password is stored encrypted. From then on, every download of an image of this registry uses the credentials, whoever starts it.",
	}, func(ctx context.Context, in *struct{ Body NewRegistry }) (Registry, error) {
		note(ctx, "registry", in.Body.Address)
		r, err := deps.Registries.Create(ctx, registries.New{Name: in.Body.Name, Address: in.Body.Address, Server: in.Body.Server, Username: in.Body.Username, Password: in.Body.Password})
		if err != nil {
			return Registry{}, err
		}
		deps.audit(ctx, "registry.create", "registry", r.Address, "credentials", r.Username != "")
		return registryOf(r), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "registries.update", Method: http.MethodPatch, Path: "/registries/{id}", Tag: tagRegistries, Permission: manage,
		Summary: "Changes a registry.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the registry."`
		Body RegistryUpdate
	}) (Registry, error) {
		r, err := deps.Registries.Update(ctx, in.ID, registries.Change{Name: in.Body.Name, Address: in.Body.Address, Server: in.Body.Server, Username: in.Body.Username, Password: in.Body.Password})
		if err != nil {
			return Registry{}, err
		}
		deps.audit(ctx, "registry.update", "registry", r.Address, "credentials", r.Username != "")
		return registryOf(r), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "registries.delete", Method: http.MethodDelete, Path: "/registries/{id}", Tag: tagRegistries, Permission: manage,
		Summary:     "Deletes a registry and its credentials.",
		Description: "The images that came from it stay.",
	}, func(ctx context.Context, in *registryInput) (spec.None, error) {
		r, err := deps.Registries.Delete(ctx, in.ID)
		if err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "registry.delete", "registry", r.Address)
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "registries.check", Method: http.MethodPost, Path: "/registries/check", Tag: tagRegistries, Permission: manage, ReadOnly: true,
		Timeout:     time.Minute,
		Summary:     "Tries the connection with a registry.",
		Description: "Docker connects to it with the credentials of the request, or with the stored ones. It works before the registry is added, too.",
	}, func(ctx context.Context, in *struct{ Body RegistryCheck }) (spec.None, error) {
		engine, err := deps.engineOf(in.Body.Server)
		if err != nil {
			return spec.None{}, err
		}
		err = deps.Registries.Check(ctx, engine, registries.Check{ID: in.Body.ID, Address: in.Body.Address, Server: in.Body.Server, Username: in.Body.Username, Password: in.Body.Password})
		return spec.None{}, checkError(err, in.Body.Username == "")
	})
}
