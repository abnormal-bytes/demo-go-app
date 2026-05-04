package middleware

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const redactedValue = "[REDACTED]"

var sensitiveKeyFragments = []string{
	"auth",
	"cookie",
	"csrf",
	"credential",
	"key",
	"pass",
	"secret",
	"session",
	"token",
}

var sensitiveExactKeys = []string{
	"authorization",
	"cookie",
	"set-cookie",
	"x-api-key",
	"x-auth-token",
	"x-csrf-token",
	"x-forwarded-access-token",
	"x-session-id",
}

type Redactor struct {
	Disable bool
}

func (r Redactor) Headers(headers http.Header) map[string]string {
	result := make(map[string]string, len(headers))
	for name, values := range headers {
		result[name] = r.RedactValue(name, strings.Join(values, ","))
	}
	return result
}

func (r Redactor) Query(values url.Values) map[string]string {
	result := make(map[string]string, len(values))
	for name, entries := range values {
		result[name] = r.RedactValue(name, strings.Join(entries, ","))
	}
	return result
}

func (r Redactor) Fields(fields map[string]any) map[string]any {
	result := make(map[string]any, len(fields))
	for name, value := range fields {
		result[name] = r.redactAny(name, value)
	}
	return result
}

func (r Redactor) RedactValue(name, value string) string {
	if r.Disable || !isSensitiveKey(name) {
		return value
	}
	return redactedValue
}

func (r Redactor) redactAny(name string, value any) any {
	switch typed := value.(type) {
	case string:
		return r.RedactValue(name, typed)
	case map[string]any:
		return r.Fields(typed)
	case []any:
		result := make([]any, len(typed))
		for i, entry := range typed {
			result[i] = r.redactAny(name, entry)
		}
		return result
	default:
		return value
	}
}

func isSensitiveKey(name string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		return false
	}
	if slices.Contains(sensitiveExactKeys, normalized) {
		return true
	}
	for _, fragment := range sensitiveKeyFragments {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	return false
}
