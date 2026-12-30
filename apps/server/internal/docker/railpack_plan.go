package docker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Railpack looks at some code and writes a plan: the steps that build it, and
// what the image takes from each one. Its own way to follow a plan is a program
// that the builder of Docker runs, and neither every Docker nor Podman can run
// it. So the panel writes the plan as a Dockerfile, which all of them know.
//
// The code can have a file that changes its plan. What the plan says is as
// what a Dockerfile of the code says, and the panel treats it in the same way.
//
// See docs/adr/0034-how-to-build.md.

// railpackPlan is what "railpack prepare" writes.
type railpackPlan struct {
	Steps  []railpackStep `json:"steps"`
	Caches map[string]struct {
		Directory string `json:"directory"`
		Type      string `json:"type"`
	} `json:"caches"`
	Deploy struct {
		Base         railpackLayer     `json:"base"`
		Inputs       []railpackLayer   `json:"inputs"`
		StartCommand string            `json:"startCommand"`
		Variables    map[string]string `json:"variables"`
		Paths        []string          `json:"paths"`
	} `json:"deploy"`
	// Exclude is what the build does not see of the code, as a .dockerignore.
	Exclude []string `json:"exclude"`
}

type railpackStep struct {
	Name      string            `json:"name"`
	Inputs    []railpackLayer   `json:"inputs"`
	Commands  []railpackCommand `json:"commands"`
	Caches    []string          `json:"caches"`
	Variables map[string]string `json:"variables"`
	// Assets are files that the plan has inside.
	Assets map[string]string `json:"assets"`
}

// railpackLayer is where files come from: another step, an image or the code.
// The first one of a step is what it starts from, and it gives everything.
type railpackLayer struct {
	Step    string   `json:"step"`
	Image   string   `json:"image"`
	Local   bool     `json:"local"`
	Include []string `json:"include"`
	Exclude []string `json:"exclude"`
}

// railpackCommand is one of four things. The fields that it has say which one:
// Cmd runs a program, Src copies files, Name and Path write an asset, and Path
// alone adds a folder to PATH.
type railpackCommand struct {
	Cmd   string `json:"cmd"`
	Src   string `json:"src"`
	Dest  string `json:"dest"`
	Image string `json:"image"`
	Path  string `json:"path"`
	Name  string `json:"name"`
	Mode  int64  `json:"mode"`
}

const (
	// railpackHome is where the application is in its image.
	railpackHome = "/app"
	// What a build receives has the code in one folder and the assets in
	// another one, so no name of the code can be in the way.
	railpackCode       = "code"
	railpackAssets     = "assets"
	railpackDockerfile = "Dockerfile"

	usualPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
)

// railpackAsset is a file that the build receives besides the code.
type railpackAsset struct {
	name, text string
	mode       int64
}

// railpackBuild is a plan as a Dockerfile.
type railpackBuild struct {
	dockerfile string
	// images are the ones of others that it uses.
	images []string
	assets []railpackAsset
}

var (
	// These go in a Dockerfile as they are. What has another letter would need
	// quotes, which BuildKit and Buildah do not read in the same way everywhere.
	plainImage  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)
	plainFolder = regexp.MustCompile(`^[A-Za-z0-9._/@+-]+$`)
	plainName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	plainValue  = regexp.MustCompile(`^[A-Za-z0-9._/:@%+=,-]+$`)
	notInAStage = regexp.MustCompile(`[^a-z0-9]+`)
)

func planProblem(format string, args ...any) error {
	return fmt.Errorf("%w: the plan of Railpack %s", ErrBuild, fmt.Sprintf(format, args...))
}

// environment is what the programs of a step find.
type environment struct {
	variables map[string]string
	paths     []string
}

// planWriter writes a plan as a Dockerfile.
type planWriter struct {
	plan railpackPlan
	// code has what the build sees of the code: each path, and whether it is a
	// folder.
	code map[string]bool
	// args are the names of the variables of the build.
	args []string

	out    strings.Builder
	images []string
	assets []railpackAsset
	// stages are the names of the steps in the Dockerfile, left what each one
	// leaves, and parts how many stages are not a step.
	stages map[string]string
	left   map[string]environment
	parts  int
	// open are the steps that are being written, to find one that needs itself.
	open map[string]bool
	// under are the ones that the image of the application starts from.
	under map[string]bool
}

