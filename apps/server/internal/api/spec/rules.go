package spec

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// rules are the limits of a field, written in its struct tags. The names of
// the tags are the names of JSON Schema, so the contract shows the same
// limits that the server checks.
//
//	doc:"text"       description for the contract
//	example:"text"   example for the contract
//	format:"name"    format for the contract, as "uri". It is not checked.
//	enum:"a,b,c"     allowed values of a string, or of each string of a list
//	pattern:"regex"  regular expression that a string must match
//	minLength, maxLength   limits of the characters of a string
//	minimum, maximum       limits of a number
//	minItems, maxItems     limits of the elements of a list
type rules struct {
	doc       string
	example   string
	format    string
	enum      []string
	pattern   *regexp.Regexp
	minLength *int
	maxLength *int
	minimum   *float64
	maximum   *float64
	minItems  *int
	maxItems  *int
}

func parseRules(tag reflect.StructTag) (rules, error) {
	ru := rules{
		doc:     tag.Get("doc"),
		example: tag.Get("example"),
		format:  tag.Get("format"),
	}
	if value, ok := tag.Lookup("enum"); ok {
		ru.enum = strings.Split(value, ",")
	}
	if value, ok := tag.Lookup("pattern"); ok {
		pattern, err := regexp.Compile(value)
		if err != nil {
			return ru, fmt.Errorf("pattern %q: %w", value, err)
		}
		ru.pattern = pattern
	}
	for name, target := range map[string]**int{
		"minLength": &ru.minLength,
		"maxLength": &ru.maxLength,
		"minItems":  &ru.minItems,
		"maxItems":  &ru.maxItems,
	} {
		value, ok := tag.Lookup(name)
		if !ok {
			continue
		}
		number, err := strconv.Atoi(value)
		if err != nil || number < 0 {
			return ru, fmt.Errorf("%s %q is not a positive number", name, value)
		}
		*target = &number
	}
	for name, target := range map[string]**float64{
		"minimum": &ru.minimum,
		"maximum": &ru.maximum,
	} {
		value, ok := tag.Lookup(name)
		if !ok {
			continue
		}
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return ru, fmt.Errorf("%s %q is not a number", name, value)
		}
		*target = &number
	}
	return ru, nil
}

// check returns the code and the explanation of the first rule that a value
// breaks, or two empty strings.
func (ru rules) check(v reflect.Value) (code, detail string) {
	switch v.Kind() {
	case reflect.String:
		return ru.checkString(v.String())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return ru.checkNumber(float64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return ru.checkNumber(float64(v.Uint()))
	case reflect.Float32, reflect.Float64:
		return ru.checkNumber(v.Float())
	case reflect.Slice, reflect.Array:
		if ru.minItems != nil && v.Len() < *ru.minItems {
			return "too_few", fmt.Sprintf("it needs at least %d elements", *ru.minItems)
		}
		if ru.maxItems != nil && v.Len() > *ru.maxItems {
			return "too_many", fmt.Sprintf("it accepts at most %d elements", *ru.maxItems)
		}
		if v.Type().Elem().Kind() == reflect.String {
			for i := range v.Len() {
				if code, detail := ru.checkString(v.Index(i).String()); code != "" {
					return code, detail
				}
			}
		}
	}
	return "", ""
}

func (ru rules) checkString(s string) (code, detail string) {
	length := utf8.RuneCountInString(s)
	if ru.minLength != nil && length < *ru.minLength {
		return "too_short", fmt.Sprintf("it needs at least %d characters", *ru.minLength)
	}
	if ru.maxLength != nil && length > *ru.maxLength {
		return "too_long", fmt.Sprintf("it accepts at most %d characters", *ru.maxLength)
	}
	if ru.enum != nil && !slices.Contains(ru.enum, s) {
		return "not_allowed", "it must be one of: " + strings.Join(ru.enum, ", ")
	}
	if ru.pattern != nil && !ru.pattern.MatchString(s) {
		return "invalid_format", "it does not have the expected format"
	}
	return "", ""
}

func (ru rules) checkNumber(n float64) (code, detail string) {
	if ru.minimum != nil && n < *ru.minimum {
		return "too_small", "it must be at least " + strconv.FormatFloat(*ru.minimum, 'f', -1, 64)
	}
	if ru.maximum != nil && n > *ru.maximum {
		return "too_large", "it must be at most " + strconv.FormatFloat(*ru.maximum, 'f', -1, 64)
	}
	return "", ""
}

// apply writes the rules in a schema of the contract. The limits of the
// strings of a list go to the schema of its elements.
func (ru rules) apply(schema map[string]any) {
	if ru.doc != "" {
		schema["description"] = ru.doc
	}
	if ru.example != "" {
		var example any = ru.example
		if kind := schema["type"]; kind == "integer" || kind == "number" || kind == "boolean" {
			if err := json.Unmarshal([]byte(ru.example), &example); err != nil {
				panic(fmt.Sprintf("spec: the example %q is not a value of the type %v", ru.example, kind))
			}
		}
		schema["examples"] = []any{example}
	}
	if ru.minItems != nil {
		schema["minItems"] = *ru.minItems
	}
	if ru.maxItems != nil {
		schema["maxItems"] = *ru.maxItems
	}
	if ru.minimum != nil {
		schema["minimum"] = *ru.minimum
	}
	if ru.maximum != nil {
		schema["maximum"] = *ru.maximum
	}

	target := schema
	if items, ok := schema["items"].(map[string]any); ok && items["type"] == "string" {
		target = items
	}
	if ru.format != "" {
		target["format"] = ru.format
	}
	if ru.enum != nil {
		values := make([]any, len(ru.enum))
		for i, value := range ru.enum {
			values[i] = value
		}
		target["enum"] = values
	}
	if ru.pattern != nil {
		target["pattern"] = ru.pattern.String()
	}
	if ru.minLength != nil {
		target["minLength"] = *ru.minLength
	}
	if ru.maxLength != nil {
		target["maxLength"] = *ru.maxLength
	}
}

// jsonName returns the name of a field in JSON, whether it can be left out,
// and whether JSON ignores it.
func jsonName(f reflect.StructField) (name string, omit, skip bool) {
	tag, ok := f.Tag.Lookup("json")
	if !ok {
		return f.Name, false, false
	}
	if tag == "-" {
		return "", false, true
	}
	name, options, _ := strings.Cut(tag, ",")
	if name == "" {
		name = f.Name
	}
	for option := range strings.SplitSeq(options, ",") {
		if option == "omitempty" || option == "omitzero" {
			omit = true
		}
	}
	return name, omit, false
}

// embedded says whether the fields of an anonymous struct field appear in
// the JSON of its parent, as encoding/json does when it has no name.
func embedded(f reflect.StructField) bool {
	if !f.Anonymous {
		return false
	}
	if tag, ok := f.Tag.Lookup("json"); ok {
		if name, _, _ := strings.Cut(tag, ","); name != "" {
			return false
		}
	}
	t := f.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Struct
}
