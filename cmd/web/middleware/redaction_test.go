package middleware

import (
	"net/http"
	"net/url"
	"testing"
)

func TestRedactorHeadersRedactsSensitiveValues(t *testing.T) {
	redactor := Redactor{}
	headers := http.Header{
		"Authorization": {"Bearer secret-token"},
		"Cookie":        {"session=abc123"},
		"User-Agent":    {"curl/8.0"},
	}

	got := redactor.Headers(headers)

	if got["Authorization"] != redactedValue {
		t.Fatalf("Authorization = %q; want %q", got["Authorization"], redactedValue)
	}
	if got["Cookie"] != redactedValue {
		t.Fatalf("Cookie = %q; want %q", got["Cookie"], redactedValue)
	}
	if got["User-Agent"] != "curl/8.0" {
		t.Fatalf("User-Agent = %q; want %q", got["User-Agent"], "curl/8.0")
	}
}

func TestRedactorQueryAndFieldsRedactSensitiveValues(t *testing.T) {
	redactor := Redactor{}
	query := url.Values{
		"token":     {"secret"},
		"page":      {"2"},
		"api_key":   {"abc"},
		"redirect":  {"home"},
		"csrfToken": {"nonce"},
	}
	fields := map[string]any{
		"password": "swordfish",
		"profile": map[string]any{
			"email":      "user@example.com",
			"api_secret": "shh",
		},
		"scopes": []any{"read", "write"},
	}

	gotQuery := redactor.Query(query)
	gotFields := redactor.Fields(fields)

	if gotQuery["token"] != redactedValue || gotQuery["api_key"] != redactedValue || gotQuery["csrfToken"] != redactedValue {
		t.Fatal("sensitive query params were not redacted")
	}
	if gotQuery["page"] != "2" || gotQuery["redirect"] != "home" {
		t.Fatal("non-sensitive query params were modified")
	}
	if gotFields["password"] != redactedValue {
		t.Fatal("password field was not redacted")
	}
	profile, ok := gotFields["profile"].(map[string]any)
	if !ok {
		t.Fatal("profile is not a map")
	}
	if profile["api_secret"] != redactedValue {
		t.Fatal("nested api_secret field was not redacted")
	}
	if profile["email"] != "user@example.com" {
		t.Fatal("non-sensitive nested field was modified")
	}
}

func TestRedactorCanBeDisabled(t *testing.T) {
	redactor := Redactor{Disable: true}

	if got := redactor.RedactValue("Authorization", "Bearer secret-token"); got != "Bearer secret-token" {
		t.Fatalf("got %q; want original value", got)
	}
}
