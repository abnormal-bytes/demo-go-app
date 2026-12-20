package middleware

import (
	"net/http"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// TraceRequests creates a server span per request. Spans are named after the
// matched route ("GET /widgets/{id}") and carry http.route, so traces group by
// route rather than by raw path. Probe and scrape endpoints are not traced.
//
// Tracing is a no-op until a tracer provider is installed (see
// observability.SetupTracing and OTEL_TRACES_EXPORTER). ResolveRoute must wrap
// this middleware.
func TraceRequests(serviceName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return otelhttp.NewHandler(tagSpanRoute(next), serviceName,
			otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
				if pattern := routePattern(r); pattern != "" {
					return pattern
				}
				return r.Method + " unmatched"
			}),
			otelhttp.WithFilter(func(r *http.Request) bool {
				switch r.URL.Path {
				case "/healthz", "/readyz", "/metrics":
					return false
				}
				return true
			}),
		)
	}
}

func tagSpanRoute(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pattern := routePattern(r); pattern != "" {
			route := pattern
			if _, path, found := strings.Cut(pattern, " "); found {
				route = path
			}
			trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("http.route", route))
		}
		next.ServeHTTP(w, r)
	})
}
