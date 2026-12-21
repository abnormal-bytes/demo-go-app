package middleware

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/observability"
)

// CrossOriginProtection refuses POST, PUT, PATCH and DELETE requests that a
// browser says come from another site. This is the protection against CSRF:
// when an auth proxy keeps the user logged in with a cookie, any web page the
// user visits can make their browser send a request to this service along with
// that cookie, and the proxy would then forward it as if the user meant it.
//
// It relies on the Sec-Fetch-Site and Origin headers that browsers add (the
// standard library's http.CrossOriginProtection), so it needs no token and no
// session. Requests without either header (curl, other services, and browsers
// older than 2023) are let through: they are not the browser attack this stops.
//
// trusted lists origins allowed to make such requests anyway (CSRF_TRUSTED_ORIGINS),
// for example a separate front-end that calls this API.
func CrossOriginProtection(logger *slog.Logger, trusted []string) func(http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	for _, origin := range trusted {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			// Trusting fewer origins is the safe way to be wrong.
			logger.Error("ignoring an invalid trusted origin", "origin", origin, "error", err)
		}
	}
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if len(origin) > 100 {
			origin = origin[:100]
		}
		observability.SecurityEvent(r.Context(), logger, "cross_origin_request", "blocked",
			"method", r.Method, "origin", origin, "sec_fetch_site", r.Header.Get("Sec-Fetch-Site"))
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api.WriteError(w, http.StatusForbidden, "cross_origin_request", "Cross-site requests are not allowed")
			return
		}
		http.Error(w, "Forbidden", http.StatusForbidden)
	}))
	return protection.Handler
}
