package store

import (
	"context"
	"errors"
	"testing"
)

func TestStacks(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if list, err := s.Stacks(ctx, LocalServer); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("a new database has the stacks %v, %v", list, err)
	}

	created, err := s.CreateStack(ctx, LocalServer, "shop", "file 1", "A=1")
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.State != StackDeploying || created.StartedAt.IsZero() || !created.FinishedAt.IsZero() || !created.DeployedAt.IsZero() {
		t.Errorf("created %+v", created)
	}
	if _, err := s.CreateStack(ctx, LocalServer, "shop", "", ""); !errors.Is(err, ErrStackName) {
		t.Errorf("another one with the name: %v", err)
	}
	if _, err := s.CreateStack(ctx, LocalServer, "blog", "", ""); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Stacks(ctx, LocalServer); err != nil || len(list) != 2 || list[0].Name != "blog" {
		t.Errorf("the list is %+v, %v", list, err)
	}

	// check compares the files of the three texts. "-" is one that is not
	// there.
	check := func(when, last, deployed, previous string) {
		t.Helper()
		texts, err := s.StackTexts(ctx, LocalServer, "shop")
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		file := func(text *StackText) string {
			if text == nil {
				return "-"
			}
			if text.At.IsZero() || text.Variables != "A="+text.File[len("file "):] {
				t.Errorf("%s: the text is %+v", when, text)
			}
			return text.File
		}
		if a, b, c := file(&texts.Last), file(texts.Deployed), file(texts.Previous); a != last || b != deployed || c != previous {
			t.Errorf("%s: %s, %s, %s; want %s, %s, %s", when, a, b, c, last, deployed, previous)
		}
	}
	finish := func(state, problem string) Stack {
		t.Helper()
		stack, err := s.FinishStack(ctx, LocalServer, "shop", state, problem)
		if err != nil || stack.State != state || stack.Problem != problem || stack.FinishedAt.IsZero() {
			t.Fatalf("finish: %+v, %v", stack, err)
		}
		return stack
	}
	update := func(file, variables string) {
		t.Helper()
		stack, err := s.UpdateStack(ctx, LocalServer, "shop", file, variables)
		if err != nil || stack.State != StackDeploying || stack.Problem != "" || !stack.FinishedAt.IsZero() {
			t.Fatalf("update: %+v, %v", stack, err)
		}
	}

	check("before the first deployment", "file 1", "-", "-")
	if failed := finish(StackFailed, `{"code":"x"}`); !failed.DeployedAt.IsZero() {
		t.Errorf("one that failed is deployed: %+v", failed)
	}
	check("the first one failed", "file 1", "-", "-")
	update("file 2", "A=2")
	finish(StackDeployed, "")
	check("the first one that works", "file 2", "file 2", "-")
	update("file 3", "A=3")
	check("while it is deployed", "file 3", "file 2", "-")
	finish(StackFailed, "x")
	check("a change that failed", "file 3", "file 2", "-")
	update("file 4", "A=4")
	finish(StackDeployed, "")
	check("a change that works", "file 4", "file 4", "file 2")
	update("file 4", "A=4")
	finish(StackDeployed, "")
	check("the same again", "file 4", "file 4", "file 2")
	update("file 2", "A=2")
	finish(StackDeployed, "")
	check("back to the previous one", "file 2", "file 2", "file 4")

	// The panel stops while it deploys.
	update("file 5", "A=5")
	if count, err := s.InterruptStacks(ctx, LocalServer); err != nil || count != 2 {
		t.Errorf("InterruptStacks = %d, %v", count, err)
	}
	if stack, err := s.Stack(ctx, LocalServer, "shop"); err != nil || stack.State != StackInterrupted || stack.FinishedAt.IsZero() {
		t.Errorf("interrupted %+v, %v", stack, err)
	}
	check("interrupted", "file 5", "file 2", "file 4")

	if err := s.DeleteStack(ctx, LocalServer, "shop"); err != nil {
		t.Error(err)
	}
	for name, err := range map[string]error{
		"Stack":       func() error { _, err := s.Stack(ctx, LocalServer, "shop"); return err }(),
		"StackTexts":  func() error { _, err := s.StackTexts(ctx, LocalServer, "shop"); return err }(),
		"UpdateStack": func() error { _, err := s.UpdateStack(ctx, LocalServer, "shop", "", ""); return err }(),
		"FinishStack": func() error { _, err := s.FinishStack(ctx, LocalServer, "shop", StackDeployed, ""); return err }(),
		"DeleteStack": s.DeleteStack(ctx, LocalServer, "shop"),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of a stack that is not there: %v", name, err)
		}
	}
}
