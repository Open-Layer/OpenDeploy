package stacks

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// A push to the branch of a stack deploys it, when somebody turned that on.
//
// Whoever can push is not always somebody who can use the panel. So an
// automatic deployment never gives access to the server, and never starts to
// use what other applications have, whoever deployed the stack before.

// noticeWaits is how long the panel waits before it looks again for a commit
// that somebody pushed. A server can say that before its own API knows it, and
// it can be down for a moment.
var noticeWaits = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 45 * time.Second}

// Pushed says that somebody pushed the commit hash to the branch of a stack. It
// returns at once.
//
// The notices of a stack are dealt with one after another, and the ones that
// come meanwhile count as one: the panel always looks for the last commit.
func (s *Service) Pushed(name, hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return
	}
	s.pushed[name] = hash
	if !s.noticing[name] {
		s.noticing[name] = true
		s.jobs.Go(func() { s.notices(name) })
	}
}

// notice takes the last notice of a stack. Without one, nobody deals with them
// anymore.
func (s *Service) notice(name string) (hash string, more bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash, more = s.pushed[name]
	delete(s.pushed, name)
	if !more || s.closed || s.ctx.Err() != nil {
		delete(s.noticing, name)
		return "", false
	}
	return hash, true
}

func (s *Service) notices(name string) {
	for {
		hash, more := s.notice(name)
		if !more {
			return
		}
		// Nothing holds the stack until there is something to deploy: anybody
		// who has an old notice can send it again.
		if !s.expect(name, hash) {
			continue
		}
		if free, err := s.await(s.ctx, name); err == nil {
			s.automatic(name, free)
		}
	}
}

// expect waits until the server of the repository has the commit of a notice,
// or a newer one. It says whether there is something to deploy.
func (s *Service) expect(name, hash string) bool {
	for attempt := 0; ; attempt++ {
		id, repository, err := s.repositoryOf(s.ctx, name)
		if err != nil {
			s.Log.Warn("could not read the repository of a stack", "server", s.Server, "stack", name, "error", err)
			return false
		}
		if repository == nil || repository.Hook == "" {
			// Somebody turned it off meanwhile.
			return false
		}
		head, err := s.head(s.ctx, *repository)
		more := attempt < len(s.waits)
		if err != nil {
			var visible *spec.Error
			if !more || !errors.As(err, &visible) || !slices.Contains([]string{"git.unreachable", "git.limited", "git.strange", "git.not_found"}, visible.Code) {
				// The history says it.
				return true
			}
		} else {
			releases, err := s.Store.Releases(s.ctx, id)
			if err != nil {
				s.Log.Warn("could not read the releases of a stack", "server", s.Server, "stack", name, "error", err)
				return false
			}
			if !seen(*repository, releases, head) {
				return true
			}
			if head == hash || !more {
				return false
			}
		}
		select {
		case <-s.ctx.Done():
			return false
		case <-time.After(s.waits[attempt]):
		}
		s.mu.Lock()
		_, newer := s.pushed[name]
		s.mu.Unlock()
		if newer {
			return false
		}
	}
}

// head returns the last commit of the branch of a stack.
func (s *Service) head(ctx context.Context, repository store.StackRepository) (string, error) {
	from := repositories.SourceOf(repository)
	host, err := s.Repositories.Host(ctx, from)
	if err != nil {
		return "", err
	}
	commit, err := s.Repositories.Git.Commit(ctx, host, from.Path, repository.Branch)
	return commit.Hash, repositories.Explain(err)
}

// seen says whether the panel already did what a notice about the last commit
// of the branch asks for. Then it changes nothing, also after somebody went
// back to another release, or chose another commit.
//
// One that just failed is another matter: the server of the repository can send
// the notice again to try it again.
func seen(repository store.StackRepository, releases []store.Release, head string) bool {
	if len(releases) > 0 && releases[0].Hash == head {
		return releases[0].State != store.StackFailed && releases[0].State != store.StackInterrupted
	}
	if repository.Seen == head {
		return true
	}
	// An administrator can have deployed that commit by its hash.
	for _, r := range releases {
		if r.Origin != store.OriginRollback {
			return r.Hash == head && r.State == store.StackDeployed
		}
	}
	return false
}

