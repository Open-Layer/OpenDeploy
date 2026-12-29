package notify

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const testToken = "123456:AbCdEfGhIjKlMnOpQrStUvWxYz012345678"

func newService(t *testing.T, change func(*Options)) *Service {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := t.TempDir()
	db, err := store.Open(t.Context(), dir, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	box, _, err := secrets.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Store: db, Box: box, Log: log, UserAgent: "opendeploy/test", Network: &outside.Network{Allow: func(netip.AddrPort) bool { return true }}}
	if change != nil {
		change(&options)
	}
	return New(options)
}

func problemOf(err error) string {
	var failure *Failure
	if errors.As(err, &failure) {
		return failure.Problem
	}
	var answer *spec.Error
	if errors.As(err, &answer) {
		if len(answer.Fields) > 0 {
			return answer.Fields[0].Field + "." + answer.Fields[0].Code
		}
		return answer.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

var disk = Notice{
	ID: 7, Moment: Started, Kind: ServerDisk, Server: 1, ServerName: "main", Subject: "main", Facts: map[string]string{"percent": "91", "limit": "85", "free": "4 GB"},
	StartedAt: time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC),
}

func TestTheTextsOfBothLanguages(t *testing.T) {
	braces := regexp.MustCompile(`\{[a-z]+\}`)
	for key, text := range texts["en"] {
		other, found := texts["es"][key]
		if !found {
			t.Errorf("%s is not in Spanish", key)
		}
		a, b := braces.FindAllString(text, -1), braces.FindAllString(other, -1)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s says %v in English and %v in Spanish", key, a, b)
		}
	}
	if len(texts["es"]) != len(texts["en"]) {
		t.Errorf("there are %d texts in English and %d in Spanish", len(texts["en"]), len(texts["es"]))
	}
	for _, kind := range Kinds {
		for _, part := range []string{"title", "body", "ended"} {
			if texts["en"][kind+"."+part] == "" {
				t.Errorf("%s has no %s", kind, part)
			}
		}
	}

	subject, body := write("es", message{Notices: []Notice{disk}})
	if subject != "main: Disco por encima del 85 %" || body != "🔴 Disco por encima del 85 %\nServidor: main\nTiene el 91 % en uso, y 4 GB libres.\nDesde 2026-05-06 10:00 UTC" {
		t.Errorf("one alert is %q\n%s", subject, body)
	}
	stopped := Notice{Moment: Ended, Kind: ContainerStopped, ServerName: "main", Subject: "{code}", Facts: map[string]string{"code": "1"}, StartedAt: disk.StartedAt, EndedAt: disk.StartedAt.Add(time.Hour)}
	subject, body = write("en", message{Notices: []Notice{disk, stopped}})
	// A name that looks like a fact is only a name.
	if subject != "2 alerts" || !strings.Contains(body, "🟢 {code} is fine again\nServer: main\nFrom 2026-05-06 10:00 UTC to 2026-05-06 11:00 UTC") {
		t.Errorf("two alerts are %q\n%s", subject, body)
	}
	loop := Notice{Moment: Still, Kind: ContainerStopped, Subject: "web", Facts: map[string]string{"reason": "loop", "code": "3"}}
	if line := Say("en", loop); line.Title != "web stopped (still)" || !strings.HasPrefix(line.Body, "It starts and stops again and again. The last code was 3.") {
		t.Errorf("a reason is %+v", line)
	}
}

// post is a server of email for the tests.
type post struct {
	t        *testing.T
	listener net.Listener
	config   *tls.Config
	roots    *x509.CertPool
	// implicit says that it is encrypted from the start. ways are the ones to
	// log in, and refuse the start of a command that it does not accept.
	implicit bool
	ways     string
	refuse   string
	// repeats says that it writes again what it refuses, and flood is how much it
	// says before anything else.
	repeats bool
	flood   int

	mu       sync.Mutex
	commands []string
	data     string
}

