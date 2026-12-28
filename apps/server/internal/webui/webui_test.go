package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const page = "<!doctype html><html><head><title>OpenDeploy</title></head><body><div id=\"root\"></div></body></html>"

func built() *Handler {
	script := strings.Repeat("console.log('opendeploy');\n", 50)
	return newHandler(fstest.MapFS{
		".gitkeep":            {Data: nil},
		"index.html":          {Data: []byte(page)},
		"favicon.svg":         {Data: []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>")},
		"assets/app-1a2b.js":  {Data: []byte(script)},
		"assets/app-3c4d.css": {Data: []byte("body{margin:0}")},
	})
}

func get(h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestServesTheIndexForRoutesOfTheApplication(t *testing.T) {
	h := built()
	if !h.Built() {
		t.Fatal("the handler says that it has no interface")
	}
	for _, target := range []string{"/", "/containers", "/containers/abc123/logs", "/index.html"} {
		w := get(h, "GET", target, nil)
		if w.Code != http.StatusOK || w.Body.String() != page {
			t.Errorf("%s: status %d, body %q", target, w.Code, w.Body)
		}
		if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("%s: content type %q", target, got)
		}
		if got := w.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: the page must be checked on every visit, cache control %q", target, got)
		}
	}
}

func TestServesTheFiles(t *testing.T) {
	h := built()

	w := get(h, "GET", "/assets/app-1a2b.js", nil)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "console.log") {
		t.Fatalf("status %d", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("content type %q", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("a file with a hash in its name never changes, cache control %q", got)
	}
	if w.Header().Get("Content-Encoding") != "" {
		t.Error("the file was compressed for a client that did not ask for it")
	}

	w = get(h, "GET", "/favicon.svg", nil)
	if got := w.Header().Get("Content-Type"); got != "image/svg+xml" {
		t.Errorf("content type %q", got)
	}
}

func TestCompressesWhenTheClientAccepts(t *testing.T) {
	h := built()
	plain := get(h, "GET", "/assets/app-1a2b.js", nil)

	w := get(h, "GET", "/assets/app-1a2b.js", map[string]string{"Accept-Encoding": "br, gzip;q=0.8"})
	if got := w.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("content encoding %q", got)
	}
	if w.Body.Len() >= plain.Body.Len() {
		t.Errorf("the compressed file has %d bytes and the original %d", w.Body.Len(), plain.Body.Len())
	}
	reader, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(reader)
	if err != nil || !bytes.Equal(content, plain.Body.Bytes()) {
		t.Errorf("the compressed file is not the original: %v", err)
	}

	w = get(h, "GET", "/assets/app-1a2b.js", map[string]string{"Accept-Encoding": "gzip;q=0"})
	if w.Header().Get("Content-Encoding") != "" {
		t.Error("the file was compressed for a client that refuses gzip")
	}

	// A tiny file is not smaller after compressing it.
	w = get(h, "GET", "/assets/app-3c4d.css", map[string]string{"Accept-Encoding": "gzip"})
	if w.Header().Get("Content-Encoding") != "" || w.Body.String() != "body{margin:0}" {
		t.Errorf("a tiny file was compressed: %q", w.Body)
	}
}

func TestNotModified(t *testing.T) {
	h := built()
	first := get(h, "GET", "/", nil)
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	w := get(h, "GET", "/", map[string]string{"If-None-Match": etag})
	if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("status %d, body %q", w.Code, w.Body)
	}
}

func TestMissingFilesAreNotThePage(t *testing.T) {
	h := built()
	for _, target := range []string{"/assets/gone.js", "/robots.txt", "/.gitkeep", "/../secret.txt"} {
		if w := get(h, "GET", target, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", target, w.Code)
		}
	}
}

func TestHeadAndOtherMethods(t *testing.T) {
	h := built()
	w := get(h, "HEAD", "/", nil)
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Content-Length") == "0" {
		t.Errorf("HEAD: status %d, body %q, length %q", w.Code, w.Body, w.Header().Get("Content-Length"))
	}
	w = get(h, "POST", "/", nil)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: status %d, allow %q", w.Code, w.Header().Get("Allow"))
	}
}

func TestWithoutTheInterface(t *testing.T) {
	h := newHandler(fstest.MapFS{".gitkeep": {Data: nil}})
	if h.Built() {
		t.Fatal("the handler says that it has the interface")
	}
	w := get(h, "GET", "/", nil)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "does not include the interface") {
		t.Errorf("status %d, body %q", w.Code, w.Body)
	}
}

func TestTheEmbeddedDirectoryLoads(t *testing.T) {
	// The directory always exists, with the interface or only its
	// placeholder, so this must not panic.
	New()
}
