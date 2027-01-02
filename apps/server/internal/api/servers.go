package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// onServer is the start of the path of every operation about one server. The
// authorizer reads which one it is: it refuses the ones that the user has no
// role on, and gives the server to the operation, which finds it with on.
const onServer = "/servers/{" + auth.ServerParam + "}"

type serverKey struct{}

// on returns the server that the request is about, or nil when it is about
// none.
func on(ctx context.Context) *servers.Server {
	server, _ := ctx.Value(serverKey{}).(*servers.Server)
	return server
}

// authorize is the access control of the API: the one of the package auth, and
// that the server exists.
func (deps Dependencies) authorize(r *http.Request, op *spec.Operation) (context.Context, error) {
	if id, err := strconv.ParseInt(r.PathValue(auth.ServerParam), 10, 64); err == nil && op.HasParam(auth.ServerParam) {
		// The audit log says it also when the user cannot see the server. Of a
		// number that no server has, there is nothing to say.
		if server, found := deps.Servers.Get(id); found {
			audit.From(r.Context()).On(id, server.View().Name)
		}
	}
	ctx, err := deps.Auth.Authorize(r, op)
	if err != nil || !op.HasParam(auth.ServerParam) {
		return ctx, err
	}
	server, found := deps.Servers.Get(auth.PrincipalFrom(ctx).Server)
	if !found {
		return nil, auth.NoServer()
	}
	if op.Method != http.MethodGet && op.Permission != string(rbac.ServersManage) && op.Permission != string(rbac.ServersRestart) {
		// Nobody moves the server to another address in the middle of this.
		done, err := server.Change()
		if err != nil {
			return nil, err
		}
		context.AfterFunc(r.Context(), done)
	}
	return context.WithValue(ctx, serverKey{}, server), nil
}

// ServerConnection is how the panel enters a server.
type ServerConnection struct {
	Port         int                 `json:"port"`
	Username     string              `json:"username" doc:"The user of SSH."`
	Access       string              `json:"access" enum:"key,password" doc:"Whether the panel enters with its own key, or with the password of the user. Nothing returns the password."`
	Fingerprint  string              `json:"fingerprint" example:"SHA256:nThbg6kXUpJWGl7E1IGOCspRomTxdCARLviKw6E5SY8" doc:"The one of the key of the server, as ssh-keygen shows it."`
	Installable  []string            `json:"installable" doc:"The engines that servers.installEngine can install there: \"docker\", \"podman\" or the two. Empty when the server has one, or when the panel does not know its system."`
	Installation *EngineInstallation `json:"installation" doc:"The installation of its engine that is running, or that did not work. Null when there is none."`
}

// EngineInstallation is how the installation of an engine goes.
type EngineInstallation struct {
	Engine    string    `json:"engine" enum:"docker,podman"`
	Running   bool      `json:"running"`
	StartedAt time.Time `json:"startedAt"`
	Problem   string    `json:"problem" enum:",needs_root,lost,failed" doc:"Why it ended without an engine. \"needs_root\": the user of SSH is not root, and sudo asks for a password. \"lost\": the connection ended in the middle, and it can go on there. \"failed\": the script stopped."`
	Detail    string    `json:"detail" doc:"The end of what the script says."`
}

// EngineChoice is the engine that somebody wants on a server.
type EngineChoice struct {
	Engine   string `json:"engine" enum:"docker,podman"`
	Language string `json:"language,omitempty" enum:"en,es" doc:"The one of what the script says. Without it, it is English."`
}

// ServerFingerprint is how people compare the key of a server.
type ServerFingerprint struct {
	Fingerprint string `json:"fingerprint" example:"SHA256:nThbg6kXUpJWGl7E1IGOCspRomTxdCARLviKw6E5SY8"`
}

