// Package systems serves the management plane: liveness, readiness, version and
// the optional status page.
package systems

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/a-h/templ"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/ui/layouts"
	"github.com/abnormal-bytes/demo-go-app/internal/ui/pages"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
)

// Readiness is what decides whether this pod should receive traffic.
//
// Two things must hold: the process is serving (listeners open, not draining),
// and the declared dependencies have been reachable. In the default "startup"
// mode that second condition is checked once, before the first request is sent
// to the pod, and never again: a later outage of a shared backend must not pull
// every pod out of rotation at once (see the README, "Dependencies and readiness"). In "continuous"
// mode /readyz re-checks the dependencies on every probe instead.
type Readiness struct {
	serving    atomic.Bool
	depsReady  atomic.Bool
	continuous bool
}

// NewReadiness returns a Readiness that is not ready until the process is
// serving and the dependencies have passed. Pass continuous=true for the
// per-probe dependency checks.
func NewReadiness(continuous bool) *Readiness { return &Readiness{continuous: continuous} }

func (r *Readiness) Ready()    { r.serving.Store(true) }
func (r *Readiness) NotReady() { r.serving.Store(false) }

// DependenciesReady records that the dependencies have passed their first check.
func (r *Readiness) DependenciesReady() { r.depsReady.Store(true) }

// Continuous reports whether /readyz re-checks dependencies on every probe.
func (r *Readiness) Continuous() bool { return r.continuous }

// IsReady is the state /readyz reports, apart from the live dependency check
// that continuous mode adds. app_ready exports it.
func (r *Readiness) IsReady() bool {
	return r.serving.Load() && (r.continuous || r.depsReady.Load())
}

// Checker reports dependency health. *deps.Registry satisfies it.
type Checker interface {
	Check(ctx context.Context) deps.Report
}

type Options struct {
	Logger      *slog.Logger
	Readiness   *Readiness
	Checker     Checker
	VersionMode string
}

type Handlers struct {
	logger      *slog.Logger
	readiness   *Readiness
	checker     Checker
	versionMode string
}

func New(opts Options) *Handlers {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	readiness := opts.Readiness
	if readiness == nil {
		readiness = NewReadiness(false)
	}
	checker := opts.Checker
	if checker == nil {
		checker = deps.NewRegistry(logger)
	}
	return &Handlers{
		logger:      logger,
		readiness:   readiness,
		checker:     checker,
		versionMode: opts.VersionMode,
	}
}

// Healthz is liveness: the process is up and serving.
func (h *Handlers) Healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	writeString(w, "ok")
}

// Readyz is readiness: should this pod receive traffic. It is 200 once the
// process is serving and the dependencies have passed their startup check; in
// continuous mode it also re-checks them on every probe. The body is
// deliberately generic: dependency health is exported as dependency_up and shown
// on the status page, which keeps working while the pod stays in rotation.
func (h *Handlers) Readyz(w http.ResponseWriter, r *http.Request) {
	if !h.readiness.IsReady() {
		h.notReady(w)
		return
	}
	if h.readiness.Continuous() && !h.checker.Check(r.Context()).Ready() {
		h.notReady(w)
		return
	}
	w.WriteHeader(http.StatusOK)
	writeString(w, "ready")
}

func (h *Handlers) notReady(w http.ResponseWriter) {
	w.WriteHeader(http.StatusServiceUnavailable)
	writeString(w, "not ready")
}

func (h *Handlers) Version(w http.ResponseWriter, r *http.Request) {
	if h.versionMode == "off" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	if h.versionMode == "full" {
		writeString(w, version.FullVersion())
		return
	}
	writeString(w, "v"+version.SemVer())
}

// Status renders the management status page (META_UI=true).
func (h *Handlers) Status(w http.ResponseWriter, r *http.Request) {
	page := layouts.Base("Status", pages.StatusPage(h.statusData(r.Context())))
	templ.Handler(page).ServeHTTP(w, r)
}

// StatusTable renders just the dependency table; htmx polls it.
func (h *Handlers) StatusTable(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.DependencyTable(h.statusData(r.Context()).Dependencies)).ServeHTTP(w, r)
}

func (h *Handlers) statusData(ctx context.Context) pages.StatusData {
	report := h.checker.Check(ctx)
	data := pages.StatusData{
		Live:       true,
		Ready:      h.readiness.IsReady() && (!h.readiness.Continuous() || report.Ready()),
		Degraded:   h.readiness.IsReady() && !report.Ready(),
		Continuous: h.readiness.Continuous(),
		Version:    version.SemVer(),
	}
	for _, result := range report.Results {
		data.Dependencies = append(data.Dependencies, pages.DependencyRow{
			Name:    result.Name,
			OK:      result.OK,
			Latency: result.Latency.Round(time.Millisecond).String(),
		})
	}
	return data
}

func writeString(w http.ResponseWriter, value string) {
	if _, err := w.Write([]byte(value)); err != nil {
		return
	}
}
