package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrGitAccountName says that another account of Git has the name.
	ErrGitAccountName = errors.New("store: another account of Git has the name")
	// ErrNoGitAccount says that something is about an account of Git that does
	// not exist.
	ErrNoGitAccount = errors.New("store: there is no such account of Git")
)

// GitAccount is how the panel enters a server of repositories.
type GitAccount struct {
	ID   int64
	Name string
	// Kind is "github", "gitlab" or "gitea".
	Kind string
	// Address is as "https://github.com".
	Address string
	// Login is whose the token is. It is empty for an account without one.
	Login string
	// Secret is the token, encrypted. It is nil without one.
	Secret    []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

const gitAccountColumns = `id, name, kind, address, login, secret, created_at, updated_at`

func scanGitAccount(row scanner) (GitAccount, error) {
	var (
		a                GitAccount
		created, updated sql.NullString
	)
	err := row.Scan(&a.ID, &a.Name, &a.Kind, &a.Address, &a.Login, &a.Secret, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return GitAccount{}, ErrNotFound
	}
	if err == nil {
		err = moments(map[*time.Time]sql.NullString{&a.CreatedAt: created, &a.UpdatedAt: updated})
	}
	return a, err
}

// GitAccounts lists the accounts of Git, by name.
func (s *Store) GitAccounts(ctx context.Context) ([]GitAccount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+gitAccountColumns+` FROM git_accounts ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("store: list the accounts of Git: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []GitAccount{}
	for rows.Next() {
		a, err := scanGitAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the accounts of Git: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the accounts of Git: %w", err)
	}
	return out, nil
}

// CountGitSecrets returns how many accounts have a token.
func (s *Store) CountGitSecrets(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM git_accounts WHERE secret IS NOT NULL`).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count the tokens of Git: %w", err)
	}
	return count, nil
}

// GitAccount returns an account of Git, or ErrNotFound.
func (s *Store) GitAccount(ctx context.Context, id int64) (GitAccount, error) {
	a, err := scanGitAccount(s.db.QueryRowContext(ctx, `SELECT `+gitAccountColumns+` FROM git_accounts WHERE id = ?`, id))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return GitAccount{}, fmt.Errorf("store: read the account of Git %d: %w", id, err)
	}
	return a, err
}

