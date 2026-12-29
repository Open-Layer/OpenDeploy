// Package upgrade says whether there is another version of the panel, and puts it in
// the place of this one when a person asks for it. The script that installs the
// panel does the work, on the server and outside of the container of the panel.
//
// See docs/adr/0033-update-the-panel.md.
package upgrade

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

const (
	// releases answers with the address of the last version, and not with a page.
	releases = "https://github.com/Open-Layer/OpenDeploy/releases/latest"
	// every is how often the panel asks for it, and firstRound how long it waits
	// after it starts.
	every      = 24 * time.Hour
	roundTime  = 10 * time.Minute
	firstRound = time.Minute
	askTime    = 20 * time.Second
	// followTime is how often it looks at an upgrade.
	followTime = 2 * time.Second

	latestKey = "upgrade.latest"
	failedKey = "upgrade.failed"
)

var (
	// ErrNotNewer says that a version is not after the one that runs.
	ErrNotNewer = errors.New("upgrade: that version is not newer than the one that runs")
	// ErrByHand says that this panel cannot update itself: the script did not
	// install it, or it is not a version of the project.
	ErrByHand = errors.New("upgrade: this panel is updated in the way that it was installed")
	// ErrRunning says that another upgrade runs.
	ErrRunning = errors.New("upgrade: another one is running")
	// ErrUnknown says that nobody answered which version is the last one.
	ErrUnknown = errors.New("upgrade: the last version is not known")
)

// Engine is what an upgrade needs from the engine of the panel.
type Engine interface {
	PanelContainer(ctx context.Context) (docker.PanelContainer, error)
	StartUpgrade(ctx context.Context, known string, upgrade docker.Upgrade, credentials *docker.Credentials) (string, error)
	UpgradeJob(ctx context.Context) (*docker.UpgradeJob, error)
	ForgetUpgrade(ctx context.Context, job *docker.UpgradeJob) error
	CloseServerTerminals(ctx context.Context) error
}

// Registries gives the credentials of the registry of an image on a server.
type Registries interface {
	For(ctx context.Context, server int64, reference string) (*docker.Credentials, error)
}

// Servers has the server of the panel.
type Servers interface {
	HoldPanel(force bool) (func(), error)
	WithImage(ctx context.Context, key string, use func(known string) (string, error)) error
}

// Options is what the service needs.
type Options struct {
	Store      *store.Store
	Engine     Engine
	Registries Registries
	Servers    Servers
	// Image is where the image that works on the server is kept.
	Image string
	Log   *slog.Logger
	// Version is the one that runs.
	Version string
	// Latest asks for the last version of the project.
	Latest func(ctx context.Context) (string, error)
	// Now and Every are only for the tests.
	Now   func() time.Time
	Every time.Duration
}

// Latest is what the panel knows of the last version.
type Latest struct {
	Version   string    `json:"version"`
	CheckedAt time.Time `json:"checkedAt"`
	// Failed says that nobody answered the last time.
	Failed bool `json:"failed"`
}

// Failure is an upgrade that did not work.
type Failure struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	// Detail is the end of what the script said.
	Detail string `json:"detail"`
}

// State is how the version of the panel is.
type State struct {
	Version string
	Latest  Latest
	// Newer says that the last version is after the one that runs.
	Newer bool
	// ByButton says that the panel can put it in its place by itself.
	ByButton bool
	// Upgrading is the version that is taking the place of this one, or empty.
	Upgrading string
	Failure   *Failure
}

// Service looks for versions, and changes the one of the panel.
type Service struct {
	Options
	mu       sync.Mutex
	starting bool
	// following says that something waits for an upgrade.
	following bool
	// ending is for finish.
	ending sync.Mutex
}

// New returns the service of a panel. It only works by itself with Run.
func New(options Options) *Service {
	if options.Now == nil {
		options.Now = time.Now
	}
	options.Every = cmp.Or(options.Every, followTime)
	return &Service{Options: options}
}

