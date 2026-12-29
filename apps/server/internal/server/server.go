// Package server serves the panel: HTTPS, the headers and checks that protect
// every request, the API and the embedded interface.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/config"
)

// Options is what a server needs.
type Options struct {
	Config config.Config
	Logger *slog.Logger
	// Registry is the API.
	Registry *spec.Registry
	// Agents answers the agents of artificial intelligence at AgentsPath. It is
	// optional.
	Agents     http.Handler
	AgentsPath string
	// UI serves everything that is not the API.
	UI http.Handler
	// QuietPaths are the paths whose successful requests only reach the log
	// at the debug level, as the health check that runs twice a minute.
	QuietPaths []string
	// SecretPaths are the paths whose last part is a secret, so the log does not
	// have it. Each one ends with a slash.
	SecretPaths []string
	// ProxyHeader is where the proxy of the panel says that it is the proxy,
	// with ProxySecret. Then the panel believes the address of the client that
	// it says.
	ProxyHeader string
	ProxySecret string
}

// Server is the HTTP server of the panel.
type Server struct {
	cfg        config.Config
	log        *slog.Logger
	registry   *spec.Registry
	quietPaths []string
	secret     []string
	proxy      forwarding
	handler    http.Handler

	ready sync.Once
	bound chan struct{}
	addr  net.Addr
}

// New prepares a server. It connects the registry to the log and to the
// identifiers of the requests.
func New(opts Options) *Server {
	s := &Server{
		cfg:        opts.Config,
		log:        opts.Logger,
		registry:   opts.Registry,
		quietPaths: opts.QuietPaths,
		secret:     opts.SecretPaths,
		proxy:      forwarding{header: opts.ProxyHeader, secret: opts.ProxySecret},
		bound:      make(chan struct{}),
	}
	s.registry.RequestID = RequestID
	s.registry.Report = func(r *http.Request, op *spec.Operation, err error) {
		operation := ""
		if op != nil {
			operation = op.ID
		}
		s.log.Error("request failed", "error", err, "operation", operation, "request_id", RequestID(r.Context()))
	}

	// A browser sends the cookie of the session with every request to the
	// panel, also with the ones that another site starts. This refuses the
	// requests that change something and come from another origin.
	crossOrigin := http.NewCrossOriginProtection()
	crossOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.registry.WriteError(w, r, spec.Forbidden("request.cross_origin", "the panel does not accept requests that other sites start"))
	}))

	mux := http.NewServeMux()
	mux.Handle("/api/", crossOrigin.Handler(s.registry.Handler()))
	if opts.Agents != nil {
		mux.Handle(opts.AgentsPath, crossOrigin.Handler(opts.Agents))
	}
	// Programs look here for what the panel does not have, as another way to log
	// in, and would take the page of the interface for the answer.
	mux.HandleFunc("/.well-known/", func(w http.ResponseWriter, r *http.Request) {
		s.registry.WriteError(w, r, spec.NotFound("request.not_found", "the panel has nothing here"))
	})
	mux.Handle("/", opts.UI)
	s.handler = s.proxy.handler(s.identified(s.logged(s.secured(mux))))
	return s
}

// Handler returns the handler of the server, with all its checks.
func (s *Server) Handler() http.Handler { return s.handler }

// Addr waits until the server listens and returns its address. It returns
// nil when the context ends first.
func (s *Server) Addr(ctx context.Context) net.Addr {
	select {
	case <-s.bound:
		return s.addr
	case <-ctx.Done():
		return nil
	}
}

// Run serves until the context ends, and then lets the requests in progress
// finish.
func (s *Server) Run(ctx context.Context) error {
	var certificate *tls.Certificate
	if s.cfg.TLS != config.TLSOff {
		loaded, created, err := loadCertificate(s.cfg, time.Now())
		if err != nil {
			return fmt.Errorf("server: %w", err)
		}
		if created {
			certPath, _ := certificatePaths(s.cfg)
			s.log.Info("created a self-signed certificate; browsers warn about it until a trusted one is installed", "file", certPath)
		}
		certificate = &loaded
	} else if !s.cfg.Loopback() {
		s.log.Warn("serving plain HTTP on an address that is not local: use it only behind a proxy that terminates TLS")
	}

	listener, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return fmt.Errorf("server: listen on %s: %w", s.cfg.Listen, err)
	}

	// The streams watch this context, so they end when the server stops.
	base, stopRequests := context.WithCancel(context.Background())
	defer stopRequests()
	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		BaseContext:       func(net.Listener) context.Context { return base },
		// The errors of the connections are mostly scanners that do not
		// speak TLS. They only matter when debugging.
		ErrorLog: slog.NewLogLogger(s.log.Handler(), slog.LevelDebug),
	}
	if certificate != nil {
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*certificate}}
	}

	failed := make(chan error, 1)
	go func() {
		if certificate != nil {
			failed <- srv.ServeTLS(listener, "", "")
		} else {
			failed <- srv.Serve(listener)
		}
	}()
	s.addr = listener.Addr()
	s.ready.Do(func() { close(s.bound) })
	s.log.Info("the panel is listening", "address", listener.Addr().String(), "tls", s.cfg.TLS)

	select {
	case err := <-failed:
		return fmt.Errorf("server: %w", err)
	case <-ctx.Done():
	}

	s.log.Info("the panel is stopping")
	stopRequests()
	limit, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(limit); err != nil {
		_ = srv.Close()
	}
	if err := <-failed; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server: %w", err)
	}
	return nil
}

// Probe asks a running panel whether it works, through the address that it
// listens on. The health check of the image uses it. With HTTPS it only
// accepts the certificate of the panel.
func Probe(ctx context.Context, cfg config.Config, path string) error {
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}

	transport := &http.Transport{}
	scheme := "http"
	if cfg.TLS != config.TLSOff {
		scheme = "https"
		certPath, _ := certificatePaths(cfg)
		transport.TLSClientConfig, err = pinned(certPath)
		if err != nil {
			return err
		}
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+net.JoinHostPort(host, port)+path, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the panel answered %s", response.Status)
	}
	return nil
}
