package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORSHeadersAreDisabledByDefault(t *testing.T) {
	cfg := testConfig()
	appMux := AppMux(cfg)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://frontend.example.com")
	appMux.ServeHTTP(rr, req)

	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q; want empty", got)
	}
}
