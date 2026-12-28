package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The contract of v1.0.0. Every later version of /api/v1 has to answer the
// clients that somebody wrote for it. See docs/adr/0018-first-stable-version.md.
const firstContract = "testdata/v1.0.0.json"

// TestTheContractDoesNotBreakItsClients fails when a program that somebody wrote
// for v1.0.0 would stop working. Do not change that file: an operation that has
// to change in another way needs a new path.
func TestTheContractDoesNotBreakItsClients(t *testing.T) {
	first, err := os.ReadFile(firstContract)
	if err != nil {
		t.Fatal(err)
	}
	for _, broken := range broken(t, first, New(Dependencies{}).OpenAPI()) {
		t.Error(broken)
	}
}

type object = map[string]any

// change compares two contracts.
type change struct {
	before, after object
	found         []string
	// seen are the pairs of schemas that it already compared, because one can
	// have itself inside.
	seen map[[3]string]bool
}

// broken lists what a client of the first contract cannot do with the second.
func broken(t *testing.T, before, after []byte) []string {
	t.Helper()
	c := &change{seen: map[[3]string]bool{}}
	if err := json.Unmarshal(before, &c.before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after, &c.after); err != nil {
		t.Fatal(err)
	}
	if was, is := c.before["servers"], c.after["servers"]; !reflect.DeepEqual(was, is) {
		c.add("the address", "was %v, and is %v", was, is)
	}
	paths := in(c.after, "paths")
	for path, operations := range in(c.before, "paths") {
		for method, operation := range operations.(object) {
			where := strings.ToUpper(method) + " " + path
			now := in(paths, path, method)
			if now == nil {
				c.add(where, "is not there")
				continue
			}
			c.operation(where, operation.(object), now)
		}
	}
	slices.Sort(c.found)
	return slices.Compact(c.found)
}

func (c *change) add(where, format string, values ...any) {
	c.found = append(c.found, where+": "+fmt.Sprintf(format, values...))
}

// in returns what is inside of an object, or nil.
func in(from object, path ...string) object {
	for _, name := range path {
		from, _ = from[name].(object)
	}
	return from
}

func (c *change) operation(where string, before, after object) {
	for _, field := range []string{"operationId", "x-permission"} {
		if before[field] != after[field] {
			c.add(where, "%s was %v, and is %v", field, before[field], after[field])
		}
	}
	// Without the field, an operation accepts everything that the panel does.
	if now, limited := after["security"]; limited && !reflect.DeepEqual(before["security"], now) {
		c.add(where, "who can call it was %v, and is %v", before["security"], now)
	}

	parameters := func(operation object) map[string]object {
		out := map[string]object{}
		list, _ := operation["parameters"].([]any)
		for _, item := range list {
			parameter := item.(object)
			out[fmt.Sprintf("the %s parameter %s", parameter["in"], parameter["name"])] = parameter
		}
		return out
	}
	were, are := parameters(before), parameters(after)
	for name, parameter := range are {
		if parameter["required"] == true && (were[name] == nil || were[name]["required"] != true) {
			c.add(where, "needs %s", name)
		}
	}
	for name, parameter := range were {
		if are[name] == nil {
			c.add(where, "does not have %s", name)
			continue
		}
		c.accepts(where+": "+name, parameter["schema"], are[name]["schema"])
	}

	asked, asks := in(before, "requestBody"), in(after, "requestBody")
	if asks["required"] == true && asked["required"] != true {
		c.add(where, "needs a body")
	}
	for kind, content := range in(asked, "content") {
		now := in(asks, "content", kind)
		if now == nil {
			c.add(where, "does not accept %s", kind)
			continue
		}
		c.accepts(where+": the request", content.(object)["schema"], now["schema"])
	}

	for status, answer := range in(before, "responses") {
		now := in(after, "responses", status)
		if now == nil {
			c.add(where, "does not answer %s", status)
			continue
		}
		for kind, content := range in(c.follow(c.before, answer), "content") {
			is := in(c.follow(c.after, now), "content", kind)
			if is == nil {
				c.add(where, "does not answer %s with %s", status, kind)
				continue
			}
			c.gives(where+": the answer "+status, content.(object)["schema"], is["schema"])
		}
	}
	if event := before["x-event"]; event != nil {
		c.gives(where+": the event", event, after["x-event"])
	}
}

