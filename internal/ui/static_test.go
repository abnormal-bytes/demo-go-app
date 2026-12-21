package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func get(h http.Handler, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestStaticAssetsAreCacheableAndRevalidatable(t *testing.T) {
	h := StaticHandler()

	first := get(h, "/static/css/app.css", nil)
	if first.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", first.Code)
	}
	etag := first.Header().Get("ETag")
	if etag == "" || first.Header().Get("Cache-Control") == "" {
		t.Fatalf("ETag = %q, Cache-Control = %q; want both set", etag, first.Header().Get("Cache-Control"))
	}

	again := get(h, "/static/css/app.css", map[string]string{"If-None-Match": etag})
	if again.Code != http.StatusNotModified {
		t.Fatalf("revalidation status = %d; want 304", again.Code)
	}

	stale := get(h, "/static/css/app.css", map[string]string{"If-None-Match": `"something-else"`})
	if stale.Code != http.StatusOK {
		t.Fatalf("stale validator status = %d; want 200", stale.Code)
	}
}

func TestStaticHandlerDoesNotListDirectories(t *testing.T) {
	h := StaticHandler()
	for _, path := range []string{"/static/", "/static/css/", "/static/css", "/static/missing.css"} {
		if got := get(h, path, nil).Code; got != http.StatusNotFound {
			t.Errorf("GET %s = %d; want 404", path, got)
		}
	}
}
