package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

const (
	// terminalOpen is how long there is to start the command. The first time in the
	// server of the panel, its engine builds an image.
	terminalOpen = time.Minute
	// terminalWrite is how long a message can take to reach the browser.
	terminalWrite = 20 * time.Second
	// terminalPing keeps the connection open through proxies, and finds the
	// browsers that went away without saying so.
	terminalPing = 30 * time.Second
	// terminalGoodbye is how long a client has to hear that its session
	// ended, before the terminal closes without waiting for it.
	terminalGoodbye = 2 * time.Second
	// maxTerminalMessage is what a person can paste at once.
	maxTerminalMessage = 1 << 20
	maxTerminalSize    = 1000
	// terminalProtocol is the name of what the messages mean.
	terminalProtocol = "opendeploy.terminal"
)

type serverTerminalInput struct {
	Cols int `query:"cols" minimum:"1" maximum:"1000" example:"80" doc:"The width of the terminal, in characters."`
	Rows int `query:"rows" minimum:"1" maximum:"1000" example:"24" doc:"The height of the terminal, in characters."`
}

type terminalInput struct {
	ID   string `path:"id" doc:"The identifier or the name of the container."`
	Cols int    `query:"cols" minimum:"1" maximum:"1000" example:"80" doc:"The width of the terminal, in characters."`
	Rows int    `query:"rows" minimum:"1" maximum:"1000" example:"24" doc:"The height of the terminal, in characters."`
	// Shell is a list, so nobody has to divide a text into words.
	Shell []string `query:"command" maxItems:"100" maxLength:"4096" doc:"What to run, one word in each parameter. Without it, bash or sh."`
	User  string   `query:"user" maxLength:"128" doc:"The user inside the container. Without it, the one of the container."`
}

// terminalMessage is a text message of the connection of a terminal. What the
// terminal shows and what a person types travel in binary messages.
type terminalMessage struct {
	// Type is "resize" from the client, and "ready", "exit" or "problem"
	// from the server.
	Type string `json:"type"`
	Cols uint   `json:"cols,omitempty"`
	Rows uint   `json:"rows,omitempty"`
	// ExitCode is the code of the command, for "exit".
	ExitCode *int `json:"exitCode,omitempty"`
	// Problem is what went wrong, for "problem".
	Problem *spec.Problem `json:"problem,omitempty"`
}

func registerTerminal(reg *spec.Registry, deps Dependencies) {
	spec.Raw(reg, spec.Operation{
		ID: "containers.terminal", Method: http.MethodGet, Path: onServer + "/containers/{id}/terminal", Tag: tagContainers,
		Permission: string(rbac.ContainersExec),
		Summary:    "Opens a terminal inside a container.",
		Description: "The connection is a WebSocket, and it only accepts the pages of the panel itself. " +
			"A page cannot add headers to it, so it offers the key of the session as a protocol: `" + terminalProtocol + "`, and `" + auth.KeyProtocol + "` followed by the key.\n\n" +
			"Binary messages carry what the terminal shows, from the server, and what a person types, from the client. " +
			"Text messages are JSON objects with a `type`:\n\n" +
			"- `{\"type\":\"resize\",\"cols\":120,\"rows\":40}`, from the client, changes the size of the terminal.\n" +
			"- `{\"type\":\"ready\"}`, from the server, says that the command runs.\n" +
			"- `{\"type\":\"exit\",\"exitCode\":0}`, from the server, says that the command ended. Then the connection closes.\n" +
			"- `{\"type\":\"problem\",\"problem\":{...}}`, from the server, has a problem, as the ones of the other operations. Then the connection closes.\n\n" +
			"A container with access to the server needs the permission `host.access` too.",
	}, func(w http.ResponseWriter, r *http.Request, in *terminalInput) {
		serveTerminal(w, r, reg, deps, &terminalSession{
			permission: rbac.ContainersExec, action: audit.ActionTerminal, event: "container.terminal",
			open: func(ctx context.Context) (docker.Terminal, error) {
				term, err := on(ctx).Engine.OpenTerminal(ctx, in.ID, docker.TerminalOptions{
					Command: in.Shell, User: in.User, Cols: uint(max(in.Cols, 0)), Rows: uint(max(in.Rows, 0)), AllowHostAccess: can(ctx, rbac.HostAccess),
				})
				return term, dockerError(err, kindContainer)
			},
			about: func(ctx context.Context) []any {
				return []any{"container", noteContainer(ctx, in.ID), "container_user", in.User}
			},
		})
	})

	spec.Raw(reg, spec.Operation{
		ID: audit.ActionServerTerminal, Method: http.MethodGet, Path: onServer + "/terminal", Tag: tagServers,
		// Whoever has the shell of the server of the panel can change who enters it.
		Permission: string(rbac.HostAccess), SessionOnly: true,
		Summary: "Opens a terminal on a server, outside of its containers.",
		Description: "The messages are the ones of `containers.terminal`. On the server of the panel, the shell is the one of root, and its engine has to run with root: " +
			"otherwise the problem has the code `server.no_terminal`. On the others, it is the one of the user of SSH, also when they have no engine.",
	}, func(w http.ResponseWriter, r *http.Request, in *serverTerminalInput) {
		serveTerminal(w, r, reg, deps, &terminalSession{
			permission: rbac.HostAccess, action: audit.ActionServerTerminal, event: "server.terminal",
			open: func(ctx context.Context) (docker.Terminal, error) {
				term, err := deps.Servers.OpenTerminal(ctx, on(ctx), uint(max(in.Cols, 0)), uint(max(in.Rows, 0)))
				return term, dockerError(err, kindContainer)
			},
			about: func(context.Context) []any { return nil },
		})
	})
}

