package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/catalog"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/compose"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// TemplateText is a text in the languages of the panel.
type TemplateText struct {
	EN string `json:"en"`
	ES string `json:"es" doc:"The same as the other one when the template has only one."`
}

// TemplateSummary is a template in a list.
type TemplateSummary struct {
	ID          string       `json:"id" doc:"A name for the templates of the project, as \"wordpress\", and a number for the custom ones."`
	Name        string       `json:"name"`
	Description TemplateText `json:"description" doc:"Its texts can be empty."`
	Category    string       `json:"category" enum:"database,web,data,tools,other"`
	Website     string       `json:"website" doc:"The one of the application. It can be empty."`
	Custom      bool         `json:"custom" doc:"Whether somebody wrote it in this panel. The others come with the panel, and cannot change."`
	UpdatedAt   *time.Time   `json:"updatedAt" doc:"When somebody changed it. Null for a template of the project."`
}

// TemplateQuestion is a variable of the file of a template.
type TemplateQuestion struct {
	Name     string       `json:"name" doc:"The name of the variable."`
	Label    TemplateText `json:"label" doc:"Its texts are empty when the template does not have them."`
	Help     TemplateText `json:"help" doc:"Its texts can be empty."`
	Type     string       `json:"type" enum:"text,number,port,password,boolean,address,choice"`
	Default  string       `json:"default" doc:"What the file uses without an answer. It can be empty."`
	Required bool         `json:"required" doc:"Whether the file cannot be deployed without an answer."`
	Generate int          `json:"generate" doc:"The length of the password that the client has to make. Zero when the person writes it."`
	Choices  []string     `json:"choices" doc:"The answers of a question of the type \"choice\"."`
	Opens    string       `json:"opens" doc:"\"http\" or \"https\" when a browser can open the port. Empty when it cannot."`
}

// TemplateDetail is a template with its file.
type TemplateDetail struct {
	TemplateSummary
	File      string             `json:"file" doc:"A Compose file."`
	Questions []TemplateQuestion `json:"questions" doc:"The variables of the file, in the order that the template says."`
	After     TemplateText       `json:"after" doc:"What to do once it is installed. Its texts can be empty."`
}

// TemplateDraft is what a custom template needs.
type TemplateDraft struct {
	Name string `json:"name,omitempty" maxLength:"64" doc:"Without it, the template has the title that its file says."`
	File string `json:"file" minLength:"1" maxLength:"262144" doc:"A Compose file. Its field x-opendeploy describes the application and its questions, and can be left out."`
}

type templateInput struct {
	ID string `path:"id" doc:"The identifier of the template."`
}

func templateTextOf(t compose.Text) TemplateText { return TemplateText{EN: t.EN, ES: t.ES} }

func templateSummaryOf(t catalog.Template) TemplateSummary {
	return TemplateSummary{
		ID: t.ID, Name: t.Name, Description: templateTextOf(t.About.Description), Category: t.About.Category,
		Website: t.About.Website, Custom: t.Custom, UpdatedAt: moment(t.UpdatedAt),
	}
}

func templateOf(t catalog.Template) TemplateDetail {
	out := TemplateDetail{TemplateSummary: templateSummaryOf(t), File: t.File, Questions: []TemplateQuestion{}, After: templateTextOf(t.About.After)}
	for _, q := range t.About.Questions {
		out.Questions = append(out.Questions, TemplateQuestion{
			Name: q.Name, Label: templateTextOf(q.Label), Help: templateTextOf(q.Help), Type: q.Type, Default: q.Default,
			Required: q.Required, Generate: q.Generate, Choices: list(q.Choices), Opens: q.Opens,
		})
	}
	return out
}

func registerTemplates(reg *spec.Registry, deps Dependencies) {
	manage := string(rbac.TemplatesManage)

	spec.Handle(reg, spec.Operation{
		ID: "templates.list", Method: http.MethodGet, Path: "/templates", Tag: tagTemplates, Permission: string(rbac.ResourcesRead),
		Summary: "Lists the templates of the project and the custom ones.",
	}, func(ctx context.Context, _ *struct{}) ([]TemplateSummary, error) {
		found, err := deps.Catalog.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]TemplateSummary, 0, len(found))
		for _, t := range found {
			out = append(out, templateSummaryOf(t))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "templates.get", Method: http.MethodGet, Path: "/templates/{id}", Tag: tagTemplates, Permission: string(rbac.SecretsRead),
		Summary: "Returns a template with its file and its questions.",
		Description: "To install it, create a stack with this file, and the answers as its variables. " +
			"People can write passwords in the file of a custom template, so it needs the permission to see the values of the environment variables.",
	}, func(ctx context.Context, in *templateInput) (TemplateDetail, error) {
		t, err := deps.Catalog.Get(ctx, in.ID)
		if err != nil {
			return TemplateDetail{}, err
		}
		return templateOf(t), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "templates.create", Method: http.MethodPost, Path: "/templates", Tag: tagTemplates, Permission: manage, Status: http.StatusCreated,
		Summary: "Adds a custom template.",
		Description: "A file that the panel cannot use has the code `stack.invalid_file`, as in a stack, and the errors name each field. " +
			"What depends on the answers is only known when somebody installs it.",
	}, func(ctx context.Context, in *struct{ Body TemplateDraft }) (TemplateDetail, error) {
		note(ctx, "template", in.Body.Name)
		t, err := deps.Catalog.Create(ctx, in.Body.Name, in.Body.File)
		if err != nil {
			return TemplateDetail{}, err
		}
		deps.audit(ctx, "template.create", "template", t.Name)
		return templateOf(t), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "templates.update", Method: http.MethodPut, Path: "/templates/{id}", Tag: tagTemplates, Permission: manage,
		Summary:     "Changes a custom template.",
		Description: "The stacks that were installed from it stay as they are. The templates of the project cannot change: the answer has the code `template.read_only`.",
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" doc:"The identifier of the template."`
		Body TemplateDraft
	}) (TemplateDetail, error) {
		note(ctx, "template", in.Body.Name)
		t, err := deps.Catalog.Update(ctx, in.ID, in.Body.Name, in.Body.File)
		if err != nil {
			return TemplateDetail{}, err
		}
		deps.audit(ctx, "template.update", "template", t.Name)
		return templateOf(t), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "templates.delete", Method: http.MethodDelete, Path: "/templates/{id}", Tag: tagTemplates, Permission: manage,
		Summary:     "Deletes a custom template.",
		Description: "The stacks that were installed from it stay as they are.",
	}, func(ctx context.Context, in *templateInput) (spec.None, error) {
		t, err := deps.Catalog.Delete(ctx, in.ID)
		if err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "template.delete", "template", t.Name)
		return spec.None{}, nil
	})
}
