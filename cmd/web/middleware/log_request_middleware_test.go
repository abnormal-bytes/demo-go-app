package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

func TestRequestIDUsesUpstreamHeader(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := RequestIDFromContext(r.Context()); got != "upstream-id" {
			t.Fatalf("request id = %q; want %q", got, "upstream-id")
		}
		w.WriteHeader(http.StatusNoContent)
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(requestIDHeader, "upstream-id")

	RequestID()(next).ServeHTTP(rr, req)

	if rr.Header().Get(requestIDHeader) != "upstream-id" {
		t.Fatalf("response request id = %q; want %q", rr.Header().Get(requestIDHeader), "upstream-id")
	}
}

func TestRequestIDGeneratesHeaderWhenMissing(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if RequestIDFromContext(r.Context()) == "" {
			t.Fatal("request id missing from context")
		}
		w.WriteHeader(http.StatusNoContent)
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	RequestID()(next).ServeHTTP(rr, req)

	if rr.Header().Get(requestIDHeader) == "" {
		t.Fatal("response request id is empty")
	}
}

func TestLogRequestOmitsQueryStringAndIncludesStructuredFields(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	cfg := &config.Config{Env: config.EnvironmentProduction}

	handler := RequestID()(LogRequest(logger, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("hello"))
	})))

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/example?token=secret", nil)

	handler.ServeHTTP(rr, req)

	logOutput := logBuffer.String()
	if strings.Contains(logOutput, "token=secret") {
		t.Fatal("log output contains query string")
	}
	for _, want := range []string{"request completed", "method=GET", "path=/api/example", "status=201", "bytes=5", "request_id="} {
		if !strings.Contains(logOutput, want) {
			t.Fatalf("log output %q does not contain %q", logOutput, want)
		}
	}
}

func TestLogRequestRedactsDebugDetailsByDefault(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	cfg := &config.Config{
		Env:   config.EnvironmentProduction,
		Debug: true,
	}

	handler := RequestID()(LogRequest(logger, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/example?token=secret&page=2", nil)
	req.Header.Set("Authorization", "Bearer top-secret")
	req.Header.Set("User-Agent", "curl/8.0")

	handler.ServeHTTP(rr, req)

	logOutput := logBuffer.String()
	for _, forbidden := range []string{"token=secret", "top-secret"} {
		if strings.Contains(logOutput, forbidden) {
			t.Fatalf("log output contains sensitive value %q: %q", forbidden, logOutput)
		}
	}
	for _, want := range []string{"query_params=", "token:" + redactedValue, "page:2", "headers=", "Authorization:" + redactedValue, "User-Agent:curl/8.0"} {
		if !strings.Contains(logOutput, want) {
			t.Fatalf("log output %q does not contain %q", logOutput, want)
		}
	}
}

func TestLogRequestAllowsSensitiveDebugDetailsInDevelopment(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	cfg := &config.Config{
		Env:   config.EnvironmentDevelopment,
		Debug: true,
	}

	handler := RequestID()(LogRequest(logger, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/example?token=secret", nil)
	req.Header.Set("Authorization", "Bearer top-secret")

	handler.ServeHTTP(rr, req)

	logOutput := logBuffer.String()
	for _, want := range []string{"query_params=", "token:secret", "headers=", "Authorization:Bearer top-secret"} {
		if !strings.Contains(logOutput, want) {
			t.Fatalf("log output %q does not contain %q", logOutput, want)
		}
	}
}
