package git

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Repository is a repository of a server.
type Repository struct {
	// Path is as "Open-Layer/OpenDeploy".
	Path        string
	Description string
	Private     bool
	// Archived says that nobody can push to it anymore.
	Archived bool
	// Branch is the main one.
	Branch string
	// Web is its page.
	Web       string
	ChangedAt time.Time
}

// Commit is a version of the code.
type Commit struct {
	Hash string
	// Message is only its first line.
	Message string
	Author  string
	At      time.Time
}

// File is something in a folder of a repository.
type File struct {
	Name   string
	Folder bool
}

// repository is how the three kinds describe one.
type repository struct {
	// GitHub and Gitea.
	FullName string    `json:"full_name"`
	Private  bool      `json:"private"`
	HTMLURL  string    `json:"html_url"`
	PushedAt time.Time `json:"pushed_at"`
	Updated  time.Time `json:"updated_at"`
	// GitLab.
	PathWithNamespace string    `json:"path_with_namespace"`
	Visibility        string    `json:"visibility"`
	WebURL            string    `json:"web_url"`
	LastActivityAt    time.Time `json:"last_activity_at"`
	// All of them. An empty repository has no branch.
	Archived      bool    `json:"archived"`
	Description   *string `json:"description"`
	DefaultBranch *string `json:"default_branch"`
}

func (r repository) clean(host Host) Repository {
	out := Repository{Path: r.FullName, Private: r.Private, Archived: r.Archived, Web: r.HTMLURL, ChangedAt: r.PushedAt}
	if out.ChangedAt.IsZero() {
		out.ChangedAt = r.Updated
	}
	if host.Kind == GitLab {
		out = Repository{Path: r.PathWithNamespace, Private: r.Visibility != "" && r.Visibility != "public", Archived: r.Archived, Web: r.WebURL, ChangedAt: r.LastActivityAt}
	}
	if r.Description != nil {
		out.Description = firstLine(*r.Description, 300)
	}
	if r.DefaultBranch != nil {
		out.Branch = *r.DefaultBranch
	}
	// A page is a link for a person, so it has to be one of that server.
	if !strings.HasPrefix(out.Web, host.Address+"/") {
		out.Web = host.Address + "/" + out.Path
	}
	return out
}

// firstLine keeps the start of a text that somebody else wrote.
func firstLine(text string, most int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(strings.ToValidUTF8(line, "\uFFFD"))
	if runes := []rune(line); len(runes) > most {
		return string(runes[:most-1]) + "…"
	}
	return line
}

// Account returns the name of the owner of the token.
func (c *Client) Account(ctx context.Context, host Host) (string, error) {
	var user struct {
		Login    string `json:"login"`
		Username string `json:"username"`
	}
	if err := c.ask(ctx, host, call{path: "/user"}, &user); err != nil {
		return "", err
	}
	name := user.Login
	if host.Kind == GitLab || name == "" {
		name = user.Username
	}
	if name == "" {
		return "", fmt.Errorf("%w: it does not say whose the token is", ErrStrange)
	}
	return firstLine(name, 100), nil
}

// Alive says whether a server without a token is one of its kind.
func (c *Client) Alive(ctx context.Context, host Host) error {
	var out any
	switch host.Kind {
	case GitHub:
		return c.ask(ctx, host, call{path: "/meta"}, &out)
	case GitLab:
		return c.ask(ctx, host, call{path: "/projects", query: url.Values{"per_page": {"1"}}}, &out)
	}
	return c.ask(ctx, host, call{path: "/version"}, &out)
}

// maxPages is how many pages of a list the panel reads, and maxOrganizations how
// many organizations of an account it asks.
const (
	maxPages         = 50
	maxOrganizations = 50
)

// pages reads a list that comes in pages of a size.
func pages[T any](ctx context.Context, c *Client, host Host, in call, size int) ([]T, error) {
	var out []T
	if in.query == nil {
		in.query = url.Values{}
	}
	name := "per_page"
	if host.Kind == Gitea {
		name, size = "limit", min(size, 50)
	}
	in.query.Set(name, strconv.Itoa(size))
	for page := 1; page <= maxPages; page++ {
		in.query.Set("page", strconv.Itoa(page))
		var found []T
		header, err := c.answer(ctx, host, in, &found)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
		if !another(header, len(found) >= size) {
			break
		}
	}
	return out, nil
}

