// Package repositories keeps the accounts of Git of the panel, and finds the
// repositories that the stacks come from. The tokens are encrypted before they
// are stored, and they only leave this package on their way to their server.
//
// See docs/adr/0012-deployments-from-git.md.
package repositories

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// Account is a stored account, without its token.
type Account struct {
	ID      int64
	Name    string
	Kind    git.Kind
	Address string
	// Login is whose the token is, or empty for an account without one.
	Login string
	// Unreadable says that the key of the panel cannot read the token, as
	// after losing the key. Somebody has to write it again.
	Unreadable bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// New is what a new account needs.
type New struct {
	Name string
	Kind git.Kind
	// Address is empty for the public server of the kind.
	Address string
	// Token is empty for an account that only sees what is public.
	Token string
}

// Change is what can change in an account. A nil field stays as it is.
type Change struct {
	Name  *string
	Token *string
}

// Source is a repository that somebody chose.
type Source struct {
	// Account is zero for a public repository.
	Account int64
	Kind    git.Kind
	Address string
	// Path is as "Open-Layer/OpenDeploy".
	Path string
}

// Service keeps the accounts.
type Service struct {
	store *store.Store
	box   *secrets.Box
	// Git talks with the servers.
	Git *git.Client
}

// NewService creates the service.
func NewService(db *store.Store, box *secrets.Box, client *git.Client) *Service {
	return &Service{store: db, box: box, Git: client}
}

func invalid(field, code, detail string) error {
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: []spec.FieldError{{Field: field, Code: code, Detail: detail}}}
}

// purpose binds a token to its server. The panel cannot send it to another
// one, not even by mistake.
func purpose(kind, address string) string { return "git:" + kind + ":" + address }

// Explain turns an error about a repository into the one that a person sees.
// Another error stays as it is.
func Explain(err error) error {
	at := func(status int, code, detail string) error {
		out := spec.NewError(status, code, detail)
		return out
	}
	switch {
	case errors.Is(err, git.ErrToken):
		return at(http.StatusBadGateway, "git.token", "the server of the repository does not accept the token")
	case errors.Is(err, git.ErrForbidden):
		return at(http.StatusBadGateway, "git.forbidden", "the token does not have the permission for this")
	case errors.Is(err, git.ErrNotFound):
		return at(http.StatusNotFound, "git.not_found", "there is no such repository or branch, or the account cannot see it")
	case errors.Is(err, git.ErrLimited):
		return at(http.StatusBadGateway, "git.limited", "the server of the repository had too many requests: try again later")
	case errors.Is(err, git.ErrUnreachable):
		return at(http.StatusBadGateway, "git.unreachable", "the server of the repository does not answer")
	case errors.Is(err, git.ErrStrange):
		return at(http.StatusBadGateway, "git.strange", "the server of the repository does not answer as one of its kind")
	case errors.Is(err, git.ErrTooLarge):
		return at(http.StatusUnprocessableEntity, "git.too_large", "the repository, or one of its files, is too large for the panel")
	}
	return err
}

func explainStore(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return spec.NotFound("git.no_account", "there is no such account of Git")
	case errors.Is(err, store.ErrGitAccountName):
		return spec.Conflict("git.name_taken", "another account has this name")
	}
	return err
}

// CleanAddress returns the address of a server as the panel writes it, or false
// if it is not one.
func CleanAddress(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || len(text) > 255 {
		return "", false
	}
	host := strings.ToLower(parsed.Host)
	if parsed.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	} else {
		host = strings.TrimSuffix(host, ":80")
	}
	return parsed.Scheme + "://" + host + strings.TrimRight(parsed.EscapedPath(), "/"), true
}

// Public reads the address of a public repository, as the one that a browser
// shows. It has to be in one of the servers that need no account.
func Public(text string) (Source, error) {
	const field = "repository"
	address, valid := CleanAddress(text)
	if !valid {
		return Source{}, invalid(field, "invalid_format", "it is an address, as https://github.com/Open-Layer/OpenDeploy")
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return Source{}, invalid(field, "invalid_format", "it is not an address")
	}
	server := parsed.Scheme + "://" + parsed.Host
	kind, known := git.PublicKind(server)
	if !known {
		return Source{}, invalid(field, "needs_account", "a repository of another server needs an account")
	}
	path := strings.Trim(parsed.Path, "/")
	// People copy the address from the page of a branch or of a file.
	if kind == git.GitLab {
		path, _, _ = strings.Cut(path, "/-/")
	} else if parts := strings.Split(path, "/"); len(parts) > 2 {
		path = strings.Join(parts[:2], "/")
	}
	path = strings.TrimSuffix(path, ".git")
	if !kind.ValidRepository(path) {
		return Source{}, invalid(field, "invalid_format", "it is not the address of a repository")
	}
	return Source{Kind: kind, Address: server, Path: path}, nil
}

