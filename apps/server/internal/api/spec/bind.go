package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The input of an operation is a struct. Each field says where its value
// comes from:
//
//	ID   string `path:"id"`      a parameter of the path
//	All  bool   `query:"all"`    a parameter of the query
//	Body Thing                   the JSON body; a pointer makes it optional
//
// A parameter of the query is optional unless it has required:"true". A
// field of the body is required unless its JSON tag has omitempty.

type param struct {
	name string
	in   string // "path" or "query"
	// index is the field of the input, or -1 for a parameter of DeclareParam.
	index    int
	typ      reflect.Type
	rules    rules
	required bool
}

// maxUnknownName is how much an answer says of the name of a field that does not
// exist.
const maxUnknownName = 100

type bodySpec struct {
	index    int
	typ      reflect.Type // without the pointer
	optional bool
}

type inputSpec struct {
	params []param
	body   *bodySpec
	// names are the ones of the parameters, and of every field inside the body.
	names map[string]bool
}

func buildInput(t reflect.Type) (*inputSpec, error) {
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("the input must be a struct, and %s is not", t)
	}
	in := &inputSpec{names: map[string]bool{}}
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			return nil, fmt.Errorf("the field %s of the input is not exported", f.Name)
		}
		if f.Name == "Body" {
			bodyType, optional := f.Type, false
			if bodyType.Kind() == reflect.Pointer {
				bodyType, optional = bodyType.Elem(), true
			}
			if bodyType.Kind() != reflect.Struct {
				return nil, fmt.Errorf("the body must be a struct, and %s is not", bodyType)
			}
			if err := checkBodyTags(bodyType, map[reflect.Type]bool{}, in.names); err != nil {
				return nil, err
			}
			in.body = &bodySpec{index: i, typ: bodyType, optional: optional}
			in.names["body"] = true
			continue
		}

		p := param{index: i, typ: f.Type}
		if name, ok := f.Tag.Lookup("path"); ok {
			p.name, p.in, p.required = name, "path", true
		} else if name, ok := f.Tag.Lookup("query"); ok {
			p.name, p.in, p.required = name, "query", f.Tag.Get("required") == "true"
		} else {
			return nil, fmt.Errorf("the field %s of the input needs a path or a query tag", f.Name)
		}
		if p.name == "" {
			return nil, fmt.Errorf("the field %s of the input has an empty name", f.Name)
		}
		if !supportedParam(f.Type, p.in) {
			return nil, fmt.Errorf("the field %s of the input has the type %s, which a %s parameter cannot have", f.Name, f.Type, p.in)
		}
		ru, err := parseRules(f.Tag)
		if err != nil {
			return nil, fmt.Errorf("the field %s of the input: %w", f.Name, err)
		}
		p.rules = ru
		in.params = append(in.params, p)
		in.names[p.name] = true
	}
	return in, nil
}

func supportedParam(t reflect.Type, in string) bool {
	if in == "query" {
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.String {
			return true
		}
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// checkBodyTags fails when a tag of a body type is wrong, so the mistake
// shows when the program starts. It adds the names of the fields to names.
func checkBodyTags(t reflect.Type, seen map[reflect.Type]bool, names map[string]bool) error {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t == timeType || seen[t] {
		return nil
	}
	seen[t] = true
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		if _, err := parseRules(f.Tag); err != nil {
			return fmt.Errorf("the field %s of %s: %w", f.Name, t, err)
		}
		if name, _, skip := jsonName(f); !skip {
			names[name] = true
		}
		if err := checkBodyTags(f.Type, seen, names); err != nil {
			return err
		}
	}
	return nil
}

// bind fills the input of an operation from a request and checks its rules.
func (reg *Registry) bind(w http.ResponseWriter, r *http.Request, in *inputSpec, dst any) error {
	target := reflect.ValueOf(dst).Elem()
	var problems []FieldError
	var query url.Values

	for _, p := range in.params {
		if p.index < 0 {
			// The authorizer read it.
			continue
		}
		field := target.Field(p.index)
		switch p.in {
		case "path":
			if err := setScalar(field, r.PathValue(p.name)); err != nil {
				problems = append(problems, FieldError{Field: p.name, Code: "invalid_type", Detail: err.Error()})
				continue
			}
		case "query":
			if query == nil {
				query = r.URL.Query()
			}
			values := query[p.name]
			if len(values) == 0 || (len(values) == 1 && values[0] == "") {
				if p.required {
					problems = append(problems, FieldError{Field: p.name, Code: "required", Detail: "the parameter is required"})
				}
				continue
			}
			if field.Kind() == reflect.Slice {
				field.Set(reflect.ValueOf(slices.Clone(values)).Convert(field.Type()))
			} else if err := setScalar(field, values[0]); err != nil {
				problems = append(problems, FieldError{Field: p.name, Code: "invalid_type", Detail: err.Error()})
				continue
			}
		}
		checked := field
		if checked.Kind() == reflect.Pointer {
			checked = checked.Elem()
		}
		if code, detail := p.rules.check(checked); code != "" {
			problems = append(problems, FieldError{Field: p.name, Code: code, Detail: detail})
		}
	}

	if in.body != nil {
		field := target.Field(in.body.index)
		value, err := reg.decodeBody(w, r, in.body)
		if err != nil {
			return err
		}
		if value.IsValid() {
			validateStruct(value.Elem(), "", &problems)
			if in.body.optional {
				field.Set(value)
			} else {
				field.Set(value.Elem())
			}
		}
	}

	if len(problems) > 0 {
		return &Error{
			Status: http.StatusUnprocessableEntity,
			Code:   "request.invalid",
			Detail: "the request is not valid",
			Fields: problems,
		}
	}
	return nil
}

// decodeBody reads the JSON body. It returns an invalid value when the body
// is optional and the request has none.
func (reg *Registry) decodeBody(w http.ResponseWriter, r *http.Request, body *bodySpec) (reflect.Value, error) {
	missing := func() (reflect.Value, error) {
		if body.optional {
			return reflect.Value{}, nil
		}
		return reflect.Value{}, BadRequest("request.body_required", "the request needs a JSON body")
	}
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return missing()
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return reflect.Value{}, NewError(http.StatusUnsupportedMediaType, "request.unsupported_media_type", "the body must be application/json")
	}

	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, reg.MaxBodyBytes))
	decoder.DisallowUnknownFields()
	value := reflect.New(body.typ)
	if err := decoder.Decode(value.Interface()); err != nil {
		if errors.Is(err, io.EOF) {
			return missing()
		}
		return reflect.Value{}, bodyError(err)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
			return reflect.Value{}, bodyError(err)
		}
		return reflect.Value{}, BadRequest("request.invalid_json", "the body must be a single JSON document")
	}
	return value, nil
}

