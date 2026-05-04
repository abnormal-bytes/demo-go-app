package version

import "testing"

func TestSemVer(t *testing.T) {
	got := SemVer()
	want := "0.0.1"

	if got != want {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestFullVersion(t *testing.T) {
	originalCommit := Commit
	originalBuildTime := BuildTime
	t.Cleanup(func() {
		Commit = originalCommit
		BuildTime = originalBuildTime
	})

	tests := []struct {
		name      string
		commit    string
		buildTime string
		want      string
	}{
		{
			name:      "default build metadata",
			commit:    "",
			buildTime: "unknown",
			want:      "v0.0.1+commit..time.unknown",
		},
		{
			name:      "explicit build metadata",
			commit:    "abc123",
			buildTime: "2026-04-22T15:00:00Z",
			want:      "v0.0.1+commit.abc123.time.2026-04-22T15:00:00Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			Commit = tt.commit
			BuildTime = tt.buildTime

			got := FullVersion()
			if got != tt.want {
				t.Errorf("got %q; want %q", got, tt.want)
			}
		})
	}
}
