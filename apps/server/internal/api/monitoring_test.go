package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/monitor"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

func TestAlertsAndTheirMessages(t *testing.T) {
	var (
		mu       sync.Mutex
		received []string
	)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		received = append(received, string(body))
		if r.URL.Path == "/broken" {
			http.Error(w, "the page of somebody else", http.StatusTeapot)
		}
	}))
	defer hook.Close()

	var watch *monitor.Service
	var notices *notify.Service
	p := newPanel(t, func(deps *Dependencies) { watch, notices = deps.Monitor, deps.Notify })
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)

	channel := map[string]any{
		"name": "Team", "kind": "webhook", "enabled": true, "language": "es", "kinds": []string{}, "allServers": true, "servers": []int64{},
		"settings": map[string]any{"url": hook.URL + "/broken", "signed": true}, "secret": "a key that nobody sees",
	}
	if got := p.do("POST", "/notifications/channels/test", channel, admin); got.Code != http.StatusBadGateway || got.code(t) != "notification.status" || strings.Contains(got.Body.String(), "somebody else") {
		t.Errorf("a webhook that fails: %d %s", got.Code, got.Body)
	}
	channel["settings"] = map[string]any{"url": hook.URL + "/alerts", "signed": true}
	created := p.do("POST", "/notifications/channels", channel, admin)
	var made NotificationChannel
	created.decode(t, &made)
	if created.Code != http.StatusCreated || !made.HasSecret || made.Settings.URL != hook.URL+"/alerts" || strings.Contains(created.Body.String(), "nobody sees") {
		t.Fatalf("a new channel: %d %s", created.Code, created.Body)
	}
	if got := p.do("POST", fmt.Sprintf("/notifications/channels/%d/test", made.ID), nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("a test: %d %s", got.Code, got.Body)
	}
	delete(channel, "secret")
	channel["name"] = "Everybody"
	if got := p.do("PUT", fmt.Sprintf("/notifications/channels/%d", made.ID), channel, admin); got.Code != http.StatusOK {
		t.Errorf("another name: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", "/notifications/telegram/chats", map[string]any{"secret": "x"}, admin); got.Code != http.StatusUnprocessableEntity {
		t.Errorf("the chats of nothing: %d %s", got.Code, got.Body)
	}

	// A container that stops by itself while the panel looks.
	if err := watch.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.engine.Add(docker.Container{Name: "shop", State: docker.StateExited, ExitCode: 3, FinishedAt: time.Now().Add(time.Second)})
	if err := watch.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := notices.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	last := received[len(received)-1]
	mu.Unlock()
	if !strings.Contains(last, "shop se detuvo") || !strings.Contains(last, `"event":"alerts"`) {
		t.Errorf("the webhook received %s", last)
	}

	var page AlertPage
	p.do("GET", "/alerts", nil, viewer).decode(t, &page)
	if len(page.Open) != 1 || page.Open[0].Kind != notify.ContainerStopped || page.Open[0].Subject != "shop" || page.Open[0].Facts["code"] != "3" || page.Open[0].EndedAt != nil || page.Next != 0 {
		t.Fatalf("the alerts are %+v", page)
	}
	silence := fmt.Sprintf("%s/alerts/%d/silence", here, page.Open[0].ID)
	if got := p.do("POST", silence, AlertSilence{Silent: true}, viewer); got.Code != http.StatusForbidden {
		t.Errorf("a viewer silenced an alert: %d", got.Code)
	}
	if got := p.do("POST", silence, AlertSilence{Silent: true}, operator); got.Code != http.StatusNoContent {
		t.Errorf("silencing an alert: %d %s", got.Code, got.Body)
	}
	p.do("GET", "/alerts?open=true", nil, viewer).decode(t, &page)
	if len(page.Open) != 1 || page.Open[0].SilencedBy != "operator@example.com" {
		t.Errorf("after the silence: %+v", page)
	}
	// Whoever has no role on the server does not know about it.
	if got := p.do("POST", "/users", NewUser{Email: "nobody@example.com", Password: testPassword}, admin); got.Code != http.StatusCreated {
		t.Fatalf("a user without roles: %d %s", got.Code, got.Body)
	}
	nobody := p.do("POST", "/auth/login", LoginRequest{Email: "nobody@example.com", Password: testPassword}, nil).caller(t)
	p.do("GET", "/alerts", nil, nobody).decode(t, &page)
	if len(page.Open)+len(page.Past) != 0 {
		t.Errorf("a user without roles sees %+v", page)
	}

	var rules []AlertRule
	got := p.do("PUT", "/alerts/rules", AlertRules{Rules: []AlertRule{{Kind: notify.ContainerStopped}}}, admin)
	got.decode(t, &rules)
	if got.Code != http.StatusOK || len(rules) != len(notify.Kinds) || rules[4].Enabled || !rules[5].Enabled {
		t.Errorf("the rules: %d %s", got.Code, got.Body)
	}
	if err := watch.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.do("GET", "/alerts", nil, viewer).decode(t, &page)
	if len(page.Open) != 0 || len(page.Past) != 1 || page.Past[0].EndedAt == nil {
		t.Errorf("after turning them off: %+v", page)
	}

	if got := p.do("DELETE", fmt.Sprintf("/notifications/channels/%d", made.ID), nil, admin); got.Code != http.StatusNoContent {
		t.Errorf("deleting the channel: %d %s", got.Code, got.Body)
	}
	for _, text := range []string{p.logs.String(), p.do("GET", "/audit", nil, admin).Body.String()} {
		if strings.Contains(text, "nobody sees") || strings.Contains(text, hook.URL) {
			t.Error("a log has the secret or the address of the webhook")
		}
	}
	entries := p.audit(admin, "?area=notifications")
	if len(entries) != 3 || entries[2].Action != "notifications.create" || !slices.Contains(entries[2].Facts, AuditDetail{Name: "channel", Value: "Team"}) {
		t.Errorf("the audit log has %+v", entries)
	}
}

