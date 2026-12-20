package systems

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
)

type fakeChecker struct{ report deps.Report }

func (f fakeChecker) Check(context.Context) deps.Report { return f.report }

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func serve(h http.HandlerFunc, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func TestHealthz(t *testing.T) {
	rr := serve(New(Options{}).Healthz, "/healthz")
	if rr.Code != http.StatusOK || rr.Body.String() != "ok" {
		t.Fatalf("got %d %q", rr.Code, rr.Body.String())
	}
}

func TestReadyz(t *testing.T) {
	up := deps.Report{Results: []deps.Result{{Name: "postgres", OK: true}}}
	down := deps.Report{Results: []deps.Result{{Name: "postgres", OK: true}, {Name: "redis", OK: false}}}

	tests := []struct {
		name      string
		ready     bool
		checker   Checker
		wantCode  int
		wantReady string
	}{
		{"process not ready", false, fakeChecker{up}, http.StatusServiceUnavailable, "not ready"},
		{"no dependencies", true, nil, http.StatusOK, "ready"},
		{"all dependencies up", true, fakeChecker{up}, http.StatusOK, "ready"},
		{"one dependency down", true, fakeChecker{down}, http.StatusServiceUnavailable, "not ready"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readiness := NewReadiness()
			if tt.ready {
				readiness.Ready()
			}
			h := New(Options{Logger: testLogger(), Readiness: readiness, Checker: tt.checker})
			rr := serve(h.Readyz, "/readyz")
			if rr.Code != tt.wantCode || rr.Body.String() != tt.wantReady {
				t.Fatalf("got %d %q; want %d %q", rr.Code, rr.Body.String(), tt.wantCode, tt.wantReady)
			}
		})
	}
}

func TestReadyzBodyNeverNamesDependencies(t *testing.T) {
	readiness := NewReadiness()
	readiness.Ready()
	down := deps.Report{Results: []deps.Result{{Name: "postgres", OK: false}}}
	rr := serve(New(Options{Readiness: readiness, Checker: fakeChecker{down}}).Readyz, "/readyz")
	if strings.Contains(rr.Body.String(), "postgres") {
		t.Fatalf("body %q leaks dependency names on an unauthenticated endpoint", rr.Body.String())
	}
}

func TestReadinessFlag(t *testing.T) {
	r := NewReadiness()
	if r.IsReady() {
		t.Fatal("new Readiness is ready; want not ready until listeners open")
	}
	r.Ready()
	if !r.IsReady() {
		t.Fatal("IsReady() = false after Ready()")
	}
	r.NotReady()
	if r.IsReady() {
		t.Fatal("IsReady() = true after NotReady()")
	}
}

func TestVersionModes(t *testing.T) {
	tests := []struct {
		mode     string
		wantCode int
		wantBody string
	}{
		{"redacted", http.StatusOK, "v" + version.SemVer()},
		{"full", http.StatusOK, version.FullVersion()},
		{"off", http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			rr := serve(New(Options{VersionMode: tt.mode}).Version, "/version")
			if rr.Code != tt.wantCode {
				t.Fatalf("got status %d; want %d", rr.Code, tt.wantCode)
			}
			if tt.wantBody != "" && rr.Body.String() != tt.wantBody {
				t.Fatalf("got body %q; want %q", rr.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestStatusPageShowsDependencies(t *testing.T) {
	report := deps.Report{Results: []deps.Result{{Name: "postgres", OK: true}, {Name: "redis", OK: false}}}
	h := New(Options{Readiness: NewReadiness(), Checker: fakeChecker{report}})

	page := serve(h.Status, "/status").Body.String()
	for _, want := range []string{"postgres", "redis", `hx-get="/status/dependencies"`, "/static/js/htmx.min.js"} {
		if !strings.Contains(page, want) {
			t.Errorf("status page missing %q", want)
		}
	}

	table := serve(h.StatusTable, "/status/dependencies").Body.String()
	if strings.Contains(table, "<html") || !strings.Contains(table, "redis") {
		t.Errorf("status table should be a fragment containing redis, got %q", table)
	}
}

func TestStatusPageWithoutDependencies(t *testing.T) {
	page := serve(New(Options{}).Status, "/status").Body.String()
	if !strings.Contains(page, "No dependencies declared") {
		t.Errorf("status page = %q; want the no-dependencies hint", page)
	}
}
