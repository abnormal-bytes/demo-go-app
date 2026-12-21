package router

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/auth/authtest"
)

const apiAudience = "api://orders"

func TestAuthRoutesAreAbsentUnlessConfigured(t *testing.T) {
	rr := get(AppMux(testDeps()), "/api/reference/me")
	if rr.Code != http.StatusNotFound || errorCode(t, rr) != "not_found" {
		t.Fatalf("status = %d %s; want the API 404 when OIDC is off", rr.Code, rr.Body.String())
	}
}

func TestAuthenticatedRoute(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	verifier, err := auth.NewVerifier(auth.Config{Issuer: issuer.URL, Audience: apiAudience, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	h := AppMux(testDeps(func(d *Deps) { d.Auth = verifier }))

	if rr := get(h, "/api/reference/me"); rr.Code != http.StatusUnauthorized || errorCode(t, rr) != "unauthorized" {
		t.Fatalf("no token = %d %s; want 401 in the API envelope", rr.Code, rr.Body.String())
	}
	if rr := get(h, "/api/reference/me", "Authorization", "Bearer "+issuer.Token("api://billing", "u", nil)); rr.Code != http.StatusUnauthorized {
		t.Fatalf("a token for another API = %d; want 401", rr.Code)
	}
	rr := get(h, "/api/reference/me", "Authorization", "Bearer "+issuer.Token(apiAudience, "user-1", map[string]any{"scp": []string{"read:orders"}}))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"subject":"user-1"`) || !strings.Contains(rr.Body.String(), `"read:orders"`) {
		t.Fatalf("valid token = %d %s", rr.Code, rr.Body.String())
	}
}

func TestPagesAndProbesStayUpWhileTheIdentityProviderIsDown(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	issuer.SetDown(true)
	verifier, err := auth.NewVerifier(auth.Config{Issuer: issuer.URL, Audience: apiAudience, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	h := AppMux(testDeps(func(d *Deps) { d.Auth = verifier }))

	if rr := get(h, "/api/reference/me", "Authorization", "Bearer x.y.z"); rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("authenticated route with the provider down = %d; want 503", rr.Code)
	}
	if rr := get(h, "/"); rr.Code != http.StatusOK {
		t.Fatalf("home page with the provider down = %d; want 200", rr.Code)
	}
}

func TestCrossSiteWritesAreRefusedThroughTheRealChain(t *testing.T) {
	d := testDeps(func(d *Deps) { d.Config.TrustedOrigins = []string{"https://frontend.example.com"} })
	h := AppMux(d)
	post := func(headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	if rr := post("Sec-Fetch-Site", "cross-site", "Origin", "https://evil.example"); rr.Code != http.StatusForbidden || errorCode(t, rr) != "cross_origin_request" {
		t.Fatalf("cross-site POST = %d %s; want 403", rr.Code, rr.Body.String())
	}
	if rr := post("Sec-Fetch-Site", "cross-site", "Origin", "https://frontend.example.com"); rr.Code != http.StatusOK {
		t.Fatalf("POST from a trusted origin = %d; want 200", rr.Code)
	}
	if rr := post(); rr.Code != http.StatusOK {
		t.Fatalf("POST with no browser headers = %d; want 200", rr.Code)
	}
	if rr := get(h, "/", "Sec-Fetch-Site", "cross-site"); rr.Code != http.StatusOK {
		t.Fatalf("cross-site GET of a page = %d; want 200", rr.Code)
	}
}
