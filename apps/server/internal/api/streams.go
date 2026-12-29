package api

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
)

// A live view of the panel is a connection that stays open, and some hold a
// connection to Docker too. These limits keep one user, or all of them
// together, from using every connection of the server.
const (
	maxStreamsPerUser = 24
	maxStreams        = 256
)

// sessionCheck is how often a stream asks whether its session is still
// valid.
const sessionCheck = 30 * time.Second

var (
	errSessionEnded = errors.New("api: the session of the stream ended")
	errServerGone   = errors.New("api: the server of the stream was deleted, or the panel enters it in another way")
)

// streamLimits counts the streams that are open.
type streamLimits struct {
	mu      sync.Mutex
	perUser int
	max     int
	total   int
	users   map[int64]int
}

func newStreamLimits(perUser, maxTotal int) *streamLimits {
	return &streamLimits{perUser: perUser, max: maxTotal, users: map[int64]int{}}
}

// open counts a new stream of a user. It returns the function that ends the
// count, or false when the user or the panel has too many.
func (l *streamLimits) open(user int64) (done func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= l.max || l.users[user] >= l.perUser {
		return nil, false
	}
	l.total++
	l.users[user]++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.total--
			if l.users[user]--; l.users[user] <= 0 {
				delete(l.users, user)
			}
		})
	}, true
}

// usedPermissions are the ones that decided what a live view shows, or what
// somebody can do in it. It ends when its user loses one of them.
type usedPermissions struct {
	mu   sync.Mutex
	list []string
}

type usedKey struct{}

// withUsed gives a context where can notes the permissions, from the one of the
// operation.
func withUsed(ctx context.Context, first string) (context.Context, *usedPermissions) {
	used := &usedPermissions{list: []string{first}}
	return context.WithValue(ctx, usedKey{}, used), used
}

func (u *usedPermissions) add(permission string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !slices.Contains(u.list, permission) {
		u.list = append(u.list, permission)
	}
}

func (u *usedPermissions) all() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.list)
}

// stream registers an operation that answers with events until its client
// goes away. On top of spec.Stream:
//
//   - It refuses a new stream when too many are open.
//   - It ends a stream when the session of its user is not valid anymore, or
//     lost the permission of the operation, or another one that open used. The
//     context of run ends then.
//
// open can still fail with a normal error. run sends the events and returns
// when its context ends.
func stream[In, Event any](
	reg *spec.Registry,
	deps Dependencies,
	op spec.Operation,
	open func(ctx context.Context, in *In) (run func(ctx context.Context, send func(Event) error) error, err error),
) {
	spec.Stream(reg, op, func(ctx context.Context, in *In) (spec.Run[Event], error) {
		principal := auth.PrincipalFrom(ctx)
		if principal == nil {
			return nil, spec.Unauthorized("auth.required", "log in to use the panel")
		}
		release, ok := deps.streams.open(principal.UserID)
		if !ok {
			return nil, spec.TooManyRequests("stream.limit", "too many live views are open", 5*time.Second)
		}
		ctx, used := withUsed(ctx, op.Permission)
		run, err := open(ctx, in)
		if err != nil {
			release()
			return nil, err
		}
		return func(send func(Event) error) error {
			defer release()
			return deps.whileSessionLives(ctx, used, func(ctx context.Context) error {
				return run(ctx, send)
			})
		}, nil
	})
}

// whileSessionLives runs a stream with a context that ends when the session
// of the request does, or when somebody deletes the server that it is about. The
// stream then tells its client to log in again, or that the server is gone.
func (deps Dependencies) whileSessionLives(ctx context.Context, used *usedPermissions, run func(ctx context.Context) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var gone <-chan struct{}
	if server := on(ctx); server != nil {
		gone = server.Gone()
	}
	go func() {
		ticker := time.NewTicker(deps.sessionCheck)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-gone:
				cancel(errServerGone)
				return
			case <-ticker.C:
				if !deps.Auth.SessionAlive(ctx, used.all()...) {
					cancel(errSessionEnded)
					return
				}
			}
		}
	}()

	err := run(ctx)
	if errors.Is(context.Cause(ctx), errSessionEnded) {
		return spec.Unauthorized("auth.required", "the session ended")
	}
	if errors.Is(context.Cause(ctx), errServerGone) {
		if _, found := deps.Servers.Get(on(ctx).ID); !found {
			return auth.NoServer()
		}
		// The panel enters it in another way now, or is about to.
		return servers.Explain(remote.Lost, errServerGone)
	}
	return err
}
