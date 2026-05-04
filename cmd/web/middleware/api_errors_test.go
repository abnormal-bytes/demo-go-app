package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
)

func TestAPINotFound(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/missing", nil)

	APINotFound(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusNotFound)
	}
	if rr.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q; want application/json", rr.Header().Get("Content-Type"))
	}

	var response api.ErrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Error.Code != "not_found" {
		t.Errorf("error code = %q; want not_found", response.Error.Code)
	}
}