// Server is a server that the panel manages.
type Server struct {
	ID    int64  `json:"id"`
	Name  string `json:"name" doc:"Empty for the server of the panel until somebody names it."`
	Local bool   `json:"local" doc:"Whether it is the server of the panel, which is always there."`
	// Who opens an application needs it, so it is not only for who manages
	// the servers.
	Address string   `json:"address" doc:"A name or an IP address. Empty for the server of the panel."`
	Tags    []string `json:"tags"`
	State   string   `json:"state" enum:"connecting,connected,disconnected"`
	// The values are the ones of remote.Problem that a connection can have.
	Problem     string            `json:"problem" enum:",unreachable,not_ssh,refused,refused_password,changed,lost" doc:"Why it is not connected. With \"refused\", \"refused_password\" and \"changed\" the panel does not try again until somebody asks for it."`
	Since       time.Time         `json:"since" doc:"When it connected, or when it stopped being connected."`
	Engine      string            `json:"engine" enum:",docker,podman" doc:"What runs its containers. Empty when the server has none, or nobody knows it yet."`
	Rootless    bool              `json:"rootless" doc:"Whether the engine runs as a user that is not root."`
	Docker      string            `json:"engineState" enum:"ready,denied,stopped,missing,blocked,unknown" doc:"What the panel found the last time that it looked for its engine. \"denied\": the user cannot use Docker. \"stopped\": it is installed, and does not run. \"missing\": there is no Docker and no Podman. \"blocked\": SSH does not let the panel reach its socket."`
	System      string            `json:"system" example:"Ubuntu 26.10" doc:"What the server says that it is. It can be empty."`
	Permissions []string          `json:"permissions" doc:"What the user of the session can do on this server."`
	Connection  *ServerConnection `json:"connection" doc:"Null for the server of the panel, and for who cannot manage the servers."`
}

// ServerCounts counts the containers of a server.
type ServerCounts struct {
	Containers int `json:"containers"`
	Running    int `json:"running"`
	Problems   int `json:"problems" doc:"The ones that restart again and again, that Docker could not delete, or whose health check fails."`
}

// ServerOverview is a server in the dashboard of all of them.
type ServerOverview struct {
	Server Server        `json:"server"`
	Host   HostSample    `json:"host" doc:"The last sample of the server. Its values are null while it is not connected."`
	Counts *ServerCounts `json:"counts" doc:"Null when its Docker does not answer."`
}

// ServerTarget is where a server is, and who enters it.
type ServerTarget struct {
	Address     string `json:"address" minLength:"1" maxLength:"253" example:"shop.example.com" doc:"A name or an IP address."`
	Port        int    `json:"port" minimum:"1" maximum:"65535" example:"22"`
	Username    string `json:"username" minLength:"1" maxLength:"64" example:"root" doc:"The user of SSH. For Docker, it is root or one of the group docker. For Podman, the containers are the ones of this user."`
	Access      string `json:"access,omitempty" enum:"key,password" doc:"How to enter. Without it, it is with the password when there is one, and with the key of the panel when there is none."`
	Password    string `json:"password,omitempty" maxLength:"1024" doc:"The one of the user of SSH."`
	Server      int64  `json:"server,omitempty" minimum:"0" doc:"The server of the panel that this is about. For the same address, port and user, its password is the one of an empty one."`
	Fingerprint string `json:"fingerprint,omitempty" maxLength:"128" doc:"The one that the server has to have. Without it, any is good."`
	Engine      string `json:"engine,omitempty" enum:"docker,podman" doc:"The engine to look for. Without it, it is the first one that the panel can use."`
}

// ServerCheck is what the panel finds in a server.
type ServerCheck struct {
	Fingerprint   string   `json:"fingerprint"`
	System        string   `json:"system"`
	Engine        string   `json:"engine" enum:",docker,podman" doc:"The engine that the panel would use there. Empty when there is none."`
	Rootless      bool     `json:"rootless" doc:"Whether the engine runs as a user that is not root."`
	Docker        string   `json:"engineState" enum:"ready,denied,stopped,missing,blocked,unknown" doc:"How the engine is."`
	EngineVersion string   `json:"engineVersion" doc:"Empty when the engine does not answer."`
	Engines       []string `json:"engines" doc:"The engines that the panel can use there: \"docker\", \"podman\" or the two."`
	Installable   []string `json:"installable" doc:"The engines that servers.installEngine can install there, when it has none."`
}

