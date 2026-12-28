package compose

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/template"
	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v4"
)

// blockName is the field of a Compose file that describes a template. Docker
// Compose ignores the fields that start with "x-".
//
// See docs/adr/0010-application-catalog.md.
const blockName = "x-opendeploy"

// The categories of the catalog. A template without one is in CategoryOther.
const (
	CategoryDatabase = "database"
	CategoryWeb      = "web"
	CategoryData     = "data"
	CategoryTools    = "tools"
	CategoryOther    = "other"
)

// Categories lists them, in the order of the catalog.
var Categories = []string{CategoryDatabase, CategoryWeb, CategoryData, CategoryTools, CategoryOther}

// The types of the questions of a template.
const (
	TypeText     = "text"
	TypeNumber   = "number"
	TypePort     = "port"
	TypePassword = "password"
	TypeBoolean  = "boolean"
	TypeAddress  = "address"
	TypeChoice   = "choice"
)

var questionTypes = []string{TypeText, TypeNumber, TypePort, TypePassword, TypeBoolean, TypeAddress, TypeChoice}

// The most that a block can have. They keep a card and a form readable.
const (
	maxTitle     = 64
	maxSentence  = 300
	maxNote      = 1000
	maxQuestions = 50
	maxChoices   = 50
	// A shorter password is easy to guess, and some applications refuse a
	// longer one.
	minPassword = 12
	maxPassword = 128
)

// Text is something that a person reads, in the languages of the panel. Both
// are the same when the template only has one.
type Text struct {
	EN string
	ES string
}

// Question is a variable of a template that a person can answer.
type Question struct {
	Name string
	// Default is the value of the file when nobody writes one.
	Default string
	// Required says that the file cannot be deployed without a value.
	Required bool
	// Label and Help are empty when the block does not have them.
	Label Text
	Help  Text
	Type  string
	// Generate is the length of the password that the panel makes, or zero.
	Generate int
	// Choices are the values that a TypeChoice can have.
	Choices []string
	// Opens is "http" or "https" when a browser can open the port.
	Opens string
}

// Template is a Compose file that asks something before it is deployed.
type Template struct {
	// Title is empty when the file has no block, or the block has no title.
	Title       string
	Description Text
	Category    string
	Website     string
	// After is what a person has to know once it is installed.
	After     Text
	Questions []Question
}

// ReadTemplate reads a template. It finds what is wrong and does not depend
// on the answers: the rest is known when somebody installs it. The error is
// an *Error when the file is the problem.
func ReadTemplate(ctx context.Context, file string) (out Template, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			out, err = Template{}, &Error{Detail: crashed}
		}
	}()
	done, err := turn(ctx)
	if err != nil {
		return Template{}, err
	}
	defer done()
	found, err := open(file)
	if err != nil {
		return Template{}, err
	}
	// The variables stay as they are, so the parser does not count the ports.
	if ports := found.ports(); ports > maxPorts {
		return Template{}, tooLarge(false, errTooManyPorts.Error())
	}
	model, err := loader.LoadModelWithContext(ctx, types.ConfigDetails{
		WorkingDir:  "/nonexistent",
		ConfigFiles: []types.ConfigFile{{Filename: fileName, Content: []byte(file)}},
	}, func(o *loader.Options) {
		alone(o)
		o.SetProjectName("template", true)
		o.SkipInterpolation = true
	})
	if err != nil {
		return Template{}, unreadable(ctx, err)
	}
	problems := unsupported(model, supported, "")
	out, more := describe(found)
	if problems = append(problems, more...); len(problems) > 0 {
		return Template{}, &Error{Problems: problems}
	}
	if services, _ := model["services"].(map[string]any); len(services) == 0 {
		return Template{}, &Error{Problems: []Problem{{Field: "services", Code: CodeRequired, Detail: "a template needs a service"}}}
	}
	return out, nil
}

// Describe returns what a template says about itself, without checking the
// rest of its file. It is empty when the panel cannot read it.
func Describe(file string) Template {
	found, err := open(file)
	if err != nil {
		return Template{Category: CategoryOther}
	}
	out, problems := describe(found)
	if len(problems) > 0 {
		return Template{Category: CategoryOther}
	}
	return out
}