// Ask returns the function that asks GitHub for the last version. It sends nothing
// but the question.
func Ask(network *outside.Network, userAgent string) func(ctx context.Context) (string, error) {
	client := &http.Client{
		Transport:     network.Transport(false, nil),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context) (string, error) { return ask(ctx, client, releases, userAgent) }
}

func ask(ctx context.Context, client *http.Client, address, userAgent string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", userAgent)
	answer, err := client.Do(request)
	if err != nil {
		return "", err
	}
	_ = answer.Body.Close()
	to, err := answer.Location()
	if err != nil {
		return "", fmt.Errorf("%w: it answered %s", ErrUnknown, answer.Status)
	}
	version := strings.TrimPrefix(path.Base(to.Path), "v")
	if !Valid(version) {
		return "", fmt.Errorf("%w: it does not name a version", ErrUnknown)
	}
	return version, nil
}

var final = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

// Valid says whether a text is a final version, as "1.2.0".
func Valid(version string) bool { return final.MatchString(version) }

// newer says whether a version comes after another one. One that is not final, as
// the one of a build, is not before nor after any.
func newer(version, than string) bool {
	a, b := final.FindStringSubmatch(version), final.FindStringSubmatch(than)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i < len(a); i++ {
		// Both are numbers of six digits at most.
		one, _ := strconv.Atoi(a[i])
		other, _ := strconv.Atoi(b[i])
		if one != other {
			return one > other
		}
	}
	return false
}

// read reads a setting that is JSON. It says false when there is none.
func (s *Service) read(ctx context.Context, key string, into any) (bool, error) {
	text, found, err := s.Store.Setting(ctx, key)
	if err != nil || !found || text == "" {
		return false, err
	}
	return json.Unmarshal([]byte(text), into) == nil, nil
}

func (s *Service) write(ctx context.Context, key string, value any) error {
	text, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.Store.SetSetting(ctx, key, string(text))
}

// State says how the version of the panel is. It asks nobody.
func (s *Service) State(ctx context.Context) (State, error) {
	out := State{Version: s.Version}
	if _, err := s.read(ctx, latestKey, &out.Latest); err != nil {
		return State{}, err
	}
	out.Newer = newer(out.Latest.Version, s.Version)
	var failure Failure
	if found, err := s.read(ctx, failedKey, &failure); err != nil {
		return State{}, err
	} else if found && newer(failure.Version, s.Version) {
		out.Failure = &failure
	}
	// Without an engine, the panel only knows less.
	if panel, err := s.Engine.PanelContainer(ctx); err == nil {
		out.ByButton = Valid(s.Version) && panel.Installed && panel.Repository != ""
	}
	if job, err := s.Engine.UpgradeJob(ctx); err == nil && job != nil && job.Running {
		out.Upgrading, out.Failure = job.Version, nil
	}
	return out, nil
}

// Check asks now for the last version.
func (s *Service) Check(ctx context.Context) (State, error) {
	var known Latest
	if _, err := s.read(ctx, latestKey, &known); err != nil {
		return State{}, err
	}
	version, err := s.Latest(ctx)
	if ctx.Err() != nil {
		return State{}, ctx.Err()
	}
	// The one of before is still a version of the project.
	known.CheckedAt, known.Failed = s.Now().UTC(), err != nil
	if err != nil {
		s.Log.Debug("nobody said which version is the last one", "error", err)
	} else {
		known.Version = version
	}
	if err := s.write(ctx, latestKey, known); err != nil {
		return State{}, err
	}
	return s.State(ctx)
}