// NewServer is what a new server needs.
type NewServer struct {
	Name        string   `json:"name" minLength:"1" maxLength:"64" example:"Shop"`
	Address     string   `json:"address" minLength:"1" maxLength:"253" example:"shop.example.com" doc:"A name or an IP address."`
	Port        int      `json:"port" minimum:"1" maximum:"65535" example:"22"`
	Username    string   `json:"username" minLength:"1" maxLength:"64" example:"root" doc:"The user of SSH. For Docker, it is root or one of the group docker. For Podman, the containers are the ones of this user."`
	Engine      string   `json:"engine,omitempty" enum:"docker,podman" doc:"The engine that the panel uses there. Without it, it is the first one that the panel can use."`
	Tags        []string `json:"tags,omitempty" maxItems:"10" maxLength:"32"`
	Access      string   `json:"access,omitempty" enum:"key,password" doc:"How the panel enters. Without it, it is with the password when there is one, and with the key of the panel when there is none."`
	Password    string   `json:"password,omitempty" maxLength:"1024" doc:"The one of the user of SSH. The panel stores it encrypted, and nothing returns it."`
	Fingerprint string   `json:"fingerprint,omitempty" maxLength:"128" doc:"The one that the server has to have, as servers.check returned it. Without it, any is good."`
}

// ServerUpdate changes a server. A field that is left out stays as it is.
type ServerUpdate struct {
	Name        *string  `json:"name,omitempty" maxLength:"64" doc:"Only the server of the panel can have an empty one."`
	Tags        []string `json:"tags,omitempty" maxItems:"10" maxLength:"32"`
	Address     *string  `json:"address,omitempty" minLength:"1" maxLength:"253"`
	Port        *int     `json:"port,omitempty" minimum:"1" maximum:"65535"`
	Username    *string  `json:"username,omitempty" minLength:"1" maxLength:"64"`
	Engine      string   `json:"engine,omitempty" enum:"docker,podman" doc:"The engine that the panel uses there from now on. What the panel deployed in the other one stays there."`
	Access      string   `json:"access,omitempty" enum:"key,password" doc:"Enters it in this way from now on. With \"key\", the panel forgets the password."`
	Password    string   `json:"password,omitempty" maxLength:"1024" doc:"Another password. Another address, port or user needs it again."`
	Fingerprint string   `json:"fingerprint,omitempty" maxLength:"128" doc:"Accepts that the server has this fingerprint now, as after installing it again."`
	Force       bool     `json:"force,omitempty" doc:"Moves it also while something changes on the server. What does not end in a few seconds is left in the middle."`
}

// ServersKey is the public half of the key of the panel for the servers.
type ServersKey struct {
	PublicKey string    `json:"publicKey" doc:"The line for ~/.ssh/authorized_keys of the user of each server."`
	CreatedAt time.Time `json:"createdAt"`
}

func serverOf(server *servers.Server, principal *auth.Principal) Server {
	view := server.View()
	principal = principal.On(server.ID)
	out := Server{
		ID: server.ID, Name: view.Name, Local: view.Local, Address: view.Address, Tags: list(view.Tags),
		State: string(view.Status.State), Problem: string(view.Status.Problem), Since: view.Status.Since.UTC(),
		Engine: string(view.System.Engine), Rootless: view.System.Rootless,
		Docker: string(view.System.Docker), System: view.System.System, Permissions: []string{},
	}
	for _, permission := range principal.Permissions() {
		out.Permissions = append(out.Permissions, string(permission))
	}
	if !view.Local && principal.Can(rbac.ServersManage) {
		out.Connection = &ServerConnection{
			Port: view.Port, Username: view.Username, Access: string(view.Access), Fingerprint: view.Fingerprint, Installable: engineNames(view.System.Offers),
		}
		if one := view.Installation; one != nil {
			out.Connection.Installation = &EngineInstallation{Engine: string(one.Engine), Running: one.Running, StartedAt: one.StartedAt, Problem: one.Problem, Detail: one.Said}
		}
	}
	return out
}

// visible returns the servers that the user of a request has a role on.
func (deps Dependencies) visible(ctx context.Context) (*auth.Principal, []*servers.Server) {
	principal := auth.PrincipalFrom(ctx)
	out := []*servers.Server{}
	for _, server := range deps.Servers.List() {
		if principal.Sees(server.ID) {
			out = append(out, server)
		}
	}
	return principal, out
}

// readable returns the ones of them whose resources the user sees. A token can be
// only for the sandboxes of a server.
func (deps Dependencies) readable(ctx context.Context) (*auth.Principal, []*servers.Server) {
	principal, out := deps.visible(ctx)
	return principal, slices.DeleteFunc(out, func(server *servers.Server) bool { return !principal.On(server.ID).Can(rbac.ResourcesRead) })
}