// Page is an address of an application that a browser can open.
type Page struct {
	Scheme string
	Port   int
}

// Installed is what the block of a stack says about it once it is deployed.
type Installed struct {
	Title   string
	Website string
	After   Text
	Pages   []Page
}

// About returns what the file of a stack says about itself, and false when it
// has no block that the panel can read. The file was already checked, so a
// mistake in the block is not a problem of the stack.
func About(source Source) (Installed, bool) {
	// Most stacks do not come from a template.
	if !strings.Contains(source.File, blockName) {
		return Installed{}, false
	}
	found, err := open(source.File)
	if err != nil || found.block() == nil {
		return Installed{}, false
	}
	described, problems := describe(found)
	values, err := variables(source.Variables)
	if err != nil || len(problems) > 0 {
		return Installed{}, false
	}
	out := Installed{Title: described.Title, Website: described.Website, After: described.After}
	for _, question := range described.Questions {
		value := values[question.Name]
		if value == "" {
			value = question.Default
		}
		if port, err := strconv.ParseUint(value, 10, 16); question.Opens != "" && err == nil && port > 0 {
			out.Pages = append(out.Pages, Page{Scheme: question.Opens, Port: int(port)})
		}
	}
	return out, true
}

// open reads a file inside the limits of the panel, without the parser.
func open(file string) (contents, error) {
	if len(file) > maxText {
		return contents{}, tooLarge(false, fmt.Sprintf("the file has more than %d KB", maxText>>10))
	}
	return survey(file)
}

// follow returns what a node is, when it repeats another one.
func follow(node *yaml.Node) *yaml.Node {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}

// root returns the fields of a document, or nil.
func root(document *yaml.Node) *yaml.Node {
	if document.Kind == yaml.DocumentNode && len(document.Content) > 0 {
		document = follow(document.Content[0])
	}
	if document == nil || document.Kind != yaml.MappingNode {
		return nil
	}
	return document
}

// block returns the part of the file that describes the template, or nil. The
// last document wins, as for the parser.
func (c contents) block() *yaml.Node {
	var out *yaml.Node
	for _, document := range c.documents {
		if fields := root(document); fields != nil {
			for i := 0; i+1 < len(fields.Content); i += 2 {
				if nameOf(fields.Content[i]) == blockName {
					out = follow(fields.Content[i+1])
				}
			}
		}
	}
	return out
}

// ports counts the ports of a file whose variables have no value yet.
func (c contents) ports() int {
	total := 0
	var look func(node *yaml.Node, inPorts bool)
	look = func(node *yaml.Node, inPorts bool) {
		if node = follow(node); node == nil || total > maxPorts {
			return
		}
		if node.Kind == yaml.ScalarNode && inPorts {
			total += countPorts(node.Value)
		}
		for i, child := range node.Content {
			switch {
			case node.Kind != yaml.MappingNode:
				look(child, inPorts)
			case i%2 == 1:
				look(child, inPorts || nameOf(node.Content[i-1]) == "ports")
			}
		}
	}
	for _, document := range c.documents {
		look(document, false)
	}
	return total
}

// variableName finds the names of the variables of a text, in their order. The
// first half takes the "$$" that are a "$", so they do not start a name.
var variableName = regexp.MustCompile(`\$\$|\$\{?([a-zA-Z_][a-zA-Z0-9_]*)`)

