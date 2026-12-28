package source

import (
	"path"
	"strings"
)

// ignoreRule is a line of a .dockerignore.
type ignoreRule struct {
	parts []string
	// keep brings back what the lines before leave out.
	keep bool
}

type ignoreRules []ignoreRule

// maxRules is how many lines count. Each file of the repository is compared
// with all of them.
const maxRules = 1000

// readIgnore reads a .dockerignore, as the documentation of Docker describes
// it: the last line that matches a path decides.
func readIgnore(text string) ignoreRules {
	var out ignoreRules
	for line := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		if strings.HasPrefix(line, "#") || len(out) == maxRules {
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
		out = append(out, rule)
	}
	return out
}

// leaveOut says whether a path does not go to the build.
func (rules ignoreRules) leaveOut(name string) bool {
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
func (rule ignoreRule) matches(parts []string) bool {
	for length := 1; length <= len(parts); length++ {
		if matchParts(rule.parts, parts[:length]) {
			return true
		}
	}
	return false
}

// matchParts compares a pattern with a path, part by part. "**" is any number
// of parts.
func matchParts(pattern, parts []string) bool {
	// possible[i] says whether the pattern until now matches the first i
	// parts. This way the work grows with their sizes, and never more.
	possible := make([]bool, len(parts)+1)
	possible[0] = true
	for _, piece := range pattern {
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
	return possible[len(parts)]
}

func matchPart(pattern, part string) bool {
	matched, err := path.Match(pattern, part)
	return err == nil && matched
}
