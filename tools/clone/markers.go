package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Template files mark the parts that belong to one dependency:
//
//	# >>> postgres
//	...
//	# <<< postgres
//
// (also with // and <!-- --> comments). Generating a service keeps a block's
// contents when the feature is on, removes the whole block when it is off, and
// always removes the marker lines. Blocks cannot nest.
var markerPattern = regexp.MustCompile(`^\s*(?:#|//|<!--)\s*(>>>|<<<)\s+([a-z-]+)\s*(?:-->)?\s*$`)

// processMarkers applies the markers in content. enabled says which features are
// kept; unknown feature names are an error so a typo cannot leave a block in.
func processMarkers(name string, content string, enabled map[string]bool) (string, error) {
	lines := strings.SplitAfter(content, "\n")
	var out strings.Builder
	open := ""
	skipping := false

	for i, line := range lines {
		match := markerPattern.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if match == nil {
			if !skipping {
				out.WriteString(line)
			}
			continue
		}
		kind, feature := match[1], match[2]
		if !features[feature] {
			return "", fmt.Errorf("%s:%d: unknown feature %q in marker", name, i+1, feature)
		}
		switch kind {
		case ">>>":
			if open != "" {
				return "", fmt.Errorf("%s:%d: block %q opened inside block %q (blocks cannot nest)", name, i+1, feature, open)
			}
			open, skipping = feature, !enabled[feature]
		case "<<<":
			if open != feature {
				return "", fmt.Errorf("%s:%d: closing %q but the open block is %q", name, i+1, feature, open)
			}
			open, skipping = "", false
		}
	}
	if open != "" {
		return "", fmt.Errorf("%s: block %q is never closed", name, open)
	}
	return out.String(), nil
}

// hasMarkers is a cheap pre-check so most files are not re-split.
func hasMarkers(content string) bool {
	return strings.Contains(content, ">>> ")
}
