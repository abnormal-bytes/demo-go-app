// Package identity is the reference for routes that need to know who is calling.
// The caller's token has already been verified by auth.Verifier.Middleware, so a
// handler only reads the claims, and checks the permissions it requires.
package identity

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/auth"
)

type meResponse struct {
	Subject   string    `json:"subject"`
	Scopes    []string  `json:"scopes"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Me answers GET /api/reference/me with who the verified token says is calling.
func Me(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFromContext(r.Context())
	if claims == nil {
		// Only reachable if the route was mounted without the middleware: refuse
		// rather than answer for an unknown caller.
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(meResponse{
		Subject:   claims.Subject,
		Scopes:    append([]string{}, claims.Scopes...),
		ExpiresAt: claims.Expiry.UTC(),
	})
}

// RequireScope answers 403 unless the verified token carries scope. Use it on
// routes that need a permission beyond being signed in.
func RequireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.ClaimsFromContext(r.Context()).HasScope(scope) {
				api.WriteError(w, http.StatusForbidden, "forbidden", "Insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
