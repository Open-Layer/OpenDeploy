package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// IdleTimeout ends a session that nobody uses.
	IdleTimeout = 12 * time.Hour
	// AbsoluteTimeout ends a session whether it is used or not.
	AbsoluteTimeout = 7 * 24 * time.Hour
	// touchInterval is how often a session in use writes that it is.
	touchInterval = time.Minute

	maxDisplayName = 64
	maxUserAgent   = 200
)

const (
	// KeyHeader is where the pages of the panel send the key of the session.
	KeyHeader = "OpenDeploy-Session-Key"
	// KeyProtocol starts the key among the protocols that a WebSocket offers:
	// a page cannot add headers to one.
	KeyProtocol = "opendeploy.key."
)

// emailPattern is an address in lower case, as people have them. The server of
// email can be one of a private network, without a dot in its name.
var emailPattern = regexp.MustCompile("^[a-z0-9!#$%&'*+/=?^_{|}~-]+([.][a-z0-9!#$%&'*+/=?^_{|}~-]+)*@[a-z0-9]([a-z0-9-]*[a-z0-9])?([.][a-z0-9]([a-z0-9-]*[a-z0-9])?)*$")

// ValidEmail says whether a text is an address of email in lower case.
func ValidEmail(text string) bool { return len(text) <= 254 && emailPattern.MatchString(text) }

// Client is what the panel remembers about who opened a session.
type Client struct {
	Remote    string
	UserAgent string
}

// ClientOf describes the other end of a request. The address is the one of
// the connection: the headers that proxies add can be invented.
func ClientOf(r *http.Request) Client {
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remote = r.RemoteAddr
	}
	agent := r.UserAgent()
	if len(agent) > maxUserAgent {
		agent = agent[:maxUserAgent]
	}
	return Client{Remote: remote, UserAgent: agent}
}

// network is what the limits of attempts count: the address, or for IPv6 its
// network of 64 bits. A house or a rented server has all the addresses of one,
// so a limit for each address would not be a limit.
func (c Client) network() string {
	address, err := netip.ParseAddr(c.Remote)
	if err != nil {
		return c.Remote
	}
	address = address.Unmap().WithZone("")
	if address.Is4() {
		return address.String()
	}
	return netip.PrefixFrom(address, 64).Masked().String()
}

// ServerParam is the parameter of the paths that are about one server.
const ServerParam = "server"

// Principal is the user of a request.
type Principal struct {
	UserID int64
	Email  string
	// Admin says that the user is an administrator, on every server.
	Admin bool
	// Roles is the role on each server of who is not. A server that is not
	// there does not exist for the user.
	Roles map[int64]rbac.Role
	// Server is the one that the request is about, or zero.
	Server int64
	// Token is the name of the token that the request has, or empty for a
	// session.
	Token string
	// session is the hash of the token of the session of the request, and token
	// the one of its token of the API. It has one of them.
	session []byte
	token   []byte
	// limit is the most that the token can do on a server, or empty for no limit,
	// and only is the server that it reaches, or zero for all of them.
	limit rbac.Role
	only  int64
	// just is the only permission of the token, or empty.
	just rbac.Permission
	// restarts says that the token can also restart the servers that it reaches.
	restarts bool
	// apart says that the request cannot give or use access to the server,
	// whatever its user can do.
	apart bool
}

func principalOf(user store.User, server int64, session []byte) *Principal {
	p := &Principal{UserID: user.ID, Email: user.Email, Admin: user.Admin, Server: server, session: session, Roles: map[int64]rbac.Role{}}
	if !user.Admin {
		for id, role := range user.Roles {
			p.Roles[id] = rbac.Role(role)
		}
	}
	return p
}

// PrincipalOf returns a user as the ones of the requests, to know what it can
// do.
func PrincipalOf(user store.User) *Principal { return principalOf(user, 0, nil) }

