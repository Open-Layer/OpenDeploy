package servers

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// The panel installs Docker or Podman on another server that has none, when an
// administrator says so. deploy/install.sh does the work there. See
// docs/adr/0038-install-the-engine.md.

// maxSaid is how much the panel keeps of what the script says.
const maxSaid = 4000

// The ways in which an installation can end without an engine.
const (
	// InstallNeedsRoot says that the user of SSH cannot do it.
	InstallNeedsRoot = "needs_root"
	// InstallLost says that the connection ended in the middle. What started there
	// goes on.
	InstallLost = "lost"
	// InstallFailed says that the script stopped. What it said says why.
	InstallFailed = "failed"
)

// Installation is how the installation of an engine goes.
type Installation struct {
	Engine    remote.Engine
	StartedAt time.Time
	Running   bool
	// Problem is why it ended without an engine, or empty.
	Problem string
	// Said is the end of what the script said.
	Said string
	// entered is how many times the panel entered again after losing the connection.
	entered int
}

// maxEntered is how many times the panel looks for what an installation left while
// nobody was there.
const maxEntered = 3

// InstallEngine starts to install an engine on another server, and returns when the
// work started. View says how it goes.
func (s *Service) InstallEngine(ctx context.Context, id int64, engine remote.Engine, language string) error {
	server, found := s.Get(id)
	if !found {
		return notFound()
	}
	if server.link == nil {
		return explainStore(store.ErrLocalServer)
	}
	view := server.Settle(ctx)
	switch {
	case view.Status.State != remote.Connected:
		problem := view.Status.Problem
		if problem == "" {
			problem = remote.Unreachable
		}
		return Explain(problem, errors.New("the server is not connected"))
	case view.System.Docker != remote.DockerMissing:
		return spec.Conflict("server.has_engine", "the server has an engine already")
	case !view.System.CanInstall(engine):
		return spec.Conflict("server.no_package", "the panel cannot install this engine on the system of the server")
	}
	script, err := s.Installer()
	if err != nil {
		return &spec.Error{Status: 409, Code: "server.no_installer", Detail: "this panel does not have the script that installs an engine", Err: err}
	}
	done, err := server.Change()
	if err != nil {
		return err
	}
	server.mu.Lock()
	if server.installation != nil && server.installation.Running {
		server.mu.Unlock()
		done()
		return spec.Conflict("server.installing", "the panel is installing an engine on this server")
	}
	server.installation = &Installation{Engine: engine, StartedAt: time.Now().UTC(), Running: true}
	server.mu.Unlock()
	server.jobs.Go(func() {
		defer done()
		server.install(engine, language, script)
	})
	return nil
}

// install waits for the script, and looks for the engine when it ends well.
func (s *Server) install(engine remote.Engine, language string, script []byte) {
	s.log.Info("the panel installs an engine on a server", "engine", engine)
	err := s.link.Install(s.ctx, engine, language, script, func(text string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.installation.Said = lastOf(s.installation.Said + text)
	})
	problem := ""
	switch {
	case err == nil:
		// The user has the group of Docker only in the next connection.
		if view := s.Refresh(s.ctx); view.System.Docker == remote.DockerMissing {
			problem = InstallFailed
		}
	case errors.Is(err, remote.ErrNeedsRoot):
		problem = InstallNeedsRoot
	case remote.ProblemOf(err) != "":
		problem = InstallLost
	default:
		problem = InstallFailed
	}
	if s.ctx.Err() != nil {
		return
	}
	s.log.Info("the installation of an engine ended", "engine", engine, "problem", problem, "error", err)
	s.mu.Lock()
	defer s.mu.Unlock()
	if problem == "" {
		s.installation = nil
		return
	}
	s.installation.Running, s.installation.Problem = false, problem
}

// entersAgain says whether the panel has to enter again to use an engine. One that
// was installed after losing the connection lets its user in, and the user has the
// group of Docker only in the next connection.
func (s *Server) entersAgain() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	one := s.installation
	if one == nil || one.Problem != InstallLost || s.system.Docker != remote.DockerDenied || one.entered == maxEntered {
		return false
	}
	one.entered++
	return true
}

// lastOf keeps the last lines of a text, without what does not belong to one.
func lastOf(text string) string {
	if len(text) > maxSaid {
		text = text[len(text)-maxSaid:]
		if _, after, found := strings.Cut(text, "\n"); found {
			text = after
		}
	}
	return strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
}