// dockerfile writes a plan. code has what the build sees of the code, and args
// the names of the variables of the build.
func (plan railpackPlan) dockerfile(code map[string]bool, args []string) (railpackBuild, error) {
	w := &planWriter{plan: plan, code: code, stages: map[string]string{}, left: map[string]environment{}, open: map[string]bool{}, under: map[string]bool{}}
	for _, name := range slices.Sorted(slices.Values(args)) {
		if !plainName.MatchString(name) {
			return railpackBuild{}, fmt.Errorf("%w: the variable %q has a name that is not valid", ErrBuild, name)
		}
		w.args = append(w.args, name)
	}
	for name := plan.Deploy.Base.Step; name != "" && !w.under[name]; {
		w.under[name] = true
		step, _ := w.step(name)
		name = ""
		if len(step.Inputs) > 0 {
			name = step.Inputs[0].Step
		}
	}
	if err := w.deploy(); err != nil {
		return railpackBuild{}, err
	}
	return railpackBuild{dockerfile: w.out.String(), images: w.images, assets: w.assets}, nil
}

func (w *planWriter) line(words ...string) { w.out.WriteString(strings.Join(words, " ") + "\n") }

func (w *planWriter) step(name string) (railpackStep, bool) {
	i := slices.IndexFunc(w.plan.Steps, func(s railpackStep) bool { return s.Name == name })
	if i < 0 {
		return railpackStep{}, false
	}
	return w.plan.Steps[i], true
}

// from returns the name of a layer in the Dockerfile, after writing its stage.
func (w *planWriter) from(layer railpackLayer) (string, error) {
	switch {
	case layer.Step != "":
		if err := w.stage(layer.Step); err != nil {
			return "", err
		}
		return w.stages[layer.Step], nil
	case plainImage.MatchString(layer.Image):
		if !slices.Contains(w.images, layer.Image) {
			w.images = append(w.images, layer.Image)
		}
		return layer.Image, nil
	}
	return "", planProblem("does not say where something comes from")
}

// leave returns what the steps of some layers leave for who uses them.
func (w *planWriter) leave(layers []railpackLayer) environment {
	out := environment{variables: map[string]string{}}
	for _, layer := range layers {
		left := w.left[layer.Step]
		maps.Copy(out.variables, left.variables)
		for _, folder := range left.paths {
			if !slices.Contains(out.paths, folder) {
				out.paths = append(out.paths, folder)
			}
		}
	}
	return out
}

// layers writes how a stage starts, and what it takes from other places.
func (w *planWriter) layers(layers []railpackLayer, stage string) error {
	if len(layers) == 0 || layers[0].Local || len(layers[0].Include)+len(layers[0].Exclude) > 0 {
		return planProblem("has a step that starts from nothing")
	}
	// The stages that this one needs go before.
	sources := make([]string, len(layers))
	for i, layer := range layers {
		if layer.Local {
			if len(layer.Exclude) > 0 {
				return planProblem("leaves out %q of the code, and the panel only does it with a .dockerignore", layer.Exclude)
			}
			continue
		}
		name, err := w.from(layer)
		if err != nil {
			return err
		}
		if i > 0 && len(layer.Include) > 0 && len(layer.Exclude) > 0 {
			if name, err = w.without(name, layer); err != nil {
				return err
			}
		}
		sources[i] = name
	}
	if stage == "" {
		w.line("FROM", sources[0])
	} else {
		w.line("FROM", sources[0], "AS", stage)
	}
	w.line("WORKDIR", railpackHome)
	for i, layer := range layers[1:] {
		for _, include := range layer.Include {
			if layer.Local {
				w.copyCode(include, func(found string, _ bool) string { return path.Join(railpackHome, path.Base(found)) })
				continue
			}
			from := inHome(include)
			w.line("COPY", "--from="+sources[i+1], jsonWords(copyWord(from, true), copyWord(from, false)))
		}
	}
	return nil
}

// without writes a stage that has a layer without what the layer leaves out. Not
// every Docker knows "COPY --exclude".
func (w *planWriter) without(source string, layer railpackLayer) (string, error) {
	w.parts++
	name := fmt.Sprintf("part-%d", w.parts)
	remove, wild := []string{"rm", "-rf", "--"}, false
	for _, include := range layer.Include {
		folder := inHome(include)
		for _, exclude := range layer.Exclude {
			if strings.HasPrefix(exclude, "!") {
				return "", planProblem("brings back %q, which it leaves out, and the panel cannot do it", exclude[1:])
			}
			inside := path.Join(folder, path.Join("/", exclude))
			if inside == folder {
				continue
			}
			wild = wild || strings.ContainsAny(inside, "*?[")
			remove = append(remove, inside)
		}
	}
	w.line("FROM", source, "AS", name)
	if wild {
		for i, word := range remove {
			remove[i] = shellPattern(word)
		}
		remove = []string{"/bin/bash", "-O", "globstar", "-O", "dotglob", "-O", "nullglob", "-c", strings.Join(remove, " ")}
	}
	w.line("RUN", jsonWords(remove...))
	return name, nil
}

