package router

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/prometheus/client_golang/prometheus"
)

func testDeps(mutate ...func(*Deps)) Deps {
	logger := slog.New(slog.DiscardHandler)
	d := Deps{
		Config: &config.Config{
			Env:       config.EnvironmentDevelopment,
			UIEnabled: true,
			Web:       config.ServerConfig{TraceName: "test-app"},
			Meta: config.MetaServerConfig{
				ServerConfig: config.ServerConfig{TraceName: "test-meta"},
				VersionMode:  "redacted",
			},
		},
		Logger:       logger,
		Readiness:    systems.NewReadiness(false),
		Dependencies: deps.NewRegistry(logger),
	}
	for _, fn := range mutate {
		fn(&d)
	}
	return d
}

func get(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestManagementRoutesOnlyOnMetaMux(t *testing.T) {
	d := testDeps()
	metaMux, appMux := MetaMux(d), AppMux(d)

	for path, want := range map[string]int{
		"/healthz": http.StatusOK,
		"/readyz":  http.StatusServiceUnavailable, // process readiness not flipped yet
		"/version": http.StatusOK,
		"/metrics": http.StatusOK,
	} {
		t.Run(path, func(t *testing.T) {
			if got := get(metaMux, path).Code; got != want {
				t.Fatalf("meta mux status = %d; want %d", got, want)
			}
			if got := get(appMux, path).Code; got != http.StatusNotFound {
				t.Fatalf("app mux status = %d; want %d", got, http.StatusNotFound)
			}
		})
	}
}

func TestReadyzStartupGateThenOutageKeepsPodInRotation(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	flaky := deps.NewFunc("redis", func(context.Context) error {
		if down.Load() {
			return io.ErrUnexpectedEOF
		}
		return nil
	}, nil)
	d := testDeps(func(d *Deps) { d.Dependencies = deps.NewRegistry(d.Logger, flaky) })
	d.Readiness.Ready()
	mux := MetaMux(d)

	if got := get(mux, "/readyz").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("readyz before the dependency gate passed = %d; want 503", got)
	}

	// The startup gate (cmd/web awaitDependencies) records the first success.
	down.Store(false)
	d.Readiness.DependenciesReady()
	if got := get(mux, "/readyz").Code; got != http.StatusOK {
		t.Fatalf("readyz after the gate = %d; want 200", got)
	}

	// An outage of a shared backend must not take every pod out of rotation.
	down.Store(true)
	if got := get(mux, "/readyz").Code; got != http.StatusOK {
		t.Fatalf("readyz during a later dependency outage = %d; want 200", got)
	}
}

func TestReadyzContinuousModeFollowsDependencies(t *testing.T) {
	var down atomic.Bool
	flaky := deps.NewFunc("redis", func(context.Context) error {
		if down.Load() {
			return io.ErrUnexpectedEOF
		}
		return nil
	}, nil)
	d := testDeps(func(d *Deps) {
		d.Readiness = systems.NewReadiness(true)
		d.Dependencies = deps.NewRegistry(d.Logger, flaky)
	})
	d.Readiness.Ready()
	mux := MetaMux(d)

	if got := get(mux, "/readyz").Code; got != http.StatusOK {
		t.Fatalf("continuous readyz with a healthy dependency = %d; want 200", got)
	}
	down.Store(true)
	time.Sleep(1100 * time.Millisecond) // registry caches results for 1s
	if got := get(mux, "/readyz").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("continuous readyz with a failing dependency = %d; want 503", got)
	}
}

func TestManagementAuth(t *testing.T) {
	d := testDeps(func(d *Deps) {
		d.Config.Meta.AuthToken = "secret-token-1234"
		d.Config.Meta.UIEnabled = true
	})
	d.Readiness.Ready()
	d.Readiness.DependenciesReady()
	metaMux := MetaMux(d)

	tests := []struct {
		name   string
		path   string
		header string
		want   int
	}{
		{"healthz stays open", "/healthz", "", http.StatusOK},
		{"readyz stays open for probes", "/readyz", "", http.StatusOK},
		{"version requires auth", "/version", "", http.StatusUnauthorized},
		{"metrics requires auth", "/metrics", "", http.StatusUnauthorized},
		{"status requires auth", "/status", "", http.StatusUnauthorized},
		{"wrong token", "/metrics", "Bearer nope", http.StatusUnauthorized},
		{"authorized version", "/version", "Bearer secret-token-1234", http.StatusOK},
		{"authorized metrics", "/metrics", "Bearer secret-token-1234", http.StatusOK},
		{"authorized status", "/status", "Bearer secret-token-1234", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := get(metaMux, tt.path, "Authorization", tt.header).Code; got != tt.want {
				t.Fatalf("status = %d; want %d", got, tt.want)
			}
		})
	}
}

func TestMetaUIToggle(t *testing.T) {
	on := testDeps(func(d *Deps) { d.Config.Meta.UIEnabled = true })
	off := testDeps()

	if got := get(MetaMux(on), "/status").Code; got != http.StatusOK {
		t.Errorf("/status with META_UI = %d; want 200", got)
	}
	if got := get(MetaMux(on), "/static/js/htmx.min.js").Code; got != http.StatusOK {
		t.Errorf("/static htmx with META_UI = %d; want 200", got)
	}
	for _, path := range []string{"/status", "/status/dependencies", "/static/js/htmx.min.js"} {
		if got := get(MetaMux(off), path).Code; got != http.StatusNotFound {
			t.Errorf("%s without META_UI = %d; want 404", path, got)
		}
	}
}

