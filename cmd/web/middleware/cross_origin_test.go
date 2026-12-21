package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func crossOriginRequest(h http.Handler, method, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Host = "app.example.com"
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestCrossOriginProtection(t *testing.T) {
	var logs bytes.Buffer
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := CrossOriginProtection(slog.New(slog.NewJSONHandler(&logs, nil)), []string{"https://frontend.example.com"})(ok)

	for _, tc := range []struct {
		name    string
		method  string
		path    string
		headers []string
		want    int
	}{
		{"a form on another site posting to the API", "POST", "/api/x", []string{"Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example"}, http.StatusForbidden},
		{"a request from a sibling subdomain", "DELETE", "/api/x", []string{"Sec-Fetch-Site", "same-site", "Origin", "https://other.example.com"}, http.StatusForbidden},
		{"an old browser that only sends Origin", "PUT", "/api/x", []string{"Origin", "https://evil.example"}, http.StatusForbidden},
		{"the same site's own page", "POST", "/api/x", []string{"Sec-Fetch-Site", "same-origin", "Origin", "https://app.example.com"}, http.StatusNoContent},
		{"a trusted front-end", "POST", "/api/x", []string{"Sec-Fetch-Site", "cross-site", "Origin", "https://frontend.example.com"}, http.StatusNoContent},
		{"curl or another service (no browser headers)", "POST", "/api/x", nil, http.StatusNoContent},
		{"cross-site reads are not state changes", "GET", "/api/x", []string{"Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example"}, http.StatusNoContent},
		{"cross-site page POST gets a plain refusal", "POST", "/ui/x", []string{"Sec-Fetch-Site", "cross-site"}, http.StatusForbidden},
	} {
		if rr := crossOriginRequest(h, tc.method, tc.path, tc.headers...); rr.Code != tc.want {
			t.Errorf("%s: status = %d; want %d", tc.name, rr.Code, tc.want)
		}
	}

	rr := crossOriginRequest(h, "POST", "/api/x", "Sec-Fetch-Site", "cross-site")
	if got := rr.Header().Get("Content-Type"); got != "application/json" || !strings.Contains(rr.Body.String(), `"cross_origin_request"`) {
		t.Errorf("API refusal = %q %s; want the JSON error envelope", got, rr.Body.String())
	}
	if !strings.Contains(logs.String(), `"action":"cross_origin_request"`) {
		t.Errorf("a blocked request should be logged as a security event: %s", logs.String())
	}
}

func TestCrossOriginProtectionIgnoresMalformedTrustedOrigins(t *testing.T) {
	var logs bytes.Buffer
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := CrossOriginProtection(slog.New(slog.NewJSONHandler(&logs, nil)), []string{"not-an-origin"})(ok)

	if rr := crossOriginRequest(h, "POST", "/api/x", "Sec-Fetch-Site", "cross-site", "Origin", "not-an-origin"); rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d; a malformed trusted origin must trust nothing", rr.Code)
	}
	if !strings.Contains(logs.String(), "ignoring an invalid trusted origin") {
		t.Fatalf("the bad entry should be logged: %s", logs.String())
	}
}
