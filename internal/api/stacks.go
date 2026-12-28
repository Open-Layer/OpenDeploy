package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/internal/docker"
	"github.com/Open-Layer/OpenDeploy/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/internal/store"
)

// StackSummary is a stack in a list.
type StackSummary struct {
	Name       string     `json:"name"`
	Managed    bool       `json:"managed" doc:"Whether the panel has its file. The others are projects that Docker Compose created outside of the panel: they can be started and stopped, and edited after importing their file."`
	Self       bool       `json:"self" doc:"Whether the panel itself is in it. The panel does not change that one."`
	Containers int        `json:"containers"`
	Running    int        `json:"running" doc:"How many of them run. A service that does its work and ends does not count."`
	Unhealthy  int        `json:"unhealthy" doc:"How many of the ones that run say that they do not work."`
	State      string     `json:"state" doc:"The last deployment: \"deploying\", \"deployed\", \"failed\" or \"interrupted\", when the panel stopped before it ended. Empty for a project that the panel does not have."`
	DeployedAt *time.Time `json:"deployedAt" doc:"The last deployment that worked. Null when none did."`
	UpdatedAt  *time.Time `json:"updatedAt" doc:"When somebody changed it. Null for a project that the panel does not have."`
}

// StackDetail describes a stack.
type StackDetail struct {
	StackSummary
	Members    []ContainerSummary `json:"members" doc:"Its containers."`
	Networks   []string           `json:"networks" doc:"The networks that it created."`
	Volumes    []string           `json:"volumes" doc:"The volumes that it created. They stay when the stack is deleted, unless the request says otherwise."`
	Deployment *StackDeployment   `json:"deployment" doc:"The last deployment. Null for a project that the panel does not have."`
	About      *StackAbout        `json:"about" doc:"What its file says about the application. Null when it says nothing, as for a stack that does not come from the catalog."`
}

// StackAbout is what the file of a stack says about its application.
type StackAbout struct {
	Title   string         `json:"title"`
	Website string         `json:"website" doc:"It can be empty."`
	After   TemplateText   `json:"after" doc:"What to do once it is installed. Empty for a user without the permission secrets.read."`
	Pages   []StackWebPage `json:"pages" doc:"What a browser can open."`
}

// StackWebPage is a page of an application.
type StackWebPage struct {
	Scheme string `json:"scheme" enum:"http,https"`
	Port   int    `json:"port" doc:"The port of the server."`
}

// StackDeployment is how a deployment goes, or how it ended.
type StackDeployment struct {
	State      string        `json:"state" enum:"deploying,deployed,failed,interrupted"`
	StartedAt  time.Time     `json:"startedAt"`
	FinishedAt *time.Time    `json:"finishedAt" doc:"Null while it runs."`
	Services   []StackStep   `json:"services" doc:"Empty when the panel started again since then."`
	Problem    *StackProblem `json:"problem" doc:"Why it failed. Null when it did not."`
}

// StackStep is where a service is in a deployment.
type StackStep struct {
	Service string `json:"service"`
	Step    string `json:"step" enum:"waiting,pulling,creating,replacing,starting,checking,removing,unchanged,created,replaced,removed,failed"`
	Current int64  `json:"current" doc:"The bytes of its image that are here, while it is downloaded."`
	Total   int64  `json:"total" doc:"The bytes of its image. It grows until Docker knows all of them."`
}

// StackProblem is why a deployment failed.
type StackProblem struct {
	Code     string `json:"code" doc:"A code as the ones of the errors, as \"stack.start_failed\"."`
	Detail   string `json:"detail" doc:"An explanation in English, or what the container wrote. Empty for a user without the permission secrets.read."`
	Field    string `json:"field" doc:"What it is about, as \"services.web\". It can be empty."`
	Restored bool   `json:"restored" doc:"Whether the previous container of the service is back."`
}

// StackText is a version of what a person wrote.
type StackText struct {
	File      string    `json:"file" doc:"The Compose file."`
	Variables string    `json:"variables" doc:"The variables of the file, as in a .env file."`
	At        time.Time `json:"at" doc:"When it was written or deployed."`
}

// StackSource are the texts of a stack.
type StackSource struct {
	Last     StackText  `json:"last" doc:"What somebody wrote last. It is not the deployed one when its deployment failed."`
	Deployed *StackText `json:"deployed" doc:"The one that works now. Null when none did."`
	Previous *StackText `json:"previous" doc:"The one that was deployed before that one, to go back to it. Null when there is none."`
}

