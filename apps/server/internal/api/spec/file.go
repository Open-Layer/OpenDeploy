package spec

import (
	"context"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"time"
)

// fileStart is how long an answer with a file can take to begin.
const fileStart = 3 * time.Minute

// Download registers an operation that answers with a file.
//
// run calls begin when it knows the name and the size of the file, and writes it
// there. It can fail with a normal error before that. After it, the answer has
// already started, so an error closes the connection, and the client sees that
// the file is not complete.
func Download[In any](reg *Registry, op Operation, run func(ctx context.Context, in *In, begin func(name string, size int64) io.Writer) error) {
	stored := reg.add(op, KindFile, reflect.TypeFor[In](), nil)
	stored.serve = func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := reg.bind(w, r, stored.input, &in); err != nil {
			reg.writeError(w, r, stored, err)
			return
		}
		started := false
		control := http.NewResponseController(w)
		// Until it begins, something can have to be ready first, as an image.
		_ = control.SetReadDeadline(time.Time{})
		_ = control.SetWriteDeadline(time.Now().Add(fileStart))
		err := run(r.Context(), &in, func(name string, size int64) io.Writer {
			started = true
			header := w.Header()
			header.Set("Content-Type", FileType)
			header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			header.Set("Content-Length", strconv.FormatInt(size, 10))
			header.Set("X-Content-Type-Options", "nosniff")
			header.Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			return &patient{w: w, control: control}
		})
		switch {
		case err == nil:
		case started:
			failed(r, err)
			panic(http.ErrAbortHandler)
		default:
			reg.writeError(w, r, stored, err)
		}
	}
}

// patient writes for a client that reads, however long it takes. A large file
// needs more time than the server gives to every answer.
type patient struct {
	w       io.Writer
	control *http.ResponseController
}

func (p *patient) Write(content []byte) (int, error) {
	_ = p.control.SetWriteDeadline(time.Now().Add(streamWrite))
	return p.w.Write(content)
}
