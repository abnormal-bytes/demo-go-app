package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

func errorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var body api.ErrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not the JSON error envelope: %v", rr.Body.String(), err)
	}
	return body.Error.Code
}

func TestAPIRateLimitCoversAPIRoutesOnly(t *testing.T) {
	d := testDeps(func(d *Deps) {
		d.RateLimiter = api.NewRateLimiter(2, time.Minute)
		d.Config.RateLimit = config.RateLimitConfig{Requests: 2, Window: time.Minute}
	})
	h := AppMux(d)

	post := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.7:1234"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	for range 2 {
		if rr := post(); rr.Code != http.StatusOK {
			t.Fatalf("within the limit = %d", rr.Code)
		}
	}
	rr := post()
	if rr.Code != http.StatusTooManyRequests || errorCode(t, rr) != "rate_limited" || rr.Header().Get("Retry-After") == "" {
		t.Fatalf("over the limit = %d %s", rr.Code, rr.Body.String())
	}

	// The page and its assets share the client's IP but not the API budget.
	page := httptest.NewRequest(http.MethodGet, "/", nil)
	page.RemoteAddr = "203.0.113.7:1234"
	prr := httptest.NewRecorder()
	h.ServeHTTP(prr, page)
	if prr.Code != http.StatusOK {
		t.Fatalf("home page while API-limited = %d; want 200", prr.Code)
	}
}