func (s *Service) from(a store.GitAccount) Account {
	out := Account{ID: a.ID, Name: a.Name, Kind: git.Kind(a.Kind), Address: a.Address, Login: a.Login, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
	if a.Secret != nil {
		_, err := s.box.Open(a.Secret, purpose(a.Kind, a.Address))
		out.Unreadable = err != nil
	}
	return out
}

// List returns the accounts, by name.
func (s *Service) List(ctx context.Context) ([]Account, error) {
	stored, err := s.store.GitAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Account, 0, len(stored))
	for _, a := range stored {
		out = append(out, s.from(a))
	}
	return out, nil
}

// login tries a token, and returns whose it is.
func (s *Service) login(ctx context.Context, host git.Host) (string, error) {
	if host.Token == "" {
		return "", Explain(s.Git.Alive(ctx, host))
	}
	name, err := s.Git.Account(ctx, host)
	return name, Explain(err)
}

func (s *Service) close(a *store.GitAccount, token string) (err error) {
	a.Secret = nil
	if token != "" {
		a.Secret, err = s.box.Close(token, purpose(a.Kind, a.Address))
	}
	return err
}

// Create tries an account and stores it.
func (s *Service) Create(ctx context.Context, in New) (Account, error) {
	a := store.GitAccount{Name: strings.TrimSpace(in.Name), Kind: string(in.Kind)}
	if a.Name == "" {
		return Account{}, invalid("name", "required", "it needs a name")
	}
	if !in.Kind.Valid() {
		return Account{}, invalid("kind", "not_allowed", "the panel does not know this kind")
	}
	if strings.TrimSpace(in.Address) == "" {
		in.Address = in.Kind.Address()
	}
	var valid bool
	if a.Address, valid = CleanAddress(in.Address); !valid {
		return Account{}, invalid("address", "invalid_format", "it is the address of the server, as https://git.example.com")
	}
	token := strings.TrimSpace(in.Token)
	if strings.ContainsAny(token, " \r\n\t") {
		return Account{}, invalid("token", "invalid_format", "a token is one word")
	}
	var err error
	if a.Login, err = s.login(ctx, git.Host{Kind: in.Kind, Address: a.Address, Token: token}); err != nil {
		return Account{}, err
	}
	if err := s.close(&a, token); err != nil {
		return Account{}, err
	}
	stored, err := s.store.CreateGitAccount(ctx, a)
	if err != nil {
		return Account{}, explainStore(err)
	}
	return s.from(stored), nil
}

// Update changes the name or the token of an account. Its server never
// changes: it would be another account.
func (s *Service) Update(ctx context.Context, id int64, change Change) (Account, error) {
	a, err := s.store.GitAccount(ctx, id)
	if err != nil {
		return Account{}, explainStore(err)
	}
	if change.Name != nil {
		if a.Name = strings.TrimSpace(*change.Name); a.Name == "" {
			return Account{}, invalid("name", "required", "it needs a name")
		}
	}
	if change.Token != nil {
		token := strings.TrimSpace(*change.Token)
		if token == "" || strings.ContainsAny(token, " \r\n\t") {
			return Account{}, invalid("token", "invalid_format", "a token is one word")
		}
		if a.Login, err = s.login(ctx, git.Host{Kind: git.Kind(a.Kind), Address: a.Address, Token: token}); err != nil {
			return Account{}, err
		}
		if err := s.close(&a, token); err != nil {
			return Account{}, err
		}
	}
	stored, err := s.store.UpdateGitAccount(ctx, a)
	if err != nil {
		return Account{}, explainStore(err)
	}
	return s.from(stored), nil
}

// Delete deletes an account and its token, and returns what it was.
func (s *Service) Delete(ctx context.Context, id int64) (Account, error) {
	a, err := s.store.GitAccount(ctx, id)
	if err != nil {
		return Account{}, explainStore(err)
	}
	if err := s.store.DeleteGitAccount(ctx, id); err != nil {
		return Account{}, explainStore(err)
	}
	return s.from(a), nil
}

