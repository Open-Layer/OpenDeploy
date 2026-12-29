package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestGitAccounts(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	a, err := s.CreateGitAccount(ctx, GitAccount{Name: "Work", Kind: "github", Address: "https://github.com", Login: "ana", Secret: []byte("x")})
	if err != nil || a.ID == 0 || a.CreatedAt.IsZero() {
		t.Fatalf("created %+v, %v", a, err)
	}
	if _, err := s.CreateGitAccount(ctx, GitAccount{Name: "WORK", Kind: "gitlab", Address: "https://gitlab.com"}); !errors.Is(err, ErrGitAccountName) {
		t.Errorf("another one with the name: %v", err)
	}
	b, err := s.CreateGitAccount(ctx, GitAccount{Name: "A public one", Kind: "gitea", Address: "https://git.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if list, err := s.GitAccounts(ctx); err != nil || len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("the list is %+v, %v", list, err)
	}
	a.Name, a.Login, a.Secret = "Shop", "eva", []byte("y")
	if changed, err := s.UpdateGitAccount(ctx, a); err != nil || changed.Name != "Shop" || changed.Login != "eva" || string(changed.Secret) != "y" {
		t.Errorf("changed %+v, %v", changed, err)
	}
	a.Name = b.Name
	if _, err := s.UpdateGitAccount(ctx, a); !errors.Is(err, ErrGitAccountName) {
		t.Errorf("the name of another one: %v", err)
	}
	if err := s.DeleteGitAccount(ctx, b.ID); err != nil {
		t.Error(err)
	}
	if err := s.DeleteGitAccount(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting it again: %v", err)
	}
	if _, err := s.UpdateGitAccount(ctx, b); !errors.Is(err, ErrNotFound) {
		t.Errorf("changing one that is gone: %v", err)
	}
}

func TestStackRepository(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	account, err := s.CreateGitAccount(ctx, GitAccount{Name: "Work", Kind: "github", Address: "https://github.com"})
	if err != nil {
		t.Fatal(err)
	}
	stack, err := s.CreateStack(ctx, LocalServer, "shop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StackRepository(ctx, stack.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a stack without one: %v", err)
	}
	if err := s.SetStackHook(ctx, stack.ID, StackRepository{Hook: "x", HookSecret: []byte("y")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a webhook without a repository: %v", err)
	}
	r := StackRepository{Account: account.ID, Kind: "github", Address: "https://github.com", Repository: "team/shop", Branch: "main", Folder: "web", File: "compose.yaml", Builder: "x"}
	if err := s.SetStackRepository(ctx, stack.ID, r); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStackHook(ctx, stack.ID, StackRepository{Hook: "random", HookURL: "https://a/random", HookSecret: []byte("secret"), HookID: "7"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStackSeen(ctx, stack.ID, "abc"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.StackRepository(ctx, stack.ID); err != nil || got.Seen != "abc" {
		t.Errorf("the last commit is %q, %v", got.Seen, err)
	}
	// Another branch keeps the webhook, and has other commits.
	r.Branch = "next"
	if err := s.SetStackRepository(ctx, stack.ID, r); err != nil {
		t.Fatal(err)
	}
	r.Hook, r.HookURL, r.HookSecret, r.HookID = "random", "https://a/random", []byte("secret"), "7"
	if got, err := s.StackRepository(ctx, stack.ID); err != nil || !reflect.DeepEqual(got, r) {
		t.Errorf("stored %+v, %v", got, err)
	}
	if all, err := s.StackRepositories(ctx, LocalServer); err != nil || !reflect.DeepEqual(all, map[int64]StackRepository{stack.ID: r}) {
		t.Errorf("all are %+v, %v", all, err)
	}
	if server, name, got, err := s.StackOfHook(ctx, "random"); err != nil || server != LocalServer || name != "shop" || !reflect.DeepEqual(got, r) {
		t.Errorf("the stack of the webhook is %d %s %+v, %v", server, name, got, err)
	}
	for _, hook := range []string{"", "another"} {
		if _, _, _, err := s.StackOfHook(ctx, hook); !errors.Is(err, ErrNotFound) {
			t.Errorf("the webhook %q: %v", hook, err)
		}
	}
	if err := s.SetStackRepository(ctx, stack.ID, StackRepository{Account: 99, Kind: "github", Address: "a", Repository: "b", Branch: "c"}); !errors.Is(err, ErrNoGitAccount) {
		t.Errorf("an account that does not exist: %v", err)
	}
	if err := s.DeleteGitAccount(ctx, account.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.StackRepository(ctx, stack.ID); err != nil || got.Account != 0 || got.Repository != "team/shop" {
		t.Errorf("after deleting the account: %+v, %v", got, err)
	}
	if err := s.SetStackHook(ctx, stack.ID, StackRepository{}); err != nil {
		t.Error(err)
	}
	if err := s.DeleteStack(ctx, LocalServer, "shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StackRepository(ctx, stack.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("after deleting the stack: %v", err)
	}
}

func TestReleases(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	stack, err := s.CreateStack(ctx, LocalServer, "shop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateStack(ctx, LocalServer, "blog", "", "")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	for number := int64(1); number <= 3; number++ {
		r, err := s.CreateRelease(ctx, stack.ID, Release{Origin: OriginPerson, User: "ana", Branch: "main", File: "f", Variables: "A=1"})
		if err != nil || r.Number != number || r.State != StackDeploying || r.StartedAt.IsZero() || !r.CommitAt.IsZero() || len(r.Images) != 0 {
			t.Fatalf("created %+v, %v", r, err)
		}
		r.Hash, r.Message, r.Author, r.CommitAt, r.File = "abc", "Fix", "Ana", at, "f2"
		r.Images = []BuiltImage{{Service: "web", Name: "opendeploy/shop-web:1", ID: "sha256:1", Inputs: "x"}}
		if err := s.UpdateRelease(ctx, stack.ID, r); err != nil {
			t.Fatal(err)
		}
		if number < 3 {
			if err := s.FinishRelease(ctx, stack.ID, number, StackFailed, `{"code":"x"}`, "a log"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if r, err := s.CreateRelease(ctx, other.ID, Release{Origin: OriginRollback, GoesBack: 1}); err != nil || r.Number != 1 || r.GoesBack != 1 {
		t.Errorf("the numbers of another stack: %+v, %v", r, err)
	}

	list, err := s.Releases(ctx, stack.ID)
	if err != nil || len(list) != 3 || list[0].Number != 3 || list[0].File != "" || list[1].Images[0].Name != "opendeploy/shop-web:1" || !list[1].CommitAt.Equal(at) || list[1].FinishedAt.IsZero() {
		t.Errorf("the list is %+v, %v", list, err)
	}
	if one, err := s.Release(ctx, stack.ID, 2); err != nil || one.File != "f2" || one.Variables != "A=1" || one.Problem == "" || one.Hash != "abc" {
		t.Errorf("one is %+v, %v", one, err)
	}
	if log, err := s.ReleaseLog(ctx, stack.ID, 1); err != nil || log != "a log" {
		t.Errorf("the log is %q, %v", log, err)
	}
	if count, err := s.InterruptStacks(ctx, LocalServer); err != nil || count != 2 {
		t.Errorf("interrupted %d, %v", count, err)
	}
	if one, err := s.Release(ctx, stack.ID, 3); err != nil || one.State != StackInterrupted || one.FinishedAt.IsZero() {
		t.Errorf("the one that did not end is %+v, %v", one, err)
	}
	if err := s.DeleteReleases(ctx, stack.ID, 3); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Releases(ctx, stack.ID); len(list) != 1 || list[0].Number != 3 {
		t.Errorf("after deleting the old ones: %+v", list)
	}
	if r, err := s.CreateRelease(ctx, stack.ID, Release{Origin: OriginPush}); err != nil || r.Number != 4 {
		t.Errorf("the next one is %+v, %v", r, err)
	}
	for _, number := range []int64{1, 9} {
		if _, err := s.Release(ctx, stack.ID, number); !errors.Is(err, ErrNotFound) {
			t.Errorf("the release %d: %v", number, err)
		}
		if _, err := s.ReleaseLog(ctx, stack.ID, number); !errors.Is(err, ErrNotFound) {
			t.Errorf("the log of the release %d: %v", number, err)
		}
	}
}

func TestUpgradeToUploadedCode(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	migrations, err := loadMigrations(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	before, err := open(ctx, dir, quiet(), migrations[:17], clock())
	if err != nil {
		t.Fatal(err)
	}
	const at = "2026-12-28T10:00:00.000Z"
	_, err = before.db.ExecContext(ctx, `
		INSERT INTO git_accounts (id, name, kind, address, login, secret, created_at, updated_at) VALUES (4, 'Work', 'gitea', 'https://git.example.com', 'ana', x'02', '`+at+`', '`+at+`');
		INSERT INTO stacks (id, server_id, name, file, variables, state, started_at, created_at, updated_at) VALUES (7, 1, 'shop', 'f', '', 'deployed', '`+at+`', '`+at+`', '`+at+`');
		INSERT INTO stack_repositories (stack_id, account_id, kind, address, repository, branch, folder, file, builder, hook, hook_url, hook_secret, hook_id, hook_any, seen) VALUES
			(7, 4, 'gitea', 'https://git.example.com', 'team/shop', 'main', 'web', 'compose.yaml', 'b', 'key', 'https://panel', x'01', '9', 1, 'abc');`)
	if err != nil {
		t.Fatal(err)
	}
	want, err := before.StackRepository(ctx, 7)
	if err != nil || want.HookID != "9" || want.Seen != "abc" {
		t.Fatalf("before: %+v, %v", want, err)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := open(ctx, dir, quiet(), migrations, clock())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if got, err := s.StackRepository(ctx, 7); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("after: %+v, %v; want %+v", got, err, want)
	}
	// Leaving the repository also leaves its webhook.
	if err := s.SetStackRepository(ctx, 7, StackRepository{Kind: KindUpload, Folder: "web"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.StackRepository(ctx, 7); err != nil || !reflect.DeepEqual(got, StackRepository{Kind: KindUpload, Folder: "web"}) {
		t.Errorf("uploaded code: %+v, %v", got, err)
	}
}
