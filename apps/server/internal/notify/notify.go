// Package notify tells people about the alerts of the panel, by email, through
// Telegram, or with a webhook.
//
// See docs/adr/0015-monitoring-and-notifications.md.
package notify

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// The ways to notify.
const (
	KindEmail    = "email"
	KindTelegram = "telegram"
	KindWebhook  = "webhook"
)

// How the connection with a server of email is encrypted.
const (
	// SecurityTLS is from the start, and SecurityStartTLS after saying hello.
	SecurityTLS      = "tls"
	SecurityStartTLS = "starttls"
	SecurityNone     = "none"
)

const (
	telegramAPI = "https://api.telegram.org"

	maxName     = 64
	maxAddress  = 254
	maxURL      = 2048
	maxTo       = 20
	maxChannels = 50

	// lookEvery is how often the panel looks for messages to send again, and
	// patience how long it tries one.
	lookEvery = 15 * time.Second
	patience  = 24 * time.Hour
)

// waits is how long the panel waits before it tries a message again.
var waits = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 30 * time.Minute, time.Hour}

var (
	tokenPattern = regexp.MustCompile(`^[0-9]{4,20}:[A-Za-z0-9_-]{20,100}$`)
	chatPattern  = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$`)
)

// Settings is what a way to notify needs, besides its secret. Each kind has its
// own fields.
type Settings struct {
	// Host, Port, Security, Username, From, To and Users are of an email. Users are
	// the ones of the panel that receive it, besides the addresses.
	Host     string   `json:"host,omitempty"`
	Port     int      `json:"port,omitempty"`
	Security string   `json:"security,omitempty"`
	Username string   `json:"username,omitempty"`
	From     string   `json:"from,omitempty"`
	To       []string `json:"to,omitempty"`
	Users    []int64  `json:"users,omitempty"`
	// Chat is where a bot of Telegram writes, and ChatTitle its name.
	Chat      string `json:"chat,omitempty"`
	ChatTitle string `json:"chatTitle,omitempty"`
	// URL is the one of a webhook, and Signed says that it has a secret.
	URL    string `json:"url,omitempty"`
	Signed bool   `json:"signed,omitempty"`
}

// purpose is what the secret of some settings is for. It has the place where it
// goes, so nobody can send it to another one by changing the database.
func (s Settings) purpose(kind string) string {
	switch kind {
	case KindEmail:
		return "notifications:email:" + s.Username + "@" + s.Host + ":" + strconv.Itoa(s.Port)
	case KindWebhook:
		return "notifications:webhook:" + s.URL
	}
	return "notifications:telegram"
}

// Draft is a way to notify that somebody writes.
type Draft struct {
	Name       string
	Kind       string
	Enabled    bool
	Language   string
	Kinds      []string
	AllServers bool
	Servers    []int64
	Settings   Settings
	// Secret is the password, the token or the key of the signature. Empty is
	// the one that it has, if it still goes to the same place.
	Secret string
}

// Channel is a way to notify as people see it.
type Channel struct {
	store.Channel
	Settings Settings
}

// Options is what the service needs.
type Options struct {
	Store   *store.Store
	Box     *secrets.Box
	Log     *slog.Logger
	Network *outside.Network
	// UserAgent is how the panel presents itself to a webhook.
	UserAgent string

	// The others are only for the tests.
	Now         func() time.Time
	Roots       *x509.CertPool
	TelegramAPI string
}

// Service keeps the ways to notify, and sends their messages.
type Service struct {
	Options
	wake chan struct{}
	// changing makes the changes one at a time.
	changing sync.Mutex
}

// New returns the notifications of a panel. Nothing goes out until Run.
func New(options Options) *Service {
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Service{Options: options, wake: make(chan struct{}, 1)}
}

func noChannel() error {
	return spec.NotFound("notification.not_found", "there is no such way to notify")
}

func channelOf(stored store.Channel) (Channel, error) {
	out := Channel{Channel: stored}
	if err := json.Unmarshal([]byte(stored.Settings), &out.Settings); err != nil {
		return out, fmt.Errorf("notify: the settings of %d cannot be read: %w", stored.ID, err)
	}
	return out, nil
}

// List returns the ways to notify, by name.
func (s *Service) List(ctx context.Context) ([]Channel, error) {
	stored, err := s.Store.Channels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Channel, 0, len(stored))
	for _, one := range stored {
		channel, err := channelOf(one)
		if err != nil {
			return nil, err
		}
		out = append(out, channel)
	}
	return out, nil
}

// Get returns a way to notify.
func (s *Service) Get(ctx context.Context, id int64) (Channel, error) {
	stored, err := s.Store.Channel(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return Channel{}, noChannel()
	}
	if err != nil {
		return Channel{}, err
	}
	return channelOf(stored)
}

// Delete forgets a way to notify.
func (s *Service) Delete(ctx context.Context, id int64) error {
	err := s.Store.DeleteChannel(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return noChannel()
	}
	return err
}

type problems []spec.FieldError

func (p *problems) add(field, code, detail string) {
	*p = append(*p, spec.FieldError{Field: field, Code: code, Detail: detail})
}

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: p}
}

func printable(text string, limit int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

// address says whether a text is an address of email, and nothing more.
func address(text string) bool {
	parsed, err := mail.ParseAddress(text)
	return err == nil && parsed.Name == "" && parsed.Address == text && len(text) <= maxAddress &&
		!strings.ContainsFunc(text, func(r rune) bool { return r <= ' ' || r >= 0x7f || strings.ContainsRune(`"<>(),;:\[]`, r) })
}

