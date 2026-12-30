package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
)

// GitAccount is how the panel enters a server of repositories.
type GitAccount struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind" enum:"github,gitlab,gitea"`
	Address    string    `json:"address" example:"https://github.com"`
	Login      string    `json:"login" doc:"Whose the token is. Empty for an account without one, which only sees what is public. The API never returns the token."`
	Unreadable bool      `json:"unreadable" doc:"Whether the panel cannot read the stored token, as after losing its key. Then it has to be written again."`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// NewGitAccount is what a new account needs.
type NewGitAccount struct {
	Name    string `json:"name" minLength:"1" maxLength:"64" example:"GitHub"`
	Kind    string `json:"kind" enum:"github,gitlab,gitea" doc:"Forgejo is the same as Gitea."`
	Address string `json:"address,omitempty" maxLength:"255" example:"https://git.example.com" doc:"Without it, the public server of the kind: github.com, gitlab.com or codeberg.org."`
	Token   string `json:"token,omitempty" maxLength:"4096" format:"password" doc:"An access token of the server. One that can only read the repositories is enough. With the permission over the webhooks, the panel creates them by itself."`
}

// GitAccountUpdate changes an account. A field that is left out stays as it is.
type GitAccountUpdate struct {
	Name  *string `json:"name,omitempty" minLength:"1" maxLength:"64"`
	Token *string `json:"token,omitempty" minLength:"1" maxLength:"4096" format:"password"`
}

// GitAccountChoice is an account to choose a repository from.
type GitAccountChoice struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind" enum:"github,gitlab,gitea"`
	Address string `json:"address"`
}

// Repository is a repository that an account reaches.
type Repository struct {
	Path        string     `json:"path" example:"Open-Layer/OpenDeploy"`
	Description string     `json:"description" doc:"It can be empty."`
	Private     bool       `json:"private"`
	Branch      string     `json:"branch" doc:"The main one. Empty for a repository without a commit."`
	Archived    bool       `json:"archived" doc:"Whether nobody can push to it anymore."`
	ChangedAt   *time.Time `json:"changedAt"`
}

// Commit is a commit of a repository.
type Commit struct {
	Hash    string     `json:"hash"`
	Message string     `json:"message" doc:"Its first line."`
	Author  string     `json:"author"`
	At      *time.Time `json:"at"`
}

// RepositoryQuestion is a repository to look at.
type RepositoryQuestion struct {
	Account    int64  `json:"account,omitempty" minimum:"0" doc:"An account of Git. Zero, or nothing, is a public repository."`
	Repository string `json:"repository" minLength:"1" maxLength:"512" example:"Open-Layer/OpenDeploy" doc:"The path of one of the account, or the address of a public one, as https://github.com/Open-Layer/OpenDeploy."`
	Branch     string `json:"branch,omitempty" maxLength:"250" doc:"Without it, the main one."`
	Folder     string `json:"folder,omitempty" maxLength:"255" doc:"Where the application is, when it is not in the main folder."`
}

// RepositoryLook is what a repository has.
type RepositoryLook struct {
	Repository string   `json:"repository" doc:"Its path."`
	Kind       string   `json:"kind" enum:"github,gitlab,gitea"`
	Address    string   `json:"address" doc:"The one of its server."`
	Branch     string   `json:"branch"`
	Commit     Commit   `json:"commit" doc:"The last one of the branch."`
	Folders    []string `json:"folders" doc:"The ones that are inside of the folder."`
	Compose    string   `json:"compose" doc:"The name of its Compose file. Empty when it has none."`
	Dockerfile bool     `json:"dockerfile"`
	Ports      []int    `json:"ports" doc:"The ones that its Dockerfile exposes."`
	Language   string   `json:"language" enum:",go,python,ruby,php,java,scala,node,dotnet" doc:"What the application is written in, by its files. Empty when the panel does not recognize it."`
	Builders   []string `json:"builders" doc:"The ones that can build it without a Dockerfile, by the names of its files, with the best one first: railpack and heroku. They are for the builder of the repository of a stack. Empty when the panel recognizes nothing."`
}

