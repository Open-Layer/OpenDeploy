// Package s3 stores files in a storage that speaks the protocol of Amazon S3,
// as the ones of Amazon, Cloudflare, Backblaze or MinIO. It has only what the
// backups need. See docs/adr/0014-backups.md.
package s3

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrDenied says that the storage does not accept the keys, or that they
	// cannot do something.
	ErrDenied = errors.New("s3: the storage does not accept the keys")
	// ErrBucket says that there is no such bucket.
	ErrBucket = errors.New("s3: there is no such bucket")
	// ErrRegion says that the bucket is in another region.
	ErrRegion = errors.New("s3: the bucket is in another region")
	// ErrNotFound says that the bucket has no such file.
	ErrNotFound = errors.New("s3: there is no such file")
	// ErrUnreachable says that the storage does not answer.
	ErrUnreachable = errors.New("s3: the storage does not answer")
	// ErrStrange says that what answers is not a storage of this kind.
	ErrStrange = errors.New("s3: what answers is not S3")
	// ErrTooLarge says that a file has more than what fits in its parts.
	ErrTooLarge = errors.New("s3: the file is too large")
)

const (
	// minPart is the size of the parts of a file. All of them have the same
	// one, because some storages ask for it. maxParts is how many a file has.
	minPart  = 16 << 20
	maxParts = 10_000
	// maxAnswer is the longest answer, apart from the files, that the panel reads.
	maxAnswer = 8 << 20
	// attempts is how many times the panel sends the same request.
	attempts = 4
)

// Config is where a storage is, and how to enter.
type Config struct {
	// Endpoint is its address, as https://s3.eu-west-1.amazonaws.com.
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	// Flags change some things of the requests, as "--s3-storage-class GLACIER".
	Flags []string
}

// Client enters a bucket.
type Client struct {
	Config
	// base is the address of the bucket, without its path.
	base *url.URL
	// folder is the start of the paths: "/", or the bucket.
	folder string
	flags  flags
	http   *http.Client
	// part and pause are only for the tests, which cannot wait as much.
	part  int
	pause time.Duration
	now   func() time.Time
}

// Object is a file of the bucket.
type Object struct {
	Key  string
	Size int64
}

// New prepares a client. It does not connect.
func New(cfg Config) (*Client, error) {
	base, err := url.Parse(strings.TrimRight(cfg.Endpoint, "/"))
	if err != nil || base.Scheme != "https" && base.Scheme != "http" || base.Host == "" || base.Path != "" || base.RawQuery != "" || base.Fragment != "" || base.User != nil {
		return nil, fmt.Errorf("s3: %q is not the address of a storage", cfg.Endpoint)
	}
	flags, err := parseFlags(cfg.Flags)
	if err != nil {
		return nil, err
	}
	cfg.Region = cmp.Or(cfg.Region, "us-east-1")
	c := &Client{Config: cfg, flags: flags, folder: "/" + escape(cfg.Bucket, false) + "/", part: cmp.Or(flags.part, minPart), pause: time.Second, now: time.Now}
	// Amazon wants the bucket in the name of the server. Its certificate is
	// only for one more level, so a bucket with a point goes in the path.
	if !flags.path && strings.HasSuffix(base.Hostname(), ".amazonaws.com") && !strings.Contains(cfg.Bucket, ".") {
		base.Host = cfg.Bucket + "." + base.Host
		c.folder = "/"
	}
	c.base = base
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 2 * time.Minute
	// The files are compressed already. Go would change them.
	transport.DisableCompression = true
	c.http = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		// A signature is only for one address.
		return http.ErrUseLastResponse
	}}
	return c, nil
}

// Close closes the connections that are waiting.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// failure is what a storage answers when it refuses something.
type failure struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
	Region  string `xml:"Region"`
}

