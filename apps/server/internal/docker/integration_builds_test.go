//go:build integration

package docker

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// testCode returns the code of an application with some files.
func testCode(files map[string]string) func(_ context.Context, out io.Writer, uid, gid int) error {
	return func(_ context.Context, out io.Writer, uid, gid int) error {
		w := tar.NewWriter(out)
		for _, name := range slices.Sorted(maps.Keys(files)) {
			if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(files[name])), Uid: uid, Gid: gid}); err != nil {
				return err
			}
			if _, err := io.WriteString(w, files[name]); err != nil {
				return err
			}
		}
		return w.Close()
	}
}

// transcript keeps what a build writes.
type transcript struct {
	mu   sync.Mutex
	text strings.Builder
}

func (w *transcript) write(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.text.WriteString(text)
}

func (w *transcript) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text.String()
}

// testBuild builds an image that goes away with the test.
func testBuild(ctx context.Context, t *testing.T, c *Client, spec BuildSpec, options ChangeOptions) (id, text string, err error) {
	t.Helper()
	cleanup(t, func(ctx context.Context) {
		_, _ = c.RemoveImage(ctx, spec.Name, true)
		_ = c.ForgetBuilds(ctx, spec.Stack)
	})
	var out transcript
	id, err = c.BuildImage(ctx, spec, options, out.write)
	return id, out.String(), err
}

// outputOf runs an image and returns what it writes.
func outputOf(ctx context.Context, t *testing.T, c *Client, image string, command ...string) string {
	t.Helper()
	created, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: testName(t), Config: &container.Config{Image: image, Cmd: command, Labels: testLabels}})
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) {
		_, _ = c.api.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	})
	if _, err := c.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := c.readLogs(ctx, created.ID, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Follow: true, Tail: "all"}, func(lines []LogLine) error {
		for _, line := range lines {
			out.WriteString(line.Text + "\n")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// fromCache says whether a build took a step of the cache, with the words of
// Docker or the ones of Podman.
func fromCache(text string) bool {
	return strings.Contains(text, "(cached)") || strings.Contains(text, "Using cache")
}

func TestIntegrationBuildWithADockerfile(t *testing.T) {
	c, ctx := engine(t)
	name := testName(t)
	spec := BuildSpec{
		Name: name + ":1", Stack: name, Service: "web", Dockerfile: "docker/web.Dockerfile", Target: "run", Args: map[string]string{"GREETING": "hello from the build", "PASSWORD": "a-secret-value"},
		Code: testCode(map[string]string{
			"docker/web.Dockerfile": "FROM busybox:stable AS run\nARG GREETING\nCOPY run.txt message.txt /\nRUN echo \"$GREETING\" >> /message.txt && echo 'this is what the step wrote'\nCMD [\"cat\", \"/message.txt\"]\nFROM run AS broken\nRUN exit 7\n",
			"message.txt":           "a file of the repository\n",
			// The server keeps the steps of another run of the test, and those
			// write nothing.
			"run.txt": time.Now().String(),
		}),
	}
	id, text, err := testBuild(ctx, t, c, spec, ChangeOptions{})
	if err != nil || !strings.HasPrefix(id, "sha256:") {
		t.Fatalf("built %q, %v\n%s", id, err, text)
	}
	t.Log(text)
	for _, want := range []string{"COPY run.txt message.txt /", "RUN echo", "this is what the step wrote\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the build did not write %q", want)
		}
	}
	if got := outputOf(ctx, t, c, spec.Name); got != "a file of the repository\nhello from the build\n" {
		t.Errorf("the image writes %q", got)
	}

	// Again, it takes everything from the cache.
	spec.Name = name + ":2"
	if _, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); err != nil || !fromCache(text) {
		t.Errorf("the second time: %v\n%s", err, text)
	}

	spec.Name, spec.Target = name+":3", "broken"
	if _, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); !errors.Is(err, ErrBuild) || !strings.Contains(text, "ERROR: ") || !strings.Contains(text, "exit code: 7") && !strings.Contains(text, "exit status 7") {
		t.Errorf("a step that fails: %v\n%s", err, text)
	}
	if _, err := c.Image(ctx, spec.Name); !errors.Is(err, ErrNotFound) {
		t.Errorf("a build that failed left an image: %v", err)
	}
	spec.Dockerfile = "nothing"
	if _, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); !errors.Is(err, ErrBuild) {
		t.Errorf("a Dockerfile that is not there: %v\n%s", err, text)
	}
	spec.Code = func(context.Context, io.Writer, int, int) error { return io.ErrUnexpectedEOF }
	if _, _, err = testBuild(ctx, t, c, spec, ChangeOptions{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("code that cannot be read: %v", err)
	}
}

