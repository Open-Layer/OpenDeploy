package store

import (
	"context"
	"errors"
	"testing"
)

func TestTemplates(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if list, err := s.Templates(ctx); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("a new database has the templates %v, %v", list, err)
	}
	site, err := s.CreateTemplate(ctx, "Site", "a")
	if err != nil || site.ID == 0 || site.File != "a" || site.CreatedAt.IsZero() || !site.CreatedAt.Equal(site.UpdatedAt) {
		t.Fatalf("created %+v, %v", site, err)
	}
	blog, err := s.CreateTemplate(ctx, "blog", "b")
	if err != nil {
		t.Fatal(err)
	}
	if list, err := s.Templates(ctx); err != nil || len(list) != 2 || list[0] != blog || list[1] != site {
		t.Errorf("the list is %+v, %v", list, err)
	}
	if _, err := s.CreateTemplate(ctx, "SITE", "c"); !errors.Is(err, ErrTemplateName) {
		t.Errorf("create with the name of another: %v", err)
	}
	if _, err := s.UpdateTemplate(ctx, blog.ID, "site", "c"); !errors.Is(err, ErrTemplateName) {
		t.Errorf("update with the name of another: %v", err)
	}
	if updated, err := s.UpdateTemplate(ctx, site.ID, "site", "c"); err != nil || updated.Name != "site" || updated.File != "c" || !updated.UpdatedAt.After(updated.CreatedAt) {
		t.Errorf("updated %+v, %v", updated, err)
	}
	if err := s.DeleteTemplate(ctx, site.ID); err != nil {
		t.Error(err)
	}
	_, read := s.Template(ctx, site.ID)
	_, update := s.UpdateTemplate(ctx, site.ID, "x", "y")
	for name, err := range map[string]error{"Template": read, "UpdateTemplate": update, "DeleteTemplate": s.DeleteTemplate(ctx, site.ID)} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of one that is gone: %v", name, err)
		}
	}
}