// questions returns the variables that a file uses, in the order of the file.
func (c contents) questions() []Question {
	var (
		out   []Question
		known = map[string]int{}
		seen  = map[*yaml.Node]bool{}
		look  func(node *yaml.Node, top bool)
	)
	look = func(node *yaml.Node, top bool) {
		if node = follow(node); node == nil || seen[node] {
			return
		}
		seen[node] = true
		if node.Kind == yaml.ScalarNode && strings.Contains(node.Value, "$") {
			found := template.ExtractVariables(map[string]any{"": node.Value}, template.DefaultPattern)
			for _, match := range variableName.FindAllStringSubmatch(node.Value, -1) {
				name := match[1]
				// The panel gives a value to the first one of these.
				if _, uses := found[name]; name == "COMPOSE_PROJECT_NAME" || !uses {
					continue
				}
				at, seen := known[name]
				if !seen {
					at, known[name] = len(out), len(out)
					out = append(out, Question{Name: name, Type: TypeText})
				}
				out[at].Required = out[at].Required || found[name].Required
				// A default that uses other variables is not a value.
				if value := found[name].DefaultValue; out[at].Default == "" && !strings.Contains(value, "$") {
					out[at].Default = value
				}
			}
		}
		for i, child := range node.Content {
			if node.Kind != yaml.MappingNode {
				look(child, node.Kind == yaml.DocumentNode)
			} else if i%2 == 1 && (!top || nameOf(node.Content[i-1]) != blockName) {
				look(child, false)
			}
		}
	}
	for _, document := range c.documents {
		look(document, false)
	}
	return out
}

// describer reads the block of a template, and keeps what is wrong in it.
type describer struct {
	problems []Problem
}

func (d *describer) fail(field, code, detail string) {
	d.problems = append(d.problems, Problem{Field: field, Code: code, Detail: detail})
}

// describe turns the block of a file and its variables into a template.
func describe(found contents) (Template, []Problem) {
	out := Template{Category: CategoryOther, Questions: found.questions()}
	block := found.block()
	if block == nil {
		return out, nil
	}
	d := &describer{}
	d.fields(block, blockName, func(name, path string, value *yaml.Node) bool {
		switch name {
		case "title":
			out.Title = d.line(value, path, maxTitle)
		case "description":
			out.Description = d.text(value, path, maxSentence)
		case "category":
			out.Category = d.oneOf(value, path, Categories)
		case "website":
			out.Website = d.address(value, path)
		case "after":
			out.After = d.text(value, path, maxNote)
		case "variables":
			out.Questions = d.questions(value, path, out.Questions)
		default:
			return false
		}
		return true
	})
	if len(d.problems) == 0 && len(out.Questions) > maxQuestions {
		d.fail(blockName+".variables", CodeTooMany, fmt.Sprintf("a template can ask %d questions", maxQuestions))
	}
	return out, d.problems
}

// fields goes through the fields of a part of the block. read returns false
// for the ones that it does not know.
func (d *describer) fields(node *yaml.Node, path string, read func(name, path string, value *yaml.Node) bool) {
	if node = follow(node); node == nil || node.Kind != yaml.MappingNode {
		d.fail(path, CodeInvalid, "it must be a mapping")
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		name := nameOf(node.Content[i])
		if field := path + "." + name; !read(name, field, follow(node.Content[i+1])) {
			d.fail(field, CodeUnknown, "a template has no field with this name here")
		}
	}
}

// line reads a value of the block.
func (d *describer) line(node *yaml.Node, path string, longest int) string {
	if node == nil || node.Kind != yaml.ScalarNode {
		d.fail(path, CodeInvalid, "it must be a text")
		return ""
	}
	value := strings.TrimSpace(node.Value)
	switch {
	// The parser looks for variables here too, and a deployment would fail.
	case strings.Contains(value, "$"):
		d.fail(path, CodeInvalid, "it cannot have a $")
	case utf8.RuneCountInString(value) > longest:
		d.fail(path, CodeInvalid, fmt.Sprintf("it can have %d characters", longest))
	case value == "":
		d.fail(path, CodeRequired, "it is empty")
	}
	return value
}

// text reads one text, or one for each language.
func (d *describer) text(node *yaml.Node, path string, longest int) Text {
	if node != nil && node.Kind == yaml.ScalarNode {
		value := d.line(node, path, longest)
		return Text{EN: value, ES: value}
	}
	var out Text
	d.fields(node, path, func(name, path string, value *yaml.Node) bool {
		switch name {
		case "en":
			out.EN = d.line(value, path, longest)
		case "es":
			out.ES = d.line(value, path, longest)
		default:
			return false
		}
		return true
	})
	if out.EN == "" {
		out.EN = out.ES
	}
	if out.ES == "" {
		out.ES = out.EN
	}
	return out
}

