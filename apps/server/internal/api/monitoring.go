package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/monitor"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// UsageHistory is how much a server, or one of its containers, used.
type UsageHistory struct {
	Step        int                 `json:"step" doc:"The seconds of each point."`
	From        time.Time           `json:"from"`
	To          time.Time           `json:"to"`
	MemoryTotal int64               `json:"memoryTotal" doc:"The bytes of the server, or zero for a container."`
	DiskTotal   int64               `json:"diskTotal" doc:"The bytes of the disk where Docker keeps its data, or zero for a container."`
	Points      []UsageHistoryPoint `json:"points" doc:"From the oldest. The panel did not measure what is missing."`
}

// UsageHistoryPoint is a moment of a history. What nobody measured is null.
type UsageHistoryPoint struct {
	At        time.Time `json:"at"`
	CPU       *float64  `json:"cpu" doc:"The average, as a percentage: of all the processors for a server, and of one of them for a container."`
	CPUMax    *float64  `json:"cpuMax"`
	Memory    *int64    `json:"memory" doc:"The average, in bytes."`
	MemoryMax *int64    `json:"memoryMax"`
	Disk      *int64    `json:"disk" doc:"The bytes in use. A container has none."`
}

// Alert is a problem that the panel found.
type Alert struct {
	ID         int64             `json:"id"`
	Server     int64             `json:"server"`
	ServerName string            `json:"serverName" doc:"Empty for the server of the panel without a name."`
	Kind       string            `json:"kind" example:"server_disk" doc:"One of the kinds of alerts/rules."`
	Subject    string            `json:"subject" doc:"What it is about, as the name of a container." example:"shop-web-1"`
	Facts      map[string]string `json:"facts" doc:"What it says, as the percentage of a disk. The kind decides its names."`
	StartedAt  time.Time         `json:"startedAt"`
	EndedAt    *time.Time        `json:"endedAt" doc:"Null while the problem is there."`
	SilencedBy string            `json:"silencedBy" doc:"Who does not want to hear more about it, or empty."`
}

// AlertPage has the problems of now, and a part of the ones that ended.
type AlertPage struct {
	Open []Alert `json:"open" doc:"The ones of now, from the newest. Only the first part has them."`
	Past []Alert `json:"past" doc:"The ones that ended in the last 90 days, from the newest."`
	Next int64   `json:"next" doc:"What before needs for the part that follows, or zero when there is no more."`
}

// AlertSilence says whether somebody wants to hear about an alert.
type AlertSilence struct {
	Silent bool `json:"silent" doc:"With true, nobody receives more messages about it, also when it ends."`
}

// AlertRule says when there is an alert of a kind.
type AlertRule struct {
	Kind    string `json:"kind" enum:"server_cpu,server_memory,server_disk,server_offline,container_stopped,container_unhealthy,check_failed,certificate_ending,backup_failed,deploy_failed,image_outdated"`
	Enabled bool   `json:"enabled"`
	Limit   int    `json:"limit" minimum:"0" maximum:"99" doc:"A percentage, or a number of days for a certificate. Zero for a kind that has none."`
	Minutes int    `json:"minutes" minimum:"0" maximum:"60" doc:"How long it lasts before there is an alert. Zero for a kind that has none."`
}

// AlertRules are the rules that somebody changes.
type AlertRules struct {
	Rules []AlertRule `json:"rules" maxItems:"20"`
}

// HealthCheckFields is a health check that somebody writes.
type HealthCheckFields struct {
	Name           string `json:"name" minLength:"1" maxLength:"64" example:"Shop"`
	Kind           string `json:"kind" enum:"http,tcp" doc:"A page, or a port that accepts connections."`
	Target         string `json:"target" minLength:"1" maxLength:"2048" example:"https://shop.example.com/health" doc:"The address of a page, or a name and a port as db.example.com:5432. One of a private network needs the permission host.access."`
	Every          int    `json:"every" minimum:"1" maximum:"1440" doc:"The minutes between two visits."`
	Timeout        int    `json:"timeout" minimum:"1" maximum:"20" doc:"The seconds that it has to answer."`
	Status         int    `json:"status,omitempty" minimum:"0" maximum:"599" doc:"The status that the page has to have. Without it, any one from 200 to 299."`
	Text           string `json:"text,omitempty" maxLength:"256" doc:"A text that the page has to have, in its first MiB."`
	AnyCertificate bool   `json:"anyCertificate,omitempty" doc:"Accepts a certificate that nobody signed."`
	Tries          int    `json:"tries" minimum:"1" maximum:"10" doc:"How many times in a row it fails before there is an alert."`
	Enabled        bool   `json:"enabled"`
}