// StackDraft is a text to check.
type StackDraft struct {
	Name      string `json:"name" pattern:"^[a-z0-9][a-z0-9_-]*$" maxLength:"63" example:"shop"`
	File      string `json:"file" minLength:"1" maxLength:"262144" doc:"A Compose file. The panel says which fields it does not support."`
	Variables string `json:"variables,omitempty" maxLength:"262144" doc:"As in a .env file. They take the place of ${NAME} in the file."`
}

// NewStack is what a new stack needs.
type NewStack struct {
	StackDraft
	Import bool `json:"import,omitempty" doc:"Accepts that a project of Docker Compose has this name. The stack takes its containers, its networks and its volumes. The services that the file does not have are deleted."`
	Pull   bool `json:"pull,omitempty" doc:"Downloads the images again, also the ones that the server has. Somebody else may have given their names to another image."`
}

// StackUpdate is another text for a stack.
type StackUpdate struct {
	File      string `json:"file" minLength:"1" maxLength:"262144"`
	Variables string `json:"variables,omitempty" maxLength:"262144" doc:"All of them: the ones that are left out are gone."`
	Pull      bool   `json:"pull,omitempty" doc:"Downloads the images again, also the ones that the server has, to use newer ones with the same name."`
	Recreate  bool   `json:"recreate,omitempty" doc:"Makes new containers also for the services that did not change."`
}

// StackCheckService is a service of a text.
type StackCheckService struct {
	Name     string `json:"name"`
	Image    string `json:"image"`
	Replicas int    `json:"replicas" doc:"How many containers it has."`
}

// StackCheck is what deploying a text would do.
type StackCheck struct {
	Services []StackCheckService `json:"services"`
	Removed  []string            `json:"removed" doc:"The services that the stack has now, and that the deployment would delete."`
	Missing  []string            `json:"missing" doc:"The images that the server does not have. The deployment downloads them."`
	Unset    []string            `json:"unset" doc:"The variables that the file uses and that have no value. They are empty."`
	Disabled []string            `json:"disabled" doc:"The services of a profile that is not in COMPOSE_PROFILES. They are not deployed."`
	Access   []StackAccess       `json:"access" doc:"What gives the stack access to the server. Whoever does not have the permission host.access gets an error in place of this."`
}

// StackAccess is a part of a file that has access to the server.
type StackAccess struct {
	Field   string   `json:"field" doc:"As \"services.web\" or \"volumes.data\"."`
	Reasons []string `json:"reasons" doc:"The same ones that a container has in hostAccess."`
}

type stackInput struct {
	Name string `path:"name" doc:"The name of the stack."`
}

func stackSummaryOf(s stacks.Summary) StackSummary {
	return StackSummary{
		Name: s.Name, Managed: s.Managed, Self: s.Self, Containers: s.Containers, Running: s.Running, Unhealthy: s.Unhealthy,
		State: s.State, DeployedAt: moment(s.DeployedAt), UpdatedAt: moment(s.UpdatedAt),
	}
}

func deploymentOf(d stacks.Deployment, secrets bool) StackDeployment {
	out := StackDeployment{State: d.State, StartedAt: d.StartedAt, FinishedAt: moment(d.FinishedAt), Services: make([]StackStep, 0, len(d.Services))}
	for _, p := range d.Services {
		out.Services = append(out.Services, StackStep{Service: p.Service, Step: p.Step, Current: p.Current, Total: p.Total})
	}
	if d.Problem != nil {
		out.Problem = &StackProblem{Code: d.Problem.Code, Field: d.Problem.Field, Restored: d.Problem.Restored}
		if secrets {
			out.Problem.Detail = d.Problem.Detail
		}
	}
	return out
}

func stackOf(s stacks.Detail, secrets bool) StackDetail {
	out := StackDetail{
		StackSummary: stackSummaryOf(s.Summary), Members: make([]ContainerSummary, 0, len(s.Containers)),
		Networks: list(s.Networks), Volumes: list(s.Volumes),
	}
	for _, c := range s.Containers {
		out.Members = append(out.Members, containerSummaryOf(c))
	}
	if s.About != nil {
		out.About = &StackAbout{Title: s.About.Title, Website: s.About.Website, Pages: []StackWebPage{}}
		if secrets {
			out.About.After = templateTextOf(s.About.After)
		}
		for _, page := range s.About.Pages {
			out.About.Pages = append(out.About.Pages, StackWebPage{Scheme: page.Scheme, Port: page.Port})
		}
	}
	if s.Deployment != nil {
		deployment := deploymentOf(*s.Deployment, secrets)
		out.Deployment = &deployment
	}
	return out
}

