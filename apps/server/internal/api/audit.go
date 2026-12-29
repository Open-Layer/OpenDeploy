package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// auditPage is how many entries of the audit log an answer has at most.
const auditPage = 200

// AuditDetail is one thing that an entry of the audit log says.
type AuditDetail struct {
	Name  string `json:"name" example:"container"`
	Value string `json:"value" example:"shop-web-1"`
}

// AuditEntry is something that somebody did, or tried to do.
type AuditEntry struct {
	ID         int64         `json:"id"`
	At         time.Time     `json:"at"`
	LastAt     time.Time     `json:"lastAt" doc:"The last time, when the same problem repeated."`
	Times      int           `json:"times" doc:"How many times the same problem repeated in one hour."`
	Action     string        `json:"action" example:"containers.stop" doc:"The operation of the API. \"access.read\" is seeing something without permission, and \"access.recover\" the command that gives a new password on the server."`
	Outcome    string        `json:"outcome" enum:"done,refused,failed"`
	Code       string        `json:"code" doc:"The code of the error, or empty. The one of a field has its name before, as days.too_large."`
	User       string        `json:"user" doc:"The email of who did it. It can be empty."`
	Known      bool          `json:"known" doc:"Whether the panel knew that it was that user. If not, the name is the account that somebody tried to use."`
	Token      string        `json:"token" doc:"The name of the token that did it, or empty."`
	Remote     string        `json:"remote" doc:"The address that it came from."`
	Server     int64         `json:"server" doc:"Zero when it is about none."`
	ServerName string        `json:"serverName" doc:"The name that the server had then."`
	Facts      []AuditDetail `json:"facts" doc:"What it was about."`
}

// AuditPage is a part of the audit log, from the newest to the oldest.
type AuditPage struct {
	Entries []AuditEntry `json:"entries"`
	Next    int64        `json:"next" doc:"What before needs for the part that follows, or zero when there is no more."`
}

// AuditPeople are the names that the audit log can be filtered by.
type AuditPeople struct {
	Users []string `json:"users" doc:"Also the ones of users that do not exist anymore."`
}

// note says in the audit log what a request is about, when the log of the panel
// does not need it.
func note(ctx context.Context, pairs ...any) { audit.From(ctx).Note(pairs...) }

// The names of these are the ones that people know, and not the identifiers that
// the interface sends. After deleting something nobody could look for them. What
// cannot be found is noted as the request says it.

func noteContainer(ctx context.Context, id string) string {
	if c, err := on(ctx).Engine.Container(ctx, id); err == nil {
		id = c.Name
	}
	note(ctx, "container", id)
	return id
}

func noteNetwork(ctx context.Context, id string) string {
	if n, err := on(ctx).Engine.Network(ctx, id); err == nil {
		id = n.Name
	}
	note(ctx, "network", id)
	return id
}

func noteImage(ctx context.Context, id string) string {
	if strings.HasPrefix(id, "sha256:") {
		if i, err := on(ctx).Engine.Image(ctx, id); err == nil && len(i.Tags) > 0 {
			id = i.Tags[0]
		}
	}
	note(ctx, "image", id)
	return id
}

func (deps Dependencies) notePlace(ctx context.Context, id int64) string {
	name := strconv.FormatInt(id, 10)
	if p, err := deps.Places.Get(ctx, id); err == nil {
		name = p.Name
	}
	note(ctx, "place", name)
	return name
}

func notePlan(ctx context.Context, id int64) string {
	name := strconv.FormatInt(id, 10)
	if plans, err := on(ctx).Backups.Plans(ctx); err == nil {
		for _, p := range plans {
			if p.ID == id {
				name = p.Name
			}
		}
	}
	note(ctx, "backup", name)
	return name
}

func noteRun(ctx context.Context, id int64) string {
	name := ""
	if run, err := on(ctx).Backups.Run(ctx, id); err == nil {
		name = run.PlanName
	}
	note(ctx, "backup", name, "copy", id)
	return name
}

// names returns the names of a certificate, or its identifier.
func (in *certificateInput) names(ctx context.Context) any {
	var names any = in.ID
	if all, err := on(ctx).Proxy.Certificates(ctx); err == nil {
		for _, c := range all {
			if c.ID == in.ID {
				names = c.Names
			}
		}
	}
	note(ctx, "names", names)
	return names
}