func (d *describer) oneOf(node *yaml.Node, path string, values []string) string {
	before := len(d.problems)
	value := d.line(node, path, maxTitle)
	if len(d.problems) == before && !slices.Contains(values, value) {
		d.fail(path, CodeInvalid, "it must be one of "+strings.Join(values, ", "))
	}
	return value
}

func (d *describer) between(node *yaml.Node, path string, least, most int) int {
	value, err := strconv.Atoi(d.line(node, path, maxTitle))
	if err != nil || value < least || value > most {
		d.fail(path, CodeInvalid, fmt.Sprintf("it must be a number from %d to %d", least, most))
	}
	return value
}

// address reads one that the panel shows as a link.
func (d *describer) address(node *yaml.Node, path string) string {
	value := d.line(node, path, maxSentence)
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		d.fail(path, CodeInvalid, "it must be an address that starts with https://")
		return ""
	}
	return value
}

// questions adds what the block says to the variables of the file. The ones of
// the block go first, in its order.
func (d *describer) questions(node *yaml.Node, path string, found []Question) []Question {
	var out []Question
	d.fields(node, path, func(name, path string, value *yaml.Node) bool {
		at := slices.IndexFunc(found, func(q Question) bool { return q.Name == name })
		if at < 0 {
			d.fail(path, CodeUnused, "the file does not use this variable")
			return true
		}
		out = append(out, d.question(value, path, found[at]))
		return true
	})
	for _, question := range found {
		if !slices.ContainsFunc(out, func(q Question) bool { return q.Name == question.Name }) {
			out = append(out, question)
		}
	}
	return out
}

var wholeNumber = regexp.MustCompile(`^-?\d{1,15}$`)

func (d *describer) question(node *yaml.Node, path string, out Question) Question {
	d.fields(node, path, func(name, path string, value *yaml.Node) bool {
		switch name {
		case "label":
			out.Label = d.text(value, path, maxTitle)
		case "help":
			out.Help = d.text(value, path, maxSentence)
		case "type":
			out.Type = d.oneOf(value, path, questionTypes)
		case "generate":
			out.Generate = d.between(value, path, minPassword, maxPassword)
		case "opens":
			out.Opens = d.oneOf(value, path, []string{"http", "https"})
		case "choices":
			if value == nil || value.Kind != yaml.SequenceNode || len(value.Content) == 0 || len(value.Content) > maxChoices {
				d.fail(path, CodeInvalid, fmt.Sprintf("it must be a list with up to %d values", maxChoices))
				return true
			}
			for i, item := range value.Content {
				out.Choices = append(out.Choices, d.line(follow(item), fmt.Sprintf("%s[%d]", path, i), maxSentence))
			}
		default:
			return false
		}
		return true
	})
	// What goes with a type that does not exist is not one more mistake.
	if !slices.Contains(questionTypes, out.Type) {
		return out
	}
	belongs := func(present bool, field, kind string) {
		if present && out.Type != kind {
			d.fail(path+"."+field, CodeInvalid, "it is only for the type "+kind)
		}
	}
	belongs(out.Generate != 0, "generate", TypePassword)
	belongs(out.Opens != "", "opens", TypePort)
	belongs(out.Choices != nil, "choices", TypeChoice)
	if out.Type == TypeChoice && out.Choices == nil {
		d.fail(path+".choices", CodeRequired, "a choice needs its values")
	}
	if out.Default != "" && !fits(out) {
		d.fail(path+".type", CodeInvalid, "the default of the variable in the file is not of this type")
	}
	return out
}

// fits says whether the default of a question is one of its answers.
func fits(q Question) bool {
	switch q.Type {
	case TypeNumber:
		return wholeNumber.MatchString(q.Default)
	case TypePort:
		port, err := strconv.ParseUint(q.Default, 10, 16)
		return err == nil && port > 0
	case TypeBoolean:
		return q.Default == "true" || q.Default == "false"
	case TypeChoice:
		return q.Choices == nil || slices.Contains(q.Choices, q.Default)
	}
	return true
}