// roleOn is what the user can do on a server with this request: its own role, or
// less when the request has a token.
func (p *Principal) roleOn(server int64) rbac.Role {
	if p == nil || p.only != 0 && p.only != server {
		return ""
	}
	role := p.Roles[server]
	if p.Admin {
		role = rbac.Admin
	}
	return rbac.Least(role, p.limit)
}

// Sees says whether a server exists for the user.
func (p *Principal) Sees(server int64) bool { return p.roleOn(server) != "" }

// On returns the same user for something about a server.
func (p *Principal) On(server int64) *Principal {
	if p == nil {
		return nil
	}
	out := *p
	out.Server = server
	return &out
}

// Can says whether the user has a permission on the server of the request. When
// the request is about none, as for the templates, it is enough to have it on
// some server.
func (p *Principal) Can(permission rbac.Permission) bool {
	switch {
	case p == nil || p.just != "" && p.just != permission || p.apart && permission == rbac.HostAccess:
		return false
	case permission == rbac.ServersRestart && p.restarts:
		// The user can have another role since the token exists.
		return p.Admin && (p.Server == 0 || p.Sees(p.Server))
	case p.only != 0 && permission.OfPanel():
		// A token of one server does not manage the panel, also when the path has
		// its server: with another address, it would be another one.
		return false
	case p.Server != 0:
		return rbac.Allows(p.roleOn(p.Server), permission)
	case p.Admin && p.only != 0:
		return rbac.Allows(rbac.Least(rbac.Operator, p.limit), permission)
	case p.Admin:
		return rbac.Allows(rbac.Least(rbac.Admin, p.limit), permission)
	}
	for server := range p.Roles {
		if rbac.Allows(p.roleOn(server), permission) {
			return true
		}
	}
	return false
}

// Permissions lists what the user can do, in the order of the table.
func (p *Principal) Permissions() []rbac.Permission {
	out := []rbac.Permission{}
	for _, permission := range rbac.Permissions {
		if p.Can(permission) {
			out = append(out, permission)
		}
	}
	return out
}

type principalKey struct{}

type apartKey struct{}

// WithoutHostAccess returns a context whose requests cannot give or use access to
// the server, also when their user is an administrator.
func WithoutHostAccess(ctx context.Context) context.Context {
	return context.WithValue(ctx, apartKey{}, true)
}

// PrincipalFrom returns the user of a request, or nil when it has none.
func PrincipalFrom(ctx context.Context) *Principal {
	principal, _ := ctx.Value(principalKey{}).(*Principal)
	return principal
}

// WithPrincipal returns a context with a user, as the one that an authorized
// request receives. The tests of other packages use it.
func WithPrincipal(ctx context.Context, principal *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// Login is a session that just started.
//
// It has two halves. A browser sends a cookie to every port of a server, and
// so to the other applications that run there, which could use the session. The
// key stays in the pages of the panel, because a browser keeps the data of each
// port apart. Neither half works without the other.
type Login struct {
	// Token goes to the browser, in a cookie. Nothing else keeps it.
	Token string
	// Key goes to the page, which sends it with each request.
	Key       string
	ExpiresAt time.Time
	User      store.User
}

// Options is what a Service needs.
type Options struct {
	Store  *store.Store
	Logger *slog.Logger
	// Box encrypts the secrets of the second factors.
	Box *secrets.Box
	// CookieName is the name of the cookie of the session.
	CookieName string
	// Hasher hashes the passwords. The panel leaves it empty, which means
	// the cost of NewHasher.
	Hasher *Hasher
}

// Service is the authentication of the panel.
type Service struct {
	store      *store.Store
	box        *secrets.Box
	hasher     *Hasher
	log        *slog.Logger
	now        func() time.Time
	started    time.Time
	cookieName string
	// A login fails for its account from its address, for its address and
	// for its account. Each one has its own limit: the broad ones are
	// higher, so one person cannot lock everybody else out easily.
	logins    *throttle
	addresses *throttle
	accounts  *throttle
	// codes counts the wrong codes of a user whose password was correct.
	codes *throttle
	// proofs counts the wrong passwords of whoever already has the session of a
	// user, from any address.
	proofs *throttle
	// pairings are the second factors that their users did not finish to turn on.
	pairingsMu sync.Mutex
	pairings   map[int64]pairing
	// checking lets one password be checked at a time. The next one then
	// counts the failure of this one, so many logins at once try no more
	// passwords than the same ones in a row.
	checking chan struct{}
}

// New returns the authentication of a panel.
func New(opts Options) *Service {
	hasher := opts.Hasher
	if hasher == nil {
		hasher = NewHasher()
	}
	return newService(opts, hasher, time.Now)
}

func newService(opts Options, hasher *Hasher, now func() time.Time) *Service {
	return &Service{
		store:      opts.Store,
		box:        opts.Box,
		hasher:     hasher,
		log:        opts.Logger,
		now:        now,
		started:    now(),
		cookieName: opts.CookieName,
		logins:     newThrottle(now, 5),
		addresses:  newThrottle(now, 20),
		accounts:   newThrottle(now, 50),
		codes:      newThrottle(now, 5),
		proofs:     newThrottle(now, 20),
		pairings:   map[int64]pairing{},
		checking:   make(chan struct{}, 1),
	}
}

// turn waits until no other password is being checked. The caller calls done
// after it counts the result.
func (s *Service) turn(ctx context.Context) (done func(), err error) {
	select {
	case s.checking <- struct{}{}:
		return func() { <-s.checking }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// event writes a security event to the log. The events never have a
// password or a token, and they only name users that exist.
func (s *Service) event(level slog.Level, name string, attrs ...any) {
	s.log.Log(context.Background(), level, "security event", append([]any{"event", name}, attrs...)...)
}

// cleanEmail makes "  Ana@Example.com " and "ana@example.com" the same address.
func cleanEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// cleanDisplayName removes the spaces around a name and refuses what could
// break a log or a page: control characters and names that are too long.
func cleanDisplayName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxDisplayName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", false
	}
	return name, true
}

// --- The first administrator ---

// SetupWindow is how long a panel without users lets somebody create its first
// administrator, since it started. A panel can be on the Internet from its first
// minute, and one that nobody finished to install must not wait there for a
// stranger. Starting it again, which only who has the server can do, opens it
// for the same time.
const SetupWindow = time.Hour

// SetupClosed says whether that time is over. It means nothing for a panel that
// has users.
func (s *Service) SetupClosed() bool {
	return s.now().Sub(s.started) >= SetupWindow
}

// SetupRequired says whether the panel still needs its first administrator.
func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	count, err := s.store.CountUsers(ctx)
	return count == 0, err
}

// Setup creates the first administrator and logs it in. It only works while
// the panel has no users, and during SetupWindow. Then whoever reaches the panel
// can call it.
func (s *Service) Setup(ctx context.Context, email, displayName, password string, client Client) (*Login, error) {
	// The store decides which one is the first. This only avoids the work of
	// hashing a password for nothing.
	if required, err := s.SetupRequired(ctx); err != nil {
		return nil, err
	} else if !required {
		return nil, spec.Conflict("setup.completed", "the panel already has an administrator")
	}
	if s.SetupClosed() {
		return nil, spec.Conflict("setup.closed", "nobody created the first administrator in time: restart the panel to open it again")
	}
	user, err := s.createUser(ctx, NewUser{Email: email, DisplayName: displayName, Password: password, Admin: true}, true)
	if err != nil {
		return nil, err
	}
	s.event(slog.LevelInfo, "setup.completed", "user", user.Email, "remote", client.Remote)
	audit.From(ctx).By(user.Email, "")
	// Creating the first administrator also logs it in.
	if err := s.store.RecordLogin(ctx, user.ID); err != nil {
		return nil, err
	}
	return s.openSession(ctx, user, client)
}

// --- Sessions ---

// Login checks a email and a password, and the code of who has a second
// factor, and starts a session.
//
// A wrong email, a wrong password and a disabled user get the same
// answer, after the same time, so nothing says which one it was. Only whoever
// has the password learns that a code is missing.
func (s *Service) Login(ctx context.Context, email, password, code string, client Client) (*Login, error) {
	email = cleanEmail(email)
	name := email
	if len(name) > 64 {
		name = name[:64]
	}
	pair := name + "|" + client.network()
	throttled := func() error {
		wait := max(s.logins.wait(pair), s.addresses.wait(client.network()), s.accounts.wait(name))
		if wait == 0 {
			return nil
		}
		s.event(slog.LevelWarn, "login.throttled", "remote", client.Remote)
		return spec.TooManyRequests("auth.throttled", "too many attempts: wait before trying again", wait)
	}
	// The first question keeps the ones that have to wait out of the line.
	if err := throttled(); err != nil {
		return nil, err
	}
	done, err := s.turn(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	if err := throttled(); err != nil {
		return nil, err
	}
	invalid := spec.Unauthorized("auth.invalid_credentials", "the email or the password is wrong")
	failed := func(known string, reason string) (*Login, error) {
		s.logins.fail(pair)
		s.addresses.fail(client.network())
		s.accounts.fail(name)
		s.event(slog.LevelWarn, "login.failure", "user", known, "reason", reason, "remote", client.Remote)
		audit.From(ctx).About(known)
		return nil, invalid
	}

	if len(password) > 4*MaxPasswordLength {
		// Nobody has a password this long, and hashing it would be a way to
		// keep the panel busy.
		return failed("", "password")
	}
	user, err := s.store.UserByEmail(ctx, email)
	if errors.Is(err, store.ErrNotFound) {
		s.hasher.Waste(ctx, password)
		// The name is not in the log: people type passwords there by mistake.
		return failed("", "unknown user")
	}
	if err != nil {
		return nil, err
	}
	matches, outdated, err := s.hasher.Verify(ctx, password, user.PasswordHash)
	if err != nil {
		return nil, err
	}
	if !matches {
		return failed(user.Email, "password")
	}
	if user.Disabled {
		return failed(user.Email, "disabled")
	}
	s.logins.succeed(pair)
	if user.SecondFactor {
		audit.From(ctx).About(user.Email)
		if strings.TrimSpace(code) == "" {
			// Every login of the user starts like this. Without the rest, somebody
			// else can have the password.
			audit.From(ctx).Unless("login|" + pair)
			s.event(slog.LevelInfo, "login.code_required", "user", user.Email, "remote", client.Remote)
			return nil, spec.Unauthorized("auth.code_required", "write the code of your application too")
		}
		if err := s.checkCode(ctx, user, code, client); err != nil {
			return nil, err
		}
	}

	if outdated {
		// The cost of the hashes changed since this one was made.
		if hash, err := s.hasher.Hash(ctx, password); err == nil {
			if err := s.store.ReplacePassword(ctx, user.ID, user.PasswordHash, hash); err == nil {
				user.PasswordHash = hash
			}
		}
	}
	login, err := s.openSession(ctx, user, client)
	if err != nil {
		return nil, err
	}
	if err := s.store.RecordLogin(ctx, user.ID); err != nil {
		return nil, err
	}
	s.event(slog.LevelInfo, "login.success", "user", user.Email, "remote", client.Remote)
	audit.From(ctx).By(user.Email, "")
	audit.From(ctx).Answers("login|" + pair)
	return login, nil
}

// openSession starts a session of a user whose password was just checked. The
// user has the hash that the check used.
func (s *Service) openSession(ctx context.Context, user store.User, client Client) (*Login, error) {
	token, hash := newSessionToken()
	key, keyHash := newSessionToken()
	now := s.now()
	session := store.Session{
		TokenHash:  hash,
		KeyHash:    keyHash,
		UserID:     user.ID,
		CreatedAt:  now,
		LastUsedAt: now,
		ExpiresAt:  now.Add(AbsoluteTimeout),
		Remote:     client.Remote,
		UserAgent:  client.UserAgent,
	}
	err := s.store.CreateSession(ctx, session, user)
	if errors.Is(err, store.ErrNotFound) {
		s.event(slog.LevelWarn, "login.failure", "user", user.Email, "reason", "the user changed", "remote", client.Remote)
		return nil, spec.Unauthorized("auth.invalid_credentials", "the email or the password is wrong")
	}
	if err != nil {
		return nil, err
	}
	return &Login{Token: token, Key: key, ExpiresAt: session.ExpiresAt, User: user}, nil
}

// Cookie returns the cookie of a session that just started. Only the panel
// reads it, only over HTTPS, and no other site can make the browser send it.
func (s *Service) Cookie(login *Login) *http.Cookie {
	return &http.Cookie{
		Name:     s.cookieName,
		Value:    login.Token,
		Path:     "/",
		MaxAge:   int(login.ExpiresAt.Sub(s.now()).Seconds()),
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}
}

// ExpiredCookie returns a cookie that makes the browser forget the session.
func (s *Service) ExpiredCookie() *http.Cookie {
	return &http.Cookie{
		Name:     s.cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}
}

var (
	errNoSession = errors.New("auth: the request has no valid session")
	errNoKey     = errors.New("auth: the request does not have the key of its session")
)

// keyOf returns the key of the session that a request sends.
func keyOf(r *http.Request) string {
	if key := r.Header.Get(KeyHeader); key != "" {
		return key
	}
	for _, offered := range r.Header.Values("Sec-WebSocket-Protocol") {
		for protocol := range strings.SplitSeq(offered, ",") {
			if key, found := strings.CutPrefix(strings.TrimSpace(protocol), KeyProtocol); found {
				return key
			}
		}
	}
	return ""
}

// authenticate finds the user of a request by the cookie and the key of its
// session.
func (s *Service) authenticate(r *http.Request) (*Principal, error) {
	cookie, err := r.Cookie(s.cookieName)
	if err != nil || cookie.Value == "" {
		return nil, errNoSession
	}
	ctx := r.Context()
	hash := hashToken(cookie.Value)
	session, user, err := s.store.SessionWithUser(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errNoSession
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if !now.Before(session.ExpiresAt) || now.Sub(session.LastUsedAt) >= IdleTimeout || user.Disabled {
		_ = s.store.DeleteSession(ctx, hash)
		return nil, errNoSession
	}
	if subtle.ConstantTimeCompare(hashToken(keyOf(r)), session.KeyHash) != 1 {
		// Another application of the server has the cookie, or somebody
		// opened an address of the API by hand.
		s.event(slog.LevelWarn, "session.without_key", "user", user.Email, "remote", ClientOf(r).Remote)
		return nil, errNoKey
	}
	if now.Sub(session.LastUsedAt) >= touchInterval {
		if err := s.store.TouchSession(ctx, hash, now); err != nil {
			return nil, err
		}
	}
	return principalOf(user, 0, hash), nil
}

// NoServer is the answer about a server that does not exist, or that the user
// has no role on: both look the same.
func NoServer() error { return spec.NotFound("server.not_found", "there is no such server") }

// enter finds the user of a request, by its token or by its session.
func (s *Service) enter(r *http.Request) (*Principal, error) {
	if text, sent := tokenOf(r); sent {
		return s.authenticateToken(r.Context(), text, ClientOf(r).Remote)
	}
	return s.authenticate(r)
}

// Authorize is the access control of the API. An operation runs only when
// the session of the request belongs to a user whose role has its
// permission. When the path names a server, it is the role on that one.
// Everything else is refused.
func (s *Service) Authorize(r *http.Request, op *spec.Operation) (context.Context, error) {
	if op.Permission == spec.Public {
		return nil, nil
	}
	principal, err := s.enter(r)
	if errors.Is(err, errNoToken) {
		return nil, spec.Unauthorized("auth.token_invalid", "the token does not exist, or it ended")
	}
	if errors.Is(err, errNoSession) || errors.Is(err, errNoKey) {
		refused := spec.Unauthorized("auth.required", "log in to use the panel")
		// A request without the key does not end the session of its user.
		if _, sent := r.Cookie(s.cookieName); sent == nil && !errors.Is(err, errNoKey) {
			// The browser sent a session that is over. Make it forget it.
			refused.Header = http.Header{"Set-Cookie": []string{s.ExpiredCookie().String()}}
		}
		return nil, refused
	}
	if err != nil {
		return nil, err
	}
	principal.apart = r.Context().Value(apartKey{}) != nil
	audit.From(r.Context()).By(principal.Email, principal.Token)
	if op.SessionOnly && principal.Token != "" {
		s.event(slog.LevelWarn, "access.denied", "user", principal.Email, "token", principal.Token, "operation", op.ID)
		return nil, spec.Forbidden("auth.session_only", "a token cannot do this: log in to the panel")
	}
	if op.HasParam(ServerParam) {
		server, err := strconv.ParseInt(r.PathValue(ServerParam), 10, 64)
		if err != nil || server <= 0 || !principal.Sees(server) {
			if err == nil && server > 0 {
				s.event(slog.LevelWarn, "access.denied", "user", principal.Email, "operation", op.ID, "server", server)
			}
			return nil, NoServer()
		}
		principal = principal.On(server)
	}
	if op.Permission != spec.Authenticated && !principal.Can(rbac.Permission(op.Permission)) {
		s.event(slog.LevelWarn, "access.denied", "user", principal.Email, "operation", op.ID, "permission", op.Permission, "server", principal.Server)
		return nil, spec.Forbidden("auth.forbidden", "your role cannot do this")
	}
	return WithPrincipal(r.Context(), principal), nil
}

// SessionAlive says whether the session of a request that is still running,
// as a stream, is still valid and still has a permission. A stream asks from
// time to time, so it ends when its user logs out, is disabled or loses the
// role that allowed it.
func (s *Service) SessionAlive(ctx context.Context, permissions ...string) bool {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return false
	}
	if principal.token != nil {
		token, user, err := s.store.TokenWithUser(ctx, principal.token)
		return err == nil && s.valid(token, user) && stillAllowed(principalOfToken(token, user, principal.Server), permissions)
	}
	session, user, err := s.store.SessionWithUser(ctx, principal.session)
	if err != nil {
		return false
	}
	now := s.now()
	if !now.Before(session.ExpiresAt) || user.Disabled {
		return false
	}
	// The stream itself is a use of the session.
	if now.Sub(session.LastUsedAt) >= touchInterval {
		_ = s.store.TouchSession(ctx, principal.session, now)
	}
	return stillAllowed(principalOf(user, principal.Server, principal.session), permissions)
}

func stillAllowed(current *Principal, permissions []string) bool {
	if current.Server != 0 && !current.Sees(current.Server) {
		return false
	}
	return !slices.ContainsFunc(permissions, func(permission string) bool {
		return permission != spec.Authenticated && !current.Can(rbac.Permission(permission))
	})
}

// Logout ends the session of the request.
func (s *Service) Logout(ctx context.Context) error {
	principal := PrincipalFrom(ctx)
	if principal == nil {
		return nil
	}
	if err := s.store.DeleteSession(ctx, principal.session); err != nil {
		return err
	}
	s.event(slog.LevelInfo, "logout", "user", principal.Email)
	return nil
}

// CleanSessions deletes the sessions that are over.
func (s *Service) CleanSessions(ctx context.Context) error {
	now := s.now()
	_, err := s.store.DeleteExpiredSessions(ctx, now, now.Add(-IdleTimeout))
	return err
}

// KeepClean deletes the sessions that are over, now and every hour, until
// the context ends.
func (s *Service) KeepClean(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := s.CleanSessions(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("could not delete the expired sessions", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