func (c *Client) request(ctx context.Context, method, key string, query []parameter, content []byte) (*http.Request, error) {
	target := *c.base
	target.Path = "/"
	encoded := c.folder + escape(key, true)
	target.RawQuery = queryOf(query)
	r, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	// The path goes as it is in the signature.
	if r.URL.Path, err = url.PathUnescape(encoded); err != nil {
		return nil, err
	}
	r.URL.RawPath = encoded
	with(r, c.flags.always)
	// A file starts with one of these. Its parts, and what ends it, are of it.
	if key != "" && (method == http.MethodPut && len(query) == 0 || method == http.MethodPost && queryOf(query) == "uploads=") {
		with(r, c.flags.stored)
	}
	c.sign(r, content, c.now())
	return r, nil
}

// send makes a request, again if the storage fails or does not answer.
func (c *Client) send(ctx context.Context, method, key string, query []parameter, content []byte) (*http.Response, error) {
	var last error
	for attempt := range attempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.pause << (attempt - 1)):
			}
		}
		r, err := c.request(ctx, method, key, query, content)
		if err != nil {
			return nil, err
		}
		answer, err := c.http.Do(r)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = fmt.Errorf("%w: %w", ErrUnreachable, withoutAddress(err))
			continue
		}
		if answer.StatusCode/100 == 2 {
			return answer, nil
		}
		last = explain(answer)
		_ = answer.Body.Close()
		if answer.StatusCode < 500 && answer.StatusCode != http.StatusTooManyRequests && answer.StatusCode != http.StatusRequestTimeout {
			return nil, last
		}
	}
	return nil, last
}

// withoutAddress leaves only the reason of a failure. The address has the
// parameters of the request, and the person already knows where it goes.
func withoutAddress(err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		return failed.Err
	}
	return err
}

func explain(answer *http.Response) error {
	content, _ := io.ReadAll(io.LimitReader(answer.Body, 64<<10))
	var f failure
	known := xml.Unmarshal(content, &f) == nil && f.Code != ""
	text := f.Code
	if f.Message != "" {
		text += ": " + f.Message
	}
	if text == "" {
		text = answer.Status
	}
	kind := ErrStrange
	switch {
	case answer.StatusCode == http.StatusMovedPermanently, answer.StatusCode == http.StatusTemporaryRedirect, f.Code == "AuthorizationHeaderMalformed" && f.Region != "", f.Code == "IllegalLocationConstraintException":
		kind = ErrRegion
	case answer.StatusCode == http.StatusForbidden, answer.StatusCode == http.StatusUnauthorized:
		kind = ErrDenied
	case f.Code == "NoSuchBucket":
		kind = ErrBucket
	case answer.StatusCode == http.StatusNotFound:
		kind = ErrNotFound
	case answer.StatusCode >= 500:
		kind = ErrUnreachable
	case known:
		return fmt.Errorf("s3: %s", text)
	}
	return fmt.Errorf("%w: %s", kind, text)
}

// read makes a request and reads its answer.
func (c *Client) read(ctx context.Context, method, key string, query []parameter, content []byte, into any) error {
	answer, err := c.send(ctx, method, key, query, content)
	if err != nil {
		return err
	}
	defer func() { _ = answer.Body.Close() }()
	text, err := io.ReadAll(io.LimitReader(answer.Body, maxAnswer))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if into == nil {
		return nil
	}
	// Some errors come after the storage already said that all was well.
	var f failure
	if xml.Unmarshal(text, &f) == nil && f.Code != "" {
		return fmt.Errorf("%w: %s: %s", ErrUnreachable, f.Code, f.Message)
	}
	if err := xml.Unmarshal(text, into); err != nil {
		return fmt.Errorf("%w: %w", ErrStrange, err)
	}
	return nil
}

// Put stores a small file.
func (c *Client) Put(ctx context.Context, key string, content []byte) error {
	return c.read(ctx, http.MethodPut, key, nil, content, nil)
}

