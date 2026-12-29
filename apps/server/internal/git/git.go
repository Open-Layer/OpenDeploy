// Package git talks with the servers that keep Git repositories: GitHub,
// GitLab and Gitea. It uses their API over HTTPS, and brings the code of a
// commit as an archive. The panel has no Git of its own.
//
// What a server says is never trusted: it has limits of size and time, and a
// token never goes to another host.
//
// See docs/adr/0012-deployments-from-git.md.
package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Kind is the program that a server runs, or a compatible one.
type Kind string

// The kinds. Forgejo is compatible with Gitea.
const (
	GitHub Kind = "github"
	GitLab Kind = "gitlab"
	Gitea  Kind = "gitea"
)

// Kinds lists every kind.
var Kinds = []Kind{GitHub, GitLab, Gitea}

// Valid says whether a text is the name of a kind.
func (k Kind) Valid() bool { return slices.Contains(Kinds, k) }

// public has the servers that anybody can use without an account. The panel
// only asks other ones when an administrator adds them.
var public = map[string]Kind{
	"https://github.com":   GitHub,
	"https://gitlab.com":   GitLab,
	"https://codeberg.org": Gitea,
}

// Address returns the public address of a kind, or nothing for Gitea, which
// everybody installs.
func (k Kind) Address() string {
	switch k {
	case GitHub:
		return "https://github.com"
	case GitLab:
		return "https://gitlab.com"
	}
	return ""
}

// PublicKind returns the kind of a server that needs no account.
func PublicKind(address string) (Kind, bool) {
	kind, found := public[address]
	return kind, found
}

// Host is a server, with the token to enter it if there is one.
type Host struct {
	Kind Kind
	// Address is as "https://github.com", without a slash at the end.
	Address string
	Token   string
}

// The errors that a person can do something about.
var (
	// ErrToken says that the server does not accept the token.
	ErrToken = errors.New("git: the server does not accept the token")
	// ErrForbidden says that the token cannot do it.
	ErrForbidden = errors.New("git: the token does not have the permission")
	// ErrNotFound says that there is no such repository, branch or file, or
	// that the token cannot see it. The servers do not say which one.
	ErrNotFound = errors.New("git: not found")
	// ErrLimited says that the server had too many requests.
	ErrLimited = errors.New("git: the server had too many requests")
	// ErrUnreachable says that the server does not answer.
	ErrUnreachable = errors.New("git: the server does not answer")
	// ErrStrange says that the server answers something else.
	ErrStrange = errors.New("git: the server does not answer as one of its kind")
	// ErrTooLarge says that the code has more than MaxArchive.
	ErrTooLarge = errors.New("git: the repository is too large")
)

// The limits of what a server says.
const (
	maxAnswer = 8 << 20
	// MaxFile is the largest file that the panel reads from a repository.
	MaxFile = 256 << 10
	// MaxArchive is the largest archive of a commit, compressed.
	MaxArchive = 500 << 20
	// requestTime is for everything but the archives.
	requestTime = 20 * time.Second
	// silence is how long the download of an archive can bring nothing.
	silence = time.Minute
)

// Client talks with the servers.
type Client struct {
	http *http.Client
}

// NewClient creates a client. The transport is for the tests, and nil is the
// normal one.
func NewClient(transport http.RoundTripper) *Client {
	if transport == nil {
		transport = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          10,
			IdleConnTimeout:       time.Minute,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: time.Minute,
		}
	}
	return &Client{http: &http.Client{Transport: transport, CheckRedirect: redirect}}
}

// tokenHeaders are where the token goes in each kind.
var tokenHeaders = []string{"Authorization", "Private-Token"}

// redirect decides what a server can send the panel to. GitHub keeps the
// archives in another host, and that one must not have the token. What changes
// something never leaves its host: it can have the secret of a webhook.
func redirect(request *http.Request, via []*http.Request) error {
	first := via[0].URL
	if len(via) > 5 {
		return errors.New("too many redirections")
	}
	same := request.URL.Scheme == first.Scheme && request.URL.Host == first.Host
	if !same && request.URL.Scheme != "https" {
		return errors.New("a redirection that is not HTTPS")
	}
	if !same && via[0].Method != http.MethodGet {
		return errors.New("a redirection of a change to another host")
	}
	if !same {
		for _, name := range tokenHeaders {
			request.Header.Del(name)
		}
	}
	return nil
}

// api returns the start of the addresses of the API of a server.
func (h Host) api() string {
	switch {
	case h.Kind == GitHub && h.Address == GitHub.Address():
		return "https://api.github.com"
	case h.Kind == GitHub:
		return h.Address + "/api/v3"
	case h.Kind == GitLab:
		return h.Address + "/api/v4"
	}
	return h.Address + "/api/v1"
}

