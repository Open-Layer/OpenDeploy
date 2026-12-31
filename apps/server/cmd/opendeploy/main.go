// Command opendeploy is the panel: one binary with the API, the interface and
// the database.
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/audit"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/backups"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/catalog"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/config"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/git"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/hostinfo"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/mcp"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/monitor"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/notify"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/proxy"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/registries"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/repositories"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/sandboxes"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/server"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/servers"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/stacks"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/updates"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/upgrade"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/uploads"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/version"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/webui"
)

const usage = `OpenDeploy manages Docker on a server from a web panel.

Usage:
  opendeploy [command]

Commands:
  serve        Run the panel. It is the default.
  healthcheck  Ask the running panel whether it works. The image uses it.
  admin reset-password EMAIL
               Give a user a new random password, end its sessions and enable
               it. It prints the password once. Use it when nobody can log in.
  version      Print the version.
  help         Print this text.

The panel reads its configuration from these environment variables:
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Environ(), os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args, environ []string, stdout, stderr io.Writer) int {
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "serve":
		return serve(ctx, environ, stdout, stderr)
	case "healthcheck":
		return healthcheck(ctx, environ, stderr)
	case "admin":
		return admin(ctx, args[1:], environ, stdout, stderr)
	case "version", "--version":
		_, _ = fmt.Fprintln(stdout, version.Version)
		return 0
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usage, "  ", strings.Join(config.Variables(), "\n  "), "\n")
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "opendeploy: unknown command %q\n\n%s  %s\n", command, usage, strings.Join(config.Variables(), "\n  "))
		return 2
	}
}

func serve(ctx context.Context, environ []string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(environ)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "opendeploy:", err)
		return 2
	}

	var handler slog.Handler
	if cfg.LogFormat == "text" {
		handler = slog.NewTextHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel})
	} else {
		handler = slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel})
	}
	logger := slog.New(handler)
	logger.Info("starting OpenDeploy", append([]any{"version", version.Version}, cfg.Describe()...)...)

	db, err := store.Open(ctx, cfg.DataDir, logger)
	if err != nil {
		logger.Error("could not open the database", "error", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	box, created, err := secrets.Load(cfg.DataDir)
	if err != nil {
		logger.Error("could not prepare the key of the panel", "error", err)
		return 1
	}
	access := auth.New(auth.Options{Store: db, Logger: logger, Box: box, CookieName: api.SessionCookie})
	if required, err := access.SetupRequired(ctx); err != nil {
		logger.Error("could not read the users", "error", err)
		return 1
	} else if required {
		logger.Warn("the panel has no users yet: whoever opens it first creates the administrator. It is possible during this time, and starting the panel again opens it for the same one", "time", auth.SetupWindow.String())
	}
	go access.KeepClean(ctx)
	recorder := audit.New(db, logger, func(r *http.Request) string { return auth.ClientOf(r).Remote })
	go recorder.KeepClean(ctx)

	if created {
		// It is normal on the first start. After restoring the database
		// without its key, the credentials have to be written again.
		lost, err := db.CountRegistrySecrets(ctx)
		if err != nil {
			logger.Error("could not read the registries", "error", err)
			return 1
		}
		tokens, err := db.CountGitSecrets(ctx)
		if err != nil {
			logger.Error("could not read the accounts of Git", "error", err)
			return 1
		}
		keys, err := db.CountCertificates(ctx)
		if err != nil {
			logger.Error("could not read the certificates", "error", err)
			return 1
		}
		places, err := db.CountBackupSecrets(ctx)
		if err != nil {
			logger.Error("could not read the places of the backups", "error", err)
			return 1
		}
		channels, err := db.CountChannelSecrets(ctx)
		if err != nil {
			logger.Error("could not read the ways to notify", "error", err)
			return 1
		}
		entered, err := db.CountServerSecrets(ctx)
		if err != nil {
			logger.Error("could not read the servers", "error", err)
			return 1
		}
		if lost > 0 || tokens > 0 || keys > 0 || places > 0 || channels > 0 || entered > 0 {
			logger.Warn("the key of the panel was not there, and a new one cannot read the stored credentials: write them again", "registries", lost, "git_accounts", tokens, "certificates", keys, "backup_places", places, "notification_channels", channels, "servers", entered)
		}
		factors, err := db.CountSecondFactors(ctx)
		if err != nil {
			logger.Error("could not read the second factors", "error", err)
			return 1
		}
		if factors > 0 {
			logger.Warn("the key of the panel was not there, and a new one cannot check the codes of the users: they enter with a code to recover the access, or after `opendeploy admin reset-password`", "users", factors)
		}
	}

	self := docker.SelfID()
	if self != "" {
		logger.Info("the panel runs in a container, and it does not change that one", "container", self)
	}
	userAgent := "opendeploy/" + version.Version
	client, err := docker.New(cfg.DockerHost, userAgent, self)
	if err != nil {
		logger.Error("could not prepare the connection to Docker", "error", err)
		return 1
	}
	engine := docker.Shared(client, logger)
	defer func() { _ = engine.Close() }()
	// The panel starts also when Docker does not answer. The engine writes
	// that to the log, every page that needs Docker says it, and all of it
	// works when Docker is back.
	_ = engine.Ping(ctx)

	images := registries.NewService(db, box)
	code := repositories.NewService(db, box, git.NewClient(nil))
	builds := filepath.Join(cfg.DataDir, "builds")
	if err := stacks.CleanCode(builds); err != nil {
		logger.Warn("the code of a build that did not end stays in the disk", "error", err)
	}
	uploadsFolder := filepath.Join(cfg.DataDir, "code")
	uploaded, err := uploads.New(uploadsFolder)
	if err != nil {
		logger.Warn("code that nobody finished to upload stays in the disk", "error", err)
	}
	key, err := box.Derive("labels of the stacks")
	if err != nil {
		logger.Error("could not prepare the key of the panel", "error", err)
		return 1
	}
	templates, err := catalog.New(ctx, db)
	if err != nil {
		logger.Error("could not read the catalog", "error", err)
		return 1
	}
	// One sample every two seconds, and five minutes of them for the charts.
	host := hostinfo.NewSampler(hostinfo.NewReader(cfg.DataDir), 2*time.Second, 150)
	go host.Run(ctx)

	places := backups.NewPlaces(db, box)
	copied := &backups.PanelFiles{Folder: cfg.DataDir, Files: map[string]string{secrets.KeyFile: filepath.Join(cfg.DataDir, secrets.KeyFile)}}
	maps.Copy(copied.Files, server.Files(cfg))
	copied.Folders = map[string]string{"code": uploadsFolder}
	if err := backups.CleanPanel(copied.Folder); err != nil {
		logger.Warn("a copy of the panel that did not end stays in the disk", "error", err)
	}

	inside, err := panelAccess(cfg, box)
	if err != nil {
		// The panel works, and it cannot have a domain of its proxy.
		logger.Warn("the proxy cannot enter the panel", "error", err)
	}
	machines, err := servers.New(ctx, servers.Options{
		Store: db, Box: box, Registries: images, Repositories: code, Builds: builds, Uploads: uploaded, Log: logger, Engine: engine, Host: host, StackKey: key, Explain: api.ExplainStack,
		ExplainProxy: api.ExplainProxy, Panel: inside, Places: places, PanelFiles: copied, ExplainBackup: api.ExplainBackup,
		Open: func(door docker.Door) (docker.Engine, error) { return docker.NewRemote(door, userAgent, self) },
		// The image of the panel has it. A panel of who develops it does not.
		Installer: func() ([]byte, error) { return os.ReadFile("/install.sh") },
	})
	if err != nil {
		logger.Error("could not prepare the servers", "error", err)
		return 1
	}
	// Docker gives a container ten seconds to stop. A deployment that is
	// running needs less to go back.
	defer machines.Wait(8 * time.Second)

	// What the panel visits is never the panel.
	network := &outside.Network{Port: portOf(cfg.Listen)}
	notices := notify.New(notify.Options{Store: db, Box: box, Log: logger, Network: network, UserAgent: userAgent})
	newer := updates.New(updates.Options{Store: db, Registries: images, Log: logger, Machines: updates.Machines(machines)})
	watch := monitor.New(monitor.Options{
		Store: db, Log: logger, Machines: monitor.Machines(machines), Network: network, Notify: notices.Notify, UserAgent: userAgent,
		Old: func(ctx context.Context, m monitor.Machine) ([]string, error) {
			if engine, ok := m.Engine.(updates.Engine); ok {
				return newer.Old(ctx, m.ID, engine)
			}
			return nil, nil
		},
	})
	versions := upgrade.New(upgrade.Options{
		Store: db, Engine: engine, Registries: images, Servers: machines, Image: servers.HostImage, Log: logger, Version: version.Version, Latest: upgrade.Ask(network, userAgent),
	})
	tries := sandboxes.New(images)
	background, stopBackground := context.WithCancel(ctx)
	var working sync.WaitGroup
	working.Go(func() { notices.Run(background) })
	working.Go(func() { watch.Run(background) })
	working.Go(func() { newer.Run(background) })
	working.Go(func() { versions.Run(background) })
	working.Go(func() {
		tries.CloseOld(background, logger, func() (out []sandboxes.Machine) {
			for _, one := range machines.Ready() {
				out = append(out, sandboxes.Machine{ID: one.ID, Engine: one.Engine})
			}
			return out
		})
	})
	defer func() {
		stopBackground()
		working.Wait()
	}()

	ui := webui.New()
	if !ui.Built() {
		logger.Warn("this build has no interface: only the API answers")
	}

	registry := api.New(api.Dependencies{Store: db, Auth: access, Servers: machines, Registries: images, Repositories: code, Places: places, Monitor: watch, Notify: notices, Catalog: templates, Projects: db, Updates: newer, Upgrade: versions, Sandboxes: tries, Log: logger, Audit: recorder})
	srv := server.New(server.Options{
		Config:     cfg,
		Logger:     logger,
		Registry:   registry,
		Agents:     mcp.New(mcp.Options{Registry: registry, Version: version.Version, Log: logger}),
		AgentsPath: mcp.Path,
		UI:         ui,
		QuietPaths: []string{api.HealthPath}, SecretPaths: []string{api.HooksPath},

		ProxyHeader: proxy.Header, ProxySecret: secretOf(inside),
	})
	if err := srv.Run(ctx); err != nil {
		logger.Error("the panel stopped", "error", err)
		return 1
	}
	logger.Info("the panel stopped")
	return 0
}

// admin runs the commands for who has access to the server and not to the
// panel. They work on the database directly, also while the panel runs.
func admin(ctx context.Context, args, environ []string, stdout, stderr io.Writer) int {
	if len(args) != 2 || args[0] != "reset-password" {
		_, _ = fmt.Fprintln(stderr, "usage: opendeploy admin reset-password EMAIL")
		return 2
	}
	cfg, err := config.Load(environ)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "opendeploy:", err)
		return 2
	}
	// The log of this command goes to the error output, so the standard
	// output only has the password.
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	db, err := store.Open(ctx, cfg.DataDir, logger)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "opendeploy:", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	// It does not need the key of the panel, because it reads no secret.
	access := auth.New(auth.Options{Store: db, Logger: logger, CookieName: api.SessionCookie})
	password, second, err := access.RecoverAccess(ctx, args[1])
	if errors.Is(err, store.ErrNotFound) {
		_, _ = fmt.Fprintf(stderr, "opendeploy: there is no user %q\n", args[1])
		return 1
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "opendeploy:", err)
		return 1
	}
	audit.New(db, logger, nil).Write(ctx, store.AuditEntry{
		Action: audit.ActionRecover, Outcome: store.AuditDone, Known: true, Facts: []store.AuditFact{{Name: "user", Value: strings.ToLower(strings.TrimSpace(args[1]))}},
	})
	if second {
		_, _ = fmt.Fprintln(stderr, "opendeploy: the second factor of the user is off now: turn it on again in the settings")
	}
	_, _ = fmt.Fprintln(stdout, password)
	return 0
}

// panelAccess is how the proxy of this server enters the panel, or nil when it
// cannot.
func panelAccess(cfg config.Config, box *secrets.Box) (*proxy.PanelAccess, error) {
	_, text, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(text)
	if err != nil {
		return nil, err
	}
	secret, err := box.Derive("header of the proxy")
	if err != nil {
		return nil, err
	}
	certificate, name, err := server.Shown(cfg)
	if err != nil {
		return nil, err
	}
	return &proxy.PanelAccess{Port: port, Secret: hex.EncodeToString(secret), Certificate: certificate, Name: name}, nil
}

// portOf is the port where the panel listens, or zero.
func portOf(listen string) uint16 {
	_, text, _ := net.SplitHostPort(listen)
	port, _ := strconv.ParseUint(text, 10, 16)
	return uint16(port)
}

func secretOf(access *proxy.PanelAccess) string {
	if access == nil {
		return ""
	}
	return access.Secret
}

func healthcheck(ctx context.Context, environ []string, stderr io.Writer) int {
	cfg, err := config.Load(environ)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "opendeploy:", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := server.Probe(ctx, cfg, api.HealthPath); err != nil {
		_, _ = fmt.Fprintln(stderr, "opendeploy: unhealthy:", err)
		return 1
	}
	return 0
}
