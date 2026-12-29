package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// checkFacts looks for something in the audit log that the interface has no text
// for. It runs at the end of every test of the API.
func checkFacts(t *testing.T, recorder *audit.Recorder) {
	t.Helper()
	entries, err := recorder.List(context.Background(), store.AuditFilter{Limit: 10_000})
	if err != nil {
		t.Errorf("the audit log cannot be read: %v", err)
	}
	for _, entry := range entries {
		for _, fact := range entry.Facts {
			if !slices.Contains(audit.Facts, fact.Name) {
				t.Errorf("%s says %q, which is not in audit.Facts", entry.Action, fact.Name)
			}
			if strings.Contains(fact.Value, testPassword) {
				t.Errorf("%s has a password in %q", entry.Action, fact.Name)
			}
		}
	}
}

func (p *panel) audit(as *caller, query string) []AuditEntry {
	p.t.Helper()
	got := p.do("GET", "/audit"+query, nil, as)
	if got.Code != http.StatusOK {
		p.t.Fatalf("the audit log answered %d: %s", got.Code, got.Body)
	}
	var page AuditPage
	got.decode(p.t, &page)
	return page.Entries
}

// Whoever asks chooses the names of the fields and the numbers of the servers.
// With another one each time, there would be another entry each time.
func TestNobodyWritesInTheAuditLog(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "vera", rbac.Viewer)
	_, operator := p.member(admin, "oscar", rbac.Operator)
	long := strings.Repeat("A", 100_000)
	for i := range 20 {
		field := fmt.Sprintf("hunter%d%s", i, long)
		p.do("POST", "/auth/login", map[string]int{field: 1}, nil)
		p.do("PATCH", "/account", map[string]int{field: 1}, viewer)
		p.do("GET", fmt.Sprintf("/servers/%d/containers", 500+i), nil, viewer)
		p.do("POST", here+"/stacks", map[string]string{"name": "shop", "variables": "", "file": fmt.Sprintf("services:\n  web:\n    image: nginx:1.29\n    hunter%d-is-the-password: x\n", i)}, operator)
	}
	want := map[string]string{"auth.login": "request.invalid", "account.update": "request.invalid", "stacks.create": "stack.invalid_file", audit.ActionRead: "server.not_found"}
	for _, entry := range p.audit(admin, "?problems=true") {
		if entry.Code != want[entry.Action] || entry.Times != 20 || strings.Contains(fmt.Sprint(entry), "hunter") {
			t.Errorf("%s: %d times, %.100s", entry.Action, entry.Times, entry.Code)
		}
		delete(want, entry.Action)
	}
	if len(want) != 0 {
		t.Errorf("the log does not have %v", want)
	}
}

func factOf(e AuditEntry, name string) string {
	for _, fact := range e.Facts {
		if fact.Name == name {
			return fact.Value
		}
	}
	return ""
}