// another says whether a list has one more page. A page can have less than what
// the panel asks for and not be the last one: GitHub takes out of each page what
// the token does not reach, and Gitea can have a lower limit. full is only for a
// server that does not say it.
func another(header http.Header, full bool) bool {
	if link := header.Get("Link"); link != "" {
		return strings.Contains(link, `rel="next"`)
	}
	if next, found := header["X-Next-Page"]; found {
		return next[0] != ""
	}
	return full
}

// Repositories lists the repositories of a token, from the one that changed
// last. A person can also write the path of one that is not there.
func (c *Client) Repositories(ctx context.Context, host Host) ([]Repository, error) {
	in := call{path: "/user/repos", query: url.Values{"sort": {"pushed"}}}
	if host.Kind == GitLab {
		in = call{path: "/projects", query: url.Values{"membership": {"true"}, "order_by": {"last_activity_at"}}}
	}
	found, err := pages[repository](ctx, c, host, in, 100)
	if err != nil {
		return nil, err
	}
	if host.Kind != GitLab {
		found = append(found, c.ofOrganizations(ctx, host)...)
	}
	out, seen := make([]Repository, 0, len(found)), map[string]bool{}
	for _, r := range found {
		clean := r.clean(host)
		if name := strings.ToLower(clean.Path); !seen[name] && host.Kind.ValidRepository(clean.Path) {
			seen[name] = true
			out = append(out, clean)
		}
	}
	slices.SortStableFunc(out, func(a, b Repository) int { return b.ChangedAt.Compare(a.ChangedAt) })
	return out, nil
}

// ofOrganizations lists the repositories of the organizations of an account. The
// list of the account leaves out the ones that a person only reaches because the
// organization lets all of its members read them. A token that cannot ask for
// them has the others.
func (c *Client) ofOrganizations(ctx context.Context, host Host) []repository {
	organizations, err := pages[struct {
		// GitHub says login, and Gitea username.
		Login    string `json:"login"`
		Username string `json:"username"`
	}](ctx, c, host, call{path: "/user/orgs"}, 100)
	if err != nil {
		return nil
	}
	var out []repository
	for _, one := range organizations[:min(len(organizations), maxOrganizations)] {
		name := cmp.Or(one.Login, one.Username)
		if !host.Kind.ValidRepository(name + "/x") {
			continue
		}
		found, err := pages[repository](ctx, c, host, call{path: "/orgs/" + name + "/repos"}, 100)
		if err == nil {
			out = append(out, found...)
		}
	}
	return out
}

// Repository describes a repository.
func (c *Client) Repository(ctx context.Context, host Host, name string) (Repository, error) {
	var found repository
	if err := c.ask(ctx, host, call{path: host.base(name)}, &found); err != nil {
		return Repository{}, err
	}
	out := found.clean(host)
	if !host.Kind.ValidRepository(out.Path) {
		return Repository{}, fmt.Errorf("%w: the repository has no name", ErrStrange)
	}
	return out, nil
}

// Branches lists the names of the branches of a repository.
func (c *Client) Branches(ctx context.Context, host Host, name string) ([]string, error) {
	in := call{path: host.base(name) + "/branches"}
	if host.Kind == GitLab {
		in.path = host.base(name) + "/repository/branches"
	}
	found, err := pages[struct {
		Name string `json:"name"`
	}](ctx, c, host, in, 100)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(found))
	for _, branch := range found {
		if ValidBranch(branch.Name) {
			out = append(out, branch.Name)
		}
	}
	return out, nil
}

