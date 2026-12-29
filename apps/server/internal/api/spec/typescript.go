package spec

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TypeScript returns the types of the API for the interface: one interface
// for each named schema, the shape of every operation, and a table with the
// method, the path and the permission of each one.
func (reg *Registry) TypeScript() []byte {
	// The problems are part of every answer, whether an operation names
	// them or not.
	reg.OpenAPI()

	var b strings.Builder
	b.WriteString("// Code generated from the declarations of the API. DO NOT EDIT.\n")
	b.WriteString("// Change the operations in apps/server/internal/api and run \"make generate\".\n")

	names := make([]string, 0, len(reg.schemas.defs))
	for name := range reg.schemas.defs {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		schema := reg.schemas.defs[name]
		b.WriteString("\n")
		writeDoc(&b, "", schema)
		fmt.Fprintf(&b, "export interface %s %s\n", name, tsObject(schema, ""))
	}

	b.WriteString("\n/** The parameters, the body and the result of each operation. */\n")
	b.WriteString("export interface Operations {\n")
	for _, op := range reg.sortedOps() {
		pathFields, queryFields := map[string]any{}, map[string]any{}
		var pathRequired, queryRequired []string
		for _, p := range op.input.params {
			schema := reg.schemas.of(p.typ, p.rules)
			if p.in == "path" {
				pathFields[p.name] = schema
				pathRequired = append(pathRequired, p.name)
				continue
			}
			queryFields[p.name] = schema
			if p.required {
				queryRequired = append(queryRequired, p.name)
			}
		}
		body := "undefined"
		if op.input.body != nil {
			body = tsType(reg.schemas.of(op.input.body.typ, rules{}), "    ")
			if op.input.body.optional {
				body += " | undefined"
			}
		}
		if op.upload > 0 {
			body = "Blob"
		}
		result := "void"
		if op.output != nil && op.output != noneType {
			result = tsType(reg.schemas.of(op.output, rules{}), "    ")
		}

		fmt.Fprintf(&b, "  /** %s */\n", strings.ReplaceAll(op.Summary, "*/", "* /"))
		fmt.Fprintf(&b, "  %s: {\n", op.Name())
		fmt.Fprintf(&b, "    path: %s;\n", tsParams(pathFields, pathRequired))
		fmt.Fprintf(&b, "    query: %s;\n", tsParams(queryFields, queryRequired))
		fmt.Fprintf(&b, "    body: %s;\n", body)
		fmt.Fprintf(&b, "    result: %s;\n", result)
		b.WriteString("  };\n")
	}
	b.WriteString("}\n")

	b.WriteString("\n/** The permission that an operation can need. */\n")
	permissions := map[string]bool{}
	for _, op := range reg.ops {
		permissions[op.Permission] = true
	}
	sorted := make([]string, 0, len(permissions))
	for permission := range permissions {
		sorted = append(sorted, strconv.Quote(permission))
	}
	slices.Sort(sorted)
	if len(sorted) == 0 {
		sorted = []string{"never"}
	}
	fmt.Fprintf(&b, "export type OperationPermission = %s;\n", strings.Join(sorted, " | "))

	names = names[:0]
	for name := range reg.values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		quoted := make([]string, len(reg.values[name]))
		for i, value := range reg.values[name] {
			quoted[i] = strconv.Quote(value)
		}
		typeName := strings.ToUpper(name[:1]) + name[1:]
		fmt.Fprintf(&b, "\n/** The values of %s that the API uses, in its order. */\n", name)
		fmt.Fprintf(&b, "export const %s = [%s] as const;\n", name, strings.Join(quoted, ", "))
		fmt.Fprintf(&b, "export type %s = (typeof %s)[number];\n", strings.TrimSuffix(typeName, "s"), name)
	}

	b.WriteString("\n/** How to call each operation. */\n")
	b.WriteString("export const operations = {\n")
	for _, op := range reg.sortedOps() {
		fmt.Fprintf(&b, "  %s: { id: %q, method: %q, path: %q, permission: %q, kind: %q },\n",
			op.Name(), op.ID, op.Method, op.Path, op.Permission, string(op.kind))
	}
	b.WriteString("} as const;\n")
	return []byte(b.String())
}

