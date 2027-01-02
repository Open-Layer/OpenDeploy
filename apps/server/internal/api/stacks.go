package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// StackSummary is a stack in a list.
type StackSummary struct {
	Name       string           `json:"name"`
	Managed    bool             `json:"managed" doc:"Whether the panel has its file. The others are projects that Docker Compose created outside of the panel: they can be started and stopped, and edited after importing their file."`
	Self       bool             `json:"self" doc:"Whether the panel itself is in it. The panel does not change that one."`
	Containers int              `json:"containers"`
	Running    int              `json:"running" doc:"How many of them run. A service that does its work and ends does not count."`
	Unhealthy  int              `json:"unhealthy" doc:"How many of the ones that run say that they do not work."`
	State      string           `json:"state" doc:"The last deployment: \"deploying\", \"deployed\", \"failed\" or \"interrupted\", when the panel stopped before it ended. Empty for a project that the panel does not have."`
	DeployedAt *time.Time       `json:"deployedAt" doc:"The last deployment that worked. Null when none did."`
	UpdatedAt  *time.Time       `json:"updatedAt" doc:"When somebody changed it. Null for a project that the panel does not have."`
	Repository *StackRepository `json:"repository" doc:"Where its code is. Null for a stack without a repository."`
}

// StackRepository is the repository of a stack.
type StackRepository struct {
	Account   int64  `json:"account" doc:"The account of Git that enters it. Zero for a public repository, and when somebody deleted the account."`
	Kind      string `json:"kind" enum:"github,gitlab,gitea,upload" doc:"The program of its server, or \"upload\" for code that somebody uploaded. That one has no account, address, path or branch, and the commit of its releases is the hash of the code."`
	Address   string `json:"address" doc:"The one of its server."`
	Path      string `json:"path" example:"Open-Layer/OpenDeploy"`
	Branch    string `json:"branch"`
	Folder    string `json:"folder" doc:"Where the application is. Empty for the main folder."`
	File      string `json:"file" doc:"The Compose file, from that folder, that each deployment reads again. Empty when the panel has the file."`
	Builder   string `json:"builder" doc:"Who builds it: \"railpack\", \"heroku\", or an image of Buildpacks. Empty for its Dockerfile, or for \"heroku\" when it has none."`
	Automatic bool   `json:"automatic" doc:"Whether a push to the branch deploys it."`
}

// StackRepositoryChoice is where the code of a stack is: a repository, or code
// that somebody uploaded.
type StackRepositoryChoice struct {
	Account int64  `json:"account,omitempty" minimum:"0" doc:"An account of Git. Zero, or nothing, is a public repository."`
	Path    string `json:"path,omitempty" maxLength:"512" example:"Open-Layer/OpenDeploy" doc:"The path of one of the account, or the address of a public one, as https://github.com/Open-Layer/OpenDeploy. A repository needs it, and its branch."`
	Branch  string `json:"branch,omitempty" maxLength:"250"`
	Code    string `json:"code,omitempty" pattern:"^([0-9a-f]{64})?$" doc:"The hash of code that somebody uploaded, in the place of the account, the path and the branch. See code.upload and code.write."`
	Message string `json:"message,omitempty" maxLength:"200" example:"Adds the cart" doc:"What the code changes, for who sees the releases. Only with code: a commit has its own."`
	Folder  string `json:"folder,omitempty" maxLength:"255" doc:"Where the application is, when it is not in the main folder."`
	File    string `json:"file,omitempty" maxLength:"255" example:"compose.yaml" doc:"A Compose file of the repository, from that folder. Each deployment reads it again. Without it, the panel has the file."`
	Builder string `json:"builder,omitempty" maxLength:"255" doc:"Who builds it: \"railpack\" for Railpack, \"heroku\" for the Buildpacks of Heroku, or another image of Buildpacks. Without it, its Dockerfile, or \"heroku\" when it has none. With \"railpack\" or \"heroku\", the Dockerfile only counts when a Compose file of the repository, or a name in the file, asks for it."`
}

