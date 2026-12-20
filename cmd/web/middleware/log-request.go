package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"go.opentelemetry.io/otel/trace"
)

var noisyPrefixes = []string{
	"/static/",
	"/.well-known/",
}

type requestIDContextKey struct{}

func shouldLogRequest(path string) bool {
	for _, p := range noisyPrefixes {
		if strings.HasPrefix(path, p) {
			return false
		}
	}
	return true
}

func RequestIDFromContext(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDContextKey{}).(string)
	return requestID
}

func LogRequest(logger *slog.Logger, cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tracker := newResponseTracker(w)
			startedAt := time.Now()
			redactor := Redactor{Disable: cfg.SensitiveDebugLoggingEnabled()}
			clientIP := ClientIPPolicy{TrustedProxies: cfg.TrustedProxyCIDRs}.ClientIP(r)

			var (
				ip     = clientIP
				proto  = r.Proto
				method = r.Method
				path   = r.URL.Path
			)

			next.ServeHTTP(tracker, r)

			if shouldLogRequest(r.URL.Path) {
				pattern := routeLabel(r)
				requestID := RequestIDFromContext(r.Context())
				attrs := []any{
					"remote_addr", ip,
					"proto", proto,
					"method", method,
					"path", path,
					"pattern", pattern,
					"status", tracker.status,
					"bytes", tracker.bytes,
					"latency_ms", float64(time.Since(startedAt).Microseconds()) / 1000,
					"request_id", requestID,
				}
				if spanCtx := trace.SpanContextFromContext(r.Context()); spanCtx.IsValid() {
					attrs = append(attrs, "trace_id", spanCtx.TraceID().String(), "span_id", spanCtx.SpanID().String())
				}
				if cfg.Debug {
					attrs = append(attrs,
						"query_params", redactor.Query(r.URL.Query()),
						"headers", redactor.Headers(r.Header),
					)
				}
				logger.Info("request completed", attrs...)
			}
		})
	}
}
