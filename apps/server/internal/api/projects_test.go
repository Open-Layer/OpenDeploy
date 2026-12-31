package api

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func TestProjects(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.Pulled = []string{"nginx:1"}
	p.engine.Add(docker.Container{Name: "cache", Spec: docker.ContainerSpec{Image: "nginx:1"}})
	p.engine.Add(docker.Container{Name: "blog-web-1", Project: "blog", Service: "web", Spec: docker.ContainerSpec{Image: "nginx:1"}})

	if refused := p.do("POST", here+"/projects", ProjectFields{Name: "Shop"}, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer created a project: %d", refused.Code)
	}
	var shop, blog Project
	got := p.do("POST", here+"/projects", ProjectFields{Name: "  Shop ", Description: "What we sell"}, operator)
	got.decode(t, &shop)
	if got.Code != http.StatusCreated || shop.Name != "Shop" || shop.Stacks == nil || shop.Containers == nil {
		t.Fatalf("create: %d %s", got.Code, got.Body)
	}
	for name, tc := range map[string]struct {
		body   ProjectFields
		status int
		code   string
	}{
		"the same name": {ProjectFields{Name: "shop"}, http.StatusConflict, "project.name_taken"},
		"nothing":       {ProjectFields{Name: "  "}, http.StatusUnprocessableEntity, ""},
		"two lines":     {ProjectFields{Name: "a\nb"}, http.StatusUnprocessableEntity, ""},
	} {
		if got := p.do("POST", here+"/projects", tc.body, operator); got.Code != tc.status || tc.code != "" && got.code(t) != tc.code {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
	p.do("POST", here+"/projects", ProjectFields{Name: "Blog"}, operator).decode(t, &blog)
	if shop.Network != "shop" || blog.Network != "blog" {
		t.Errorf("the networks: %q %q", shop.Network, blog.Network)
	}
	of := func(project Project, rest string) string {
		return fmt.Sprintf("%s/projects/%d%s", here, project.ID, rest)
	}

	// A container goes with its name, also when the request has its identifier.
	container, _ := p.engine.Container(t.Context(), "cache")
	for _, path := range []string{of(shop, "/container/"+container.ID), of(shop, "/stack/blog"), of(blog, "/stack/blog")} {
		got = p.do("PUT", path, nil, operator)
		if got.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, got.Code, got.Body)
		}
	}
	got.decode(t, &blog)
	p.do("GET", of(shop, ""), nil, viewer).decode(t, &shop)
	if !slices.Equal(blog.Stacks, []string{"blog"}) || len(shop.Stacks) != 0 || !slices.Equal(shop.Containers, []string{"cache"}) {
		t.Errorf("%+v %+v", shop, blog)
	}
	for path, code := range map[string]string{
		of(shop, "/container/blog-web-1"):       "project.container_in_stack",
		of(shop, "/container/nothing"):          "container.not_found",
		of(shop, "/stack/nothing"):              "stack.not_found",
		of(Project{ID: 99}, "/container/cache"): "project.not_found",
	} {
		if got := p.do("PUT", path, nil, operator); got.code(t) != code {
			t.Errorf("%s: %d %s", path, got.Code, got.Body)
		}
	}

	// A container that changes its name stays, and one that is deleted leaves.
	if got := p.do("PUT", here+"/containers/cache", ContainerConfig{Name: "store", Image: "nginx:1"}, operator); got.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", got.Code, got.Body)
	}
	p.do("GET", of(shop, ""), nil, viewer).decode(t, &shop)
	if !slices.Equal(shop.Containers, []string{"store"}) {
		t.Errorf("after another name: %+v", shop)
	}
	if got := p.do("DELETE", here+"/containers/store?force=true", nil, operator); got.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", got.Code, got.Body)
	}
	p.do("GET", of(shop, ""), nil, viewer).decode(t, &shop)
	if len(shop.Containers) != 0 {
		t.Errorf("after deleting it: %+v", shop)
	}

	if got := p.do("PUT", of(shop, ""), ProjectFields{Name: "Blog"}, operator); got.code(t) != "project.name_taken" {
		t.Errorf("the name of another one: %d %s", got.Code, got.Body)
	}
	if got := p.do("PUT", of(shop, ""), ProjectFields{Name: "Store"}, operator); got.Code != http.StatusOK {
		t.Errorf("update: %d %s", got.Code, got.Body)
	}
	if got := p.do("PUT", of(Project{ID: 99}, ""), ProjectFields{Name: "New"}, operator); got.code(t) != "project.not_found" {
		t.Errorf("update one that does not exist: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", of(blog, "/stack/blog"), nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("remove: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", of(blog, "/stack/blog"), nil, operator); got.code(t) != "project.not_found" {
		t.Errorf("remove again: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", of(blog, ""), nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", got.Code, got.Body)
	}
	var list []Project
	p.do("GET", here+"/projects", nil, viewer).decode(t, &list)
	if len(list) != 1 || list[0].Name != "Store" {
		t.Errorf("list: %+v", list)
	}
}

func TestTheNetworkOfAProject(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	p.engine.Pulled = []string{"nginx:1"}
	networks := func() []string {
		var out []string
		list, _ := p.engine.Networks(t.Context())
		for _, n := range list {
			out = append(out, n.Name)
		}
		return out
	}
	create := func(name string) Project {
		t.Helper()
		var out Project
		got := p.do("POST", here+"/projects", ProjectFields{Name: name}, admin)
		got.decode(t, &out)
		if got.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", name, got.Code, got.Body)
		}
		return out
	}
	shop := create("Tienda Ñandú, 2ª")
	if shop.Network != "tienda-nandu-2" || !slices.Contains(networks(), shop.Network) {
		t.Errorf("the network is %q, of %v", shop.Network, networks())
	}
	// A name that somebody has, and the ones of the engine.
	for name, want := range map[string]string{"tienda nandu 2": "tienda-nandu-2-2", "Host": "project-host", "日本": "project"} {
		if got := create(name); got.Network != want {
			t.Errorf("the network of %s is %q, and not %q", name, got.Network, want)
		}
	}

	// It goes with the project, but not while a container has it.
	drop := func(project Project) {
		t.Helper()
		if got := p.do("DELETE", fmt.Sprintf("%s/projects/%d", here, project.ID), nil, admin); got.Code != http.StatusNoContent {
			t.Fatalf("delete: %d %s", got.Code, got.Body)
		}
	}
	drop(shop)
	if slices.Contains(networks(), shop.Network) {
		t.Error("the network of the project stays")
	}
	used := create("Used")
	p.engine.Add(docker.Container{Name: "web", Spec: docker.ContainerSpec{Image: "nginx:1"}})
	if err := p.engine.ConnectNetwork(t.Context(), used.Network, docker.NetworkConnection{Container: "web"}, docker.ChangeOptions{}); err != nil {
		t.Fatal(err)
	}
	drop(used)
	if !slices.Contains(networks(), used.Network) {
		t.Error("the network of a container is gone")
	}

	// Without Docker there is a project, and no network.
	p.engine.Fail(docker.ErrUnavailable)
	if got := create("Alone"); got.Network != "" {
		t.Errorf("without Docker the network is %q", got.Network)
	}
}

func TestProjectsOfAnotherServer(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	var shop Project
	p.do("POST", here+"/projects", ProjectFields{Name: "Shop"}, admin).decode(t, &shop)
	_, there := p.another(admin)
	for _, method := range []string{"GET", "DELETE"} {
		if got := p.do(method, fmt.Sprintf("%s/projects/%d", there, shop.ID), nil, admin); got.code(t) != "project.not_found" {
			t.Errorf("%s: %d %s", method, got.Code, got.Body)
		}
	}
}

func TestThePrefixOfAProject(t *testing.T) {
	for name, want := range map[string]string{
		"PHP": "php", "Tienda Ñandú, 2ª": "tienda-nandu-2", "host": "host", "商店": "project", " - ": "project",
		"The application of a very long name of somebody": "the-application-of-a-very-long",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaa bbb":               "aaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	} {
		if got := prefixOf(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestCreateSomethingInAProject(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	p.engine.Pulled = []string{"mariadb:13"}
	var php Project
	p.do("POST", here+"/projects", ProjectFields{Name: "PHP"}, operator).decode(t, &php)
	if php.Prefix != "php" {
		t.Fatalf("the prefix: %+v", php)
	}
	read := func() Project {
		t.Helper()
		var out Project
		p.do("GET", fmt.Sprintf("%s/projects/%d", here, php.ID), nil, operator).decode(t, &out)
		return out
	}
	stack := func(name string, project int64) NewStack {
		return NewStack{StackDraft: StackDraft{Name: name, File: "services:\n  mariadb:\n    image: mariadb:13\n"}, Project: project}
	}

	in := fmt.Sprintf("%s/containers?project=%d", here, php.ID)
	if got := p.do("POST", in, ContainerConfig{Name: "php-mariadb", Image: "mariadb:13"}, operator); got.Code != http.StatusCreated {
		t.Fatalf("a container: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/stacks", stack("php-data", php.ID), admin); got.Code != http.StatusAccepted {
		t.Fatalf("a stack: %d %s", got.Code, got.Body)
	}
	p.settled("php-data", admin)
	if now := read(); !slices.Equal(now.Containers, []string{"php-mariadb"}) || !slices.Equal(now.Stacks, []string{"php-data"}) {
		t.Errorf("the project: %+v", now)
	}

	// What is not created is not in the project, and a project that is not
	// there creates nothing.
	if got := p.do("POST", in, ContainerConfig{Name: "php-other", Image: "nobody:1"}, operator); got.code(t) != "image.missing" {
		t.Errorf("without its image: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/containers?project=99", ContainerConfig{Name: "lost", Image: "mariadb:13"}, operator); got.code(t) != "project.not_found" {
		t.Errorf("a container of a project that is not there: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/stacks", stack("lost", 99), admin); got.code(t) != "project.not_found" {
		t.Errorf("a stack of a project that is not there: %d %s", got.Code, got.Body)
	}
	if _, err := p.engine.Container(t.Context(), "lost"); err == nil {
		t.Error("the container was created")
	}
	if now := read(); len(now.Containers) != 1 || len(now.Stacks) != 1 {
		t.Errorf("the project after the errors: %+v", now)
	}
}
