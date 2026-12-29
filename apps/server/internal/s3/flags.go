package s3

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The flags change what a client asks of a storage. They have the names of the
// ones of rclone, which people already know, and nothing else runs them: this
// list has all of them.

// FlagError says that a flag is not one of the list, or that its value is wrong.
type FlagError struct {
	Flag string
	// Value says that the flag exists.
	Value bool
}

func (e *FlagError) Error() string {
	if e.Value {
		return fmt.Sprintf("s3: the flag %q does not have a good value", e.Flag)
	}
	return fmt.Sprintf("s3: there is no flag %q", e.Flag)
}

// flags are what the client does in another way.
type flags struct {
	// stored are the headers of the requests that create a file, and always the
	// ones of all of them.
	stored, always http.Header
	// path says that the bucket always goes in the path.
	path bool
	// part is the size of the parts of a file, or zero.
	part int
}

const (
	// largestPart is the largest one that the panel has in its memory.
	largestPart = 1 << 30
	maxHeader   = 1024
)

var (
	wordPattern   = regexp.MustCompile(`^[A-Za-z0-9:._/+=@-]{1,512}$`)
	headerPattern = regexp.MustCompile(`^(?i:x-amz-[a-z0-9-]{1,64}|cache-control|content-disposition|expires)$`)
	sizePattern   = regexp.MustCompile(`^([0-9]{1,6})([kmg]?)i?b?$`)
)

// headerFlags are the ones that are only a header of the new files.
var headerFlags = map[string]string{
	"--s3-storage-class":          "X-Amz-Storage-Class",
	"--s3-acl":                    "X-Amz-Acl",
	"--s3-server-side-encryption": "X-Amz-Server-Side-Encryption",
	"--s3-sse-kms-key-id":         "X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id",
}

// already are the ones that ask for what the panel always does. People need them
// in rclone with some storages.
var already = map[string]string{
	"--s3-no-check-bucket":      "true",
	"--s3-sign-accept-encoding": "false",
	"--s3-disable-http2":        "false",
	"--s3-v2-auth":              "false",
}

// parseFlags reads flags as "--s3-acl private" or "--s3-acl=private".
func parseFlags(list []string) (flags, error) {
	out := flags{stored: http.Header{}, always: http.Header{}}
	for _, text := range list {
		text = strings.TrimSpace(text)
		name, value := text, ""
		if at := strings.IndexAny(text, " =\t"); at >= 0 {
			name, value = text[:at], strings.Trim(strings.TrimSpace(text[at+1:]), `"'`)
		}
		wrong := &FlagError{Flag: name, Value: true}
		if header, found := headerFlags[name]; found {
			if !wordPattern.MatchString(value) {
				return flags{}, wrong
			}
			out.stored.Set(header, value)
			continue
		}
		if only, found := already[name]; found {
			if value != only && (value != "" || only != "true") {
				return flags{}, wrong
			}
			continue
		}
		switch name {
		case "--s3-force-path-style", "--s3-requester-pays":
			on, err := strconv.ParseBool(value)
			if value != "" && err != nil {
				return flags{}, wrong
			}
			on = on || value == ""
			if name == "--s3-force-path-style" {
				out.path = on
			} else if on {
				out.always.Set("X-Amz-Request-Payer", "requester")
			}
		case "--s3-chunk-size":
			found := sizePattern.FindStringSubmatch(strings.ToLower(value))
			if found == nil {
				return flags{}, wrong
			}
			size, _ := strconv.Atoi(found[1])
			// rclone also reads a number alone as KiB.
			size <<= map[string]int{"": 10, "k": 10, "m": 20, "g": 30}[found[2]]
			// A storage does not accept smaller ones.
			if size < 5<<20 || size > largestPart {
				return flags{}, wrong
			}
			out.part = size
		case "--header", "--header-upload":
			header, content, found := strings.Cut(value, ":")
			header, content = strings.TrimSpace(header), strings.TrimSpace(content)
			if !found || !headerPattern.MatchString(header) || content == "" || len(content) > maxHeader || !plain(content) || slices.Contains(ownHeaders, strings.ToLower(header)) {
				return flags{}, wrong
			}
			if name == "--header" {
				out.always.Set(header, content)
			} else {
				out.stored.Set(header, content)
			}
		default:
			return flags{}, &FlagError{Flag: name}
		}
	}
	return out, nil
}

// ownHeaders are the ones of the signature.
var ownHeaders = []string{"x-amz-date", "x-amz-content-sha256", "x-amz-security-token", "x-amz-decoded-content-length"}

func plain(text string) bool {
	for i := range len(text) {
		if text[i] < 0x20 || text[i] > 0x7e {
			return false
		}
	}
	return true
}

// with adds some headers to a request.
func with(r *http.Request, headers http.Header) {
	for name, values := range headers {
		r.Header[name] = values
	}
}
