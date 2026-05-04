package referenceapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEchoSuccess(t *testing.T) {
	handler := New()
	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hello"}`))
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.Echo(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusOK)
	}

	var body struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Message != "hello" {
		t.Fatalf("message = %q; want %q", body.Message, "hello")
	}
}

func TestEchoRejectsUnknownFields(t *testing.T) {
	handler := New()
	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hello","extra":"nope"}`))
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.Echo(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusBadRequest)
	}
	if !strings.Contains(rr.Body.String(), `"code":"unknown_field"`) {
		t.Fatalf("body = %s; want unknown_field", rr.Body.String())
	}
}

func TestEchoValidatesMessage(t *testing.T) {
	handler := New()
	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":""}`))
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.Echo(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusBadRequest)
	}
	if !strings.Contains(rr.Body.String(), `"code":"validation_error"`) {
		t.Fatalf("body = %s; want validation_error", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"message":"is required"`) {
		t.Fatalf("body = %s; want field validation message", rr.Body.String())
	}
}

func TestEchoRejectsOversizedBodies(t *testing.T) {
	handler := New()
	body := bytes.NewBufferString(`{"message":"`)
	body.WriteString(strings.Repeat("a", 1<<20))
	body.WriteString(`"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", body)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	http.MaxBytesHandler(http.HandlerFunc(handler.Echo), 1<<20).ServeHTTP(rr, req)

	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusRequestEntityTooLarge)
	}
	if !strings.Contains(rr.Body.String(), `"code":"request_too_large"`) {
		t.Fatalf("body = %s; want request_too_large", rr.Body.String())
	}
}
