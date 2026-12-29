//go:build integration

package repositories

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
)

func TestMain(m *testing.M) { os.Exit(dockertest.RunWithPort(m)) }

const giteaImage = "gitea/gitea:1.27.3-rootless"

// output runs a command in a container.
func output(ctx context.Context, t *testing.T, engine docker.Engine, container string, command ...string) string {
	t.Helper()
	terminal, err := engine.OpenTerminal(ctx, container, docker.TerminalOptions{Command: command, Cols: 500, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	content, _ := io.ReadAll(terminal)
	return strings.TrimSpace(string(content))
}

// The server of the other tests is one that this project wrote. This one is the
// real Gitea, with a private repository. It listens on a port of 127.0.0.1 of
// the machine of the tests.
func TestIntegrationGitea(t *testing.T) {
	engine := dockertest.Real(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	var random [8]byte
	_, _ = rand.Read(random[:])
	name, password := "opendeploy-test-"+hex.EncodeToString(random[:4]), hex.EncodeToString(random[:])
	everything := docker.ChangeOptions{AllowHostAccess: true}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, container := range []string{name + "-gitea", name + "-hook"} {
			_ = engine.RemoveContainer(ctx, container, docker.RemoveOptions{Force: true, Volumes: true})
		}
		_ = engine.RemoveNetwork(ctx, name)
		_ = engine.Close()
	})

	labels := map[string]string{"io.opendeploy.test": "1"}
	if _, err := engine.CreateNetwork(ctx, docker.NetworkSpec{Name: name, Driver: "bridge", Labels: labels}, everything); err != nil {
		t.Fatal(err)
	}
	start := func(spec docker.ContainerSpec) {
		t.Helper()
		if err := engine.PullImage(ctx, spec.Image, nil, everything, func(docker.PullProgress) error { return nil }); err != nil {
			t.Fatal(err)
		}
		spec.Labels, spec.Networks = labels, []string{name}
		if _, err := engine.CreateContainer(ctx, spec, everything); err != nil {
			t.Fatal(err)
		}
	}
	// It keeps each notice that it receives, and then answers.
	start(docker.ContainerSpec{Name: name + "-hook", Image: "busybox:stable", Init: true, Command: []string{"sh", "-c", `cat > /tmp/read <<'END'
size=0
notice=/tmp/notice.$$
while read -r line; do
  echo "$line" >> "$notice"
  case "$line" in [Cc]ontent-[Ll]ength:*) size=$(echo "$line" | tr -dc 0-9) ;; esac
  [ "$(echo "$line" | tr -d '\r')" ] || break
done
head -c "$size" >> "$notice"
printf 'HTTP/1.1 202 Accepted\r\nContent-Length: 0\r\nConnection: close\r\n\r\n'
mv "$notice" "/tmp/whole.$$"
END
exec nc -lk -p 8080 -e sh /tmp/read`}})
	start(docker.ContainerSpec{
		Name: name + "-gitea", Image: giteaImage, Init: true,
		Ports: dockertest.Published(3000),
		Env: []docker.EnvVar{
			{Name: "GITEA__security__INSTALL_LOCK", Value: "true"}, {Name: "GITEA__database__DB_TYPE", Value: "sqlite3"},
			{Name: "GITEA__webhook__ALLOWED_HOST_LIST", Value: "*"}, {Name: "GITEA__server__START_SSH_SERVER", Value: "false"},
		},
	})
	address := fmt.Sprintf("http://127.0.0.1:%d", dockertest.Port())
	client := git.NewClient(nil)
	for client.Alive(ctx, git.Host{Kind: git.Gitea, Address: address}) != nil {
		select {
		case <-ctx.Done():
			t.Fatal("Gitea does not answer")
		case <-time.After(500 * time.Millisecond):
		}
	}
	// ask uses the API of Gitea as a person who works with it.
	ask := func(method, path string, body map[string]any, out any) {
		t.Helper()
		content, _ := json.Marshal(body)
		request, _ := http.NewRequestWithContext(ctx, method, address+"/api/v1"+path, bytes.NewReader(content))
		request.SetBasicAuth("ana", password)
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		answer, _ := io.ReadAll(response.Body)
		if response.StatusCode >= 300 {
			t.Fatalf("%s %s: %s %s", method, path, response.Status, answer)
		}
		if out != nil {
			if err := json.Unmarshal(answer, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	made := output(ctx, t, engine, name+"-gitea", "gitea", "admin", "user", "create", "--username", "ana", "--password", password, "--email", "ana@example.com", "--must-change-password=false")
	if !strings.Contains(made, "successfully created") {
		t.Fatalf("the user of Gitea: %s", made)
	}
	token := func(scopes ...string) string {
		t.Helper()
		var created struct{ SHA1 string }
		ask(http.MethodPost, "/users/ana/tokens", map[string]any{"name": strings.Join(scopes, "+"), "scopes": scopes}, &created)
		return created.SHA1
	}
	write := func(branch, file, content, message string) {
		t.Helper()
		body := map[string]any{"content": base64.StdEncoding.EncodeToString([]byte(content)), "message": message, "branch": "main"}
		if branch != "main" {
			body["new_branch"] = branch
		}
		ask(http.MethodPost, "/repos/ana/shop/contents/"+file, body, nil)
	}
	ask(http.MethodPost, "/user/repos", map[string]any{"name": "shop", "private": true, "auto_init": true, "default_branch": "main"}, nil)
	write("main", "web/Dockerfile", "FROM busybox:stable\nEXPOSE 3000\n", "Add the Dockerfile\n\nWith more words.")
	write("feature/x", "web/compose.yaml", "services: {app: {build: .}}\n", "Add a Compose file")

	service, _ := newService(t)
	if _, err := service.Create(ctx, New{Name: "Wrong", Kind: git.Gitea, Address: address, Token: "wrong"}); code(err) != "token.git.token" && code(err) != "git.token" {
		t.Errorf("a wrong token: %v (%s)", err, code(err))
	}
	// The scopes that the page of the panel asks for.
	account, err := service.Create(ctx, New{Name: "Team", Kind: git.Gitea, Address: address, Token: token("read:user", "write:repository")})
	if err != nil || account.Login != "ana" {
		t.Fatalf("the account: %+v, %v", account, err)
	}
	list, err := service.Repositories(ctx, account.ID)
	if err != nil || len(list) != 1 || list[0].Path != "ana/shop" || !list[0].Private {
		t.Errorf("the repositories: %+v, %v", list, err)
	}
	branches, err := service.Branches(ctx, account.ID, "ana/shop")
	if slices.Sort(branches); err != nil || !slices.Equal(branches, []string{"feature/x", "main"}) {
		t.Errorf("the branches: %q, %v", branches, err)
	}
	look, err := service.Inspect(ctx, account.ID, "ana/shop", "", "web")
	if err != nil || look.Branch != "main" || !look.Dockerfile || !slices.Equal(look.Ports, []int{3000}) || look.Compose != "" || look.Commit.Message != "Add the Dockerfile" {
		t.Errorf("the main branch: %+v, %v", look, err)
	}
	other, err := service.Inspect(ctx, account.ID, "ana/shop", "feature/x", "web")
	if err != nil || other.Compose != "compose.yaml" || other.Commit.Hash == look.Commit.Hash {
		t.Errorf("the other branch: %+v, %v", other, err)
	}
	if look, err = service.Inspect(ctx, account.ID, "ana/shop", "", ""); err != nil || !slices.Equal(look.Folders, []string{"web"}) {
		t.Errorf("the main folder: %+v, %v", look, err)
	}

	host, err := service.Account(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := client.Archive(ctx, host, "ana/shop", other.Commit.Hash, &archive); err != nil {
		t.Fatal(err)
	}
	if names := namesIn(t, &archive); !slices.Contains(names, "web/compose.yaml") || !slices.Contains(names, "web/Dockerfile") {
		t.Errorf("the archive has %q", names)
	}
	if _, err := client.Commit(ctx, git.Host{Kind: git.Gitea, Address: address}, "ana/shop", "main"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("without a token: %v", err)
	}

	// A webhook of a branch, and the notice that Gitea sends to it.
	hook := git.Hook{URL: "http://" + name + "-hook:8080/hook", Secret: "the secret", Branch: "feature/x"}
	reader := git.Host{Kind: git.Gitea, Address: address, Token: token("read:user", "read:repository")}
	if _, err := client.CreateHook(ctx, reader, "ana/shop", hook); !errors.Is(err, git.ErrForbidden) {
		t.Errorf("a token that only reads creates a webhook: %v", err)
	}
	id, err := client.CreateHook(ctx, host, "ana/shop", hook)
	if err != nil {
		t.Fatal(err)
	}
	write("main", "other.txt", "x", "Something else")
	var pushed struct{ Commit struct{ SHA string } }
	ask(http.MethodPost, "/repos/ana/shop/contents/more.txt", map[string]any{"content": "eA==", "message": "More", "branch": "feature/x"}, &pushed)
	// The notice of the push before can come late, when the webhook is already
	// there.
	var request *http.Request
	var body []byte
	var push git.Push
	for push.Hash != pushed.Commit.SHA {
		select {
		case <-ctx.Done():
			t.Fatalf("Gitea did not send the notice of %s, and the last one is %+v", pushed.Commit.SHA, push)
		case <-time.After(300 * time.Millisecond):
		}
		for notice := range strings.Lines(output(ctx, t, engine, name+"-hook", "sh", "-c", `for one in /tmp/whole.*; do test ! -e "$one" || { base64 "$one" | tr -d '\r\n'; echo; }; done`)) {
			raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(notice))
			if err != nil {
				t.Fatal(err)
			}
			if request, err = http.ReadRequest(bufio.NewReader(bytes.NewReader(raw))); err != nil {
				t.Fatal(err)
			}
			if body, err = io.ReadAll(request.Body); err != nil {
				t.Fatal(err)
			}
			if push, err = git.Pushed(git.Gitea, request.Header, body, hook.Secret); err != nil || push.Branch != "feature/x" {
				t.Fatalf("the notice says %+v, %v", push, err)
			}
			if push.Hash == pushed.Commit.SHA {
				break
			}
		}
	}
	// Gitea writes down the last commit of a branch after the push, and before
	// the notice.
	if last, err := client.Commit(ctx, host, "ana/shop", "feature/x"); err != nil || last.Hash != push.Hash {
		t.Errorf("the branch is at %+v, %v, and the notice says %s", last, err, push.Hash)
	}
	if _, err := git.Pushed(git.Gitea, request.Header, body, "another"); !errors.Is(err, git.ErrSignature) {
		t.Errorf("with another secret: %v", err)
	}
	if err := client.DeleteHook(ctx, host, "ana/shop", id); err != nil {
		t.Error(err)
	}
	if err := client.DeleteHook(ctx, host, "ana/shop", id); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("the webhook is still there: %v", err)
	}
}

// namesIn lists the files of an archive, without its folder.
func namesIn(t *testing.T, archive io.Reader) []string {
	t.Helper()
	plain, err := gzip.NewReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for files := tar.NewReader(plain); ; {
		header, err := files.Next()
		if err == io.EOF {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, name, found := strings.Cut(header.Name, "/"); found && header.Typeflag == tar.TypeReg {
			names = append(names, name)
		}
	}
}