type gitAccountInput struct {
	ID int64 `path:"id" doc:"The identifier of the account."`
}

type hookInput struct {
	Key string `path:"key" doc:"The random part of the address of the webhook."`
}

func gitAccountOf(a repositories.Account) GitAccount {
	return GitAccount{
		ID: a.ID, Name: a.Name, Kind: string(a.Kind), Address: a.Address, Login: a.Login, Unreadable: a.Unreadable,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func commitOf(c git.Commit) Commit {
	return Commit{Hash: c.Hash, Message: c.Message, Author: c.Author, At: moment(c.At)}
}

// gitTime is how long an operation that asks a server of repositories can
// take. Listing them needs several requests.
const gitTime = time.Minute

// maxNotice is how much a webhook can send. GitHub does not send more than
// 25 MB, and a push of that size is not one that somebody makes by hand. The
// panel only needs its first fields, and still has to read all of it to check
// the signature.
const maxNotice = 5 << 20

func registerGit(reg *spec.Registry, deps Dependencies) {
	manage, write := string(rbac.GitManage), string(rbac.ResourcesWrite)

	spec.Handle(reg, spec.Operation{
		ID: "gitAccounts.list", Method: http.MethodGet, Path: "/git/accounts", Tag: tagGit, Permission: manage,
		Summary: "Lists the accounts of Git.",
	}, func(ctx context.Context, _ *struct{}) ([]GitAccount, error) {
		stored, err := deps.Repositories.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]GitAccount, 0, len(stored))
		for _, a := range stored {
			out = append(out, gitAccountOf(a))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "gitAccounts.create", Method: http.MethodPost, Path: "/git/accounts", Tag: tagGit, Permission: manage, Status: http.StatusCreated, Timeout: gitTime,
		Summary: "Adds an account of Git.",
		Description: "The panel tries the token first, and stores it encrypted. " +
			"From then on, whoever can deploy on a server can choose any of the repositories that the token reaches.",
	}, func(ctx context.Context, in *struct{ Body NewGitAccount }) (GitAccount, error) {
		note(ctx, "account", in.Body.Name)
		a, err := deps.Repositories.Create(ctx, repositories.New{Name: in.Body.Name, Kind: git.Kind(in.Body.Kind), Address: in.Body.Address, Token: in.Body.Token})
		if err != nil {
			return GitAccount{}, err
		}
		deps.audit(ctx, "git.create", "account", a.Name, "address", a.Address, "token", a.Login != "")
		return gitAccountOf(a), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "gitAccounts.update", Method: http.MethodPatch, Path: "/git/accounts/{id}", Tag: tagGit, Permission: manage, Timeout: gitTime,
		Summary:     "Changes the name or the token of an account of Git.",
		Description: "The panel tries the new token first. The server of an account does not change: another one is another account.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the account."`
		Body GitAccountUpdate
	}) (GitAccount, error) {
		a, err := deps.Repositories.Update(ctx, in.ID, repositories.Change{Name: in.Body.Name, Token: in.Body.Token})
		if err != nil {
			return GitAccount{}, err
		}
		deps.audit(ctx, "git.update", "account", a.Name, "address", a.Address, "token", in.Body.Token != nil)
		return gitAccountOf(a), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "gitAccounts.delete", Method: http.MethodDelete, Path: "/git/accounts/{id}", Tag: tagGit, Permission: manage,
		Summary: "Deletes an account of Git and its token.",
		Description: "The stacks that use it keep running. To deploy them again, somebody has to choose another account for them. " +
			"The token still works in its server until somebody deletes it there.",
	}, func(ctx context.Context, in *gitAccountInput) (spec.None, error) {
		a, err := deps.Repositories.Delete(ctx, in.ID)
		if err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "git.delete", "account", a.Name, "address", a.Address)
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "repositories.accounts", Method: http.MethodGet, Path: onServer + "/repositories/accounts", Tag: tagGit, Permission: write,
		Summary: "Lists the accounts that a stack of this server can use.",
	}, func(ctx context.Context, _ *struct{}) ([]GitAccountChoice, error) {
		stored, err := deps.Repositories.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]GitAccountChoice, 0, len(stored))
		for _, a := range stored {
			out = append(out, GitAccountChoice{ID: a.ID, Name: a.Name, Kind: string(a.Kind), Address: a.Address})
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "repositories.list", Method: http.MethodGet, Path: onServer + "/repositories", Tag: tagGit, Permission: write, Timeout: gitTime,
		Summary:     "Lists the repositories that an account reaches.",
		Description: "The ones that changed last come first. For an account with many, only the first ones: the others can be written.",
	}, func(ctx context.Context, in *struct {
		Account int64 `query:"account" required:"true" minimum:"1" doc:"The identifier of the account."`
	}) ([]Repository, error) {
		found, err := deps.Repositories.Repositories(ctx, in.Account)
		if err != nil {
			return nil, err
		}
		out := make([]Repository, 0, len(found))
		for _, r := range found {
			out = append(out, Repository{Path: r.Path, Description: r.Description, Private: r.Private, Archived: r.Archived, Branch: r.Branch, ChangedAt: moment(r.ChangedAt)})
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "repositories.branches", Method: http.MethodGet, Path: onServer + "/repositories/branches", Tag: tagGit, Permission: write, Timeout: gitTime,
		Summary: "Lists the branches of a repository.",
	}, func(ctx context.Context, in *struct {
		Account    int64  `query:"account" minimum:"0" doc:"An account of Git. Zero, or nothing, is a public repository."`
		Repository string `query:"repository" required:"true" maxLength:"512" doc:"The path of one of the account, or the address of a public one."`
	}) ([]string, error) {
		return deps.Repositories.Branches(ctx, in.Account, in.Repository)
	})

	spec.Handle(reg, spec.Operation{
		ID: "repositories.inspect", Method: http.MethodPost, Path: onServer + "/repositories/inspect", Tag: tagGit, Permission: write, Timeout: gitTime, ReadOnly: true,
		Summary: "Says what a repository has, to deploy it.",
		Description: "It looks for a Compose file, for a Dockerfile and the ports that it exposes, and for the files that say how the application is written. " +
			"It changes nothing.",
	}, func(ctx context.Context, in *struct{ Body RepositoryQuestion }) (RepositoryLook, error) {
		look, err := deps.Repositories.Inspect(ctx, in.Body.Account, in.Body.Repository, in.Body.Branch, in.Body.Folder)
		if err != nil {
			return RepositoryLook{}, err
		}
		return RepositoryLook{
			Repository: look.Path, Kind: string(look.Kind), Address: look.Address, Branch: look.Branch, Commit: commitOf(look.Commit), Folders: list(look.Folders),
			Compose: look.Compose, Dockerfile: look.Dockerfile, Ports: append([]int{}, look.Ports...), Language: look.Language, Builders: append([]string{}, look.Builders...),
		}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "webhooks.receive", Method: http.MethodPost, Path: "/hooks/git/{key}", Tag: tagGit, Permission: spec.Public, Status: http.StatusAccepted,
		Summary: "Receives from a server of repositories that somebody pushed to a branch.",
		Description: "The body is the one that GitHub, GitLab or Gitea send for a push, as JSON. It needs the signature of the secret of the webhook, or the secret itself for GitLab. " +
			"The panel looks for the last commit by itself, and deploys the stack if it does not have it.",
	}, func(ctx context.Context, in *hookInput) (spec.None, error) {
		request := spec.Request(ctx)
		notice, err := deps.Repositories.Read(ctx, in.Key, request.Header, http.MaxBytesReader(nil, request.Body, maxNotice))
		if err != nil {
			return spec.None{}, err
		}
		if notice.Stack == "" {
			// It is about another branch.
			audit.From(ctx).Skip()
			return spec.None{}, nil
		}
		if server, found := deps.Servers.Get(notice.Server); found {
			audit.From(ctx).On(server.ID, server.View().Name)
			note(ctx, "stack", notice.Stack, "commit", notice.Hash)
			deps.Log.Info("somebody pushed to the branch of a stack", "server", notice.Server, "stack", notice.Stack, "commit", notice.Hash)
			server.Stacks.Pushed(notice.Stack, notice.Hash)
		}
		return spec.None{}, nil
	})
}
