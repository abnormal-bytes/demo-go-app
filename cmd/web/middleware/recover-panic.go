package middleware

import (
	"log/slog"
	"net/http"
)

func RecoverPanic(logger *slog.Logger) func(http.Handler) http.Handler {
	return RecoverPanicWithMetrics(logger, DefaultHTTPMetrics)
}

func RecoverPanicWithMetrics(logger *slog.Logger, metrics *HTTPMetrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := newResponseTracker(w)
			defer func() {
				if recovered := recover(); recovered != nil {
					recorder.Header().Set("Connection", "close")
					metrics.ObservePanic(r)
					logger.Error("panic recovered", "error", recovered)
					if !recorder.wroteHeader {
						http.Error(recorder, "Internal Server Error", http.StatusInternalServerError)
					}
				}
			}()
			next.ServeHTTP(recorder, r)
		})
	}
}
