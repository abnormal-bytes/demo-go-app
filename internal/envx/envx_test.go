package envx

import (
	"strings"
	"testing"
	"time"
)

func lookupFrom(values map[string]string) Lookup {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestStringTrimsAndTreatsBlankAsUnset(t *testing.T) {
	l := lookupFrom(map[string]string{"A": "  value \n", "B": "   ", "C": ""})
	if got, ok := l.String("A"); !ok || got != "value" {
		t.Errorf("String(A) = %q, %v; want value, true", got, ok)
	}
	for _, key := range []string{"B", "C", "missing"} {
		if got, ok := l.String(key); ok || got != "" {
			t.Errorf("String(%s) = %q, %v; want unset", key, got, ok)
		}
	}
}

func TestTypedHelpers(t *testing.T) {
	l := lookupFrom(map[string]string{
		"BOOL": "true", "INT": "42", "DUR": "90s", "FLOAT": "0.5",
		"BAD_BOOL": "maybe", "BAD_INT": "4x", "BAD_DUR": "soon", "BAD_FLOAT": "half",
		"LOW": "1", "HIGH": "1000", "NEG_DUR": "-1s", "ZERO_DUR": "0s",
	})

	if v, err := l.Bool("BOOL", false); err != nil || !v {
		t.Errorf("Bool = %v, %v", v, err)
	}
	if v, err := l.Bool("missing", true); err != nil || !v {
		t.Errorf("Bool default = %v, %v", v, err)
	}
	if v, err := l.Int("INT", 0, 1, 100); err != nil || v != 42 {
		t.Errorf("Int = %v, %v", v, err)
	}
	if v, err := l.Duration("DUR", 0, false); err != nil || v != 90*time.Second {
		t.Errorf("Duration = %v, %v", v, err)
	}
	if v, err := l.Float("FLOAT", 0, 0, 1); err != nil || v != 0.5 {
		t.Errorf("Float = %v, %v", v, err)
	}
	if v, err := l.Duration("ZERO_DUR", time.Second, true); err != nil || v != 0 {
		t.Errorf("Duration zero allowed = %v, %v", v, err)
	}

	for name, err := range map[string]error{
		"bool":           func() error { _, err := l.Bool("BAD_BOOL", false); return err }(),
		"int":            func() error { _, err := l.Int("BAD_INT", 0, 0, 10); return err }(),
		"int too low":    func() error { _, err := l.Int("LOW", 0, 2, 10); return err }(),
		"int too high":   func() error { _, err := l.Int("HIGH", 0, 0, 10); return err }(),
		"duration":       func() error { _, err := l.Duration("BAD_DUR", 0, false); return err }(),
		"negative":       func() error { _, err := l.Duration("NEG_DUR", 0, true); return err }(),
		"zero not given": func() error { _, err := l.Duration("ZERO_DUR", 0, false); return err }(),
		"float":          func() error { _, err := l.Float("BAD_FLOAT", 0, 0, 1); return err }(),
		"float range":    func() error { _, err := l.Float("INT", 0, 0, 1); return err }(),
	} {
		if err == nil {
			t.Errorf("%s: error = nil; want an error", name)
		}
	}

	_, err := l.Int("BAD_INT", 0, 0, 10)
	if err == nil || !strings.Contains(err.Error(), "BAD_INT") {
		t.Errorf("error %v should name the variable", err)
	}
}
