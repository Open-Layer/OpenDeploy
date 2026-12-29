package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// NotificationSettings is what a way to notify needs, besides its secret. Each
// kind has its own fields, and the others are empty.
type NotificationSettings struct {
	Host      string   `json:"host,omitempty" maxLength:"253" example:"smtp.example.com" doc:"The server of email."`
	Port      int      `json:"port,omitempty" minimum:"0" maximum:"65535" example:"587"`
	Security  string   `json:"security,omitempty" enum:",tls,starttls,none" doc:"tls is encrypted from the start, and starttls after saying hello. A user and a password need one of them."`
	Username  string   `json:"username,omitempty" maxLength:"254"`
	From      string   `json:"from,omitempty" maxLength:"254" example:"panel@example.com"`
	To        []string `json:"to,omitempty" maxItems:"20" example:"ana@example.com"`
	Users     []int64  `json:"users,omitempty" maxItems:"20" doc:"The users of the panel that receive it, besides the addresses. Whoever cannot log in, or has no role on the server of an alert, does not receive it."`
	Chat      string   `json:"chat,omitempty" maxLength:"64" doc:"The number of a chat of Telegram, or the name of a channel as @alerts."`
	ChatTitle string   `json:"chatTitle,omitempty" maxLength:"64" doc:"How people know the chat."`
	URL       string   `json:"url,omitempty" maxLength:"2048" example:"https://example.com/alerts" doc:"Where the webhook goes."`
	Signed    bool     `json:"signed,omitempty" doc:"The webhook has a signature with the secret."`
}

// NotificationChannelFields is a way to notify that somebody writes.
type NotificationChannelFields struct {
	Name       string               `json:"name" minLength:"1" maxLength:"64" example:"Team"`
	Kind       string               `json:"kind" enum:"email,telegram,webhook" doc:"It cannot change later."`
	Enabled    bool                 `json:"enabled"`
	Language   string               `json:"language" enum:"en,es" doc:"The one of the messages."`
	Kinds      []string             `json:"kinds" maxItems:"20" doc:"The alerts that it receives, as in alerts/rules. Empty is all of them."`
	AllServers bool                 `json:"allServers"`
	Servers    []int64              `json:"servers" maxItems:"200" doc:"The servers that it is about, when they are not all."`
	Settings   NotificationSettings `json:"settings"`
}

// NotificationChannelDraft is a way to notify with its secret.
type NotificationChannelDraft struct {
	NotificationChannelFields
	Secret string `json:"secret,omitempty" maxLength:"1024" format:"password" doc:"The password of the email, the token of the bot, or the key of the signature. Without it, the way to notify keeps the one that it has, if it still goes to the same place. The API never returns it."`
}

// NotificationChannel is a way to notify.
type NotificationChannel struct {
	ID int64 `json:"id"`
	NotificationChannelFields
	HasSecret bool       `json:"hasSecret"`
	Problem   string     `json:"problem" doc:"Why the last message did not go out, or empty."`
	Detail    string     `json:"detail" doc:"What the other side said."`
	SentAt    *time.Time `json:"sentAt" doc:"When the last message went out."`
	FailedAt  *time.Time `json:"failedAt"`
	Waiting   int        `json:"waiting" doc:"How many messages wait. The panel tries them for one day."`
}

// NotificationTest is a way to notify to try before it is stored.
type NotificationTest struct {
	ID int64 `json:"id,omitempty" doc:"The one that somebody changes, or zero for a new one."`
	NotificationChannelDraft
}

// TelegramSearch is what the panel needs to find the chats of a bot.
type TelegramSearch struct {
	ID     int64  `json:"id,omitempty" doc:"The way to notify whose token to use, when there is no secret."`
	Secret string `json:"secret,omitempty" maxLength:"128" format:"password" doc:"The token of the bot."`
}

// TelegramChats are who wrote to a bot in the last day.
type TelegramChats struct {
	Bot   string         `json:"bot" doc:"The name of the bot."`
	Chats []TelegramChat `json:"chats"`
}

// TelegramChat is a conversation of a bot.
type TelegramChat struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind" doc:"private, group, supergroup or channel."`
}

type notificationInput struct {
	ID int64 `path:"id" doc:"The identifier of the way to notify."`
}

// sendTime is how long a test of a way to notify can take.
const sendTime = 45 * time.Second

func channelOf(c notify.Channel) NotificationChannel {
	out := NotificationChannel{
		ID: c.ID, NotificationChannelFields: NotificationChannelFields{
			Name: c.Name, Kind: c.Kind, Enabled: c.Enabled, Language: c.Language, Kinds: c.Kinds, AllServers: c.AllServers, Servers: c.Servers,
			Settings: NotificationSettings(c.Settings),
		},
		HasSecret: len(c.Secret) > 0, Problem: c.Problem, Detail: c.Detail, SentAt: moment(c.SentAt), FailedAt: moment(c.FailedAt), Waiting: c.Waiting,
	}
	if out.Kinds == nil {
		out.Kinds = []string{}
	}
	if out.Servers == nil {
		out.Servers = []int64{}
	}
	return out
}