func newPost(t *testing.T, change func(*post)) *post {
	t.Helper()
	// Its certificate is the one of the tests of the standard library.
	https := httptest.NewUnstartedServer(nil)
	https.StartTLS()
	t.Cleanup(https.Close)
	p := &post{t: t, config: &tls.Config{Certificates: https.TLS.Certificates}, ways: "PLAIN LOGIN", roots: x509.NewCertPool()}
	p.roots.AddCert(https.Certificate())
	if change != nil {
		change(p)
	}
	var err error
	if p.listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.listener.Close() })
	go func() {
		for {
			conn, err := p.listener.Accept()
			if err != nil {
				return
			}
			go p.serve(conn)
		}
	}()
	return p
}

func (p *post) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	secure := p.implicit
	if secure {
		conn = tls.Server(conn, p.config)
	}
	in := bufio.NewReader(conn)
	say := func(text string) { _, _ = io.WriteString(conn, text+"\r\n") }
	read := func() string { line, _ := in.ReadString('\n'); return strings.TrimRight(line, "\r\n") }
	decode := func(text string) string { out, _ := base64.StdEncoding.DecodeString(text); return string(out) }
	note := func(text string) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.commands = append(p.commands, text)
	}
	if p.flood > 0 {
		_, _ = io.CopyN(conn, zeros{}, int64(p.flood))
		p.mu.Lock()
		p.flood = 0
		p.mu.Unlock()
		return
	}
	say("220 mail.example.com ready")
	for {
		line := read()
		if line == "" {
			return
		}
		if p.refuse != "" && strings.HasPrefix(line, p.refuse) {
			note(line)
			if p.repeats {
				say("500 5.5.1 I do not know " + strconv.Quote(line))
			} else {
				say("550 5.7.1 we do not want it\x07")
			}
			continue
		}
		switch word := strings.ToUpper(strings.Fields(line)[0]); word {
		case "EHLO":
			note(line)
			say("250-mail.example.com")
			if !secure {
				say("250-STARTTLS")
			}
			if p.ways == "" {
				say("250 SIZE")
			} else {
				say("250 AUTH " + p.ways)
			}
		case "STARTTLS":
			say("220 go")
			conn = tls.Server(conn, p.config)
			in, secure = bufio.NewReader(conn), true
		case "AUTH":
			parts := strings.Fields(line)
			if parts[1] == "PLAIN" {
				note("AUTH PLAIN " + strings.ReplaceAll(decode(parts[2]), "\x00", "|"))
			} else {
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				user := decode(read())
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				note("AUTH LOGIN " + user + "|" + decode(read()))
			}
			say("235 fine")
		case "DATA":
			say("354 go")
			var data strings.Builder
			for {
				line, err := in.ReadString('\n')
				if err != nil || line == ".\r\n" {
					break
				}
				data.WriteString(line)
			}
			p.mu.Lock()
			p.data = data.String()
			p.mu.Unlock()
			say("250 kept")
		case "QUIT":
			say("221 bye")
			return
		default:
			note(line)
			say("250 fine")
		}
	}
}

func (p *post) settings(security string) Settings {
	return Settings{Host: "127.0.0.1", Port: p.listener.Addr().(*net.TCPAddr).Port, Security: security, Username: "ana", From: "panel@example.com", To: []string{"ana@example.com", "luis@example.com"}}
}

func (p *post) said() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.commands, "\n")
}

