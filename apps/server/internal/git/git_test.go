package git_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git/gittest"
)

func TestTheThreeKinds(t *testing.T) {
	ctx := context.Background()
	server, client := gittest.New(t), git.NewClient(nil)
	files := map[string]string{"Dockerfile": "FROM scratch", "app/main.go": "package main", "with space/a#b?.txt": "odd"}
	first := server.Commit("team/shop", "main", "The first one", files)
	last := server.Commit("team/shop", "main", "Fix the cart\n\nA long text.", files)
	side := server.Commit("team/shop", "feature/new cart", "Another", files)

	for _, kind := range git.Kinds {
		t.Run(string(kind), func(t *testing.T) {
			host := server.Host(kind)
			if name, err := client.Account(ctx, host); err != nil || name != "ana" {
				t.Errorf("the account is %q, %v", name, err)
			}
			if err := client.Alive(ctx, git.Host{Kind: kind, Address: host.Address}); err != nil {
				t.Errorf("without a token: %v", err)
			}
			list, err := client.Repositories(ctx, host)
			if err != nil || len(list) != 1 || list[0].Path != "team/shop" || list[0].Branch != "main" || !list[0].Private || list[0].ChangedAt.IsZero() || list[0].Web != server.URL+"/team/shop" {
				t.Errorf("the repositories are %+v, %v", list, err)
			}
			if one, err := client.Repository(ctx, host, "team/shop"); err != nil || one != list[0] {
				t.Errorf("the repository is %+v, %v", one, err)
			}
			branches, err := client.Branches(ctx, host, "team/shop")
			if slices.Sort(branches); err != nil || !slices.Equal(branches, []string{"main"}) {
				// Git has no branch with a space.
				t.Errorf("the branches are %q, %v", branches, err)
			}
			for ref, want := range map[string]string{"main": last, first: first, side: side} {
				if commit, err := client.Commit(ctx, host, "team/shop", ref); err != nil || commit.Hash != want || commit.Author != "Ana" || commit.At.IsZero() || strings.Contains(commit.Message, "\n") {
					t.Errorf("the commit of %s is %+v, %v", ref, commit, err)
				}
			}
			found, err := client.Files(ctx, host, "team/shop", "main", "")
			slices.SortFunc(found, func(a, b git.File) int { return strings.Compare(a.Name, b.Name) })
			if err != nil || !slices.Equal(found, []git.File{{Name: "Dockerfile"}, {Name: "app", Folder: true}, {Name: "with space", Folder: true}}) {
				t.Errorf("the files are %+v, %v", found, err)
			}
			if inside, err := client.Files(ctx, host, "team/shop", last, "app"); err != nil || !slices.Equal(inside, []git.File{{Name: "main.go"}}) {
				t.Errorf("the files of a folder are %+v, %v", inside, err)
			}
			for name, want := range map[string]string{"Dockerfile": "FROM scratch", "./app/main.go": "package main", "with space/a#b?.txt": "odd"} {
				if content, err := client.File(ctx, host, "team/shop", "main", name); err != nil || string(content) != want {
					t.Errorf("%s has %q, %v", name, content, err)
				}
			}
			var archive bytes.Buffer
			if err := client.Archive(ctx, host, "team/shop", first, &archive); err != nil || archive.Len() < 100 {
				t.Errorf("the archive has %d bytes, %v", archive.Len(), err)
			}

			id, err := client.CreateHook(ctx, host, "team/shop", git.Hook{URL: "https://panel.example.com/hook", Secret: "s3cret", Branch: "main"})
			if err != nil || id != "1" {
				t.Errorf("the webhook is %q, %v", id, err)
			}
			if err := client.DeleteHook(ctx, host, "team/shop", id); err != nil || len(server.Hooks()) != 0 {
				t.Errorf("deleting the webhook: %v", err)
			}

			server.Tag("main", first)
			if commit, err := client.Commit(ctx, host, "team/shop", "main"); err != nil || commit.Hash != last {
				t.Errorf("a tag with the name of the branch won: %+v, %v", commit, err)
			}
			server.Tag("main", last)
			if _, err := client.Commit(ctx, host, "team/shop", "no-such-branch"); !errors.Is(err, git.ErrNotFound) {
				t.Errorf("a branch that does not exist: %v", err)
			}
			if _, err := client.Repository(ctx, host, "team/other"); !errors.Is(err, git.ErrNotFound) {
				t.Errorf("a repository that does not exist: %v", err)
			}
			host.Token = "another"
			if _, err := client.Repositories(ctx, host); !errors.Is(err, git.ErrToken) {
				t.Errorf("another token: %v", err)
			}
		})
	}
}

