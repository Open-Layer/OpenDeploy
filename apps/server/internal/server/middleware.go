package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
)

// forwarding is how the panel knows the proxy that the panel itself runs.
type forwarding struct {
	header, secret string
}

// handler puts the address of the client in the place of the one of the proxy.
// Anybody can write another address in a request: only the proxy has the
// secret, which goes no further than this.
func (f forwarding) handler(next http.Handler) http.Handler {
	if f.header == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secrets := r.Header.Values(f.header)
		r.Header.Del(f.header)
		if f.secret != "" && len(secrets) == 1 && subtle.ConstantTimeCompare([]byte(secrets[0]), []byte(f.secret)) == 1 {
			// The proxy adds the client at the end of what it received.
			said := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
			if address, err := netip.ParseAddr(strings.TrimSpace(said[strings.LastIndexByte(said, ',')+1:])); err == nil {
				r.RemoteAddr = netip.AddrPortFrom(address, 0).String()
			}
		}
		next.ServeHTTP(w, r)
	})
}

type requestIDKey struct{}

// RequestID returns the identifier that the server gave to a request. The
// log and the problems carry it, so an error of a user can be found.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// identified gives every request an identifier. It never uses one that the
// client sends, because the log would then contain text chosen by anybody.
func (s *Server) identified(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var random [8]byte
		_, _ = rand.Read(random[:])
		id := hex.EncodeToString(random[:])
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

// recorder remembers the status and the size of an answer for the log.
type recorder struct {
	http.ResponseWriter
	status  int
	bytes   int64
	started bool
}

func (rec *recorder) WriteHeader(status int) {
	if !rec.started {
		rec.status, rec.started = status, true
	}
	rec.ResponseWriter.WriteHeader(status)
}

func (rec *recorder) Write(content []byte) (int, error) {
	rec.started = true
	n, err := rec.ResponseWriter.Write(content)
	rec.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the real connection.
func (rec *recorder) Unwrap() http.ResponseWriter { return rec.ResponseWriter }

// Flush and Hijack exist for the code that asks for them directly instead of
// using http.ResponseController.
func (rec *recorder) Flush() { _ = http.NewResponseController(rec.ResponseWriter).Flush() }

func (rec *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	rec.started = true
	return http.NewResponseController(rec.ResponseWriter).Hijack()
}

// logged writes one line per request and turns a panic into an error answer.
// The line has the path without the query, and nothing of the headers or the
// body, so it cannot contain a secret.
func (s *Server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}

		defer func() {
			if recovered := recover(); recovered != nil {
				if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(recovered)
				}
				s.log.Error("panic while answering a request",
					"panic", recovered,
					"stack", string(debug.Stack()),
					"request_id", RequestID(r.Context()))
				if !rec.started {
					s.registry.WriteError(rec, r, spec.NewError(http.StatusInternalServerError, "internal", "the server could not complete the request"))
				} else {
					rec.status = http.StatusInternalServerError
				}
			}

			level := slog.LevelInfo
			if rec.status < http.StatusBadRequest && slices.Contains(s.quietPaths, r.URL.Path) {
				level = slog.LevelDebug
			}
			s.log.Log(r.Context(), level, "request",
				"method", r.Method,
				"path", s.shown(r.URL.Path),
				"status", rec.status,
				"bytes", rec.bytes,
				"ms", time.Since(start).Milliseconds(),
				"remote", remoteIP(r),
				"request_id", RequestID(r.Context()))
		}()

		next.ServeHTTP(rec, r)
	})
}

// shown is a path as the log has it.
func (s *Server) shown(path string) string {
	for _, prefix := range s.secret {
		if strings.HasPrefix(path, prefix) {
			return prefix + "…"
		}
	}
	return path
}

// remoteIP is the address of the other end of the connection. The server
// does not read the headers that proxies add, because anybody can send them.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// contentSecurityPolicy only lets the page load its own files and talk to
// its own server. The interface has no inline scripts or styles.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// secured adds the headers that protect the browser of the user.
//
// Strict-Transport-Security is not one of them, on purpose. A browser applies
// it to every port of the server, so the applications that the server publishes
// over plain HTTP would stop working for whoever opened the panel. The panel
// itself has no plain HTTP to protect: it only serves HTTPS.
func (s *Server) secured(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", contentSecurityPolicy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cross-Origin-Opener-Policy", "same-origin")
		header.Set("Cross-Origin-Resource-Policy", "same-origin")
		header.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
		next.ServeHTTP(w, r)
	})
}
