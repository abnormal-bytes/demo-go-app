package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRouteTimeout(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	RouteTimeout(1*time.Millisecond)(next).ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusServiceUnavailable)
	}
}
