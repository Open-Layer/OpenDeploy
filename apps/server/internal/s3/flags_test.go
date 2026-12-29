package s3

import (
	"errors"
	"net/http"
	"testing"
)

func TestFlagsChangeTheRequests(t *testing.T) {
	c, err := New(Config{Endpoint: "https://s3.eu-west-1.amazonaws.com", Bucket: "copies", Flags: []string{
		"--s3-storage-class STANDARD_IA", `--s3-acl="private"`, "--s3-server-side-encryption=aws:kms", "--s3-sse-kms-key-id arn:aws:kms:eu-west-1:1:key/a-b", "--s3-force-path-style", "--s3-requester-pays=true",
		"--s3-chunk-size 64Mi", "--header-upload X-Amz-Tagging: use=copies", "--s3-no-check-bucket", "--s3-sign-accept-encoding=false",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if c.part != 64<<20 {
		t.Errorf("the parts have %d bytes", c.part)
	}
	for _, test := range []struct {
		name, method string
		query        []parameter
		stored       bool
	}{
		{"a file", http.MethodPut, nil, true},
		{"the start of a large file", http.MethodPost, []parameter{{"uploads", ""}}, true},
		{"a part", http.MethodPut, []parameter{{"partNumber", "1"}, {"uploadId", "a"}}, false},
		{"the end of a large file", http.MethodPost, []parameter{{"uploadId", "a"}}, false},
		{"reading", http.MethodGet, nil, false},
	} {
		r, err := c.request(t.Context(), test.method, "a", test.query, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.URL.Host != "s3.eu-west-1.amazonaws.com" || r.URL.Path != "/copies/a" || r.Header.Get("X-Amz-Request-Payer") != "requester" {
			t.Errorf("%s goes to %s with %v", test.name, r.URL, r.Header)
		}
		for name, want := range map[string]string{
			"X-Amz-Storage-Class": "STANDARD_IA", "X-Amz-Acl": "private", "X-Amz-Server-Side-Encryption": "aws:kms", "X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id": "arn:aws:kms:eu-west-1:1:key/a-b", "X-Amz-Tagging": "use=copies",
		} {
			if !test.stored {
				want = ""
			}
			if got := r.Header.Get(name); got != want {
				t.Errorf("%s has %s: %q, want %q", test.name, name, got, want)
			}
		}
	}
	// One request does not change the next one.
	if len(c.flags.stored) != 5 || len(c.flags.always) != 1 {
		t.Errorf("the headers are %v and %v", c.flags.stored, c.flags.always)
	}
}

func TestFlagsThatAreNotOne(t *testing.T) {
	for flag, exists := range map[string]bool{
		"--config /etc/passwd":                         false,
		"s3-acl private":                               false,
		"":                                             false,
		"--s3-acl":                                     true,
		"--s3-acl a\r\nHost: evil":                     true,
		"--s3-chunk-size 1M":                           true,
		"--s3-chunk-size 9000G":                        true,
		"--s3-chunk-size x":                            true,
		"--s3-force-path-style maybe":                  true,
		"--s3-sign-accept-encoding=true":               true,
		"--header-upload Host: evil":                   true,
		"--header-upload Authorization: x":             true,
		"--header X-Amz-Date: 20260101T000000Z":        true,
		"--header-upload X-Amz-Meta-A: a\r\nX-Evil: b": true,
	} {
		_, err := New(Config{Endpoint: "https://s3.example.com", Bucket: "copies", Flags: []string{flag}})
		var wrong *FlagError
		if !errors.As(err, &wrong) || wrong.Value != exists || wrong.Error() == "" {
			t.Errorf("%q answered %v", flag, err)
		}
	}
}
