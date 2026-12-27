// Command opendeploy is the panel: one binary with the API, the interface and
// the database.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Open-Layer/OpenDeploy/internal/api"
	"github.com/Open-Layer/OpenDeploy/internal/config"
	"github.com/Open-Layer/OpenDeploy/internal/server"
	"github.com/Open-Layer/OpenDeploy/internal/store"
	"github.com/Open-Layer/OpenDeploy/internal/version"
	"github.com/Open-Layer/OpenDeploy/internal/webui"
)

const usage = `OpenDeploy manages Docker on a server from a web panel.

Usage:
  opendeploy [command]

Commands:
  serve        Run the panel. It is the default.
  healthcheck  Ask the running panel whether it works. The image uses it.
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

	ui := webui.New()
	if !ui.Built() {
		logger.Warn("this build has no interface: only the API answers")
	}

	srv := server.New(server.Options{
		Config:     cfg,
		Logger:     logger,
		Registry:   api.New(api.Dependencies{Store: db}),
		UI:         ui,
		QuietPaths: []string{api.HealthPath},
	})
	if err := srv.Run(ctx); err != nil {
		logger.Error("the panel stopped", "error", err)
		return 1
	}
	logger.Info("the panel stopped")
	return 0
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
