package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBackupsOfAServer(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	other, err := s.CreateServer(ctx, Server{Name: "other", Address: "a.example.com", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := s.SetBackupPlace(ctx, BackupPlace{Name: "NAS", Kind: "ssh", Address: "nas.example.com", Port: 22, Username: "copies", Path: "/copies", Secret: []byte("sealed")})
	if err != nil || shared.ID == 0 || string(shared.Secret) != "sealed" {
		t.Fatalf("%+v, %v", shared, err)
	}
	own, err := s.SetBackupPlace(ctx, BackupPlace{Name: "Disk", Kind: "folder", Server: other.ID, Path: "/mnt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBackupPlace(ctx, BackupPlace{Name: "nas", Kind: "folder", Path: "/x"}); !errors.Is(err, ErrBackupName) {
		t.Errorf("two places with one name: %v", err)
	}
	if n, err := s.CountBackupSecrets(ctx); err != nil || n != 1 {
		t.Errorf("the secrets are %d, %v", n, err)
	}

	due := time.Date(2026, 5, 6, 3, 0, 0, 0, time.UTC)
	draft := BackupPlan{Server: other.ID, Name: "Night", Folder: "night-aaaa", Kind: "volumes", Volumes: []string{"a", "b"}, Places: []int64{own.ID, shared.ID}, Mode: "versions", Keep: 3, Exclude: []string{"*.log"}, Enabled: true, Every: "day", Hour: 3, Day: 1, Zone: "UTC", Due: due}
	plan, err := s.SetBackupPlan(ctx, draft)
	if err != nil || !slices.Equal(plan.Volumes, draft.Volumes) || len(plan.Places) != 2 || !plan.Due.Equal(due) || !slices.Equal(plan.Exclude, draft.Exclude) {
		t.Fatalf("%+v, %v", plan, err)
	}
	draft.Folder = "night-bbbb"
	if _, err := s.SetBackupPlan(ctx, draft); !errors.Is(err, ErrBackupName) {
		t.Errorf("two plans with one name: %v", err)
	}
	draft.Name, draft.Places = "Third", []int64{99}
	if _, err := s.SetBackupPlan(ctx, draft); !errors.Is(err, ErrNoPlace) {
		t.Errorf("a place that is not there: %v", err)
	}
	if plans, err := s.BackupPlans(ctx, other.ID); err != nil || len(plans) != 1 {
		t.Errorf("a plan without its place stayed: %v, %v", plans, err)
	}
	// Each server only reaches its own.
	if _, err := s.BackupPlan(ctx, LocalServer, plan.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the plan of another server: %v", err)
	}
	if err := s.DeleteBackupPlan(ctx, LocalServer, plan.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting the plan of another server: %v", err)
	}
	if err := s.DeleteBackupPlace(ctx, shared.ID); !errors.Is(err, ErrPlaceUsed) {
		t.Errorf("deleting a place that a plan uses: %v", err)
	}

	run, err := s.AddBackupRun(ctx, BackupRun{Server: other.ID, Action: "copy", Plan: plan.ID, Place: own.ID, PlanName: "Night", PlaceName: "Disk", Folder: plan.Folder, Stamp: "20260506T030000Z", Kind: "volumes", Origin: "schedule", State: "waiting", Content: "{}"})
	if err != nil || run.ID == 0 {
		t.Fatal(err)
	}
	if list, err := s.UnfinishedBackups(ctx, other.ID); err != nil || len(list) != 1 {
		t.Errorf("the ones that did not end: %v, %v", list, err)
	}
	run.State, run.Kept, run.Stopped, run.EndedAt = "done", true, []string{"abc"}, due
	if err := s.UpdateBackupRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if list, err := s.KeptBackups(ctx, other.ID, own.ID, plan.Folder); err != nil || len(list) != 1 || !slices.Equal(list[0].Stopped, []string{"abc"}) {
		t.Errorf("the ones that the place has: %+v, %v", list, err)
	}
	if err := s.DeleteBackupPlan(ctx, other.ID, plan.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.BackupRun(ctx, other.ID, run.ID); err != nil || got.Plan != 0 || got.PlanName != "Night" || got.Place != own.ID {
		t.Errorf("the copy of a plan that is gone: %+v, %v", got, err)
	}

	// The history forgets the old ones, but not a copy that is somewhere.
	for range 3 {
		if _, err := s.AddBackupRun(ctx, BackupRun{Server: other.ID, Action: "copy", PlanName: "Night", PlaceName: "Disk", Folder: "night-aaaa", Stamp: "x", Kind: "volumes", Origin: "person", State: "failed", Content: "{}"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ForgetBackupRuns(ctx, other.ID, 1); err != nil {
		t.Fatal(err)
	}
	if list, err := s.BackupRuns(ctx, other.ID, 10); err != nil || len(list) != 2 || !slices.ContainsFunc(list, func(r BackupRun) bool { return r.ID == run.ID }) {
		t.Errorf("the history is %+v, %v", list, err)
	}

	// A server takes its plans, its places and its history, also while a plan
	// uses one of those places.
	draft.Name, draft.Folder, draft.Places = "Last", "last-cccc", []int64{own.ID, shared.ID}
	if _, err := s.SetBackupPlan(ctx, draft); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteServer(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if places, err := s.BackupPlaces(ctx); err != nil || len(places) != 1 || places[0].ID != shared.ID {
		t.Errorf("the places after it: %+v, %v", places, err)
	}
	if err := s.DeleteBackupPlace(ctx, shared.ID); err != nil {
		t.Error(err)
	}
}

// A volume that has only a part of a copy stays marked until it has all of it,
// also when the history is long.
func TestVolumesWithAPartOfACopy(t *testing.T) {
	ctx, s := t.Context(), openTest(t)
	other, err := s.CreateServer(ctx, Server{Name: "other", Address: "a.example.com", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(server int64) BackupRun {
		t.Helper()
		run, err := s.AddBackupRun(ctx, BackupRun{Server: server, Action: "restore", PlanName: "Night", Kind: "volumes", Origin: "person", State: "running", Content: "{}"})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	half := func(server int64) string {
		t.Helper()
		names, err := s.HalfRestored(ctx, server)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(names, " ")
	}
	run := add(LocalServer)
	run.Content = `{"half":true}`
	if err := s.StartRestoring(ctx, run, []string{"b", "a"}); err != nil {
		t.Fatal(err)
	}
	if stored, err := s.BackupRun(ctx, LocalServer, run.ID); err != nil || stored.Content != run.Content {
		t.Errorf("the restoration does not say that it is in the middle: %+v, %v", stored, err)
	}
	if got := half(LocalServer) + "|" + half(other.ID); got != "a b|" {
		t.Errorf("the volumes are %q", got)
	}
	// Another server can have a volume with the same name.
	if err := s.EndRestoring(ctx, other.ID, "a"); err != nil || half(LocalServer) != "a b" {
		t.Errorf("another server ended it: %q, %v", half(LocalServer), err)
	}
	if err := s.EndRestoring(ctx, LocalServer, "a"); err != nil || half(LocalServer) != "b" {
		t.Errorf("after one of them: %q, %v", half(LocalServer), err)
	}

	run.State = "failed"
	if err := s.UpdateBackupRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		ended := add(LocalServer)
		ended.State = "done"
		if err := s.UpdateBackupRun(ctx, ended); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ForgetBackupRuns(ctx, LocalServer, 1); err != nil {
		t.Fatal(err)
	}
	if runs, err := s.BackupRuns(ctx, LocalServer, 10); err != nil || len(runs) != 2 || runs[1].ID != run.ID || half(LocalServer) != "b" {
		t.Errorf("the history is %+v, %v, and the volumes %q", runs, err, half(LocalServer))
	}
	// Restoring it again takes the place of the one that failed.
	again := add(LocalServer)
	if err := s.StartRestoring(ctx, again, []string{"b"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBackupRun(ctx, LocalServer, run.ID); err != nil || half(LocalServer) != "b" {
		t.Errorf("deleting the first one left %q, %v", half(LocalServer), err)
	}
	if err := s.DeleteBackupRun(ctx, LocalServer, again.ID); err != nil || half(LocalServer) != "" {
		t.Errorf("deleting the one that has it left %q, %v", half(LocalServer), err)
	}
}
