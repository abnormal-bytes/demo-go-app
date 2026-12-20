// Package envx holds small, strict helpers for reading typed values from the
// environment. Every package that owns configuration (config, deps/*) uses it so
// parsing and error messages stay uniform.
package envx

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Lookup has the same shape as os.LookupEnv so tests can inject a map.
type Lookup func(string) (string, bool)

// String returns the trimmed value and whether it was set to something non-empty.
func (l Lookup) String(key string) (string, bool) {
	value, ok := l(key)
	value = strings.TrimSpace(value)
	return value, ok && value != ""
}

func (l Lookup) Bool(key string, def bool) (bool, error) {
	value, ok := l.String(key)
	if !ok {
		return def, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", key, err)
	}
	return parsed, nil
}

func (l Lookup) Int(key string, def, min, max int) (int, error) {
	value, ok := l.String(key)
	if !ok {
		return def, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	if parsed < min || parsed > max {
		return 0, fmt.Errorf("%s must be between %d and %d", key, min, max)
	}
	return parsed, nil
}

// Duration parses values such as 30s, 5m or 1h. Zero is rejected unless allowZero is set.
func (l Lookup) Duration(key string, def time.Duration, allowZero bool) (time.Duration, error) {
	value, ok := l.String(key)
	if !ok {
		return def, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration such as 30s, 5m, or 1h: %w", key, err)
	}
	if parsed < 0 || (parsed == 0 && !allowZero) {
		return 0, fmt.Errorf("%s must be greater than zero", key)
	}
	return parsed, nil
}

func (l Lookup) Float(key string, def, min, max float64) (float64, error) {
	value, ok := l.String(key)
	if !ok {
		return def, nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be a number: %w", key, err)
	}
	if parsed < min || parsed > max {
		return 0, fmt.Errorf("%s must be between %g and %g", key, min, max)
	}
	return parsed, nil
}