// stage writes a step, after the ones that it needs.
func (w *planWriter) stage(name string) error {
	if _, written := w.stages[name]; written {
		return nil
	}
	step, found := w.step(name)
	if !found || w.open[name] {
		return planProblem("has a step %q that does not exist, or that needs itself", name)
	}
	w.open[name] = true
	// It never has the name of an image, which would take its place.
	stage := "step-" + strings.Trim(notInAStage.ReplaceAllString(strings.ToLower(name), "-"), "-")
	for slices.Contains(slices.Collect(maps.Values(w.stages)), stage) {
		stage += "-again"
	}
	if err := w.layers(step.Inputs, stage); err != nil {
		return err
	}
	w.stages[name] = stage
	own := w.leave(step.Inputs)
	maps.Copy(own.variables, step.Variables)
	if err := w.variables(w.leave(step.Inputs[:1]), own); err != nil {
		return err
	}
	if !w.under[name] {
		// The values of these stay in the history of a stage, so the ones under
		// the image of the application do not have them.
		for _, name := range w.args {
			w.line("ARG", name)
		}
	}
	mounts, err := w.mounts(step)
	if err != nil {
		return err
	}
	for _, command := range step.Commands {
		switch {
		case command.Cmd != "":
			words, err := shellWords(command.Cmd)
			if err != nil || len(words) == 0 {
				return planProblem("has a command that cannot be read: %.200q", command.Cmd)
			}
			w.line(slices.Concat([]string{"RUN"}, mounts, []string{jsonWords(words...)})...)
		case command.Src != "":
			if err := w.copy(command); err != nil {
				return err
			}
		case command.Name != "" && command.Path != "":
			text, found := step.Assets[command.Name]
			if !found {
				return planProblem("does not have the file %q", command.Name)
			}
			asset := railpackAsset{name: fmt.Sprintf("%s/%d", railpackAssets, len(w.assets)), text: text, mode: command.Mode & 0o777}
			if asset.mode == 0 {
				asset.mode = 0o644
			}
			w.assets = append(w.assets, asset)
			w.line("COPY", jsonWords(asset.name, copyWord(inHome(command.Path), false)))
		case command.Path != "":
			if slices.Contains(own.paths, command.Path) {
				continue
			}
			own.paths = append([]string{command.Path}, own.paths...)
			if err := w.path(own.paths); err != nil {
				return err
			}
		default:
			return planProblem("has a command that the panel does not know")
		}
	}
	w.left[name] = own
	return nil
}

// deploy writes the image of the application.
func (w *planWriter) deploy() error {
	deploy := w.plan.Deploy
	if err := w.layers(append([]railpackLayer{deploy.Base}, deploy.Inputs...), ""); err != nil {
		return err
	}
	// Railpack does not count the one of where it starts.
	own := w.leave(deploy.Inputs)
	maps.Copy(own.variables, deploy.Variables)
	own.paths = slices.Compact(slices.Sorted(slices.Values(slices.Concat(own.paths, deploy.Paths))))
	if err := w.variables(environment{}, own); err != nil {
		return err
	}
	// The image where it starts can have its own ones, which are about another
	// program. A Compose file can say another command, and this one goes away.
	w.line("HEALTHCHECK", "NONE")
	w.line("ENTRYPOINT", "[]")
	command := []string{"/bin/bash"}
	if deploy.StartCommand != "" {
		command = append(command, "-c", deploy.StartCommand)
	}
	w.line("CMD", jsonWords(command...))
	return nil
}

// variables writes the environment of a stage that the one of before does not
// have.
func (w *planWriter) variables(before, now environment) error {
	for _, name := range slices.Sorted(maps.Keys(now.variables)) {
		value := now.variables[name]
		if old, found := before.variables[name]; found && old == value {
			continue
		}
		if !plainName.MatchString(name) || strings.ContainsAny(value, "\n\r\x00") {
			return planProblem("has the variable %q, whose name or value the panel cannot write", name)
		}
		w.line("ENV", name+"="+dockerfileValue(value))
	}
	if len(now.paths) > 0 && !slices.Equal(before.paths, now.paths) {
		return w.path(now.paths)
	}
	return nil
}

func (w *planWriter) path(folders []string) error {
	value := strings.Join(folders, ":") + ":" + usualPath
	if strings.ContainsAny(value, "\n\r\x00") {
		return planProblem("has a folder of PATH that the panel cannot write")
	}
	w.line("ENV", "PATH="+dockerfileValue(value))
	return nil
}

// mounts returns the options of the programs of a step: the folders that stay for
// the next build.
func (w *planWriter) mounts(step railpackStep) ([]string, error) {
	var out []string
	for _, name := range step.Caches {
		cache, found := w.plan.Caches[name]
		if !found || !plainFolder.MatchString(name) || !plainFolder.MatchString(cache.Directory) {
			return nil, planProblem("has the cache %q, which the panel cannot write", name)
		}
		sharing := "shared"
		if cache.Type == "locked" {
			sharing = "locked"
		}
		// Railpack starts a relative folder at the main one, and not where the
		// application is.
		out = append(out, "--mount=type=cache,id="+name+",target="+path.Join("/", cache.Directory)+",sharing="+sharing)
	}
	return out, nil
}