func TestEmail(t *testing.T) {
	for name, c := range map[string]struct {
		security string
		change   func(*post)
		login    string
	}{
		"encrypted later":           {SecurityStartTLS, nil, "AUTH PLAIN |ana|a secret"},
		"encrypted from the start":  {SecurityTLS, func(p *post) { p.implicit = true }, "AUTH PLAIN |ana|a secret"},
		"a server without PLAIN":    {SecurityStartTLS, func(p *post) { p.ways = "LOGIN XOAUTH2" }, "AUTH LOGIN ana|a secret"},
		"without a user, in a safe": {SecurityNone, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPost(t, c.change)
			s := newService(t, func(o *Options) { o.Roots = p.roots })
			settings := p.settings(c.security)
			if c.login == "" {
				settings.Username = ""
			}
			if err := s.send(t.Context(), KindEmail, "es", settings, "a secret", message{Notices: []Notice{disk}}); err != nil {
				t.Fatal(err)
			}
			said := p.said()
			for _, want := range []string{"EHLO example.com", c.login, "MAIL FROM:<panel@example.com>", "RCPT TO:<ana@example.com>", "RCPT TO:<luis@example.com>"} {
				if !strings.Contains(said, want) {
					t.Errorf("it did not say %q:\n%s", want, said)
				}
			}
			got, err := mail.ReadMessage(strings.NewReader(p.data))
			if err != nil {
				t.Fatal(err)
			}
			subject, _ := new(mime.WordDecoder).DecodeHeader(got.Header.Get("Subject"))
			body, _ := io.ReadAll(quotedprintable.NewReader(got.Body))
			if subject != "[OpenDeploy] main: Disco por encima del 85 %" || got.Header.Get("To") != "ana@example.com, luis@example.com" || !strings.Contains(string(body), "🔴 Disco por encima del 85 %\r\nServidor: main\r\n") {
				t.Errorf("the message is %v %q\n%s", got.Header, subject, body)
			}
		})
	}
}

// The users of the panel receive an email while they can log in, and only about
// the servers that they can see.
func TestAnEmailForTheUsers(t *testing.T) {
	p := newPost(t, nil)
	s := newService(t, func(o *Options) { o.Roots = p.roots })
	ctx := t.Context()
	other, err := s.Store.CreateServer(ctx, store.Server{Name: "Other", Address: "192.0.2.4", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	user := func(email string, admin bool, servers ...int64) int64 {
		roles := map[int64]string{}
		for _, server := range servers {
			roles[server] = "viewer"
		}
		made, err := s.Store.CreateUser(ctx, store.NewUser{Email: email, PasswordHash: "x", Admin: admin, Roles: roles})
		if err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	root, vera, off, old := user("root@example.com", true), user("vera@example.com", false, store.LocalServer), user("off@example.com", false, other.ID), user("old", true)
	disabled := true
	if _, err := s.Store.UpdateUser(ctx, off, store.UserChange{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}

	settings := p.settings(SecurityStartTLS)
	settings.To, settings.Users = nil, []int64{root, vera, off}
	draft := Draft{Name: "Team", Kind: KindEmail, Enabled: true, Language: "en", AllServers: true, Settings: settings, Secret: "a secret"}
	receivers := func(m message) string {
		t.Helper()
		p.mu.Lock()
		p.commands = nil
		p.mu.Unlock()
		if err := s.sendTo(ctx, draft.Kind, draft.Language, draft.Settings, draft.Secret, m); err != nil {
			return problemOf(err)
		}
		var out []string
		for line := range strings.Lines(p.said()) {
			if to, found := strings.CutPrefix(strings.TrimSpace(line), "RCPT TO:<"); found {
				out = append(out, strings.TrimSuffix(to, ">"))
			}
		}
		return strings.Join(out, " ")
	}
	there := disk
	there.Server = other.ID
	if got := receivers(message{Test: true}); got != "root@example.com vera@example.com" {
		t.Errorf("a test goes to %q", got)
	}
	if got := receivers(message{Notices: []Notice{disk}}); got != "root@example.com vera@example.com" {
		t.Errorf("an alert goes to %q", got)
	}
	if got := receivers(message{Notices: []Notice{there}}); got != "root@example.com" {
		t.Errorf("an alert of a server that one of them does not see goes to %q", got)
	}
	draft.Settings.To = []string{"ana@example.com", "root@example.com"}
	if got := receivers(message{Notices: []Notice{there}}); got != "ana@example.com root@example.com" {
		t.Errorf("with other addresses, it goes to %q", got)
	}
	draft.Settings.To, draft.Settings.Users = nil, []int64{vera}
	if got := receivers(message{Notices: []Notice{there}}); got != "" {
		t.Errorf("nobody sees this server, and it goes to %q", got)
	}
	draft.Settings.Users = []int64{off, 99}
	if got := receivers(message{Notices: []Notice{disk}}); got != ProblemNobody {
		t.Errorf("nobody can log in: %q", got)
	}

	for want, users := range map[string][]int64{"": {root, vera}, "to.required": nil, "users.not_found": {99}, "users.no_email": {old}} {
		draft.Settings.Users = users
		if _, err := s.Save(ctx, 0, draft); problemOf(err) != want {
			t.Errorf("the users %v: %v, want %q", users, err, want)
		}
	}
}

func TestWhatAServerOfEmailRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		security, refuse, want string
		change                 func(*post)
	}{
		"the password":                     {SecurityStartTLS, "AUTH", ProblemLogin, nil},
		"who sends":                        {SecurityStartTLS, "MAIL", ProblemSender, nil},
		"who receives":                     {SecurityStartTLS, "RCPT TO:<", ProblemReceiver, nil},
		"the encryption from the start":    {SecurityTLS, "", ProblemEncryption, nil},
		"a certificate that nobody signed": {SecurityStartTLS, "", outside.ProblemCertificate, func(p *post) { p.roots = x509.NewCertPool() }},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPost(t, func(p *post) {
				p.refuse = c.refuse
				if c.change != nil {
					c.change(p)
				}
			})
			s := newService(t, func(o *Options) { o.Roots = p.roots })
			err := s.send(t.Context(), KindEmail, "en", p.settings(c.security), "a secret", message{Test: true})
			var failure *Failure
			if !errors.As(err, &failure) || failure.Problem != c.want || strings.Contains(failure.Detail, "secret") {
				t.Fatalf("it is %+v", err)
			}
			if c.refuse != "" && failure.Detail != "550 5.7.1 we do not want it" {
				t.Errorf("the detail is %q", failure.Detail)
			}
			if p.data != "" {
				t.Error("it sent the message")
			}
		})
	}
	// The password never goes without encryption, even when somebody changes the
	// settings in the database.
	p := newPost(t, nil)
	s := newService(t, nil)
	settings := p.settings(SecurityNone)
	settings.Host = "localhost."
	if err := s.send(t.Context(), KindEmail, "en", settings, "a secret", message{Test: true}); problemOf(err) != ProblemLogin || strings.Contains(p.said(), "AUTH") {
		t.Errorf("without encryption it is %v:\n%s", err, p.said())
	}
}