// serveTerminal connects a browser with a terminal.
func serveTerminal(w http.ResponseWriter, r *http.Request, reg *spec.Registry, deps Dependencies, t *terminalSession) {
	principal := auth.PrincipalFrom(r.Context())
	if principal == nil {
		reg.WriteError(w, r, spec.Unauthorized("auth.required", "log in to use the panel"))
		return
	}
	release, ok := deps.streams.open(principal.UserID)
	if !ok {
		reg.WriteError(w, r, spec.TooManyRequests("stream.limit", "too many live views are open", 5*time.Second))
		return
	}
	defer release()

	// Accept refuses a page of another site: it compares the origin of
	// the page with the address of the panel. It also writes the answer
	// when it refuses.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{terminalProtocol}})
	if err != nil {
		return
	}
	conn.SetReadLimit(maxTerminalMessage)
	t.conn, t.deps, t.reg, t.request = conn, deps, reg, r
	t.run(r.Context())
}

type terminalSession struct {
	conn    *websocket.Conn
	deps    Dependencies
	reg     *spec.Registry
	request *http.Request

	// permission is what the user needs while it is open, and action and event how
	// the audit log and the log call it. open starts it, with an error of the API,
	// and about says for the log what it is in.
	permission    rbac.Permission
	action, event string
	open          func(ctx context.Context) (docker.Terminal, error)
	about         func(ctx context.Context) []any
}

// send writes a text message. The connection closes if it cannot.
func (t *terminalSession) send(ctx context.Context, message terminalMessage) error {
	content, err := json.Marshal(message)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, terminalWrite)
	defer cancel()
	return t.conn.Write(ctx, websocket.MessageText, content)
}

// refuse tells the client what went wrong, and closes the connection.
func (t *terminalSession) refuse(ctx context.Context, err error) {
	problem := t.reg.ProblemOf(t.request, err)
	_ = t.send(ctx, terminalMessage{Type: "problem", Problem: &problem})
	_ = t.conn.Close(websocket.StatusNormalClosure, "")
}

func (t *terminalSession) run(ctx context.Context) {
	// Whatever happens, nothing of the connection stays.
	defer func() { _ = t.conn.CloseNow() }()

	ctx, used := withUsed(ctx, string(t.permission))
	opening, cancel := context.WithTimeout(ctx, terminalOpen)
	term, err := t.open(opening)
	cancel()
	about := t.about(ctx)
	t.deps.audit(ctx, t.event+"_opened", append(about[:len(about):len(about)], "failed", err != nil)...)
	// The terminal can stay open for hours, so this does not wait for its end.
	t.deps.Audit.Now(ctx, t.action, err)
	if err != nil {
		t.refuse(ctx, err)
		return
	}
	start := time.Now()
	defer func() {
		_ = term.Close()
		t.deps.audit(ctx, t.event+"_closed", append(about[:len(about):len(about)], "seconds", int(time.Since(start).Seconds()))...)
	}()
	if t.send(ctx, terminalMessage{Type: "ready"}) != nil {
		return
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	ended := make(chan struct{})

	// From the container to the browser.
	go func() {
		defer close(ended)
		buffer := make([]byte, 32<<10)
		for {
			n, err := term.Read(buffer)
			if n > 0 {
				writing, cancel := context.WithTimeout(ctx, terminalWrite)
				failed := t.conn.Write(writing, websocket.MessageBinary, buffer[:n])
				cancel()
				if failed != nil {
					return
				}
			}
			if err != nil {
				t.finish(ctx, term)
				return
			}
		}
	}()

	// hangUp ends the terminal whatever the client does: without the
	// connection, the loop below ends.
	hangUp := func() {
		stop()
		_ = t.conn.CloseNow()
	}

	// The session of the user can end while the terminal is open. This does
	// not wait for the client, which could be the one that has to leave.
	var over atomic.Bool
	go func() {
		check := time.NewTicker(t.deps.sessionCheck)
		defer check.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-check.C:
			}
			if t.deps.Auth.SessionAlive(ctx, used.all()...) {
				continue
			}
			over.Store(true)
			time.AfterFunc(terminalGoodbye, hangUp)
			t.refuse(ctx, spec.Unauthorized("auth.required", "the session ended"))
			hangUp()
			return
		}
	}()

	// A client that does not answer is gone.
	go func() {
		ping := time.NewTicker(t.deps.terminalPing)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ping.C:
			}
			waiting, cancel := context.WithTimeout(ctx, t.deps.terminalPing)
			err := t.conn.Ping(waiting)
			cancel()
			if err != nil {
				hangUp()
				return
			}
		}
	}()

	// From the browser to the container. It ends when the connection does.
	for {
		kind, content, err := t.conn.Read(ctx)
		if err != nil || over.Load() {
			break
		}
		if kind == websocket.MessageBinary {
			if _, err := term.Write(content); err != nil {
				// The command ended. The other side says so.
				<-ended
				break
			}
			continue
		}
		var message terminalMessage
		if json.Unmarshal(content, &message) != nil || message.Type != "resize" {
			continue
		}
		if message.Cols > 0 && message.Rows > 0 && message.Cols <= maxTerminalSize && message.Rows <= maxTerminalSize {
			// A size that does not apply is not a reason to end a terminal.
			_ = term.Resize(ctx, message.Cols, message.Rows)
		}
	}
}

// finish says that the command ended, and closes the connection.
func (t *terminalSession) finish(ctx context.Context, term docker.Terminal) {
	asking, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	code, err := term.ExitCode(asking)
	message := terminalMessage{Type: "exit", ExitCode: &code}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		message.ExitCode = nil
	}
	_ = t.send(ctx, message)
	_ = t.conn.Close(websocket.StatusNormalClosure, "")
}
