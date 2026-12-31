package repositories

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git/gittest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

func newService(t *testing.T) (service *Service, dir string) {
	t.Helper()
	dir = t.TempDir()
	db, err := store.Open(context.Background(), dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(db, box, git.NewClient(nil)), dir
}

// code returns the code of an error of the API, and the one of its first field.
func code(err error) string {
	var refused *spec.Error
	if !errors.As(err, &refused) {
		return "not one of the API"
	}
	if len(refused.Fields) > 0 {
		return refused.Fields[0].Field + "." + refused.Fields[0].Code
	}
	return refused.Code
}

func ptr(text string) *string { return &text }

func TestAccounts(t *testing.T) {
	ctx := t.Context()
	service, dir := newService(t)
	server := gittest.New(t)
	server.Commit("team/shop", "main", "One", nil)

	a, err := service.Create(ctx, New{Name: " Work ", Kind: git.Gitea, Address: server.URL + "/", Token: " " + gittest.Token + "\n"})
	if err != nil || a.Name != "Work" || a.Address != server.URL || a.Login != "ana" || a.Unreadable {
		t.Fatalf("created %+v, %v", a, err)
	}
	host, err := service.Host(ctx, Source{Account: a.ID})
	if err != nil || host != (git.Host{Kind: git.Gitea, Address: server.URL, Token: gittest.Token}) {
		t.Errorf("the host is %+v, %v", host, err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || len(files) < 2 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		if content, err := os.ReadFile(file); err == nil && strings.Contains(string(content), gittest.Token) {
			t.Errorf("%s has the token", file)
		}
	}

	if _, err := service.Create(ctx, New{Name: "work", Kind: git.Gitea, Address: server.URL}); code(err) != "git.name_taken" {
		t.Errorf("the same name: %v", err)
	}
	if _, err := service.Create(ctx, New{Name: "x", Kind: git.Gitea, Address: server.URL, Token: "another"}); code(err) != "git.token" {
		t.Errorf("a token that is not valid: %v", err)
	}
	for want, in := range map[string]New{
		"name.required":          {Name: " ", Kind: git.GitHub},
		"kind.not_allowed":       {Name: "x", Kind: "svn"},
		"address.invalid_format": {Name: "x", Kind: git.Gitea},
		"token.invalid_format":   {Name: "x", Kind: git.Gitea, Address: server.URL, Token: "a b"},
	} {
		if _, err := service.Create(ctx, in); code(err) != want {
			t.Errorf("%+v is %v, want %s", in, err, want)
		}
	}

	if changed, err := service.Update(ctx, a.ID, Change{Name: ptr("Shop")}); err != nil || changed.Name != "Shop" || changed.Login != "ana" {
		t.Errorf("another name: %+v, %v", changed, err)
	}
	if _, err := service.Update(ctx, a.ID, Change{Token: ptr("another")}); code(err) != "git.token" {
		t.Errorf("another token: %v", err)
	}
	if host, err := service.Account(ctx, a.ID); err != nil || host.Token != gittest.Token {
		t.Errorf("a token that did not work replaced the one that did: %v", err)
	}
	if list, err := service.List(ctx); err != nil || len(list) != 1 || list[0].Name != "Shop" {
		t.Errorf("the list is %+v, %v", list, err)
	}
	if gone, err := service.Delete(ctx, a.ID); err != nil || gone.Name != "Shop" {
		t.Errorf("deleted %+v, %v", gone, err)
	}
	for _, err := range []error{
		func() error { _, err := service.Account(ctx, a.ID); return err }(),
		func() error { _, err := service.Update(ctx, a.ID, Change{}); return err }(),
		func() error { _, err := service.Delete(ctx, a.ID); return err }(),
		func() error { _, err := service.Find(ctx, a.ID, "team/shop"); return err }(),
	} {
		if code(err) != "git.no_account" {
			t.Errorf("an account that is gone: %v", err)
		}
	}
}

func TestATokenOfAnotherKey(t *testing.T) {
	ctx := t.Context()
	service, _ := newService(t)
	server := gittest.New(t)
	a, err := service.Create(ctx, New{Name: "Work", Kind: git.GitHub, Address: server.URL, Token: gittest.Token})
	if err != nil {
		t.Fatal(err)
	}
	if service.box, _, err = secrets.Load(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if list, err := service.List(ctx); err != nil || !list[0].Unreadable {
		t.Errorf("the list is %+v, %v", list, err)
	}
	if _, err := service.Account(ctx, a.ID); code(err) != "git.unreadable" {
		t.Errorf("err = %v", err)
	}
	if changed, err := service.Update(ctx, a.ID, Change{Token: ptr(gittest.Token)}); err != nil || changed.Unreadable {
		t.Errorf("written again: %+v, %v", changed, err)
	}
}

func TestFind(t *testing.T) {
	ctx := t.Context()
	service, _ := newService(t)
	for text, want := range map[string]Source{
		"https://github.com/Open-Layer/OpenDeploy":                   {Kind: git.GitHub, Address: "https://github.com", Path: "Open-Layer/OpenDeploy"},
		" github.com/Open-Layer/OpenDeploy.git ":                     {Kind: git.GitHub, Address: "https://github.com", Path: "Open-Layer/OpenDeploy"},
		"https://github.com/Open-Layer/OpenDeploy/tree/main/web":     {Kind: git.GitHub, Address: "https://github.com", Path: "Open-Layer/OpenDeploy"},
		"https://gitlab.com/group/more/shop/-/tree/main":             {Kind: git.GitLab, Address: "https://gitlab.com", Path: "group/more/shop"},
		"https://codeberg.org/ana/shop/src/branch/main/compose.yaml": {Kind: git.Gitea, Address: "https://codeberg.org", Path: "ana/shop"},
	} {
		if got, err := service.Find(ctx, 0, text); err != nil || got != want {
			t.Errorf("%s is %+v, %v", text, got, err)
		}
	}
	for text, want := range map[string]string{
		"https://git.example.com/ana/shop":        "repository.needs_account",
		"http://169.254.169.254/latest/meta-data": "repository.needs_account",
		"http://github.com/ana/shop":              "repository.needs_account",
		"https://github.com":                      "repository.invalid_format",
		"https://github.com/ana":                  "repository.invalid_format",
		"https://ana:secret@github.com/ana/shop":  "repository.invalid_format",
		"https://github.com/ana/shop?token=x":     "repository.invalid_format",
		"git@github.com:ana/shop.git":             "repository.invalid_format",
		"file:///etc/passwd":                      "repository.invalid_format",
		"https://github.com/../..":                "repository.invalid_format",
		"":                                        "repository.invalid_format",
	} {
		if got, err := service.Find(ctx, 0, text); code(err) != want {
			t.Errorf("%q is %+v, %v, want %s", text, got, err, want)
		}
	}

	server := gittest.New(t)
	a, err := service.Create(ctx, New{Name: "Work", Kind: git.Gitea, Address: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"team/shop", "/team/shop/", "team/shop.git", server.URL + "/team/shop", server.URL + "/team/shop.git"} {
		if got, err := service.Find(ctx, a.ID, text); err != nil || got.Path != "team/shop" || got.Address != server.URL || got.Account != a.ID {
			t.Errorf("%s is %+v, %v", text, got, err)
		}
	}
	for _, text := range []string{"shop", "https://example.com/team/shop", "team/../shop"} {
		if got, err := service.Find(ctx, a.ID, text); code(err) != "repository.invalid_format" {
			t.Errorf("%s is %+v, %v", text, got, err)
		}
	}

	if _, err := service.Host(ctx, Source{Kind: git.Gitea, Address: server.URL, Path: "team/shop"}); code(err) != "git.account_gone" {
		t.Errorf("without its account: %v", err)
	}
	if host, err := service.Host(ctx, Source{Kind: git.GitHub, Address: "https://github.com", Path: "a/b"}); err != nil || host.Token != "" {
		t.Errorf("a public one: %+v, %v", host, err)
	}
}

func TestWhoCanBuildTheCode(t *testing.T) {
	file, folder := func(name string) git.File { return git.File{Name: name} }, func(name string) git.File { return git.File{Name: name, Folder: true} }
	for name, c := range map[string]struct {
		files []git.File
		want  []string
	}{
		"Node.js":                {[]git.File{file("README.md"), file("package.json")}, []string{"railpack", "heroku"}},
		"a project of .NET":      {[]git.File{file("Shop.csproj")}, []string{"railpack", "heroku"}},
		"only Railpack":          {[]git.File{file("Cargo.toml")}, []string{"railpack"}},
		"a site":                 {[]git.File{file("index.html"), folder("css")}, []string{"railpack"}},
		"a site in its folder":   {[]git.File{folder("public")}, []string{"railpack"}},
		"only Heroku":            {[]git.File{file("build.sbt")}, []string{"heroku"}},
		"a folder with the name": {[]git.File{folder("package.json")}, nil},
		"nothing that is known":  {[]git.File{file("README.md"), folder("web")}, nil},
	} {
		got, err := ContentOf(c.files, nil)
		if err != nil || !slices.Equal(got.Builders, c.want) {
			t.Errorf("%s: %v, %v; want %v", name, got.Builders, err, c.want)
		}
	}
}