// TestEveryChangeIsAudited calls every operation, and looks for the ones that
// change something. An operation that is not GET and changes nothing has to be
// in the short list of this test.
func TestEveryChangeIsAudited(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	readOnly := []string{"backupPlaces.check", "backupPlaces.createKey", "checks.test", "notifications.telegramChats", "notifications.test", "notifications.try", "panel.check", "registries.check", "repositories.inspect", "servers.check", "stacks.check"}
	var found []string
	for _, op := range p.reg.Operations() {
		if op.Method != http.MethodGet && !op.Changes() {
			found = append(found, op.ID)
		}
		if op.Changes() && op.ID != "auth.logout" {
			p.send(op, admin)
		}
	}
	slices.Sort(found)
	if !slices.Equal(found, readOnly) {
		t.Errorf("the operations that say that they change nothing are %v, want %v", found, readOnly)
	}
	seen := map[string]bool{}
	entries, err := p.store.Audit(context.Background(), store.AuditFilter{Limit: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		seen[entry.Action] = true
	}
	for _, op := range p.reg.Operations() {
		if op.Changes() && op.ID != "auth.logout" && !seen[op.ID] {
			t.Errorf("%s changes something and is not in the audit log", op.ID)
		}
		if !op.Changes() && seen[op.ID] {
			t.Errorf("%s changes nothing and is in the audit log", op.ID)
		}
	}
}

func TestTheAuditLog(t *testing.T) {
	p := newPanel(t)
	admin := p.setup()
	_, viewer := p.member(admin, "vera", rbac.Viewer)
	p.engine.Add(docker.Container{ID: "c0ffee", Name: "shop-web", State: "running"})

	p.do("POST", here+"/containers/c0ffee/stop", nil, admin)
	p.do("POST", here+"/containers/c0ffee/stop", nil, viewer)
	p.do("GET", here+"/containers", nil, viewer)
	p.do("GET", "/users", nil, viewer)
	for range 3 {
		p.do("POST", "/auth/login", LoginRequest{Email: "vera@example.com", Password: "not the password"}, nil)
	}
	p.do("POST", "/auth/login", LoginRequest{Email: "somebody-else@example.com", Password: "not the password"}, nil)
	p.do("POST", here+"/containers/c0ffee/stop", nil, nil)

	entries := p.audit(admin, "")
	type line struct{ action, outcome, user, code string }
	var got []line
	for _, e := range entries {
		got = append(got, line{e.Action, e.Outcome, e.User, e.Code})
	}
	want := []line{
		{"auth.login", "refused", "", "auth.invalid_credentials"},
		{"auth.login", "refused", "vera@example.com", "auth.invalid_credentials"},
		{"access.read", "refused", "vera@example.com", "auth.forbidden"},
		{"containers.stop", "refused", "vera@example.com", "auth.forbidden"},
		{"containers.stop", "done", "root@example.com", ""},
		{"auth.login", "done", "vera@example.com", ""},
		{"users.create", "done", "root@example.com", ""},
		{"setup.create", "done", "root@example.com", ""},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the audit log is\n%v\nwant\n%v", got, want)
	}
	if entries[1].Times != 3 || entries[1].Known || !entries[2].Known {
		t.Errorf("three wrong passwords: %+v; a user that is known: %+v", entries[1], entries[2])
	}
	if factOf(entries[2], "operation") != "users.list" {
		t.Errorf("the refused request does not say what it was: %+v", entries[2])
	}
	// The one that worked knows the name, and the refused one only what the
	// request said.
	if factOf(entries[4], "container") != "shop-web" || factOf(entries[3], "id") != "c0ffee" || entries[4].Server != store.LocalServer || entries[4].Remote == "" {
		t.Errorf("the containers: %+v, %+v", entries[4], entries[3])
	}
	if factOf(entries[6], "user") != "vera@example.com" {
		t.Errorf("the new user: %+v", entries[6])
	}

	// Its filters, and its pages.
	for query, want := range map[string]int{
		"?user=vera@example.com": 4, "?area=containers": 2, "?area=container": 0, "?problems=true": 4, "?server=1": 2, "?server=9": 0, "?area=%25": 0,
		"?from=2999-01-01T00:00:00Z": 0, "?to=2999-01-01T00:00:00Z": 8, "?to=2001-01-01T00:00:00Z": 0, "?problems=true&user=vera@example.com&area=auth": 1,
	} {
		if got := p.audit(admin, query); len(got) != want {
			t.Errorf("%s has %d entries, want %d", query, len(got), want)
		}
	}
	var page AuditPage
	p.do("GET", "/audit?limit=3", nil, admin).decode(t, &page)
	if len(page.Entries) != 3 || page.Next != page.Entries[2].ID {
		t.Fatalf("the first page: %+v", page)
	}
	if rest := p.audit(admin, "?before="+strconv.FormatInt(page.Next, 10)); len(rest) != 5 || rest[0].ID >= page.Next {
		t.Errorf("the second page has %d entries", len(rest))
	}
	if refused := p.do("GET", "/audit", nil, viewer); refused.Code != http.StatusForbidden {
		t.Errorf("a viewer read the audit log: %d", refused.Code)
	}
	var people AuditPeople
	p.do("GET", "/audit/people", nil, admin).decode(t, &people)
	if !slices.Equal(people.Users, []string{"root@example.com", "vera@example.com"}) {
		t.Errorf("the people are %v", people.Users)
	}
}
