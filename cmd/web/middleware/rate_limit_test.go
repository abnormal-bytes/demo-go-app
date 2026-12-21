package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
)

func serveFrom(h http.Handler, remote string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
	req.RemoteAddr = remote
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestRateLimitIsPerClientIP(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := RateLimit(api.NewRateLimiter(2, time.Minute), time.Minute, ClientIPPolicy{})(ok)

	for range 2 {
		if rr := serveFrom(h, "203.0.113.1:5000"); rr.Code != http.StatusNoContent {
			t.Fatalf("within the limit = %d", rr.Code)
		}
	}
	rr := serveFrom(h, "203.0.113.1:5001") // same IP, new source port
	if rr.Code != http.StatusTooManyRequests || rr.Header().Get("Retry-After") != "60" {
		t.Fatalf("over the limit = %d, Retry-After %q; want 429 and 60", rr.Code, rr.Header().Get("Retry-After"))
	}
	if got := rr.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q; want the JSON error envelope", got)
	}
	if rr := serveFrom(h, "203.0.113.2:5000"); rr.Code != http.StatusNoContent {
		t.Fatalf("a different client was limited: %d", rr.Code)
	}
}

func TestRateLimitIgnoresForwardedForFromUntrustedPeers(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := RateLimit(api.NewRateLimiter(1, time.Minute), time.Minute, ClientIPPolicy{})(ok)

	serveFrom(h, "203.0.113.1:1", "X-Forwarded-For", "198.51.100.1")
	if rr := serveFrom(h, "203.0.113.1:2", "X-Forwarded-For", "198.51.100.99"); rr.Code != http.StatusTooManyRequests {
		t.Fatalf("a spoofed X-Forwarded-For escaped the limit: %d", rr.Code)
	}
}

func TestRateLimitUsesForwardedForBehindATrustedProxy(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	policy := ClientIPPolicy{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	h := RateLimit(api.NewRateLimiter(1, time.Minute), time.Minute, policy)(ok)

	serveFrom(h, "10.1.1.1:1", "X-Forwarded-For", "198.51.100.1")
	if rr := serveFrom(h, "10.1.1.1:2", "X-Forwarded-For", "198.51.100.1"); rr.Code != http.StatusTooManyRequests {
		t.Fatalf("the same real client behind the proxy = %d; want 429", rr.Code)
	}
	if rr := serveFrom(h, "10.1.1.1:3", "X-Forwarded-For", "198.51.100.2"); rr.Code != http.StatusNoContent {
		t.Fatalf("a different real client behind the proxy = %d; want 204", rr.Code)
	}
}

func TestNilLimiterDisablesRateLimiting(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := RateLimit(nil, time.Minute, ClientIPPolicy{})(ok)
	for range 100 {
		if rr := serveFrom(h, "203.0.113.1:1"); rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d with no limiter", rr.Code)
		}
	}
}