// Delete deletes a file. One that is not there is not an error.
func (c *Client) Delete(ctx context.Context, key string) error {
	err := c.read(ctx, http.MethodDelete, key, nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// Get opens a file. Whoever calls it closes it.
func (c *Client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	answer, err := c.send(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, err
	}
	return answer.Body, nil
}

// List goes through the files whose name starts with a text.
func (c *Client) List(ctx context.Context, prefix string, each func(Object) error) error {
	next := ""
	for {
		query := []parameter{{"list-type", "2"}, {"prefix", prefix}, {"encoding-type", "url"}}
		if next != "" {
			query = append(query, parameter{"continuation-token", next})
		}
		var page struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Encoding string   `xml:"EncodingType"`
			Contents []struct {
				Key  string `xml:"Key"`
				Size int64  `xml:"Size"`
			} `xml:"Contents"`
			Truncated bool   `xml:"IsTruncated"`
			Next      string `xml:"NextContinuationToken"`
		}
		if err := c.read(ctx, http.MethodGet, "", query, nil, &page); err != nil {
			return err
		}
		for _, item := range page.Contents {
			key := item.Key
			// Not every storage knows how to write the names in this way.
			if page.Encoding == "url" {
				if plain, err := url.QueryUnescape(key); err == nil {
					key = plain
				}
			}
			if err := each(Object{Key: key, Size: item.Size}); err != nil {
				return err
			}
		}
		if !page.Truncated {
			return nil
		}
		if page.Next == "" || page.Next == next {
			return fmt.Errorf("%w: a list without an end", ErrStrange)
		}
		next = page.Next
	}
}

// Upload stores a file of any size, and says how much it had. expected is how
// large it can be, to choose the size of its parts: zero when nobody knows.
func (c *Client) Upload(ctx context.Context, key string, content io.Reader, expected int64) (int64, error) {
	size := c.part
	if needed := expected/(maxParts-1000) + 1; needed > int64(size) {
		size = int((needed + 1<<20 - 1) &^ (1<<20 - 1))
	}
	part := make([]byte, size)
	n, err := io.ReadFull(content, part)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return int64(n), c.Put(ctx, key, part[:n])
	}
	if err != nil {
		return 0, err
	}

	var started struct {
		XMLName xml.Name `xml:"InitiateMultipartUploadResult"`
		ID      string   `xml:"UploadId"`
	}
	if err := c.read(ctx, http.MethodPost, key, []parameter{{"uploads", ""}}, nil, &started); err != nil {
		return 0, err
	}
	total, err := c.parts(ctx, key, started.ID, content, part)
	if err != nil {
		// Otherwise the storage keeps the parts, and somebody pays for them.
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		_ = c.read(clean, http.MethodDelete, key, []parameter{{"uploadId", started.ID}}, nil, nil)
	}
	return total, err
}

type completedPart struct {
	Number int    `xml:"PartNumber"`
	Tag    string `xml:"ETag"`
}

// parts sends the parts of a file. The first one is already in part, which is
// also where the others are read.
func (c *Client) parts(ctx context.Context, key, id string, content io.Reader, part []byte) (int64, error) {
	var (
		sent  []completedPart
		total int64
	)
	for n := len(part); n > 0; {
		if len(sent) == maxParts {
			return total, ErrTooLarge
		}
		number := len(sent) + 1
		answer, err := c.send(ctx, http.MethodPut, key, []parameter{{"partNumber", strconv.Itoa(number)}, {"uploadId", id}}, part[:n])
		if err != nil {
			return total, err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(answer.Body, maxAnswer))
		_ = answer.Body.Close()
		tag := answer.Header.Get("ETag")
		if tag == "" {
			return total, fmt.Errorf("%w: a part without its ETag", ErrStrange)
		}
		sent = append(sent, completedPart{Number: number, Tag: tag})
		total += int64(n)
		if n < len(part) {
			break
		}
		if n, err = io.ReadFull(content, part); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return total, err
		}
	}
	list, err := xml.Marshal(struct {
		XMLName xml.Name        `xml:"CompleteMultipartUpload"`
		Parts   []completedPart `xml:"Part"`
	}{Parts: sent})
	if err != nil {
		return total, err
	}
	var done struct {
		XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
	}
	return total, c.read(ctx, http.MethodPost, key, []parameter{{"uploadId", id}}, list, &done)
}
