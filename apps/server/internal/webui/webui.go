// Package webui serves the interface of the panel, which is embedded in the
// binary.
//
// The build of the interface writes its files to the dist directory, next to
// this file. A binary built without them still works: it answers the API and
// says that it has no interface.
package webui

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// types are the content types of the files of the interface. The image has
// no system files to ask, so the list is here.
var types = map[string]string{
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".js":          "text/javascript; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".txt":         "text/plain; charset=utf-8",
	".webmanifest": "application/manifest+json",
	".woff2":       "font/woff2",
}

// compressible are the content types that are worth compressing.
var compressible = map[string]bool{
	".css": true, ".html": true, ".js": true, ".json": true, ".map": true,
	".svg": true, ".txt": true, ".webmanifest": true,
}

type asset struct {
	content     []byte
	compressed  []byte // nil when compressing does not make it smaller
	contentType string
	etag        string
	immutable   bool
}

// Handler serves the files of the interface. Any path that is not a file
// gets the page of the application, which has its own routes.
type Handler struct {
	assets map[string]*asset
	index  *asset
}

// New returns the handler of the embedded interface.
func New() *Handler {
	files, err := fs.Sub(embedded, "dist")
	if err != nil {
		// The directory is part of the binary.
		panic("webui: " + err.Error())
	}
	return newHandler(files)
}

func newHandler(files fs.FS) *Handler {
	h := &Handler{assets: map[string]*asset{}}
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || strings.HasPrefix(path.Base(name), ".") {
			return nil
		}
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		h.assets[name] = newAsset(name, content)
		return nil
	})
	if err != nil {
		panic("webui: " + err.Error())
	}
	h.index = h.assets["index.html"]
	return h
}

func newAsset(name string, content []byte) *asset {
	extension := strings.ToLower(path.Ext(name))
	contentType, known := types[extension]
	if !known {
		contentType = "application/octet-stream"
	}
	sum := sha256.Sum256(content)
	a := &asset{
		content:     content,
		contentType: contentType,
		etag:        `"` + hex.EncodeToString(sum[:8]) + `"`,
		// Vite puts a hash of the content in the names of these files.
		immutable: strings.HasPrefix(name, "assets/"),
	}
	if compressible[extension] {
		var buffer bytes.Buffer
		writer, _ := gzip.NewWriterLevel(&buffer, gzip.BestCompression)
		_, _ = writer.Write(content)
		_ = writer.Close()
		if buffer.Len() < len(content) {
			a.compressed = buffer.Bytes()
		}
	}
	return a
}

// Built says whether the binary has the interface.
func (h *Handler) Built() bool { return h.index != nil }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.index == nil {
		http.Error(w, "This build of OpenDeploy does not include the interface. The API answers at /api/v1.", http.StatusServiceUnavailable)
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	found, ok := h.assets[name]
	switch {
	case ok:
	case name == "" || path.Ext(name) == "":
		// A route of the application, as /containers.
		found = h.index
	default:
		http.NotFound(w, r)
		return
	}

	header := w.Header()
	header.Set("Content-Type", found.contentType)
	header.Set("ETag", found.etag)
	header.Set("Vary", "Accept-Encoding")
	if found.immutable {
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		header.Set("Cache-Control", "no-cache")
	}
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, found.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	body := found.content
	if found.compressed != nil && acceptsGzip(r) {
		header.Set("Content-Encoding", "gzip")
		body = found.compressed
	}
	header.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(body)
	}
}

func acceptsGzip(r *http.Request) bool {
	for encoding := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(encoding), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		// A weight of zero, as "gzip;q=0", means that the client refuses it.
		weight, found := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
		if !found {
			return true
		}
		value, err := strconv.ParseFloat(weight, 64)
		return err == nil && value > 0
	}
	return false
}