// call is a request to the API of a server.
type call struct {
	method string
	// path starts with a slash, and is already escaped.
	path   string
	query  url.Values
	body   any
	accept string
}

// open sends a request and returns the answer when it is a good one.
func (c *Client) open(ctx context.Context, host Host, in call) (*http.Response, error) {
	address := host.api() + in.path
	if len(in.query) > 0 {
		address += "?" + in.query.Encode()
	}
	var body io.Reader
	if in.body != nil {
		content, err := json.Marshal(in.body)
		if err != nil {
			return nil, err
		}
		body = strings.NewReader(string(content))
	}
	method := in.method
	if method == "" {
		method = http.MethodGet
	}
	request, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStrange, err)
	}
	request.Header.Set("User-Agent", "OpenDeploy")
	if in.accept != "" {
		request.Header.Set("Accept", in.accept)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if host.Token != "" {
		switch host.Kind {
		case GitHub:
			request.Header.Set("Authorization", "Bearer "+host.Token)
		case GitLab:
			request.Header.Set("Private-Token", host.Token)
		default:
			request.Header.Set("Authorization", "token "+host.Token)
		}
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil && !errors.Is(context.Cause(ctx), errSilent) {
			return nil, ctx.Err()
		}
		// The text has the address, which has no secret: the token goes in a
		// header.
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if err := failure(host, response); err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	return response, nil
}

// failure turns the answer of a server into an error, or nil for a good one.
func failure(host Host, response *http.Response) error {
	status := response.StatusCode
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == http.StatusUnauthorized:
		return ErrToken
	case status == http.StatusTooManyRequests, status == http.StatusForbidden && response.Header.Get("X-RateLimit-Remaining") == "0":
		return ErrLimited
	case status == http.StatusForbidden:
		return ErrForbidden
	case status == http.StatusNotFound:
		return ErrNotFound
	}
	return fmt.Errorf("%w: %s answers %d", ErrStrange, host.Address, status)
}

// ask sends a request and reads its answer into out, when there is one.
func (c *Client) ask(ctx context.Context, host Host, in call, out any) error {
	_, err := c.answer(ctx, host, in, out)
	return err
}

// answer is ask, and returns also the headers.
func (c *Client) answer(ctx context.Context, host Host, in call, out any) (http.Header, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, requestTime, errSilent)
	defer cancel()
	if in.accept == "" {
		in.accept = "application/json"
	}
	response, err := c.open(ctx, host, in)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if out == nil {
		return response.Header, nil
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if len(content) > maxAnswer {
		return nil, fmt.Errorf("%w: the answer is too long", ErrStrange)
	}
	if err := json.Unmarshal(content, out); err != nil {
		return nil, fmt.Errorf("%w: the answer is not the expected one", ErrStrange)
	}
	return response.Header, nil
}

// errSilent is the cause of a request that ends because nobody answers.
var errSilent = errors.New("git: the server takes too long")

var (
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$`)
	hashPattern       = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

// ValidRepository says whether a text can be the path of a repository, as
// "Open-Layer/OpenDeploy". Only GitLab has groups inside of others.
func (k Kind) ValidRepository(path string) bool {
	parts := strings.Split(path, "/")
	if len(path) > 255 || !repositoryPattern.MatchString(path) || k != GitLab && len(parts) != 2 {
		return false
	}
	return !slices.ContainsFunc(parts, func(part string) bool { return strings.Trim(part, ".") == "" })
}

// ValidBranch says whether a text can be the name of a branch, by the rules of
// Git.
func ValidBranch(name string) bool {
	if name == "" || len(name) > 250 || name == "@" || ValidHash(name) || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, bad := range []string{"..", "@{", "//"} {
		if strings.Contains(name, bad) {
			return false
		}
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return r <= ' ' || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r) })
}

// CleanPath returns a path of a repository without what it does not need, or
// false when it is outside of it. The main folder is "".
func CleanPath(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if len(name) > 255 || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\\' }) {
		return "", false
	}
	name = path.Clean(strings.TrimPrefix(name, "/"))
	if name == "." || name == "/" {
		return "", true
	}
	return name, name != ".." && !strings.HasPrefix(name, "../") && !strings.HasPrefix(name, "/")
}

// ValidHash says whether a text is the whole identifier of a commit.
func ValidHash(text string) bool { return hashPattern.MatchString(text) }

// base returns the start of the paths about a repository.
func (h Host) base(repository string) string {
	if h.Kind == GitLab {
		return "/projects/" + url.PathEscape(repository)
	}
	return "/repos/" + repository
}