// CreateGitAccount stores an account of Git and returns it with its identifier.
func (s *Store) CreateGitAccount(ctx context.Context, a GitAccount) (GitAccount, error) {
	now := formatTime(s.now())
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO git_accounts (name, kind, address, login, secret, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.Name, a.Kind, a.Address, a.Login, a.Secret, now, now)
	if isUnique(err) {
		return GitAccount{}, ErrGitAccountName
	}
	if err != nil {
		return GitAccount{}, fmt.Errorf("store: create the account of Git: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return GitAccount{}, fmt.Errorf("store: create the account of Git: %w", err)
	}
	return s.GitAccount(ctx, id)
}

// UpdateGitAccount stores the name and the token of an account of Git. Its
// server never changes: the stacks that use it are of that one.
func (s *Store) UpdateGitAccount(ctx context.Context, a GitAccount) (GitAccount, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE git_accounts SET name = ?, login = ?, secret = ?, updated_at = ? WHERE id = ?`,
		a.Name, a.Login, a.Secret, formatTime(s.now()), a.ID)
	if isUnique(err) {
		return GitAccount{}, ErrGitAccountName
	}
	if err != nil {
		return GitAccount{}, fmt.Errorf("store: update the account of Git %d: %w", a.ID, err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return GitAccount{}, ErrNotFound
	}
	return s.GitAccount(ctx, a.ID)
}

// DeleteGitAccount deletes an account of Git and its token. The stacks that
// use it stay, without an account.
func (s *Store) DeleteGitAccount(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM git_accounts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete the account of Git %d: %w", id, err)
	}
	if deleted, err := result.RowsAffected(); err == nil && deleted == 0 {
		return ErrNotFound
	}
	return nil
}

// KindUpload is the kind of a StackRepository that is code that somebody
// uploaded. It has no account, address, repository, branch or webhook.
const KindUpload = "upload"

// StackRepository is where the code of a stack is.
type StackRepository struct {
	// Account is zero for a public repository, or when somebody deleted it.
	Account int64
	Kind    string
	Address string
	// Repository is as "Open-Layer/OpenDeploy".
	Repository string
	Branch     string
	// Folder is where the application is, or empty for the main one.
	Folder string
	// File is the Compose file inside of the folder, or empty when the panel
	// has it.
	File string
	// Builder is what builds without a Dockerfile, or empty for the one that
	// the panel chooses.
	Builder string

	// Hook is the random part of the address of the webhook, or empty without
	// one, and HookURL the whole address. HookSecret is encrypted. HookID is
	// its identifier in the server of the repository, when the panel created
	// it there.
	Hook       string
	HookURL    string
	HookSecret []byte
	HookID     string
	// HookAny says that the server of the repository accepts the certificate
	// that the panel makes for itself.
	HookAny bool
	// Seen is the last commit of the branch that the panel tried to deploy.
	Seen string
}

const repositoryColumns = `IFNULL(account_id, 0), kind, address, repository, branch, folder, file, builder, IFNULL(hook, ''), hook_url, hook_secret, hook_id, hook_any, seen`

func (r *StackRepository) fields() []any {
	return []any{&r.Account, &r.Kind, &r.Address, &r.Repository, &r.Branch, &r.Folder, &r.File, &r.Builder, &r.Hook, &r.HookURL, &r.HookSecret, &r.HookID, &r.HookAny, &r.Seen}
}

// StackRepository returns where the code of a stack is, or ErrNotFound for a
// stack without a repository.
func (s *Store) StackRepository(ctx context.Context, stack int64) (StackRepository, error) {
	var r StackRepository
	err := s.db.QueryRowContext(ctx, `SELECT `+repositoryColumns+` FROM stack_repositories WHERE stack_id = ?`, stack).Scan(r.fields()...)
	if errors.Is(err, sql.ErrNoRows) {
		return StackRepository{}, ErrNotFound
	}
	if err != nil {
		return StackRepository{}, fmt.Errorf("store: read the repository of a stack: %w", err)
	}
	return r, nil
}

// StackRepositories returns the repositories of the stacks of a server, by the
// identifier of the stack.
func (s *Store) StackRepositories(ctx context.Context, server int64) (map[int64]StackRepository, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT stack_id, `+repositoryColumns+` FROM stack_repositories WHERE stack_id IN (SELECT id FROM stacks WHERE server_id = ?)`, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the repositories of the stacks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]StackRepository{}
	for rows.Next() {
		var (
			id int64
			r  StackRepository
		)
		if err := rows.Scan(append([]any{&id}, r.fields()...)...); err != nil {
			return nil, fmt.Errorf("store: list the repositories of the stacks: %w", err)
		}
		out[id] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the repositories of the stacks: %w", err)
	}
	return out, nil
}

// SetStackRepository stores where the code of a stack is. Its webhook stays as it
// is, and code that somebody uploaded has none. The panel has not seen any commit
// of it.
func (s *Store) SetStackRepository(ctx context.Context, stack int64, r StackRepository) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO stack_repositories (stack_id, account_id, kind, address, repository, branch, folder, file, builder)
		VALUES (?, NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (stack_id) DO UPDATE SET account_id = excluded.account_id, kind = excluded.kind, address = excluded.address,
			repository = excluded.repository, branch = excluded.branch, folder = excluded.folder, file = excluded.file, builder = excluded.builder, seen = '',
			hook = iif(excluded.kind = 'upload', NULL, hook), hook_secret = iif(excluded.kind = 'upload', NULL, hook_secret), hook_url = iif(excluded.kind = 'upload', '', hook_url),
			hook_id = iif(excluded.kind = 'upload', '', hook_id), hook_any = iif(excluded.kind = 'upload', 0, hook_any)`,
		stack, r.Account, r.Kind, r.Address, r.Repository, r.Branch, r.Folder, r.File, r.Builder)
	if isForeign(err) {
		return ErrNoGitAccount
	}
	if err != nil {
		return fmt.Errorf("store: store the repository of a stack: %w", err)
	}
	return nil
}

// SetStackSeen stores the last commit of the branch of a stack that the panel
// tried to deploy.
func (s *Store) SetStackSeen(ctx context.Context, stack int64, hash string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE stack_repositories SET seen = ? WHERE stack_id = ?`, hash, stack); err != nil {
		return fmt.Errorf("store: store the last commit of a branch: %w", err)
	}
	return nil
}