func checkOf(found servers.Found) ServerCheck {
	out := ServerCheck{
		Fingerprint: found.Fingerprint, System: found.System.System, Engine: string(found.System.Engine), Rootless: found.System.Rootless,
		Docker: string(found.System.Docker), EngineVersion: found.Version, Engines: engineNames(found.System.Engines()), Installable: engineNames(found.System.Offers),
	}
	return out
}

// engineNames returns the names of some engines.
func engineNames(engines []remote.Engine) []string {
	out := make([]string, 0, len(engines))
	for _, engine := range engines {
		out = append(out, string(engine))
	}
	return out
}

// serverTime is how long entering another server can take, and restartTime how
// long one takes to accept that it restarts. The first time, it builds an image.
const (
	serverTime  = time.Minute
	restartTime = 3 * time.Minute
)

func registerServers(reg *spec.Registry, deps Dependencies) {
	manage := string(rbac.ServersManage)

	spec.Handle(reg, spec.Operation{
		ID: "servers.list", Method: http.MethodGet, Path: "/servers", Tag: tagServers, Permission: spec.Authenticated,
		Summary:     "Lists the servers that the user has a role on.",
		Description: "The first one is the server of the panel, and the others come by name. An administrator has all of them.",
	}, func(ctx context.Context, _ *struct{}) ([]Server, error) {
		principal, visible := deps.visible(ctx)
		out := make([]Server, 0, len(visible))
		for _, server := range visible {
			out = append(out, serverOf(server, principal))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.overview", Method: http.MethodGet, Path: "/servers/overview", Tag: tagServers, Permission: spec.Authenticated,
		Summary:     "Returns the state of every server that the user has a role on.",
		Description: "It is the dashboard of all the servers. One that does not answer does not make the others wait for more than a few seconds.",
	}, func(ctx context.Context, _ *struct{}) ([]ServerOverview, error) {
		principal, visible := deps.readable(ctx)
		out := make([]ServerOverview, len(visible))
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var asking sync.WaitGroup
		for i, server := range visible {
			out[i] = ServerOverview{Server: serverOf(server, principal), Host: hostSampleOf(server.Host.Latest())}
			if out[i].Server.State != string(remote.Connected) {
				continue
			}
			asking.Go(func() {
				counts, err := server.Counts(ctx)
				if err == nil {
					out[i].Counts = &ServerCounts{Containers: counts.Containers, Running: counts.Running, Problems: counts.Problems}
				} else if !errors.Is(err, docker.ErrUnavailable) && ctx.Err() == nil && deps.Log != nil {
					deps.Log.WarnContext(ctx, "could not count the containers of a server", "server", server.ID, "error", err)
				}
			})
		}
		asking.Wait()
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.key", Method: http.MethodGet, Path: "/servers/key", Tag: tagServers, Permission: manage,
		Summary: "Returns the public key of the panel for the servers.",
		Description: "The panel enters every server with the same key, and creates it the first time that somebody asks for it. " +
			"Whoever adds a server first writes this line in `~/.ssh/authorized_keys` there. Nothing returns the private half.",
	}, func(ctx context.Context, _ *struct{}) (ServersKey, error) {
		key, err := deps.Servers.Key(ctx)
		return ServersKey{PublicKey: key.Line, CreatedAt: key.CreatedAt}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.renewKey", Method: http.MethodPost, Path: "/servers/key", Tag: tagServers, Permission: manage, Timeout: serverTime,
		Summary: "Creates another key for the servers, in the place of the one of now.",
		Description: "No server is connected until it has the new line. The one of before stays there, and it is good to delete it. " +
			"While something changes on one of them, the answer has the code `server.busy`.",
	}, func(ctx context.Context, in *struct {
		Force bool `query:"force" doc:"Does it also while something changes on the servers. What does not end in a few seconds is left in the middle."`
	}) (ServersKey, error) {
		key, err := deps.Servers.RenewKey(ctx, in.Force)
		deps.audit(ctx, "servers.key_renewed", "force", in.Force, "failed", err != nil)
		return ServersKey{PublicKey: key.Line, CreatedAt: key.CreatedAt}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.check", Method: http.MethodPost, Path: "/servers/check", Tag: tagServers, Permission: manage, Timeout: serverTime, ReadOnly: true,
		Summary: "Tries to enter a server, and says whether it has Docker or Podman.",
		Description: "It changes nothing, in the server or in the panel. When the panel cannot enter, the code says why: " +
			"`server.unreachable`, `server.not_ssh`, `server.refused` when the server does not accept the key, `server.refused_password` when it does not accept the password, or `server.changed` when it has another fingerprint.",
	}, func(ctx context.Context, in *struct{ Body ServerTarget }) (ServerCheck, error) {
		found, err := deps.Servers.Check(ctx, servers.Draft{
			Address: in.Body.Address, Port: in.Body.Port, Username: in.Body.Username, Access: servers.Access(in.Body.Access), Password: in.Body.Password, Of: in.Body.Server,
			Fingerprint: in.Body.Fingerprint, Engine: remote.Engine(in.Body.Engine),
		})
		deps.audit(ctx, "server.check", "address", in.Body.Address, "port", in.Body.Port, "failed", err != nil)
		if err != nil {
			return ServerCheck{}, err
		}
		return checkOf(found), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.create", Method: http.MethodPost, Path: "/servers", Tag: tagServers, Permission: manage, Status: http.StatusCreated, Timeout: serverTime,
		Summary: "Adds a server.",
		Description: "The panel tries it first, as `servers.check`, and only adds one that it can enter. It can have no Docker and no Podman: " +
			"then the panel shows how the server is, and looks again each time that it connects. Only the administrators see it, until they give somebody a role there.",
	}, func(ctx context.Context, in *struct{ Body NewServer }) (Server, error) {
		server, err := deps.Servers.Add(ctx, servers.Draft{
			Name: in.Body.Name, Address: in.Body.Address, Port: in.Body.Port, Username: in.Body.Username, Tags: in.Body.Tags,
			Access: servers.Access(in.Body.Access), Password: in.Body.Password, Fingerprint: in.Body.Fingerprint, Engine: remote.Engine(in.Body.Engine),
		})
		deps.audit(ctx, "server.create", "name", in.Body.Name, "address", in.Body.Address, "access", in.Body.Access, "engine", in.Body.Engine, "failed", err != nil)
		if err != nil {
			return Server{}, err
		}
		// It is connected in a moment: the page shows it like that at once.
		server.Settle(ctx)
		return serverOf(server, auth.PrincipalFrom(ctx)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.get", Method: http.MethodGet, Path: onServer, Tag: tagServers, Permission: string(rbac.ResourcesRead),
		Summary: "Describes a server.",
	}, func(ctx context.Context, _ *struct{}) (Server, error) {
		return serverOf(on(ctx), auth.PrincipalFrom(ctx)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.update", Method: http.MethodPatch, Path: onServer, Tag: tagServers, Permission: manage, Timeout: serverTime,
		Summary: "Changes a server.",
		Description: "For another address, port, user or engine, the panel tries it first. It has to be the same server: " +
			"one with another fingerprint has the code `server.changed`, until the request says that it is the right one. " +
			"While something changes on the server, the answer has the code `server.busy`.",
	}, func(ctx context.Context, in *struct{ Body ServerUpdate }) (Server, error) {
		server, err := deps.Servers.Update(ctx, on(ctx).ID, servers.Change{
			Name: in.Body.Name, Address: in.Body.Address, Port: in.Body.Port, Username: in.Body.Username, Tags: in.Body.Tags,
			Access: servers.Access(in.Body.Access), Password: in.Body.Password, Fingerprint: in.Body.Fingerprint, Force: in.Body.Force, Engine: remote.Engine(in.Body.Engine),
		})
		deps.audit(ctx, "server.update", "access", in.Body.Access, "engine", in.Body.Engine, "fingerprint", in.Body.Fingerprint, "force", in.Body.Force, "failed", err != nil)
		if err != nil {
			return Server{}, err
		}
		server.Settle(ctx)
		return serverOf(server, auth.PrincipalFrom(ctx)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.fingerprint", Method: http.MethodGet, Path: onServer + "/fingerprint", Tag: tagServers, Permission: manage, Timeout: serverTime,
		Summary:     "Returns the fingerprint that a server has now.",
		Description: "The panel asks for its key, and does not enter it. `servers.update` accepts another one.",
	}, func(ctx context.Context, _ *struct{}) (ServerFingerprint, error) {
		found, err := deps.Servers.FingerprintOf(ctx, on(ctx).ID)
		return ServerFingerprint{Fingerprint: found}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.connect", Method: http.MethodPost, Path: onServer + "/connect", Tag: tagServers, Permission: manage, Timeout: serverTime,
		Summary:     "Tries again to connect to a server, and looks again for its engine.",
		Description: "It answers when it knows how the server is.",
	}, func(ctx context.Context, _ *struct{}) (Server, error) {
		on(ctx).Refresh(ctx)
		return serverOf(on(ctx), auth.PrincipalFrom(ctx)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.installEngine", Method: http.MethodPost, Path: onServer + "/engine", Tag: tagServers, Permission: manage, SessionOnly: true, Status: http.StatusAccepted, Timeout: serverTime,
		Summary: "Installs Docker or Podman on another server that has none.",
		Description: "The panel gives its own script to the root user of the server, through SSH. Docker comes from the script of Docker, and Podman from the packages of the system. " +
			"The user of SSH can use it when it ends. With Docker, that user enters the group `docker`. " +
			"The answer comes when the work starts, and `connection.installation` says how it goes. The script changes nothing on a server with Kubernetes or `containerd`. " +
			"A server with an engine answers with the code `server.has_engine`, and one whose system the panel does not know with `server.no_package`.",
	}, func(ctx context.Context, in *struct{ Body EngineChoice }) (Server, error) {
		err := deps.Servers.InstallEngine(ctx, on(ctx).ID, remote.Engine(in.Body.Engine), cmp.Or(in.Body.Language, "en"))
		deps.audit(ctx, "server.install_engine", "engine", in.Body.Engine, "failed", err != nil)
		if err != nil {
			return Server{}, err
		}
		return serverOf(on(ctx), auth.PrincipalFrom(ctx)), nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.restart", Method: http.MethodPost, Path: onServer + "/restart", Tag: tagServers, Permission: string(rbac.ServersRestart), Timeout: restartTime,
		Summary: "Restarts a whole server, and not only its containers.",
		Description: "It asks the system of the server to stop everything in order and to start again, and answers when the system accepts it. " +
			"The panel stops too when it is on that server. The containers whose restart policy is not to start always stay stopped. " +
			"A server without systemd, or with an engine without root, answers with the code `server.no_restart`. " +
			"When something there asks to wait, as an update of its system, the code is `server.restart_blocked`. " +
			"While the panel changes something on the server, it is `server.busy`.",
	}, func(ctx context.Context, in *struct {
		Force bool `query:"force" doc:"Restarts it also while the panel changes something on it, which is left in the middle."`
	}) (spec.None, error) {
		err := deps.Servers.Restart(ctx, on(ctx).ID, in.Force)
		deps.audit(ctx, "server.restart", "force", in.Force, "failed", err != nil)
		return spec.None{}, dockerError(err, kindContainer)
	})

	spec.Handle(reg, spec.Operation{
		ID: "servers.delete", Method: http.MethodDelete, Path: onServer, Tag: tagServers, Permission: manage, Timeout: serverTime,
		Summary: "Deletes a server from the panel.",
		Description: "Nothing changes on the server: its containers stay, and so does the line of the key of the panel. " +
			"The panel forgets the files of its stacks, the roles that people have there and the registries that are only for it. " +
			"While something changes on the server, the answer has the code `server.busy`.",
	}, func(ctx context.Context, in *struct {
		Force bool `query:"force" doc:"Deletes it also while something changes on it. What does not end in a few seconds is left in the middle."`
	}) (spec.None, error) {
		view, err := deps.Servers.Delete(ctx, on(ctx).ID, in.Force)
		deps.audit(ctx, "server.delete", "name", view.Name, "force", in.Force, "failed", err != nil)
		return spec.None{}, err
	})
}

// engineOf returns the engine of the server that uses a registry. The one of the
// panel tries the ones that every server uses.
func (deps Dependencies) engineOf(server int64) (docker.Engine, error) {
	found, ok := deps.Servers.Get(cmp.Or(server, store.LocalServer))
	if !ok {
		return nil, spec.Invalid("server", "not_allowed", "there is no such server")
	}
	return found.Engine, nil
}
