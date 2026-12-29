package notify

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
)

const (
	// sendTime is how long one message can take.
	sendTime = 30 * time.Second
	// maxTelegram is how many characters a message of Telegram has at most.
	maxTelegram = 4096
	// maxAnswer is how much the panel reads of an answer.
	maxAnswer = 1 << 20
	// maxDetail is how much the panel shows of what the other side said.
	maxDetail = 300
)

// The reasons why a message does not go out, besides the ones of the package
// outside.
const (
	// ProblemLogin is that the other side does not accept the user, the password
	// or the token.
	ProblemLogin = "login"
	// ProblemNoLogin is a server of email that does not let anybody log in.
	ProblemNoLogin = "no_login"
	// ProblemEncryption is a server of email that does not have the one that the
	// person chose.
	ProblemEncryption = "encryption"
	// ProblemSender and ProblemReceiver are an address of email that the server
	// does not accept, and also the chat of Telegram.
	ProblemSender   = "sender"
	ProblemReceiver = "receiver"
	// ProblemNobody is that no user that has to receive it can log in.
	ProblemNobody = "nobody"
	ProblemLimit  = "limit"
	// ProblemStatus is a webhook that does not answer that it is fine.
	ProblemStatus = "status"
	// ProblemWebhook is a bot of Telegram that sends its messages to another
	// place, so the panel cannot find the chat.
	ProblemWebhook = "bot_webhook"
	ProblemSecret  = "secret_lost"
	ProblemOther   = "other"
)

// Failure is why a message did not go out.
type Failure struct {
	Problem string
	// Detail is what the other side said. It never has a secret.
	Detail string
	// Wait is how long the other side wants the panel to wait.
	Wait time.Duration
	// Sent says that the message went out for somebody else, so the panel does
	// not send it again.
	Sent bool
}

func (f *Failure) Error() string { return "notify: " + f.Problem }

// failed turns an error of a connection into a Failure.
func failed(err error) error {
	return &Failure{Problem: outside.ProblemOf(err)}
}

func plain(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, strings.ToValidUTF8(text, ""))
	return cut(strings.Join(strings.Fields(text), " "), maxDetail)
}

func cut(text string, limit int) string {
	if letters := []rune(text); len(letters) > limit {
		return string(letters[:limit-1]) + "…"
	}
	return text
}

// send sends a message in one of the ways. secret is the one of its settings.
func (s *Service) send(ctx context.Context, kind, language string, settings Settings, secret string, m message) error {
	ctx, cancel := context.WithTimeout(ctx, sendTime)
	defer cancel()
	switch kind {
	case KindEmail:
		subject, body := write(language, m)
		return s.sendEmail(ctx, settings, secret, "[OpenDeploy] "+subject, body+"\n\n-- \n"+texts[language]["panel"]+"\n")
	case KindTelegram:
		subject, body := write(language, m)
		if m.Test {
			body = subject + "\n" + body
		}
		return s.sendTelegram(ctx, settings, secret, body)
	default:
		return s.sendWebhook(ctx, language, settings, secret, m)
	}
}

// --- Email ---

// loginAuth is the way to log in that some servers have in the place of PLAIN.
// The standard library does not include it.
type loginAuth struct {
	username, password string
	asked              int
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("notify: the connection is not encrypted")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.asked++
	switch a.asked {
	case 1:
		return []byte(a.username), nil
	case 2:
		return []byte(a.password), nil
	}
	return nil, errors.New("notify: the server asks for something else")
}

var errTooMuch = errors.New("notify: the server says too much")

// bounded is a connection that ends after some bytes. What reads a server of
// email in the standard library has no limit.
type bounded struct {
	net.Conn
	left int
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errTooMuch
	}
	n, err := b.Conn.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

// refusal is what a server of email said, as a Failure. Some servers repeat what
// they do not understand, so the ways in which the password travels go away.
func refusal(problem string, err error, e Settings, password string) error {
	var said *textproto.Error
	if !errors.As(err, &said) {
		if errors.Is(err, io.EOF) || errors.As(err, new(net.Error)) {
			return failed(err)
		}
		return &Failure{Problem: problem, Detail: plain(err.Error())}
	}
	text := said.Msg
	if password != "" {
		for _, secret := range []string{"\x00" + e.Username + "\x00" + password, password} {
			text = strings.ReplaceAll(text, base64.StdEncoding.EncodeToString([]byte(secret)), "…")
			text = strings.ReplaceAll(text, secret, "…")
		}
	}
	return &Failure{Problem: problem, Detail: plain(fmt.Sprintf("%d %s", said.Code, text))}
}

