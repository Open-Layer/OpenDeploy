package spec

import (
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

var (
	rawMessageType    = reflect.TypeFor[json.RawMessage]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

const schemaRefPrefix = "#/components/schemas/"

// schemaSet turns Go types into JSON Schema, as OpenAPI 3.1 uses it. Named
// structs become entries of the components, and everything else is written
// where it is used.
type schemaSet struct {
	defs  map[string]map[string]any
	types map[string]reflect.Type
}

func newSchemaSet() *schemaSet {
	return &schemaSet{defs: map[string]map[string]any{}, types: map[string]reflect.Type{}}
}

// of returns the schema of a type with the rules of the field that uses it.
func (s *schemaSet) of(t reflect.Type, ru rules) map[string]any {
	schema := s.base(t)
	ru.apply(schema)
	return schema
}

func (s *schemaSet) base(t reflect.Type) map[string]any {
	switch {
	case t == timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case t == rawMessageType:
		return map[string]any{}
	case t.Kind() == reflect.Pointer:
		return s.base(t.Elem())
	case t.Kind() != reflect.Struct && t.Implements(textMarshalerType):
		return map[string]any{"type": "string"}
	}

	switch t.Kind() {
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return map[string]any{"type": "integer"}
	case reflect.Int64, reflect.Uint64:
		return map[string]any{"type": "integer", "format": "int64"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return map[string]any{"type": "string", "contentEncoding": "base64"}
		}
		items := s.base(t.Elem())
		if t.Elem().Kind() == reflect.Pointer {
			items = nullable(items)
		}
		return map[string]any{"type": "array", "items": items}
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			panic(fmt.Sprintf("spec: the map %s does not have strings as keys", t))
		}
		values := s.base(t.Elem())
		if t.Elem().Kind() == reflect.Pointer {
			values = nullable(values)
		}
		return map[string]any{"type": "object", "additionalProperties": values}
	case reflect.Interface:
		return map[string]any{}
	case reflect.Struct:
		if t.Name() == "" {
			return s.object(t)
		}
		return map[string]any{"$ref": schemaRefPrefix + s.define(t)}
	}
	panic(fmt.Sprintf("spec: the type %s cannot be part of the API", t))
}

// define adds a named struct to the components and returns its name.
func (s *schemaSet) define(t reflect.Type) string {
	name := schemaName(t)
	if known, ok := s.types[name]; ok {
		if known != t {
			panic(fmt.Sprintf("spec: two types of the API are called %q: %s and %s", name, known, t))
		}
		return name
	}
	s.types[name] = t
	// Reserve the name first, so a type that contains itself does not loop.
	s.defs[name] = map[string]any{}
	s.defs[name] = s.object(t)
	return name
}

// inside adds to found the names of the schemas that a part of the contract uses,
// and the ones that these use.
func (s *schemaSet) inside(part any, found map[string]bool) {
	switch part := part.(type) {
	case map[string]any:
		if reference, ok := part["$ref"].(string); ok {
			name := strings.TrimPrefix(reference, schemaRefPrefix)
			if !found[name] {
				found[name] = true
				s.inside(s.defs[name], found)
			}
		}
		for _, value := range part {
			s.inside(value, found)
		}
	case []any:
		for _, value := range part {
			s.inside(value, found)
		}
	}
}

// schemaName is the name of a struct in the contract: the name of its Go
// type, without the package. A generic type has its parameters in the name,
// as "Page[pkg.Item]", which is not a valid name for the contract.
func schemaName(t reflect.Type) string {
	name := t.Name()
	if strings.ContainsAny(name, "[],./ ") {
		panic(fmt.Sprintf("spec: the generic type %s needs a named type to be part of the API", t))
	}
	return name
}

func (s *schemaSet) object(t reflect.Type) map[string]any {
	properties := map[string]any{}
	var required []string
	s.fields(t, properties, &required)
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		slices.Sort(required)
		schema["required"] = required
	}
	return schema
}

func (s *schemaSet) fields(t reflect.Type, properties map[string]any, required *[]string) {
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, omit, skip := jsonName(f)
		if skip {
			continue
		}
		if embedded(f) {
			inner := f.Type
			if inner.Kind() == reflect.Pointer {
				inner = inner.Elem()
			}
			s.fields(inner, properties, required)
			continue
		}
		ru, err := parseRules(f.Tag)
		if err != nil {
			panic(fmt.Sprintf("spec: the field %s of %s: %v", f.Name, t, err))
		}
		schema := s.of(f.Type, ru)
		if f.Type.Kind() == reflect.Pointer && !omit {
			schema = nullable(schema)
		}
		properties[name] = schema
		if !omit {
			*required = append(*required, name)
		}
	}
}

// nullable returns a schema that also accepts null.
func nullable(schema map[string]any) map[string]any {
	if _, isRef := schema["$ref"]; isRef {
		wrapped := map[string]any{"anyOf": []any{map[string]any{"$ref": schema["$ref"]}, map[string]any{"type": "null"}}}
		for key, value := range schema {
			if key != "$ref" {
				wrapped[key] = value
			}
		}
		return wrapped
	}
	if kind, ok := schema["type"].(string); ok {
		schema["type"] = []any{kind, "null"}
	}
	return schema
}