func TestIntegrationStopABuild(t *testing.T) {
	c, ctx := engine(t)
	name := testName(t)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	started := make(chan struct{})
	once := sync.OnceFunc(func() { close(started) })
	cleanup(t, func(ctx context.Context) { _, _ = c.RemoveImage(ctx, name, true) })
	ended := make(chan error, 1)
	go func() {
		_, err := c.BuildImage(ctx, BuildSpec{
			Name: name, Stack: name, Service: "web", Dockerfile: "Dockerfile",
			Code: testCode(map[string]string{"Dockerfile": "FROM busybox:stable\nRUN echo waiting; sleep 600\n"}),
		}, ChangeOptions{}, func(text string) {
			if strings.HasPrefix(text, "waiting") {
				once()
			}
		})
		ended <- err
	}()
	select {
	case <-started:
	case err := <-ended:
		t.Fatalf("it ended: %v", err)
	}
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("the build did not stop")
	}
}

// Whoever can tag an image must not choose what a stack with access to the
// server starts from.
func TestIntegrationABaseOfSomebodyElse(t *testing.T) {
	c, ctx := engine(t)
	const base = "hello-world:latest"
	if err := c.PullImage(ctx, base, nil, everything, func(PullProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}
	real, err := c.Image(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _, _ = c.RemoveImage(ctx, base, true) })
	forged := testImage(ctx, t, c, testName(t)+":latest")
	if err := c.TagImage(ctx, forged, base, ChangeOptions{}); err != nil {
		t.Fatal(err)
	}

	name := testName(t)
	spec := BuildSpec{
		Name: name + ":1", Stack: name, Service: "web", Dockerfile: "Dockerfile", Bases: []string{base},
		Code: testCode(map[string]string{"Dockerfile": "FROM " + base + "\nCOPY Dockerfile /copy\n"}),
	}
	id, text, err := testBuild(ctx, t, c, spec, ChangeOptions{})
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if built, err := c.Image(ctx, id); err != nil || built.Labels[testLabel] != "1" {
		t.Logf("BuildKit did not use the image of the server: %+v, %v", built.Labels, err)
	}
	spec.Name, spec.Fresh = name+":2", true
	if id, text, err = testBuild(ctx, t, c, spec, everything); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if built, err := c.Image(ctx, id); err != nil || built.Labels[testLabel] != "" || !slices.Equal(built.Command, real.Command) {
		t.Errorf("a stack with access to the server started from the image of somebody else: %+v, %v", built, err)
	}
}

