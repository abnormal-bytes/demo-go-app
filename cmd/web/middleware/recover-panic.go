package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
)

func RecoverPanic(logger *slog.Logger) func(http.Handler) http.Handler {
	return RecoverPanicWithMetrics(logger, DefaultHTTPMetrics)
}

func RecoverPanicWithMetrics(logger *slog.Logger, metrics *HTTPMetrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := newResponseTracker(w)
			defer func() { //nolint:contextcheck // false positive: the request (and its context) is used throughout
				recovered := recover()
				if recovered == nil {
					return
				}
				// net/http uses this sentinel to abort a response on purpose.
				if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(recovered)
				}
				recorder.Header().Set("Connection", "close")
				metrics.ObservePanic(r)
				logger.ErrorContext(r.Context(), "panic recovered",
					"error", recovered,
					"request_id", RequestIDFromContext(r.Context()),
					"stack", string(debug.Stack()),
				)
				if !recorder.wroteHeader {
					http.Error(recorder, "Internal Server Error", http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(recorder, r)
		})
	}
}
