package version

import "fmt"

const (
	MAJOR = 0
	MINOR = 0
	PATCH = 1
)

var (
	Commit    = ""
	BuildTime = "unknown"
)

func SemVer() string {
	return fmt.Sprintf("%d.%d.%d", MAJOR, MINOR, PATCH)
}

func FullVersion() string {
	return fmt.Sprintf(
		"v%s+commit.%s.time.%s", SemVer(), Commit, BuildTime)
}