// The builds of a server share its BuildKit. What one of them leaves there must
// not get into the images of another stack, and nothing at all into the ones with
// access to the server.
func TestIntegrationTheCacheOfAnotherStack(t *testing.T) {
	c, ctx := engine(t)
	run := testName(t)
	build := func(stack, cache, dockerfile string, fresh bool) (id, text string) {
		t.Helper()
		spec := BuildSpec{
			Name: run + "-" + stack + ":1", Stack: run + "-" + stack, Service: "web", Dockerfile: "Dockerfile", Cache: cache, Fresh: fresh,
			Code: testCode(map[string]string{"Dockerfile": dockerfile}),
		}
		id, text, err := testBuild(ctx, t, c, spec, everything)
		if err != nil {
			t.Fatalf("%s: %v\n%s", stack, err, text)
		}
		return id, text
	}
	// The engine finds a step that it already did by its text, whatever its mount is
	// called. So the steps of each run have their own text.
	mount := "RUN --mount=type=cache,id=" + run + ",target=/cache "
	poison := func(step string) string {
		return "FROM busybox:stable\n" + mount + "echo poison > /cache/x; echo " + run + step + "\n"
	}
	read := func(step string) string {
		return "FROM busybox:stable\n" + mount + "cat /cache/x > /found 2>&1 || true; echo " + run + step + "\nCMD [\"cat\", \"/found\"]\n"
	}
	build("bad", run+"-bad", poison("bad"), false)
	if id, _ := build("bad", run+"-bad", read("bad"), false); !strings.Contains(outputOf(ctx, t, c, id), "poison") {
		t.Fatal("the stack does not find what it kept, so this test says nothing about the others")
	}
	for _, test := range []struct {
		stack, cache string
		fresh        bool
	}{
		{"good", run + "-good", false},
		{"owner", run + "-bad", true},
	} {
		id, _ := build(test.stack, test.cache, read(test.stack), test.fresh)
		if got := outputOf(ctx, t, c, id); strings.Contains(got, "poison") {
			t.Errorf("%s, fresh %v, finds %q", test.stack, test.fresh, got)
		}
	}
	// A step that is in the cache can be of anybody.
	if _, text := build("bad", run+"-bad", read("bad"), false); !fromCache(text) {
		t.Errorf("the same build again:\n%s", text)
	}
	if _, text := build("bad", run+"-bad", read("bad"), true); strings.Contains(text, "echo "+run+"bad (cached)") {
		t.Errorf("a build with access used a step of the cache:\n%s", text)
	}
}

func TestIntegrationAPrivateBase(t *testing.T) {
	c, ctx := engine(t)
	credentials := testRegistry(ctx, t, c)
	reference := credentials.Address + "/" + testName(t) + ":one"
	id := testImage(ctx, t, c, reference)
	auth, err := encodeAuth(&credentials)
	if err != nil {
		t.Fatal(err)
	}
	pushed, err := c.api.ImagePush(ctx, reference, client.ImagePushOptions{RegistryAuth: auth})
	if err != nil {
		t.Fatal(err)
	}
	if err := pushed.Wait(ctx); err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("push: %v", err)
	}
	if _, err := c.RemoveImage(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	cleanup(t, func(ctx context.Context) { _, _ = c.RemoveImage(ctx, reference, true) })

	name := testName(t)
	for _, fresh := range []bool{false, true} {
		spec := BuildSpec{
			Name: name + ":1", Stack: name, Service: "web", Dockerfile: "Dockerfile", Bases: []string{reference}, Fresh: fresh,
			Code:        testCode(map[string]string{"Dockerfile": "FROM " + reference + "\nCOPY Dockerfile /copy\n"}),
			Credentials: func(context.Context, string) (*Credentials, error) { return &credentials, nil },
		}
		built, text, err := testBuild(ctx, t, c, spec, everything)
		if err != nil {
			t.Fatalf("fresh %v: %v\n%s", fresh, err, text)
		}
		if image, err := c.Image(ctx, built); err != nil || image.Labels[testLabel] != "1" {
			t.Errorf("fresh %v: %+v, %v", fresh, image.Labels, err)
		}
	}
}

func TestIntegrationBuildWithBuildpacks(t *testing.T) {
	c, ctx := engine(t)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
	defer cancel()
	name := testName(t)
	files := map[string]string{
		"package.json":      `{"name": "shop", "version": "1.0.0", "engines": {"node": "24.x"}, "scripts": {"start": "node index.js", "build": "node -e \"require('fs').writeFileSync('built.txt', process.env.GREETING || 'nothing')\""}}`,
		"package-lock.json": `{"name": "shop", "version": "1.0.0", "lockfileVersion": 3, "requires": true, "packages": {"": {"name": "shop", "version": "1.0.0", "engines": {"node": "24.x"}}}}`,
		"index.js":          "console.log('I am ' + require('fs').readFileSync('built.txt', 'utf8') + ' ' + process.getuid())\n",
	}
	spec := BuildSpec{Name: name + ":1", Stack: name, Service: "web", Args: map[string]string{"GREETING": "built"}, Code: testCode(files)}
	id, text, err := testBuild(ctx, t, c, spec, ChangeOptions{})
	t.Log(text)
	if err != nil {
		t.Fatal(err)
	}
	if got := outputOf(ctx, t, c, id); !strings.Contains(got, "I am built 1") {
		t.Errorf("the application writes %q", got)
	}
	// The panel knows it before it has the builder.
	builder, err := c.api.ImageInspect(ctx, DefaultBuilder)
	if err != nil {
		t.Fatal(err)
	}
	if facts, err := readBuilder(builder.Config.Env, builder.Config.Labels); err != nil || facts.runImage != defaultRunImage {
		t.Errorf("the builder says %+v, %v", facts, err)
	}

	// Another build uses what the first one kept.
	files["index.js"] = "console.log('another')\n"
	started := time.Now()
	spec.Name, spec.Previous = name+":2", name+":1"
	if id, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	t.Logf("the second build took %s\n%s", time.Since(started), text)
	if got := outputOf(ctx, t, c, id); !strings.Contains(got, "another") {
		t.Errorf("the application writes %q", got)
	}

	spec.Name, spec.Code = name+":3", testCode(map[string]string{"notes.txt": "this is not an application"})
	if _, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); !errors.Is(err, ErrUnknownCode) {
		t.Errorf("code that nobody knows: %v\n%s", err, text)
	}
	site := maps.Clone(files)
	site["package.json"] = strings.Replace(files["package.json"], `"start": "node index.js", `, "", 1)
	// It starts a file with this name although nothing says it.
	delete(site, "index.js")
	site["work.js"] = "console.log('at work')\n"
	spec.Code = testCode(site)
	if _, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); !errors.Is(err, ErrNoStart) || !strings.Contains(text, "ERROR: nothing in the code says what starts") {
		t.Errorf("code that nothing starts: %v\n%s", err, text)
	}
	if _, err := c.Image(ctx, spec.Name); !errors.Is(err, ErrNotFound) {
		t.Errorf("a build that nothing starts left an image: %v", err)
	}
	spec.OwnCommand = true
	if id, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if got := outputOf(ctx, t, c, id, "node", "work.js"); !strings.Contains(got, "at work") {
		t.Errorf("its command writes %q", got)
	}
	spec.OwnCommand = false

	// One with access to the server uses nothing of those, and leaves nothing.
	caches := func() []string {
		t.Helper()
		found, err := c.api.VolumeList(ctx, client.VolumeListOptions{Filters: make(client.Filters).Add("label", buildCacheLabel+"="+name)})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, item := range found.Items {
			out = append(out, item.Name)
		}
		return out
	}
	if len(caches()) != 2 {
		t.Errorf("the builds keep %q", caches())
	}
	if err := c.ForgetBuilds(ctx, name); err != nil {
		t.Fatal(err)
	}
	spec.Name, spec.Previous, spec.Fresh, spec.Code = name+":4", name+":2", true, testCode(files)
	if id, text, err = testBuild(ctx, t, c, spec, everything); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if got := outputOf(ctx, t, c, id); !strings.Contains(got, "another") || len(caches()) != 0 {
		t.Errorf("with access, the application writes %q, and the builds keep %q", got, caches())
	}

	// Nothing of the builds stays, apart from what the next one uses.
	filter := make(client.Filters).Add("label", buildLabel+"="+name)
	if left, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filter}); err != nil || len(left.Items) != 0 {
		t.Errorf("the containers %+v stay, %v", left.Items, err)
	}
	if left, err := c.api.VolumeList(ctx, client.VolumeListOptions{Filters: filter}); err != nil || len(left.Items) != 0 {
		t.Errorf("the volumes %+v stay, %v", left.Items, err)
	}
	if err := c.ForgetBuilds(ctx, name); err != nil {
		t.Error(err)
	}
}

func TestIntegrationBuildWithRailpack(t *testing.T) {
	c, ctx := engine(t)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
	defer cancel()
	name := testName(t)
	files := map[string]string{
		"package.json": `{"name": "shop", "version": "1.0.0", "engines": {"node": "24.x"}, "scripts": {"start": "node index.js", "build": "node -e \"require('fs').writeFileSync('built.txt', process.env.GREETING || 'nothing')\""}}`,
		"index.js":     "console.log('I am ' + require('fs').readFileSync('built.txt', 'utf8') + ' ' + require('fs').existsSync('left-out.txt'))\n",
		"left-out.txt": "a file that .dockerignore leaves out\n", ".dockerignore": "left-out.txt\n",
	}
	spec := BuildSpec{
		Name: name + ":1", Stack: name, Service: "web", Cache: name, App: "shop", Builder: BuilderRailpack,
		Args: map[string]string{"GREETING": "built", "PASSWORD": "a-secret-value"}, Code: testCode(files),
	}
	id, text, err := testBuild(ctx, t, c, spec, ChangeOptions{})
	t.Log(text)
	if err != nil {
		t.Fatal(err)
	}
	if got := outputOf(ctx, t, c, id); !strings.HasSuffix(got, "I am built false\n") {
		t.Errorf("the application writes %q", got)
	}
	// The command of a stack takes the place of the one of the image.
	if got := outputOf(ctx, t, c, id, "node", "--print", "1 + 1"); got != "2\n" {
		t.Errorf("another command writes %q", got)
	}
	// Whoever gets the image does not get what the build had.
	history, err := c.api.ImageHistory(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, layer := range history.Items {
		if strings.Contains(layer.CreatedBy, "a-secret-value") {
			t.Errorf("the image says a variable of the build: %s", layer.CreatedBy)
		}
	}
	if image, err := c.api.ImageInspect(ctx, id); err != nil || slices.ContainsFunc(image.Config.Env, func(entry string) bool { return strings.Contains(entry, "a-secret-value") }) {
		t.Errorf("the image has %q, %v", image.Config.Env, err)
	}

	// Another build takes the tools from the cache.
	files["index.js"] = "console.log('another')\n"
	spec.Name = name + ":2"
	if id, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); err != nil || !fromCache(text) {
		t.Fatalf("the second time: %v\n%s", err, text)
	}
	if got := outputOf(ctx, t, c, id); !strings.HasSuffix(got, "another\n") {
		t.Errorf("the application writes %q", got)
	}

	for what, test := range map[string]struct {
		files map[string]string
		want  error
	}{
		"code that nobody knows": {map[string]string{"notes.txt": "this is not an application"}, ErrUnknownCode},
		"code without a start":   {map[string]string{"package.json": `{"name": "shop"}`, "notes.txt": "nothing starts it"}, ErrNoStart},
		"a build that fails":     {map[string]string{"package.json": `{"name": "shop", "scripts": {"start": "node .", "build": "echo this is wrong && exit 7"}}`}, ErrBuild},
	} {
		wrong := spec
		wrong.Name, wrong.Code = name+":wrong", testCode(test.files)
		if _, text, err := testBuild(ctx, t, c, wrong, ChangeOptions{}); !errors.Is(err, test.want) || text == "" {
			t.Errorf("%s: %v\n%s", what, err, text)
		}
		if _, err := c.Image(ctx, wrong.Name); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s left an image: %v", what, err)
		}
	}
	// The file of a stack can say what starts it.
	spec.Name, spec.OwnCommand, spec.Code = name+":3", true, testCode(map[string]string{"package.json": `{"name": "shop"}`, "work.js": "console.log('at work')\n"})
	if id, text, err = testBuild(ctx, t, c, spec, ChangeOptions{}); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if got := outputOf(ctx, t, c, id, "node", "work.js"); got != "at work\n" {
		t.Errorf("its command writes %q", got)
	}

	// One with access to the server does every step again. BuildKit always keeps the
	// ones that only make a folder, and nobody chooses what those have.
	spec.Name, spec.OwnCommand, spec.Fresh, spec.Code = name+":4", false, true, testCode(files)
	if id, text, err = testBuild(ctx, t, c, spec, everything); err != nil {
		t.Fatalf("with access: %v\n%s", err, text)
	}
	for line := range strings.Lines(text) {
		if fromCache(line) && !strings.Contains(line, "] WORKDIR ") {
			t.Errorf("a build with access used a step of the cache: %s", line)
		}
	}
	if got := outputOf(ctx, t, c, id); !strings.HasSuffix(got, "another\n") {
		t.Errorf("with access, the application writes %q", got)
	}

	filter := make(client.Filters).Add("label", buildLabel+"="+name)
	if left, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filter}); err != nil || len(left.Items) != 0 {
		t.Errorf("the containers %+v stay, %v", left.Items, err)
	}
}
