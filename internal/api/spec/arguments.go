package spec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
)

// Operation returns the operation with an ID, or nil.
func (reg *Registry) Operation(id string) *Operation {
	for _, op := range reg.ops {
		if op.ID == id {
			return op
		}
	}
	return nil
}

// Arguments returns the JSON Schema of everything that an operation receives as
// one object, with its parameters and the fields of its body together. It has no
// references to other schemas. Who does not speak HTTP uses it, as the tools of
// the agents.
func (reg *Registry) Arguments(op *Operation) map[string]any {
	if op.upload > 0 {
		panic(fmt.Sprintf("spec: operation %q receives a file, and not arguments", op.ID))
	}
	properties := map[string]any{}
	required := []string{}
	add := func(name string, schema any) {
		if _, taken := properties[name]; taken {
			panic(fmt.Sprintf("spec: operation %q: a parameter and a field of the body are called %q", op.ID, name))
		}
		properties[name] = schema
	}
	if body := op.input.body; body != nil {
		schema := reg.schemas.object(body.typ)
		for name, field := range schema["properties"].(map[string]any) {
			add(name, reg.flat(field, 0))
		}
		if names, ok := schema["required"].([]string); ok && !body.optional {
			required = append(required, names...)
		}
	}
	for _, p := range op.input.params {
		add(p.name, reg.flat(reg.schemas.of(p.typ, p.rules), 0))
		if p.required {
			required = append(required, p.name)
		}
	}
	slices.Sort(required)
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

// flat returns a copy of a part of a schema with what its references name.
func (reg *Registry) flat(part any, depth int) any {
	if depth > 32 {
		panic("spec: a schema contains itself, so it cannot be written without references")
	}
	switch part := part.(type) {
	case map[string]any:
		out := map[string]any{}
		if reference, ok := part["$ref"].(string); ok {
			maps.Copy(out, reg.flat(reg.schemas.defs[strings.TrimPrefix(reference, schemaRefPrefix)], depth+1).(map[string]any))
		}
		for key, value := range part {
			if key != "$ref" {
				out[key] = reg.flat(value, depth+1)
			}
		}
		return out
	case []any:
		out := make([]any, len(part))
		for i, value := range part {
			out[i] = reg.flat(value, depth+1)
		}
		return out
	}
	return part
}

// NewRequest returns the request that runs an operation with some arguments, by
// their names in Arguments. The handler of the registry checks them, as the ones
// of every request.
func (reg *Registry) NewRequest(ctx context.Context, op *Operation, arguments map[string]json.RawMessage) (*http.Request, error) {
	left := maps.Clone(arguments)
	path, query := reg.BasePath+op.Path, url.Values{}
	for _, p := range op.input.params {
		raw, sent := left[p.name]
		delete(left, p.name)
		values, ok := textsOf(raw)
		if !ok || p.typ.Kind() != reflect.Slice && len(values) > 1 {
			return nil, Invalid(p.name, "invalid_type", "it is not a value of the right type")
		}
		if p.in == "query" {
			if sent && len(values) > 0 {
				query[p.name] = values
			}
			continue
		}
		if len(values) == 0 {
			return nil, Invalid(p.name, "required", "it is required")
		}
		// These are not a name in an address, but a place.
		if values[0] == "" || values[0] == "." || values[0] == ".." {
			return nil, Invalid(p.name, "invalid_format", "it does not have the expected format")
		}
		path = strings.Replace(path, "{"+p.name+"}", url.PathEscape(values[0]), 1)
	}

	var body []byte
	if in := op.input.body; in != nil && (len(left) > 0 || !in.optional) {
		var err error
		// The registry says which fields the body does not have.
		if body, err = json.Marshal(left); err != nil {
			return nil, BadRequest("request.invalid_json", "the arguments are not valid JSON")
		}
	} else if len(left) > 0 {
		name := slices.Sorted(maps.Keys(left))[0]
		return nil, Invalid(string([]rune(name)[:min(len([]rune(name)), maxUnknownName)]), "unknown", "there is no such argument")
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, op.Method, path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	return request, nil
}

// textsOf returns the values of a parameter as an address has them. A null is no
// value.
func textsOf(raw json.RawMessage) (values []string, ok bool) {
	raw = bytes.TrimSpace(raw)
	switch {
	case len(raw) == 0 || string(raw) == "null":
		return nil, true
	case raw[0] == '"':
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return nil, false
		}
		return []string{text}, true
	case raw[0] == '[':
		if json.Unmarshal(raw, &values) != nil {
			return nil, false
		}
		return values, true
	case raw[0] == '{':
		return nil, false
	}
	return []string{string(raw)}, true
}
