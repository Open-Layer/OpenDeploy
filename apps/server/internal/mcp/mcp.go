// Package mcp lets the agents of artificial intelligence use the panel, with the
// Model Context Protocol. It only uses the standard library.
//
// It is another way to call the API, and never another way in: each tool runs
// operations of the API with the access token of the request, so the permissions,
// the checks and the audit log are the same ones. See
// docs/adr/0023-agents.md.
package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
)

// Path is where the agents connect.
const Path = "/mcp"

// The versions of the protocol. The first one has no session: each request says
// everything about itself. The others start with the method initialize, and work
// here without a session too.
const modern = "2026-07-28"

var (
	legacy    = []string{"2025-11-25", "2025-06-18"}
	supported = append([]string{modern}, legacy...)
)

const (
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServer       = "io.modelcontextprotocol/serverInfo"
)

// The codes of the errors of JSON-RPC, and the ones that the protocol adds.
const (
	codeParse          = -32700
	codeInvalid        = -32600
	codeNoMethod       = -32601
	codeParams         = -32602
	codeInternal       = -32603
	codeHeaderMismatch = -32020
	codeNoVersion      = -32022
)

// maxMessage is how large a message can be: the largest body of the API, and what
// goes around it.
const maxMessage = 1<<20 + 64<<10

// fresh is how long an agent can keep the list of tools, in milliseconds. What a
// user can do changes.
const fresh = 60_000

// Options is what a Server needs.
type Options struct {
	// Registry is the API.
	Registry *spec.Registry
	// Version is the one of the panel.
	Version string
	Log     *slog.Logger
}

// Server answers the agents.
type Server struct {
	registry *spec.Registry
	api      http.Handler
	version  string
	log      *slog.Logger
	tools    []*tool
	times    times
}

// New returns the server of the agents of a panel. It panics when a tool uses an
// operation that the API does not have, because that is a mistake of the program.
func New(options Options) *Server {
	s := &Server{registry: options.Registry, api: options.Registry.Handler(), version: options.Version, log: options.Log, times: usual}
	s.tools = prepare(options.Registry, catalog())
	return s
}

// message is a message of JSON-RPC.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// failure is an error of the protocol. What a tool could not do is not one: it is
// a result, so the agent reads it and tries something else.
type failure struct {
	status  int
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func fail(status, code int, text string) *failure {
	return &failure{status: status, Code: code, Message: text}
}

// answer writes the answer of a request. Without an identifier it is about a
// message that nobody could read.
func answer(w http.ResponseWriter, status int, id json.RawMessage, result any, failed *failure) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(encode(id, result, failed))
}

func encode(id json.RawMessage, result any, failed *failure) []byte {
	out := struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id,omitempty"`
		Result  any             `json:"result,omitempty"`
		Error   *failure        `json:"error,omitempty"`
	}{JSONRPC: "2.0", ID: id, Result: result, Error: failed}
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(out); err != nil {
		return []byte(`{"jsonrpc":"2.0","error":{"code":-32603,"message":"the panel could not write the answer"}}`)
	}
	return bytes.TrimSpace(text.Bytes())
}