// zeros is a server that never ends its line.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '0'
	}
	return len(p), nil
}

// An address that does not exist anymore does not silence the others.
func TestAnAddressThatIsGone(t *testing.T) {
	p := newPost(t, func(p *post) { p.refuse = "RCPT TO:<ana" })
	s := newService(t, func(o *Options) { o.Roots = p.roots })
	c, err := s.Save(t.Context(), 0, Draft{Name: "Team", Kind: KindEmail, Enabled: true, Language: "en", AllServers: true, Settings: p.settings(SecurityStartTLS), Secret: "a secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.Notify(t.Context(), []Notice{disk}), s.Flush(t.Context())); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	data := p.data
	p.mu.Unlock()
	if !strings.Contains(data, "To: luis@example.com\r\n") || !strings.Contains(data, "main: Disk over") {
		t.Errorf("the other one receives %q", data)
	}
	// The page says it, and the message does not go out again.
	if c, err = s.Get(t.Context(), c.ID); err != nil || c.Waiting != 0 || c.Problem != ProblemReceiver || c.Detail != "550 5.7.1 we do not want it" {
		t.Errorf("%+v, %v", c, err)
	}
	if err := s.Test(t.Context(), c.ID); problemOf(err) != ProblemReceiver {
		t.Errorf("a test says %v", err)
	}
}

// With news of two servers at once, who sees one of them receives that one.
func TestTheNewsOfTwoServers(t *testing.T) {
	p := newPost(t, nil)
	s := newService(t, func(o *Options) { o.Roots = p.roots })
	ctx := t.Context()
	other, err := s.Store.CreateServer(ctx, store.Server{Name: "Other", Address: "192.0.2.4", Port: 22, Username: "root", HostKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	vera, err := s.Store.CreateUser(ctx, store.NewUser{Email: "vera@example.com", PasswordHash: "x", Roles: map[int64]string{store.LocalServer: "viewer"}})
	if err != nil {
		t.Fatal(err)
	}
	draft := Draft{Name: "Users", Kind: KindEmail, Enabled: true, Language: "en", AllServers: true, Settings: p.settings(SecurityStartTLS), Secret: "a secret"}
	draft.Settings.To, draft.Settings.Users = nil, []int64{vera.ID}
	users, err := s.Save(ctx, 0, draft)
	if err != nil {
		t.Fatal(err)
	}
	draft.Name, draft.Settings.To, draft.Settings.Users = "All", []string{"ana@example.com"}, nil
	all, err := s.Save(ctx, 0, draft)
	if err != nil {
		t.Fatal(err)
	}
	there, again := disk, disk
	there.Server, there.ServerName, again.Kind = other.ID, "Other", ServerCPU
	if err := s.Notify(ctx, []Notice{disk, there, again}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]int{users.ID: 2, all.ID: 1} {
		if c, err := s.Get(ctx, id); err != nil || c.Waiting != want {
			t.Errorf("%s has %d messages, want %d: %v", c.Name, c.Waiting, want, err)
		}
	}
	if err := s.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	said := p.said()
	if strings.Count(said, "RCPT TO:<vera@example.com>") != 1 || strings.Count(said, "RCPT TO:<ana@example.com>") != 1 {
		t.Errorf("it said\n%s", said)
	}
}

func TestAStrangeServerOfEmail(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*post)
		want   Failure
	}{
		"it repeats the password": {func(p *post) { p.refuse, p.repeats = "AUTH", true }, Failure{Problem: ProblemLogin, Detail: `500 5.5.1 I do not know "AUTH PLAIN …"`}},
		"nobody can log in":       {func(p *post) { p.ways = "" }, Failure{Problem: ProblemNoLogin}},
		"only in another way":     {func(p *post) { p.ways = "XOAUTH2" }, Failure{Problem: ProblemNoLogin}},
		"it does not stop":        {func(p *post) { p.flood = 64 << 20 }, Failure{Problem: ProblemOther, Detail: errTooMuch.Error()}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPost(t, c.change)
			s := newService(t, func(o *Options) { o.Roots = p.roots })
			err := s.send(t.Context(), KindEmail, "en", p.settings(SecurityStartTLS), "a secret", message{Test: true})
			var failure *Failure
			if !errors.As(err, &failure) || *failure != c.want {
				t.Errorf("it is %+v, want %+v", failure, c.want)
			}
			if c.want.Problem == ProblemNoLogin && strings.Contains(p.said(), "secret") {
				t.Errorf("the password went to a server that did not ask for it:\n%s", p.said())
			}
		})
	}
}

func TestNobodyWritesAHeader(t *testing.T) {
	text := string(compose(Settings{From: "a@example.com", To: []string{"b@example.com"}}, "one\r\nBcc: c@example.com", "body\n.\nend", time.Now()))
	headers, _, _ := strings.Cut(text, "\r\n\r\n")
	if strings.Contains(headers, "\nBcc") {
		t.Errorf("the subject is another header:\n%s", headers)
	}
	for text, want := range map[string]bool{
		"ana@example.com": true, "ana.b+c@example.com": true, "Ana <ana@example.com>": false, "ana": false, "ana@example.com\r\nBcc: x@example.com": false,
		"<ana@example.com>": false, `"a b"@example.com`: false, "ana@example.com, luis@example.com": false, "": false, "ñ@example.com": false,
	} {
		if address(text) != want {
			t.Errorf("%q is an address: %v", text, !want)
		}
	}
}

func TestTelegram(t *testing.T) {
	var asked []string
	answers := map[string]string{
		"getMe":       `{"ok":true,"result":{"username":"alerts_bot"}}`,
		"sendMessage": `{"ok":true,"result":{}}`,
		"getUpdates": `{"ok":true,"result":[
			{"message":{"chat":{"id":5,"type":"private","first_name":"Ana","last_name":"Ruiz"}}},
			{"my_chat_member":{"chat":{"id":-100,"type":"supergroup","title":"Servers"}}},
			{"message":{"chat":{"id":-100,"type":"supergroup","title":"Servers"}}},
			{"poll":{}}]}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, r.URL.Path+" "+string(body))
		answer := answers[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]
		if strings.Contains(answer, "error_code") {
			w.WriteHeader(http.StatusBadRequest)
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer server.Close()
	s := newService(t, func(o *Options) { o.TelegramAPI = server.URL })

	bot, chats, err := s.Chats(t.Context(), 0, testToken)
	if err != nil || bot != "alerts_bot" || !slices.Equal(chats, []Chat{{"-100", "Servers", "supergroup"}, {"5", "Ana Ruiz", "private"}}) {
		t.Errorf("the chats are %q %+v, %v", bot, chats, err)
	}
	if _, _, err := s.Chats(t.Context(), 0, "x/../y"); problemOf(err) != "secret.invalid_format" {
		t.Errorf("something that is not a token: %v", err)
	}
	asked = nil
	if err := s.send(t.Context(), KindTelegram, "en", Settings{Chat: "-100"}, testToken, message{Notices: []Notice{disk}}); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "/bot"+testToken+`/sendMessage {"chat_id":"-100","text":"🔴 Disk over 85 %`) {
		t.Errorf("it asked %q", asked)
	}
	for answer, want := range map[string]Failure{
		`{"ok":false,"error_code":401,"description":"Unauthorized"}`:                                      {Problem: ProblemLogin, Detail: "Unauthorized"},
		`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`:                       {Problem: ProblemReceiver, Detail: "Bad Request: chat not found"},
		`{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`:            {Problem: ProblemReceiver, Detail: "Forbidden: bot was blocked by the user"},
		`{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":90}}`: {Problem: ProblemLimit, Detail: "Too Many Requests", Wait: 90 * time.Second},
		`{"ok":false,"error_code":500,"description":"about ` + testToken + `"}`:                           {Problem: ProblemOther, Detail: "about …"},
		`<html>error_code</html>`: {Problem: ProblemOther, Detail: "HTTP 400"},
	} {
		answers["sendMessage"] = answer
		err := s.send(t.Context(), KindTelegram, "en", Settings{Chat: "5"}, testToken, message{Test: true})
		var failure *Failure
		if !errors.As(err, &failure) || *failure != want {
			t.Errorf("%s is %+v", answer, err)
		}
	}
	answers["getUpdates"] = `{"ok":false,"error_code":409,"description":"Conflict: can't use getUpdates method while webhook is active"}`
	if _, _, err := s.Chats(t.Context(), 0, testToken); problemOf(err) != ProblemWebhook {
		t.Errorf("a bot with a webhook: %v", err)
	}
	server.Close()
	if err := s.send(t.Context(), KindTelegram, "en", Settings{Chat: "5"}, testToken, message{Test: true}); problemOf(err) != outside.ProblemConnection || strings.Contains(err.Error(), testToken) {
		t.Errorf("without an answer: %v", err)
	}
}

func TestWebhook(t *testing.T) {
	status := http.StatusNoContent
	var got delivery
	var headers http.Header
	var signed bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/alerts" {
			t.Errorf("it went to %s", r.URL)
		}
		body, _ := io.ReadAll(r.Body)
		got = delivery{}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Error(err)
		}
		headers = r.Header
		signed = headers.Get(signatureHeader) == "sha256="+sign("a key", headers.Get(timeHeader), body)
		w.Header().Set("Location", "/inside")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "")
	}))
	defer server.Close()
	s := newService(t, nil)
	settings := Settings{URL: server.URL + "/alerts", Signed: true}
	if err := s.send(t.Context(), KindWebhook, "en", settings, "a key", message{Notices: []Notice{disk}}); err != nil {
		t.Fatal(err)
	}
	if !signed || headers.Get("User-Agent") != "opendeploy/test" || got.Event != "alerts" || len(got.Alerts) != 1 {
		t.Fatalf("it received %+v with %v", got, headers)
	}
	if a := got.Alerts[0]; a.Kind != ServerDisk || a.Moment != Started || a.Facts["percent"] != "91" || a.Title != "Disk over 85 %" || a.ServerName != "main" {
		t.Errorf("the alert is %+v", a)
	}
	if err := s.send(t.Context(), KindWebhook, "en", Settings{URL: server.URL + "/alerts"}, "", message{Test: true}); err != nil || got.Event != "test" || headers.Get(signatureHeader) != "" {
		t.Errorf("a test without a key is %+v, %v", got, err)
	}
	for _, status = range []int{http.StatusFound, http.StatusInternalServerError} {
		var failure *Failure
		if err := s.send(t.Context(), KindWebhook, "en", settings, "a key", message{Test: true}); !errors.As(err, &failure) || failure.Problem != ProblemStatus || failure.Detail != strconv.Itoa(status) {
			t.Errorf("the answer %d is %+v", status, err)
		}
	}
	// Without the exception of the tests, the panel does not visit itself.
	s.Network = &outside.Network{}
	if err := s.send(t.Context(), KindWebhook, "en", settings, "a key", message{Test: true}); problemOf(err) != outside.ProblemForbidden {
		t.Errorf("a webhook of the server itself: %v", err)
	}
}

