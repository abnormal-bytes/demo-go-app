package version

import "testing"

func TestSemVer(t *testing.T) {
	original := Version
	t.Cleanup(func() { Version = original })

	for _, tt := range []struct{ name, set, want string }{
		{"development default", original, "0.0.0-dev"},
		{"plain", "1.2.3", "1.2.3"},
		{"git tag with v prefix", "v1.2.3", "1.2.3"},
		{"pre-release", "1.3.0-rc.1", "1.3.0-rc.1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			Version = tt.set
			if got := SemVer(); got != tt.want {
				t.Errorf("got %q; want %q", got, tt.want)
			}
		})
	}
}

func TestFullVersion(t *testing.T) {
	originalVersion, originalCommit, originalBuildTime := Version, Commit, BuildTime
	t.Cleanup(func() {
		Version, Commit, BuildTime = originalVersion, originalCommit, originalBuildTime
	})

	tests := []struct {
		name      string
		version   string
		commit    string
		buildTime string
		want      string
	}{
		{
			name:      "default build metadata",
			version:   "0.0.0-dev",
			commit:    "",
			buildTime: "unknown",
			want:      "v0.0.0-dev+commit..time.unknown",
		},
		{
			name:      "explicit build metadata",
			version:   "v1.4.0",
			commit:    "abc123",
			buildTime: "2026-04-22T15:00:00Z",
			want:      "v1.4.0+commit.abc123.time.2026-04-22T15:00:00Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			Version, Commit, BuildTime = tt.version, tt.commit, tt.buildTime

			got := FullVersion()
			if got != tt.want {
				t.Errorf("got %q; want %q", got, tt.want)
			}
		})
	}
}
