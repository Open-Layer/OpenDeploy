package mcp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
)

type thing struct {
	Name  string   `json:"name" minLength:"1"`
	Tags  []string `json:"tags,omitempty"`
	Count int      `json:"count,omitempty" maximum:"5" example:"3"`
}

type tick struct {
	Text string `json:"text"`
}

// newServer returns the server of an API with a few operations, which does not
// wait long.
func newServer(t *testing.T, servers int) *Server {
	t.Helper()
	reg := spec.NewRegistry(spec.Info{Title: "Test", Version: "1"}, "/api/v1")
	reg.Authorizer = func(r *http.Request, op *spec.Operation) (context.Context, error) {
		if r.Header.Get("Cookie") != "" {
			t.Error("a request of an agent has the cookie")
		}
		switch r.Header.Get("Authorization") {
		case "Bearer good":
			return r.Context(), nil
		case "Bearer eyes":
			if op.Permission != spec.Authenticated && op.Permission != "read" {
				return nil, spec.Forbidden("auth.forbidden", "your role cannot do this")
			}
			return r.Context(), nil
		}
		return nil, spec.Unauthorized("auth.token_invalid", "the token does not exist, or it ended")
	}
	spec.DeclareParam[int64](reg, "server", "The server.")
	type session struct {
		Permissions []string `json:"permissions"`
	}
	type server struct {
		ID int64 `json:"id"`
	}
	type empty struct{}
	spec.Handle(reg, spec.Operation{ID: "auth.session", Method: "GET", Path: "/auth/session", Tag: "T", Summary: "S", Permission: spec.Authenticated}, func(ctx context.Context, _ *empty) (session, error) {
		if spec.Request(ctx).Header.Get("Authorization") == "Bearer eyes" {
			return session{Permissions: []string{"read"}}, nil
		}
		return session{Permissions: []string{"read", "write"}}, nil
	})
	spec.Handle(reg, spec.Operation{ID: "servers.list", Method: "GET", Path: "/servers", Tag: "T", Summary: "S", Permission: spec.Authenticated}, func(context.Context, *empty) ([]server, error) {
		out := []server{}
		for i := range servers {
			out = append(out, server{ID: int64(i + 7)})
		}
		return out, nil
	})
	spec.Handle(reg, spec.Operation{ID: "things.put", Method: "PUT", Path: "/servers/{server}/things/{id}", Tag: "T", Summary: "S", Permission: "write"}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Dry  bool   `query:"dry"`
		Body thing
	}) (map[string]any, error) {
		return map[string]any{"server": spec.Request(ctx).PathValue("server"), "id": in.ID, "dry": in.Dry, "body": in.Body}, nil
	})
	spec.Handle(reg, spec.Operation{ID: "things.slow", Method: "GET", Path: "/slow", Tag: "T", Summary: "S", Permission: "read", Timeout: time.Minute}, func(ctx context.Context, _ *empty) (string, error) {
		select {
		case <-ctx.Done():
		case <-time.After(150 * time.Millisecond):
		}
		return "late", nil
	})
	spec.Handle(reg, spec.Operation{ID: "things.break", Method: "GET", Path: "/break", Tag: "T", Summary: "S", Permission: "read"}, func(context.Context, *empty) (string, error) {
		panic("a mistake")
	})
	spec.Handle(reg, spec.Operation{ID: "things.long", Method: "GET", Path: "/long", Tag: "T", Summary: "S", Permission: "read"}, func(context.Context, *empty) (string, error) {
		return strings.Repeat("ñ", maxText), nil
	})
	for _, action := range []string{"start", "stop"} {
		spec.Handle(reg, spec.Operation{ID: "things." + action, Method: "POST", Path: "/things/{id}/" + action, Tag: "T", Summary: "S", Permission: "write"}, func(_ context.Context, in *struct {
			ID string `path:"id"`
		}) (spec.None, error) {
			if in.ID == "gone" {
				return spec.None{}, spec.NotFound("thing.not_found", "there is no such thing")
			}
			return spec.None{}, nil
		})
	}
	spec.Handle(reg, spec.Operation{ID: "things.paint", Method: "POST", Path: "/paint", Tag: "T", Summary: "S", Permission: "write"}, func(_ context.Context, in *struct {
		Body struct {
			Color string `json:"color" enum:"red,green,blue" doc:"Blue is for the panel."`
		}
	}) (string, error) {
		return in.Body.Color, nil
	})
	// A stream that says three things and goes on, ends, or fails.
	spec.Stream(reg, spec.Operation{ID: "things.follow", Method: "GET", Path: "/follow", Tag: "T", Summary: "S", Permission: "read"}, func(ctx context.Context, in *struct {
		How string `query:"how"`
	}) (spec.Run[tick], error) {
		if in.How == "missing" {
			return nil, spec.NotFound("thing.not_found", "there is no such thing")
		}
		return func(send func(tick) error) error {
			if in.How == "silent" {
				<-ctx.Done()
				return ctx.Err()
			}
			for _, text := range []string{"one\n", "two\n\n", "three\n"} {
				if err := send(tick{Text: text}); err != nil {
					return err
				}
			}
			switch in.How {
			case "ends":
				return nil
			case "fails":
				return spec.Conflict("thing.broke", "it broke")
			}
			<-ctx.Done()
			return ctx.Err()
		}, nil
	})

	s := &Server{registry: reg, api: reg.Handler(), version: "1.2.3", log: slog.New(slog.NewTextHandler(io.Discard, nil)), times: times{
		longest: 200 * time.Millisecond, whole: 300 * time.Millisecond, silence: 60 * time.Millisecond, pause: 40 * time.Millisecond, patience: 40 * time.Millisecond, heartbeat: 40 * time.Millisecond,
	}}
	s.tools = prepare(reg, []*tool{
		{name: "put_thing", title: "Put", about: "Puts a thing.", op: "things.put", ruins: true, hidden: []string{"dry"}},
		{name: "slow", title: "Slow", about: "Takes long.", op: "things.slow"},
		{name: "break", title: "Break", about: "Breaks.", op: "things.break"},
		{name: "long", title: "Long", about: "Says a lot.", op: "things.long"},
		{name: "control", title: "Control", about: "Starts or stops.", op: "things", choices: []string{"start", "stop"}},
		{name: "read", title: "Read", about: "Reads.", op: "things.follow", follows: &follows{text: textOfBuild}},
		{name: "last", title: "Last", about: "Waits.", op: "things.follow", follows: &follows{wait: true}},
		{name: "first", title: "First", about: "Reads one.", op: "things.follow", follows: &follows{first: true}},
		{name: "whole", title: "Whole", about: "Waits for the end.", op: "things.follow", follows: &follows{whole: true}},
		{name: "paint", title: "Paint", about: "Paints.", op: "things.paint", only: map[string][]string{"color": {"red", "green"}}},
	})
	return s
}