func TestSavingAWayToNotify(t *testing.T) {
	s := newService(t, nil)
	email := Draft{Name: " Mail ", Kind: KindEmail, Enabled: true, Language: "es", AllServers: true, Secret: "a secret",
		Settings: Settings{Host: "Mail.example.com", Port: 587, Security: SecurityStartTLS, Username: "ana", From: "panel@example.com", To: []string{"ana@example.com", " ana@example.com", ""}}}
	made, err := s.Save(t.Context(), 0, email)
	if err != nil || made.Name != "Mail" || made.Settings.Host != "mail.example.com" || !slices.Equal(made.Settings.To, []string{"ana@example.com"}) || strings.Contains(string(made.Secret), "a secret") {
		t.Fatalf("it is %+v, %v", made, err)
	}
	// Changing something else keeps the password, and another server does not.
	email.Name, email.Secret = "Post", ""
	if changed, err := s.Save(t.Context(), made.ID, email); err != nil || changed.Name != "Post" || len(changed.Secret) == 0 {
		t.Errorf("after another name it is %+v, %v", changed, err)
	}
	email.Settings.Host = "evil.example.com"
	if _, err := s.Save(t.Context(), made.ID, email); problemOf(err) != "secret.required" {
		t.Errorf("another server with the same password: %v", err)
	}
	if err := s.Try(t.Context(), made.ID, email); problemOf(err) != "secret.required" {
		t.Errorf("trying another server with the same password: %v", err)
	}

	web := Draft{Name: "Hook", Kind: KindWebhook, Language: "en", AllServers: true, Settings: Settings{URL: "https://example.com/a", Signed: true}, Secret: "a key"}
	hook, err := s.Save(t.Context(), 0, web)
	if err != nil {
		t.Fatal(err)
	}
	web.Secret, web.Settings.Signed = "", false
	if hook, err = s.Save(t.Context(), hook.ID, web); err != nil || hook.Secret != nil || hook.Settings.Signed {
		t.Errorf("without a signature it is %+v, %v", hook, err)
	}

	for want, change := range map[string]func(*Draft){
		"name.invalid_format":     func(d *Draft) { d.Name = " " },
		"language.not_allowed":    func(d *Draft) { d.Language = "fr" },
		"kinds.not_allowed":       func(d *Draft) { d.Kinds = []string{"weather"} },
		"servers.required":        func(d *Draft) { d.AllServers = false },
		"servers.not_found":       func(d *Draft) { d.AllServers, d.Servers = false, []int64{99} },
		"host.invalid_format":     func(d *Draft) { d.Settings.Host = "smtp://x" },
		"port.invalid_format":     func(d *Draft) { d.Settings.Port = 0 },
		"security.not_allowed":    func(d *Draft) { d.Settings.Security = "" },
		"security.not_secure":     func(d *Draft) { d.Settings.Security = SecurityNone },
		"from.invalid_format":     func(d *Draft) { d.Settings.From = "panel" },
		"to.required":             func(d *Draft) { d.Settings.To = nil },
		"to.invalid_format":       func(d *Draft) { d.Settings.To = []string{"a@example.com\nBcc: b@example.com"} },
		"secret.required":         func(d *Draft) { d.Secret = "" },
		"secret.invalid_format":   func(d *Draft) { d.Kind, d.Settings, d.Secret = KindTelegram, Settings{Chat: "5"}, "a/b" },
		"chat.invalid_format":     func(d *Draft) { d.Kind, d.Settings, d.Secret = KindTelegram, Settings{Chat: "here"}, testToken },
		"url.invalid_format":      func(d *Draft) { d.Kind, d.Settings = KindWebhook, Settings{URL: "ftp://example.com"} },
		"kind.not_allowed":        func(d *Draft) { d.Kind = "pigeon" },
		"notification.name_taken": func(d *Draft) { d.Name = "HOOK" },
	} {
		draft := email
		draft.Name, draft.Secret, draft.Settings.Host = "Another", "a secret", "mail.example.com"
		change(&draft)
		if _, err := s.Save(t.Context(), 0, draft); problemOf(err) != want {
			t.Errorf("%s is %v", want, problemOf(err))
		}
	}
}

