package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Claims is what a handler may rely on after a token has been verified. Add
// fields here when a service needs more of the token (a tenant, a role).
type Claims struct {
	Subject string
	Issuer  string
	Expiry  time.Time
	// Scopes are the permissions the token carries, gathered from wherever the
	// provider puts them: "scope" (Auth0, a space-separated string), "scp"
	// (Okta, a list), and "permissions" (Auth0 with RBAC, a list).
	Scopes []string
}

// HasScope reports whether the token carries scope.
func (c *Claims) HasScope(scope string) bool {
	return c != nil && slices.Contains(c.Scopes, scope)
}

func claimsFrom(token *oidc.IDToken) (*Claims, error) {
	var raw struct {
		Scope       json.RawMessage `json:"scope"`
		Scp         json.RawMessage `json:"scp"`
		Permissions json.RawMessage `json:"permissions"`
	}
	if err := token.Claims(&raw); err != nil {
		return nil, fmt.Errorf("%w: unreadable claims", ErrInvalidToken)
	}
	if token.Subject == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	var scopes []string
	for _, field := range []json.RawMessage{raw.Scope, raw.Scp, raw.Permissions} {
		scopes = append(scopes, scopeList(field)...)
	}
	slices.Sort(scopes)
	return &Claims{
		Subject: token.Subject,
		Issuer:  token.Issuer,
		Expiry:  token.Expiry,
		Scopes:  slices.Compact(scopes),
	}, nil
}

// scopeList reads a claim that is either a space-separated string or a list of
// strings; anything else yields no scopes (never an error: a token cannot gain
// permissions from a claim we do not understand).
func scopeList(field json.RawMessage) []string {
	var text string
	if json.Unmarshal(field, &text) == nil {
		return strings.Fields(text)
	}
	var list []string
	if json.Unmarshal(field, &list) == nil {
		return list
	}
	return nil
}

type claimsKey struct{}

// ClaimsFromContext returns the verified claims of the request, or nil when the
// request did not pass through Middleware.
func ClaimsFromContext(ctx context.Context) *Claims {
	claims, _ := ctx.Value(claimsKey{}).(*Claims)
	return claims
}
