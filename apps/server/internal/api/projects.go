package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// Projects keeps the projects of the servers.
type Projects interface {
	Projects(ctx context.Context, server int64) ([]store.Project, error)
	Project(ctx context.Context, server, id int64) (store.Project, error)
	SetProject(ctx context.Context, p store.Project) (store.Project, error)
	SetProjectNetwork(ctx context.Context, server, id int64, network string) error
	DeleteProject(ctx context.Context, server, id int64) error
	PutInProject(ctx context.Context, server, id int64, kind, name string) error
	TakeFromProject(ctx context.Context, server, id int64, kind, name string) error
	ForgetInProjects(ctx context.Context, server int64, kind, name string) error
	RenameInProjects(ctx context.Context, server int64, kind, from, to string) error
}

// Project groups the stacks and the containers of a server.
type Project struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name" example:"Shop"`
	Description string    `json:"description"`
	Network     string    `json:"network" doc:"The name of the network that the panel created for it. It is empty for a project of before v1.1.0, and for one that was created while Docker did not answer."`
	Prefix      string    `json:"prefix" example:"shop" doc:"What the names of its new stacks and containers start with, before a hyphen, so that two projects can have the same program. The interface writes it. A client of the API sends the whole name."`
	Stacks      []string  `json:"stacks" doc:"The names of its stacks. Their containers are in the project with them."`
	Containers  []string  `json:"containers" doc:"The names of its containers that are of no stack. One that somebody deleted outside of the panel stays here."`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ProjectFields is what a person writes about a project.
type ProjectFields struct {
	Name        string `json:"name" minLength:"1" maxLength:"64" example:"Shop"`
	Description string `json:"description,omitempty" maxLength:"500"`
}

func projectFrom(p store.Project) Project {
	return Project{
		ID: p.ID, Name: p.Name, Description: p.Description, Network: p.Network, Prefix: prefixOf(p.Name), Stacks: list(p.Stacks), Containers: list(p.Containers), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func projectError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return spec.NotFound("project.not_found", "there is no such project on this server")
	case errors.Is(err, store.ErrProjectTaken):
		return spec.Conflict("project.name_taken", "the server already has a project with this name")
	case errors.Is(err, store.ErrNoServer):
		return spec.NotFound("server.not_found", "there is no such server")
	}
	return err
}

// plain writes the letters of a name without what they have on top.
var plain = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n", "ç", "c", "à", "a", "è", "e", "ò", "o", "â", "a", "ê", "e", "ô", "o", "ã", "a", "õ", "o")

// plainName writes a name as Docker and Docker Compose accept it.
func plainName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, plain.Replace(strings.ToLower(name)))
	return strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == '-' }), "-")
}

// maxPrefix leaves place for a name: the one of a stack has 63 characters.
const maxPrefix = 30

// prefixOf returns what the names of the things of a project start with.
func prefixOf(name string) string {
	name = plainName(name)
	if len(name) > maxPrefix {
		name = strings.TrimSuffix(name[:maxPrefix], "-")
	}
	// A name can have no letter that Docker accepts.
	return cmp.Or(name, "project")
}

// networkName returns the name for the network of a project: the one of the
// project, as Docker accepts it, and with a number when somebody has it.
func networkName(p store.Project, taken func(string) bool) string {
	name := plainName(p.Name)
	// The names that Docker and Podman keep for themselves.
	if name == "" || slices.Contains([]string{"bridge", "host", "none", "default", "container", "podman", "slirp4netns", "pasta", "private", "ns"}, name) {
		name = strings.TrimSuffix("project-"+name, "-")
	}
	out := name
	for i := 2; taken(out); i++ {
		out = name + "-" + strconv.Itoa(i)
	}
	return out
}

// giveNetwork creates the network of a new project. A project without it is
// still a project, so a problem only leaves it without one.
func (d Dependencies) giveNetwork(ctx context.Context, p store.Project) store.Project {
	engine := on(ctx).Engine
	there, err := engine.Networks(ctx)
	if err != nil {
		return p
	}
	name := networkName(p, func(name string) bool {
		return slices.ContainsFunc(there, func(n docker.Network) bool { return n.Name == name })
	})
	_, err = engine.CreateNetwork(ctx, docker.NetworkSpec{Name: name}, docker.ChangeOptions{})
	d.audit(ctx, "network.create", "network", name, "project", p.Name, "failed", err != nil)
	if err != nil {
		return p
	}
	if err := d.Projects.SetProjectNetwork(ctx, p.Server, p.ID, name); err != nil {
		return p
	}
	p.Network = name
	return p
}