// audit writes a security event to the log, with the user of the request, and
// says the same in the audit log.
func (deps Dependencies) audit(ctx context.Context, event string, attrs ...any) {
	note(ctx, attrs...)
	if deps.Log == nil {
		return
	}
	user := ""
	if principal := auth.PrincipalFrom(ctx); principal != nil {
		user = principal.Email
		if principal.Token != "" {
			attrs = append(attrs, "token", principal.Token)
		}
		if principal.Server != 0 {
			attrs = append(attrs, "server", principal.Server)
		}
	}
	deps.Log.InfoContext(ctx, "security event", append([]any{"event", event, "user", user}, attrs...)...)
}

// auditActions lists what the entries of the audit log can be about, and their
// areas.
func auditActions(reg *spec.Registry) (actions, areas []string) {
	actions = []string{audit.ActionRead, audit.ActionRecover, audit.ActionTerminal, audit.ActionServerTerminal, audit.ActionFile, audit.ActionDownload}
	for _, op := range reg.Operations() {
		if op.Changes() {
			actions = append(actions, op.ID)
		}
	}
	slices.Sort(actions)
	for _, action := range actions {
		area, _, _ := strings.Cut(action, ".")
		areas = append(areas, area)
	}
	return actions, slices.Compact(areas)
}

func registerAudit(reg *spec.Registry, deps Dependencies) {
	read := string(rbac.AuditRead)

	spec.Handle(reg, spec.Operation{
		ID: "audit.list", Method: http.MethodGet, Path: "/audit", Tag: tagAudit, Permission: read,
		Summary:     "Returns what people did in the panel, and what the panel refused.",
		Description: "The entries are from the newest to the oldest, and stay for one year. A repeated problem is one entry.",
	}, func(ctx context.Context, in *struct {
		User     string `query:"user" maxLength:"64" doc:"Only what this user did."`
		Server   int64  `query:"server" doc:"Only what was about this server."`
		Area     string `query:"area" maxLength:"64" example:"containers" doc:"Only the actions of a kind: what they have before the dot."`
		Problems bool   `query:"problems" doc:"Only what the panel refused, and what failed."`
		From     string `query:"from" format:"date-time" doc:"Only what happened from this moment on."`
		To       string `query:"to" format:"date-time" doc:"Only what happened before this moment."`
		Before   int64  `query:"before" minimum:"0" doc:"Only what is older than this entry, as next says."`
		Limit    int    `query:"limit" minimum:"0" maximum:"200" doc:"How many entries to return at most. Zero, or nothing, is 200."`
	}) (AuditPage, error) {
		filter := store.AuditFilter{User: in.User, Server: in.Server, Area: in.Area, Problems: in.Problems, Before: in.Before}
		var err error
		if filter.From, err = sinceFrom(in.From); err != nil {
			return AuditPage{}, err
		}
		if filter.To, err = sinceFrom(in.To); err != nil {
			return AuditPage{}, err
		}
		size := in.Limit
		if size == 0 {
			size = auditPage
		}
		// One more says whether there is another page.
		filter.Limit = size + 1
		entries, err := deps.Audit.List(ctx, filter)
		if err != nil {
			return AuditPage{}, err
		}
		page := AuditPage{Entries: []AuditEntry{}}
		if len(entries) > size {
			entries = entries[:size]
			page.Next = entries[size-1].ID
		}
		for _, e := range entries {
			facts := make([]AuditDetail, 0, len(e.Facts))
			for _, fact := range e.Facts {
				facts = append(facts, AuditDetail{Name: fact.Name, Value: fact.Value})
			}
			page.Entries = append(page.Entries, AuditEntry{
				ID: e.ID, At: e.At, LastAt: e.LastAt, Times: e.Times, Action: e.Action, Outcome: e.Outcome, Code: e.Code,
				User: e.User, Known: e.Known, Token: e.Token, Remote: e.Remote, Server: e.Server, ServerName: e.ServerName, Facts: facts,
			})
		}
		return page, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "audit.people", Method: http.MethodGet, Path: "/audit/people", Tag: tagAudit, Permission: read,
		Summary: "Returns the names of who is in the audit log.",
	}, func(ctx context.Context, _ *struct{}) (AuditPeople, error) {
		names, err := deps.Audit.People(ctx)
		return AuditPeople{Users: list(names)}, err
	})
}
