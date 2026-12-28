package s3

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The examples of the documentation of Amazon, with the keys that it gives.
func TestSign(t *testing.T) {
	c, err := New(Config{Endpoint: "https://s3.amazonaws.com", Bucket: "examplebucket", AccessKey: "AKIAIOSFODNN7EXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name, method, key string
		query             []parameter
		content           string
		headers           map[string]string
		want              string
	}{
		{"get", "GET", "test.txt", nil, "", map[string]string{"Range": "bytes=0-9"}, "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"},
		{"put", "PUT", "test$file.text", nil, "Welcome to Amazon S3.", map[string]string{"Date": "Fri, 24 May 2013 00:00:00 GMT", "X-Amz-Storage-Class": "REDUCED_REDUNDANCY"}, "98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd"},
		{"empty parameter", "GET", "", []parameter{{"lifecycle", ""}}, "", nil, "fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543"},
		{"list", "GET", "", []parameter{{"prefix", "J"}, {"max-keys", "2"}}, "", nil, "34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c.now = func() time.Time { return now }
			r, err := c.request(context.Background(), test.method, test.key, test.query, []byte(test.content))
			if err != nil {
				t.Fatal(err)
			}
			r.Header = http.Header{}
			for name, value := range test.headers {
				r.Header.Set(name, value)
			}
			c.sign(r, []byte(test.content), now)
			if got := r.Header.Get("Authorization"); !strings.HasSuffix(got, "Signature="+test.want) {
				t.Errorf("Authorization = %s, want the signature %s", got, test.want)
			}
		})
	}
}