// follow returns what a reference of a contract is about.
func (c *change) follow(contract object, value any) object {
	found, _ := value.(object)
	if reference, ok := found["$ref"].(string); ok {
		return in(contract, strings.Split(strings.TrimPrefix(reference, "#/"), "/")...)
	}
	return found
}

// known says whether it already compared two schemas.
func (c *change) known(way string, before, after any) bool {
	was, _ := before.(object)
	is, _ := after.(object)
	one, _ := was["$ref"].(string)
	other, _ := is["$ref"].(string)
	if one == "" || other == "" {
		return false
	}
	pair := [3]string{way, one, other}
	defer func() { c.seen[pair] = true }()
	return c.seen[pair]
}

// options returns the schemas that a value can have, and whether it can be null.
func (c *change) options(contract object, value any) (schemas []any, null bool) {
	list, _ := c.follow(contract, value)["anyOf"].([]any)
	if list == nil {
		list = []any{value}
	}
	for _, item := range list {
		if c.follow(contract, item)["type"] == "null" {
			null = true
			continue
		}
		schemas = append(schemas, item)
	}
	return schemas, null
}

// types returns the types of a schema, as "string" and "null".
func types(schema object) []string {
	switch found := schema["type"].(type) {
	case string:
		return []string{found}
	case []any:
		var out []string
		for _, name := range found {
			out = append(out, name.(string))
		}
		return out
	}
	return nil
}

func missing(from, all []string) []string {
	return slices.DeleteFunc(slices.Clone(from), func(name string) bool { return slices.Contains(all, name) })
}

func names(list any) []string {
	var out []string
	values, _ := list.([]any)
	for _, value := range values {
		out = append(out, fmt.Sprint(value))
	}
	return out
}

// accepts checks what a client sends: everything that was good has to be good.
func (c *change) accepts(where string, before, after any) {
	was, wasNull := c.options(c.before, before)
	is, isNull := c.options(c.after, after)
	if len(was) != 1 || len(is) != 1 {
		if !reflect.DeepEqual(was, is) {
			c.add(where, "has other schemas")
		}
		return
	}
	if wasNull && !isNull {
		c.add(where, "cannot be null")
	}
	if c.known("accepts", was[0], is[0]) {
		return
	}
	old, now := c.follow(c.before, was[0]), c.follow(c.after, is[0])
	if lost := missing(types(old), types(now)); len(lost) > 0 {
		c.add(where, "cannot be %s", strings.Join(lost, ", "))
		return
	}
	if values := names(now["enum"]); values != nil {
		if lost := missing(names(old["enum"]), values); len(lost) > 0 || old["enum"] == nil {
			c.add(where, "only accepts %s", strings.Join(values, ", "))
		}
	}
	for _, limit := range []string{"maxLength", "maxItems", "maximum", "minLength", "minItems", "minimum"} {
		new, limited := now[limit].(float64)
		if !limited {
			continue
		}
		one, had := old[limit].(float64)
		if !had && strings.HasPrefix(limit, "min") && limit != "minimum" && new == 0 {
			continue
		}
		if !had || strings.HasPrefix(limit, "max") && new < one || strings.HasPrefix(limit, "min") && new > one {
			c.add(where, "has %s %v, and had %v", limit, new, old[limit])
		}
	}
	for _, field := range []string{"pattern", "format"} {
		if now[field] != nil && now[field] != old[field] {
			c.add(where, "has the %s %v, and had %v", field, now[field], old[field])
		}
	}
	for name := range in(old, "properties") {
		if in(now, "properties")[name] == nil {
			c.add(where, "does not have %s", name)
			continue
		}
		c.accepts(where+"."+name, in(old, "properties")[name], in(now, "properties")[name])
	}
	if needs := missing(names(now["required"]), names(old["required"])); len(needs) > 0 {
		c.add(where, "needs %s", strings.Join(needs, ", "))
	}
	c.inside(where, old, now, c.accepts)
}

// gives checks what a client receives: everything that it reads has to be there.
// An answer can have new fields, and new values in a list of them.
func (c *change) gives(where string, before, after any) {
	was, wasNull := c.options(c.before, before)
	is, isNull := c.options(c.after, after)
	if len(was) != 1 || len(is) != 1 {
		if !reflect.DeepEqual(was, is) {
			c.add(where, "has other schemas")
		}
		return
	}
	if isNull && !wasNull {
		c.add(where, "can be null")
	}
	if c.known("gives", was[0], is[0]) {
		return
	}
	old, now := c.follow(c.before, was[0]), c.follow(c.after, is[0])
	if added := missing(types(now), types(old)); len(added) > 0 || len(types(now)) == 0 && len(types(old)) > 0 {
		c.add(where, "was %s, and is %s", strings.Join(types(old), " or "), strings.Join(types(now), " or "))
		return
	}
	if old["format"] != now["format"] {
		c.add(where, "had the format %v, and has %v", old["format"], now["format"])
	}
	for name := range in(old, "properties") {
		if in(now, "properties")[name] == nil {
			c.add(where, "does not have %s", name)
			continue
		}
		c.gives(where+"."+name, in(old, "properties")[name], in(now, "properties")[name])
	}
	if lost := missing(names(old["required"]), names(now["required"])); len(lost) > 0 {
		c.add(where, "may not have %s", strings.Join(lost, ", "))
	}
	c.inside(where, old, now, c.gives)
}

// inside compares the values of a list and of a map.
func (c *change) inside(where string, old, now object, compare func(where string, before, after any)) {
	if old["items"] != nil {
		compare(where+"[]", old["items"], now["items"])
	}
	if values, ok := old["additionalProperties"].(object); ok {
		compare(where+"{}", values, now["additionalProperties"])
	}
}

