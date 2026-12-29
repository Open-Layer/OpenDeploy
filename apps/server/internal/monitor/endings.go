package monitor

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

const (
	// loopTime and loopEnds say when a container starts again and again: it ended
	// that many times in that time.
	loopTime = 10 * time.Minute
	loopEnds = 3
	// askedTime is how long a container can take to stop after somebody asks.
	askedTime = 5 * time.Minute
	// maxEndings is how many containers it remembers of a server, and unseenTime
	// how long it remembers one that is not there. A container that is new can be
	// in the events before it is in the list.
	maxEndings = 10_000
	unseenTime = 5 * time.Minute
	// maxID is how long an identifier of a container is, and what else an event
	// says is not longer.
	maxID = 64
	// followAgain is how long the panel waits before it follows the events of a
	// server again.
	followAgain = 5 * time.Second
)

// The reasons why a container stopped, for its alert.
const (
	reasonMemory = "memory"
	reasonLoop   = "loop"
)

// endings remembers when the containers of a server ended, and whether somebody
// asked for it. Docker says it in its events, and nowhere else. Podman says it also
// in the container.
type endings struct {
	mu   sync.Mutex
	byID map[string]*ending
}

type ending struct {
	// seen is the last time that Docker said something about it.
	seen time.Time
	// asked is when somebody asked it to stop for the last time.
	asked time.Time
	// ends are the last times that it ended.
	ends []end
}

type end struct {
	at    time.Time
	code  string
	asked bool
}

func newEndings() *endings { return &endings{byID: map[string]*ending{}} }

// follow remembers what the events say, until the context ends or the panel
// leaves the server.
func (e *endings) follow(ctx context.Context, m Machine, since time.Time) {
	for {
		events, failed := m.Engine.Events(ctx, since)
		for event := range events {
			since = event.Time
			e.note(event)
		}
		select {
		case <-failed:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-m.Gone:
			return
		case <-time.After(followAgain):
		}
	}
}

func (e *endings) note(event docker.Event) {
	if event.Type != "container" || len(event.ID) > maxID || len(event.ExitCode) > maxID {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	one := e.byID[event.ID]
	if one == nil {
		if len(e.byID) >= maxEndings && event.Action != "destroy" {
			return
		}
		one = &ending{}
	}
	switch {
	case event.Asked:
		one.asked = event.Time
	case event.Action == "start":
		one.asked = time.Time{}
	case event.Action == "die":
		if last := len(one.ends) - 1; last >= 0 && !event.Time.After(one.ends[last].at) {
			// Following the events again repeats some of them.
			return
		}
		one.ends = append(one.ends, end{at: event.Time, code: event.ExitCode, asked: !one.asked.IsZero() && event.Time.Sub(one.asked) < askedTime})
		one.asked = time.Time{}
		if extra := len(one.ends) - 10; extra > 0 {
			one.ends = one.ends[extra:]
		}
	case event.Action == "destroy":
		delete(e.byID, event.ID)
		return
	default:
		return
	}
	one.seen = event.Time
	e.byID[event.ID] = one
}

// keep forgets the containers that are not in a list anymore. Docker says when
// it deletes one, unless the panel was not listening.
func (e *endings) keep(containers []docker.ContainerSummary, now time.Time) {
	present := make(map[string]bool, len(containers))
	for _, c := range containers {
		present[c.ID] = true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	maps.DeleteFunc(e.byID, func(id string, one *ending) bool { return !present[id] && now.Sub(one.seen).Abs() > unseenTime })
}

// of says how a container ended the last time, and how many times it ended by
// itself since a moment. known is false when the panel did not see it.
func (e *endings) of(id string, since time.Time) (last end, alone int, known bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	one := e.byID[id]
	if one == nil || len(one.ends) == 0 {
		return end{}, 0, false
	}
	for _, x := range one.ends {
		if !x.asked && x.at.After(since) {
			alone++
		}
	}
	return one.ends[len(one.ends)-1], alone, true
}

// signals are the codes of a container that somebody stopped, when nobody saw
// how it was. One without memory has the same as one that somebody ended.
var signals = map[int]bool{130: true, 137: true, 143: true}

// stopped looks for the containers that ended by themselves, and says why. One
// that ended before the panel looked is not new: somebody already knows it. And
// while the panel changes something there, what ends can be part of it.
func (w *watched) stopped(ctx context.Context, engine Engine, containers []docker.ContainerSummary, changing bool, now time.Time) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	starting := map[string]bool{}
	w.endings.keep(containers, now)
	for _, c := range containers {
		if c.Self || docker.IsTemporary(c.Name) {
			continue
		}
		last, alone, known := w.endings.of(c.ID, now.Add(-loopTime))
		switch c.State {
		case docker.StateRestarting, docker.StateRunning:
		case docker.StateExited, docker.StateDead:
			if c.State == docker.StateExited && c.ExitCode == 0 || known && last.asked {
				continue
			}
			described, err := engine.Container(ctx, c.ID)
			if errors.Is(err, docker.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if described.State != docker.StateExited && described.State != docker.StateDead {
				// Podman does not wait to start it again.
				starting[c.ID] = true
				break
			}
			if described.StoppedByUser || !known && signals[described.ExitCode] && !described.OutOfMemory {
				continue
			}
			facts := map[string]string{"code": strconv.Itoa(described.ExitCode)}
			if described.OutOfMemory {
				facts["reason"] = reasonMemory
			}
			if changing || !described.FinishedAt.After(w.lastLook) && !w.starting[c.ID] {
				facts[factOld] = "yes"
			}
			out[c.Name] = facts
			continue
		default:
			continue
		}

		// It runs, or it is about to.
		if alone < loopEnds && (c.State != docker.StateRestarting || known) {
			continue
		}
		if last.code == "" {
			described, err := engine.Container(ctx, c.ID)
			if errors.Is(err, docker.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			last.code = strconv.Itoa(described.ExitCode)
		}
		out[c.Name] = map[string]string{"reason": reasonLoop, "code": last.code}
	}
	w.starting = starting
	if !changing {
		w.lastLook = now
	}
	return out, nil
}