// Start puts another version in the place of this one, and returns when the work
// started. The panel ends in a moment, and the next one says how it went. force
// does it also while something changes on the server of the panel.
func (s *Service) Start(ctx context.Context, version, language string, force bool) error {
	if !Valid(version) || Valid(s.Version) && !newer(version, s.Version) {
		return ErrNotNewer
	}
	s.mu.Lock()
	if s.starting {
		s.mu.Unlock()
		return ErrRunning
	}
	s.starting = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.starting = false
		s.mu.Unlock()
	}()

	panel, err := s.Engine.PanelContainer(ctx)
	if errors.Is(err, docker.ErrNotFound) {
		return ErrByHand
	}
	if err != nil {
		return err
	}
	if !Valid(s.Version) || !panel.Installed || panel.Repository == "" {
		return ErrByHand
	}
	if running, err := s.finish(ctx); err != nil {
		return err
	} else if running {
		return ErrRunning
	}
	credentials, err := s.Registries.For(ctx, store.LocalServer, panel.Repository+":"+version)
	if err != nil {
		return err
	}
	free, err := s.Servers.HoldPanel(force)
	if err != nil {
		return err
	}
	if err := s.Store.SetSetting(ctx, failedKey, ""); err != nil {
		free()
		return err
	}
	err = s.Servers.WithImage(ctx, s.Image, func(known string) (string, error) {
		return s.Engine.StartUpgrade(ctx, known, docker.Upgrade{Repository: panel.Repository, Version: version, Language: language}, credentials)
	})
	if err != nil {
		free()
		return err
	}
	// If the panel is still here when it ends, it did not work.
	go func() {
		defer free()
		s.follow(context.WithoutCancel(ctx))
	}()
	return nil
}

// Run looks for versions once a day until the context ends. First it finishes what
// the panel of before started.
func (s *Service) Run(ctx context.Context) {
	if err := s.Engine.CloseServerTerminals(ctx); err != nil && ctx.Err() == nil {
		s.Log.Warn("could not look for the terminals that the panel left open", "error", err)
	}
	var working sync.WaitGroup
	defer working.Wait()
	working.Go(func() { s.follow(ctx) })
	wait := firstRound
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = roundTime
		s.Round(ctx)
	}
}

// Round asks for the last version when nobody did in the last day. A panel that is
// not a version, as the one of who develops it, only asks when somebody says so.
func (s *Service) Round(ctx context.Context) {
	if !Valid(s.Version) {
		return
	}
	var known Latest
	if _, err := s.read(ctx, latestKey, &known); err == nil && s.Now().Sub(known.CheckedAt) < every {
		return
	}
	if _, err := s.Check(ctx); err != nil && ctx.Err() == nil {
		s.Log.Warn("could not look for another version of the panel", "error", err)
	}
}

// follow waits for the upgrade that runs, if there is one, and writes down how it
// ended. Only one does it at a time.
func (s *Service) follow(ctx context.Context) {
	s.mu.Lock()
	if s.following {
		s.mu.Unlock()
		return
	}
	s.following = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.following = false
		s.mu.Unlock()
	}()
	for {
		if running, err := s.finish(ctx); err == nil && !running {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.Every):
		}
	}
}

// finish ends the upgrade that started last, if it does not run anymore, and says
// whether it does. Only one does it at a time: who asks for another upgrade does not
// find one that somebody else is deleting.
func (s *Service) finish(ctx context.Context) (running bool, err error) {
	s.ending.Lock()
	defer s.ending.Unlock()
	job, err := s.Engine.UpgradeJob(ctx)
	if err != nil || job == nil {
		return false, err
	}
	if job.Running {
		return true, nil
	}
	if err := s.end(ctx, job); err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("could not finish the update of the panel", "error", err)
		}
		return false, err
	}
	return false, nil
}

// end writes down how an upgrade ended, and deletes what it left.
func (s *Service) end(ctx context.Context, job *docker.UpgradeJob) error {
	if job.ExitCode == 0 {
		s.Log.Info("the panel was updated", "version", job.Version)
		if err := s.Store.SetSetting(ctx, failedKey, ""); err != nil {
			return err
		}
	} else {
		s.Log.Warn("the panel could not be updated", "version", job.Version, "code", job.ExitCode)
		if err := s.write(ctx, failedKey, Failure{Version: job.Version, At: s.Now().UTC(), Detail: job.Said}); err != nil {
			return err
		}
	}
	return s.Engine.ForgetUpgrade(ctx, job)
}
