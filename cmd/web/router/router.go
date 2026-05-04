package router

import (
	"net/http"
	"time"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/pages"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/referenceapi"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	m "github.com/abnormal-bytes/demo-go-app/cmd/web/middleware"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func MuxRouter(cfg *config.Config) http.Handler {
	return AppMux(cfg)
}

func AppMux(cfg *config.Config) http.Handler {
	mux := http.NewServeMux()

	// = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = =
	// Site Page Handlers
	// = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = =
	pageHandlers := pages.New(cfg)
	referenceHandlers := referenceapi.New()
	mux.HandleFunc("GET /{$}", pageHandlers.Home)
	mux.Handle("POST /api/reference/echo", m.RequireJSONContentType()(http.HandlerFunc(referenceHandlers.Echo)))
	mux.HandleFunc("/api/", m.APINotFound)

	// = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = =
	// Static File Server
	// = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = =
	fs := http.FileServer(http.Dir("./internal/ui/static/"))
	mux.Handle(
		"GET /static/",
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
			http.StripPrefix("/static", fs).ServeHTTP(w, r)
		}),
	)

	return chain(mux,
		m.CommonHeaders(cfg.Env),
		m.LimitRequestBody(1<<20),
		m.RouteTimeout(5*time.Second),
		m.LogRequest(cfg.Logger, cfg),
		m.RequestID(),
		m.RecoverPanic(cfg.Logger),
		m.ObserveHTTP(m.DefaultHTTPMetrics),
		m.TraceRequests(cfg.Web.TraceName),
	)
}

func MetaMux(cfg *config.Config) http.Handler {
	mux := http.NewServeMux()

	// = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = =
	// Meta Handlers
	// = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = = =
	sysHandlers := systems.New(cfg)
	mux.HandleFunc("GET /healthz", sysHandlers.Healthz)
	mux.Handle("GET /readyz", m.RequireBearerToken(cfg.Meta.AuthToken)(http.HandlerFunc(sysHandlers.Readyz)))
	mux.Handle("GET /version", m.RequireBearerToken(cfg.Meta.AuthToken)(http.HandlerFunc(sysHandlers.Version)))
	mux.Handle("GET /metrics", m.RequireBearerToken(cfg.Meta.AuthToken)(promhttp.Handler()))

	return chain(mux,
		m.RecoverPanic(cfg.Logger),
		m.ObserveHTTP(m.DefaultHTTPMetrics),
		m.TraceRequests(cfg.Meta.TraceName),
	)
}

func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for _, mw := range mws {
		h = mw(h)
	}
	return h
}
