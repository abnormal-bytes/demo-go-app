// Package version reports what is running. Release builds set Version, Commit
// and BuildTime with -ldflags (see the Makefile and Dockerfile), so cutting a
// release means tagging git, not editing source.
package version

import (
	"fmt"
	"strings"
)

var (
	// Version is a semantic version without the leading "v". A build that was
	// not given one reports a development version.
	Version   = "0.0.0-dev"
	Commit    = ""
	BuildTime = "unknown"
)

// SemVer returns Version without any leading "v".
func SemVer() string {
	return strings.TrimPrefix(Version, "v")
}

func FullVersion() string {
	return fmt.Sprintf(
		"v%s+commit.%s.time.%s", SemVer(), Commit, BuildTime)
}
