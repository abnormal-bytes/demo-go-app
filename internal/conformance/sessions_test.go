package conformance

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"
)

type sessionBody struct {
	Authenticated bool   `json:"authenticated"`
	CSRFToken     string `json:"csrf_token"`
}

// exerciseSessions drives the reference session routes of a running service
// through a real cookie jar. Signing in depends on the service's identity
// provider, so this covers what does not: an anonymous session and its CSRF
// token, CSRF-protected logout, and that logout ends the session. It returns
// the session cookie the service issued.
func exerciseSessions(t *testing.T, appURL string) *http.Cookie {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	base, _ := url.Parse(appURL)

	resp := mustRequest(t, client, http.MethodGet, appURL+"/api/reference/me", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous /me = %d; want 401", resp.StatusCode)
	}
	if len(jar.Cookies(base)) != 0 {
		t.Fatal("an anonymous request that asked for nothing was given a session cookie")
	}

	resp = mustRequest(t, client, http.MethodGet, appURL+"/api/reference/session", nil, nil)
	var shown sessionBody
	decodeJSON(t, resp.Body, &shown)
	resp.Body.Close()
	if shown.Authenticated || shown.CSRFToken == "" {
		t.Fatalf("session = %+v; want anonymous with a CSRF token", shown)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q; want no-store", got)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookies = %+v; want one HttpOnly SameSite=Lax session cookie", cookies)
	}
	issued := cookies[0]

	resp = mustRequest(t, client, http.MethodPost, appURL+"/api/reference/logout", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("logout without a CSRF token = %d; want 403", resp.StatusCode)
	}

	resp = mustRequest(t, client, http.MethodPost, appURL+"/api/reference/logout", nil, map[string]string{"X-CSRF-Token": shown.CSRFToken})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout with the CSRF token = %d; want 204", resp.StatusCode)
	}

	// Replaying the old cookie by hand: the server-side session is gone.
	req, _ := http.NewRequest(http.MethodGet, appURL+"/api/reference/session", nil)
	req.AddCookie(issued)
	replay, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var after sessionBody
	decodeJSON(t, replay.Body, &after)
	replay.Body.Close()
	if after.CSRFToken == shown.CSRFToken {
		t.Fatal("the logged-out session's CSRF token is still served: the session was not deleted")
	}
	return issued
}

func TestSessionsWithTheMemoryStore(t *testing.T) {
	service := startManagedService(t, serviceOptions{env: map[string]string{
		"SESSIONS_ENABLED": "true",
		"SESSION_STORE":    "memory",
	}})
	t.Cleanup(func() { stopService(t, service) })

	exerciseSessions(t, service.appURL)
}

func TestSessionsAreOffByDefault(t *testing.T) {
	service := startManagedService(t)
	t.Cleanup(func() { stopService(t, service) })

	client := &http.Client{Timeout: 5 * time.Second}
	resp := mustRequest(t, client, http.MethodGet, service.appURL+"/api/reference/session", nil, nil)
	defer resp.Body.Close()
	assertErrorCode(t, resp, http.StatusNotFound, "not_found")
}

func TestAPIRateLimit(t *testing.T) {
	service := startManagedService(t, serviceOptions{env: map[string]string{
		"RATE_LIMIT_REQUESTS": "3",
		"RATE_LIMIT_WINDOW":   "1m",
	}})
	t.Cleanup(func() { stopService(t, service) })

	client := &http.Client{Timeout: 5 * time.Second}
	echo := func() *http.Response {
		return mustRequest(t, client, http.MethodPost, service.appURL+"/api/reference/echo",
			strings.NewReader(`{"message":"hi"}`), map[string]string{"Content-Type": "application/json"})
	}
	for i := range 3 {
		resp := echo()
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d = %d; want 200", i+1, resp.StatusCode)
		}
	}
	resp := echo()
	defer resp.Body.Close()
	assertErrorCode(t, resp, http.StatusTooManyRequests, "rate_limited")
	if resp.Header.Get("Retry-After") != "60" {
		t.Fatalf("Retry-After = %q; want 60", resp.Header.Get("Retry-After"))
	}

	page := mustRequest(t, client, http.MethodGet, service.appURL+"/", nil, nil)
	io.Copy(io.Discard, page.Body)
	page.Body.Close()
	if page.StatusCode != http.StatusOK {
		t.Fatalf("home page while the API is limited = %d; want 200", page.StatusCode)
	}
}

func TestRequestLimitsAreConfigurable(t *testing.T) {
	service := startManagedService(t, serviceOptions{env: map[string]string{"MAX_REQUEST_BODY_BYTES": "64"}})
	t.Cleanup(func() { stopService(t, service) })

	client := &http.Client{Timeout: 5 * time.Second}
	big, _ := json.Marshal(map[string]string{"message": strings.Repeat("x", 200)})
	resp := mustRequest(t, client, http.MethodPost, service.appURL+"/api/reference/echo",
		strings.NewReader(string(big)), map[string]string{"Content-Type": "application/json"})
	defer resp.Body.Close()
	assertErrorCode(t, resp, http.StatusRequestEntityTooLarge, "request_too_large")
}
