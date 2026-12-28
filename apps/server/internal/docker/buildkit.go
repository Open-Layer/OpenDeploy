package docker

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// BuildKit, the builder of Docker, says what it does with messages of Protocol
// Buffers inside of the answer. They need no library: the panel only reads the
// name of each step, whether it was in the cache, its error, and what it wrote.
//
// The message is StatusResponse, of api/services/control/control.proto in the
// repository of BuildKit.

// buildStep is a step of a build, which BuildKit calls a vertex.
type buildStep struct {
	digest string
	name   string
	cached bool
	// started says that it is running, or that it already ran.
	started bool
	problem string
}

// buildLog is something that a step wrote.
type buildLog struct {
	step string
	text []byte
}

var errBuildMessage = errors.New("docker: a message of the build cannot be read")

// protoField is a field of a message: a number, or some bytes.
type protoField struct {
	number int
	value  uint64
	bytes  []byte
}

// protoFields reads the fields of a message.
func protoFields(message []byte) ([]protoField, error) {
	var out []protoField
	for len(message) > 0 {
		key, size := binary.Uvarint(message)
		if size <= 0 || key>>3 == 0 || key>>3 > 1<<29 {
			return nil, errBuildMessage
		}
		message = message[size:]
		field := protoField{number: int(key >> 3)}
		switch key & 7 {
		case 0:
			value, size := binary.Uvarint(message)
			if size <= 0 {
				return nil, errBuildMessage
			}
			field.value, message = value, message[size:]
		case 1, 5:
			size := map[uint64]int{1: 8, 5: 4}[key&7]
			if len(message) < size {
				return nil, errBuildMessage
			}
			message = message[size:]
		case 2:
			length, size := binary.Uvarint(message)
			if size <= 0 || length > uint64(len(message)-size) {
				return nil, errBuildMessage
			}
			field.bytes, message = message[size:size+int(length)], message[size+int(length):]
		default:
			return nil, errBuildMessage
		}
		out = append(out, field)
	}
	return out, nil
}

// readBuildStatus reads a StatusResponse.
func readBuildStatus(message []byte) (steps []buildStep, logs []buildLog, err error) {
	fields, err := protoFields(message)
	if err != nil {
		return nil, nil, err
	}
	for _, field := range fields {
		if field.number != 1 && field.number != 3 {
			continue
		}
		inside, err := protoFields(field.bytes)
		if err != nil {
			return nil, nil, err
		}
		if field.number == 1 {
			var step buildStep
			for _, f := range inside {
				switch f.number {
				case 1:
					step.digest = string(f.bytes)
				case 3:
					step.name = string(f.bytes)
				case 4:
					step.cached = f.value != 0
				case 5:
					step.started = true
				case 7:
					step.problem = string(f.bytes)
				}
			}
			steps = append(steps, step)
			continue
		}
		var log buildLog
		for _, f := range inside {
			switch f.number {
			case 1:
				log.step = string(f.bytes)
			case 4:
				log.text = f.bytes
			}
		}
		logs = append(logs, log)
	}
	return steps, logs, nil
}

// buildWriter turns the messages of a build into text.
type buildWriter struct {
	write func(text string)
	names map[string]string
	// said has the steps whose name is already in the text, and last is the
	// one of the last line.
	said map[string]bool
	last string
	// open says that the last line did not end.
	open bool
	// problem is the last error of a step. Docker says it again at the end.
	problem string
}

func newBuildWriter(write func(string)) *buildWriter {
	return &buildWriter{write: write, names: map[string]string{}, said: map[string]bool{}}
}

// quiet says whether a step is of BuildKit, as reading the Dockerfile, and not
// one that somebody wrote.
func quiet(name string) bool {
	return strings.HasPrefix(name, "[internal]") || strings.HasPrefix(name, "copy /context")
}

func (w *buildWriter) name(step, more string) {
	if w.open {
		w.write("\n")
		w.open = false
	}
	w.write(w.names[step] + more + "\n")
	w.said[step], w.last = true, step
}

// What the panel remembers of a build. The Docker of another server says it, and
// a build has some dozens of steps.
const (
	maxSteps    = 5000
	maxStepName = 2000
)

// trace writes a message of BuildKit.
func (w *buildWriter) trace(aux json.RawMessage) error {
	var encoded string
	if err := json.Unmarshal(aux, &encoded); err != nil {
		return errBuildMessage
	}
	message, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return errBuildMessage
	}
	steps, logs, err := readBuildStatus(message)
	if err != nil {
		return err
	}
	for _, step := range steps {
		if len(step.digest) > 200 || len(w.names)+len(w.said) > maxSteps {
			return fmt.Errorf("%w: it has too many steps", errBuildMessage)
		}
		if step.name != "" {
			w.names[step.digest] = strings.ToValidUTF8(step.name[:min(len(step.name), maxStepName)], "")
		}
		if step.problem != "" && !strings.Contains(step.problem, "context canceled") {
			if !w.said[step.digest] || w.last != step.digest {
				w.name(step.digest, "")
			}
			w.text(step.digest, "ERROR: "+step.problem+"\n")
			w.problem = step.problem
			continue
		}
		if !step.started && !step.cached || w.said[step.digest] || quiet(w.names[step.digest]) {
			continue
		}
		more := ""
		if step.cached {
			more = " (cached)"
		}
		w.name(step.digest, more)
	}
	for _, log := range logs {
		if len(log.step) > 200 {
			return errBuildMessage
		}
		w.text(log.step, string(log.text))
	}
	return nil
}

// text writes what a step wrote. Two of them can work at once, so each change
// says which one it is.
func (w *buildWriter) text(step, text string) {
	if text == "" {
		return
	}
	if step != w.last {
		if w.names[step] == "" {
			w.names[step] = "..."
		}
		w.name(step, "")
	}
	w.write(text)
	w.open = !strings.HasSuffix(text, "\n")
}

// secretFree leaves out of an error of BuildKit the value of the arguments,
// which are in the command that failed.
func secretFree(text string, args map[string]string) string {
	values := make([]string, 0, len(args))
	for _, value := range args {
		if len(value) > 3 {
			values = append(values, value)
		}
	}
	// The long ones first: one can be a part of another.
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	for _, value := range values {
		text = strings.ReplaceAll(text, value, "***")
	}
	return text
}
