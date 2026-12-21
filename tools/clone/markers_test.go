package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessMarkers(t *testing.T) {
	on := map[string]bool{"postgres": true}
	off := map[string]bool{}

	tests := []struct {
		name    string
		in      string
		enabled map[string]bool
		want    string
		wantErr string
	}{
		{"kept, markers removed", "a\n# >>> postgres\nb\n# <<< postgres\nc\n", on, "a\nb\nc\n", ""},
		{"block removed", "a\n# >>> postgres\nb\n# <<< postgres\nc\n", off, "a\nc\n", ""},
		{"go comments", "a\n\t// >>> postgres\n\tb\n\t// <<< postgres\nc\n", off, "a\nc\n", ""},
		{"html comments", "a\n<!-- >>> postgres -->\nb\n<!-- <<< postgres -->\nc\n", off, "a\nc\n", ""},
		{"indented yaml", "x:\n  # >>> postgres\n  y: 1\n  # <<< postgres\n  z: 2\n", off, "x:\n  z: 2\n", ""},
		{"two blocks", "# >>> postgres\na\n# <<< postgres\n# >>> redis\nb\n# <<< redis\n", map[string]bool{"redis": true}, "b\n", ""},
		{"no trailing newline", "a\n# >>> postgres\nb\n# <<< postgres", off, "a\n", ""},
		{"crlf", "a\r\n# >>> postgres\r\nb\r\n# <<< postgres\r\nc\r\n", off, "a\r\nc\r\n", ""},
		{"prose mentioning the syntax is untouched", "use \">>> name\" to mark a block\n", off, "use \">>> name\" to mark a block\n", ""},
		{"unknown feature", "# >>> postgress\nb\n# <<< postgress\n", on, "", "unknown feature"},
		{"nested", "# >>> postgres\n# >>> redis\n# <<< redis\n# <<< postgres\n", on, "", "cannot nest"},
		{"mismatched close", "# >>> postgres\n# <<< redis\n", on, "", "closing"},
		{"unclosed", "# >>> postgres\nb\n", on, "", "never closed"},
		{"close without open", "# <<< postgres\n", on, "", "closing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := processMarkers("test", tt.in, tt.enabled)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v; want to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

// Every marker in the real template must be well formed, whichever dependencies
// a service picks. This runs on every `go test`, so a typo in a marker fails CI
// in the template repo instead of in somebody's new service.
func TestTemplateMarkersAreWellFormedForEveryCombination(t *testing.T) {
	root := filepath.Join("..", "..")
	combinations := []map[string]bool{
		{},
		{"postgres": true, "infra": true},
		{"redis": true, "rabbitmq": true, "infra": true},
		{"postgres": true, "redis": true, "rabbitmq": true, "infra": true},
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".terraform", "bin", "node_modules", "clone":
				return filepath.SkipDir
			}
			return nil
		}
		raw, err := os.ReadFile(path) // #nosec G304 -- walking the repository under test
		if err != nil || !isText(raw) || !hasMarkers(string(raw)) {
			return nil
		}
		for _, enabled := range combinations {
			if _, err := processMarkers(path, string(raw), enabled); err != nil {
				t.Errorf("%v", err)
				break
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