// SetStackHook stores the webhook of a stack: the fields of r that start with
// Hook. Without the first one, it has none.
func (s *Store) SetStackHook(ctx context.Context, stack int64, r StackRepository) error {
	result, err := s.db.ExecContext(ctx, `UPDATE stack_repositories SET hook = NULLIF(?, ''), hook_url = ?, hook_secret = ?, hook_id = ?, hook_any = ? WHERE stack_id = ?`,
		r.Hook, r.HookURL, r.HookSecret, r.HookID, r.HookAny, stack)
	if err != nil {
		return fmt.Errorf("store: store the webhook of a stack: %w", err)
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return ErrNotFound
	}
	return nil
}

// StackOfHook returns which stack a webhook is of, or ErrNotFound.
func (s *Store) StackOfHook(ctx context.Context, hook string) (server int64, name string, r StackRepository, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT (SELECT server_id FROM stacks WHERE id = stack_id), (SELECT name FROM stacks WHERE id = stack_id), `+repositoryColumns+`
		FROM stack_repositories WHERE hook = ?`, hook).
		Scan(append([]any{&server, &name}, r.fields()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", StackRepository{}, ErrNotFound
	}
	if err != nil {
		return 0, "", StackRepository{}, fmt.Errorf("store: read the stack of a webhook: %w", err)
	}
	return server, name, r, nil
}

// The reasons why a release exists.
const (
	OriginPerson   = "person"
	OriginPush     = "push"
	OriginRollback = "rollback"
)

// BuiltImage is an image that the panel built for a service.
type BuiltImage struct {
	Service string `json:"service"`
	// Name is as "opendeploy/shop-web:12".
	Name string `json:"name"`
	// ID is the one that it had after its build. Somebody can give the name to
	// another image.
	ID string `json:"id"`
	// Inputs says what it was built from, to know whether another build would
	// give the same.
	Inputs string `json:"inputs"`
	// Fresh says that nothing of the server had a part in its build. Only such
	// an image can have access to the server.
	Fresh bool `json:"fresh,omitempty"`
}

// Release is a deployment of a stack with a repository.
type Release struct {
	Number     int64
	State      string
	Problem    string
	Origin     string
	User       string
	GoesBack   int64
	Branch     string
	Hash       string
	Message    string
	Author     string
	CommitAt   time.Time
	Images     []BuiltImage
	StartedAt  time.Time
	FinishedAt time.Time

	// File and Variables are only read for one release. The list does not have
	// them.
	File      string
	Variables string
}

const releaseColumns = `number, state, problem, origin, username, goes_back, branch, commit_hash, commit_message, commit_author, commit_at, images, started_at, finished_at`

func scanRelease(row scanner, more ...any) (Release, error) {
	var (
		r                       Release
		images                  string
		commitAt, start, finish sql.NullString
	)
	err := row.Scan(append([]any{&r.Number, &r.State, &r.Problem, &r.Origin, &r.User, &r.GoesBack, &r.Branch, &r.Hash, &r.Message, &r.Author, &commitAt, &images, &start, &finish}, more...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Release{}, ErrNotFound
	}
	if err == nil {
		err = moments(map[*time.Time]sql.NullString{&r.CommitAt: commitAt, &r.StartedAt: start, &r.FinishedAt: finish})
	}
	if err == nil {
		err = json.Unmarshal([]byte(images), &r.Images)
	}
	return r, err
}

// CreateRelease stores a new release of a stack, which starts now, and returns
// it with its number.
func (s *Store) CreateRelease(ctx context.Context, stack int64, r Release) (Release, error) {
	now := s.now()
	// One stack only has one deployment at a time, and the statement is one.
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO stack_releases (stack_id, number, state, origin, username, goes_back, branch, commit_hash, commit_message, commit_author, commit_at, file, variables, started_at)
		VALUES (?, (SELECT IFNULL(MAX(number), 0) + 1 FROM stack_releases WHERE stack_id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING number`,
		stack, stack, StackDeploying, r.Origin, r.User, r.GoesBack, r.Branch, r.Hash, r.Message, r.Author, nullTime(r.CommitAt), r.File, r.Variables, formatTime(now)).
		Scan(&r.Number)
	if err != nil {
		return Release{}, fmt.Errorf("store: create a release: %w", err)
	}
	return s.Release(ctx, stack, r.Number)
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return formatTime(t)
}