func (s *Service) sendEmail(ctx context.Context, e Settings, password, subject, body string) error {
	refusal := func(problem string, err error) error { return refusal(problem, err, e, password) }
	opened, err := s.Network.Dialer(true).DialContext(ctx, "tcp", net.JoinHostPort(e.Host, strconv.Itoa(e.Port)))
	if err != nil {
		return failed(err)
	}
	var conn net.Conn = &bounded{Conn: opened, left: maxAnswer}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	config := &tls.Config{ServerName: e.Host, RootCAs: s.Roots, MinVersion: tls.VersionTLS12}
	if e.Security == SecurityTLS {
		secure := tls.Client(conn, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			return encryption(err)
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, e.Host)
	if err != nil {
		return refusal(ProblemOther, err)
	}
	defer func() { _ = client.Close() }()
	_, domain, _ := strings.Cut(e.From, "@")
	if err := client.Hello(domain); err != nil {
		return refusal(ProblemOther, err)
	}
	if e.Security == SecurityStartTLS {
		if has, _ := client.Extension("STARTTLS"); !has {
			return &Failure{Problem: ProblemEncryption}
		}
		if err := client.StartTLS(config); err != nil {
			return encryption(err)
		}
	}
	if e.Username != "" {
		auth := authOf(client, e, password)
		if auth == nil {
			// Whatever it answers to a password that it did not ask for is of no
			// use.
			return &Failure{Problem: ProblemNoLogin}
		}
		if err := client.Auth(auth); err != nil {
			return refusal(ProblemLogin, err)
		}
	}
	if err := client.Mail(e.From); err != nil {
		return refusal(ProblemSender, err)
	}
	// An address that does not exist anymore does not leave the others without
	// their message.
	var (
		refused error
		known   []string
	)
	for _, to := range e.To {
		err := client.Rcpt(to)
		switch {
		case err == nil:
			known = append(known, to)
		case !errors.As(err, new(*textproto.Error)):
			return refusal(ProblemReceiver, err)
		case refused == nil:
			refused = refusal(ProblemReceiver, err)
		}
	}
	if len(known) == 0 {
		return refused
	}
	e.To = known
	data, err := client.Data()
	if err != nil {
		return refusal(ProblemOther, err)
	}
	if _, err := data.Write(compose(e, subject, body, s.Now())); err != nil {
		return refusal(ProblemOther, err)
	}
	if err := data.Close(); err != nil {
		return refusal(ProblemOther, err)
	}
	// It has the message now. How it says goodbye does not matter.
	_ = client.Quit()
	var failure *Failure
	if errors.As(refused, &failure) {
		failure.Sent = true
	}
	return refused
}

func encryption(err error) error {
	if problem := outside.ProblemOf(err); problem != outside.ProblemConnection {
		return &Failure{Problem: problem}
	}
	return &Failure{Problem: ProblemEncryption, Detail: plain(err.Error())}
}

// authOf returns how to log in, or nil when the server has none of the ways that
// the panel knows.
func authOf(client *smtp.Client, e Settings, password string) smtp.Auth {
	_, offered := client.Extension("AUTH")
	ways := strings.Fields(strings.ToUpper(offered))
	for _, way := range ways {
		if way == "PLAIN" {
			return smtp.PlainAuth("", e.Username, password, e.Host)
		}
	}
	for _, way := range ways {
		if way == "LOGIN" {
			return &loginAuth{username: e.Username, password: password}
		}
	}
	return nil
}

// compose writes an email. The addresses were checked when somebody wrote them.
func compose(e Settings, subject, body string, now time.Time) []byte {
	_, domain, _ := strings.Cut(e.From, "@")
	var out bytes.Buffer
	for _, header := range [][2]string{
		{"From", "OpenDeploy <" + e.From + ">"},
		{"To", strings.Join(e.To, ", ")},
		{"Subject", mime.QEncoding.Encode("utf-8", plain(subject))},
		{"Date", now.UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + strings.ToLower(rand.Text()) + "@" + domain + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		out.WriteString(header[0] + ": " + header[1] + "\r\n")
	}
	out.WriteString("\r\n")
	text := quotedprintable.NewWriter(&out)
	_, _ = text.Write([]byte(strings.ReplaceAll(body, "\n", "\r\n")))
	_ = text.Close()
	return out.Bytes()
}

// --- Telegram ---

// telegramAnswer is how Telegram answers.
type telegramAnswer struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// telegram calls a method of a bot. Its address has the token, so no error of
// it goes anywhere.
func (s *Service) telegram(ctx context.Context, token, method string, body, result any) error {
	content, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, cmp.Or(s.TelegramAPI, telegramAPI)+"/bot"+token+"/"+method, bytes.NewReader(content))
	if err != nil {
		return &Failure{Problem: ProblemLogin}
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client().Do(request)
	if err != nil {
		return failed(outside.Clean(err))
	}
	defer func() { _ = response.Body.Close() }()
	var answer telegramAnswer
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(&answer); err != nil {
		return &Failure{Problem: ProblemOther, Detail: "HTTP " + strconv.Itoa(response.StatusCode)}
	}
	if answer.OK {
		if result == nil {
			return nil
		}
		return json.Unmarshal(answer.Result, result)
	}
	failure := &Failure{Problem: ProblemOther, Detail: plain(strings.ReplaceAll(answer.Description, token, "…")), Wait: time.Duration(min(max(answer.Parameters.RetryAfter, 0), 3600)) * time.Second}
	switch answer.ErrorCode {
	case http.StatusUnauthorized, http.StatusNotFound:
		failure.Problem = ProblemLogin
	case http.StatusBadRequest, http.StatusForbidden:
		failure.Problem = ProblemReceiver
	case http.StatusConflict:
		failure.Problem = ProblemWebhook
	case http.StatusTooManyRequests:
		failure.Problem = ProblemLimit
	}
	return failure
}

// client is the one of HTTP. It never goes where an answer says.
func (s *Service) client() *http.Client {
	return &http.Client{
		Transport:     s.Network.Transport(true, &tls.Config{RootCAs: s.Roots, MinVersion: tls.VersionTLS12}),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (s *Service) sendTelegram(ctx context.Context, t Settings, token, text string) error {
	// Without a format, nothing in the text is one.
	return s.telegram(ctx, token, "sendMessage", map[string]any{"chat_id": t.Chat, "text": cut(text, maxTelegram)}, nil)
}

// Chat is a conversation of a bot of Telegram.
type Chat struct {
	ID string
	// Title is the name of the group, or of the person.
	Title string
	// Kind is "private", "group", "supergroup" or "channel".
	Kind string
}

type telegramChat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// chats asks a bot who it is, and who wrote to it in the last day.
func (s *Service) chats(ctx context.Context, token string) (bot string, chats []Chat, err error) {
	ctx, cancel := context.WithTimeout(ctx, sendTime)
	defer cancel()
	var me struct {
		Username string `json:"username"`
	}
	if err := s.telegram(ctx, token, "getMe", struct{}{}, &me); err != nil {
		return "", nil, err
	}
	type inside struct {
		Chat telegramChat `json:"chat"`
	}
	// Without an offset, Telegram keeps them for whoever asks later.
	var updates []struct {
		Message *inside `json:"message"`
		Post    *inside `json:"channel_post"`
		Member  *inside `json:"my_chat_member"`
	}
	if err := s.telegram(ctx, token, "getUpdates", map[string]any{"timeout": 0}, &updates); err != nil {
		return me.Username, nil, err
	}
	chats = []Chat{}
	seen := map[int64]bool{}
	for i := len(updates) - 1; i >= 0; i-- {
		for _, part := range []*inside{updates[i].Message, updates[i].Post, updates[i].Member} {
			if part == nil || seen[part.Chat.ID] {
				continue
			}
			seen[part.Chat.ID] = true
			c := part.Chat
			title := cmp.Or(c.Title, strings.TrimSpace(c.FirstName+" "+c.LastName), c.Username)
			chats = append(chats, Chat{ID: strconv.FormatInt(c.ID, 10), Title: cut(plain(title), maxName), Kind: c.Type})
		}
	}
	return me.Username, chats, nil
}

// --- Webhook ---

// delivery is what a webhook receives.
type delivery struct {
	// Event is "alerts" or "test".
	Event  string          `json:"event"`
	SentAt time.Time       `json:"sentAt"`
	Text   string          `json:"text"`
	Alerts []deliveryAlert `json:"alerts"`
}

type deliveryAlert struct {
	Notice
	Title string `json:"title"`
	Text  string `json:"text"`
}

// The headers of a webhook.
const (
	timeHeader      = "X-OpenDeploy-Timestamp"
	signatureHeader = "X-OpenDeploy-Signature"
)

func (s *Service) sendWebhook(ctx context.Context, language string, w Settings, secret string, m message) error {
	now := s.Now().UTC()
	subject, _ := write(language, m)
	out := delivery{Event: "alerts", SentAt: now, Text: subject, Alerts: []deliveryAlert{}}
	if m.Test {
		out.Event = "test"
	}
	for _, n := range m.Notices {
		line := Say(language, n)
		out.Alerts = append(out.Alerts, deliveryAlert{Notice: n, Title: line.Title, Text: line.Body})
	}
	content, err := json.Marshal(out)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(content))
	if err != nil {
		return &Failure{Problem: ProblemOther}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", s.UserAgent)
	stamp := strconv.FormatInt(now.Unix(), 10)
	request.Header.Set(timeHeader, stamp)
	if secret != "" {
		request.Header.Set(signatureHeader, "sha256="+sign(secret, stamp, content))
	}
	response, err := s.client().Do(request)
	if err != nil {
		return failed(outside.Clean(err))
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		// What it says can be a page of a private network.
		return &Failure{Problem: ProblemStatus, Detail: strconv.Itoa(response.StatusCode)}
	}
	return nil
}

// sign is the signature of a webhook. The moment is part of it, so nobody can
// send an old message again as a new one.
func sign(secret, stamp string, content []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "."))
	mac.Write(content)
	return hex.EncodeToString(mac.Sum(nil))
}