// head returns the hash of the last commit of a branch. It asks for the branch,
// because a tag with its name can win over it where a server accepts any name,
// and whoever creates tags cannot always push to the branch.
func (c *Client) head(ctx context.Context, host Host, name, branch string) (string, error) {
	in := call{path: host.base(name) + "/branches/" + escapePath(branch)}
	if host.Kind == GitLab {
		in.path = host.base(name) + "/repository/branches/" + url.PathEscape(branch)
	}
	var found struct {
		Commit struct {
			// GitHub says sha, and the others id.
			SHA string `json:"sha"`
			ID  string `json:"id"`
		} `json:"commit"`
	}
	if err := c.ask(ctx, host, in, &found); err != nil {
		return "", err
	}
	hash := found.Commit.SHA
	if host.Kind != GitHub {
		hash = found.Commit.ID
	}
	if !ValidHash(hash) {
		return "", fmt.Errorf("%w: the branch has no commit", ErrStrange)
	}
	return hash, nil
}

// Commit describes a commit: the last one of a branch, or the one of a hash.
func (c *Client) Commit(ctx context.Context, host Host, name, ref string) (Commit, error) {
	var out Commit
	if !ValidHash(ref) {
		hash, err := c.head(ctx, host, name, ref)
		if err != nil {
			return Commit{}, err
		}
		ref = hash
	}
	if host.Kind == GitLab {
		var found struct {
			ID     string    `json:"id"`
			Title  string    `json:"title"`
			Author string    `json:"author_name"`
			At     time.Time `json:"committed_date"`
		}
		if err := c.ask(ctx, host, call{path: host.base(name) + "/repository/commits/" + url.PathEscape(ref)}, &found); err != nil {
			return Commit{}, err
		}
		out = Commit{Hash: found.ID, Message: found.Title, Author: found.Author, At: found.At}
	} else {
		var found []struct {
			SHA    string `json:"sha"`
			Commit struct {
				Message string `json:"message"`
				Author  struct {
					Name string `json:"name"`
				} `json:"author"`
				Committer struct {
					Date time.Time `json:"date"`
				} `json:"committer"`
			} `json:"commit"`
		}
		// The list, and not the commit itself, which comes with every change
		// of its files.
		query := url.Values{"sha": {ref}, "per_page": {"1"}}
		if host.Kind == Gitea {
			query = url.Values{"sha": {ref}, "limit": {"1"}, "stat": {"false"}, "verification": {"false"}, "files": {"false"}}
		}
		if err := c.ask(ctx, host, call{path: host.base(name) + "/commits", query: query}, &found); err != nil {
			return Commit{}, err
		}
		if len(found) == 0 {
			return Commit{}, ErrNotFound
		}
		first := found[0]
		out = Commit{Hash: first.SHA, Message: first.Commit.Message, Author: first.Commit.Author.Name, At: first.Commit.Committer.Date}
	}
	if !ValidHash(out.Hash) {
		return Commit{}, fmt.Errorf("%w: the commit has no identifier", ErrStrange)
	}
	out.Message, out.Author = firstLine(out.Message, 200), firstLine(out.Author, 100)
	out.At = out.At.UTC()
	return out, nil
}