// HealthCheck is something that the panel visits again and again.
type HealthCheck struct {
	ID int64 `json:"id"`
	HealthCheckFields
	Private       bool       `json:"private" doc:"Its address is of a private network, and an administrator let the panel visit it."`
	State         string     `json:"state" enum:",up,down" doc:"Empty before the first visits."`
	Problem       string     `json:"problem" doc:"Why the last visit failed, or empty: name, timeout, certificate, connection, status, text, redirect, forbidden_address or private_address."`
	Answered      int        `json:"answered" doc:"The status of the last answer, or zero."`
	Took          int        `json:"took" doc:"The milliseconds of the last visit."`
	CheckedAt     *time.Time `json:"checkedAt"`
	ChangedAt     *time.Time `json:"changedAt" doc:"Since when it is in this state."`
	CertificateAt *time.Time `json:"certificateAt" doc:"When the certificate of the page ends."`
	Day           *float64   `json:"day" doc:"The percentage of the visits of the last day that went well."`
	Month         *float64   `json:"month" doc:"The same for the last 30 days."`
}

// HealthCheckDraft is a health check to try before it is stored.
type HealthCheckDraft struct {
	ID int64 `json:"id,omitempty" doc:"The health check that somebody changes, or zero for a new one."`
	HealthCheckFields
}

// HealthVisit is how one visit went.
type HealthVisit struct {
	Problem       string     `json:"problem" doc:"Empty when it went well."`
	Status        int        `json:"status" doc:"The status of the answer, or zero."`
	Took          int        `json:"took" doc:"Milliseconds."`
	CertificateAt *time.Time `json:"certificateAt"`
}

// HealthHistory is how the visits of a health check went.
type HealthHistory struct {
	Step   int                  `json:"step" doc:"The seconds of each point."`
	From   time.Time            `json:"from"`
	To     time.Time            `json:"to"`
	Points []HealthHistoryPoint `json:"points" doc:"From the oldest. There were no visits in what is missing."`
}

// HealthHistoryPoint joins the visits of a while.
type HealthHistoryPoint struct {
	At    time.Time `json:"at"`
	Total int       `json:"total"`
	Good  int       `json:"good"`
	Took  int       `json:"took" doc:"The average milliseconds of the good ones."`
}

type healthCheckInput struct {
	ID int64 `path:"id" doc:"The identifier of the health check."`
}

// alertPage is how many alerts that ended an answer has at most.
const alertPage = 100

func alertOf(a store.Alert, names map[int64]string) Alert {
	return Alert{
		ID: a.ID, Server: a.Server, ServerName: names[a.Server], Kind: a.Kind, Subject: a.Subject, Facts: a.Facts,
		StartedAt: a.StartedAt, EndedAt: moment(a.EndedAt), SilencedBy: a.SilencedBy,
	}
}

func rulesOf(rules []monitor.Rule) []AlertRule {
	out := make([]AlertRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, AlertRule(r))
	}
	return out
}

func (f HealthCheckFields) draft() monitor.CheckDraft {
	return monitor.CheckDraft{
		Name: f.Name, Kind: f.Kind, Target: f.Target, Every: f.Every, Timeout: f.Timeout, Status: f.Status, Text: f.Text,
		AnyCertificate: f.AnyCertificate, Tries: f.Tries, Enabled: f.Enabled,
	}
}

func shareOf(points map[int64]store.HealthPoint, id int64) *float64 {
	p := points[id]
	if p.Total == 0 {
		return nil
	}
	share := 100 * float64(p.Good) / float64(p.Total)
	return &share
}

func healthCheckOf(ctx context.Context, c store.HealthCheck, day, month map[int64]store.HealthPoint) HealthCheck {
	out := HealthCheck{
		ID: c.ID, HealthCheckFields: HealthCheckFields{
			Name: c.Name, Kind: c.Kind, Target: c.Target, Every: c.Every, Timeout: c.Timeout, Status: c.Status, Text: c.Text,
			AnyCertificate: c.AnyCertificate, Tries: c.Tries, Enabled: c.Enabled,
		},
		Private: c.Private, State: c.State, Problem: c.Problem, Answered: c.Answered, Took: int(c.Took.Milliseconds()),
		CheckedAt: moment(c.CheckedAt), ChangedAt: moment(c.ChangedAt), CertificateAt: moment(c.CertificateAt),
		Day: shareOf(day, c.ID), Month: shareOf(month, c.ID),
	}
	if !can(ctx, rbac.SecretsRead) {
		// An address can have a password after its path.
		out.Target, _, _ = strings.Cut(out.Target, "?")
		out.Text = ""
	}
	return out
}