func TestErrorsOfAServer(t *testing.T) {
	server, client := gittest.New(t), git.NewClient(nil)
	server.Commit("team/shop", "main", "One", nil)
	for status, want := range map[int]error{401: git.ErrToken, 403: git.ErrForbidden, 404: git.ErrNotFound, 429: git.ErrLimited, 500: git.ErrStrange, 204: git.ErrStrange} {
		server.Answer(status)
		if _, err := client.Repository(t.Context(), server.Host(git.GitHub), "team/shop"); !errors.Is(err, want) {
			t.Errorf("%d is %v", status, err)
		}
	}
	host := server.Host(git.Gitea)
	host.Address = "http://127.0.0.1:1"
	if _, err := client.Repository(t.Context(), host, "team/shop"); !errors.Is(err, git.ErrUnreachable) || strings.Contains(err.Error(), gittest.Token) {
		t.Errorf("nobody there: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Repository(ctx, server.Host(git.Gitea), "team/shop"); !errors.Is(err, context.Canceled) {
		t.Errorf("somebody who left: %v", err)
	}
}

// The token never goes to another host, whatever the server says.
func TestTheTokenStaysAtHome(t *testing.T) {
	var got http.Header
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = w.Write(gittest.Archive("x", nil))
	}))
	defer other.Close()
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the panel went to a place without HTTPS") }))
	defer plain.Close()
	to := other.URL
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) }))
	defer server.Close()

	client := git.NewClient(other.Client().Transport)
	for _, kind := range git.Kinds {
		got = nil
		var out bytes.Buffer
		err := client.Archive(t.Context(), git.Host{Kind: kind, Address: server.URL, Token: gittest.Token}, "team/shop", strings.Repeat("a", 40), &out)
		if err != nil || got == nil {
			t.Fatalf("%s: %v", kind, err)
		}
		for name, values := range got {
			if strings.Contains(strings.Join(values, " "), gittest.Token) {
				t.Errorf("%s: the other host received %s: %s", kind, name, values)
			}
		}
	}
	to = plain.URL
	if _, err := client.Repository(t.Context(), git.Host{Kind: git.Gitea, Address: server.URL, Token: gittest.Token}, "team/shop"); !errors.Is(err, git.ErrUnreachable) {
		t.Errorf("a redirection without HTTPS: %v", err)
	}
}

// What changes something, as the webhook with its secret, never goes to another
// host.
func TestChangesStayAtHome(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the other host received %s %s", r.Method, r.URL)
	}))
	defer other.Close()
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, status) }))
		defer server.Close()
		client, host := git.NewClient(other.Client().Transport), git.Host{Kind: git.Gitea, Address: server.URL, Token: gittest.Token}
		if _, err := client.CreateHook(t.Context(), host, "team/shop", git.Hook{URL: "https://panel.example.com", Secret: "s3cret"}); !errors.Is(err, git.ErrUnreachable) {
			t.Errorf("creating with %d: %v", status, err)
		}
		if err := client.DeleteHook(t.Context(), host, "team/shop", "1"); !errors.Is(err, git.ErrUnreachable) {
			t.Errorf("deleting with %d: %v", status, err)
		}
	}
}

