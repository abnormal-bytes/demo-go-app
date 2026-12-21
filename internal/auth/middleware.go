package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/observability"
)

const maxLoggedDetail = 200

// Middleware refuses requests that do not carry a valid bearer token and passes
// the verified claims to the handler (ClaimsFromContext). Apply it per route so
// public pages and probes stay open.
//
// A caller whose token is bad gets 401; while the provider cannot be reached
// every caller gets 503. A request is never let through unverified.
func (v *Verifier) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The answer depends on who is asking, so no cache may reuse it.
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Add("Vary", "Authorization")

			token, ok := bearerToken(r)
			if !ok {
				v.deny(w, r, "missing", "")
				return
			}
			claims, err := v.Verify(r.Context(), token)
			switch {
			case errors.Is(err, ErrUnavailable):
				w.Header().Set("Retry-After", "5")
				api.WriteError(w, http.StatusServiceUnavailable, "auth_unavailable", "Authentication is temporarily unavailable")
				return
			case err != nil:
				v.deny(w, r, "invalid", err.Error())
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey{}, claims)))
		})
	}
}

func (v *Verifier) deny(w http.ResponseWriter, r *http.Request, reason, detail string) {
	// The detail says why (expired, wrong audience, ...) for operators; the
	// caller only learns that the token was refused. It never contains the token.
	if len(detail) > maxLoggedDetail {
		detail = detail[:maxLoggedDetail] // part of it comes from the attacker's token
	}
	observability.SecurityEvent(r.Context(), v.logger, "authenticate", "failure", "reason", reason, "detail", detail)
	challenge := "Bearer"
	if reason == "invalid" {
		challenge = `Bearer error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", challenge)
	api.WriteError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
}

// bearerToken reads "Authorization: Bearer <token>". The scheme is matched
// without regard to case, as RFC 9110 requires.
func bearerToken(r *http.Request) (string, bool) {
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}