// copy writes a command that copies files of the code, or of an image.
func (w *planWriter) copy(command railpackCommand) error {
	to := command.Dest
	if to == "" {
		to = command.Src
	}
	if command.Image != "" {
		name, err := w.from(railpackLayer{Image: command.Image})
		if err != nil {
			return err
		}
		w.line("COPY", "--from="+name, jsonWords(copyWord(command.Src, true), copyWord(inHome(to), false)))
		return nil
	}
	// With a slash at the end it is a folder, as the one where the application is.
	into := to == "." || strings.HasSuffix(to, "/")
	w.copyCode(command.Src, func(found string, many bool) string {
		switch {
		case command.Src == to:
			return inHome(found)
		case into || many:
			return path.Join(inHome(to), path.Base(found))
		}
		return inHome(to)
	})
	return nil
}

// copyCode copies a file or a folder of the code, or all the ones of a pattern.
// The panel looks for them, because without any of them Podman stops.
func (w *planWriter) copyCode(from string, to func(found string, many bool) string) {
	from = path.Join("/", from)[1:]
	if from == "" {
		w.line("COPY", jsonWords(railpackCode+"/", copyWord(to(".", false), false)+"/"))
		return
	}
	found, many := []string{from}, false
	if _, there := w.code[from]; !there && strings.ContainsAny(from, `*?[`) {
		found, many = nil, true
		for name := range w.code {
			if matched, err := path.Match(from, name); err == nil && matched {
				found = append(found, name)
			}
		}
		slices.Sort(found)
	}
	for _, name := range found {
		target := copyWord(to(name, many), false)
		if w.code[name] {
			// What a folder has, and not the folder.
			target += "/"
		}
		w.line("COPY", jsonWords(copyWord(path.Join(railpackCode, literalPattern(name)), true), target))
	}
}

// inHome returns a path that starts where the application is.
func inHome(name string) string {
	if path.IsAbs(name) {
		return path.Clean(name)
	}
	return path.Join(railpackHome, name)
}

// literalPattern returns the pattern that only matches a name.
func literalPattern(name string) string {
	return strings.NewReplacer("*", "[*]", "?", "[?]", "[", "[[]").Replace(name)
}

// copyWord writes a path for COPY, which looks for variables and quotes in it. A
// pattern keeps its own letters.
func copyWord(name string, pattern bool) string {
	var out strings.Builder
	for _, letter := range name {
		if strings.ContainsRune(`$"'`, letter) || letter == '\\' && !pattern {
			out.WriteByte('\\')
		}
		out.WriteRune(letter)
	}
	return out.String()
}

// dockerfileValue writes the value of a variable of a Dockerfile. Between these
// quotes nothing has another meaning.
func dockerfileValue(value string) string {
	if plainValue.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

// jsonWords writes the words of an instruction. No "<" stays in them: two of them
// start a text of many lines.
func jsonWords(words ...string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(words)
	return strings.ReplaceAll(strings.TrimSpace(out.String()), "<", `\u003c`)
}

// shellPattern writes a word for a shell where only the letters of a pattern have
// a meaning.
func shellPattern(word string) string {
	var out strings.Builder
	for _, letter := range word {
		if !unicode.IsLetter(letter) && !unicode.IsDigit(letter) && !strings.ContainsRune("*?[]^-_./", letter) {
			out.WriteByte('\\')
		}
		out.WriteRune(letter)
	}
	return out.String()
}

var errOpenQuote = errors.New("docker: a command has a quote that does not end")

// shellWords divides a command as Railpack does: with the quotes of a shell, and
// without its variables or its patterns, which only have a meaning when the
// command starts one.
func shellWords(command string) ([]string, error) {
	var (
		out     []string
		word    strings.Builder
		inWord  bool
		quote   rune
		escaped bool
		comment bool
	)
	for _, letter := range command {
		switch {
		case comment:
			comment = letter != '\n'
		case escaped:
			escaped = false
			word.WriteRune(letter)
		case letter == '\\' && quote != '\'':
			escaped, inWord = true, true
		case quote != 0 && letter == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(letter)
		case letter == '"' || letter == '\'':
			quote, inWord = letter, true
		case strings.ContainsRune(" \t\r\n", letter):
			if inWord {
				out = append(out, word.String())
				word.Reset()
			}
			inWord = false
		case letter == '#' && !inWord:
			comment = true
		default:
			word.WriteRune(letter)
			inWord = true
		}
	}
	if quote != 0 || escaped {
		return nil, errOpenQuote
	}
	if inWord {
		out = append(out, word.String())
	}
	return out, nil
}
