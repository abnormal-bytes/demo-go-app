package conformance

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/auth/authtest"
)

const apiAudience = "api://conformance"

func startAuthService(t *testing.T, issuer *authtest.Issuer, extra map[string]string) *serviceProcess {
	t.Helper()
	env := map[string]string{"OIDC_ISSUER": issuer.URL, "OIDC_AUDIENCE": apiAudience}
	for k, v := range extra {
		env[k] = v
	}
	service := startManagedService(t, serviceOptions{env: env})
	t.Cleanup(func() { stopService(t, service) })
	return service
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// The binary is run against a fake identity provider that serves a real
// discovery document and signing keys, so this is the same verification path
// Okta or Auth0 tokens take.
func TestAuthenticatedRouteVerifiesRealTokens(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	service := startAuthService(t, issuer, nil)
	client := &http.Client{Timeout: 5 * time.Second}
	me := service.appURL + "/api/reference/me"

	resp := mustRequest(t, client, http.MethodGet, me, nil, nil)
	assertErrorCode(t, resp, http.StatusUnauthorized, "unauthorized")
	if !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") {
		t.Errorf("WWW-Authenticate = %q; want a Bearer challenge", resp.Header.Get("WWW-Authenticate"))
	}
	resp.Body.Close()

	for name, token := range map[string]string{
		"expired":             issuer.Token(apiAudience, "u", map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}),
		"for another API":     issuer.Token("api://other", "u", nil),
		"from another issuer": authtest.NewIssuer(t).Token(apiAudience, "u", nil),
	} {
		resp := mustRequest(t, client, http.MethodGet, me, nil, bearer(token))
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s token = %d; want 401", name, resp.StatusCode)
		}
	}

	resp = mustRequest(t, client, http.MethodGet, me, nil, bearer(issuer.Token(apiAudience, "user-42", map[string]any{"scope": "read:orders"})))
	defer resp.Body.Close()
	var body struct {
		Subject string   `json:"subject"`
		Scopes  []string `json:"scopes"`
	}
	decodeJSON(t, resp.Body, &body)
	if resp.StatusCode != http.StatusOK || body.Subject != "user-42" || len(body.Scopes) != 1 {
		t.Fatalf("valid token = %d %+v", resp.StatusCode, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q; want no-store", resp.Header.Get("Cache-Control"))
	}

	issuer.Rotate()
	rotated := mustRequest(t, client, http.MethodGet, me, nil, bearer(issuer.Token(apiAudience, "user-42", nil)))
	rotated.Body.Close()
	if rotated.StatusCode != http.StatusOK {
		t.Fatalf("a token from a rotated key = %d; want 200 (the service should refetch the keys)", rotated.StatusCode)
	}
}

func TestServiceStaysUpWhileTheIdentityProviderIsDown(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	issuer.SetDown(true)
	// The service must start and be ready without the provider.
	service := startAuthService(t, issuer, nil)
	client := &http.Client{Timeout: 5 * time.Second}
	token := issuer.Token(apiAudience, "u", nil)

	resp := mustRequest(t, client, http.MethodGet, service.appURL+"/api/reference/me", nil, bearer(token))
	assertErrorCode(t, resp, http.StatusServiceUnavailable, "auth_unavailable")
	resp.Body.Close()

	page := mustRequest(t, client, http.MethodGet, service.appURL+"/", nil, nil)
	page.Body.Close()
	if page.StatusCode != http.StatusOK {
		t.Fatalf("home page while the provider is down = %d; want 200", page.StatusCode)
	}

	issuer.SetDown(false)
	deadline := time.Now().Add(20 * time.Second) // the service waits between attempts
	for {
		resp := mustRequest(t, client, http.MethodGet, service.appURL+"/api/reference/me", nil, bearer(token))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still %d after the provider came back", resp.StatusCode)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func TestAuthRoutesAreOffByDefault(t *testing.T) {
	service := startManagedService(t)
	t.Cleanup(func() { stopService(t, service) })

	resp := mustRequest(t, &http.Client{Timeout: 5 * time.Second}, http.MethodGet, service.appURL+"/api/reference/me", nil, nil)
	defer resp.Body.Close()
	assertErrorCode(t, resp, http.StatusNotFound, "not_found")
}

func TestCrossSiteWritesAreRefused(t *testing.T) {
	service := startManagedService(t, serviceOptions{env: map[string]string{"CSRF_TRUSTED_ORIGINS": "https://frontend.example.com"}})
	t.Cleanup(func() { stopService(t, service) })
	client := &http.Client{Timeout: 5 * time.Second}

	post := func(headers map[string]string) *http.Response {
		h := map[string]string{"Content-Type": "application/json"}
		for k, v := range headers {
			h[k] = v
		}
		return mustRequest(t, client, http.MethodPost, service.appURL+"/api/reference/echo", strings.NewReader(`{"message":"hi"}`), h)
	}

	resp := post(map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"})
	assertErrorCode(t, resp, http.StatusForbidden, "cross_origin_request")
	resp.Body.Close()

	for name, headers := range map[string]map[string]string{
		"a trusted origin":   {"Sec-Fetch-Site": "cross-site", "Origin": "https://frontend.example.com"},
		"no browser headers": nil,
	} {
		resp := post(headers)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s = %d; want 200", name, resp.StatusCode)
		}
	}
}