// dropNetwork deletes the network of a project that is gone, when nobody uses
// it.
func (d Dependencies) dropNetwork(ctx context.Context, p store.Project) {
	if p.Network == "" {
		return
	}
	n, err := on(ctx).Engine.Network(ctx, p.Network)
	if err != nil || n.Name != p.Network || len(n.UsedBy) > 0 {
		return
	}
	err = on(ctx).Engine.RemoveNetwork(ctx, n.ID)
	d.audit(ctx, "network.delete", "network", p.Network, "project", p.Name, "failed", err != nil)
}

// forProject checks that the server has the project where something new goes, or
// that nobody asked for one.
func (d Dependencies) forProject(ctx context.Context, id int64) error {
	if id == 0 {
		return nil
	}
	_, err := d.Projects.Project(ctx, on(ctx).ID, id)
	return projectError(err)
}

// putNew puts something that was just created in its project. It is there
// already, so a project that somebody deleted meanwhile only leaves it without
// one.
func (d Dependencies) putNew(ctx context.Context, id int64, kind, name string) {
	if id == 0 {
		return
	}
	err := d.Projects.PutInProject(ctx, on(ctx).ID, id, kind, name)
	d.audit(ctx, "project.add", "project", strconv.FormatInt(id, 10), kind, name, "failed", err != nil)
}

// projectOf checks what a person wrote.
func projectOf(in ProjectFields) (store.Project, error) {
	out := store.Project{Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description)}
	if out.Name == "" || strings.ContainsFunc(out.Name, unicode.IsControl) {
		return store.Project{}, spec.Invalid("name", "invalid_format", "write a name in one line")
	}
	return out, nil
}

type projectInput struct {
	Project int64 `path:"project" minimum:"1"`
}

type projectItem struct {
	Project int64  `path:"project" minimum:"1"`
	Kind    string `path:"kind" enum:"stack,container"`
	Name    string `path:"name" minLength:"1" maxLength:"255" doc:"The name of the stack or of the container."`
}

// inProject returns the name of a stack or of a container that can go in a
// project.
func inProject(ctx context.Context, kind, name string) (string, error) {
	if kind == store.ProjectContainer {
		c, err := on(ctx).Engine.Container(ctx, name)
		if err != nil {
			return "", dockerError(err, kindContainer)
		}
		if c.Project != "" {
			return "", spec.Conflict("project.container_in_stack", "the container is of the stack "+c.Project+", which goes in the project with all of its containers")
		}
		return c.Name, nil
	}
	managed, err := on(ctx).Stacks.Manages(ctx, name)
	if err != nil || managed {
		return name, err
	}
	// Docker Compose can have it outside of the panel.
	containers, err := on(ctx).Engine.Containers(ctx)
	if err != nil {
		return "", dockerError(err, kindContainer)
	}
	if !slices.ContainsFunc(containers, func(c docker.ContainerSummary) bool { return c.Project == name }) {
		return "", spec.NotFound("stack.not_found", "there is no such stack on this server")
	}
	return name, nil
}