// StackRelease is a deployment of a stack with a repository.
type StackRelease struct {
	Number     int64         `json:"number"`
	State      string        `json:"state" enum:"deploying,deployed,failed,interrupted"`
	Problem    *StackProblem `json:"problem" doc:"Why it failed. Null when it did not."`
	Origin     string        `json:"origin" enum:"person,push,rollback" doc:"What started it: a person, a push to the branch, or a person who goes back to another release."`
	User       string        `json:"user" doc:"The email of who started it. Empty for a push."`
	GoesBack   int64         `json:"goesBack" doc:"The number of the release that it goes back to, or zero."`
	Branch     string        `json:"branch"`
	Commit     Commit        `json:"commit" doc:"Its hash is empty when the panel could not read the repository."`
	Images     []string      `json:"images" doc:"The images that the panel built for it. The old ones are deleted, and going back to this release builds them again."`
	StartedAt  time.Time     `json:"startedAt"`
	FinishedAt *time.Time    `json:"finishedAt" doc:"Null while it runs."`
}

// StackLog is a part of what the builds of a release write.
type StackLog struct {
	Text string `json:"text" doc:"What comes after the events of before."`
}

// StackDeploy is which commit to deploy.
type StackDeploy struct {
	Commit string `json:"commit,omitempty" pattern:"^([0-9a-f]{40}([0-9a-f]{24})?)?$" doc:"The whole hash of a commit. Without it, the last one of the branch."`
	Pull   bool   `json:"pull,omitempty" doc:"Downloads the images again, and builds again the ones of the repository."`
	StackAcceptance
}

// StackAcceptance is that somebody knows what a file does.
type StackAcceptance struct {
	AcceptAccess bool `json:"acceptAccess,omitempty" doc:"Accepts that the stack has access to the server because of a file that whoever asks did not send: the one of a repository, or the one of another release. Otherwise the answer has the code stack.needs_approval, unless it is the file that works now. For the file of a repository, the request also has to say its commit."`
}

// StackWebhook is how the server of the repository says that somebody pushed.
type StackWebhook struct {
	Enabled bool   `json:"enabled"`
	Created bool   `json:"created" doc:"Whether the panel created it in the server of the repository. Otherwise somebody has to do it there, with the address and the secret."`
	Address string `json:"address"`
	Secret  string `json:"secret"`
	Problem string `json:"problem" doc:"Why the panel could not create it, as a code of the errors. Only the answer to turning it on has it."`
	Panel   string `json:"panel" doc:"The address of the panel that an administrator chose for the webhooks. Empty when nobody did."`
}

// StackWebhookChange turns the automatic deployment on or off.
type StackWebhookChange struct {
	Enabled        bool   `json:"enabled" doc:"Turning on one that is on gives it another address and another secret."`
	Address        string `json:"address,omitempty" maxLength:"255" example:"https://panel.example.com" doc:"The address of the panel for the server of the repository. Without it, the one that an administrator chose the last time. Another one needs the permission settings.manage."`
	AnyCertificate bool   `json:"anyCertificate,omitempty" doc:"Asks that server to accept any certificate of the panel, as the one that the panel makes for itself. A notice has a signature, and no secret except in GitLab."`
}

// StackDetail describes a stack.
type StackDetail struct {
	StackSummary
	Members    []ContainerSummary `json:"members" doc:"Its containers."`
	Networks   []string           `json:"networks" doc:"The networks that it created."`
	Volumes    []string           `json:"volumes" doc:"The volumes that it created. They stay when the stack is deleted, unless the request says otherwise."`
	Release    *StackRelease      `json:"release" doc:"The release that works now. Null for a stack without a repository, and when none worked."`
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
	Release    int64         `json:"release" doc:"The number of its release. Zero for a stack without a repository, and when the panel started again since then."`
}

// StackStep is where a service is in a deployment.
type StackStep struct {
	Service string `json:"service"`
	Step    string `json:"step" enum:"waiting,pulling,building,creating,replacing,starting,checking,removing,unchanged,created,replaced,removed,failed"`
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
	File      string `json:"file,omitempty" maxLength:"262144" doc:"A Compose file. The panel says which fields it does not support. Only a stack whose file is in its repository can leave it out."`
	Variables string `json:"variables,omitempty" maxLength:"262144" doc:"As in a .env file. They take the place of ${NAME} in the file."`
	// Repository is a pointer, so a stack that has one keeps it.
	Repository *StackRepositoryChoice `json:"repository,omitempty" doc:"Where the code is, for the services with build. Without it, a stack that has a repository keeps it."`
}