// check cleans the settings of a kind, and says what is wrong with them.
func (s Settings) check(kind string, wrong *problems) Settings {
	switch kind {
	case KindEmail:
		s = Settings{Host: strings.ToLower(strings.TrimSpace(s.Host)), Port: s.Port, Security: s.Security, Username: strings.TrimSpace(s.Username), From: strings.TrimSpace(s.From), To: s.To, Users: s.Users}
		if !remote.ValidHost(s.Host) {
			wrong.add("host", "invalid_format", "it is a name or an IP address, without a protocol or a port")
		}
		if s.Port < 1 || s.Port > 65535 {
			wrong.add("port", "invalid_format", "it is a number from 1 to 65535")
		}
		if !printable(s.Username, maxAddress) {
			wrong.add("username", "invalid_format", "it is not the name of a user")
		}
		if s.Security != SecurityTLS && s.Security != SecurityStartTLS && s.Security != SecurityNone {
			wrong.add("security", "not_allowed", "there is no such encryption")
		} else if s.Security == SecurityNone && s.Username != "" {
			wrong.add("security", "not_secure", "a password needs an encrypted connection")
		}
		if !address(s.From) {
			wrong.add("from", "invalid_format", "it is an address as panel@example.com")
		}
		to := []string{}
		for _, one := range s.To {
			if one = strings.TrimSpace(one); one != "" && !slices.Contains(to, one) {
				to = append(to, one)
			}
		}
		s.To = to
		if len(s.Users) > maxTo {
			wrong.add("users", "too_many", fmt.Sprintf("it accepts at most %d users", maxTo))
		}
		switch {
		case len(to) == 0 && len(s.Users) == 0:
			wrong.add("to", "required", "somebody has to receive it")
		case len(to) > maxTo:
			wrong.add("to", "too_many", fmt.Sprintf("it accepts at most %d addresses", maxTo))
		case slices.ContainsFunc(to, func(one string) bool { return !address(one) }):
			wrong.add("to", "invalid_format", "one of them is not an address as ana@example.com")
		}
	case KindTelegram:
		s = Settings{Chat: strings.TrimSpace(s.Chat), ChatTitle: strings.TrimSpace(s.ChatTitle)}
		if !chatPattern.MatchString(s.Chat) {
			wrong.add("chat", "invalid_format", "it is the number of a chat, or the name of a channel as @alerts")
		}
		if !printable(s.ChatTitle, maxName) {
			s.ChatTitle = ""
		}
	case KindWebhook:
		s = Settings{URL: strings.TrimSpace(s.URL), Signed: s.Signed}
		parsed, err := url.Parse(s.URL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || !printable(s.URL, maxURL) {
			wrong.add("url", "invalid_format", "it is an address as https://example.com/alerts")
		}
	default:
		wrong.add("kind", "not_allowed", "there is no such way to notify")
	}
	return s
}

// ready is a way to notify with its secret.
type ready struct {
	store.Channel
	settings Settings
	secret   string
}

// prepare checks a draft, and completes it with the secret that it already has.
// id is zero for a new one.
func (s *Service) prepare(ctx context.Context, id int64, draft Draft) (ready, error) {
	var (
		wrong problems
		old   Channel
	)
	if id != 0 {
		var err error
		if old, err = s.Get(ctx, id); err != nil {
			return ready{}, err
		}
		draft.Kind = old.Kind
	}
	draft.Name = strings.TrimSpace(draft.Name)
	if draft.Name == "" || !printable(draft.Name, maxName) {
		wrong.add("name", "invalid_format", fmt.Sprintf("it needs a name of at most %d characters", maxName))
	}
	if !slices.Contains(Languages, draft.Language) {
		wrong.add("language", "not_allowed", "the messages do not have this language")
	}
	for _, kind := range draft.Kinds {
		if !slices.Contains(Kinds, kind) {
			wrong.add("kinds", "not_allowed", "there is no such alert")
			break
		}
	}
	if !draft.AllServers && len(draft.Servers) == 0 {
		wrong.add("servers", "required", "choose a server, or all of them")
	}
	settings := draft.Settings.check(draft.Kind, &wrong)
	for _, id := range settings.Users {
		if user, err := s.Store.User(ctx, id); errors.Is(err, store.ErrNotFound) {
			wrong.add("users", "not_found", "one of them does not exist")
		} else if err != nil {
			return ready{}, err
		} else if !address(user.Email) {
			wrong.add("users", "no_email", "one of them has no address yet")
		}
	}
	out := ready{settings: settings, secret: draft.Secret, Channel: store.Channel{
		ID: id, Name: draft.Name, Kind: draft.Kind, Enabled: draft.Enabled, Language: draft.Language,
		Kinds: draft.Kinds, AllServers: draft.AllServers, Servers: draft.Servers,
	}}
	needed := draft.Kind == KindTelegram || draft.Kind == KindEmail && settings.Username != "" || draft.Kind == KindWebhook && settings.Signed
	switch {
	case !needed:
		out.secret = ""
	case out.secret == "" && len(old.Secret) > 0 && old.Settings.purpose(old.Kind) == settings.purpose(draft.Kind):
		var err error
		if out.secret, err = s.Box.Open(old.Secret, settings.purpose(draft.Kind)); err != nil {
			wrong.add("secret", "lost", "the panel lost the key that opens it: write it again")
		}
	case out.secret == "":
		wrong.add("secret", "required", "it needs its password, its token or its key")
	case draft.Kind == KindTelegram && !tokenPattern.MatchString(out.secret):
		wrong.add("secret", "invalid_format", "it is a token as 123456:ABC-DEF")
	case !printable(out.secret, 1024):
		wrong.add("secret", "invalid_format", "it has something that cannot be written")
	}
	return out, wrong.err()
}

// Save stores a way to notify. id is zero for a new one.
func (s *Service) Save(ctx context.Context, id int64, draft Draft) (Channel, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	made, err := s.prepare(ctx, id, draft)
	if err != nil {
		return Channel{}, err
	}
	if id == 0 {
		all, err := s.Store.Channels(ctx)
		if err != nil {
			return Channel{}, err
		}
		if len(all) >= maxChannels {
			return Channel{}, spec.Conflict("notification.too_many", fmt.Sprintf("there are %d ways to notify, and no more fit", maxChannels))
		}
	}
	if made.secret != "" {
		if made.Secret, err = s.Box.Close(made.secret, made.settings.purpose(made.Kind)); err != nil {
			return Channel{}, err
		}
	}
	settings, err := json.Marshal(made.settings)
	if err != nil {
		return Channel{}, err
	}
	made.Channel.Settings = string(settings)
	stored, err := s.Store.SetChannel(ctx, made.Channel)
	switch {
	case errors.Is(err, store.ErrChannelName):
		return Channel{}, spec.Conflict("notification.name_taken", "another way to notify has this name")
	case errors.Is(err, store.ErrNoServer):
		return Channel{}, spec.Invalid("servers", "not_found", "there is no such server")
	case errors.Is(err, store.ErrNotFound):
		return Channel{}, noChannel()
	case err != nil:
		return Channel{}, err
	}
	s.look()
	return channelOf(stored)
}

// Explain turns a Failure into the error that a person sees.
func Explain(err error) error {
	var failure *Failure
	if !errors.As(err, &failure) {
		return err
	}
	return &spec.Error{Status: http.StatusBadGateway, Code: "notification." + failure.Problem, Detail: failure.Detail, Err: err, Quiet: true}
}

// Try sends a test with a draft, and stores nothing.
func (s *Service) Try(ctx context.Context, id int64, draft Draft) error {
	made, err := s.prepare(ctx, id, draft)
	if err != nil {
		return err
	}
	return Explain(s.sendTo(ctx, made.Kind, made.Language, made.settings, made.secret, message{Test: true}))
}

// Test sends a test with a way to notify, also when it is off.
func (s *Service) Test(ctx context.Context, id int64) error {
	channel, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	err = s.deliver(ctx, channel, message{Test: true})
	s.note(ctx, channel, err)
	return Explain(err)
}

// Chats asks a bot of Telegram for its name and for who wrote to it in the last
// day. Without a token, it is the one of a way to notify that exists.
func (s *Service) Chats(ctx context.Context, id int64, token string) (bot string, chats []Chat, err error) {
	if token == "" && id != 0 {
		channel, err := s.Get(ctx, id)
		if err != nil {
			return "", nil, err
		}
		if channel.Kind == KindTelegram {
			if token, err = s.Box.Open(channel.Secret, channel.Settings.purpose(channel.Kind)); err != nil {
				return "", nil, spec.Invalid("secret", "lost", "the panel lost the key that opens it: write it again")
			}
		}
	}
	if !tokenPattern.MatchString(token) {
		return "", nil, spec.Invalid("secret", "invalid_format", "it is a token as 123456:ABC-DEF")
	}
	bot, chats, err = s.chats(ctx, token)
	return bot, chats, Explain(err)
}

// Notify writes a message for everybody who wants to know about some notices.
// They go out when Run sends them.
func (s *Service) Notify(ctx context.Context, notices []Notice) error {
	if len(notices) == 0 {
		return nil
	}
	all, err := s.Store.Channels(ctx)
	if err != nil {
		return err
	}
	for _, stored := range all {
		if !stored.Enabled {
			continue
		}
		channel, err := channelOf(stored)
		if err != nil {
			s.Log.Error("a way to notify cannot be read", "channel", stored.ID, "error", err)
			continue
		}
		// The users do not see the same servers, so each server has its message.
		// The rest receive only one.
		var servers []int64
		mine := map[int64][]Notice{}
		for _, n := range notices {
			if len(channel.Kinds) > 0 && !slices.Contains(channel.Kinds, n.Kind) || !channel.AllServers && !slices.Contains(channel.Servers, n.Server) {
				continue
			}
			about := int64(0)
			if len(channel.Settings.Users) > 0 {
				about = n.Server
			}
			if mine[about] == nil {
				servers = append(servers, about)
			}
			mine[about] = append(mine[about], n)
		}
		for _, about := range servers {
			text, err := json.Marshal(message{Notices: mine[about]})
			if err != nil {
				return err
			}
			if err := s.Store.QueueMessage(ctx, channel.ID, string(text)); err != nil {
				return err
			}
		}
	}
	s.look()
	return nil
}

func (s *Service) look() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run sends the messages until the context ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(lookEvery)
	defer ticker.Stop()
	for {
		if err := s.Flush(ctx); err != nil && ctx.Err() == nil {
			s.Log.Error("could not send the notifications", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// Flush sends every message whose time it is. Each way to notify goes by
// itself, so one that does not answer does not make the others wait.
func (s *Service) Flush(ctx context.Context) error {
	for ctx.Err() == nil {
		due, err := s.Store.DueMessages(ctx)
		if err != nil || len(due) == 0 {
			return err
		}
		var sending sync.WaitGroup
		errs := make([]error, len(due))
		for i, m := range due {
			sending.Go(func() { errs[i] = s.attempt(ctx, m) })
		}
		sending.Wait()
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *Service) attempt(ctx context.Context, queued store.QueuedMessage) error {
	channel, err := s.Get(ctx, queued.Channel)
	if err != nil {
		var gone *spec.Error
		if errors.As(err, &gone) {
			return nil
		}
		return err
	}
	var m message
	if err := json.Unmarshal([]byte(queued.Message), &m); err != nil {
		s.Log.Error("a notification cannot be read, and the panel forgets it", "channel", channel.ID, "error", err)
		return s.Store.DropMessage(ctx, queued.ID)
	}
	err = s.deliver(ctx, channel, m)
	if ctx.Err() != nil {
		// The panel stops. It goes out later.
		return nil
	}
	s.note(ctx, channel, err)
	var failure *Failure
	if err == nil || errors.As(err, &failure) && failure.Sent {
		return s.Store.DropMessage(ctx, queued.ID)
	}
	if s.Now().Sub(queued.CreatedAt) > patience {
		s.Log.Warn("the panel forgets a notification that did not go out in one day", "channel", channel.ID)
		return s.Store.DropMessage(ctx, queued.ID)
	}
	wait := waits[min(queued.Attempts, len(waits)-1)]
	if failure != nil {
		wait = max(wait, failure.Wait)
	}
	return s.Store.DelayMessage(ctx, queued.ID, s.Now().Add(wait))
}

// deliver sends a message with a way to notify that is stored.
func (s *Service) deliver(ctx context.Context, channel Channel, m message) error {
	secret := ""
	if len(channel.Secret) > 0 {
		var err error
		if secret, err = s.Box.Open(channel.Secret, channel.Settings.purpose(channel.Kind)); err != nil {
			return &Failure{Problem: ProblemSecret}
		}
	}
	return s.sendTo(ctx, channel.Kind, channel.Language, channel.Settings, secret, m)
}

// sendTo sends a message to who has to receive it now. A user of the panel that
// cannot log in, or that has no role on the server anymore, does not.
func (s *Service) sendTo(ctx context.Context, kind, language string, settings Settings, secret string, m message) error {
	if len(settings.Users) == 0 {
		return s.send(ctx, kind, language, settings, secret, m)
	}
	to, asked := slices.Clone(settings.To), len(settings.To)
	for _, id := range settings.Users {
		user, err := s.Store.User(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if user.Disabled || !address(user.Email) {
			continue
		}
		asked++
		hidden := !user.Admin && slices.ContainsFunc(m.Notices, func(n Notice) bool { return user.Roles[n.Server] == "" })
		if !hidden && !slices.Contains(to, user.Email) {
			to = append(to, user.Email)
		}
	}
	switch {
	case asked == 0:
		return &Failure{Problem: ProblemNobody}
	case len(to) == 0:
		return nil
	}
	settings.To = to
	return s.send(ctx, kind, language, settings, secret, m)
}

// note keeps how a message went, for the page and for the log.
func (s *Service) note(ctx context.Context, channel Channel, err error) {
	failure := &Failure{}
	if err != nil && !errors.As(err, &failure) {
		failure = &Failure{Problem: ProblemOther}
	}
	if failure.Problem != "" && failure.Problem != channel.Problem {
		s.Log.Warn("a notification did not go out", "channel", channel.ID, "kind", channel.Kind, "problem", failure.Problem)
	}
	if err := s.Store.ChannelSent(ctx, channel.ID, failure.Problem, failure.Detail); err != nil && ctx.Err() == nil {
		s.Log.Error("could not store how a notification went", "error", err)
	}
}
