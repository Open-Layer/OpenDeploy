// Package version holds the version of the binary.
package version

// Version is the version of the binary. The build sets it with -ldflags, and
// a build without it is a development build.
var Version = "dev"
