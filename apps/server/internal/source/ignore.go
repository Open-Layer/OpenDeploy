package source

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// ignoreRule is a line of a .dockerignore.
type ignoreRule struct {
	parts []string
	// keep brings back what the lines before leave out.
	keep bool
}

// Ignore says what does not go to a build.
type Ignore []ignoreRule

// maxPieces is how many parts all the lines can have together. Each file of the
// repository is compared with all of them.
const maxPieces = 4000

// ReadIgnore reads a .dockerignore, as the documentation of Docker describes
// it: the last line that matches a path decides.
func ReadIgnore(text string) (Ignore, error) {
	var out Ignore
	pieces := 0
	for line := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(line)
		rule := ignoreRule{}
		if rest, found := strings.CutPrefix(line, "!"); found {
			rule.keep, line = true, strings.TrimSpace(rest)
		}
		if line == "" {
			continue
		}
		// A path starts always at the folder of the build.
		if line = path.Clean("/" + line)[1:]; line == "" {
			// "." or "/" say nothing in Docker either.
			continue
		}
		rule.parts = strings.Split(line, "/")
		if pieces += len(rule.parts); pieces > maxPieces {
			// Without some lines, the image could have what they leave out.
			return nil, fmt.Errorf("%w: the .dockerignore has too many lines", ErrTooLarge)
		}
		out = append(out, rule)
	}
	return out, nil
}

// LeavesOut says whether a path does not go to the build.
func (rules Ignore) LeavesOut(name string) bool {
	if len(rules) == 0 {
		return false
	}
	out, parts := false, strings.Split(name, "/")
	for _, rule := range rules {
		if rule.keep == out && rule.matches(parts) {
			out = !rule.keep
		}
	}
	return out
}

// matches says whether a rule is about a path, or about a folder where it is.
//
// It compares them part by part. "**" is any number of parts.
func (rule ignoreRule) matches(parts []string) bool {
	// possible[i] says whether the pattern until now matches the first i
	// parts. This way the work grows with their sizes, and never more.
	possible := make([]bool, len(parts)+1)
	possible[0] = true
	for _, piece := range rule.parts {
		if piece == "**" {
			for i := 1; i <= len(parts); i++ {
				possible[i] = possible[i] || possible[i-1]
			}
			continue
		}
		for i := len(parts); i > 0; i-- {
			possible[i] = possible[i-1] && matchPart(piece, parts[i-1])
		}
		possible[0] = false
	}
	return slices.Contains(possible[1:], true)
}

func matchPart(pattern, part string) bool {
	matched, err := path.Match(pattern, part)
	return err == nil && matched
}
