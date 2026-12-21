package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
)

// RateLimit answers 429 once a client IP has made more than the limiter allows
// within its window. A nil limiter turns it off.
//
// The count is per pod: with N replicas a client can make N times the limit. It
// is a backstop against one noisy client; put the real limit at the ingress or
// gateway, or behind a shared store. window is only used for Retry-After.
func RateLimit(limiter *api.RateLimiter, window time.Duration, ips ClientIPPolicy) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if limiter == nil {
			return next
		}
		retryAfter := strconv.Itoa(max(1, int(window.Seconds())))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !limiter.Allow(ips.ClientIP(r), time.Now()) {
				w.Header().Set("Retry-After", retryAfter)
				api.WriteError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
