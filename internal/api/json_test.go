package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testPayload struct {
	Name string `json:"name"`
}

func TestRequireJSONContentType(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(`{"name":"demo"}`))
	req.Header.Set("Content-Type", "application/json")
	if err := RequireJSONContentType(req); err != nil {
		t.Fatalf("RequireJSONContentType() error = %v", err)
	}
}

func TestRequireJSONContentTypeRejectsNonJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(`name=demo`))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := RequireJSONContentType(req); err != ErrUnsupportedMediaType {
		t.Fatalf("RequireJSONContentType() error = %v; want %v", err, ErrUnsupportedMediaType)
	}
}

func TestDecodeJSONRejectsUnknownFields(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(`{"name":"demo","extra":"nope"}`))
	var payload testPayload

	err := DecodeJSON(req, &payload)
	if err == nil || !strings.Contains(err.Error(), "unknown json field") {
		t.Fatalf("DecodeJSON() error = %v; want unknown field", err)
	}
}

func TestDecodeJSONRejectsMalformedBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(`{"name":`))
	var payload testPayload

	if err := DecodeJSON(req, &payload); err != ErrMalformedJSON {
		t.Fatalf("DecodeJSON() error = %v; want %v", err, ErrMalformedJSON)
	}
}

func TestDecodeJSONRejectsExtraDocuments(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(`{"name":"demo"}{"name":"second"}`))
	var payload testPayload

	if err := DecodeJSON(req, &payload); err != ErrMalformedJSON {
		t.Fatalf("DecodeJSON() error = %v; want %v", err, ErrMalformedJSON)
	}
}

func TestDecodeJSONRejectsOversizedBody(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(`{"name":"demo"}`))
	req.Body = http.MaxBytesReader(rr, req.Body, 5)
	var payload testPayload

	if err := DecodeJSON(req, &payload); err != ErrBodyTooLarge {
		t.Fatalf("DecodeJSON() error = %v; want %v", err, ErrBodyTooLarge)
	}
}

func TestValidationErrorNormalizesFields(t *testing.T) {
	errs := FieldErrors{}
	RequirePresent("name", "", errs)
	err := Validate(errs)
	detail := ValidationError(err)
	if detail.Code != "validation_error" {
		t.Fatalf("Code = %q; want validation_error", detail.Code)
	}
	if detail.Fields["name"] != "is required" {
		t.Fatalf("Fields[name] = %q; want %q", detail.Fields["name"], "is required")
	}
}

func TestWriteDetailedError(t *testing.T) {
	rr := httptest.NewRecorder()
	WriteDetailedError(rr, http.StatusBadRequest, ErrorDetail{
		Code:    "validation_error",
		Message: "Request validation failed",
		Fields: map[string]string{
			"name": "is required",
		},
	})

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusBadRequest)
	}
	var resp ErrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Error.Fields["name"] != "is required" {
		t.Fatalf("field error = %q; want %q", resp.Error.Fields["name"], "is required")
	}
}

func FuzzDecodeJSON(f *testing.F) {
	f.Add(`{"name":"demo"}`)
	f.Add(`{"name":`)
	f.Add(`{"name":"a"}{"name":"b"}`)
	f.Add(`{"extra":1}`)
	f.Add(``)
	f.Fuzz(func(t *testing.T, body string) {
		req := httptest.NewRequest(http.MethodPost, "/api/widgets", strings.NewReader(body))
		var payload testPayload
		// Whatever the input, the result is nil or one of the package's errors.
		if err := DecodeJSON(req, &payload); err != nil {
			detail := DecodeError(err)
			if detail.Code == "" || detail.Message == "" {
				t.Fatalf("DecodeError(%v) = %+v; want a code and message", err, detail)
			}
		}
	})
}