// StackQuestion is what to check.
type StackQuestion struct {
	StackDraft
	Commit string `json:"commit,omitempty" pattern:"^([0-9a-f]{40}([0-9a-f]{24})?)?$" doc:"The whole hash of the commit to check. Without it, the one that the same text would deploy."`
	Latest bool   `json:"latest,omitempty" doc:"Asks about the last commit of the branch with the file and the variables that the stack has, as stacks.deploy. The ones of the request do not count."`
}

// NewStack is what a new stack needs.
type NewStack struct {
	StackDraft
	StackAcceptance
	Commit string `json:"commit,omitempty" pattern:"^([0-9a-f]{40}([0-9a-f]{24})?)?$" doc:"The whole hash of the commit to deploy. Without it, the last one of the branch."`
	Import bool   `json:"import,omitempty" doc:"Accepts that a project of Docker Compose has this name. The stack takes its containers, its networks and its volumes. The services that the file does not have are deleted."`
	Pull   bool   `json:"pull,omitempty" doc:"Downloads the images again, also the ones that the server has. Somebody else may have given their names to another image."`
	// Project goes with the name, which starts with its prefix in the interface.
	Project int64 `json:"project,omitempty" minimum:"0" doc:"The project where the stack goes. It does not change the name: start it with the prefix of the project, so that another project can have the same program."`
}

// StackUpdate is another text for a stack.
type StackUpdate struct {
	StackAcceptance
	Commit     string                 `json:"commit,omitempty" pattern:"^([0-9a-f]{40}([0-9a-f]{24})?)?$" doc:"The whole hash of the commit to deploy. Without it, the one that works now, or the last one of another repository or branch."`
	File       string                 `json:"file,omitempty" maxLength:"262144" doc:"Only a stack whose file is in its repository can leave it out."`
	Variables  string                 `json:"variables,omitempty" maxLength:"262144" doc:"All of them: the ones that are left out are gone."`
	Repository *StackRepositoryChoice `json:"repository,omitempty" doc:"Another repository, branch or folder. The last commit of the branch is deployed then. Without it, another text is deployed with the commit that works now."`
	Pull       bool                   `json:"pull,omitempty" doc:"Downloads the images again, also the ones that the server has, to use newer ones with the same name."`
	Recreate   bool                   `json:"recreate,omitempty" doc:"Makes new containers also for the services that did not change."`
}

// StackCheckService is a service of a text.
type StackCheckService struct {
	Name     string   `json:"name"`
	Image    string   `json:"image" doc:"Empty for one that the panel builds."`
	Built    bool     `json:"built" doc:"Whether the panel builds its image from the repository."`
	Replicas int      `json:"replicas" doc:"How many containers it has."`
	Ports    []uint16 `json:"ports" doc:"The TCP ports of its containers that the file names, in ports or in expose. A domain can go to one of them."`
}

// StackCheck is what deploying a text would do.
type StackCheck struct {
	Services []StackCheckService `json:"services"`
	Removed  []string            `json:"removed" doc:"The services that the stack has now, and that the deployment would delete."`
	Missing  []string            `json:"missing" doc:"The images that the server does not have. The deployment downloads them."`
	Unset    []string            `json:"unset" doc:"The variables that the file uses and that have no value. They are empty."`
	Disabled []string            `json:"disabled" doc:"The services of a profile that is not in COMPOSE_PROFILES. They are not deployed."`
	Access   []StackAccess       `json:"access" doc:"What gives the stack access to the server. Whoever does not have the permission host.access gets an error in place of this."`
	Ports    []StackPort         `json:"ports" doc:"The ports of the server that the file publishes and that a container of outside of the stack uses now. The deployment fails while it uses them."`
	Commit   *Commit             `json:"commit" doc:"The one that would be deployed. Null for a stack without a repository."`
}

// StackPort is a port of the server that somebody else uses.
type StackPort struct {
	Service   string `json:"service"`
	Port      uint16 `json:"port"`
	Protocol  string `json:"protocol" example:"tcp"`
	Container string `json:"container" doc:"The name of the container that uses it."`
}