type response struct {
	*httptest.ResponseRecorder
	ID     any             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *failure        `json:"error"`
}

// send sends a message as a client of one of the versions of before.
func (s *Server) send(t *testing.T, body string, headers ...string) response {
	t.Helper()
	r := httptest.NewRequest("POST", Path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer good")
	r.Header.Set("Cookie", "session=1")
	for i := 0; i < len(headers); i += 2 {
		if r.Header.Set(headers[i], headers[i+1]); headers[i+1] == "" {
			r.Header.Del(headers[i])
		}
	}
	out := response{ResponseRecorder: httptest.NewRecorder()}
	s.ServeHTTP(out.ResponseRecorder, r)
	if strings.HasPrefix(out.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(out.Body.Bytes(), &out); err != nil {
			t.Fatalf("the answer is not JSON: %v: %s", err, out.Body)
		}
	}
	return out
}

// call runs a tool and returns what it said.
func (s *Server) try(t *testing.T, name, arguments string, headers ...string) (text string, failed bool) {
	t.Helper()
	out := s.send(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+arguments+`}}`, headers...)
	return said(t, out)
}

func said(t *testing.T, out response) (text string, failed bool) {
	t.Helper()
	var result struct {
		Content []struct{ Type, Text string }
		IsError bool
	}
	if out.Code != http.StatusOK || out.Error != nil || json.Unmarshal(out.Result, &result) != nil || len(result.Content) != 1 || result.Content[0].Type != "text" {
		t.Fatalf("%d %s", out.Code, out.Body)
	}
	return result.Content[0].Text, result.IsError
}

func TestTheVersionsWithASession(t *testing.T) {
	s := newServer(t, 1)
	for asked, want := range map[string]string{"2025-06-18": "2025-06-18", "2025-11-25": "2025-11-25", "2024-11-05": "2025-11-25", "2030-01-01": "2025-11-25"} {
		out := s.send(t, `{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"`+asked+`","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`)
		var result struct {
			ProtocolVersion string
			Capabilities    map[string]any
			ServerInfo      struct{ Name, Version string }
			Instructions    string
		}
		if err := json.Unmarshal(out.Result, &result); err != nil || out.ID != "a" {
			t.Fatalf("%d %s", out.Code, out.Body)
		}
		if result.ProtocolVersion != want || result.Capabilities["tools"] == nil || result.ServerInfo.Version != "1.2.3" || result.Instructions == "" {
			t.Errorf("%s: %+v", asked, result)
		}
		if out.Header().Get("Mcp-Session-Id") != "" {
			t.Error("the panel keeps no session")
		}
	}
	if out := s.send(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); out.Code != http.StatusAccepted || out.Body.Len() != 0 {
		t.Errorf("a notice: %d %q", out.Code, out.Body)
	}
	if out := s.send(t, `{"jsonrpc":"2.0","id":4,"method":"ping"}`, "MCP-Protocol-Version", "2025-06-18"); out.Code != http.StatusOK || string(out.Result) != "{}" {
		t.Errorf("ping: %d %s", out.Code, out.Body)
	}
	if out := s.send(t, `{"jsonrpc":"2.0","id":4,"method":"resources/list"}`); out.Code != http.StatusOK || out.Error == nil || out.Error.Code != codeNoMethod {
		t.Errorf("an unknown method: %d %s", out.Code, out.Body)
	}
	if out := s.send(t, `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, "MCP-Protocol-Version", "2024-11-05"); out.Code != http.StatusBadRequest || out.Error == nil || out.Error.Code != codeNoVersion {
		t.Errorf("a version that the panel does not have: %d %s", out.Code, out.Body)
	}
}

func TestTheVersionWithoutSessions(t *testing.T) {
	s := newServer(t, 1)
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	ask := func(method, params string, headers ...string) response {
		return s.send(t, `{"jsonrpc":"2.0","id":9,"method":"`+method+`","params":{`+params+`}}`, append([]string{"MCP-Protocol-Version", modern, "Mcp-Method", method}, headers...)...)
	}

	var found struct {
		ResultType        string
		SupportedVersions []string
		TTL               int `json:"ttlMs"`
		CacheScope        string
		Meta              map[string]any `json:"_meta"`
	}
	out := ask("server/discover", meta)
	if err := json.Unmarshal(out.Result, &found); err != nil || out.Code != http.StatusOK || found.ResultType != "complete" || found.SupportedVersions[0] != modern || found.TTL <= 0 || found.CacheScope != "private" || found.Meta[metaServer] == nil {
		t.Errorf("discover: %d %s", out.Code, out.Body)
	}
	out = ask("tools/list", meta)
	if err := json.Unmarshal(out.Result, &found); err != nil || out.Code != http.StatusOK || found.ResultType != "complete" || found.CacheScope != "private" {
		t.Errorf("list: %d %s", out.Code, out.Body)
	}
	out = ask("tools/call", `"name":"control","arguments":{"id":"a","action":"stop"},`+meta, "Mcp-Name", "control")
	if text, failed := said(t, out); failed || text != "Done." || !strings.Contains(string(out.Result), `"resultType":"complete"`) {
		t.Errorf("call: %s", out.Body)
	}
	if out := ask("tools/call", `"name":"control","arguments":{"id":"a","action":"stop"},`+meta, "Mcp-Name", "=?base64?Y29udHJvbA==?="); out.Code != http.StatusOK {
		t.Errorf("a name in base64: %d %s", out.Code, out.Body)
	}

	for name, c := range map[string]struct {
		got    response
		status int
		code   int
	}{
		"unknown method":        {ask("ping", meta), 404, codeNoMethod},
		"unknown tool":          {ask("tools/call", `"name":"nothing",`+meta, "Mcp-Name", "nothing"), 400, codeParams},
		"no meta":               {ask("tools/list", ``), 400, codeParams},
		"no capabilities":       {ask("tools/list", `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}`), 400, codeParams},
		"another version above": {ask("tools/list", meta, "MCP-Protocol-Version", "2025-11-25"), 400, codeHeaderMismatch},
		"no version above":      {ask("tools/list", meta, "MCP-Protocol-Version", ""), 400, codeHeaderMismatch},
		"another method above":  {ask("tools/list", meta, "Mcp-Method", "tools/call"), 400, codeHeaderMismatch},
		"another tool above":    {ask("tools/call", `"name":"control",`+meta, "Mcp-Name", "slow"), 400, codeHeaderMismatch},
		"no tool above":         {ask("tools/call", `"name":"control",`+meta), 400, codeHeaderMismatch},
		"bad base64":            {ask("tools/call", `"name":"control",`+meta, "Mcp-Name", "=?base64?*?="), 400, codeHeaderMismatch},
		"a version to come":     {ask("tools/list", strings.ReplaceAll(meta, modern, "2031-01-01"), "MCP-Protocol-Version", "2031-01-01"), 400, codeNoVersion},
	} {
		if c.got.Code != c.status || c.got.Error == nil || c.got.Error.Code != c.code {
			t.Errorf("%s: %d %s", name, c.got.Code, c.got.Body)
		}
	}
	if data, ok := ask("tools/list", strings.ReplaceAll(meta, modern, "2031-01-01"), "MCP-Protocol-Version", "2031-01-01").Error.Data.(map[string]any); !ok || data["requested"] != "2031-01-01" || len(data["supported"].([]any)) != len(supported) {
		t.Errorf("the versions that work are not in the error: %v", data)
	}
}

func TestWhatIsNotAMessage(t *testing.T) {
	s := newServer(t, 1)
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for name, c := range map[string]struct {
		got    response
		status int
	}{
		"no token":           {s.send(t, list, "Authorization", ""), 401},
		"another way":        {s.send(t, list, "Authorization", "Basic Z29vZDo="), 401},
		"an empty token":     {s.send(t, list, "Authorization", "Bearer "), 401},
		"a wrong token":      {s.send(t, list, "Authorization", "Bearer bad"), 401},
		"another type":       {s.send(t, list, "Content-Type", "text/plain"), 415},
		"no JSON":            {s.send(t, `{`), 400},
		"several":            {s.send(t, `[`+list+`]`), 400},
		"another protocol":   {s.send(t, `{"id":1,"method":"tools/list"}`), 400},
		"an empty id":        {s.send(t, `{"jsonrpc":"2.0","id":null,"method":"tools/list"}`), 400},
		"an object as an id": {s.send(t, `{"jsonrpc":"2.0","id":{},"method":"tools/list"}`), 400},
		"too large":          {s.send(t, `{"jsonrpc":"2.0","id":1,"method":"`+strings.Repeat("a", maxMessage)+`"}`), 413},
	} {
		if c.got.Code != c.status {
			t.Errorf("%s: %d %s", name, c.got.Code, c.got.Body)
		}
		if asks := c.got.Header().Get("WWW-Authenticate"); (c.status == 401) != (asks != "") {
			t.Errorf("%s: it asks for %q", name, asks)
		}
	}
	for _, method := range []string{"GET", "DELETE"} {
		w := httptest.NewRecorder()
		if s.ServeHTTP(w, httptest.NewRequest(method, Path, nil)); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
			t.Errorf("%s: %d", method, w.Code)
		}
	}
}

func TestTheList(t *testing.T) {
	s := newServer(t, 1)
	var result struct {
		Tools []struct {
			Name, Title, Description string
			InputSchema              struct {
				Type                 string
				Properties           map[string]map[string]any
				Required             []string
				AdditionalProperties *bool
			}
			Annotations map[string]any
		}
	}
	names := func(token string) (out []string) {
		result.Tools = nil
		if err := json.Unmarshal(s.send(t, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "Authorization", "Bearer "+token).Result, &result); err != nil {
			t.Fatal(err)
		}
		for _, one := range result.Tools {
			out = append(out, one.Name)
		}
		return out
	}
	if got := names("eyes"); !slices.Equal(got, []string{"slow", "break", "long", "read", "last", "first", "whole"}) {
		t.Errorf("who only reads sees %v", got)
	}
	if got := names("good"); len(got) != len(s.tools) {
		t.Errorf("who can do everything sees %v", got)
	}

	put := result.Tools[0]
	if put.InputSchema.Type != "object" || put.InputSchema.AdditionalProperties == nil || *put.InputSchema.AdditionalProperties || !slices.Equal(put.InputSchema.Required, []string{"id", "name"}) {
		t.Errorf("the arguments: %+v", put.InputSchema)
	}
	fields := put.InputSchema.Properties
	if fields["dry"] != nil || fields["server"] == nil || fields["tags"]["type"] != "array" || fields["count"]["examples"].([]any)[0] != 3.0 {
		t.Errorf("the arguments: %v", fields)
	}
	if put.Annotations["readOnlyHint"] != false || put.Annotations["destructiveHint"] != true {
		t.Errorf("the notes: %v", put.Annotations)
	}
	control := result.Tools[4]
	if !slices.Equal(control.InputSchema.Required, []string{"id", "action"}) || control.InputSchema.Properties["server"] != nil {
		t.Errorf("the arguments: %+v", control.InputSchema)
	}
	color := result.Tools[len(result.Tools)-1].InputSchema.Properties["color"]
	if values, _ := json.Marshal(color["enum"]); string(values) != `["red","green"]` || color["description"] != nil {
		t.Errorf("the values of an argument with a limit: %v", color)
	}
	if result.Tools[1].Annotations["readOnlyHint"] != true {
		t.Errorf("the notes: %v", result.Tools[1].Annotations)
	}
}

func TestTheArguments(t *testing.T) {
	s := newServer(t, 1)
	text, failed := s.try(t, "put_thing", `{"id":"a/b c","name":"x","tags":["1"],"count":2,"server":null}`)
	if want := `{"body":{"name":"x","tags":["1"],"count":2},"dry":false,"id":"a/b c","server":"7"}`; failed || text != want {
		t.Errorf("got %s", text)
	}
	if text, _ := s.try(t, "put_thing", `{"id":"a","name":"x","server":12}`); !strings.Contains(text, `"server":"12"`) {
		t.Errorf("got %s", text)
	}
	for arguments, want := range map[string]string{
		`{"id":"a"}`:                            "name",
		`{"name":"x"}`:                          "id: it is required",
		`{"id":"..","name":"x"}`:                "id: it does not have",
		`{"id":{},"name":"x"}`:                  "id: it is not a value of the right type",
		`{"id":["a","b"],"name":"x"}`:           "id: it is not a value of the right type",
		`{"id":"a","name":"x","dry":true}`:      "dry: the tool does not have this argument",
		`{"id":"a","name":"x","count":9}`:       "count: it must be at most 5",
		`{"id":"a","name":"x","count":"many"}`:  "count: it must be a JSON number",
		`{"id":"a","name":"x","Name":"y"}`:      "Name: the tool does not have this argument",
		`{"id":"a","name":"x","server":"no/7"}`: "",
	} {
		if text, failed := s.try(t, "put_thing", arguments); want != "" && (!failed || !strings.HasPrefix(text, "request.invalid: ") || !strings.Contains(text, want)) {
			t.Errorf("%s: %v %s", arguments, failed, text)
		}
	}
	if text, failed := s.try(t, "control", `{"id":"a","action":"destroy"}`); !failed || !strings.Contains(text, "start, stop") {
		t.Errorf("got %s", text)
	}
	if text, failed := s.try(t, "paint", `{"color":"green"}`); failed || text != `"green"` {
		t.Errorf("got %s", text)
	}
	for _, color := range []string{`"blue"`, `"Red"`, `["red"]`, `null`} {
		if text, failed := s.try(t, "paint", `{"color":`+color+`}`); !failed || !strings.Contains(text, "color: it must be one of: red, green") {
			t.Errorf("the color %s: %v %s", color, failed, text)
		}
	}
	if text, failed := s.try(t, "paint", `{}`); !failed || !strings.Contains(text, "color") {
		t.Errorf("without a color: %v %s", failed, text)
	}
	if text, failed := s.try(t, "control", `{"id":"gone","action":"start"}`); !failed || text != "thing.not_found: there is no such thing" {
		t.Errorf("got %s", text)
	}
	if text, failed := s.try(t, "control", `{"id":"a","action":"start"}`, "Authorization", "Bearer eyes"); !failed || !strings.HasPrefix(text, "auth.forbidden") {
		t.Errorf("a tool that the token cannot use: %s", text)
	}
	if text, failed := newServer(t, 2).try(t, "put_thing", `{"id":"a","name":"x"}`); !failed || !strings.Contains(text, "there are 2 servers") {
		t.Errorf("got %s", text)
	}
	if text, failed := s.try(t, "break", `{}`); !failed || strings.Contains(text, "mistake") {
		t.Errorf("got %s", text)
	}
	if text, _ := s.try(t, "long", `{}`); len(text) > maxText+100 || !strings.Contains(text, "characters more]") || strings.ContainsRune(text, '\uFFFD') {
		t.Errorf("got %d characters: %s", len(text), text[len(text)-60:])
	}
}

func TestTheEndOfALongText(t *testing.T) {
	for _, c := range []struct {
		part  string
		times int
	}{{"a line of a log that has no end\n", 1_000_000}, {"ñ", 200_000}, {strings.Repeat("x", 3*maxText) + "\nend\n", 3}} {
		var e ending
		for range c.times {
			e.add(c.part)
		}
		e.add("the last one")
		text := e.String()
		if cap(e.kept) > 5*maxText || len(text) > maxText+100 || !utf8.ValidString(text) || !strings.HasPrefix(text, "[only the end is here]\n") || !strings.HasSuffix(text, c.part[max(0, len(c.part)-4):]+"the last one") {
			t.Errorf("%.10q: %d in the memory, and the answer has %d: %.60q", c.part, cap(e.kept), len(text), text)
		}
	}
	var e ending
	e.add(strings.Repeat("y", maxText))
	if text := e.String(); len(text) != maxText {
		t.Errorf("what fits has %d", len(text))
	}
}

func TestTheStreams(t *testing.T) {
	s := newServer(t, 1)
	for _, c := range []struct{ tool, arguments, want string }{
		{"read", `{}`, "one\ntwo\n\nthree\n"},
		{"read", `{"how":"ends"}`, "one\ntwo\n\nthree\n"},
		{"read", `{"how":"silent"}`, "It is empty."},
		{"last", `{}`, `{"text":"three\n"}`},
		{"last", `{"how":"ends"}`, `{"text":"three\n"}`},
		{"last", `{"how":"silent","wait_seconds":0}`, "Nothing yet."},
		{"first", `{}`, `{"text":"one\n"}`},
		{"read", `{"how":"missing"}`, "thing.not_found: there is no such thing"},
		{"last", `{"how":"fails"}`, "thing.broke: it broke"},
		{"whole", `{"how":"ends"}`, "Done."},
		{"whole", `{"how":"fails"}`, "thing.broke: it broke"},
		{"whole", `{"how":"silent"}`, "agent.too_long: it did not end in 300ms, and it stopped: try again"},
		{"whole", `{}`, "agent.too_long: it did not end in 300ms, and it stopped: try again"},
		{"last", `{"wait_seconds":600}`, "request.invalid: the request is not valid\n- wait_seconds: it is from 0 to 0 seconds"},
	} {
		if text, _ := s.try(t, c.tool, c.arguments); text != c.want {
			t.Errorf("%s %s: %q", c.tool, c.arguments, text)
		}
	}
}

func TestAToolThatTakesLong(t *testing.T) {
	s := newServer(t, 1)
	out := s.send(t, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"slow"}}`, "Accept", "application/json, text/event-stream")
	if out.Code != http.StatusOK || out.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%d %v", out.Code, out.Header())
	}
	before, data, found := strings.Cut(out.Body.String(), "event: message\ndata: ")
	if !found || strings.Count(before, ": working\n\n") < 2 || !strings.HasSuffix(data, "\n\n") || !strings.Contains(data, `"id":5`) || !strings.Contains(data, "late") {
		t.Errorf("got %q", out.Body)
	}
	if text, _ := s.try(t, "slow", `{}`); text != `"late"` {
		t.Errorf("who does not read streams got %q", text)
	}
}