func stackTextOf(text *store.StackText) *StackText {
	if text == nil {
		return nil
	}
	return &StackText{File: text.File, Variables: text.Variables, At: text.At}
}

// stackTime is how long changing the containers of a stack can take. Each one
// has its time to stop, and some wait for others.
const stackTime = 16 * time.Minute

func registerStacks(reg *spec.Registry, deps Dependencies) {
	read, write, run := string(rbac.ResourcesRead), string(rbac.ResourcesWrite), string(rbac.ContainersRun)

	spec.Handle(reg, spec.Operation{
		ID: "stacks.list", Method: http.MethodGet, Path: onServer + "/stacks", Tag: tagStacks, Permission: read,
		Summary: "Lists the stacks, and the projects of Docker Compose that the panel does not have.",
	}, func(ctx context.Context, _ *struct{}) ([]StackSummary, error) {
		found, err := on(ctx).Stacks.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]StackSummary, 0, len(found))
		for _, s := range found {
			out = append(out, stackSummaryOf(s))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.check", Method: http.MethodPost, Path: onServer + "/stacks/check", Tag: tagStacks, Permission: write,
		Summary: "Says what deploying a file would do, and changes nothing.",
		Description: "It answers with the same errors as a deployment, for what can be known before. " +
			"A file that the panel cannot use has the code `stack.invalid_file`, and the errors name each field, as `services.web.build`.",
	}, func(ctx context.Context, in *struct{ Body StackDraft }) (StackCheck, error) {
		check, err := on(ctx).Stacks.Check(ctx, stacks.Source{Name: in.Body.Name, File: in.Body.File, Variables: in.Body.Variables},
			docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		if err != nil {
			return StackCheck{}, err
		}
		out := StackCheck{Services: []StackCheckService{}, Access: []StackAccess{}, Removed: list(check.Removed), Missing: list(check.Missing), Unset: list(check.Unset), Disabled: list(check.Disabled)}
		for _, s := range check.Services {
			out.Services = append(out.Services, StackCheckService{Name: s.Name, Image: s.Image, Replicas: s.Replicas})
		}
		for _, a := range check.Access {
			out.Access = append(out.Access, StackAccess{Field: a.Kind + "s." + a.Name, Reasons: a.Reasons})
		}
		return out, nil
	})

	// deploy starts a deployment and writes who asked for it.
	deploy := func(ctx context.Context, event string, request stacks.Request, recreate bool) (StackDetail, error) {
		// Whoever cannot see the values would write over what they do not
		// know.
		if !can(ctx, rbac.SecretsRead) {
			return StackDetail{}, spec.Forbidden("auth.forbidden", "deploying a stack needs the permission secrets.read")
		}
		err := on(ctx).Stacks.Deploy(ctx, request, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess), Recreate: recreate})
		deps.audit(ctx, event, "stack", request.Name, "import", request.Import, "failed", err != nil)
		if err != nil {
			return StackDetail{}, err
		}
		s, err := on(ctx).Stacks.Get(ctx, request.Name)
		return stackOf(s, true), err
	}

	spec.Handle(reg, spec.Operation{
		ID: "stacks.create", Method: http.MethodPost, Path: onServer + "/stacks", Tag: tagStacks, Permission: write, Status: http.StatusAccepted,
		Timeout: time.Minute,
		Summary: "Stores a new stack and starts to deploy it.",
		Description: "The answer comes when the deployment starts: `stacks.progress` says how it goes. It downloads the images that are missing. " +
			"A file that cannot be deployed is not stored. The options that give access to the server need the permission `host.access` too. " +
			"When a project of Docker Compose has the name, the answer has the code `stack.exists_outside`, unless the request imports it.",
	}, func(ctx context.Context, in *struct{ Body NewStack }) (StackDetail, error) {
		return deploy(ctx, "stack.create", stacks.Request{
			Source: stacks.Source{Name: in.Body.Name, File: in.Body.File, Variables: in.Body.Variables}, New: true, Import: in.Body.Import, Pull: in.Body.Pull,
		}, false)
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.get", Method: http.MethodGet, Path: onServer + "/stacks/{name}", Tag: tagStacks, Permission: read,
		Summary: "Describes a stack.",
	}, func(ctx context.Context, in *stackInput) (StackDetail, error) {
		s, err := on(ctx).Stacks.Get(ctx, in.Name)
		if err != nil {
			return StackDetail{}, err
		}
		return stackOf(s, can(ctx, rbac.SecretsRead)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.update", Method: http.MethodPut, Path: onServer + "/stacks/{name}", Tag: tagStacks, Permission: write, Status: http.StatusAccepted,
		Timeout: time.Minute,
		Summary: "Stores another text for a stack and starts to deploy it.",
		Description: "Only the services that changed get a new container. If a new one does not work, the previous one comes back. " +
			"The services that the file does not have anymore are deleted, and the volumes stay. " +
			"To go back to the text of before, send the previous one of `stacks.source`.",
	}, func(ctx context.Context, in *struct {
		Name string `path:"name" doc:"The name of the stack."`
		Body StackUpdate
	}) (StackDetail, error) {
		return deploy(ctx, "stack.update", stacks.Request{
			Source: stacks.Source{Name: in.Name, File: in.Body.File, Variables: in.Body.Variables}, Pull: in.Body.Pull,
		}, in.Body.Recreate)
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.source", Method: http.MethodGet, Path: onServer + "/stacks/{name}/source", Tag: tagStacks, Permission: string(rbac.SecretsRead),
		Summary:     "Returns the file and the variables of a stack.",
		Description: "People write passwords in both, so it needs the permission to see the values of the environment variables.",
	}, func(ctx context.Context, in *stackInput) (StackSource, error) {
		texts, err := on(ctx).Stacks.Texts(ctx, in.Name)
		if err != nil {
			return StackSource{}, err
		}
		return StackSource{Last: *stackTextOf(&texts.Last), Deployed: stackTextOf(texts.Deployed), Previous: stackTextOf(texts.Previous)}, nil
	})

	stream(reg, deps, spec.Operation{
		ID: "stacks.progress", Method: http.MethodGet, Path: onServer + "/stacks/{name}/progress", Tag: tagStacks, Permission: read,
		Summary: "Follows the last deployment of a stack.",
		Description: "Each event has the whole state of the deployment, so a client that connects again misses nothing. " +
			"The stream ends when the deployment does. Closing it does not stop the deployment.",
	}, func(ctx context.Context, in *stackInput) (func(context.Context, func(StackDeployment) error) error, error) {
		// Fail with a normal answer when the stack does not exist.
		if err := on(ctx).Stacks.Require(ctx, in.Name); err != nil {
			return nil, err
		}
		secrets := can(ctx, rbac.SecretsRead)
		return func(ctx context.Context, send func(StackDeployment) error) error {
			return on(ctx).Stacks.Follow(ctx, in.Name, func(d stacks.Deployment) error { return send(deploymentOf(d, secrets)) })
		}, nil
	})

	for _, action := range []struct {
		name    docker.Action
		summary string
	}{
		{docker.ActionStart, "Starts the containers of a stack, in the order that they need each other."},
		{docker.ActionStop, "Stops the containers of a stack, in the opposite order."},
		{docker.ActionRestart, "Restarts the containers of a stack."},
	} {
		spec.Handle(reg, spec.Operation{
			ID: "stacks." + string(action.name), Method: http.MethodPost, Path: onServer + "/stacks/{name}/" + string(action.name),
			Tag: tagStacks, Permission: run, Timeout: stackTime, Summary: action.summary,
			Description: "It works also for a project that the panel does not have.",
		}, func(ctx context.Context, in *stackInput) (spec.None, error) {
			return spec.None{}, on(ctx).Stacks.Control(ctx, in.Name, action.name, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		})
	}

	spec.Handle(reg, spec.Operation{
		ID: "stacks.delete", Method: http.MethodDelete, Path: onServer + "/stacks/{name}", Tag: tagStacks, Permission: write,
		Timeout: stackTime,
		Summary: "Deletes a stack, with its containers and its networks.",
		Description: "Its volumes stay, with their data, unless the request says otherwise. " +
			"If a container that is not of the stack uses one of its networks, nothing is deleted, and the answer has the code `stack.resource_used`. " +
			"A stack with a container that has access to the server needs the permission `host.access` too.",
	}, func(ctx context.Context, in *struct {
		Name    string `path:"name" doc:"The name of the stack."`
		Volumes bool   `query:"volumes" doc:"Deletes also its volumes, and the data in them. Nobody can bring it back."`
	}) (spec.None, error) {
		err := on(ctx).Stacks.Remove(ctx, in.Name, in.Volumes, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "stack.delete", "stack", in.Name, "volumes", in.Volumes, "failed", err != nil)
		return spec.None{}, err
	})
}
