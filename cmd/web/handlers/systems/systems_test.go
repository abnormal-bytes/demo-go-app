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
		name       string
		continuous bool
		serving    bool
		gatePassed bool
		checker    Checker
		wantCode   int
	}{
		// startup mode: the probe never consults the dependencies itself.
		{"startup: not serving", false, false, true, fakeChecker{up}, http.StatusServiceUnavailable},
		{"startup: gate not passed yet", false, true, false, fakeChecker{up}, http.StatusServiceUnavailable},
		{"startup: gate passed", false, true, true, fakeChecker{up}, http.StatusOK},
		{"startup: dependency down AFTER the gate stays ready", false, true, true, fakeChecker{down}, http.StatusOK},
		{"startup: no dependencies", false, true, true, nil, http.StatusOK},
		// continuous mode: every probe checks.
		{"continuous: not serving", true, false, false, fakeChecker{up}, http.StatusServiceUnavailable},
		{"continuous: all up", true, true, false, fakeChecker{up}, http.StatusOK},
		{"continuous: one down", true, true, false, fakeChecker{down}, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readiness := NewReadiness(tt.continuous)
			if tt.serving {
				readiness.Ready()
			}
			if tt.gatePassed {
				readiness.DependenciesReady()
			}
			h := New(Options{Logger: testLogger(), Readiness: readiness, Checker: tt.checker})
			rr := serve(h.Readyz, "/readyz")
			want := "ready"
			if tt.wantCode != http.StatusOK {
				want = "not ready"
			}
			if rr.Code != tt.wantCode || rr.Body.String() != want {
				t.Fatalf("got %d %q; want %d %q", rr.Code, rr.Body.String(), tt.wantCode, want)
			}
		})
	}
}

func TestReadyzBodyNeverNamesDependencies(t *testing.T) {
	readiness := NewReadiness(true)
	readiness.Ready()
	down := deps.Report{Results: []deps.Result{{Name: "postgres", OK: false}}}
	rr := serve(New(Options{Readiness: readiness, Checker: fakeChecker{down}}).Readyz, "/readyz")
	if strings.Contains(rr.Body.String(), "postgres") {
		t.Fatalf("body %q leaks dependency names on an unauthenticated endpoint", rr.Body.String())
	}
}

func TestReadinessFlag(t *testing.T) {
	r := NewReadiness(false)
	if r.IsReady() {
		t.Fatal("new Readiness is ready; want not ready until listeners open")
	}
	r.Ready()
	if r.IsReady() {
		t.Fatal("IsReady() = true before the dependency gate passed")
	}
	r.DependenciesReady()
	if !r.IsReady() {
		t.Fatal("IsReady() = false after serving and gate passed")
	}
	r.NotReady()
	if r.IsReady() {
		t.Fatal("IsReady() = true after NotReady() (draining must always win)")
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
	h := New(Options{Readiness: NewReadiness(false), Checker: fakeChecker{report}})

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

func TestStatusPageShowsDegradedWhileStillReady(t *testing.T) {
	readiness := NewReadiness(false)
	readiness.Ready()
	readiness.DependenciesReady()
	down := deps.Report{Results: []deps.Result{{Name: "postgres", OK: false}}}

	rr := serve(New(Options{Readiness: readiness, Checker: fakeChecker{down}}).Status, "/status")
	body := rr.Body.String()
	for _, want := range []string{"degraded", "postgres", "down", "startup only"} {
		if !strings.Contains(body, want) {
			t.Fatalf("status page missing %q:\n%s", want, body)
		}
	}
}
