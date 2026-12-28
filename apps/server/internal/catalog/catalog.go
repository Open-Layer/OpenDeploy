// Package catalog has the templates of applications: the ones of the project,
// which are files of the binary, and the ones that the administrators write.
//
// A template is a Compose file. Installing one is creating a stack with its
// file and the answers to its questions, so this package deploys nothing.
//
// See docs/adr/0010-application-catalog.md.
package catalog

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/compose"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

//go:embed templates/*.yaml
var files embed.FS

// maxName is how many characters the name of a template has.
const maxName = 64

// Template is a template of the catalog.
type Template struct {
	// ID is the name of the file for the ones of the project, as "wordpress",
	// and a number for the ones that somebody wrote.
	ID   string
	Name string
	// Custom says that somebody wrote it in this panel.
	Custom bool
	File   string
	// UpdatedAt is zero for the ones of the project.
	UpdatedAt time.Time
	// About is what the file says about itself.
	About compose.Template
}

// Service has the templates.
type Service struct {
	store   *store.Store
	project []Template
	// abouts has what each custom template says about itself.
	abouts compose.Memo[compose.Template]
}

// New reads the templates of the project.
func New(ctx context.Context, db *store.Store) (*Service, error) {
	project, err := read(ctx)
	if err != nil {
		return nil, err
	}
	return &Service{store: db, project: project}, nil
}

func read(ctx context.Context) ([]Template, error) {
	names, err := fs.Glob(files, "templates/*.yaml")
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	out := make([]Template, 0, len(names))
	for _, name := range names {
		content, err := files.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("catalog: %w", err)
		}
		about, err := compose.ReadTemplate(ctx, string(content))
		if err != nil {
			return nil, fmt.Errorf("catalog: %s: %w", name, err)
		}
		out = append(out, Template{ID: strings.TrimSuffix(path.Base(name), ".yaml"), Name: about.Title, File: string(content), About: about})
	}
	return out, nil
}

func notFound() error {
	return spec.NotFound("template.not_found", "there is no such template")
}

func explain(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return notFound()
	case errors.Is(err, store.ErrTemplateName):
		return spec.Conflict("template.name_taken", "another template has this name")
	}
	return err
}

// from describes a stored template. Another version of the panel can have
// accepted a file that this one does not, and then somebody has to correct it.
func (s *Service) from(t store.Template) Template {
	id := strconv.FormatInt(t.ID, 10)
	return Template{
		ID: id, Name: t.Name, Custom: true, File: t.File, UpdatedAt: t.UpdatedAt,
		About: s.abouts.Get(id, t.File, func() compose.Template { return compose.Describe(t.File) }),
	}
}

// List returns every template, by name.
func (s *Service) List(ctx context.Context) ([]Template, error) {
	stored, err := s.store.Templates(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(s.project)
	for _, t := range stored {
		out = append(out, s.from(t))
	}
	slices.SortStableFunc(out, func(a, b Template) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// custom reads the identifier of a template that somebody wrote. The ones of
// the project cannot change.
func (s *Service) custom(id string) (int64, error) {
	if slices.ContainsFunc(s.project, func(t Template) bool { return t.ID == id }) {
		return 0, spec.Conflict("template.read_only", "the templates of the project cannot change: start a new one from it")
	}
	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, notFound()
	}
	return number, nil
}

// Get returns a template.
func (s *Service) Get(ctx context.Context, id string) (Template, error) {
	for _, t := range s.project {
		if t.ID == id {
			return t, nil
		}
	}
	number, err := s.custom(id)
	if err != nil {
		return Template{}, err
	}
	stored, err := s.store.Template(ctx, number)
	if err != nil {
		return Template{}, explain(err)
	}
	return s.from(stored), nil
}

// check reads the file of a template, and gives it a name: the one that a
// person wrote, or the title of the file.
func check(ctx context.Context, name, file string) (string, error) {
	about, err := compose.ReadTemplate(ctx, file)
	if err != nil {
		return "", stacks.Unusable(err)
	}
	if name = strings.TrimSpace(name); name == "" {
		name = about.Title
	}
	switch {
	case name == "":
		return "", spec.Invalid("name", "required", "it needs a name, or a title in its file")
	case utf8.RuneCountInString(name) > maxName:
		return "", spec.Invalid("name", "too_long", fmt.Sprintf("it can have %d characters", maxName))
	}
	return name, nil
}

// Create stores a template. Without a name, it has the title of its file.
func (s *Service) Create(ctx context.Context, name, file string) (Template, error) {
	name, err := check(ctx, name, file)
	if err != nil {
		return Template{}, err
	}
	stored, err := s.store.CreateTemplate(ctx, name, file)
	if err != nil {
		return Template{}, explain(err)
	}
	return s.from(stored), nil
}

// Update changes a template. What was installed from it stays as it is.
func (s *Service) Update(ctx context.Context, id, name, file string) (Template, error) {
	number, err := s.custom(id)
	if err != nil {
		return Template{}, err
	}
	if name, err = check(ctx, name, file); err != nil {
		return Template{}, err
	}
	stored, err := s.store.UpdateTemplate(ctx, number, name, file)
	if err != nil {
		return Template{}, explain(err)
	}
	return s.from(stored), nil
}

// Delete deletes a template, and returns the one that it was.
func (s *Service) Delete(ctx context.Context, id string) (Template, error) {
	number, err := s.custom(id)
	if err != nil {
		return Template{}, err
	}
	stored, err := s.store.Template(ctx, number)
	if err == nil {
		err = s.store.DeleteTemplate(ctx, number)
	}
	if err != nil {
		return Template{}, explain(err)
	}
	deleted := s.from(stored)
	s.abouts.Forget(deleted.ID)
	return deleted, nil
}