func TestAppUIToggle(t *testing.T) {
	on := AppMux(testDeps())
	off := AppMux(testDeps(func(d *Deps) { d.Config.UIEnabled = false }))

	for _, path := range []string{"/", "/ui/greeting?name=Ada", "/static/css/app.css"} {
		if got := get(on, path).Code; got != http.StatusOK {
			t.Errorf("%s with UI = %d; want 200", path, got)
		}
		if got := get(off, path).Code; got != http.StatusNotFound {
			t.Errorf("%s without UI = %d; want 404", path, got)
		}
	}

	// The API stays available either way.
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	off.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("echo without UI = %d; want 200", rr.Code)
	}
}

func TestGreetingFragmentEscapesInput(t *testing.T) {
	rr := get(AppMux(testDeps()), "/ui/greeting?name=%3Cscript%3Ealert(1)%3C/script%3E")
	body := rr.Body.String()
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("greeting body = %q; want escaped output", body)
	}
	if strings.Contains(body, "<html") {
		t.Fatalf("greeting should be a fragment, got %q", body)
	}
}

func TestStaticDoesNotListDirectories(t *testing.T) {
	appMux := AppMux(testDeps())
	for _, path := range []string{"/static/", "/static/js/", "/static/css"} {
		if got := get(appMux, path).Code; got == http.StatusOK {
			t.Errorf("%s = 200; directory listings must be disabled", path)
		}
	}
	rr := get(appMux, "/static/js/htmx.min.js")
	if rr.Code != http.StatusOK {
		t.Fatalf("htmx status = %d; want 200", rr.Code)
	}
	if cc := rr.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
		t.Errorf("Cache-Control = %q; assets are not content-hashed so must not be immutable", cc)
	}
}

func TestSecurityHeadersOnAllResponses(t *testing.T) {
	d := testDeps()
	for name, rr := range map[string]*httptest.ResponseRecorder{
		"app page":      get(AppMux(d), "/"),
		"app not found": get(AppMux(d), "/nope"),
		"api not found": get(AppMux(d), "/api/nope"),
		"meta":          get(MetaMux(d), "/healthz"),
	} {
		if rr.Header().Get("Content-Security-Policy") == "" || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: security headers missing: %v", name, rr.Header())
		}
	}
}

func TestAppRoutesAreNotMountedOnMetaMux(t *testing.T) {
	d := testDeps()
	if got := get(AppMux(d), "/").Code; got != http.StatusOK {
		t.Fatalf("app mux status = %d; want 200", got)
	}
	if got := get(MetaMux(d), "/").Code; got != http.StatusNotFound {
		t.Fatalf("meta mux status = %d; want 404", got)
	}
}

func TestReferenceAPIEndpoint(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	AppMux(testDeps()).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", rr.Code)
	}
}

// TestMetricsUseMatchedRoutePattern guards against middleware that wraps the
// mux hiding r.Pattern: http.TimeoutHandler clones the request, so without
// ResolveRoute every app route was recorded as "unmatched".
func TestMetricsUseMatchedRoutePattern(t *testing.T) {
	app := AppMux(testDeps())
	get(app, "/")
	get(app, "/definitely/not/a/route")

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	routes := map[string]bool{}
	for _, family := range families {
		if family.GetName() != "http_requests_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "route" {
					routes[label.GetValue()] = true
				}
			}
		}
	}
	if !routes["GET /{$}"] {
		t.Errorf("routes recorded = %v; want the matched pattern %q", routes, "GET /{$}")
	}
	if !routes["unmatched"] {
		t.Errorf("routes recorded = %v; want unknown paths bucketed as unmatched", routes)
	}
}

func TestMetaPlaneTrafficIsNotCountedInAppRequestMetrics(t *testing.T) {
	d := testDeps()
	meta := MetaMux(d)
	for range 3 {
		get(meta, "/healthz")
	}

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	for _, family := range families {
		if family.GetName() != "http_requests_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "route" && strings.Contains(label.GetValue(), "healthz") {
					t.Fatalf("meta route %q is recorded in http_requests_total", label.GetValue())
				}
			}
		}
	}
}

func TestChainFirstMiddlewareIsOutermost(t *testing.T) {
	var order []string
	mark := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	h := chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { order = append(order, "handler") }),
		mark("first"), mark("second"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if got := strings.Join(order, ","); got != "first,second,handler" {
		t.Fatalf("order = %q; want first,second,handler", got)
	}
}

func TestPanickingRouteStillGetsHeadersAndALogLine(t *testing.T) {
	var logs bytes.Buffer
	d := testDeps(func(d *Deps) { d.Logger = slog.New(slog.NewTextHandler(&logs, nil)) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	rr := get(appChain(d, mux), "/boom")

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; want 500", rr.Code)
	}
	if rr.Header().Get("Content-Security-Policy") == "" || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("500 response is missing security headers: %v", rr.Header())
	}
	if !strings.Contains(logs.String(), "panic recovered") || !strings.Contains(logs.String(), "stack=") {
		t.Errorf("logs = %q; want a panic line with a stack trace", logs.String())
	}
	if !strings.Contains(logs.String(), "request completed") || !strings.Contains(logs.String(), "status=500") {
		t.Errorf("logs = %q; want a request log line with status 500", logs.String())
	}
}

func TestAppMuxAppliesConfiguredRequestLimits(t *testing.T) {
	d := testDeps(func(d *Deps) {
		d.Config.RequestTimeout = 0
		d.Config.MaxRequestBodyBytes = 16
	})
	body := `{"message":"` + strings.Repeat("x", 64) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	AppMux(d).ServeHTTP(rr, req)

	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d; want %d for a body over MaxRequestBodyBytes", rr.Code, http.StatusRequestEntityTooLarge)
	}
}