// escapePath escapes each part of a path of a repository.
func escapePath(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// Files lists a folder of a repository. The main one is "".
func (c *Client) Files(ctx context.Context, host Host, name, ref, folder string) ([]File, error) {
	folder, valid := CleanPath(folder)
	if !valid {
		// With "..", it would be another operation of the API of the server.
		return nil, ErrNotFound
	}
	in := call{path: host.base(name) + "/contents", query: url.Values{"ref": {ref}}}
	if folder != "" {
		in.path += "/" + escapePath(folder)
	}
	if host.Kind == GitLab {
		in = call{path: host.base(name) + "/repository/tree", query: url.Values{"ref": {ref}, "path": {folder}, "per_page": {"100"}}}
	}
	var found []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := c.ask(ctx, host, in, &found); err != nil {
		return nil, err
	}
	out := make([]File, 0, len(found))
	for _, file := range found {
		out = append(out, File{Name: file.Name, Folder: file.Type == "dir" || file.Type == "tree"})
	}
	return out, nil
}

// File reads a file of a repository.
func (c *Client) File(ctx context.Context, host Host, name, ref, file string) ([]byte, error) {
	file, valid := CleanPath(file)
	if !valid || file == "" {
		return nil, ErrNotFound
	}
	in := call{path: host.base(name) + "/raw/" + escapePath(file), query: url.Values{"ref": {ref}}}
	switch host.Kind {
	case GitHub:
		in.path, in.accept = host.base(name)+"/contents/"+escapePath(file), "application/vnd.github.raw+json"
	case GitLab:
		in.path = host.base(name) + "/repository/files/" + url.PathEscape(file) + "/raw"
	}
	ctx, cancel := context.WithTimeoutCause(ctx, requestTime, errSilent)
	defer cancel()
	response, err := c.open(ctx, host, in)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(io.LimitReader(response.Body, MaxFile+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if len(content) > MaxFile {
		return nil, ErrTooLarge
	}
	return content, nil
}

// Archive writes the code of a commit, as a tar compressed with gzip. All of it
// is inside of one folder.
func (c *Client) Archive(ctx context.Context, host Host, name, hash string, out io.Writer) error {
	in := call{path: host.base(name) + "/tarball/" + hash}
	switch host.Kind {
	case GitLab:
		in = call{path: host.base(name) + "/repository/archive.tar.gz", query: url.Values{"sha": {hash}}}
	case Gitea:
		in.path = host.base(name) + "/archive/" + hash + ".tar.gz"
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	silent := time.AfterFunc(2*silence, func() { cancel(errSilent) })
	defer silent.Stop()
	response, err := c.open(ctx, host, in)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	buffer, total := make([]byte, 64<<10), 0
	for {
		silent.Reset(silence)
		n, err := response.Body.Read(buffer)
		if total == 0 && n > 1 && !bytes.HasPrefix(buffer[:n], []byte{0x1f, 0x8b}) {
			return fmt.Errorf("%w: the archive is not one", ErrStrange)
		}
		if total += n; total > MaxArchive {
			return ErrTooLarge
		}
		if _, err := out.Write(buffer[:n]); err != nil {
			return err
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			if ctx.Err() != nil && context.Cause(ctx) != errSilent {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %w", ErrUnreachable, err)
		}
	}
}

// Hook is a webhook that the panel creates.
type Hook struct {
	// URL is the address of the panel that receives it.
	URL    string
	Secret string
	Branch string
	// AnyCertificate accepts the certificate that the panel makes for itself.
	// What goes there is only a notice, with a signature. In Gitea, only its
	// administrator can choose it.
	AnyCertificate bool
}

// CreateHook asks a server to say to the panel when somebody pushes, and
// returns the identifier of the webhook there.
func (c *Client) CreateHook(ctx context.Context, host Host, name string, hook Hook) (string, error) {
	config := map[string]string{"url": hook.URL, "content_type": "json", "secret": hook.Secret}
	if hook.AnyCertificate {
		config["insecure_ssl"] = "1"
	}
	in := call{method: http.MethodPost, path: host.base(name) + "/hooks"}
	switch host.Kind {
	case GitHub:
		in.body = map[string]any{"name": "web", "active": true, "events": []string{"push"}, "config": config}
	case GitLab:
		in.body = map[string]any{
			"url": hook.URL, "token": hook.Secret, "push_events": true, "push_events_branch_filter": hook.Branch,
			"enable_ssl_verification": !hook.AnyCertificate, "name": "OpenDeploy",
		}
	default:
		in.body = map[string]any{"type": "gitea", "active": true, "events": []string{"push"}, "branch_filter": hook.Branch, "config": config}
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := c.ask(ctx, host, in, &created); err != nil {
		return "", err
	}
	if created.ID == 0 {
		return "", fmt.Errorf("%w: the webhook has no identifier", ErrStrange)
	}
	return strconv.FormatInt(created.ID, 10), nil
}

// DeleteHook deletes a webhook that the panel created.
func (c *Client) DeleteHook(ctx context.Context, host Host, name, id string) error {
	return c.ask(ctx, host, call{method: http.MethodDelete, path: host.base(name) + "/hooks/" + url.PathEscape(id)}, nil)
}