func TestTheRulesOfTheContract(t *testing.T) {
	// The kinds are written by hand in a tag.
	var tags struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(New(Dependencies{}).OpenAPI(), &tags); err != nil {
		t.Fatal(err)
	}
	if got := tags.Components.Schemas["AlertRule"].Properties["kind"].Enum; !slices.Equal(got, notify.Kinds) {
		t.Errorf("the contract has %v, want %v", got, notify.Kinds)
	}
}

func TestHealthChecksOfTheAPI(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "something private") }))
	defer page.Close()
	var watch *monitor.Service
	p := newPanel(t, func(deps *Dependencies) { watch = deps.Monitor })
	admin := p.setup()
	_, operator := p.member(admin, "operator", rbac.Operator)
	_, viewer := p.member(admin, "viewer", rbac.Viewer)

	fields := HealthCheckFields{Name: "Shop", Kind: "http", Target: page.URL + "/health?key=abc", Every: 1, Timeout: 5, Text: "private", Tries: 3, Enabled: true}
	var visit HealthVisit
	got := p.do("POST", here+"/checks/test", HealthCheckDraft{HealthCheckFields: fields}, operator)
	got.decode(t, &visit)
	if got.Code != http.StatusOK || visit.Problem != "" || visit.Status != 200 || strings.Contains(got.Body.String(), "private") {
		t.Errorf("a test: %d %s", got.Code, got.Body)
	}
	var made HealthCheck
	got = p.do("POST", here+"/checks", fields, operator)
	got.decode(t, &made)
	if got.Code != http.StatusCreated || made.Private || made.CheckedAt != nil {
		t.Fatalf("a new health check: %d %s", got.Code, got.Body)
	}
	if err := watch.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	var checks []HealthCheck
	p.do("GET", here+"/checks", nil, operator).decode(t, &checks)
	if len(checks) != 1 || checks[0].State != "up" || checks[0].Day == nil || *checks[0].Day != 100 || checks[0].Target != fields.Target {
		t.Errorf("the health checks: %+v", checks)
	}
	// Who only sees does not read what can be a secret.
	checks = nil
	p.do("GET", here+"/checks", nil, viewer).decode(t, &checks)
	if checks[0].Target != page.URL+"/health" || checks[0].Text != "" {
		t.Errorf("a viewer sees %+v", checks[0])
	}
	var history HealthHistory
	p.do("GET", fmt.Sprintf("%s/checks/%d/history?last=month", here, made.ID), nil, viewer).decode(t, &history)
	if len(history.Points) != 1 || history.Points[0].Total != 1 || history.Step != 12*3600 {
		t.Errorf("the history: %+v", history)
	}
	// The one of another server does not exist here.
	if got := p.do("GET", here+"/checks/999/history", nil, viewer); got.Code != http.StatusNotFound || got.code(t) != "check.not_found" {
		t.Errorf("the history of nothing: %d %s", got.Code, got.Body)
	}

	// A private network is for who has access to the server.
	watch.Network = &outside.Network{}
	fields.Name, fields.Target = "Inside", "http://10.2.3.4/"
	if got := p.do("POST", here+"/checks", fields, operator); got.Code != http.StatusForbidden || got.code(t) != "check.private_address" {
		t.Errorf("an operator visits a private network: %d %s", got.Code, got.Body)
	}
	if got := p.do("POST", here+"/checks", fields, admin); got.Code != http.StatusCreated {
		t.Errorf("an administrator visits a private network: %d %s", got.Code, got.Body)
	}
	if got := p.do("DELETE", fmt.Sprintf("%s/checks/%d", here, made.ID), nil, operator); got.Code != http.StatusNoContent {
		t.Errorf("deleting it: %d %s", got.Code, got.Body)
	}
}

func TestTheHistoryOfAServer(t *testing.T) {
	var watch *monitor.Service
	p := newPanel(t, func(deps *Dependencies) { watch = deps.Monitor })
	admin := p.setup()
	_, viewer := p.member(admin, "viewer", rbac.Viewer)
	p.engine.StatsValue = docker.ContainerStats{MemoryBytes: 1234}
	p.engine.Add(docker.Container{Name: "shop"})
	if err := watch.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	var history UsageHistory
	p.do("GET", here+"/usage?last=hour&container=shop", nil, viewer).decode(t, &history)
	if len(history.Points) != 1 || history.Points[0].Memory == nil || *history.Points[0].Memory != 1234 || history.Step != 60 || history.To.Sub(history.From) < time.Hour {
		t.Errorf("the history of a container: %+v", history)
	}
	got := p.do("GET", here+"/usage?container=other", nil, viewer)
	got.decode(t, &history)
	if got.Code != http.StatusOK || len(history.Points) != 0 {
		t.Errorf("the history of nothing: %d %s", got.Code, got.Body)
	}
}
