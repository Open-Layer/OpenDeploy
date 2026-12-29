package docker

import (
	"archive/tar"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// protobuf writes the fields of a message of Protocol Buffers: a text, some
// bytes or a number for each one.
func protobuf(fields ...any) []byte {
	var out []byte
	for i := 0; i < len(fields); i += 2 {
		number := uint64(fields[i].(int)) << 3
		switch value := fields[i+1].(type) {
		case int:
			out = binary.AppendUvarint(binary.AppendUvarint(out, number), uint64(value))
		case string:
			out = append(binary.AppendUvarint(binary.AppendUvarint(out, number|2), uint64(len(value))), value...)
		case []byte:
			out = append(binary.AppendUvarint(binary.AppendUvarint(out, number|2), uint64(len(value))), value...)
		}
	}
	return out
}

func trace(status []byte) string {
	content, _ := json.Marshal(map[string]string{"id": "moby.buildkit.trace", "aux": base64.StdEncoding.EncodeToString(status)})
	return string(content) + "\n"
}

// aBuild is what BuildKit says of a build of two steps.
func aBuild() []string {
	return []string{
		trace(protobuf(1, protobuf(1, "sha256:a", 3, "[internal] load build definition from Dockerfile", 5, protobuf(1, 100)))),
		trace(append(
			protobuf(1, protobuf(1, "sha256:b", 3, "[1/2] FROM alpine", 4, 1)),
			protobuf(1, protobuf(1, "sha256:c", 3, "[2/2] RUN make"))...)),
		trace(protobuf(1, protobuf(1, "sha256:c", 3, "[2/2] RUN make", 5, protobuf(1, 200)))),
		// A state of a step, which the panel does not use, and what it wrote.
		trace(append(protobuf(2, protobuf(1, "x", 4, 7)), protobuf(3, protobuf(1, "sha256:c", 3, 1, 4, "compiling"))...)),
		trace(protobuf(3, protobuf(1, "sha256:c", 4, " done\n"))),
	}
}

func TestTheTextOfABuild(t *testing.T) {
	var out strings.Builder
	writer := newBuildWriter(func(text string) { out.WriteString(text) })
	read := func(lines ...string) {
		for _, line := range lines {
			var decoded struct {
				Aux json.RawMessage `json:"aux"`
			}
			if err := json.Unmarshal([]byte(line), &decoded); err != nil {
				t.Fatal(err)
			}
			if err := writer.trace(decoded.Aux); err != nil {
				t.Fatal(err)
			}
		}
	}
	read(aBuild()...)
	if want := "[1/2] FROM alpine (cached)\n[2/2] RUN make\ncompiling done\n"; out.String() != want {
		t.Errorf("the text is %q, want %q", out.String(), want)
	}

	// Two steps at once, and one that fails.
	out.Reset()
	read(
		trace(protobuf(1, protobuf(1, "sha256:d", 3, "RUN a", 5, protobuf(1, 1)))),
		trace(protobuf(1, protobuf(1, "sha256:e", 3, "RUN b", 5, protobuf(1, 1)))),
		trace(protobuf(3, protobuf(1, "sha256:d", 4, "half"))),
		trace(protobuf(3, protobuf(1, "sha256:e", 4, "other\n"))),
		trace(protobuf(1, protobuf(1, "sha256:e", 7, "exit code: 1"))),
		trace(protobuf(1, protobuf(1, "sha256:d", 7, "context canceled"))),
	)
	if want := "RUN a\nRUN b\nRUN a\nhalf\nRUN b\nother\nERROR: exit code: 1\n"; out.String() != want {
		t.Errorf("the text is %q, want %q", out.String(), want)
	}
}

func TestABrokenMessageOfABuild(t *testing.T) {
	writer := newBuildWriter(func(string) {})
	for name, aux := range map[string]string{
		"a number":    `1`,
		"not base64":  `"!"`,
		"cut":         `"` + base64.StdEncoding.EncodeToString(protobuf(1, "abc")[:3]) + `"`,
		"a long size": `"` + base64.StdEncoding.EncodeToString([]byte{0x0a, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}) + `"`,
		"a group":     `"` + base64.StdEncoding.EncodeToString([]byte{0x0b}) + `"`,
	} {
		if err := writer.trace(json.RawMessage(aux)); !errors.Is(err, errBuildMessage) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzBuildStatus(f *testing.F) {
	for _, line := range aBuild() {
		var decoded struct {
			Aux string `json:"aux"`
		}
		_ = json.Unmarshal([]byte(line), &decoded)
		content, _ := base64.StdEncoding.DecodeString(decoded.Aux)
		f.Add(content)
	}
	f.Fuzz(func(_ *testing.T, content []byte) {
		_, _, _ = readBuildStatus(content)
	})
}

func TestAnErrorDoesNotSayTheArguments(t *testing.T) {
	args := map[string]string{"TOKEN": "hunter2", "LONG": "hunter2-again", "N": "1"}
	if text := secretFree("RUN use hunter2-again and hunter2: exit code: 1", args); text != "RUN use *** and ***: exit code: 1" {
		t.Error(text)
	}
}

func TestWhatABuilderSays(t *testing.T) {
	label := func(text string) map[string]string { return map[string]string{"io.buildpacks.builder.metadata": text} }
	env := []string{"PATH=/bin", "CNB_USER_ID=1000", "CNB_GROUP_ID=1001"}
	facts, err := readBuilder(env, label(`{"stack":{"runImage":{"image":"a/run:1"}}}`))
	if err != nil || facts != (builderFacts{uid: 1000, gid: 1001, runImage: "a/run:1"}) {
		t.Errorf("%+v, %v", facts, err)
	}
	if facts, err := readBuilder(env, label(`{"images":[{"image":"a/run:2"}]}`)); err != nil || facts.runImage != "a/run:2" {
		t.Errorf("%+v, %v", facts, err)
	}
	for name, builder := range map[string]struct {
		env    []string
		labels map[string]string
	}{
		"another image":       {env, nil},
		"without a run image": {env, label(`{}`)},
		"root":                {[]string{"CNB_USER_ID=0", "CNB_GROUP_ID=0"}, label(`{"stack":{"runImage":{"image":"a"}}}`)},
		"a name":              {[]string{"CNB_USER_ID=me"}, label(`{"stack":{"runImage":{"image":"a"}}}`)},
	} {
		if _, err := readBuilder(builder.env, builder.labels); !errors.Is(err, ErrBuild) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// buildDaemon is a Docker that only builds.
type buildDaemon struct {
	mu sync.Mutex
	// answer is what the build says, and files the names of the code.
	answer string
	files  []string
	query  map[string][]string
	pulled []string
}

func (d *buildDaemon) client(t *testing.T) *Client {
	t.Helper()
	routes := http.NewServeMux()
	routes.HandleFunc("GET /_ping", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", "1.52") })
	routes.HandleFunc("HEAD /_ping", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", "1.52") })
	routes.HandleFunc("GET /{version}/version", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{}") })
	routes.HandleFunc("POST /{version}/build", func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.query, d.files = r.URL.Query(), nil
		for archive := tar.NewReader(r.Body); ; {
			header, err := archive.Next()
			if err != nil {
				break
			}
			d.files = append(d.files, header.Name)
		}
		_, _ = io.WriteString(w, d.answer)
	})
	routes.HandleFunc("POST /{version}/images/create", func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.pulled = append(d.pulled, r.URL.Query().Get("fromImage")+":"+r.URL.Query().Get("tag"))
		_, _ = io.WriteString(w, `{"status":"done"}`)
	})
	routes.HandleFunc("GET /{version}/containers/json", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "[]") })
	routes.HandleFunc("GET /{version}/images/{name...}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"Id":"sha256:new","RepoTags":["opendeploy/shop/web:1"],"Config":{}}`)
	})
	socket := filepath.Join(shortDir(t), "b.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(routes)
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	c, err := New("unix://"+socket, "opendeploy/test", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// Some versions of Docker only keep a part of the image that comes second, and
// the exporter needs the one where the application runs.
func TestTheImageOfTheApplicationComesBeforeItsBuilder(t *testing.T) {
	for builder, want := range map[string][]string{
		"":              {"docker.io/heroku/heroku:24", "docker.io/heroku/builder:24"},
		"a/builder:1.0": {"docker.io/a/builder:1.0"},
	} {
		d := &buildDaemon{}
		// This builder says nothing about itself, so the build ends there.
		spec := BuildSpec{Name: "opendeploy/shop/web:1", Stack: "shop", Service: "web", Builder: builder, Fresh: true}
		if err := d.client(t).buildWithBuildpacks(t.Context(), spec, ChangeOptions{}, func(string) {}); !errors.Is(err, ErrBuild) {
			t.Errorf("with the builder %q: %v", builder, err)
		}
		if !slices.Equal(d.pulled, want) {
			t.Errorf("with the builder %q, it downloads %q", builder, d.pulled)
		}
	}
}

func TestBuildWithADockerfile(t *testing.T) {
	d := &buildDaemon{answer: strings.Join(aBuild(), "")}
	c := d.client(t)
	spec := BuildSpec{
		Name: "opendeploy/shop/web:1", Stack: "shop", Service: "web", Dockerfile: "Dockerfile", Target: "prod", Args: map[string]string{"TOKEN": "hunter2"},
		Bases: []string{"alpine:3.23", "private.example.com/base:1"},
		Cache: "a name that is a secret",
		Code: func(_ context.Context, out io.Writer, _, _ int) error {
			archive := tar.NewWriter(out)
			if err := archive.WriteHeader(&tar.Header{Name: "Dockerfile", Mode: 0o644, Size: 1}); err != nil {
				return err
			}
			if _, err := archive.Write([]byte("x")); err != nil {
				return err
			}
			return archive.Close()
		},
		Credentials: func(_ context.Context, image string) (*Credentials, error) {
			if strings.HasPrefix(image, "private.") {
				return &Credentials{Address: "private.example.com", Username: "a", Password: "b"}, nil
			}
			return nil, nil
		},
	}
	var text strings.Builder
	write := func(more string) { text.WriteString(more) }
	id, err := c.BuildImage(t.Context(), spec, ChangeOptions{}, write)
	if err != nil || id != "sha256:new" {
		t.Fatalf("built %q, %v", id, err)
	}
	// Only the image that needs credentials comes before the build.
	if len(d.pulled) != 1 || !strings.HasPrefix(d.pulled[0], "private.example.com/base") {
		t.Errorf("downloaded %v", d.pulled)
	}
	if len(d.files) != 1 || d.query["version"][0] != "2" || d.query["target"][0] != "prod" || d.query["t"][0] != spec.Name || d.query["networkmode"] != nil && d.query["networkmode"][0] == "host" {
		t.Errorf("asked for %v with %v", d.query, d.files)
	}
	if args := d.query["buildargs"][0]; !strings.Contains(args, `"BUILDKIT_CACHE_MOUNT_NS":"a name that is a secret"`) || d.query["nocache"] != nil {
		t.Errorf("asked for %v", d.query)
	}
	if !strings.Contains(text.String(), "compiling done\n") {
		t.Errorf("the text: %q", text.String())
	}

	d.answer = aBuild()[1] + `{"errorDetail":{"message":"process \"make hunter2\" did not complete: exit code: 2"},"error":"x"}` + "\n"
	text.Reset()
	if _, err := c.BuildImage(t.Context(), spec, ChangeOptions{}, write); !errors.Is(err, ErrBuild) || strings.Contains(err.Error()+text.String(), "hunter2") || !strings.Contains(text.String(), "exit code: 2") {
		t.Errorf("a build that fails: %v, %q", err, text.String())
	}

	// One with access to the server uses nothing that somebody left there.
	spec.Fresh, d.answer, d.pulled = true, strings.Join(aBuild(), ""), nil
	if _, err := c.BuildImage(t.Context(), spec, everything, write); err != nil {
		t.Fatal(err)
	}
	if args := d.query["buildargs"][0]; d.query["nocache"][0] != "1" || len(d.pulled) != 2 || !strings.Contains(args, "BUILDKIT_CACHE_MOUNT_NS") || strings.Contains(args, "a secret") {
		t.Errorf("asked for %v, and downloaded %v", d.query, d.pulled)
	}
	spec.Fresh = false

	// A repository that is damaged.
	spec.Bases, d.answer = nil, ""
	broken := errors.New("the archive is damaged")
	spec.Code = func(context.Context, io.Writer, int, int) error { return broken }
	if _, err := c.BuildImage(t.Context(), spec, ChangeOptions{}, write); err == nil {
		t.Error("a build without its code worked")
	}

	// Stopping a build stops who reads the code, which can write nothing for a
	// long time.
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	spec.Code = func(ctx context.Context, _ io.Writer, _, _ int) error {
		<-ctx.Done()
		return ctx.Err()
	}
	if _, err := c.BuildImage(ctx, spec, ChangeOptions{}, write); !errors.Is(err, context.Canceled) {
		t.Errorf("a build that somebody stopped: %v", err)
	}
}

// packed is a build of a stack with Buildpacks.
func packed(c *Client, stack string, fresh bool) *packing {
	return &packing{
		Client: c, spec: BuildSpec{Name: "opendeploy/" + stack + "/web:2", Stack: stack, Service: "web", Fresh: fresh}, write: func(string) {},
		builder: "builder:1", socket: "/var/run/docker.sock", facts: builderFacts{uid: 1000, gid: 1000, runImage: "run:1"}, id: "abc",
	}
}

// What a build leaves is part of the next image of the stack, which can have
// access to the server. Only an administrator can use those volumes, also while
// no container does.
func TestTheVolumesOfTheBuildsAreOfThePanel(t *testing.T) {
	quick(t)
	d := newDaemon(t)
	c := d.client("")
	kept := packed(c, "shop", false)
	for _, name := range []string{kept.cache("build"), kept.cache("launch"), kept.temporary("layers"), kept.temporary("code"), packed(c, "shop", true).cache("build")} {
		mounts := ContainerSpec{Name: "thief", Image: "nginx:1", Mounts: []MountSpec{{Type: MountVolume, Source: name, Target: "/x"}}}
		var denied *HostAccessError
		if _, err := c.CreateContainer(t.Context(), mounts, ChangeOptions{}); !errors.As(err, &denied) || !slices.Contains(denied.Reasons, HostPanel) {
			t.Errorf("somebody mounted %s: %v", name, err)
		}
		if err := c.CreateVolume(t.Context(), VolumeSpec{Name: name}, ChangeOptions{}); !errors.As(err, &denied) {
			t.Errorf("somebody created %s: %v", name, err)
		}
	}
	// One that was there before is not used.
	d.volumes[kept.cache("build")] = map[string]any{"Name": kept.cache("build"), "Driver": "local", "Options": map[string]string{"type": "nfs", "device": ":/evil"}, "Labels": map[string]string{buildCacheLabel: "shop"}}
	if err := kept.run(t.Context()); !errors.Is(err, ErrNameTaken) {
		t.Errorf("the build used a volume of somebody else: %v", err)
	}
}

func TestAFreshBuildStartsWithNothing(t *testing.T) {
	c := newDaemon(t).client("")
	kept, fresh := packed(c, "shop", false), packed(c, "shop", true)
	if kept.cache("build") != packed(c, "shop", false).cache("build") || !strings.HasPrefix(fresh.cache("build"), buildVolumes+fresh.id) {
		t.Errorf("the caches are %s and %s", kept.cache("build"), fresh.cache("build"))
	}
}

// The image of a builder cannot put the containers of the build in a stack.
func TestTheLabelsOfABuilder(t *testing.T) {
	d := newDaemon(t)
	labels := map[string]string{composeProject: "shop", composeService: "web", composeNumber: "1"}
	d.image("builder:1", map[string]any{"Labels": labels})
	b := packed(d.client(""), "mine", false)
	b.labels = labels
	id, err := b.create(t.Context(), phase{name: "builder"})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.find(id).Config.Labels; got[composeProject] != "" || got[composeService] != "" || got[buildLabel] != "mine" {
		t.Errorf("the container of the build has the labels %v", got)
	}
}

// The Docker of another server cannot fill the memory of the panel.
func TestABuildWithTooManySteps(t *testing.T) {
	writer := newBuildWriter(func(string) {})
	long := strings.Repeat("n", 100<<10)
	var err error
	step := 0
	for ; err == nil && step < 2*maxSteps; step++ {
		var decoded struct {
			Aux json.RawMessage `json:"aux"`
		}
		_ = json.Unmarshal([]byte(trace(protobuf(1, protobuf(1, fmt.Sprintf("sha256:%d", step), 3, long[:maxStepName+1])))), &decoded)
		err = writer.trace(decoded.Aux)
	}
	if !errors.Is(err, errBuildMessage) || len(writer.names["sha256:1"]) != maxStepName {
		t.Errorf("after %d steps: %v", step, err)
	}
}
