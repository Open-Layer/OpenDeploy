package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/compose"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func newService(t *testing.T) *Service {
	t.Helper()
	db, err := store.Open(context.Background(), t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s, err := New(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// answers fills the questions of a template as the page of the installation
// does.
func answers(questions []compose.Question) string {
	var out strings.Builder
	for _, q := range questions {
		value := q.Default
		if q.Generate > 0 {
			value = strings.Repeat("a", q.Generate)
		}
		if value != "" {
			out.WriteString(q.Name + "=" + value + "\n")
		}
	}
	return out.String()
}

// version is the tag of an image that does not change to another application
// by itself.
var version = regexp.MustCompile(`^[a-z0-9./-]+:v?\d+(\.\d+)*(\.x)?$`)

// The rules of docs/adr/0010-application-catalog.md for the templates of the
// project.
func TestTheTemplatesOfTheProject(t *testing.T) {
	templates := newService(t).project
	var ids []string
	for _, template := range templates {
		ids = append(ids, template.ID)
	}
	want := []string{"adminer", "gitea", "grafana", "mariadb", "metabase", "postgresql", "umami", "uptime-kuma", "valkey", "wordpress"}
	if !slices.Equal(ids, want) {
		t.Errorf("the templates are %v, want %v", ids, want)
	}

	for _, template := range templates {
		t.Run(template.ID, func(t *testing.T) {
			about := template.About
			if about.Title == "" || about.Category == compose.CategoryOther || !strings.HasPrefix(about.Website, "https://") {
				t.Errorf("it does not say what it is: %+v", about)
			}
			texts := map[string]compose.Text{"description": about.Description, "after": about.After}
			database := about.Category == compose.CategoryDatabase
			pages := 0
			for _, q := range about.Questions {
				texts["label of "+q.Name] = q.Label
				if q.Help != (compose.Text{}) {
					texts["help of "+q.Name] = q.Help
				}
				// Installing it is one click.
				if q.Required && q.Generate == 0 {
					t.Errorf("%s has no answer", q.Name)
				}
				if q.Generate > 0 && q.Default != "" {
					t.Errorf("%s is a password that everybody knows", q.Name)
				}
				if want := map[bool]string{true: "127.0.0.1", false: "0.0.0.0"}[database]; q.Type == compose.TypeAddress && q.Default != want {
					t.Errorf("%s is %s, want %s", q.Name, q.Default, want)
				}
				if q.Opens != "" {
					pages++
				}
			}
			if database == (pages > 0) {
				t.Errorf("it has %d pages", pages)
			}
			for name, text := range texts {
				if text.EN == "" || text.EN == text.ES {
					t.Errorf("its %s is not in the two languages: %+v", name, text)
				}
			}

			stack, err := compose.Load(context.Background(), compose.Source{Name: "app", File: template.File, Variables: answers(about.Questions)})
			if err != nil {
				t.Fatalf("it cannot be installed with its defaults: %v", err)
			}
			// An operator can install it. The test with a real Docker checks it again.
			if _, err := (&dockertest.Fake{}).CheckStack(context.Background(), stack.Spec, docker.ChangeOptions{}); err != nil {
				t.Errorf("it needs an administrator: %v", err)
			}
			if len(stack.Unset) > 0 || len(stack.Disabled) > 0 {
				t.Errorf("it leaves %v without a value and %v without use", stack.Unset, stack.Disabled)
			}
			for _, service := range stack.Spec.Services {
				if !version.MatchString(service.Container.Image) {
					t.Errorf("the image %s has no version", service.Container.Image)
				}
				if service.Container.RestartPolicy != "unless-stopped" {
					t.Errorf("the service %s does not come back after a restart of the server", service.Name)
				}
				for _, port := range service.Container.Ports {
					if port.HostIP == "" {
						t.Errorf("nobody can choose who reaches the port %d", port.HostPort)
					}
				}
			}
		})
	}
}

// The example of the guide is a template that somebody can paste.
func TestTheExampleOfTheGuide(t *testing.T) {
	guide, err := os.ReadFile("../../../../docs/catalog.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, _ := strings.Cut(string(guide), "```yaml\n")
	example, _, _ = strings.Cut(example, "```")
	made, err := newService(t).Create(context.Background(), "", example)
	if err != nil || made.Name != "My site" || len(made.About.Questions) != 4 {
		t.Errorf("%+v, %v", made, err)
	}
}

const file = "services: {web: {image: 'nginx:${TAG:-1}'}}\n"

func codeOf(err error) string {
	var problem *spec.Error
	if !errors.As(err, &problem) {
		return ""
	}
	out := problem.Code
	for _, field := range problem.Fields {
		out += " " + field.Field + ":" + field.Code
	}
	return out
}

func TestCustomTemplates(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	project := len(s.project)

	titled, err := s.Create(ctx, " ", file+"x-opendeploy: {title: My site, category: web, description: Mine.}\n")
	if err != nil || titled.Name != "My site" || !titled.Custom || titled.UpdatedAt.IsZero() || titled.About.Description.ES != "Mine." || len(titled.About.Questions) != 1 {
		t.Fatalf("created %+v, %v", titled, err)
	}
	plain, err := s.Create(ctx, " Plain ", file)
	if err != nil || plain.Name != "Plain" || plain.About.Category != compose.CategoryOther {
		t.Fatalf("created %+v, %v", plain, err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != project+2 || list[0].Name != "Adminer" || !slices.IsSortedFunc(list, func(a, b Template) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }) {
		t.Errorf("the list is %+v, %v", list, err)
	}

	for name, c := range map[string]struct {
		run  func() (Template, error)
		want string
	}{
		"no name":                 {func() (Template, error) { return s.Create(ctx, "", file) }, "request.invalid name:required"},
		"a name of another":       {func() (Template, error) { return s.Create(ctx, "plain", file) }, "template.name_taken"},
		"a change to that name":   {func() (Template, error) { return s.Update(ctx, titled.ID, "PLAIN", file) }, "template.name_taken"},
		"a mistake":               {func() (Template, error) { return s.Create(ctx, "x", "services: {web: {image: a, build: .}}") }, "stack.invalid_file services.web.build:unsupported"},
		"a mistake in the block":  {func() (Template, error) { return s.Update(ctx, plain.ID, "x", file+"x-opendeploy: {logo: a}") }, "stack.invalid_file x-opendeploy.logo:unknown_field"},
		"one of the project":      {func() (Template, error) { return s.Update(ctx, "wordpress", "x", file) }, "template.read_only"},
		"delete a project one":    {func() (Template, error) { return s.Delete(ctx, "wordpress") }, "template.read_only"},
		"one that does not exist": {func() (Template, error) { return s.Get(ctx, "999") }, "template.not_found"},
		"a path":                  {func() (Template, error) { return s.Get(ctx, "../wordpress") }, "template.not_found"},
		"update nothing":          {func() (Template, error) { return s.Update(ctx, "999", "x", file) }, "template.not_found"},
		"delete nothing":          {func() (Template, error) { return s.Delete(ctx, "999") }, "template.not_found"},
	} {
		if _, err := c.run(); codeOf(err) != c.want {
			t.Errorf("%s: %q, want %q (%v)", name, codeOf(err), c.want, err)
		}
	}

	changed, err := s.Update(ctx, plain.ID, "Other", file+"# more\n")
	if err != nil || changed.ID != plain.ID || changed.Name != "Other" || changed.File == plain.File {
		t.Errorf("changed %+v, %v", changed, err)
	}
	if got, err := s.Get(ctx, plain.ID); err != nil || got.File != changed.File {
		t.Errorf("it has %+v, %v", got, err)
	}
	if deleted, err := s.Delete(ctx, plain.ID); err != nil || deleted.Name != "Other" {
		t.Errorf("deleted %+v, %v", deleted, err)
	}
	if _, err := s.Get(ctx, plain.ID); codeOf(err) != "template.not_found" {
		t.Errorf("after deleting it: %v", err)
	}
	if got, err := s.Get(ctx, "gitea"); err != nil || got.Custom || got.File == "" || got.Name != "Gitea" {
		t.Errorf("a template of the project: %+v, %v", got, err)
	}
}

// Another version of the panel can have accepted a file that this one refuses.
func TestATemplateThatIsNotValidAnymoreCanBeCorrected(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	stored, err := s.store.CreateTemplate(ctx, "Old", "x-opendeploy: {logo: a}\n")
	if err != nil {
		t.Fatal(err)
	}
	old := s.from(stored)
	if got, err := s.Get(ctx, old.ID); err != nil || got.Name != "Old" || got.File != stored.File || got.About.Category != compose.CategoryOther {
		t.Errorf("it has %+v, %v", got, err)
	}
	if _, err := s.Update(ctx, old.ID, "Old", file); err != nil {
		t.Error(err)
	}
}