// UpdateRelease stores what a release found on its way: its commit, its file
// and its images.
func (s *Store) UpdateRelease(ctx context.Context, stack int64, r Release) error {
	images, err := json.Marshal(append([]BuiltImage{}, r.Images...))
	if err != nil {
		return fmt.Errorf("store: update a release: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE stack_releases SET commit_hash = ?, commit_message = ?, commit_author = ?, commit_at = ?, file = ?, images = ? WHERE stack_id = ? AND number = ?`,
		r.Hash, r.Message, r.Author, nullTime(r.CommitAt), r.File, string(images), stack, r.Number)
	if err != nil {
		return fmt.Errorf("store: update a release: %w", err)
	}
	return nil
}

// FinishRelease stores how a release ended, and what its builds wrote.
func (s *Store) FinishRelease(ctx context.Context, stack, number int64, state, problem, log string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE stack_releases SET state = ?, problem = ?, log = ?, finished_at = ? WHERE stack_id = ? AND number = ?`,
		state, problem, log, formatTime(s.now()), stack, number)
	if err != nil {
		return fmt.Errorf("store: finish a release: %w", err)
	}
	return nil
}

// Releases lists the releases of a stack, from the last one.
func (s *Store) Releases(ctx context.Context, stack int64) ([]Release, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+releaseColumns+` FROM stack_releases WHERE stack_id = ? ORDER BY number DESC`, stack)
	if err != nil {
		return nil, fmt.Errorf("store: list the releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Release{}
	for rows.Next() {
		r, err := scanRelease(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list the releases: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the releases: %w", err)
	}
	return out, nil
}

// Release returns a release with its texts, or ErrNotFound.
func (s *Store) Release(ctx context.Context, stack, number int64) (Release, error) {
	var file, variables string
	r, err := scanRelease(s.db.QueryRowContext(ctx, `SELECT `+releaseColumns+`, file, variables FROM stack_releases WHERE stack_id = ? AND number = ?`, stack, number), &file, &variables)
	if errors.Is(err, ErrNotFound) {
		return Release{}, err
	}
	if err != nil {
		return Release{}, fmt.Errorf("store: read a release: %w", err)
	}
	r.File, r.Variables = file, variables
	return r, nil
}

// ReleaseLog returns what the builds of a release wrote, or ErrNotFound.
func (s *Store) ReleaseLog(ctx context.Context, stack, number int64) (string, error) {
	var log string
	err := s.db.QueryRowContext(ctx, `SELECT log FROM stack_releases WHERE stack_id = ? AND number = ?`, stack, number).Scan(&log)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: read the log of a release: %w", err)
	}
	return log, nil
}

// DeleteReleases deletes the releases of a stack before a number.
func (s *Store) DeleteReleases(ctx context.Context, stack, before int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM stack_releases WHERE stack_id = ? AND number < ?`, stack, before); err != nil {
		return fmt.Errorf("store: delete the old releases: %w", err)
	}
	return nil
}

// UploadsInUse returns the hashes of the uploads that the stacks of a server
// need: the one of the last release of each stack, and the ones of the releases
// that worked.
func (s *Store) UploadsInUse(ctx context.Context, server int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.commit_hash FROM stack_releases r JOIN stacks s ON s.id = r.stack_id
		WHERE s.server_id = ? AND r.commit_hash <> '' AND (r.state IN ('deployed', 'deploying') OR r.number = (SELECT MAX(number) FROM stack_releases WHERE stack_id = r.stack_id))
		UNION
		SELECT r.seen FROM stack_repositories r JOIN stacks s ON s.id = r.stack_id WHERE s.server_id = ? AND r.kind = 'upload'`, server, server)
	if err != nil {
		return nil, fmt.Errorf("store: list the uploads in use: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, fmt.Errorf("store: list the uploads in use: %w", err)
		}
		out[hash] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list the uploads in use: %w", err)
	}
	return out, nil
}
