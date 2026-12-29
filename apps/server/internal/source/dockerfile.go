package source

import (
	"encoding/csv"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Dockerfile is what the panel reads of a Dockerfile. Docker is who builds it:
// this is only to propose values, and to know which images it needs.
type Dockerfile struct {
	// Images are the ones of others that it uses, without repeating them.
	Images []string
	// Syntax is the image that reads the Dockerfile, or empty for the one of
	// Docker.
	Syntax string
	// Ports are the ones that the last stage exposes, as "8080/tcp".
	Ports []string
	// Stages are the names of its stages.
	Stages []string
}

var (
	directive = regexp.MustCompile(`^#\s*([A-Za-z]+)\s*=\s*(\S+)\s*$`)
	heredoc   = regexp.MustCompile(`^\d*<<(-?)([^<]+)$`)
	variable  = regexp.MustCompile(`\$(?:\{([A-Za-z_][A-Za-z0-9_]*)(?::?([-+])([^{}]*))?\}|([A-Za-z_][A-Za-z0-9_]*))`)
)

const (
	// maxValue is the longest value of a variable that the panel follows. A few
	// lines can make one that fills the memory, and the name of an image is
	// much shorter.
	maxValue = 1024
	// maxImages is how many images and stages a Dockerfile can have.
	maxImages = 300
)

// ReadDockerfile reads a Dockerfile. args are the values that the build gives.
func ReadDockerfile(text string, args map[string]string) (Dockerfile, error) {
	var out Dockerfile
	escape := `\`
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n"), "\n")
	// The directives are comments at the start.
	for _, line := range lines {
		found := directive.FindStringSubmatch(strings.TrimSpace(line))
		if found == nil {
			break
		}
		switch strings.ToLower(found[1]) {
		case "syntax":
			out.Syntax = found[2]
		case "escape":
			escape = found[2]
		}
	}

	values, stages := map[string]string{}, 0
	replace := func(text string) string {
		size := 0
		replaced := variable.ReplaceAllStringFunc(text, func(match string) string {
			found := variable.FindStringSubmatch(match)
			value, set := values[found[1]+found[4]]
			switch {
			case found[2] == "-" && value == "", found[2] == "+" && set:
				value = found[3]
			case found[2] == "+":
				value = ""
			}
			if size += len(value); size > maxValue {
				return ""
			}
			return value
		})
		if size > maxValue || len(replaced) > maxValue {
			return ""
		}
		return replaced
	}
	addImage := func(name string) {
		if name == "" || strings.EqualFold(name, "scratch") || slices.Contains(out.Stages, strings.ToLower(name)) || slices.Contains(out.Images, name) {
			return
		}
		if _, err := strconv.Atoi(name); err == nil {
			return // The number of a stage.
		}
		out.Images = append(out.Images, name)
	}

	for i := 0; i < len(lines); i++ {
		if len(out.Images) > maxImages || stages > maxImages {
			return Dockerfile{}, fmt.Errorf("%w: the Dockerfile has too many images", ErrTooLarge)
		}
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// An instruction can go on in the next lines. The comments between
		// them do not count.
		for strings.HasSuffix(line, escape) && i+1 < len(lines) {
			line = strings.TrimSuffix(line, escape)
			i++
			if next := strings.TrimSpace(lines[i]); !strings.HasPrefix(next, "#") {
				line += " " + next
			} else {
				line += escape
			}
		}
		words := strings.Fields(line)
		if len(words) < 2 {
			continue
		}
		instruction, rest := strings.ToUpper(words[0]), words[1:]
		// The text of a heredoc has no instructions.
		if instruction == "RUN" || instruction == "COPY" || instruction == "ADD" {
			i = afterHeredocs(lines, i, shellWords(line, escape))
		}
		flags := map[string]string{}
		for len(rest) > 0 && strings.HasPrefix(rest[0], "--") {
			name, value, _ := strings.Cut(rest[0][2:], "=")
			flags[name], rest = value, rest[1:]
			if instruction == "RUN" && name == "mount" {
				for _, option := range mountOptions(value) {
					if key, from, _ := strings.Cut(option, "="); strings.EqualFold(strings.TrimSpace(key), "from") {
						addImage(replace(from))
					}
				}
			}
		}
		switch instruction {
		case "ARG":
			for _, word := range rest {
				name, value, _ := strings.Cut(word, "=")
				if given, found := args[name]; found {
					values[name] = given
				} else if _, before := values[name]; !before || value != "" {
					values[name] = replace(strings.Trim(value, `"'`))
				}
			}
		case "ENV":
			for _, word := range rest {
				if name, value, found := strings.Cut(word, "="); found {
					values[name] = replace(strings.Trim(value, `"'`))
				}
			}
		case "FROM":
			if len(rest) == 0 {
				continue
			}
			addImage(replace(rest[0]))
			stages++
			name := strconv.Itoa(stages - 1)
			if len(rest) > 2 && strings.EqualFold(rest[1], "AS") {
				name = strings.ToLower(rest[2])
			}
			out.Stages = append(out.Stages, name)
			out.Ports = nil
		case "COPY":
			addImage(replace(flags["from"]))
		case "EXPOSE":
			for _, word := range rest {
				port, protocol, found := strings.Cut(replace(word), "/")
				if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
					continue
				}
				if protocol = strings.ToLower(protocol); !found {
					protocol = "tcp"
				}
				if port += "/" + protocol; !slices.Contains(out.Ports, port) {
					out.Ports = append(out.Ports, port)
				}
			}
		}
	}
	// The ones without a name have a number, which nobody has to see.
	out.Stages = slices.DeleteFunc(out.Stages, func(name string) bool { _, err := strconv.Atoi(name); return err == nil })
	return out, nil
}

// shellWords divides an instruction in its words, as a shell does, with their
// quotes.
func shellWords(line, escape string) (words []string) {
	var word strings.Builder
	quote, escaped := rune(0), false
	for _, letter := range line {
		switch {
		case escaped:
			escaped = false
		case string(letter) == escape && quote != '\'':
			escaped = true
		case quote != 0:
			if letter == quote {
				quote = 0
			}
		case letter == '"' || letter == '\'':
			quote = letter
		case unicode.IsSpace(letter):
			if word.Len() > 0 {
				words = append(words, word.String())
				word.Reset()
			}
			continue
		}
		word.WriteRune(letter)
	}
	if word.Len() > 0 {
		words = append(words, word.String())
	}
	return words
}

// afterHeredocs returns the last line of the texts that an instruction starts, as
// "<<EOF". Only a whole word starts one, so the one of "$((1 << size))" does not.
// Without its end it is not a text either: BuildKit refuses it, and the panel does
// not have to miss the instructions that come next.
func afterHeredocs(lines []string, at int, words []string) int {
	for _, word := range words {
		found := heredoc.FindStringSubmatch(word)
		if found == nil {
			continue
		}
		name := strings.NewReplacer(`"`, "", `'`, "").Replace(found[2])
		end := slices.IndexFunc(lines[at+1:], func(line string) bool {
			if found[1] != "" {
				line = strings.TrimLeft(line, "\t")
			}
			return line == name
		})
		if name == "" || end < 0 {
			return at
		}
		at += 1 + end
	}
	return at
}

// mountOptions divides the value of a mount, which is a line of a CSV file.
func mountOptions(value string) []string {
	if options, err := csv.NewReader(strings.NewReader(value)).Read(); err == nil {
		return options
	}
	return strings.Split(value, ",")
}
