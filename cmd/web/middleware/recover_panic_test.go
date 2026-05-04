package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecoverPanicBeforeResponse(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	RecoverPanic(testLogger())(next).ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusInternalServerError)
	}
	if rr.Header().Get("Connection") != "close" {
		t.Errorf("Connection = %q; want close", rr.Header().Get("Connection"))
	}
}

func TestRecoverPanicAfterPartialResponse(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		if _, err := w.Write([]byte("partial")); err != nil {
			t.Fatalf("write partial response: %v", err)
		}
		panic("boom")
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	RecoverPanic(testLogger())(next).ServeHTTP(rr, req)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusAccepted)
	}
	if rr.Body.String() != "partial" {
		t.Fatalf("body = %q; want partial", rr.Body.String())
	}
	if rr.Header().Get("Connection") != "close" {
		t.Errorf("Connection = %q; want close", rr.Header().Get("Connection"))
	}
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
}