// StackAccess is a part of a file that has access to the server.
type StackAccess struct {
	Field   string   `json:"field" doc:"As \"services.web\" or \"volumes.data\"."`
	Reasons []string `json:"reasons" doc:"The same ones that a container has in hostAccess."`
}

type stackInput struct {
	Name string `path:"name" doc:"The name of the stack."`
}

type releaseInput struct {
	Name   string `path:"name" doc:"The name of the stack."`
	Number int64  `path:"number" doc:"The number of the release."`
}

func stackRepositoryOf(r *store.StackRepository) *StackRepository {
	if r == nil {
		return nil
	}
	return &StackRepository{
		Account: r.Account, Kind: r.Kind, Address: r.Address, Path: r.Repository, Branch: r.Branch, Folder: r.Folder, File: r.File, Builder: r.Builder, Automatic: r.Hook != "",
	}
}

func (c *StackRepositoryChoice) chosen() *stacks.Repository {
	if c == nil {
		return nil
	}
	return &stacks.Repository{Account: c.Account, Path: c.Path, Branch: c.Branch, Folder: c.Folder, File: c.File, Builder: c.Builder, Code: c.Code, Message: c.Message}
}

func problemOf(problem *stacks.Problem, secrets bool) *StackProblem {
	if problem == nil {
		return nil
	}
	out := &StackProblem{Code: problem.Code, Field: problem.Field, Restored: problem.Restored}
	if secrets {
		out.Detail = problem.Detail
	}
	return out
}

func releaseOf(r store.Release, secrets bool) StackRelease {
	out := StackRelease{
		Number: r.Number, State: r.State, Problem: problemOf(stacks.ProblemOf(r.Problem), secrets), Origin: r.Origin, User: r.User, GoesBack: r.GoesBack, Branch: r.Branch,
		Commit: Commit{Hash: r.Hash, Message: r.Message, Author: r.Author, At: moment(r.CommitAt)}, Images: []string{}, StartedAt: r.StartedAt, FinishedAt: moment(r.FinishedAt),
	}
	for _, image := range r.Images {
		out.Images = append(out.Images, image.Name)
	}
	return out
}

func webhookOf(w stacks.Webhook) StackWebhook {
	return StackWebhook{Enabled: w.Enabled, Created: w.Created, Address: w.URL, Secret: w.Secret, Problem: w.Problem, Panel: w.Panel}
}

func stackSummaryOf(s stacks.Summary) StackSummary {
	return StackSummary{
		Name: s.Name, Managed: s.Managed, Self: s.Self, Containers: s.Containers, Running: s.Running, Unhealthy: s.Unhealthy,
		State: s.State, DeployedAt: moment(s.DeployedAt), UpdatedAt: moment(s.UpdatedAt),
		Repository: stackRepositoryOf(s.Repository),
	}
}