func TestBroken(t *testing.T) {
	const contract = `{"servers": [{"url": "/api/v1"}], "paths": {"/widgets/{id}": {"put": {
		"operationId": "widgetsUpdate", "x-permission": "resources.write",
		"parameters": [{"in": "path", "name": "id", "required": true, "schema": {"type": "integer"}}, {"in": "query", "name": "size", "schema": {"type": "integer", "maximum": 10}}],
		"requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Widget"}}}},
		"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Widget"}}}}, "default": {"$ref": "#/components/responses/Problem"}}
	}}}, "components": {"responses": {"Problem": {"content": {"application/problem+json": {"schema": {"type": "object", "properties": {"code": {"type": "string"}}, "required": ["code"]}}}}}, "schemas": {
		"Widget": {"type": "object", "required": ["name"], "properties": {
			"name": {"type": "string", "maxLength": 20}, "note": {"type": "string"}, "kind": {"type": "string", "enum": ["a", "b"]},
			"part": {"anyOf": [{"$ref": "#/components/schemas/Widget"}, {"type": "null"}]}, "sizes": {"type": "array", "items": {"type": "integer"}}
		}}
	}}}`
	put := func(c object) object { return in(c, "paths", "/widgets/{id}", "put") }
	widget := func(c object) object { return in(c, "components", "schemas", "Widget") }
	field := func(c object, name string) object { return in(widget(c), "properties", name) }
	const request, answer = "PUT /widgets/{id}: the request", "PUT /widgets/{id}: the answer 200"
	tests := map[string]struct {
		change func(c object)
		want   []string
	}{
		"nothing":           {func(object) {}, nil},
		"another operation": {func(c object) { in(c, "paths")["/new"] = object{"get": object{"operationId": "new"}} }, nil},
		"a new field":       {func(c object) { in(widget(c), "properties")["color"] = object{"type": "string"} }, nil},
		"a higher limit":    {func(c object) { field(c, "name")["maxLength"] = 30 }, nil},
		"one more value":    {func(c object) { field(c, "kind")["enum"] = []any{"a", "b", "c"} }, nil},
		"one more parameter": {func(c object) {
			put(c)["parameters"] = append(put(c)["parameters"].([]any), object{"in": "query", "name": "x"})
		}, nil},
		"another address":            {func(c object) { c["servers"] = []any{object{"url": "/api/v2"}} }, []string{"the address: was [map[url:/api/v1]], and is [map[url:/api/v2]]"}},
		"without the operation":      {func(c object) { delete(in(c, "paths", "/widgets/{id}"), "put") }, []string{"PUT /widgets/{id}: is not there"}},
		"another permission":         {func(c object) { put(c)["x-permission"] = "host.access" }, []string{"PUT /widgets/{id}: x-permission was resources.write, and is host.access"}},
		"only for a session":         {func(c object) { put(c)["security"] = []any{"session"} }, []string{"PUT /widgets/{id}: who can call it was <nil>, and is [session]"}},
		"without a parameter":        {func(c object) { put(c)["parameters"] = put(c)["parameters"].([]any)[:1] }, []string{"PUT /widgets/{id}: does not have the query parameter size"}},
		"a parameter that it needs":  {func(c object) { put(c)["parameters"].([]any)[1].(object)["required"] = true }, []string{"PUT /widgets/{id}: needs the query parameter size"}},
		"a lower limit":              {func(c object) { put(c)["parameters"].([]any)[1].(object)["schema"].(object)["maximum"] = 5 }, []string{"PUT /widgets/{id}: the query parameter size: has maximum 5, and had 10"}},
		"a pattern":                  {func(c object) { field(c, "note")["pattern"] = "^a" }, []string{request + ".note: has the pattern ^a, and had <nil>"}},
		"a field that it needs":      {func(c object) { widget(c)["required"] = []any{"name", "note"} }, []string{request + ": needs note"}},
		"a field that can be absent": {func(c object) { delete(widget(c), "required") }, []string{answer + ": may not have name"}},
		"without a field":            {func(c object) { delete(in(widget(c), "properties"), "note") }, []string{answer + ": does not have note", request + ": does not have note"}},
		"without a value":            {func(c object) { field(c, "kind")["enum"] = []any{"a"} }, []string{request + ".kind: only accepts a"}},
		"another type":               {func(c object) { field(c, "note")["type"] = "integer" }, []string{answer + ".note: was string, and is integer", request + ".note: cannot be string"}},
		"a value that can be null":   {func(c object) { field(c, "note")["type"] = []any{"string", "null"} }, []string{answer + ".note: was string, and is string or null"}},
		"a part that cannot be null": {func(c object) { field(c, "part")["anyOf"] = field(c, "part")["anyOf"].([]any)[:1] }, []string{request + ".part: cannot be null"}},
		"other sizes":                {func(c object) { field(c, "sizes")["items"] = object{"type": "string"} }, []string{answer + ".sizes[]: was integer, and is string", request + ".sizes[]: cannot be integer"}},
		"another error": {func(c object) {
			delete(in(c, "components", "responses", "Problem", "content", "application/problem+json", "schema", "properties"), "code")
		}, []string{"PUT /widgets/{id}: the answer default: does not have code"}},
		"another status": {func(c object) {
			in(put(c), "responses")["202"] = in(put(c), "responses")["200"]
			delete(in(put(c), "responses"), "200")
		}, []string{"PUT /widgets/{id}: does not answer 200"}},
	}
	for _, name := range slices.Sorted(maps.Keys(tests)) {
		t.Run(name, func(t *testing.T) {
			var changed object
			if err := json.Unmarshal([]byte(contract), &changed); err != nil {
				t.Fatal(err)
			}
			tests[name].change(changed)
			after, err := json.Marshal(changed)
			if err != nil {
				t.Fatal(err)
			}
			if got := broken(t, []byte(contract), after); !slices.Equal(got, tests[name].want) {
				t.Errorf("got %q, want %q", got, tests[name].want)
			}
		})
	}
}
