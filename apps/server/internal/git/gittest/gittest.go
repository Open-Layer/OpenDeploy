// Package gittest has a server of Git repositories for the tests. It answers
// the parts of the API of GitHub, GitLab and Gitea that the panel uses, with
// repositories that a test writes.
package gittest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha1" // Git names its commits with it.
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
)

// Token is the one that enters the server.
const Token = "test-token"

// Commit is a version of a repository.
type Commit struct {
	Hash    string
	Message string
	At      time.Time
	Files   map[string]string
}

// Hook is a webhook that somebody created.
type Hook struct {
	ID         int
	Repository string
	Body       map[string]any
}

// Config returns a value of the configuration of a webhook of Gitea or GitHub.
func (h Hook) Config(name string) string {
	config, _ := h.Body["config"].(map[string]any)
	value, _ := config[name].(string)
	return value
}

// Server is a server of repositories.
type Server struct {
	// URL is its address, for the three kinds.
	URL string

	mu       sync.Mutex
	branches map[string]map[string][]*Commit
	tags     map[string]string
	hooks    []Hook
	requests []string
	status   int
	noHooks  bool
	archives int
}

// New starts a server that ends with the test.
func New(t testing.TB) *Server {
	s := &Server{branches: map[string]map[string][]*Commit{}, tags: map[string]string{}}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

// Host returns the server as one of a kind.
func (s *Server) Host(kind git.Kind) git.Host {
	return git.Host{Kind: kind, Address: s.URL, Token: Token}
}

// Commit adds a commit to a branch, with all the files of the repository.
func (s *Server) Commit(repository, branch, message string, files map[string]string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.branches[repository] == nil {
		s.branches[repository] = map[string][]*Commit{}
	}
	history := s.branches[repository][branch]
	sum := sha1.Sum(fmt.Appendf(nil, "%s %s %d %s", repository, branch, len(history), message))
	commit := &Commit{Hash: hex.EncodeToString(sum[:]), Message: message, At: time.Date(2026, 12, 28, 10, len(history), 0, 0, time.UTC), Files: files}
	s.branches[repository][branch] = append(history, commit)
	return commit.Hash
}

// Tag gives a name to a commit. As in Git, it wins over a branch with the same
// name where any name is good.
func (s *Server) Tag(name, hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tags[name] = hash
}

// Answer makes every request fail with a status, or work again with zero.
func (s *Server) Answer(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// RefuseHooks makes the token unable to create webhooks.
func (s *Server) RefuseHooks() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noHooks = true
}

// Hooks returns the webhooks that exist.
func (s *Server) Hooks() []Hook {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.hooks)
}

// Archives says how many times somebody downloaded the code.
func (s *Server) Archives() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.archives
}

// Requests returns the paths that somebody asked for.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

func (s *Server) find(repository, ref string) *Commit {
	branches := s.branches[repository]
	if hash, found := s.tags[ref]; found {
		ref = hash
	}
	if history := branches[ref]; len(history) > 0 {
		return history[len(history)-1]
	}
	for _, history := range branches {
		for _, commit := range history {
			if commit.Hash == ref {
				return commit
			}
		}
	}
	return nil
}

func answer(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// ServeHTTP answers a request of any of the three kinds.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	escaped := r.URL.EscapedPath()
	s.requests = append(s.requests, r.Method+" "+escaped)
	var kind git.Kind
	for prefix, one := range map[string]git.Kind{"/api/v3/": git.GitHub, "/api/v4/": git.GitLab, "/api/v1/": git.Gitea} {
		if rest, found := strings.CutPrefix(escaped, prefix); found {
			kind, escaped = one, rest
		}
	}
	token := strings.TrimPrefix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "token ")
	if kind == git.GitLab {
		token = r.Header.Get("Private-Token")
	}
	switch {
	case kind == "":
		http.NotFound(w, r)
		return
	case s.status != 0:
		http.Error(w, "the test wants this", s.status)
		return
	case token != "" && token != Token:
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}

	switch escaped {
	case "user":
		if token == "" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		answer(w, map[string]any{"login": "ana", "username": "ana"})
		return
	case "version", "meta":
		answer(w, map[string]any{"version": "1"})
		return
	case "user/repos", "projects":
		list := []any{}
		names := make([]string, 0, len(s.branches))
		for name := range s.branches {
			names = append(names, name)
		}
		slices.Sort(names)
		if r.URL.Query().Get("page") == "1" || r.URL.Query().Get("page") == "" {
			for _, name := range names {
				list = append(list, s.describe(name))
			}
		}
		answer(w, list)
		return
	}

	var repository, rest string
	if kind == git.GitLab {
		parts := strings.SplitN(strings.TrimPrefix(escaped, "projects/"), "/", 2)
		repository, _ = url.PathUnescape(parts[0])
		if len(parts) > 1 {
			rest = parts[1]
		}
	} else if parts := strings.SplitN(strings.TrimPrefix(escaped, "repos/"), "/", 3); len(parts) > 1 {
		repository = parts[0] + "/" + parts[1]
		if len(parts) > 2 {
			rest = parts[2]
		}
	}
	if s.branches[repository] == nil {
		http.NotFound(w, r)
		return
	}
	s.repository(w, r, kind, repository, strings.TrimPrefix(rest, "repository/"))
}

