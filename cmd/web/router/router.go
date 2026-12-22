// Package router assembles the app and meta muxes and their middleware chains.
package router

import (
	"log/slog"
	"net/http"

	// >>> postgres
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/counters"
	// <<< postgres
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/identity"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/pages"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/referenceapi"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	m "github.com/abnormal-bytes/demo-go-app/cmd/web/middleware"
	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/deps"
	"github.com/abnormal-bytes/demo-go-app/internal/ui"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Deps is what the muxes need from the composition root (cmd/web/main.go).
// Config is read-only data; everything else is a live resource built in main.
// Handler packages receive only the pieces they use, never this whole struct.
type Deps struct {
	Config       *config.Config
	Logger       *slog.Logger
	Readiness    *systems.Readiness
	Dependencies *deps.Registry

	// Optional pieces, nil when not enabled. Routes that need one are only mounted when it is set.
	Auth        *auth.Verifier   // OIDC_ISSUER
	RateLimiter *api.RateLimiter // RATE_LIMIT_REQUESTS > 0
	// >>> postgres
	Counters *counters.Handlers // DEPENDENCIES includes postgres
	// <<< postgres
}

// AppMux serves the public application.
func AppMux(d Deps) http.Handler {
	cfg := d.Config
	mux := http.NewServeMux()

	// Routes. Add service handlers here. API routes go through `limited` (the
	// optional per-client rate limit). Routes that need a signed-in caller also go
	// through `authenticated`, applied per route so pages and probes stay open
	// even while the identity provider is unreachable.
	limited := m.RateLimit(d.RateLimiter, cfg.RateLimit.Window, m.ClientIPPolicy{TrustedProxies: cfg.TrustedProxyCIDRs})

	referenceHandlers := referenceapi.New()
	mux.Handle("POST /api/reference/echo", limited(m.RequireJSONContentType()(http.HandlerFunc(referenceHandlers.Echo))))

	// >>> postgres
	if d.Counters != nil {
		mux.Handle("GET /api/reference/counters/{name}", limited(http.HandlerFunc(d.Counters.Get)))
		mux.Handle("POST /api/reference/counters/{name}/increment", limited(http.HandlerFunc(d.Counters.Increment)))
	}
	// <<< postgres

	if d.Auth != nil {
		authenticated := d.Auth.Middleware()
		mux.Handle("GET /api/reference/me", limited(authenticated(http.HandlerFunc(identity.Me))))
	}
	mux.HandleFunc("/api/", m.APINotFound)

	// Optional htmx/templ UI. Remove this block, or set UI_ENABLED=false, for an
	// API-only service.
	if cfg.UIEnabled {
		pageHandlers := pages.New()
		mux.HandleFunc("GET /{$}", pageHandlers.Home)
		mux.HandleFunc("GET /ui/greeting", pageHandlers.Greeting)
		mux.Handle("GET /static/", ui.StaticHandler())
	}

	return appChain(d, mux)
}

// appChain is split out so tests can run the real middleware order around
// routes that AppMux does not define (for example one that panics).
//
// The order matters; first listed is outermost:
//   - ResolveRoute must be first: the mux only sets r.Pattern on the request it
//     dispatches, and a middleware below that clones the request would hide the
//     route from metrics and logs.
//   - TraceRequests and ObserveHTTP then see every request, including panics and
//     timeouts. RequestID comes next so everything below can log it.
//   - LogRequest wraps recovery, so a panicking request still gets a log line
//     with status 500.
//   - CommonHeaders sits outside recovery and the timeout, so 500s and timeouts
//     carry the security headers.
//   - RecoverPanic sits outside the timeout so it catches handler panics that
//     http.TimeoutHandler re-raises.
//   - RouteTimeout, LimitRequestBody and CrossOriginProtection are closest to the
//     handler. RouteTimeout wraps http.TimeoutHandler, which cannot stream, flush
//     or hijack: a service with SSE or websockets sets REQUEST_TIMEOUT=0s and
//     enforces its own deadlines.
func appChain(d Deps, mux *http.ServeMux) http.Handler {
	cfg := d.Config
	return chain(mux,
		m.ResolveRoute(mux),
		m.TraceRequests(cfg.Web.TraceName),
		m.ObserveHTTP(m.DefaultHTTPMetrics),
		m.RequestID(),
		m.LogRequest(d.Logger, cfg),
		m.CommonHeaders(cfg.Env),
		m.RecoverPanic(d.Logger),
		m.RouteTimeout(cfg.RequestTimeout),
		m.LimitRequestBody(cfg.MaxRequestBodyBytes),
		m.CrossOriginProtection(d.Logger, cfg.TrustedOrigins),
	)
}

// MetaMux serves the management plane: probes, metrics, version and the
// optional status page. Readiness and liveness are open by design (they reveal
// only up/down); everything else requires META_AUTH_TOKEN when it is set.
func MetaMux(d Deps) http.Handler {
	cfg := d.Config
	mux := http.NewServeMux()

	sys := systems.New(systems.Options{
		Logger:      d.Logger,
		Readiness:   d.Readiness,
		Checker:     d.Dependencies,
		VersionMode: cfg.Meta.VersionMode,
	})
	protected := m.RequireBearerToken(cfg.Meta.AuthToken)

	mux.HandleFunc("GET /healthz", sys.Healthz)
	mux.HandleFunc("GET /readyz", sys.Readyz)
	mux.Handle("GET /version", protected(http.HandlerFunc(sys.Version)))
	mux.Handle("GET /metrics", protected(promhttp.Handler()))

	if cfg.Meta.UIEnabled {
		mux.Handle("GET /status", protected(http.HandlerFunc(sys.Status)))
		mux.Handle("GET /status/dependencies", protected(http.HandlerFunc(sys.StatusTable)))
		mux.Handle("GET /static/", ui.StaticHandler())
	}

	// Request metrics are deliberately not recorded here: probe and scrape
	// traffic would dominate http_requests_total for the real app.
	return chain(mux,
		m.ResolveRoute(mux),
		m.TraceRequests(cfg.Meta.TraceName),
		m.CommonHeaders(cfg.Env),
		m.RecoverPanic(d.Logger),
	)
}

// chain wraps h so that the first middleware listed is the outermost, i.e. the
// order reads top to bottom in the order a request passes through them.
func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
