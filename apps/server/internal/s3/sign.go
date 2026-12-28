package s3

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The signature of the requests, version 4:
// https://docs.aws.amazon.com/AmazonS3/latest/developerguide/sig-v4-header-based-auth.html

const (
	algorithm = "AWS4-HMAC-SHA256"
	timestamp = "20060102T150405Z"
)

// escape writes a text for the path or the query of a request. The signature
// needs exactly this form, which is not the one of net/url.
func escape(text string, path bool) string {
	const digits = "0123456789ABCDEF"
	var out strings.Builder
	for i := range len(text) {
		c := text[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '.', c == '_', c == '~', path && c == '/':
			out.WriteByte(c)
		default:
			out.WriteByte('%')
			out.WriteByte(digits[c>>4])
			out.WriteByte(digits[c&15])
		}
	}
	return out.String()
}

// parameter is one of the query. The order of a request does not matter, and
// the one of its signature does.
type parameter struct{ name, value string }

func queryOf(parameters []parameter) string {
	parts := make([]string, 0, len(parameters))
	for _, p := range parameters {
		parts = append(parts, escape(p.name, false)+"="+escape(p.value, false))
	}
	slices.Sort(parts)
	return strings.Join(parts, "&")
}

func hashOf(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func mac(key []byte, text string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(text))
	return h.Sum(nil)
}

// sign adds the signature to a request, over all the headers that it has.
func (c *Client) sign(r *http.Request, content []byte, now time.Time) {
	hash, at := hashOf(content), now.UTC().Format(timestamp)
	r.Header.Set("X-Amz-Content-Sha256", hash)
	r.Header.Set("X-Amz-Date", at)

	names := []string{"host"}
	values := map[string]string{"host": r.URL.Host}
	for name, all := range r.Header {
		lower := strings.ToLower(name)
		names = append(names, lower)
		values[lower] = strings.TrimSpace(strings.Join(all, ","))
	}
	slices.Sort(names)
	var headers strings.Builder
	for _, name := range names {
		headers.WriteString(name + ":" + values[name] + "\n")
	}
	signed := strings.Join(names, ";")
	request := strings.Join([]string{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, headers.String(), signed, hash}, "\n")

	scope := at[:8] + "/" + c.Region + "/s3/aws4_request"
	key := mac(mac(mac(mac([]byte("AWS4"+c.SecretKey), at[:8]), c.Region), "s3"), "aws4_request")
	signature := hex.EncodeToString(mac(key, strings.Join([]string{algorithm, at, scope, hashOf([]byte(request))}, "\n")))
	r.Header.Set("Authorization", algorithm+" Credential="+c.AccessKey+"/"+scope+",SignedHeaders="+signed+",Signature="+signature)
}
