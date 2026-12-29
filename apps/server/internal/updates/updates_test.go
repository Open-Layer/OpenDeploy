package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker/dockertest"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

type noRegistries struct{}

func (noRegistries) For(context.Context, int64, string) (*docker.Credentials, error) { return nil, nil }

func image(id, name, digest string) docker.Image {
	i := docker.Image{ImageSummary: docker.ImageSummary{ID: id}}
	if name != "" {
		i.Tags = []string{name}
	}
	if digest != "" {
		i.Digests = []string{"x@" + digest}
	}
	return i
}

type bench struct {
	*Service
	t      *testing.T
	engine *dockertest.Fake
	now    time.Time
}

func newBench(t *testing.T) *bench {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := store.Open(t.Context(), t.TempDir(), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := &bench{t: t, now: time.Now().UTC(), engine: &dockertest.Fake{Newest: map[string][]string{}, NewestErr: map[string]error{}}}
	b.Service = New(Options{
		Store: db, Registries: noRegistries{}, Log: log, Now: func() time.Time { return b.now },
		Machines: func() []Machine { return []Machine{{ID: store.LocalServer, Engine: b.engine}} },
	})
	return b
}

func (b *bench) use(name, reference, id string) {
	b.engine.Add(docker.Container{Name: name, ImageID: id, Spec: docker.ContainerSpec{Image: reference}})
}

// says compares what the service knows, as "nginx:1 outdated downloaded web!".
// A container with a sign is old.
func (b *bench) says(what string, want ...string) {
	b.t.Helper()
	images, err := b.List(b.t.Context(), store.LocalServer, b.engine)
	if err != nil {
		b.t.Fatal(err)
	}
	var got []string
	for _, i := range images {
		text := i.Name + " " + i.State
		if i.Problem != "" {
			text += " " + i.Problem
		}
		if i.Downloaded {
			text += " downloaded"
		}
		for _, c := range i.Containers {
			text += " " + c.Name
			if c.Outdated {
				text += "!"
			}
		}
		got = append(got, text)
	}
	if !slices.Equal(got, want) {
		b.t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestOldImages(t *testing.T) {
	b := newBench(t)
	b.engine.StoredImages = []docker.Image{image("a", "nginx:1", "d1"), image("b", "redis:8", "r1"), image("mine", "mine:1", "")}
	b.use("web", "nginx:1", "a")
	b.use("cache", "redis:8", "b")
	b.use("own", "mine:1", "mine")
	b.use("fixed", "nginx@sha256:d1", "a")
	b.use("opendeploy-copy-1", "nginx:1", "a")
	b.says("nobody checked yet", "nginx:1 waiting web", "redis:8 waiting cache")

	b.engine.Newest = map[string][]string{"nginx:1": {"d1"}, "redis:8": {"r1", "r2"}}
	b.Round(t.Context())
	b.says("everything is new", "nginx:1 current downloaded web", "redis:8 current downloaded cache")
	if calls := b.engine.Calls("NewestDigests"); calls != 2 {
		t.Errorf("%d questions", calls)
	}

	// The panel asks again the next day.
	b.engine.Newest["nginx:1"] = []string{"d2"}
	b.now = b.now.Add(every - time.Minute)
	b.Round(t.Context())
	b.says("too early", "nginx:1 current downloaded web", "redis:8 current downloaded cache")
	b.now = b.now.Add(2 * time.Minute)
	b.Round(t.Context())
	b.says("a newer one", "nginx:1 outdated web!", "redis:8 current downloaded cache")
	if old, err := b.Old(t.Context(), store.LocalServer, b.engine); err != nil || !slices.Equal(old, []string{"nginx:1"}) {
		t.Errorf("Old: %q, %v", old, err)
	}

	// Somebody downloads it. The container still has the one of before, which
	// lost its name.
	b.engine.StoredImages[0].Tags = nil
	b.engine.StoredImages = append(b.engine.StoredImages, image("c", "nginx:1", "d2"))
	b.says("downloaded", "nginx:1 outdated downloaded web!", "redis:8 current downloaded cache")

	// A failure does not change what the panel knew.
	b.engine.NewestErr["nginx:1"], b.engine.NewestErr["redis:8"] = errors.New("503"), fmt.Errorf("%w: no", docker.ErrDenied)
	b.now = b.now.Add(2 * time.Minute)
	if _, err := b.Check(t.Context(), store.LocalServer, b.engine, Only{}); err != nil {
		t.Fatal(err)
	}
	b.says("a failure", "nginx:1 outdated failed downloaded web!", "redis:8 current denied downloaded cache")
}

func TestProblems(t *testing.T) {
	b := newBench(t)
	for name, err := range map[string]error{"a:1": docker.ErrNotFound, "b:1": docker.ErrDenied, "c:1": docker.ErrNoDigest, "d:1": errors.New("503")} {
		b.engine.StoredImages = append(b.engine.StoredImages, image(name, name, "x"))
		b.engine.NewestErr[name] = err
	}
	if _, err := b.Check(t.Context(), store.LocalServer, b.engine, Only{}); err != nil {
		t.Fatal(err)
	}
	b.says("problems", "a:1 unknown not_found", "b:1 unknown denied", "c:1 unknown unsupported", "d:1 unknown failed")

	// Asking twice in a row does not bother the registries.
	calls := b.engine.Calls("NewestDigests")
	if _, err := b.Check(t.Context(), store.LocalServer, b.engine, Only{}); err != nil || b.engine.Calls("NewestDigests") != calls {
		t.Errorf("it asked again: %v", err)
	}

	// What is gone is forgotten.
	b.engine.StoredImages = b.engine.StoredImages[:1]
	b.Round(t.Context())
	if known, err := b.Store.ImageChecks(t.Context(), store.LocalServer); err != nil || len(known) != 1 {
		t.Errorf("%v, %v", known, err)
	}
	b.engine.Fail(docker.ErrUnavailable)
	if _, err := b.Check(t.Context(), store.LocalServer, b.engine, Only{}); !errors.Is(err, docker.ErrUnavailable) {
		t.Errorf("without an engine: %v", err)
	}
}

// Whoever looks at a container, or at a stack, asks only about its images.
func TestOnlySomeImages(t *testing.T) {
	b := newBench(t)
	for _, name := range []string{"nginx:1", "redis:8", "mysql:9"} {
		b.engine.StoredImages = append(b.engine.StoredImages, image(name, name, "old"))
		b.engine.Newest[name] = []string{"new"}
	}
	b.use("web", "nginx:1", "nginx:1")
	b.engine.Add(docker.Container{Name: "shop-web-1", Project: "shop", ImageID: "nginx:1", Spec: docker.ContainerSpec{Image: "nginx:1"}})
	b.engine.Add(docker.Container{Name: "shop-cache-1", Project: "shop", ImageID: "redis:8", Spec: docker.ContainerSpec{Image: "redis:8"}})
	web, err := b.engine.Container(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		only  Only
		names []string
		asked int
	}{
		{Only{Container: web.ID}, []string{"nginx:1"}, 1},
		{Only{Stack: "shop"}, []string{"nginx:1", "redis:8"}, 2},
		{Only{Stack: "shop", Container: web.ID}, nil, 2},
		{Only{Stack: "nothing"}, nil, 2},
		{Only{}, []string{"mysql:9", "nginx:1", "redis:8"}, 3},
	} {
		found, err := b.Check(t.Context(), store.LocalServer, b.engine, c.only)
		var names []string
		for _, image := range found {
			names = append(names, image.Name)
		}
		if asked := b.engine.Calls("NewestDigests"); err != nil || !slices.Equal(names, c.names) || asked != c.asked {
			t.Errorf("%+v: %q after %d questions, %v", c.only, names, asked, err)
		}
	}

	// It does not forget what it knows of the others.
	b.now = b.now.Add(2 * time.Minute)
	if _, err := b.Check(t.Context(), store.LocalServer, b.engine, Only{Container: web.ID}); err != nil {
		t.Fatal(err)
	}
	b.says("only one", "mysql:9 outdated", "nginx:1 outdated web! shop-web-1!", "redis:8 outdated shop-cache-1!")
}

// Docker shows the identifier of an image when another one has its name.
func TestAnImageWithoutItsName(t *testing.T) {
	b := newBench(t)
	b.engine.StoredImages = []docker.Image{image("sha256:a", "", ""), image("sha256:b", "nginx:1", "d2")}
	b.engine.Newest["nginx:1"] = []string{"d2"}
	b.use("web", "nginx:1", "sha256:a")
	b.use("own", "mine:1", "sha256:gone")
	b.Round(t.Context())
	hidden := &renamed{Fake: b.engine}
	images, err := b.List(t.Context(), store.LocalServer, hidden)
	if err != nil || len(images) != 1 || images[0].State != Outdated || len(images[0].Containers) != 1 || !images[0].Containers[0].Outdated {
		t.Errorf("%+v, %v", images, err)
	}
}

type renamed struct{ *dockertest.Fake }

func (r *renamed) Containers(ctx context.Context) ([]docker.ContainerSummary, error) {
	list, err := r.Fake.Containers(ctx)
	for i := range list {
		list[i].Image = list[i].ImageID
	}
	return list, err
}