func deploymentOf(d stacks.Deployment, secrets bool) StackDeployment {
	out := StackDeployment{State: d.State, StartedAt: d.StartedAt, FinishedAt: moment(d.FinishedAt), Services: make([]StackStep, 0, len(d.Services)), Problem: problemOf(d.Problem, secrets), Release: d.Release}
	for _, p := range d.Services {
		out.Services = append(out.Services, StackStep{Service: p.Service, Step: p.Step, Current: p.Current, Total: p.Total})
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
	if s.Release != nil {
		release := releaseOf(*s.Release, secrets)
		out.Release = &release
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
		ID: "stacks.check", Method: http.MethodPost, Path: onServer + "/stacks/check", Tag: tagStacks, Permission: write, ReadOnly: true,
		Summary: "Says what deploying a file would do, and changes nothing.",
		Description: "It answers with the same errors as a deployment, for what can be known before. " +
			"A file that the panel cannot use has the code `stack.invalid_file`, and the errors name each field, as `services.web.build`.",
	}, func(ctx context.Context, in *struct{ Body StackQuestion }) (StackCheck, error) {
		check, err := on(ctx).Stacks.Check(ctx, stacks.Request{
			Source: stacks.Source{Name: in.Body.Name, File: in.Body.File, Variables: in.Body.Variables}, Repository: in.Body.Repository.chosen(),
			Commit: in.Body.Commit, Latest: in.Body.Latest,
		}, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		if err != nil {
			return StackCheck{}, err
		}
		out := StackCheck{Services: []StackCheckService{}, Access: []StackAccess{}, Ports: []StackPort{}, Removed: list(check.Removed), Missing: list(check.Missing), Unset: list(check.Unset), Disabled: list(check.Disabled)}
		for _, s := range check.Services {
			out.Services = append(out.Services, StackCheckService{Name: s.Name, Image: s.Image, Built: s.Built, Replicas: s.Replicas, Ports: list(s.Ports)})
		}
		for _, a := range check.Access {
			out.Access = append(out.Access, StackAccess{Field: a.Kind + "s." + a.Name, Reasons: a.Reasons})
		}
		for _, p := range check.Ports {
			out.Ports = append(out.Ports, StackPort{Service: p.Service, Port: p.Port, Protocol: p.Protocol, Container: p.Container})
		}
		if check.Commit.Hash != "" {
			commit := commitOf(check.Commit)
			out.Commit = &commit
		}
		return out, nil
	})

	// begun writes who started a deployment, and returns the stack.
	begun := func(ctx context.Context, event, name string, start func(by string, options docker.ChangeOptions) error, attrs ...any) (StackDetail, error) {
		note(ctx, "stack", name)
		// Whoever cannot see the values would write over what they do not
		// know.
		if !can(ctx, rbac.SecretsRead) {
			return StackDetail{}, spec.Forbidden("auth.forbidden", "deploying a stack needs the permission secrets.read")
		}
		err := start(auth.PrincipalFrom(ctx).Email, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, event, append([]any{"stack", name, "failed", err != nil}, attrs...)...)
		if err != nil {
			return StackDetail{}, err
		}
		s, err := on(ctx).Stacks.Get(ctx, name)
		return stackOf(s, true), err
	}
	// deploy starts to deploy a text.
	deploy := func(ctx context.Context, event string, request stacks.Request, recreate bool) (StackDetail, error) {
		return begun(ctx, event, request.Name, func(by string, options docker.ChangeOptions) error {
			request.By, options.Recreate = by, recreate
			return on(ctx).Stacks.Deploy(ctx, request, options)
		}, "import", request.Import)
	}

	spec.Handle(reg, spec.Operation{
		ID: "stacks.create", Method: http.MethodPost, Path: onServer + "/stacks", Tag: tagStacks, Permission: write, Status: http.StatusAccepted,
		Timeout: time.Minute,
		Summary: "Stores a new stack and starts to deploy it.",
		Description: "The answer comes when the deployment starts: `stacks.progress` says how it goes. It downloads the images that are missing. " +
			"A file that cannot be deployed is not stored. The options that give access to the server need the permission `host.access` too. " +
			"When a project of Docker Compose has the name, the answer has the code `stack.exists_outside`, unless the request imports it.",
	}, func(ctx context.Context, in *struct{ Body NewStack }) (StackDetail, error) {
		if err := deps.forProject(ctx, in.Body.Project); err != nil {
			return StackDetail{}, err
		}
		out, err := deploy(ctx, "stack.create", stacks.Request{
			Source: stacks.Source{Name: in.Body.Name, File: in.Body.File, Variables: in.Body.Variables}, New: true, Import: in.Body.Import, Pull: in.Body.Pull,
			Repository: in.Body.Repository.chosen(), Commit: in.Body.Commit, Accept: in.Body.AcceptAccess,
		}, false)
		if err == nil {
			deps.putNew(ctx, in.Body.Project, store.ProjectStack, in.Body.Name)
		}
		return out, err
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
			Source: stacks.Source{Name: in.Name, File: in.Body.File, Variables: in.Body.Variables}, Pull: in.Body.Pull, Repository: in.Body.Repository.chosen(),
			Commit: in.Body.Commit, Accept: in.Body.AcceptAccess,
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

	spec.Handle(reg, spec.Operation{
		ID: "stacks.deploy", Method: http.MethodPost, Path: onServer + "/stacks/{name}/deploy", Tag: tagStacks, Permission: write, Status: http.StatusAccepted,
		Timeout: time.Minute,
		Summary: "Deploys the last commit of the repository of a stack, or another one.",
		Description: "It keeps the file and the variables that the stack has. An image that was already built from the same commit is used again. " +
			"A stack without a repository has the code `stack.no_repository`. " +
			"When the file of that commit gives the stack access to the server, and it is not the one that works now, the answer has the code `stack.needs_approval`, " +
			"and its fields say why: `stacks.check` says the commit, to accept it.",
	}, func(ctx context.Context, in *struct {
		Name string `path:"name" doc:"The name of the stack."`
		Body StackDeploy
	}) (StackDetail, error) {
		return begun(ctx, "stack.deploy", in.Name, func(by string, options docker.ChangeOptions) error {
			return on(ctx).Stacks.Update(ctx, stacks.Request{Source: stacks.Source{Name: in.Name}, By: by, Commit: in.Body.Commit, Pull: in.Body.Pull, Accept: in.Body.AcceptAccess}, options)
		})
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.renew", Method: http.MethodPost, Path: onServer + "/stacks/{name}/renew", Tag: tagStacks, Permission: write, Status: http.StatusAccepted,
		Timeout: time.Minute,
		Summary: "Deploys again what a stack has, with the newest images.",
		Description: "It downloads the images again, and changes the services whose image is another one now. The file, the variables and the commit are the ones that work now. " +
			"The images that the panel builds are built again, on the newest ones that they start from.",
	}, func(ctx context.Context, in *stackInput) (StackDetail, error) {
		return begun(ctx, "stack.renew", in.Name, func(by string, options docker.ChangeOptions) error {
			return on(ctx).Stacks.Renew(ctx, in.Name, by, options)
		})
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.cancel", Method: http.MethodPost, Path: onServer + "/stacks/{name}/cancel", Tag: tagStacks, Permission: write,
		Summary:     "Stops the deployment that is running.",
		Description: "What it was changing goes back to how it was. The answer comes before that: `stacks.progress` says when it ends.",
	}, func(ctx context.Context, in *stackInput) (spec.None, error) {
		note(ctx, "stack", in.Name)
		err := on(ctx).Stacks.Stop(ctx, in.Name)
		if err == nil {
			deps.audit(ctx, "stack.cancel", "stack", in.Name)
		}
		return spec.None{}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.releases", Method: http.MethodGet, Path: onServer + "/stacks/{name}/releases", Tag: tagStacks, Permission: read,
		Summary:     "Lists the last deployments of a stack with a repository.",
		Description: "The last one comes first. The panel keeps twenty, and the one that works.",
	}, func(ctx context.Context, in *stackInput) ([]StackRelease, error) {
		found, err := on(ctx).Stacks.Releases(ctx, in.Name)
		if err != nil {
			return nil, err
		}
		secrets, out := can(ctx, rbac.SecretsRead), make([]StackRelease, 0, len(found))
		for _, r := range found {
			out = append(out, releaseOf(r, secrets))
		}
		return out, nil
	})

	stream(reg, deps, spec.Operation{
		ID: "stacks.log", Method: http.MethodGet, Path: onServer + "/stacks/{name}/releases/{number}/log", Tag: tagStacks, Permission: string(rbac.SecretsRead),
		Summary: "Follows what the builds of a release write.",
		Description: "The first event has what they wrote until now, and the next ones what comes after. The stream ends when the release does. " +
			"The panel keeps the last 512 KB. A build can write a password, so it needs the permission to see the values of the environment variables.",
	}, func(ctx context.Context, in *releaseInput) (func(context.Context, func(StackLog) error) error, error) {
		// Fail with a normal answer when the release does not exist.
		if err := on(ctx).Stacks.RequireRelease(ctx, in.Name, in.Number); err != nil {
			return nil, err
		}
		return func(ctx context.Context, send func(StackLog) error) error {
			return on(ctx).Stacks.FollowLog(ctx, in.Name, in.Number, func(text string) error { return send(StackLog{Text: text}) })
		}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.rollback", Method: http.MethodPost, Path: onServer + "/stacks/{name}/releases/{number}/rollback", Tag: tagStacks, Permission: write, Status: http.StatusAccepted,
		Timeout: time.Minute,
		Summary: "Goes back to a release.",
		Description: "It is another release, with the file, the variables, the commit and the images of that one. " +
			"An image that is not there anymore is built again. The data of the volumes does not go back. " +
			"When the file of that release gives the stack access to the server, and it is not the one that works now, the answer has the code `stack.needs_approval`, and its fields say why.",
	}, func(ctx context.Context, in *struct {
		Name   string `path:"name" doc:"The name of the stack."`
		Number int64  `path:"number" doc:"The number of the release."`
		Body   *StackAcceptance
	}) (StackDetail, error) {
		return begun(ctx, "stack.rollback", in.Name, func(by string, options docker.ChangeOptions) error {
			return on(ctx).Stacks.Return(ctx, in.Name, in.Number, by, in.Body != nil && in.Body.AcceptAccess, options)
		}, "release", in.Number)
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.webhook", Method: http.MethodGet, Path: onServer + "/stacks/{name}/webhook", Tag: tagStacks, Permission: string(rbac.SecretsRead),
		Summary: "Returns the webhook that deploys a stack after a push.",
	}, func(ctx context.Context, in *stackInput) (StackWebhook, error) {
		found, err := on(ctx).Stacks.Webhook(ctx, in.Name)
		return webhookOf(found), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "stacks.setWebhook", Method: http.MethodPut, Path: onServer + "/stacks/{name}/webhook", Tag: tagStacks, Permission: write, Timeout: gitTime,
		Summary: "Turns on or off that a push deploys a stack.",
		Description: "The panel creates the webhook in the server of the repository, if the token of the account can do it. " +
			"Otherwise the answer says why, and has the address and the secret to write there. " +
			"An automatic deployment never gives access to the server, also when somebody deployed the stack with it. " +
			"Without an address of the panel, the answer has the code `webhook.no_address`.",
	}, func(ctx context.Context, in *struct {
		Name string `path:"name" doc:"The name of the stack."`
		Body StackWebhookChange
	}) (StackWebhook, error) {
		note(ctx, "stack", in.Name)
		if !can(ctx, rbac.SecretsRead) {
			return StackWebhook{}, spec.Forbidden("auth.forbidden", "the webhook of a stack needs the permission secrets.read")
		}
		changed, err := on(ctx).Stacks.SetWebhook(ctx, in.Name, stacks.WebhookChange{
			On: in.Body.Enabled, Address: in.Body.Address, AnyCertificate: in.Body.AnyCertificate, Chooses: can(ctx, rbac.SettingsManage),
		})
		deps.audit(ctx, "stack.webhook", "stack", in.Name, "enabled", in.Body.Enabled, "failed", err != nil)
		return webhookOf(changed), err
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
			note(ctx, "stack", in.Name)
			return spec.None{}, on(ctx).Stacks.Control(ctx, in.Name, action.name, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		})
	}

	spec.Handle(reg, spec.Operation{
		ID: "stacks.delete", Method: http.MethodDelete, Path: onServer + "/stacks/{name}", Tag: tagStacks, Permission: write,
		Timeout: stackTime,
		Summary: "Deletes a stack, with its containers and its networks.",
		Description: "Its volumes stay, with their data, unless the request says otherwise. Its domains are deleted. " +
			"If a container that is not of the stack uses one of its networks, nothing is deleted, and the answer has the code `stack.resource_used`. " +
			"A stack with a container that has access to the server needs the permission `host.access` too.",
	}, func(ctx context.Context, in *struct {
		Name    string `path:"name" doc:"The name of the stack."`
		Volumes bool   `query:"volumes" doc:"Deletes also its volumes, and the data in them. Nobody can bring it back."`
	}) (spec.None, error) {
		err := on(ctx).Stacks.Remove(ctx, in.Name, in.Volumes, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "stack.delete", "stack", in.Name, "volumes", in.Volumes, "failed", err != nil)
		if err != nil {
			return spec.None{}, err
		}
		// Another stack with the name does not get its domains.
		domains, err := on(ctx).Proxy.ForgetStack(context.WithoutCancel(ctx), in.Name)
		if domains > 0 {
			deps.audit(ctx, "domain.delete", "stack", in.Name, "domains", domains)
		}
		return spec.None{}, errors.Join(err, deps.Projects.ForgetInProjects(context.WithoutCancel(ctx), on(ctx).ID, store.ProjectStack, in.Name))
	})
}
