package docker

import (
	"os"
	"regexp"
)

// The files that Docker mounts in every container come from a directory with
// the identifier of the container, as
// "/var/lib/docker/containers/<identifier>/hostname".
var containerMount = regexp.MustCompile(`/containers/([0-9a-f]{64})/(?:hostname|hosts|resolv\.conf) `)

var shortID = regexp.MustCompile(`^[0-9a-f]{12}$`)

// SelfID returns the identifier of the container that runs this program, or
// an empty string outside of a container. The panel uses it to protect its
// own container: see docs/adr/0006-security-model.md.
func SelfID() string {
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return ""
	}
	if id := selfFromMounts(string(mounts)); id != "" {
		return id
	}
	// Docker creates this file in its containers. Their name on the network
	// is the start of their identifier, unless somebody chose another one.
	if _, err := os.Stat("/.dockerenv"); err == nil {
		if name, err := os.Hostname(); err == nil && shortID.MatchString(name) {
			return name
		}
	}
	return ""
}

func selfFromMounts(mounts string) string {
	if match := containerMount.FindStringSubmatch(mounts); match != nil {
		return match[1]
	}
	return ""
}
