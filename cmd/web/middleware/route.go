package middleware

import (
	"context"
	"net/http"
)

type routePatternKey struct{}

// RouteResolver is satisfied by *http.ServeMux.
type RouteResolver interface {
	Handler(r *http.Request) (http.Handler, string)
}

// ResolveRoute records which mux pattern will serve the request. It must be the
// outermost middleware: the mux only sets r.Pattern on the request it dispatches,
// and any middleware in between that clones the request (TimeoutHandler,
// WithContext) hides that from the metrics and logging layers wrapped around it.
func ResolveRoute(resolver RouteResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, pattern := resolver.Handler(r)
			ctx := context.WithValue(r.Context(), routePatternKey{}, pattern)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// routePattern returns the mux pattern serving the request, or "" if none matched.
func routePattern(r *http.Request) string {
	if pattern, _ := r.Context().Value(routePatternKey{}).(string); pattern != "" {
		return pattern
	}
	return r.Pattern
}

// routeLabel is a bounded-cardinality label for the request's route.
func routeLabel(r *http.Request) string {
	if pattern := routePattern(r); pattern != "" {
		return pattern
	}
	return "unmatched"
}
