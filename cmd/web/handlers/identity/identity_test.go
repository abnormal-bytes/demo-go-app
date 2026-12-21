package identity

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/auth/authtest"
)

const audience = "api://orders"

// serve runs handler behind the real verifier, so the claims come from a token
// that was actually signed and checked.
func serve(t *testing.T, handler http.Handler, extra map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	issuer := authtest.NewIssuer(t)
	v, err := auth.NewVerifier(auth.Config{Issuer: issuer.URL, Audience: audience, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/reference/me", nil)
	req.Header.Set("Authorization", "Bearer "+issuer.Token(audience, "user-1", extra))
	rr := httptest.NewRecorder()
	v.Middleware()(handler).ServeHTTP(rr, req)
	return rr
}

func TestMeReportsTheVerifiedCaller(t *testing.T) {
	rr := serve(t, http.HandlerFunc(Me), map[string]any{"scope": "read:orders"})
	var body struct {
		Subject string   `json:"subject"`
		Scopes  []string `json:"scopes"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil || rr.Code != http.StatusOK {
		t.Fatalf("status %d body %s (%v)", rr.Code, rr.Body.String(), err)
	}
	if body.Subject != "user-1" || len(body.Scopes) != 1 || body.Scopes[0] != "read:orders" {
		t.Fatalf("body = %+v", body)
	}
}

func TestMeRefusesWhenMountedWithoutTheMiddleware(t *testing.T) {
	rr := httptest.NewRecorder()
	Me(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; a handler that cannot tell who is calling must refuse", rr.Code)
	}
}

func TestRequireScope(t *testing.T) {
	reached := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	guarded := RequireScope("write:orders")(reached)

	if rr := serve(t, guarded, map[string]any{"scope": "read:orders write:orders"}); rr.Code != http.StatusNoContent {
		t.Errorf("with the scope = %d; want 204", rr.Code)
	}
	rr := serve(t, guarded, map[string]any{"scope": "read:orders"})
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), `"forbidden"`) {
		t.Errorf("without the scope = %d %s; want 403", rr.Code, rr.Body.String())
	}
	if rr := serve(t, guarded, nil); rr.Code != http.StatusForbidden {
		t.Errorf("a token with no scopes = %d; want 403", rr.Code)
	}
	// Mounted without the verifier in front, there are no claims: refuse.
	bare := httptest.NewRecorder()
	guarded.ServeHTTP(bare, httptest.NewRequest(http.MethodGet, "/", nil))
	if bare.Code != http.StatusForbidden {
		t.Errorf("without any claims = %d; want 403", bare.Code)
	}
}