func TestAddress(t *testing.T) {
	for _, test := range []struct{ endpoint, bucket, want string }{
		{"https://s3.eu-west-1.amazonaws.com/", "copies", "https://copies.s3.eu-west-1.amazonaws.com/a%20b/%C3%B1%2B%24"},
		{"https://s3.eu-west-1.amazonaws.com", "my.copies", "https://s3.eu-west-1.amazonaws.com/my.copies/a%20b/%C3%B1%2B%24"},
		{"http://192.0.2.1:9000", "copies", "http://192.0.2.1:9000/copies/a%20b/%C3%B1%2B%24"},
	} {
		c, err := New(Config{Endpoint: test.endpoint, Bucket: test.bucket})
		if err != nil {
			t.Fatal(err)
		}
		r, err := c.request(context.Background(), "GET", "a b/ñ+$", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.URL.String(); got != test.want {
			t.Errorf("the address is %s, want %s", got, test.want)
		}
	}
	for _, endpoint := range []string{"", "s3.amazonaws.com", "ftp://example.com", "https://example.com/path", "https://a:b@example.com", "https://example.com?x=1"} {
		if _, err := New(Config{Endpoint: endpoint, Bucket: "copies"}); err == nil {
			t.Errorf("%q is accepted", endpoint)
		}
	}
}

// storage is a small one that lives in the memory.
type storage struct {
	mu      sync.Mutex
	files   map[string][]byte
	uploads map[string]map[int][]byte
	// fail is how many requests fail before one works.
	fail     int
	failPart int
	seen     []string
}

func (s *storage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	content, _ := io.ReadAll(r.Body)
	query := r.URL.Query()
	s.seen = append(s.seen, r.Method+" "+r.URL.RequestURI())
	refuse := func(status int, code string) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, "<?xml version='1.0'?><Error><Code>%s</Code><Message>no</Message></Error>", code)
	}
	if hashOf(content) != r.Header.Get("X-Amz-Content-Sha256") || !strings.Contains(r.Header.Get("Authorization"), "Credential=ada/") {
		refuse(http.StatusForbidden, "InvalidAccessKeyId")
		return
	}
	if s.fail > 0 {
		s.fail--
		refuse(http.StatusServiceUnavailable, "SlowDown")
		return
	}
	key, ok := strings.CutPrefix(r.URL.Path, "/copies/")
	if !ok {
		refuse(http.StatusNotFound, "NoSuchBucket")
		return
	}
	switch {
	case r.Method == http.MethodGet && key == "":
		var names []string
		for name := range s.files {
			if strings.HasPrefix(name, query.Get("prefix")) && name > query.Get("continuation-token") {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		more := len(names) > 2
		if more {
			names = names[:2]
		}
		_, _ = fmt.Fprint(w, "<ListBucketResult xmlns='http://s3.amazonaws.com/doc/2006-03-01/'><EncodingType>url</EncodingType>")
		for _, name := range names {
			_, _ = fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size></Contents>", url.QueryEscape(name), len(s.files[name]))
		}
		if more {
			_, _ = fmt.Fprintf(w, "<NextContinuationToken>%s</NextContinuationToken>", html.EscapeString(names[1]))
		}
		_, _ = fmt.Fprintf(w, "<IsTruncated>%t</IsTruncated></ListBucketResult>", more)
	case r.Method == http.MethodGet:
		content, ok := s.files[key]
		if !ok {
			refuse(http.StatusNotFound, "NoSuchKey")
			return
		}
		_, _ = w.Write(content)
	case r.Method == http.MethodPost && query.Has("uploads"):
		s.uploads["one"] = map[int][]byte{}
		_, _ = fmt.Fprint(w, "<InitiateMultipartUploadResult><UploadId>one</UploadId></InitiateMultipartUploadResult>")
	case r.Method == http.MethodPut && query.Has("uploadId"):
		number, _ := strconv.Atoi(query.Get("partNumber"))
		if number == s.failPart {
			refuse(http.StatusForbidden, "AccessDenied")
			return
		}
		s.uploads[query.Get("uploadId")][number] = content
		w.Header().Set("ETag", `"`+strconv.Itoa(number)+`"`)
	case r.Method == http.MethodPost:
		var list struct {
			Parts []completedPart `xml:"Part"`
		}
		_ = xml.Unmarshal(content, &list)
		var all []byte
		for _, part := range list.Parts {
			if part.Tag != `"`+strconv.Itoa(part.Number)+`"` {
				// This is how the real ones say it, with a status of success.
				_, _ = fmt.Fprint(w, "<Error><Code>InvalidPart</Code></Error>")
				return
			}
			all = append(all, s.uploads[query.Get("uploadId")][part.Number]...)
		}
		s.files[key] = all
		delete(s.uploads, query.Get("uploadId"))
		_, _ = fmt.Fprint(w, "<CompleteMultipartUploadResult/>")
	case r.Method == http.MethodPut:
		s.files[key] = content
	case r.Method == http.MethodDelete && query.Has("uploadId"):
		delete(s.uploads, query.Get("uploadId"))
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete:
		delete(s.files, key)
		w.WriteHeader(http.StatusNoContent)
	}
}

func start(t *testing.T) (*storage, *Client) {
	t.Helper()
	s := &storage{files: map[string][]byte{}, uploads: map[string]map[int][]byte{}}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	c, err := New(Config{Endpoint: server.URL, Bucket: "copies", AccessKey: "ada", SecretKey: "the secret key"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	c.part, c.pause = 10, time.Millisecond
	return s, c
}

func TestFiles(t *testing.T) {
	s, c := start(t)
	ctx := context.Background()
	for _, size := range []int{0, 9, 10, 11, 20, 35} {
		content := bytes.Repeat([]byte("0123456789"), 4)[:size]
		key := fmt.Sprintf("a folder/%02d ñ+&.tar", size)
		if n, err := c.Upload(ctx, key, bytes.NewReader(content), 0); err != nil || n != int64(size) {
			t.Fatalf("upload %d: %d, %v", size, n, err)
		}
		body, err := c.Get(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(body)
		_ = body.Close()
		if err != nil || !bytes.Equal(got, content) {
			t.Errorf("a file of %d came back as %q, %v", size, got, err)
		}
	}
	if err := c.Put(ctx, "other", nil); err != nil {
		t.Fatal(err)
	}
	var found []string
	if err := c.List(ctx, "a folder/", func(o Object) error {
		found = append(found, fmt.Sprintf("%s=%d", o.Key, o.Size))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := "a folder/00 ñ+&.tar=0,a folder/09 ñ+&.tar=9,a folder/10 ñ+&.tar=10,a folder/11 ñ+&.tar=11,a folder/20 ñ+&.tar=20,a folder/35 ñ+&.tar=35"
	if got := strings.Join(found, ","); got != want {
		t.Errorf("the list is %s, want %s", got, want)
	}
	if err := c.Delete(ctx, "other"); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, "other"); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
	if _, err := c.Get(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a file that is not there: %v", err)
	}
	if len(s.uploads) != 0 {
		t.Errorf("some uploads did not end: %v", s.uploads)
	}
}

func TestFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("a storage that is busy", func(t *testing.T) {
		s, c := start(t)
		s.fail = attempts - 1
		if err := c.Put(ctx, "a", nil); err != nil {
			t.Error(err)
		}
		s.fail = attempts
		if err := c.Put(ctx, "a", nil); !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "SlowDown") {
			t.Errorf("Put = %v", err)
		}
	})
	t.Run("a part that fails", func(t *testing.T) {
		s, c := start(t)
		s.failPart = 2
		if _, err := c.Upload(ctx, "a", strings.NewReader(strings.Repeat("x", 25)), 0); !errors.Is(err, ErrDenied) {
			t.Errorf("Upload = %v", err)
		}
		if len(s.uploads) != 0 || len(s.files) != 0 {
			t.Errorf("the storage kept %v and %v", s.uploads, s.files)
		}
	})
	t.Run("a file that breaks", func(t *testing.T) {
		s, c := start(t)
		broken := errors.New("broken")
		for _, size := range []int{5, 10, 25} {
			content := io.MultiReader(strings.NewReader(strings.Repeat("x", size)), failing{broken})
			if _, err := c.Upload(ctx, "a", content, 0); !errors.Is(err, broken) {
				t.Errorf("Upload of %d = %v", size, err)
			}
		}
		if len(s.uploads) != 0 || len(s.files) != 0 {
			t.Errorf("the storage kept %v and %v", s.uploads, s.files)
		}
	})
	t.Run("other keys", func(t *testing.T) {
		_, c := start(t)
		c.AccessKey = "eve"
		if err := c.Put(ctx, "a", nil); !errors.Is(err, ErrDenied) {
			t.Errorf("Put = %v", err)
		}
	})
	t.Run("another bucket", func(t *testing.T) {
		_, c := start(t)
		c.folder = "/none/"
		if err := c.Put(ctx, "a", nil); !errors.Is(err, ErrBucket) {
			t.Errorf("Put = %v", err)
		}
	})
	t.Run("nobody there", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		server.Close()
		c, err := New(Config{Endpoint: server.URL, Bucket: "copies"})
		if err != nil {
			t.Fatal(err)
		}
		c.pause = time.Millisecond
		if err := c.Put(ctx, "a", nil); !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), server.URL) {
			t.Errorf("Put = %v", err)
		}
	})
	t.Run("a page", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>Hello") }))
		defer server.Close()
		c, err := New(Config{Endpoint: server.URL, Bucket: "copies"})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.List(ctx, "", func(Object) error { return nil }); !errors.Is(err, ErrStrange) {
			t.Errorf("List = %v", err)
		}
	})
	t.Run("another region", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://192.0.2.1/")
			w.WriteHeader(http.StatusMovedPermanently)
		}))
		defer server.Close()
		c, err := New(Config{Endpoint: server.URL, Bucket: "copies"})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Put(ctx, "a", nil); !errors.Is(err, ErrRegion) {
			t.Errorf("Put = %v", err)
		}
	})
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }
