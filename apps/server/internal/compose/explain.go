package compose

import (
	"regexp"
	"strings"
)

// The parser says what is wrong with a text, and not with a code. These are
// the mistakes that people make most, so the panel turns them into problems
// of a field: the interface can explain them in the language of the person,
// and show where they are. What is not here stays as the parser says it.
var mistakes = []struct {
	text   *regexp.Regexp
	field  string
	code   string
	detail string
}{
	{regexp.MustCompile(`^validating \S+: (\S+) false schema$`), "$1", CodeUnknown, ""},
	{regexp.MustCompile(`^validating \S+: (\S*) additional properties '([^']+)'.* not allowed$`), "$1.$2", CodeUnknown, ""},
	{regexp.MustCompile(`^validating \S+: (\S+) (must be .+)$`), "$1", CodeInvalid, "it $2"},
	{regexp.MustCompile(`^service "([^"]+)" has neither an image nor a build context specified: `), "services.$1.image", CodeRequired, "a service needs an image"},
	{regexp.MustCompile(`^service "([^"]+)" depends on undefined service "([^"]+)": `), "services.$1.depends_on", CodeUndefined, "$2"},
	{regexp.MustCompile(`^service "([^"]+)" refers to undefined (network|volume|config|secret) (\S+): `), "services.$1.${2}s", CodeUndefined, "$3"},
}

// explain finds the problem that a message of the parser is about.
func explain(message string) (Problem, bool) {
	for _, mistake := range mistakes {
		match := mistake.text.FindStringSubmatchIndex(message)
		if match == nil {
			continue
		}
		expand := func(template string) string {
			return string(mistake.text.ExpandString(nil, template, message, match))
		}
		detail := expand(mistake.detail)
		if mistake.code == CodeUnknown {
			detail = "a Compose file has no field with this name here"
		}
		return Problem{Field: indexes(strings.TrimPrefix(expand(mistake.field), ".")), Code: mistake.code, Detail: detail}, true
	}
	return Problem{}, false
}

// indexes writes the positions of a path as the rest of the problems do:
// "services.web.ports.0" is "services.web.ports[0]".
func indexes(path string) string {
	var out strings.Builder
	for i, part := range strings.Split(path, ".") {
		switch {
		case i > 2 && part != "" && strings.Trim(part, "0123456789") == "":
			out.WriteString("[" + part + "]")
			continue
		case i > 0:
			out.WriteByte('.')
		}
		out.WriteString(part)
	}
	return out.String()
}
