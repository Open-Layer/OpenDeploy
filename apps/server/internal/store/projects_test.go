package store

import (
	"errors"
	"slices"
	"testing"
)

func TestProjects(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	other, err := s.CreateServer(ctx, Server{Name: "other", Address: "a.example.com", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	shop, err := s.SetProject(ctx, Project{Server: LocalServer, Name: "Shop", Description: "What we sell"})
	if err != nil || shop.ID == 0 || shop.Name != "Shop" || shop.CreatedAt.IsZero() {
		t.Fatalf("%+v, %v", shop, err)
	}
	blog, err := s.SetProject(ctx, Project{Server: LocalServer, Name: "blog"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProject(ctx, Project{Server: LocalServer, Name: "SHOP"}); !errors.Is(err, ErrProjectTaken) {
		t.Errorf("the same name: %v", err)
	}
	if _, err := s.SetProject(ctx, Project{Server: 9, Name: "x"}); !errors.Is(err, ErrNoServer) {
		t.Errorf("a server that does not exist: %v", err)
	}
	if _, err := s.SetProject(ctx, Project{ID: shop.ID, Server: other.ID, Name: "taken"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a project of another server: %v", err)
	}
	if _, err := s.SetProject(ctx, Project{Server: other.ID, Name: "Shop"}); err != nil {
		t.Errorf("the same name on another server: %v", err)
	}

	put := func(id int64, kind, name string) {
		t.Helper()
		if err := s.PutInProject(ctx, LocalServer, id, kind, name); err != nil {
			t.Fatal(err)
		}
	}
	put(shop.ID, ProjectStack, "web")
	put(shop.ID, ProjectContainer, "web")
	put(shop.ID, ProjectContainer, "cache")
	put(shop.ID, ProjectContainer, "cache")
	put(blog.ID, ProjectStack, "blog")
	if shop, err = s.Project(ctx, LocalServer, shop.ID); err != nil || !slices.Equal(shop.Stacks, []string{"web"}) || !slices.Equal(shop.Containers, []string{"cache", "web"}) {
		t.Errorf("%+v, %v", shop, err)
	}
	if err := s.PutInProject(ctx, other.ID, shop.ID, ProjectStack, "web"); !errors.Is(err, ErrNotFound) {
		t.Errorf("into a project of another server: %v", err)
	}

	// Each thing is in one project.
	put(blog.ID, ProjectContainer, "cache")
	if err := s.RenameInProjects(ctx, LocalServer, ProjectContainer, "web", "front"); err != nil {
		t.Error(err)
	}
	if err := s.RenameInProjects(ctx, LocalServer, ProjectContainer, "nothing", "something"); err != nil {
		t.Error(err)
	}
	list, err := s.Projects(ctx, LocalServer)
	if err != nil || len(list) != 2 || list[0].Name != "blog" || !slices.Equal(list[0].Containers, []string{"cache"}) || !slices.Equal(list[1].Containers, []string{"front"}) {
		t.Errorf("%+v, %v", list, err)
	}

	if err := s.TakeFromProject(ctx, LocalServer, shop.ID, ProjectContainer, "cache"); !errors.Is(err, ErrNotFound) {
		t.Errorf("out of a project that does not have it: %v", err)
	}
	if err := s.TakeFromProject(ctx, LocalServer, shop.ID, ProjectContainer, "front"); err != nil {
		t.Error(err)
	}
	if err := s.ForgetInProjects(ctx, LocalServer, ProjectStack, "web"); err != nil {
		t.Error(err)
	}
	if shop, err = s.Project(ctx, LocalServer, shop.ID); err != nil || len(shop.Stacks)+len(shop.Containers) != 0 {
		t.Errorf("%+v, %v", shop, err)
	}

	if err := s.DeleteProject(ctx, other.ID, blog.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a project of another server: %v", err)
	}
	if err := s.DeleteProject(ctx, LocalServer, blog.ID); err != nil {
		t.Error(err)
	}
	put(shop.ID, ProjectStack, "blog")
	if err := s.DeleteServer(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Projects(ctx, other.ID); err != nil || len(list) != 0 {
		t.Errorf("after deleting its server: %+v, %v", list, err)
	}
}
