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

// Readiness is the process-level readiness flag. It starts false, flips true
// once the listeners are open, and flips false again as shutdown begins.
type Readiness struct {
	ready atomic.Bool
}

func NewReadiness() *Readiness { return &Readiness{} }

func (r *Readiness) Ready()        { r.ready.Store(true) }
func (r *Readiness) NotReady()     { r.ready.Store(false) }
func (r *Readiness) IsReady() bool { return r.ready.Load() }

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
		readiness = NewReadiness()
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

// Readyz is readiness: the process is listening and every declared dependency
// answers. The body is deliberately generic; failures are logged and exported
// as dependency_up metrics, and the status page shows per-dependency detail.
func (h *Handlers) Readyz(w http.ResponseWriter, r *http.Request) {
	if !h.readiness.IsReady() {
		h.notReady(w)
		return
	}
	if report := h.checker.Check(r.Context()); !report.Ready() {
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
	data := pages.StatusData{
		Live:    true,
		Ready:   h.readiness.IsReady(),
		Version: version.SemVer(),
	}
	for _, result := range h.checker.Check(ctx).Results {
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