func (s *Server) describe(name string) map[string]any {
	return map[string]any{
		"full_name": name, "path_with_namespace": name, "description": "A test", "private": true, "visibility": "private",
		"default_branch": "main", "html_url": s.URL + "/" + name, "web_url": s.URL + "/" + name,
		"pushed_at": "2026-12-28T10:00:00Z", "last_activity_at": "2026-12-28T10:00:00Z",
	}
}

func (s *Server) repository(w http.ResponseWriter, r *http.Request, kind git.Kind, name, rest string) {
	query := r.URL.Query()
	what, detail, _ := strings.Cut(rest, "/")
	detail, _ = url.PathUnescape(detail)
	switch what {
	case "":
		answer(w, s.describe(name))
	case "branches":
		if detail != "" {
			history := s.branches[name][detail]
			if len(history) == 0 {
				http.NotFound(w, r)
				return
			}
			hash := history[len(history)-1].Hash
			answer(w, map[string]any{"name": detail, "commit": map[string]any{map[bool]string{true: "sha", false: "id"}[kind == git.GitHub]: hash}})
			return
		}
		list := []any{}
		for branch := range s.branches[name] {
			list = append(list, map[string]any{"name": branch})
		}
		answer(w, list)
	case "commits":
		ref := query.Get("sha")
		if kind == git.GitLab {
			ref = detail
		}
		commit := s.find(name, ref)
		if commit == nil {
			http.NotFound(w, r)
			return
		}
		if kind == git.GitLab {
			title, _, _ := strings.Cut(commit.Message, "\n")
			answer(w, map[string]any{"id": commit.Hash, "title": title, "author_name": "Ana", "committed_date": commit.At})
			return
		}
		answer(w, []any{map[string]any{"sha": commit.Hash, "commit": map[string]any{
			"message": commit.Message, "author": map[string]any{"name": "Ana"}, "committer": map[string]any{"date": commit.At},
		}}})
	case "contents", "tree", "raw", "files":
		s.files(w, r, name, what, strings.TrimSuffix(detail, "/raw"))
	case "tarball", "archive", "archive.tar.gz":
		ref := strings.TrimSuffix(detail, ".tar.gz")
		if ref == "" {
			ref = query.Get("sha")
		}
		commit := s.find(name, ref)
		if commit == nil {
			http.NotFound(w, r)
			return
		}
		s.archives++
		_, _ = w.Write(Archive(path.Base(name)+"-"+commit.Hash[:7], commit.Files))
	case "hooks":
		s.hook(w, r, name, detail)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) files(w http.ResponseWriter, r *http.Request, name, what, at string) {
	commit := s.find(name, r.URL.Query().Get("ref"))
	if commit == nil {
		http.NotFound(w, r)
		return
	}
	if what == "tree" {
		at = r.URL.Query().Get("path")
	}
	if content, found := commit.Files[at]; found {
		_, _ = io.WriteString(w, content)
		return
	}
	list, seen := []any{}, map[string]bool{}
	for file := range commit.Files {
		inside := file
		if at != "" {
			var found bool
			if inside, found = strings.CutPrefix(file, at+"/"); !found {
				continue
			}
		}
		first, _, folder := strings.Cut(inside, "/")
		if seen[first] {
			continue
		}
		seen[first] = true
		kind := map[bool]string{true: "dir", false: "file"}[folder]
		list = append(list, map[string]any{"name": first, "type": kind})
	}
	if at != "" && len(list) == 0 {
		http.NotFound(w, r)
		return
	}
	answer(w, list)
}

func (s *Server) hook(w http.ResponseWriter, r *http.Request, name, id string) {
	if s.noHooks {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodDelete {
		before := len(s.hooks)
		s.hooks = slices.DeleteFunc(s.hooks, func(h Hook) bool { return h.Repository == name && fmt.Sprint(h.ID) == id })
		if len(s.hooks) == before {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	hook := Hook{ID: len(s.hooks) + 1, Repository: name}
	_ = json.NewDecoder(r.Body).Decode(&hook.Body)
	s.hooks = append(s.hooks, hook)
	w.WriteHeader(http.StatusCreated)
	answer(w, map[string]any{"id": hook.ID})
}

// Archive writes files as the servers do, inside of a folder.
func Archive(folder string, files map[string]string) []byte {
	var out bytes.Buffer
	compressed := gzip.NewWriter(&out)
	writer := tar.NewWriter(compressed)
	// GitHub writes the commit in a header of the whole archive.
	_ = writer.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "a commit"}})
	_ = writer.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder + "/", Mode: 0o755})
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	made := map[string]bool{}
	for _, name := range names {
		for at, r := range name {
			if r == '/' && !made[name[:at]] {
				made[name[:at]] = true
				_ = writer.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: folder + "/" + name[:at] + "/", Mode: 0o755})
			}
		}
		mode := int64(0o644)
		if strings.HasSuffix(name, ".sh") {
			mode = 0o755
		}
		_ = writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: folder + "/" + name, Mode: mode, Size: int64(len(files[name]))})
		_, _ = io.WriteString(writer, files[name])
	}
	_ = writer.Close()
	_ = compressed.Close()
	return out.Bytes()
}
