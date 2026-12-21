package conformance

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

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
