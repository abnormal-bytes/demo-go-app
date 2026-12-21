package middleware

import (
	"net/http"
	"time"
)

// RouteTimeout answers 503 when a handler runs longer than timeout. A timeout
// of zero or less disables it, for services with streaming or long-running
// endpoints; http.TimeoutHandler buffers the whole response and hides
// http.Flusher, so those cannot sit behind it.
func RouteTimeout(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if timeout <= 0 {
			return next
		}
		return http.TimeoutHandler(next, timeout, "request timed out")
	}
}
