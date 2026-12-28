package docker

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// A Dockerfile can ask Buildah for things of the server that BuildKit does not
// give: its network in a step, and a file of it as an image. So the panel reads
// what a Dockerfile asks for before Podman builds it.
//
// Whoever writes the Dockerfile can hide it from a reader that is not the one of
// Buildah. So every line counts as the start of an instruction, also the ones
// that go on from another or that are in the middle of a text, and what is not
// known to be free counts as access.

const (
	// maxStep is how much the panel reads of an instruction to find its options.
	maxStep = 2048
	// podmanTemplate is the end of the name of a Dockerfile that Buildah gives to
	// the preprocessor of C first. It can include any file of the server.
	podmanTemplate = ".in"
)

// fileImage is the start of the name of an image that is in the disk of the
// server, or in another engine of it.
var fileImage = regexp.MustCompile(`^(?:atomic|containers-storage|dir|docker-archive|docker-daemon|oci|oci-archive|openshift|ostree|sif|tarball):`)

// dockerfileAccess lists what a Dockerfile asks Podman for that is of the server.
// images are the ones that it uses, with the values of its variables.
func dockerfileAccess(text string, images []string) []string {
	var reasons []string
	add := func(reason string, found bool) {
		if found && !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	add(HostPaths, slices.ContainsFunc(images, fileImage.MatchString))

	check := func(step string) {
		instruction, flags, rest := readStep(step)
		switch instruction {
		case "FROM":
			word, _, _ := strings.Cut(rest, " ")
			add(HostPaths, fileImage.MatchString(withoutQuotes.Replace(word)))
		case "RUN", "COPY", "ADD":
			for _, flag := range flags {
				name, value, _ := strings.Cut(flag, "=")
				switch {
				case strings.Contains(name, "$"):
					// It can be any of them.
					add(HostNetwork, true)
				case name == "--network":
					add(HostNetwork, value != "" && value != "none" && value != "default")
				case name == "--device":
					add(HostDevices, true)
				case name == "--security":
					add(HostProfiles, value != "sandbox")
				case name == "--from":
					add(HostPaths, fileImage.MatchString(value))
				case name == "--mount":
					for option := range strings.SplitSeq(value, ",") {
						key, from, _ := strings.Cut(option, "=")
						add(HostPaths, strings.EqualFold(strings.TrimSpace(key), "from") && fileImage.MatchString(from))
					}
				default:
					add(HostUnknown, instruction == "RUN")
				}
			}
			// The options do not end where the panel stops reading.
			add(HostUnknown, len(flags) > 0 && rest == "")
		}
	}

	// A line that goes on is joined with the next one. A Dockerfile can choose
	// which of two letters says so, and the comments and the empty lines between
	// them do not count.
	var joined strings.Builder
	var starts []int
	end := func() {
		text := joined.String()
		for _, start := range starts {
			if slices.Contains(reasons, HostUnknown) {
				break
			}
			check(text[start:min(len(text), start+maxStep)])
		}
		joined.Reset()
		starts = starts[:0]
	}
	for line := range strings.SplitSeq(strings.TrimPrefix(text, "\ufeff"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed == "" || trimmed[0] == '#' {
			continue
		}
		starts = append(starts, joined.Len())
		if cut := strings.TrimRight(line, " \t\r"); strings.HasSuffix(cut, `\`) || strings.HasSuffix(cut, "`") {
			joined.WriteString(cut[:len(cut)-1])
			continue
		}
		joined.WriteString(line)
		end()
	}
	end()
	slices.Sort(reasons)
	return reasons
}

var withoutQuotes = strings.NewReplacer(`"`, "", `'`, "", `\`, "")

// readStep divides an instruction in its name, its options without quotes, and
// the rest. The rest is empty when nothing ends the options.
func readStep(step string) (instruction string, flags []string, rest string) {
	next := func() string {
		step = strings.TrimLeftFunc(step, unicode.IsSpace)
		end := strings.IndexFunc(step, unicode.IsSpace)
		if end < 0 {
			end = len(step)
		}
		word := step[:end]
		step = step[end:]
		return strings.ToUpper(word)
	}
	instruction = next()
	for instruction == "ONBUILD" {
		instruction = next()
	}
	for {
		step = strings.TrimLeftFunc(step, unicode.IsSpace)
		if !strings.HasPrefix(step, "--") {
			return instruction, flags, step
		}
		var word strings.Builder
		quote, escaped, end := rune(0), false, len(step)
		for i, letter := range step {
			switch {
			case escaped:
				escaped = false
				word.WriteRune(letter)
			case letter == '\\':
				escaped = true
			case quote != 0 && letter == quote:
				quote = 0
			case quote == 0 && (letter == '"' || letter == '\''):
				quote = letter
			case quote == 0 && unicode.IsSpace(letter):
				end = i
			default:
				word.WriteRune(letter)
			}
			if end < len(step) {
				break
			}
		}
		step = step[end:]
		if word.String() == "--" {
			return instruction, flags, step
		}
		flags = append(flags, word.String())
	}
}

// forPodman changes a Dockerfile, or says why Podman cannot build it.
func (spec BuildSpec) forPodman(text, cache string, options ChangeOptions) (string, error) {
	if strings.HasSuffix(spec.Dockerfile, podmanTemplate) {
		return "", fmt.Errorf("%w: Podman gives a Dockerfile whose name ends in %s to a program of the server, which can put any file in it. Use another name", ErrBuild, podmanTemplate)
	}
	if !options.AllowHostAccess {
		if reasons := dockerfileAccess(text, spec.Bases); len(reasons) > 0 {
			return "", &HostAccessError{Reasons: reasons}
		}
	}
	return ownCaches(text, cache), nil
}