func (reg *Registry) sortedOps() []*Operation {
	ops := reg.Operations()
	slices.SortFunc(ops, func(a, b *Operation) int { return strings.Compare(a.Name(), b.Name()) })
	return ops
}

// tsParams writes the parameters of an operation. An operation without
// parameters gets a type that only accepts an empty object.
func tsParams(fields map[string]any, required []string) string {
	if len(fields) == 0 {
		return "Record<string, never>"
	}
	return tsObject(map[string]any{"properties": fields, "required": required}, "    ")
}

var tsIdentifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// tsObject writes the fields of an object schema between braces.
func tsObject(schema map[string]any, indent string) string {
	properties, _ := schema["properties"].(map[string]any)
	if len(properties) == 0 {
		return "Record<string, never>"
	}
	required := map[string]bool{}
	switch list := schema["required"].(type) {
	case []string:
		for _, name := range list {
			required[name] = true
		}
	case []any:
		for _, name := range list {
			required[fmt.Sprint(name)] = true
		}
	}
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	slices.Sort(names)

	var b strings.Builder
	b.WriteString("{\n")
	for _, name := range names {
		property, _ := properties[name].(map[string]any)
		writeDoc(&b, indent+"  ", property)
		key := name
		if !tsIdentifier.MatchString(key) {
			key = strconv.Quote(key)
		}
		optional := "?"
		if required[name] {
			optional = ""
		}
		fmt.Fprintf(&b, "%s  %s%s: %s;\n", indent, key, optional, tsType(property, indent+"  "))
	}
	b.WriteString(indent + "}")
	return b.String()
}

func writeDoc(b *strings.Builder, indent string, schema map[string]any) {
	description, _ := schema["description"].(string)
	if description == "" {
		return
	}
	fmt.Fprintf(b, "%s/** %s */\n", indent, strings.ReplaceAll(description, "*/", "* /"))
}

// tsType writes the TypeScript type of a schema.
func tsType(schema map[string]any, indent string) string {
	if ref, ok := schema["$ref"].(string); ok {
		return strings.TrimPrefix(ref, schemaRefPrefix)
	}
	if options, ok := schema["anyOf"].([]any); ok {
		parts := make([]string, 0, len(options))
		for _, option := range options {
			if inner, ok := option.(map[string]any); ok {
				parts = append(parts, tsType(inner, indent))
			}
		}
		return strings.Join(parts, " | ")
	}

	switch kind := schema["type"].(type) {
	case []any:
		// A type with null, as ["string", "null"].
		inner := map[string]any{}
		for key, value := range schema {
			inner[key] = value
		}
		inner["type"] = kind[0]
		return tsType(inner, indent) + " | null"
	case string:
		switch kind {
		case "string":
			if values, ok := schema["enum"].([]any); ok && len(values) > 0 {
				parts := make([]string, len(values))
				for i, value := range values {
					parts[i] = strconv.Quote(fmt.Sprint(value))
				}
				return strings.Join(parts, " | ")
			}
			return "string"
		case "integer", "number":
			return "number"
		case "boolean":
			return "boolean"
		case "null":
			return "null"
		case "array":
			items, _ := schema["items"].(map[string]any)
			item := tsType(items, indent)
			if strings.Contains(item, " | ") {
				item = "(" + item + ")"
			}
			return item + "[]"
		case "object":
			if _, ok := schema["properties"].(map[string]any); ok {
				return tsObject(schema, indent)
			}
			if values, ok := schema["additionalProperties"].(map[string]any); ok {
				return "Record<string, " + tsType(values, indent) + ">"
			}
			return "Record<string, unknown>"
		}
	}
	return "unknown"
}
