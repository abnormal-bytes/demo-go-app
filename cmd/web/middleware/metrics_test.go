package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestObserveHTTPRecordsRequestMetrics(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := NewHTTPMetrics(registry)
	handler := ObserveHTTP(metrics)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/widgets/123", nil)
	req.Pattern = "POST /widgets/{id}"

	handler.ServeHTTP(rr, req)

	if got := testutil.ToFloat64(metrics.requestsTotal.WithLabelValues("POST", "POST /widgets/{id}", "201")); got != 1 {
		t.Fatalf("requestsTotal = %f; want 1", got)
	}
	if got := testutil.ToFloat64(metrics.requestsActive); got != 0 {
		t.Fatalf("requestsActive = %f; want 0", got)
	}
	if count := testutil.CollectAndCount(metrics.requestDuration); count == 0 {
		t.Fatal("requestDuration did not collect any metrics")
	}
}

func TestObserveHTTPUsesBoundedRouteLabelWhenPatternMissing(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := NewHTTPMetrics(registry)
	handler := ObserveHTTP(metrics)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/users/very-specific-id", nil)

	handler.ServeHTTP(rr, req)

	if got := testutil.ToFloat64(metrics.requestsTotal.WithLabelValues("GET", "unmatched", "404")); got != 1 {
		t.Fatalf("requestsTotal = %f; want 1", got)
	}
}

func TestRecoverPanicRecordsPanicMetric(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := NewHTTPMetrics(registry)
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	handler := RecoverPanicWithMetrics(logger, metrics)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Pattern = "GET /panic"

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusInternalServerError)
	}
	if got := testutil.ToFloat64(metrics.panicsTotal.WithLabelValues("GET", "GET /panic")); got != 1 {
		t.Fatalf("panicsTotal = %f; want 1", got)
	}
}