// automatic deploys the last commit of the branch of a stack, which is reserved
// for it until free.
func (s *Service) automatic(name string, free func()) {
	w, err := s.prepare(name)
	if err == nil && w != nil {
		err = s.begin(s.ctx, w, free)
		if err != nil && w.refused == nil {
			// Nobody waits for the answer: the history says it.
			w.refused = err
			err = s.begin(s.ctx, w, free)
		}
	}
	if err != nil {
		s.Log.Warn("an automatic deployment did not start", "server", s.Server, "stack", name, "error", err)
	}
	if err != nil || w == nil {
		free()
	}
}

// prepare finds out what an automatic deployment has to do, or returns nil when
// there is nothing.
func (s *Service) prepare(name string) (*work, error) {
	id, repository, err := s.repositoryOf(s.ctx, name)
	if err != nil || repository == nil || repository.Hook == "" {
		return nil, err
	}
	texts, err := s.Store.StackTexts(s.ctx, s.Server, name)
	if err != nil {
		return nil, err
	}
	releases, err := s.Store.Releases(s.ctx, id)
	if err != nil {
		return nil, err
	}
	request := Request{Source: Source{Name: name, File: texts.Last.File, Variables: texts.Last.Variables}, Latest: true, pushed: true}
	w, err := s.resolve(s.ctx, request)
	if w == nil {
		w = &work{request: request, repository: repository, before: repository, release: store.Release{Origin: store.OriginPush, Branch: repository.Branch}}
	}
	if w.release.Hash != "" && seen(*repository, releases, w.release.Hash) {
		return nil, nil
	}
	if err == nil {
		err = s.borrows(w, texts.Deployed)
	}
	w.refused = err
	return w, nil
}

// borrowed returns what a stack uses that is not its own, by the field that says
// it.
func borrowed(stack docker.StackSpec) map[string]string {
	out := map[string]string{}
	for _, n := range stack.Networks {
		if n.External {
			out["networks."+n.Key] = "network " + n.Name
		}
	}
	for _, v := range stack.Volumes {
		if v.External {
			out["volumes."+v.Key] = "volume " + v.Name
		}
	}
	for _, service := range stack.Services {
		for field, mode := range map[string]string{"network_mode": service.NetworkMode, "pid": service.PIDMode, "ipc": service.IPCMode} {
			if other, found := strings.CutPrefix(mode, "container:"); found {
				out["services."+service.Name+"."+field] = "container " + other
			}
		}
		// It can also be the name of a network.
		switch mode := service.NetworkMode; {
		case mode == "", mode == "default", mode == "bridge", mode == "host", mode == "none", strings.Contains(mode, ":"):
		default:
			out["services."+service.Name+".network_mode"] = "network " + mode
		}
	}
	return out
}

// borrows fails when a stack would start to use something of another
// application. deployed is the text that works now, which somebody accepted.
func (s *Service) borrows(w *work, deployed *store.StackText) error {
	wanted := borrowed(w.stack.Spec)
	if len(wanted) == 0 {
		return nil
	}
	accepted := map[string]bool{}
	if deployed != nil {
		before := &work{request: Request{Source: Source{Name: w.request.Name, File: deployed.File, Variables: deployed.Variables}}, repository: w.repository}
		if s.read(s.ctx, before) == nil {
			for _, what := range borrowed(before.stack.Spec) {
				accepted[what] = true
			}
		}
	}
	const detail = "a push cannot make a stack use a network, a volume or a container of another application: deploy it from the panel"
	problem := &spec.Error{Status: http.StatusConflict, Code: "stack.borrows", Detail: detail}
	for field, what := range wanted {
		if !accepted[what] {
			problem.Fields = append(problem.Fields, spec.FieldError{Field: field, Code: "borrowed", Detail: what})
		}
	}
	if len(problem.Fields) == 0 {
		return nil
	}
	slices.SortFunc(problem.Fields, func(a, b spec.FieldError) int { return strings.Compare(a.Field, b.Field) })
	return problem
}