// ServeHTTP answers one message.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		// There is nothing to listen to, and no session to end.
		w.Header().Set("Allow", http.MethodPost)
		s.registry.WriteError(w, r, spec.NewError(http.StatusMethodNotAllowed, "request.method_not_allowed", "this path only accepts messages of the Model Context Protocol, with POST"))
		return
	}
	if scheme, text, _ := strings.Cut(r.Header.Get("Authorization"), " "); !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(text) == "" {
		s.refuse(w, r, spec.Unauthorized("auth.token_required", "send an access token of the panel, in the header Authorization: Bearer"))
		return
	}
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		s.registry.WriteError(w, r, spec.NewError(http.StatusUnsupportedMediaType, "request.unsupported_media_type", "the body must be application/json"))
		return
	}
	can, err := s.permissions(r)
	if err != nil {
		s.refuse(w, r, err)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessage))
	if err != nil {
		if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
			answer(w, http.StatusRequestEntityTooLarge, nil, nil, fail(0, codeInvalid, "the message is too large"))
			return
		}
		answer(w, http.StatusBadRequest, nil, nil, fail(0, codeParse, "the message did not arrive complete"))
		return
	}
	var in message
	if err := json.Unmarshal(body, &in); err != nil {
		answer(w, http.StatusBadRequest, nil, nil, fail(0, codeParse, "the body is not one message of JSON-RPC"))
		return
	}
	if in.JSONRPC != "2.0" || !validID(in.ID) {
		answer(w, http.StatusBadRequest, nil, nil, fail(0, codeInvalid, "the body is not a message of JSON-RPC 2.0"))
		return
	}
	if in.ID == nil || in.Method == "" {
		// A notice, or the answer to a question that the panel never asks.
		w.WriteHeader(http.StatusAccepted)
		return
	}

	now, failed := era(r, in)
	if failed != nil {
		answer(w, failed.status, in.ID, nil, failed)
		return
	}
	switch in.Method {
	case "tools/call":
		s.call(w, r, in, now)
		return
	case "tools/list":
		result := map[string]any{"tools": s.list(can)}
		if now {
			result["resultType"], result["ttlMs"], result["cacheScope"] = "complete", fresh, "private"
		}
		answer(w, http.StatusOK, in.ID, result, nil)
		return
	}
	switch {
	case now && in.Method == "server/discover":
		answer(w, http.StatusOK, in.ID, map[string]any{
			"resultType": "complete", "supportedVersions": supported, "capabilities": capabilities, "instructions": instructions,
			"ttlMs": fresh, "cacheScope": "private", "_meta": map[string]any{metaServer: s.info()},
		}, nil)
	case now:
		answer(w, http.StatusNotFound, in.ID, nil, fail(0, codeNoMethod, "the panel does not have this method"))
	case in.Method == "initialize":
		var params struct {
			Version string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(in.Params, &params)
		if !slices.Contains(legacy, params.Version) {
			params.Version = legacy[0]
		}
		answer(w, http.StatusOK, in.ID, map[string]any{
			"protocolVersion": params.Version, "capabilities": capabilities, "serverInfo": s.info(), "instructions": instructions,
		}, nil)
	case in.Method == "ping":
		answer(w, http.StatusOK, in.ID, map[string]any{}, nil)
	default:
		answer(w, http.StatusOK, in.ID, nil, fail(0, codeNoMethod, "the panel does not have this method"))
	}
}

var capabilities = map[string]any{"tools": map[string]any{}}

func (s *Server) info() map[string]any {
	return map[string]any{"name": "opendeploy", "title": "OpenDeploy", "version": s.version}
}

// refuse answers who does not enter.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request, err error) {
	if refused := new(spec.Error); errors.As(err, &refused) && refused.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="OpenDeploy"`)
	}
	s.registry.WriteError(w, r, err)
}

// validID says whether the identifier of a message is a text or a number. A
// notice has none.
func validID(id json.RawMessage) bool {
	if id == nil {
		return true
	}
	var value any
	if json.Unmarshal(id, &value) != nil {
		return false
	}
	switch value.(type) {
	case string, float64:
		return true
	}
	return false
}

// era says whether a request is of the version without sessions, and checks what
// that one asks for. Whatever stands between the two ends reads the headers, so
// they have to say the same as the message.
func era(r *http.Request, in message) (now bool, failed *failure) {
	var params struct {
		Name string                     `json:"name"`
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(in.Params, &params)
	var version string
	_ = json.Unmarshal(params.Meta[metaVersion], &version)
	header := r.Header.Get("MCP-Protocol-Version")

	if version == "" {
		switch {
		case header == modern:
			return true, fail(http.StatusBadRequest, codeParams, "the message needs "+metaVersion+" in its _meta")
		case in.Method != "initialize" && header != "" && !slices.Contains(legacy, header):
			return true, noVersion(header)
		}
		return false, nil
	}
	if header != version {
		return true, fail(http.StatusBadRequest, codeHeaderMismatch, "the header MCP-Protocol-Version does not say the version of the message")
	}
	if version != modern {
		return true, noVersion(version)
	}
	if r.Header.Get("Mcp-Method") != in.Method {
		return true, fail(http.StatusBadRequest, codeHeaderMismatch, "the header Mcp-Method does not say the method of the message")
	}
	if name, ok := headerValue(r.Header.Get("Mcp-Name")); in.Method == "tools/call" && (!ok || name != params.Name) {
		return true, fail(http.StatusBadRequest, codeHeaderMismatch, "the header Mcp-Name does not say the tool of the message")
	}
	var able map[string]json.RawMessage
	if json.Unmarshal(params.Meta[metaCapabilities], &able) != nil || able == nil {
		return true, fail(http.StatusBadRequest, codeParams, "the message needs "+metaCapabilities+" in its _meta")
	}
	return true, nil
}

func noVersion(asked string) *failure {
	out := fail(http.StatusBadRequest, codeNoVersion, "Unsupported protocol version")
	out.Data = map[string]any{"supported": supported, "requested": asked}
	return out
}

// headerValue reads a value that a header has as it is, or in base64.
func headerValue(text string) (string, bool) {
	inner, encoded := strings.CutPrefix(text, "=?base64?")
	if !encoded || !strings.HasSuffix(inner, "?=") {
		return text, true
	}
	value, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(inner, "?="))
	return string(value), err == nil
}
