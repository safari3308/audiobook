// Package version holds the build version, overridden with -ldflags at release time.
package version

// Version is the application version. Build with
// -ldflags "-X github.com/safari3308/audiobook/internal/version.Version=1.2.3".
var Version = "dev"