func TestTheMessagesWait(t *testing.T) {
	status := http.StatusBadGateway
	var got []delivery
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var d delivery
		_ = json.NewDecoder(r.Body).Decode(&d)
		if status == http.StatusOK {
			got = append(got, d)
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	now := time.Now()
	s := newService(t, func(o *Options) { o.Now = func() time.Time { return now } })
	save := func(name string, change func(*Draft)) Channel {
		t.Helper()
		d := Draft{Name: name, Kind: KindWebhook, Enabled: true, Language: "en", AllServers: true, Settings: Settings{URL: server.URL + "/" + name}}
		change(&d)
		c, err := s.Save(t.Context(), 0, d)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	all := save("all", func(*Draft) {})
	save("off", func(d *Draft) { d.Enabled = false })
	save("backups", func(d *Draft) { d.Kinds = []string{BackupFailed} })
	waiting := func(want int) Channel {
		t.Helper()
		c, err := s.Get(t.Context(), all.ID)
		if err != nil || c.Waiting != want {
			t.Fatalf("%d wait, %v", c.Waiting, err)
		}
		return c
	}
	if err := errors.Join(s.Notify(t.Context(), nil), s.Notify(t.Context(), []Notice{disk}), s.Flush(t.Context())); err != nil {
		t.Fatal(err)
	}
	if c := waiting(1); c.Problem != ProblemStatus || c.Detail != "502" {
		t.Errorf("after a problem it is %+v", c)
	}
	// It is not its time yet, and the one after it waits too.
	other := disk
	other.Kind = ServerCPU
	if err := errors.Join(s.Notify(t.Context(), []Notice{other}), s.Flush(t.Context())); err != nil {
		t.Fatal(err)
	}
	waiting(2)
	mu.Lock()
	status = http.StatusOK
	mu.Unlock()
	due, err := s.Store.DueMessages(t.Context())
	if err != nil || len(due) != 0 {
		t.Fatalf("%d messages have to go out, %v", len(due), err)
	}
	// The test goes out at once.
	if err := s.Test(t.Context(), all.ID); err != nil {
		t.Error(err)
	}
	if c := waiting(2); c.Problem != "" || c.SentAt.IsZero() {
		t.Errorf("after a test it is %+v", c)
	}
	if err := s.Store.DelayMessage(t.Context(), 1, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	waiting(0)
	if len(got) != 3 || got[0].Event != "test" || got[1].Alerts[0].Kind != ServerDisk || got[2].Alerts[0].Kind != ServerCPU {
		t.Errorf("they arrived as %+v", got)
	}

	// After one day nobody needs it.
	mu.Lock()
	status = http.StatusBadGateway
	mu.Unlock()
	now = now.Add(25 * time.Hour)
	if err := errors.Join(s.Notify(t.Context(), []Notice{disk}), s.Flush(t.Context())); err != nil {
		t.Fatal(err)
	}
	waiting(0)

	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := s.Flush(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("after the panel stops: %v", err)
	}
}