func registerProjects(reg *spec.Registry, deps Dependencies) {
	const base = onServer + "/projects"
	read, write := string(rbac.ResourcesRead), string(rbac.ResourcesWrite)
	noteProject := func(ctx context.Context, id int64) string {
		name := strconv.FormatInt(id, 10)
		if p, err := deps.Projects.Project(ctx, on(ctx).ID, id); err == nil {
			name = p.Name
		}
		note(ctx, "project", name)
		return name
	}

	spec.Handle(reg, spec.Operation{
		ID: "projects.list", Method: http.MethodGet, Path: base, Tag: tagProjects, Permission: read,
		Summary: "Lists the projects of the server, with the names of what each one has.",
	}, func(ctx context.Context, _ *struct{}) ([]Project, error) {
		found, err := deps.Projects.Projects(ctx, on(ctx).ID)
		if err != nil {
			return nil, err
		}
		out := make([]Project, 0, len(found))
		for _, p := range found {
			out = append(out, projectFrom(p))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "projects.get", Method: http.MethodGet, Path: base + "/{project}", Tag: tagProjects, Permission: read,
		Summary: "Describes a project.",
	}, func(ctx context.Context, in *projectInput) (Project, error) {
		p, err := deps.Projects.Project(ctx, on(ctx).ID, in.Project)
		return projectFrom(p), projectError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "projects.create", Method: http.MethodPost, Path: base, Tag: tagProjects, Permission: write, Status: http.StatusCreated,
		Summary:     "Creates a project without anything in it, and a network for it.",
		Description: "The network has the name of the project, for the containers that go in it. When Docker does not answer, the project has no network.",
	}, func(ctx context.Context, in *struct{ Body ProjectFields }) (Project, error) {
		p, err := projectOf(in.Body)
		if err != nil {
			return Project{}, err
		}
		p.Server = on(ctx).ID
		stored, err := deps.Projects.SetProject(ctx, p)
		deps.audit(ctx, "project.create", "project", p.Name, "failed", err != nil)
		if err != nil {
			return Project{}, projectError(err)
		}
		return projectFrom(deps.giveNetwork(ctx, stored)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "projects.update", Method: http.MethodPut, Path: base + "/{project}", Tag: tagProjects, Permission: write,
		Summary: "Changes the name and the description of a project.",
	}, func(ctx context.Context, in *struct {
		Project int64 `path:"project" minimum:"1"`
		Body    ProjectFields
	}) (Project, error) {
		p, err := projectOf(in.Body)
		if err != nil {
			return Project{}, err
		}
		// The store makes a new one for an identifier that nobody has.
		if _, err := deps.Projects.Project(ctx, on(ctx).ID, in.Project); err != nil {
			return Project{}, projectError(err)
		}
		p.ID, p.Server = in.Project, on(ctx).ID
		stored, err := deps.Projects.SetProject(ctx, p)
		deps.audit(ctx, "project.update", "project", p.Name, "failed", err != nil)
		return projectFrom(stored), projectError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "projects.delete", Method: http.MethodDelete, Path: base + "/{project}", Tag: tagProjects, Permission: write,
		Summary:     "Deletes a project, and nothing of what it has.",
		Description: "Its stacks and its containers go on as they are, without a project. The network that the panel created for it goes with it when no container uses it.",
	}, func(ctx context.Context, in *projectInput) (spec.None, error) {
		name := noteProject(ctx, in.Project)
		p, err := deps.Projects.Project(ctx, on(ctx).ID, in.Project)
		if err == nil {
			err = deps.Projects.DeleteProject(ctx, on(ctx).ID, in.Project)
		}
		deps.audit(ctx, "project.delete", "project", name, "failed", err != nil)
		if err == nil {
			deps.dropNetwork(ctx, p)
		}
		return spec.None{}, projectError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "projects.add", Method: http.MethodPut, Path: base + "/{project}/{kind}/{name}", Tag: tagProjects, Permission: write,
		Summary:     "Puts a stack or a container in a project.",
		Description: "It leaves the project where it was, because each one is in one project at most. A container of a stack goes with its stack.",
	}, func(ctx context.Context, in *projectItem) (Project, error) {
		name, err := inProject(ctx, in.Kind, in.Name)
		if err != nil {
			return Project{}, err
		}
		project := noteProject(ctx, in.Project)
		err = deps.Projects.PutInProject(ctx, on(ctx).ID, in.Project, in.Kind, name)
		deps.audit(ctx, "project.add", "project", project, in.Kind, name, "failed", err != nil)
		if err != nil {
			return Project{}, projectError(err)
		}
		p, err := deps.Projects.Project(ctx, on(ctx).ID, in.Project)
		return projectFrom(p), projectError(err)
	})

	spec.Handle(reg, spec.Operation{
		ID: "projects.remove", Method: http.MethodDelete, Path: base + "/{project}/{kind}/{name}", Tag: tagProjects, Permission: write,
		Summary: "Takes a stack or a container out of a project. It goes on as it is.",
	}, func(ctx context.Context, in *projectItem) (spec.None, error) {
		project := noteProject(ctx, in.Project)
		err := deps.Projects.TakeFromProject(ctx, on(ctx).ID, in.Project, in.Kind, in.Name)
		deps.audit(ctx, "project.remove", "project", project, in.Kind, in.Name, "failed", err != nil)
		return spec.None{}, projectError(err)
	})
}
