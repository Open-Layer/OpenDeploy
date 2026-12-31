package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Session names the cookie and the header that the contract documents as the
// way to authenticate. A request needs both. Without them the contract has no
// security scheme.
func (reg *Registry) Session(cookie, header string) {
	reg.sessionCookie, reg.sessionHeader = cookie, header
}

// Tokens says that a request can also have a token in the header
// Authorization, apart from the operations that are only for a session.
func (reg *Registry) Tokens() { reg.tokens = true }

// OpenAPI returns the contract of the API as an OpenAPI 3.1 document. The
// same operations always produce the same bytes, so the document can be
// committed and compared.
func (reg *Registry) OpenAPI() []byte {
	problem := reg.schemas.of(reflect.TypeFor[Problem](), rules{})

	paths := map[string]any{}
	for _, op := range reg.ops {
		item, ok := paths[op.Path].(map[string]any)
		if !ok {
			item = map[string]any{}
			paths[op.Path] = item
		}
		item[strings.ToLower(op.Method)] = reg.operationDoc(op)
	}

	// A request has nothing more than its fields. An answer can have new ones in
	// a later version, and a client ignores the ones that it does not know.
	sent := map[string]bool{}
	for _, item := range paths {
		for _, operation := range item.(map[string]any) {
			reg.schemas.inside(operation.(map[string]any)["requestBody"], sent)
		}
	}
	schemas := map[string]any{}
	for name, schema := range reg.schemas.defs {
		if schema["additionalProperties"] == false && !sent[name] {
			schema = maps.Clone(schema)
			delete(schema, "additionalProperties")
		}
		schemas[name] = schema
	}
	components := map[string]any{
		"schemas": schemas,
		"responses": map[string]any{
			"Problem": map[string]any{
				"description": "An error. The code identifies it.",
				"content": map[string]any{
					"application/problem+json": map[string]any{"schema": problem},
				},
			},
		},
	}

	info := map[string]any{"title": reg.Info.Title, "version": reg.Info.Version}
	if reg.Info.Description != "" {
		info["description"] = reg.Info.Description
	}
	doc := map[string]any{
		"openapi":    "3.1.0",
		"info":       info,
		"servers":    []any{map[string]any{"url": reg.BasePath}},
		"paths":      paths,
		"components": components,
	}
	if len(reg.Tags) > 0 {
		tags := make([]any, 0, len(reg.Tags))
		for _, tag := range reg.Tags {
			entry := map[string]any{"name": tag.Name}
			if tag.Description != "" {
				entry["description"] = tag.Description
			}
			tags = append(tags, entry)
		}
		doc["tags"] = tags
	}
	if reg.sessionCookie != "" {
		schemes := map[string]any{
			"session": map[string]any{
				"type":        "apiKey",
				"in":          "cookie",
				"name":        reg.sessionCookie,
				"description": "The cookie that a successful login sets.",
			},
			"sessionKey": map[string]any{
				"type":        "apiKey",
				"in":          "header",
				"name":        reg.sessionHeader,
				"description": "The key that the answer of a successful login has. The cookie does not work without it.",
			},
		}
		if reg.tokens {
			schemes["token"] = map[string]any{
				"type":        "http",
				"scheme":      "bearer",
				"description": "A token that a user created in the panel. It does what the user can do, or less.",
			}
		}
		components["securitySchemes"] = schemes
		doc["security"] = reg.security(false)
	}

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(doc); err != nil {
		// The document only has maps, lists, strings, numbers and booleans.
		panic("spec: the contract cannot be encoded: " + err.Error())
	}
	return out.Bytes()
}

// security lists the ways to enter. Only a session is one for everything.
func (reg *Registry) security(sessionOnly bool) []any {
	out := []any{map[string]any{"session": []any{}, "sessionKey": []any{}}}
	if reg.tokens && !sessionOnly {
		out = append(out, map[string]any{"token": []any{}})
	}
	return out
}

func (reg *Registry) operationDoc(op *Operation) map[string]any {
	doc := map[string]any{
		"operationId":  op.Name(),
		"tags":         []any{op.Tag},
		"summary":      op.Summary,
		"x-permission": op.Permission,
	}
	if op.Description != "" {
		doc["description"] = op.Description
	}
	if slices.ContainsFunc(reg.Tags, func(tag Tag) bool { return tag.Deprecated && tag.Name == op.Tag }) {
		doc["deprecated"] = true
	}
	switch {
	case op.Permission == Public:
		doc["security"] = []any{}
	case op.SessionOnly && reg.tokens:
		doc["security"] = reg.security(true)
	}

	var parameters []any
	for _, p := range op.input.params {
		schema := reg.schemas.of(p.typ, p.rules)
		parameter := map[string]any{
			"name":     p.name,
			"in":       p.in,
			"required": p.required,
			"schema":   schema,
		}
		if description, ok := schema["description"]; ok {
			parameter["description"] = description
			delete(schema, "description")
		}
		parameters = append(parameters, parameter)
	}
	if parameters != nil {
		doc["parameters"] = parameters
	}

	if body := op.input.body; body != nil {
		doc["requestBody"] = map[string]any{
			"required": !body.optional,
			"content": map[string]any{
				"application/json": map[string]any{"schema": reg.schemas.of(body.typ, rules{})},
			},
		}
	}

	if op.upload > 0 {
		doc["requestBody"] = map[string]any{
			"required": true,
			"content": map[string]any{
				FileType: map[string]any{"schema": map[string]any{
					"type": "string", "contentMediaType": FileType, "description": fmt.Sprintf("A file of up to %d MiB.", op.upload>>20),
				}},
			},
		}
	}

	responses := map[string]any{
		"default": map[string]any{"$ref": "#/components/responses/Problem"},
	}
	switch op.kind {
	case KindJSON:
		status := strconv.Itoa(op.successStatus())
		if op.output == noneType {
			responses[status] = map[string]any{"description": "Done. The answer has no body."}
		} else {
			responses[status] = map[string]any{
				"description": "Success.",
				"content": map[string]any{
					"application/json": map[string]any{"schema": reg.schemas.of(op.output, rules{})},
				},
			}
		}
	case KindStream:
		responses["200"] = map[string]any{
			"description": "A stream of server-sent events. The data of each event without a name is a JSON document with the schema of `x-event`. " +
				"An event called `problem` carries an error and ends the stream. An event called `end` says that the stream is complete.",
			"content": map[string]any{
				"text/event-stream": map[string]any{"schema": map[string]any{"type": "string"}},
			},
		}
		doc["x-event"] = reg.schemas.of(op.output, rules{})
	case KindFile:
		responses["200"] = map[string]any{
			"description": "The content of the file. An answer that ends before its length is not complete.",
			"content": map[string]any{
				FileType: map[string]any{"schema": map[string]any{"type": "string", "contentMediaType": FileType}},
			},
		}
	case KindRaw:
		responses["101"] = map[string]any{"description": "The connection changes protocol. The description of the operation explains its messages."}
	}
	doc["responses"] = responses
	return doc
}