func (d NotificationChannelDraft) draft() notify.Draft {
	return notify.Draft{
		Name: d.Name, Kind: d.Kind, Enabled: d.Enabled, Language: d.Language, Kinds: d.Kinds, AllServers: d.AllServers, Servers: d.Servers,
		Settings: notify.Settings(d.Settings), Secret: d.Secret,
	}
}

func (deps Dependencies) noteChannel(ctx context.Context, id int64) string {
	name := strconv.FormatInt(id, 10)
	if c, err := deps.Notify.Get(ctx, id); err == nil {
		name = c.Name
	}
	note(ctx, "channel", name)
	return name
}

func registerNotifications(reg *spec.Registry, deps Dependencies) {
	manage := string(rbac.NotificationsManage)
	reg.DeclareValues("alertKinds", notify.Kinds)

	spec.Handle(reg, spec.Operation{
		ID: "notifications.list", Method: http.MethodGet, Path: "/notifications/channels", Tag: tagNotifications, Permission: manage,
		Summary: "Lists the ways to notify.",
	}, func(ctx context.Context, _ *struct{}) ([]NotificationChannel, error) {
		found, err := deps.Notify.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]NotificationChannel, 0, len(found))
		for _, c := range found {
			out = append(out, channelOf(c))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "notifications.create", Method: http.MethodPost, Path: "/notifications/channels", Tag: tagNotifications, Permission: manage, Status: http.StatusCreated,
		Summary: "Adds a way to notify: email, Telegram or a webhook.",
		Description: "A webhook receives a JSON with `event`, `sentAt`, `text` and `alerts`. With a secret, the header `X-OpenDeploy-Signature` is " +
			"`sha256=` and the HMAC-SHA256 of the header `X-OpenDeploy-Timestamp`, a dot and the body, in hexadecimal.",
	}, func(ctx context.Context, in *struct{ Body NotificationChannelDraft }) (NotificationChannel, error) {
		note(ctx, "channel", in.Body.Name)
		made, err := deps.Notify.Save(ctx, 0, in.Body.draft())
		if err != nil {
			return NotificationChannel{}, err
		}
		deps.audit(ctx, "notification_channel.create", "channel", made.Name, "kind", made.Kind)
		return channelOf(made), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "notifications.try", Method: http.MethodPost, Path: "/notifications/channels/test", Tag: tagNotifications, Permission: manage, ReadOnly: true, Timeout: sendTime,
		Summary: "Sends a test with a way to notify, without storing it.",
	}, func(ctx context.Context, in *struct{ Body NotificationTest }) (spec.None, error) {
		return spec.None{}, deps.Notify.Try(ctx, in.Body.ID, in.Body.draft())
	})

	spec.Handle(reg, spec.Operation{
		ID: "notifications.update", Method: http.MethodPut, Path: "/notifications/channels/{id}", Tag: tagNotifications, Permission: manage,
		Summary:     "Changes a way to notify.",
		Description: "Another server or user of email, and another address of a webhook, need the secret again.",
	}, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" doc:"The identifier of the way to notify."`
		Body NotificationChannelDraft
	}) (NotificationChannel, error) {
		deps.noteChannel(ctx, in.ID)
		made, err := deps.Notify.Save(ctx, in.ID, in.Body.draft())
		if err != nil {
			return NotificationChannel{}, err
		}
		deps.audit(ctx, "notification_channel.update", "channel", made.Name, "kind", made.Kind)
		return channelOf(made), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "notifications.delete", Method: http.MethodDelete, Path: "/notifications/channels/{id}", Tag: tagNotifications, Permission: manage,
		Summary: "Deletes a way to notify, and the messages that it did not send.",
	}, func(ctx context.Context, in *notificationInput) (spec.None, error) {
		name := deps.noteChannel(ctx, in.ID)
		if err := deps.Notify.Delete(ctx, in.ID); err != nil {
			return spec.None{}, err
		}
		deps.audit(ctx, "notification_channel.delete", "channel", name)
		return spec.None{}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "notifications.test", Method: http.MethodPost, Path: "/notifications/channels/{id}/test", Tag: tagNotifications, Permission: manage, ReadOnly: true, Timeout: sendTime,
		Summary: "Sends a test with a way to notify, also when it is off.",
	}, func(ctx context.Context, in *notificationInput) (spec.None, error) {
		return spec.None{}, deps.Notify.Test(ctx, in.ID)
	})

	spec.Handle(reg, spec.Operation{
		ID: "notifications.telegramChats", Method: http.MethodPost, Path: "/notifications/telegram/chats", Tag: tagNotifications, Permission: manage, ReadOnly: true, Timeout: sendTime,
		Summary: "Lists who wrote to a bot of Telegram in the last day.",
	}, func(ctx context.Context, in *struct{ Body TelegramSearch }) (TelegramChats, error) {
		bot, chats, err := deps.Notify.Chats(ctx, in.Body.ID, in.Body.Secret)
		out := TelegramChats{Bot: bot, Chats: []TelegramChat{}}
		for _, c := range chats {
			out.Chats = append(out.Chats, TelegramChat(c))
		}
		return out, err
	})
}
