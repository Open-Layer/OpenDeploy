package compose

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const blog = `
services:
  web:
    image: wordpress:${VERSION:-7}
    environment:
      DB_PASSWORD: ${DB_PASSWORD:?}
      GREETING: "$$HOME ${GREETING}"
      PROJECT: ${COMPOSE_PROJECT_NAME}
      URL: ${URL:-http://${HOST:-localhost}}
    ports:
      - ${ADDRESS:-0.0.0.0}:${PORT:-8080}:80
  db:
    image: mariadb:13
    environment: ["PASSWORD=${DB_PASSWORD}"]

x-opendeploy:
  title: WordPress
  category: web
  website: https://wordpress.org
  description: { en: A blog., es: Un blog. }
  after: Open it now.
  variables:
    PORT:
      type: port
      opens: http
      label: { en: Port, es: Puerto }
    DB_PASSWORD:
      type: password
      generate: 32
      help: The one of the database.
    VERSION: { type: choice, choices: ["7", 6] }
`

func readTemplate(t *testing.T, file string) Template {
	t.Helper()
	out, err := ReadTemplate(context.Background(), file)
	if err != nil {
		t.Fatalf("the template is not valid: %v", err)
	}
	return out
}

func TestReadTemplate(t *testing.T) {
	got := readTemplate(t, blog)
	want := Template{
		Title:       "WordPress",
		Description: Text{EN: "A blog.", ES: "Un blog."},
		Category:    CategoryWeb,
		Website:     "https://wordpress.org",
		After:       Text{EN: "Open it now.", ES: "Open it now."},
		// The ones of the block, and then the rest as they are in the file.
		Questions: []Question{
			{Name: "PORT", Default: "8080", Type: TypePort, Opens: "http", Label: Text{EN: "Port", ES: "Puerto"}},
			{Name: "DB_PASSWORD", Required: true, Type: TypePassword, Generate: 32, Help: Text{EN: "The one of the database.", ES: "The one of the database."}},
			{Name: "VERSION", Default: "7", Type: TypeChoice, Choices: []string{"7", "6"}},
			{Name: "GREETING", Type: TypeText},
			{Name: "URL", Type: TypeText},
			{Name: "HOST", Default: "localhost", Type: TypeText},
			{Name: "ADDRESS", Default: "0.0.0.0", Type: TypeText},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	// The block does not change what is deployed.
	stack := load(t, blog, "DB_PASSWORD=x\nPORT=9000")
	if port := stack.Spec.Services[1].Container.Ports[0]; port.HostPort != 9000 {
		t.Errorf("the port of the stack is %+v", port)
	}
}

// A file that nobody wrote as a template is one too.
func TestAnyFileIsATemplate(t *testing.T) {
	got := readTemplate(t, `services: {web: {image: "a:${TAG}", deploy: {replicas: "${N:-2}"}, privileged: "${P:-false}", mem_limit: "${M:-64m}"}}`)
	var names []string
	for _, question := range got.Questions {
		if question.Type != TypeText || question.Label != (Text{}) {
			t.Errorf("%+v", question)
		}
		names = append(names, question.Name+"="+question.Default)
	}
	if want := []string{"TAG=", "N=2", "P=false", "M=64m"}; !slices.Equal(names, want) || got.Title != "" || got.Category != CategoryOther {
		t.Errorf("got %v and %+v", names, got)
	}
}

func TestReadTemplateRefuses(t *testing.T) {
	const services = "services: {web: {image: 'a:${V:-1}', ports: ['${PORT:-80}:80']}}\n"
	block := func(text string) string { return services + "x-opendeploy: {" + text + "}\n" }
	variable := func(text string) string { return block("variables: {PORT: {" + text + "}}") }

	for name, c := range map[string]struct {
		file string
		want string
	}{
		"a block that is a text":          {services + "x-opendeploy: hello\n", "x-opendeploy invalid"},
		"a block that is empty":           {services + "x-opendeploy:\n", "x-opendeploy invalid"},
		"an unknown field":                {block("logo: a"), "x-opendeploy.logo unknown_field"},
		"a variable in the block":         {block("title: 'a ${V}'"), "x-opendeploy.title invalid"},
		"a dollar in the block":           {block("after: {en: 'US$ 5'}"), "x-opendeploy.after.en invalid"},
		"another language":                {block("after: {fr: a}"), "x-opendeploy.after.fr unknown_field"},
		"a title without text":            {block("title: ''"), "x-opendeploy.title required"},
		"a title that is long":            {block("title: " + strings.Repeat("a", 65)), "x-opendeploy.title invalid"},
		"a title that is a list":          {block("title: [a]"), "x-opendeploy.title invalid"},
		"another category":                {block("category: games"), "x-opendeploy.category invalid"},
		"a link that runs code":           {block("website: 'javascript:alert(1)'"), "x-opendeploy.website invalid"},
		"a link with a password":          {block("website: 'https://a:b@example.com'"), "x-opendeploy.website invalid"},
		"a variable that nobody uses":     {block("variables: {OTHER: {type: port}}"), "x-opendeploy.variables.OTHER unused"},
		"another type":                    {variable("type: date"), "x-opendeploy.variables.PORT.type invalid"},
		"another type of a page":          {variable("type: harbour, opens: http"), "x-opendeploy.variables.PORT.type invalid"},
		"a default of another type":       {variable("type: boolean"), "x-opendeploy.variables.PORT.type invalid"},
		"a default that is not a choice":  {variable("type: choice, choices: [a]"), "x-opendeploy.variables.PORT.type invalid"},
		"a choice without values":         {variable("type: choice"), "x-opendeploy.variables.PORT.choices required"},
		"values of something else":        {variable("choices: ['80']"), "x-opendeploy.variables.PORT.choices invalid"},
		"a page that is not a port":       {variable("opens: http"), "x-opendeploy.variables.PORT.opens invalid"},
		"a page with another protocol":    {variable("type: port, opens: ftp"), "x-opendeploy.variables.PORT.opens invalid"},
		"a password that is short":        {variable("type: password, generate: 4"), "x-opendeploy.variables.PORT.generate invalid"},
		"a generated port":                {variable("type: port, generate: 32"), "x-opendeploy.variables.PORT.generate invalid"},
		"a field that is not supported":   {"services: {web: {build: .}}", "services.web.build unsupported"},
		"a field that Compose has not":    {"services: {web: {image: a, imagen: b}}", "services.web.imagen unknown_field"},
		"no services":                     {"services: {}", "services required"},
		"a value that repeats itself":     {services + "x-a: &a [*a]\n", " too_large"},
		"a block that repeats itself":     {services + "x-opendeploy: &a {variables: *a}\n", " too_large"},
		"too many ports":                  {"services: {web: {image: a, ports: ['1-2000:1-2000']}}", " too_large"},
		"too many ports of another field": {"x-a: &a ['1-600']\nservices: {web: {image: a, ports: *a}, db: {image: a, ports: *a}}", " too_large"},
		"a file that is long":             {services + "# " + strings.Repeat("x", maxText), " too_large"},
	} {
		start := time.Now()
		_, err := ReadTemplate(context.Background(), c.file)
		if spent := time.Since(start); spent > 2*time.Second {
			t.Errorf("%s: it needed %s", name, spent)
		}
		var invalid *Error
		if !errors.As(err, &invalid) || !slices.Equal(fields(invalid), []string{c.want}) {
			t.Errorf("%s: %+v", name, err)
		}
	}

	// A text that is not a Compose file has the message of the parser.
	_, err := ReadTemplate(context.Background(), "services: [")
	var invalid *Error
	if !errors.As(err, &invalid) || invalid.Detail == "" || len(invalid.Problems) != 0 {
		t.Errorf("%+v", err)
	}
}

// The name of a field can be a text that repeats another one.
func TestTheNamesOfATemplateCanRepeatOthers(t *testing.T) {
	_, err := ReadTemplate(context.Background(), "x-p: &p ports\nservices: {web: {image: a, *p : ['1-65535:1-65535']}}\n")
	var invalid *Error
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != CodeTooLarge {
		t.Errorf("many ports: %+v", err)
	}
	got := readTemplate(t, "x-b: &b x-opendeploy\n*b : {title: Blog, variables: {PORT: {type: port}}}\n"+small+"x-a: ${PORT}\n")
	if got.Title != "Blog" || len(got.Questions) != 1 || got.Questions[0].Type != TypePort {
		t.Errorf("the block: %+v", got)
	}
}

func TestTheOrderOfTheQuestions(t *testing.T) {
	got := readTemplate(t, small+"x-a: '$$NO ${AB:-${B}} $A ${A} ${COMPOSE_PROJECT_NAME} $${C} ${D?e}'\n")
	var names []string
	for _, question := range got.Questions {
		names = append(names, question.Name)
	}
	if want := []string{"AB", "B", "A", "D"}; !slices.Equal(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

func TestTooManyQuestions(t *testing.T) {
	var file strings.Builder
	file.WriteString("services: {web: {image: a}}\nx-opendeploy: {title: a}\nx-a:\n")
	for i := range maxQuestions + 1 {
		fmt.Fprintf(&file, "  - ${V%d}\n", i)
	}
	_, err := ReadTemplate(context.Background(), file.String())
	var invalid *Error
	if !errors.As(err, &invalid) || !slices.Equal(fields(invalid), []string{"x-opendeploy.variables too_many"}) {
		t.Errorf("%+v", err)
	}
}

func TestAbout(t *testing.T) {
	about := func(file, variables string) (Installed, bool) {
		return About(Source{Name: "blog", File: file, Variables: variables})
	}
	got, found := about(blog, "DB_PASSWORD=x\nPORT=9000\n")
	want := Installed{Title: "WordPress", Website: "https://wordpress.org", After: Text{EN: "Open it now.", ES: "Open it now."}, Pages: []Page{{Scheme: "http", Port: 9000}}}
	if !found || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v %+v", found, got)
	}
	if got, _ := about(blog, ""); len(got.Pages) != 1 || got.Pages[0].Port != 8080 {
		t.Errorf("without variables it has the pages %+v", got.Pages)
	}
	if got, _ := about(blog, "PORT=70000"); len(got.Pages) != 0 {
		t.Errorf("a port that cannot exist gives the pages %+v", got.Pages)
	}
	for name, file := range map[string]string{
		"without a block":        small,
		"with a mistake in it":   small + "x-opendeploy: {logo: a}",
		"that repeats itself":    small + "x-opendeploy: &a {variables: *a}",
		"that cannot be read":    "x-opendeploy: [",
		"with it somewhere else": "services: {web: {image: a, x-opendeploy: {title: a}}}",
	} {
		if got, found := about(file, ""); found {
			t.Errorf("a file %s says %+v", name, got)
		}
	}
}