func TestAnAnswerThatIsTooLong(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		block := bytes.Repeat([]byte("a"), 1<<20)
		for range 700 {
			if _, err := w.Write(block); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	client, host := git.NewClient(nil), git.Host{Kind: git.Gitea, Address: server.URL}
	if _, err := client.Repository(t.Context(), host, "team/shop"); !errors.Is(err, git.ErrStrange) {
		t.Errorf("a document: %v", err)
	}
	if _, err := client.File(t.Context(), host, "team/shop", "main", "Dockerfile"); !errors.Is(err, git.ErrTooLarge) {
		t.Errorf("a file: %v", err)
	}
	if err := client.Archive(t.Context(), host, "team/shop", strings.Repeat("a", 40), &bytes.Buffer{}); !errors.Is(err, git.ErrStrange) {
		t.Errorf("an archive that is not one: %v", err)
	}
}

func TestNames(t *testing.T) {
	for name, want := range map[string]bool{
		"Open-Layer/OpenDeploy": true, "a/b.c_d": true, "shop": false, "": false, "a/..": false, "../a": false, "a/b/c": false, "a//b": false, "a/b?x": false, "a/b#c": false, "/a/b": false,
	} {
		if git.GitHub.ValidRepository(name) != want {
			t.Errorf("a repository of GitHub called %q", name)
		}
	}
	if !git.GitLab.ValidRepository("team/web/shop") || git.GitLab.ValidRepository("team/../shop") {
		t.Error("the groups of GitLab")
	}
	for name, want := range map[string]bool{
		"main": true, "feature/new-cart": true, "v1.2": true, "ñ": true, "": false, "a b": false, "a..b": false, "/a": false, "a/": false, "-a": false, "a.lock": false, "a@{1}": false, "a~1": false, "a:b": false, "a\nb": false, ".a": false, "a/.b": false, strings.Repeat("a", 40): false,
	} {
		if git.ValidBranch(name) != want {
			t.Errorf("a branch called %q", name)
		}
	}
}

func signature(body, secret string) string {
	sum := hmac.New(sha256.New, []byte(secret))
	sum.Write([]byte(body))
	return hex.EncodeToString(sum.Sum(nil))
}

func TestPushed(t *testing.T) {
	const secret = "s3cret"
	push := `{"ref":"refs/heads/feature/cart","after":"` + strings.Repeat("a", 40) + `"}`
	header := func(pairs ...string) http.Header {
		out := http.Header{}
		for i := 0; i < len(pairs); i += 2 {
			out.Set(pairs[i], pairs[i+1])
		}
		return out
	}
	for name, test := range map[string]struct {
		kind   git.Kind
		header http.Header
		body   string
		branch string
		err    error
	}{
		"GitHub": {git.GitHub, header("X-GitHub-Event", "push", "X-Hub-Signature-256", "sha256="+signature(push, secret)), push, "feature/cart", nil},
		"GitLab": {git.GitLab, header("X-Gitlab-Event", "Push Hook", "X-Gitlab-Token", secret), push, "feature/cart", nil},
		"Gitea":  {git.Gitea, header("X-Gitea-Event", "push", "X-Gitea-Signature", signature(push, secret)), push, "feature/cart", nil},

		"another secret":           {git.GitHub, header("X-GitHub-Event", "push", "X-Hub-Signature-256", "sha256="+signature(push, "other")), push, "", git.ErrSignature},
		"another body":             {git.Gitea, header("X-Gitea-Event", "push", "X-Gitea-Signature", signature(push, secret)), push + " ", "", git.ErrSignature},
		"no signature":             {git.GitHub, header("X-GitHub-Event", "push"), push, "", git.ErrSignature},
		"the token of another":     {git.GitLab, header("X-Gitlab-Event", "Push Hook", "X-Gitlab-Token", "s3cre"), push, "", git.ErrSignature},
		"the header of another":    {git.GitHub, header("X-GitHub-Event", "push", "X-Gitlab-Token", secret), push, "", git.ErrSignature},
		"a ping":                   {git.GitHub, header("X-GitHub-Event", "ping", "X-Hub-Signature-256", "sha256="+signature("{}", secret)), "{}", "", nil},
		"a tag":                    {git.GitLab, header("X-Gitlab-Event", "Push Hook", "X-Gitlab-Token", secret), `{"ref":"refs/tags/v1","after":"aa"}`, "", nil},
		"a branch that is deleted": {git.GitLab, header("X-Gitlab-Event", "Push Hook", "X-Gitlab-Token", secret), `{"ref":"refs/heads/a","after":"` + strings.Repeat("0", 40) + `"}`, "", nil},
		"a form":                   {git.GitHub, header("X-GitHub-Event", "push", "X-Hub-Signature-256", "sha256="+signature("payload=1", secret)), "payload=1", "", git.ErrStrange},
	} {
		push, err := git.Pushed(test.kind, test.header, []byte(test.body), secret)
		if push.Branch != test.branch || (push.Hash == "") != (test.branch == "") || !errors.Is(err, test.err) {
			t.Errorf("%s: %+v, %v", name, push, err)
		}
	}
	if _, err := git.Pushed(git.GitLab, header("X-Gitlab-Event", "Push Hook"), []byte(push), ""); !errors.Is(err, git.ErrSignature) {
		t.Errorf("without a secret: %v", err)
	}
}

// The pages of a list can come with less than what the panel asks for, and an
// organization can have repositories that the list of the account does not.
func TestEveryRepositoryOfAToken(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		where := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/v3"), "/api/v1")
		asked = append(asked, where+" "+page)
		switch where + " " + page {
		case "/user/repos 1":
			w.Header().Set("Link", `<https://api.example.com/user/repos?page=2>; rel="next", <https://api.example.com/user/repos?page=3>; rel="last"`)
			_, _ = w.Write([]byte(`[{"full_name": "ana/old", "pushed_at": "2020-01-01T00:00:00Z", "archived": true}]`))
		case "/user/repos 2":
			w.Header().Set("Link", `<https://api.example.com/user/repos?page=3>; rel="next"`)
			_, _ = w.Write([]byte(`[]`))
		case "/user/repos 3":
			w.Header().Set("Link", `<https://api.example.com/user/repos?page=1>; rel="first"`)
			_, _ = w.Write([]byte(`[{"full_name": "Shop/.github", "pushed_at": "2025-01-01T00:00:00Z"}]`))
		case "/user/orgs 1":
			_, _ = w.Write([]byte(`[{"login": "Shop"}, {"username": "Closed"}, {"login": "../x"}]`))
		case "/orgs/Shop/repos 1":
			_, _ = w.Write([]byte(`[{"full_name": "shop/.GitHub", "pushed_at": "2025-01-01T00:00:00Z"}, {"full_name": "Shop/web", "pushed_at": "2026-01-01T00:00:00Z"}]`))
		default:
			http.Error(w, "no", http.StatusForbidden)
		}
	}))
	defer server.Close()
	for _, kind := range []git.Kind{git.GitHub, git.Gitea} {
		asked = nil
		found, err := git.NewClient(nil).Repositories(t.Context(), git.Host{Kind: kind, Address: server.URL, Token: "x"})
		var names []string
		for _, one := range found {
			names = append(names, one.Path)
		}
		if err != nil || !slices.Equal(names, []string{"Shop/web", "Shop/.github", "ana/old"}) || !found[2].Archived || found[0].Archived {
			t.Errorf("%s: the repositories are %+v, %v", kind, found, err)
		}
		if want := []string{"/user/repos 1", "/user/repos 2", "/user/repos 3", "/user/orgs 1", "/orgs/Shop/repos 1", "/orgs/Closed/repos 1"}; !slices.Equal(asked, want) {
			t.Errorf("%s: the panel asked for %q", kind, asked)
		}
	}
}
