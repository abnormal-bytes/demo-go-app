package systems

import (
	"net/http"
	"sync/atomic"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
)

var ready atomic.Bool

type Handlers struct {
	cfg *config.Config
}

func Ready() {
	ready.Store(true)
}

func NotReady() {
	ready.Store(false)
}

func New(cfg *config.Config) *Handlers {
	h := &Handlers{cfg: cfg}
	return h
}

func (h *Handlers) Readyz(w http.ResponseWriter, r *http.Request) {
	if !ready.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeString(w, "not ready")
		return
	}
	if err := h.cfg.PingDB(r.Context()); err != nil {
		h.cfg.Logger.Warn("readiness database check failed", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		writeString(w, "not ready")
		return
	}
	w.WriteHeader(http.StatusOK)
	writeString(w, "ready")
}

func (h *Handlers) Healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	writeString(w, "ok")
}

func (h *Handlers) Version(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Meta.VersionMode == "off" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	if h.cfg.Meta.VersionMode == "full" {
		writeString(w, version.FullVersion())
		return
	}
	writeString(w, "v"+version.SemVer())
}

func writeString(w http.ResponseWriter, value string) {
	if _, err := w.Write([]byte(value)); err != nil {
		return
	}
}