// Find returns the repository that a person chose: the path of one of an
// account, or the address of a public one.
func (s *Service) Find(ctx context.Context, account int64, text string) (Source, error) {
	if account == 0 {
		return Public(text)
	}
	a, err := s.store.GitAccount(ctx, account)
	if err != nil {
		return Source{}, explainStore(err)
	}
	kind := git.Kind(a.Kind)
	path := strings.Trim(strings.TrimSpace(text), "/")
	if clean, valid := CleanAddress(path); valid && strings.Contains(path, "://") {
		path = strings.Trim(strings.TrimPrefix(clean, a.Address), "/")
	}
	path = strings.TrimSuffix(path, ".git")
	if !kind.ValidRepository(path) {
		return Source{}, invalid("repository", "invalid_format", "it is a path, as Open-Layer/OpenDeploy")
	}
	return Source{Account: a.ID, Kind: kind, Address: a.Address, Path: path}, nil
}

// Host returns how to enter the server of a repository.
func (s *Service) Host(ctx context.Context, source Source) (git.Host, error) {
	host := git.Host{Kind: source.Kind, Address: source.Address}
	if source.Account == 0 {
		if _, public := git.PublicKind(source.Address); !public {
			return git.Host{}, spec.Conflict("git.account_gone", "the account of this repository was deleted: choose another one")
		}
		return host, nil
	}
	return s.Account(ctx, source.Account)
}

// Account returns how to enter the server of an account.
func (s *Service) Account(ctx context.Context, id int64) (git.Host, error) {
	a, err := s.store.GitAccount(ctx, id)
	if err != nil {
		return git.Host{}, explainStore(err)
	}
	host := git.Host{Kind: git.Kind(a.Kind), Address: a.Address}
	if a.Secret != nil {
		if host.Token, err = s.box.Open(a.Secret, purpose(a.Kind, a.Address)); err != nil {
			return git.Host{}, spec.Conflict("git.unreadable", "the key of the panel cannot read the stored token, and it has to be written again")
		}
	}
	return host, nil
}

// hookPurpose binds the secret of a webhook to its address.
func hookPurpose(key string) string { return "git-hook:" + key }

// SealHook encrypts the secret of a webhook.
func (s *Service) SealHook(key, secret string) ([]byte, error) {
	return s.box.Close(secret, hookPurpose(key))
}

// HookSecret returns the secret of a webhook.
func (s *Service) HookSecret(r store.StackRepository) (string, error) {
	secret, err := s.box.Open(r.HookSecret, hookPurpose(r.Hook))
	if err != nil {
		return "", spec.Conflict("git.hook_unreadable", "the key of the panel cannot read the secret of the webhook: turn the automatic deployment off and on")
	}
	return secret, nil
}

// SourceOf returns the repository of a stack.
func SourceOf(r store.StackRepository) Source {
	return Source{Account: r.Account, Kind: git.Kind(r.Kind), Address: r.Address, Path: r.Repository}
}

// Notice says that somebody pushed to the branch of a stack.
type Notice struct {
	Server int64
	Stack  string
	Hash   string
}

// Read reads what a server sent to a webhook. It returns no stack for a notice
// that is about something else. Whoever does not have the secret gets the same
// answer as for an address that does not exist. It only reads the body for an
// address that does.
func (s *Service) Read(ctx context.Context, key string, header http.Header, content io.Reader) (Notice, error) {
	unknown := spec.NotFound("git.no_hook", "there is no such webhook, or its signature is not the right one")
	server, stack, r, err := s.store.StackOfHook(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return Notice{}, unknown
	}
	if err != nil {
		return Notice{}, err
	}
	secret, err := s.HookSecret(r)
	if err != nil {
		return Notice{}, unknown
	}
	body, err := io.ReadAll(content)
	if err != nil {
		return Notice{}, spec.NewError(http.StatusRequestEntityTooLarge, "request.too_large", "the notice is too large, or it did not arrive")
	}
	push, err := git.Pushed(git.Kind(r.Kind), header, body, secret)
	switch {
	case errors.Is(err, git.ErrSignature):
		return Notice{}, unknown
	case err != nil:
		return Notice{}, spec.NewError(http.StatusBadRequest, "git.strange", "the notice cannot be read: it has to be JSON")
	case push.Branch != r.Branch:
		return Notice{}, nil
	}
	return Notice{Server: server, Stack: stack, Hash: push.Hash}, nil
}
