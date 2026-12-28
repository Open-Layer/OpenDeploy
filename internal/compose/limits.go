package compose

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// The parser does the work that a text asks for, however much it is, and
// nothing can stop it once it starts. A text of a few lines can describe
// gigabytes: a variable that repeats another one twice, a list that repeats
// another list. These limits are far from what a real stack needs, and the
// most expensive text inside them takes a few seconds.
const (
	// maxText is the size of the file, and of the variables, in bytes.
	maxText = 256 << 10
	// maxVariables is how many variables a stack has.
	maxVariables = 1000
	// maxValues is how many values a file has, after writing again the ones
	// that it repeats with an alias.
	maxValues = 50_000
	// maxGrowth is how much text can come from the values of the variables,
	// in bytes.
	maxGrowth = 8 << 20
	// maxPorts is how many ports a stack has. The parser writes a range as
	// one port after another.
	maxPorts = 1000
	// maxSearch is the work of looking for variables. See searchCost.
	maxSearch int64 = 2 << 30
)

func tooLarge(inVariables bool, detail string) error {
	return &Error{InVariables: inVariables, Problems: []Problem{{Code: CodeTooLarge, Detail: detail}}}
}

// searchCost estimates the work of replacing the variables of a text. The
// parser reads the rest of the text again for each variable, and once more
// for each variable that is inside the default value of another one.
func searchCost(text string) int64 {
	variables, length := int64(strings.Count(text, "$")), int64(len(text))
	if variables == 0 {
		return length
	}
	var depth, deepest int64
	for i := range len(text) {
		switch {
		case text[i] == '{' && i > 0 && text[i-1] == '$':
			depth++
			deepest = max(deepest, depth)
		case text[i] == '}' && depth > 0:
			depth--
		}
	}
	return min(length*variables, maxSearch+1) * (deepest + 1)
}

// contents is what a file has, before the parser reads it.
type contents struct {
	// texts are the ones that can have variables.
	texts []any
}

// size is how much a part of a file is, with what it repeats.
type size struct {
	values int
	search int64
}

func (s *size) add(other size) {
	// They stop at the limit, so that no sum is too large for a number.
	s.values = min(s.values+other.values, maxValues+1)
	s.search = min(s.search+other.search, maxSearch+1)
}

// survey reads a file without writing again what it repeats, and fails if the
// whole of it is more than the panel accepts.
func survey(file string) (contents, error) {
	var out contents
	var total size
	documents := 0
	decoder := yaml.NewDecoder(bytes.NewReader([]byte(file)))
	for {
		var root yaml.Node
		err := decoder.Decode(&root)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return contents{}, &Error{Detail: err.Error()}
		}
		documents++
		total.add(out.measure(&root, map[*yaml.Node]size{}))
		// The parser checks everything again after each document.
		if total.values*documents > maxValues {
			return contents{}, tooLarge(false, fmt.Sprintf("the file has more than %d values, counting the ones that it repeats", maxValues))
		}
		if total.search > maxSearch {
			return contents{}, tooLarge(false, "the file has too many variables in texts that are too long")
		}
	}
	return out, nil
}

func (c *contents) measure(node *yaml.Node, known map[*yaml.Node]size) size {
	if node == nil {
		return size{}
	}
	if node.Kind == yaml.AliasNode {
		return c.measure(node.Alias, known)
	}
	if already, found := known[node]; found {
		return already
	}
	// If the node repeats itself, it finds this. The parser refuses it.
	known[node] = size{values: 1}

	total := size{values: 1}
	if node.Kind == yaml.ScalarNode {
		total.search = searchCost(node.Value)
		if strings.Contains(node.Value, "$") {
			c.texts = append(c.texts, node.Value)
		}
	}
	for i, child := range node.Content {
		// The names of the fields cannot have variables.
		if node.Kind == yaml.MappingNode && i%2 == 0 {
			total.add(size{values: 1})
			continue
		}
		total.add(c.measure(child, known))
	}
	known[node] = total
	return total
}

// countPorts returns how many ports a line has, as 11 for "8000-8010:80-90".
func countPorts(line string) int {
	most := 1
	for part := range strings.FieldsFuncSeq(line, func(r rune) bool { return r == ':' || r == '/' }) {
		from, to, isRange := strings.Cut(part, "-")
		if !isRange {
			continue
		}
		first, err := strconv.ParseUint(from, 10, 16)
		last, err2 := strconv.ParseUint(to, 10, 16)
		if err == nil && err2 == nil && last > first {
			most = max(most, int(last-first)+1)
		}
	}
	return most
}

// allowance gives values of variables until they add up to too much text.
type allowance struct {
	left  int
	spent bool
}

func newAllowance() *allowance { return &allowance{left: maxGrowth} }

// lookup returns a function that finds a value in some variables. When there
// is nothing left, the values are empty, and spent says so.
func (a *allowance) lookup(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, found := values[name]
		if a.spent || len(value) > a.left {
			a.spent = true
			return "", found
		}
		a.left -= len(value)
		return value, found
	}
}
