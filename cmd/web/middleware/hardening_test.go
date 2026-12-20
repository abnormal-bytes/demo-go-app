package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestRequestIDRejectsUnsafeUpstreamValues(t *testing.T) {
	tests := map[string]bool{
		"abc-123_DEF.9":         true,
		strings.Repeat("a", 64): true,
		strings.Repeat("a", 65): false,
		"has space":             false,
		"inject\"quote":         false,
		"new\nline":             false,
		"unicodé":               false,
		"":                      false,
	}
	for id, wantKept := range tests {
		var got string
		handler := RequestID()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = RequestIDFromContext(r.Context())
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header["X-Request-Id"] = []string{id}
		handler.ServeHTTP(httptest.NewRecorder(), req)

		if kept := got == id; kept != wantKept {
			t.Errorf("id %q kept = %v; want %v (got %q)", id, kept, wantKept, got)
		}
		if got == "" {
			t.Errorf("id %q produced an empty request id", id)
		}
	}
}

func TestRecoverPanicRepanicsOnAbortHandler(t *testing.T) {
	handler := RecoverPanic(testLogger())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Fatalf("recovered = %v; want http.ErrAbortHandler to propagate", recovered)
		}
	}()
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

type fakeResolver struct{ pattern string }

func (f fakeResolver) Handler(*http.Request) (http.Handler, string) { return nil, f.pattern }

func TestResolveRouteSurvivesRequestCloning(t *testing.T) {
	var label string
	observer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Simulates http.TimeoutHandler: the inner handler sees a clone.
		http.TimeoutHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), 1e9, "").ServeHTTP(w, r)
		label = routeLabel(r)
	})

	ResolveRoute(fakeResolver{pattern: "GET /widgets/{id}"})(observer).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/widgets/1", nil))
	if label != "GET /widgets/{id}" {
		t.Fatalf("label = %q; want the resolved pattern", label)
	}

	ResolveRoute(fakeResolver{})(observer).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	if label != "unmatched" {
		t.Fatalf("label = %q; want unmatched", label)
	}
}

func TestLogRequestIncludesTraceIDsWhenTraced(t *testing.T) {
	recorder := installRecorder(t)
	_ = recorder

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := TraceRequests("svc")(LogRequest(logger, &config.Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))

	if !strings.Contains(logs.String(), "trace_id=") || !strings.Contains(logs.String(), "span_id=") {
		t.Fatalf("log line %q is missing trace_id/span_id", logs.String())
	}
}

func TestLogRequestOmitsTraceIDsWhenUntraced(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	LogRequest(logger, &config.Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))

	if strings.Contains(logs.String(), "trace_id=") {
		t.Fatalf("log line %q has trace_id without tracing", logs.String())
	}
}

func TestObserveHTTPRecordsResponseSize(t *testing.T) {
	metrics := NewHTTPMetrics(prometheus.NewRegistry())
	handler := ObserveHTTP(metrics)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("12345"))
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Pattern = "GET /"
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if got := testutil.CollectAndCount(metrics.responseSize); got != 1 {
		t.Fatalf("responseSize series = %d; want 1", got)
	}
}