func bodyError(err error) error {
	var tooLarge *http.MaxBytesError
	var wrongType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		return NewError(http.StatusRequestEntityTooLarge, "request.too_large", "the body is larger than "+strconv.FormatInt(tooLarge.Limit, 10)+" bytes")
	case errors.As(err, &wrongType):
		return Invalid(wrongType.Field, "invalid_type", "it must be a JSON "+jsonKind(wrongType.Type))
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		// Whoever sent the name chose it, so it can be as long as the body.
		name := []rune(strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`))
		return Invalid(string(name[:min(len(name), maxUnknownName)]), "unknown", "the body does not have this field")
	default:
		return BadRequest("request.invalid_json", "the body is not valid JSON")
	}
}

func jsonKind(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Slice, reflect.Array:
		return "list"
	case reflect.Struct, reflect.Map:
		return "object"
	default:
		return "number"
	}
}

func setScalar(field reflect.Value, raw string) error {
	if field.Kind() == reflect.Pointer {
		value := reflect.New(field.Type().Elem())
		if err := setScalar(value.Elem(), raw); err != nil {
			return err
		}
		field.Set(value)
		return nil
	}
	switch field.Kind() {
	case reflect.String:
		field.SetString(raw)
	case reflect.Bool:
		switch raw {
		case "true", "1":
			field.SetBool(true)
		case "false", "0":
			field.SetBool(false)
		default:
			return errors.New("it must be true or false")
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number, err := strconv.ParseInt(raw, 10, field.Type().Bits())
		if err != nil {
			return errors.New("it must be a whole number")
		}
		field.SetInt(number)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		number, err := strconv.ParseUint(raw, 10, field.Type().Bits())
		if err != nil {
			return errors.New("it must be a whole number that is not negative")
		}
		field.SetUint(number)
	case reflect.Float32, reflect.Float64:
		number, err := strconv.ParseFloat(raw, field.Type().Bits())
		if err != nil {
			return errors.New("it must be a number")
		}
		field.SetFloat(number)
	default:
		return fmt.Errorf("unsupported type %s", field.Type())
	}
	return nil
}

var timeType = reflect.TypeFor[time.Time]()

// maxFieldErrors limits the answer to a request with many wrong fields.
const maxFieldErrors = 20

type fieldPlan struct {
	index    int
	name     string
	omit     bool
	embedded bool
	rules    rules
}

var plans sync.Map // reflect.Type -> []fieldPlan

func planFor(t reflect.Type) []fieldPlan {
	if cached, ok := plans.Load(t); ok {
		return cached.([]fieldPlan)
	}
	var plan []fieldPlan
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, omit, skip := jsonName(f)
		if skip {
			continue
		}
		// The tags were checked when the operation was registered.
		ru, _ := parseRules(f.Tag)
		plan = append(plan, fieldPlan{index: i, name: name, omit: omit, embedded: embedded(f), rules: ru})
	}
	plans.Store(t, plan)
	return plan
}

// validateStruct checks the fields of a decoded body. JSON cannot tell a
// missing number or boolean from zero, so only strings, lists, objects and
// pointers are reported as missing.
func validateStruct(v reflect.Value, prefix string, problems *[]FieldError) {
	for _, plan := range planFor(v.Type()) {
		if len(*problems) >= maxFieldErrors {
			return
		}
		field := v.Field(plan.index)
		if plan.embedded {
			if field.Kind() == reflect.Pointer {
				if field.IsNil() {
					continue
				}
				field = field.Elem()
			}
			validateStruct(field, prefix, problems)
			continue
		}

		path := plan.name
		if prefix != "" {
			path = prefix + "." + plan.name
		}
		if field.IsZero() {
			if plan.omit {
				continue
			}
			switch field.Kind() {
			case reflect.String, reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface:
				*problems = append(*problems, FieldError{Field: path, Code: "required", Detail: "the field is required"})
				continue
			}
		}
		for field.Kind() == reflect.Pointer {
			field = field.Elem()
		}
		if code, detail := plan.rules.check(field); code != "" {
			*problems = append(*problems, FieldError{Field: path, Code: code, Detail: detail})
			continue
		}
		validateInner(field, path, problems)
	}
}

func validateInner(v reflect.Value, path string, problems *[]FieldError) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() != timeType {
			validateStruct(v, path, problems)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			validateInner(v.Index(i), path+"["+strconv.Itoa(i)+"]", problems)
		}
	case reflect.Map:
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
		for _, key := range keys {
			validateInner(v.MapIndex(key), path+"."+key.String(), problems)
		}
	}
}
