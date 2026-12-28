package docker

import (
	"os"
	"regexp"
)

// The files that the engine mounts in every container come from a directory with
// the identifier of the container: "/var/lib/docker/containers/<identifier>/hostname"
// with Docker, and ".../overlay-containers/<identifier>/userdata/hostname" with
// Podman.
var containerMount = regexp.MustCompile(`(?:/containers/([0-9a-f]{64})|/[a-z0-9]+-containers/([0-9a-f]{64})/userdata)/(?:hostname|hosts|resolv\.conf) `)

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
	// Docker creates the first file in its containers, and Podman the second one.
	// Their name on the network is the start of their identifier, unless somebody
	// chose another one.
	for _, file := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(file); err != nil {
			continue
		}
		if name, err := os.Hostname(); err == nil && shortID.MatchString(name) {
			return name
		}
	}
	return ""
}

func selfFromMounts(mounts string) string {
	if match := containerMount.FindStringSubmatch(mounts); match != nil {
		return match[1] + match[2]
	}
	return ""
}