func (deps Dependencies) noteCheck(ctx context.Context, id int64) {
	name := strconv.FormatInt(id, 10)
	if c, err := deps.Monitor.Store.HealthCheck(ctx, on(ctx).ID, id); err == nil {
		name = c.Name
	}
	note(ctx, "check", name)
}

func registerMonitoring(reg *spec.Registry, deps Dependencies) {
	read, manage := string(rbac.ResourcesRead), string(rbac.ChecksManage)

	spec.Handle(reg, spec.Operation{
		ID: "servers.usage", Method: http.MethodGet, Path: onServer + "/usage", Tag: tagServers, Permission: read,
		Summary:     "Returns how much the server used in the last hour, day or month.",
		Description: "The panel measures each minute, and keeps one day of it. After that it keeps 30 days with a point for each quarter of an hour.",
	}, func(ctx context.Context, in *struct {
		Last      string `query:"last" enum:"hour,day,month" doc:"Without it, the last day."`
		Container string `query:"container" maxLength:"256" doc:"The name of a container, for its history in the place of the one of the server."`
	}) (UsageHistory, error) {
		if in.Last == "" {
			in.Last = monitor.LastDay
		}
		series, step, points, err := deps.Monitor.Usage(ctx, on(ctx).ID, in.Container, in.Last)
		if err != nil {
			return UsageHistory{}, err
		}
		to := time.Now().UTC()
		out := UsageHistory{
			Step: int(step / time.Second), From: to.Add(-monitor.Length(in.Last)).Truncate(step), To: to,
			MemoryTotal: series.MemoryTotal, DiskTotal: series.DiskTotal, Points: make([]UsageHistoryPoint, 0, len(points)),
		}
		for _, p := range points {
			out.Points = append(out.Points, UsageHistoryPoint(p))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "alerts.list", Method: http.MethodGet, Path: "/alerts", Tag: tagAlerts, Permission: spec.Authenticated,
		Summary: "Lists the problems of the servers that the user has a role on.",
	}, func(ctx context.Context, in *struct {
		Before int64 `query:"before" minimum:"0" doc:"Only the ones that ended and are older than this one, as next says."`
		Open   bool  `query:"open" doc:"Only the ones of now."`
	}) (AlertPage, error) {
		_, visible := deps.readable(ctx)
		names, ids := map[int64]string{}, make([]int64, 0, len(visible))
		for _, server := range visible {
			names[server.ID] = server.View().Name
			ids = append(ids, server.ID)
		}
		limit := alertPage + 1
		if in.Open {
			limit = 0
		}
		open, past, err := deps.Monitor.Alerts(ctx, ids, in.Before, limit)
		if err != nil {
			return AlertPage{}, err
		}
		out := AlertPage{Open: []Alert{}, Past: []Alert{}}
		for _, a := range open {
			out.Open = append(out.Open, alertOf(a, names))
		}
		if len(past) > alertPage {
			past = past[:alertPage]
			out.Next = past[alertPage-1].ID
		}
		for _, a := range past {
			out.Past = append(out.Past, alertOf(a, names))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "alerts.silence", Method: http.MethodPost, Path: onServer + "/alerts/{id}/silence", Tag: tagAlerts, Permission: string(rbac.ResourcesWrite),
		Summary: "Stops the messages about an open alert, or lets them again.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the alert."`
		Body AlertSilence
	}) (spec.None, error) {
		note(ctx, "id", in.ID, "silent", in.Body.Silent)
		by := ""
		if in.Body.Silent {
			by = auth.PrincipalFrom(ctx).Email
		}
		return spec.None{}, deps.Monitor.Silence(ctx, on(ctx).ID, in.ID, by)
	})

	spec.Handle(reg, spec.Operation{
		ID: "alerts.rules", Method: http.MethodGet, Path: "/alerts/rules", Tag: tagAlerts, Permission: string(rbac.NotificationsManage),
		Summary: "Returns when there is an alert of each kind.",
	}, func(ctx context.Context, _ *struct{}) ([]AlertRule, error) {
		rules, err := deps.Monitor.Rules(ctx)
		return rulesOf(rules), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "alerts.setRules", Method: http.MethodPut, Path: "/alerts/rules", Tag: tagAlerts, Permission: string(rbac.NotificationsManage),
		Summary:     "Changes when there is an alert, on every server.",
		Description: "The kinds that are not in the request stay as they are. Turning one off ends its alerts without a message.",
	}, func(ctx context.Context, in *struct{ Body AlertRules }) ([]AlertRule, error) {
		changes := make([]monitor.Rule, 0, len(in.Body.Rules))
		for _, r := range in.Body.Rules {
			changes = append(changes, monitor.Rule(r))
		}
		rules, err := deps.Monitor.SetRules(ctx, changes)
		return rulesOf(rules), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "checks.list", Method: http.MethodGet, Path: onServer + "/checks", Tag: tagAlerts, Permission: read,
		Summary:     "Lists the health checks of the server.",
		Description: "Without the permission `secrets.read`, the addresses have nothing after their path, and the texts to look for are empty.",
	}, func(ctx context.Context, _ *struct{}) ([]HealthCheck, error) {
		checks, day, month, err := deps.Monitor.Checks(ctx, on(ctx).ID)
		if err != nil {
			return nil, err
		}
		out := make([]HealthCheck, 0, len(checks))
		for _, c := range checks {
			out = append(out, healthCheckOf(ctx, c, day, month))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "checks.create", Method: http.MethodPost, Path: onServer + "/checks", Tag: tagAlerts, Permission: manage, Status: http.StatusCreated,
		Summary:     "Adds a health check. The panel visits it from its own server.",
		Description: "The panel never says what the page has, only whether it works.",
	}, func(ctx context.Context, in *struct{ Body HealthCheckFields }) (HealthCheck, error) {
		note(ctx, "check", in.Body.Name)
		made, err := deps.Monitor.SaveCheck(ctx, on(ctx).ID, 0, in.Body.draft(), can(ctx, rbac.HostAccess))
		return healthCheckOf(ctx, made, nil, nil), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "checks.test", Method: http.MethodPost, Path: onServer + "/checks/test", Tag: tagAlerts, Permission: manage, ReadOnly: true, Timeout: serverTime,
		Summary: "Visits what a health check says, without storing it.",
	}, func(ctx context.Context, in *struct{ Body HealthCheckDraft }) (HealthVisit, error) {
		v, err := deps.Monitor.TryCheck(ctx, on(ctx).ID, in.Body.ID, in.Body.draft(), can(ctx, rbac.HostAccess), auth.PrincipalFrom(ctx).Email)
		return HealthVisit{Problem: v.Problem, Status: v.Status, Took: int(v.Took.Milliseconds()), CertificateAt: moment(v.CertificateAt)}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "checks.update", Method: http.MethodPut, Path: onServer + "/checks/{id}", Tag: tagAlerts, Permission: manage,
		Summary: "Changes a health check.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the health check."`
		Body HealthCheckFields
	}) (HealthCheck, error) {
		deps.noteCheck(ctx, in.ID)
		made, err := deps.Monitor.SaveCheck(ctx, on(ctx).ID, in.ID, in.Body.draft(), can(ctx, rbac.HostAccess))
		return healthCheckOf(ctx, made, nil, nil), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "checks.delete", Method: http.MethodDelete, Path: onServer + "/checks/{id}", Tag: tagAlerts, Permission: manage,
		Summary: "Deletes a health check and its history.",
	}, func(ctx context.Context, in *healthCheckInput) (spec.None, error) {
		deps.noteCheck(ctx, in.ID)
		return spec.None{}, deps.Monitor.DeleteCheck(ctx, on(ctx).ID, in.ID)
	})

	spec.Handle(reg, spec.Operation{
		ID: "checks.history", Method: http.MethodGet, Path: onServer + "/checks/{id}/history", Tag: tagAlerts, Permission: read,
		Summary: "Returns how the visits of a health check went in the last day or month.",
	}, func(ctx context.Context, in *struct {
		ID   int64  `path:"id" doc:"The identifier of the health check."`
		Last string `query:"last" enum:"day,month" doc:"Without it, the last day."`
	}) (HealthHistory, error) {
		if in.Last == "" {
			in.Last = monitor.LastDay
		}
		_, step, points, err := deps.Monitor.CheckHistory(ctx, on(ctx).ID, in.ID, in.Last == monitor.LastMonth)
		if err != nil {
			return HealthHistory{}, err
		}
		to := time.Now().UTC()
		out := HealthHistory{Step: int(step / time.Second), From: to.Add(-monitor.Length(in.Last)).Truncate(step), To: to, Points: make([]HealthHistoryPoint, 0, len(points))}
		for _, p := range points {
			out.Points = append(out.Points, HealthHistoryPoint{At: p.At, Total: p.Total, Good: p.Good, Took: int(p.Took.Milliseconds())})
		}
		return out, nil
	})
}
