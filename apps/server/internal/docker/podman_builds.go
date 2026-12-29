package docker

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Podman builds with Buildah. The folders that a step keeps for the next build,
// as "RUN --mount=type=cache", belong there to every build of the server, and
// what one Dockerfile leaves in them would get into the images of another stack.
// BuildKit has a name for the ones of each build, and Buildah does not. So the
// panel writes that name in the Dockerfile.
//
// The Dockerfile that is changed is the one whose image has to be safe. The one
// of somebody that hides a folder from the panel only reads what others left on
// purpose.

var cacheMount = regexp.MustCompile(`(?m)(^|[ \t])--mount=(\S+)`)

// maxDockerfile is the longest Dockerfile that the panel changes.
const maxDockerfile = 1 << 20

// ownCaches gives the folders of a Dockerfile a name that only has the builds
// of a space. Without a space, the steps have none of them.
func ownCaches(dockerfile, space string) string {
	return cacheMount.ReplaceAllStringFunc(dockerfile, func(match string) string {
		found := cacheMount.FindStringSubmatch(match)
		options := strings.Split(strings.Trim(found[2], `"'`), ",")
		value := func(names ...string) string {
			for _, option := range options {
				if name, value, _ := strings.Cut(option, "="); slices.Contains(names, strings.ToLower(strings.Trim(name, `"'`))) {
					return strings.Trim(value, `"'`)
				}
			}
			return ""
		}
		if !strings.EqualFold(value("type"), "cache") {
			return match
		}
		if space == "" {
			return found[1]
		}
		id := value("id")
		if id == "" {
			id = value("target", "dst", "destination")
		}
		sum := sha256.Sum256([]byte(space + "\x00" + id))
		options = slices.DeleteFunc(options, func(option string) bool {
			name, _, _ := strings.Cut(option, "=")
			return strings.EqualFold(strings.Trim(name, `"'`), "id")
		})
		return found[1] + "--mount=" + strings.Join(append(options, "id="+hex.EncodeToString(sum[:])), ",")
	})
}

// changeDockerfile copies the files of a build, with another Dockerfile.
func changeDockerfile(out io.Writer, code io.Reader, name string, change func(string) (string, error)) error {
	in, files, found := tar.NewReader(code), tar.NewWriter(out), false
	for {
		header, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		var content io.Reader = in
		if path.Clean("/"+header.Name) == path.Clean("/"+name) {
			if header.Typeflag != tar.TypeReg || header.Size > maxDockerfile {
				return fmt.Errorf("%w: Podman needs a Dockerfile that is a file, and no larger than %d bytes", ErrBuild, maxDockerfile)
			}
			text, err := io.ReadAll(in)
			if err != nil {
				return err
			}
			changed, err := change(string(text))
			if err != nil {
				return err
			}
			header.Size, content, found = int64(len(changed)), strings.NewReader(changed), true
		}
		if err := files.WriteHeader(header); err != nil {
			return err
		}
		if _, err := io.Copy(files, content); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("%w: the Dockerfile %s is not there", ErrBuild, name)
	}
	return files.Close()
}
