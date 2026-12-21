package auth_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/auth/authtest"
)

const audience = "api://orders"

func newVerifier(t *testing.T, issuer *authtest.Issuer, mutate ...func(*auth.Config)) *auth.Verifier {
	t.Helper()
	cfg := auth.Config{Issuer: issuer.URL, Audience: audience, Logger: slog.New(slog.DiscardHandler), RetryInterval: 50 * time.Millisecond}
	for _, fn := range mutate {
		fn(&cfg)
	}
	v, err := auth.NewVerifier(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAGenuineTokenIsAccepted(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	v := newVerifier(t, issuer)

	claims, err := v.Verify(context.Background(), issuer.Token(audience, "user-1", nil))
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != "user-1" || claims.Issuer != issuer.URL || time.Until(claims.Expiry) < 50*time.Minute {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestTokensThatMustBeRefused(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	other := authtest.NewIssuer(t) // a different provider, with its own keys
	v := newVerifier(t, issuer)
	valid := issuer.Token(audience, "user-1", nil)
	parts := strings.Split(valid, ".")

	// A token whose payload was edited after signing: grant an admin subject.
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"`+issuer.URL+`","aud":"`+audience+`","sub":"admin","exp":9999999999}`)) + "." + parts[2]

	for name, token := range map[string]string{
		"expired":                       issuer.Token(audience, "user-1", map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}),
		"meant for another API":         issuer.Token("api://billing", "user-1", nil),
		"no audience":                   issuer.Token("", "user-1", map[string]any{"aud": nil}),
		"issued by another provider":    other.Token(audience, "user-1", nil),
		"claims the wrong issuer":       issuer.Token(audience, "user-1", map[string]any{"iss": other.URL}),
		"no subject":                    issuer.Token(audience, "", nil),
		"edited after signing":          tampered,
		"signature removed":             parts[0] + "." + parts[1] + ".",
		"not a JWT":                     "hello",
		"empty parts":                   "..",
		"unsigned (alg none)":           unsigned(issuer.URL),
		"signed with a shared secret":   hmacSigned(issuer.URL, []byte("any secret an attacker can guess")),
		"a key from another provider":   other.Token(audience, "user-1", map[string]any{"iss": issuer.URL}),
		"a token with a huge audience":  issuer.Token(strings.Repeat("a", 10_000), "user-1", nil),
		"two tokens glued together":     valid + "." + valid,
		"expiry in the wrong type":      issuer.Token(audience, "user-1", map[string]any{"exp": "tomorrow"}),
		"audience list without ours":    issuer.Token(audience, "user-1", map[string]any{"aud": []string{"a", "b"}}),
		"surrounded by whitespace only": "   ",
	} {
		_, err := v.Verify(context.Background(), token)
		if !errors.Is(err, auth.ErrInvalidToken) {
			t.Errorf("%s: err = %v; want ErrInvalidToken", name, err)
		}
	}

	// Sanity check on the harness: the same issuer's valid token still works.
	if _, err := v.Verify(context.Background(), valid); err != nil {
		t.Fatalf("the valid token was refused: %v", err)
	}
}

func TestAudienceMayBeOneOfSeveral(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	v := newVerifier(t, issuer)
	if _, err := v.Verify(context.Background(), issuer.Token(audience, "u", map[string]any{"aud": []string{"other", audience}})); err != nil {
		t.Fatalf("a token listing our audience among others was refused: %v", err)
	}
}

func TestScopesAreReadFromEveryPlaceProvidersPutThem(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	v := newVerifier(t, issuer)

	for name, extra := range map[string]map[string]any{
		"auth0 scope string":           {"scope": "read:orders write:orders"},
		"okta scp list":                {"scp": []string{"read:orders", "write:orders"}},
		"auth0 rbac permissions":       {"permissions": []string{"write:orders", "read:orders"}},
		"all of them, with repeats":    {"scope": "read:orders", "scp": []string{"write:orders", "read:orders"}},
		"a claim we do not understand": {"scope": 42, "scp": map[string]any{"x": 1}, "permissions": "read:orders write:orders"},
	} {
		claims, err := v.Verify(context.Background(), issuer.Token(audience, "u", extra))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "a claim we do not understand" {
			// Strings are read, numbers and objects grant nothing.
			if !claims.HasScope("read:orders") || len(claims.Scopes) != 2 {
				t.Errorf("%s: scopes = %v", name, claims.Scopes)
			}
			continue
		}
		if len(claims.Scopes) != 2 || !claims.HasScope("read:orders") || !claims.HasScope("write:orders") || claims.HasScope("admin") {
			t.Errorf("%s: scopes = %v; want exactly read:orders and write:orders, sorted and without repeats", name, claims.Scopes)
		}
	}
	var none *auth.Claims
	if none.HasScope("x") {
		t.Fatal("a nil claims value must have no scopes")
	}
}

func TestKeyRotationIsPickedUp(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	v := newVerifier(t, issuer)
	before := issuer.Token(audience, "u", nil)
	if _, err := v.Verify(context.Background(), before); err != nil {
		t.Fatal(err)
	}

	issuer.Rotate()
	after := issuer.Token(audience, "u", nil)
	if _, err := v.Verify(context.Background(), after); err != nil {
		t.Fatalf("a token from the rotated key was refused: %v", err)
	}
	if _, err := v.Verify(context.Background(), before); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("a token from the retired key: err = %v; want it refused once the old key is gone", err)
	}
}

func TestAnUnreachableProviderFailsClosedAndRecovers(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	issuer.SetDown(true)
	v := newVerifier(t, issuer)
	token := issuer.Token(audience, "u", nil)

	if _, err := v.Verify(context.Background(), token); !errors.Is(err, auth.ErrUnavailable) {
		t.Fatalf("with the provider down: err = %v; want ErrUnavailable", err)
	}

	// Retries are spaced out, so an outage does not make every request slow.
	hits := issuer.Requests()
	for range 20 {
		_, _ = v.Verify(context.Background(), token)
	}
	if got := issuer.Requests() - hits; got > 1 {
		t.Fatalf("%d discovery attempts within the retry interval; want at most 1", got)
	}

	issuer.SetDown(false)
	time.Sleep(80 * time.Millisecond) // past RetryInterval
	if _, err := v.Verify(context.Background(), token); err != nil {
		t.Fatalf("after the provider came back: %v", err)
	}
}

func TestStartingDoesNotNeedTheProvider(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	issuer.SetDown(true)
	newVerifier(t, issuer)
	if issuer.Requests() != 0 {
		t.Fatal("constructing a verifier must not contact the provider")
	}
}

func TestACanceledCallerDoesNotBreakDiscoveryForOthers(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	v := newVerifier(t, issuer)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = v.Verify(ctx, issuer.Token(audience, "u", nil))

	if _, err := v.Verify(context.Background(), issuer.Token(audience, "u", nil)); err != nil {
		t.Fatalf("a later caller was refused after an earlier one gave up: %v", err)
	}
}

func TestNewVerifierRequiresIssuerAndAudience(t *testing.T) {
	for _, cfg := range []auth.Config{{}, {Issuer: "https://x"}, {Audience: "a"}} {
		if _, err := auth.NewVerifier(cfg); err == nil {
			t.Errorf("NewVerifier(%+v) = nil error; want it refused", cfg)
		}
	}
}

func TestMiddleware(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	var logs strings.Builder
	v := newVerifier(t, issuer, func(c *auth.Config) { c.Logger = slog.New(slog.NewJSONHandler(&logs, nil)) })
	var seen *auth.Claims
	h := v.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = auth.ClaimsFromContext(r.Context())
		_, _ = io.WriteString(w, "ok")
	}))
	call := func(authorization string) *httptest.ResponseRecorder {
		seen = nil
		req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	token := issuer.Token(audience, "user-1", nil)

	rr := call("Bearer " + token)
	if rr.Code != http.StatusOK || seen == nil || seen.Subject != "user-1" {
		t.Fatalf("valid token = %d, claims %+v", rr.Code, seen)
	}
	if rr.Header().Get("Cache-Control") != "no-store" || rr.Header().Get("Vary") != "Authorization" {
		t.Errorf("headers = %v; an answer that depends on the caller must not be cached", rr.Header())
	}
	if rr := call("bEaReR " + token); rr.Code != http.StatusOK {
		t.Errorf("a lower-case scheme = %d; the scheme is case-insensitive", rr.Code)
	}

	for name, header := range map[string]string{
		"no header":          "",
		"a different scheme": "Basic dXNlcjpwYXNz",
		"scheme only":        "Bearer",
		"empty token":        "Bearer   ",
		"the raw token":      token,
		"a bad token":        "Bearer not.a.jwt",
	} {
		rr := call(header)
		if rr.Code != http.StatusUnauthorized || seen != nil {
			t.Errorf("%s: status = %d, reached handler = %v; want 401 and not reached", name, rr.Code, seen != nil)
		}
		if !strings.HasPrefix(rr.Header().Get("WWW-Authenticate"), "Bearer") || !strings.Contains(rr.Body.String(), `"unauthorized"`) {
			t.Errorf("%s: headers %v body %s; want a Bearer challenge and the JSON envelope", name, rr.Header(), rr.Body.String())
		}
	}
	if rr := call("Bearer not.a.jwt"); !strings.Contains(rr.Header().Get("WWW-Authenticate"), "invalid_token") {
		t.Errorf("a bad token should be challenged as invalid_token: %v", rr.Header())
	}
	if !strings.Contains(logs.String(), `"action":"authenticate"`) || !strings.Contains(logs.String(), `"outcome":"failure"`) {
		t.Errorf("refusals should be logged as security events: %s", logs.String())
	}
	if strings.Contains(logs.String(), token) {
		t.Error("a token must never be written to the log")
	}

	issuer.SetDown(true)
	down := newVerifier(t, issuer)
	h = down.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = &auth.Claims{} }))
	rr = call("Bearer " + token)
	if rr.Code != http.StatusServiceUnavailable || seen != nil || rr.Header().Get("Retry-After") == "" || !strings.Contains(rr.Body.String(), `"auth_unavailable"`) {
		t.Fatalf("provider down = %d %s; want 503 and the request not let through", rr.Code, rr.Body.String())
	}
}

func TestAnOverlongLoggedDetailIsCut(t *testing.T) {
	issuer := authtest.NewIssuer(t)
	var logs strings.Builder
	v := newVerifier(t, issuer, func(c *auth.Config) { c.Logger = slog.New(slog.NewJSONHandler(&logs, nil)) })
	h := v.Middleware()(http.NotFoundHandler())
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+issuer.Token(audience, "u", map[string]any{"iss": strings.Repeat("x", 5000)}))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if logs.Len() > 2000 {
		t.Fatalf("a %d byte log line from one bad token; the detail should be capped", logs.Len())
	}
}

func unsigned(issuer string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none","typ":"JWT"}`)) + "." +
		enc([]byte(`{"iss":"`+issuer+`","aud":"`+audience+`","sub":"admin","exp":9999999999}`)) + "."
}

// hmacSigned is the classic key-confusion attack: sign with HS256 using a value
// the attacker knows (here a guess; in the real attack, the provider's public key).
func hmacSigned(issuer string, secret []byte) string {
	enc := base64.RawURLEncoding.EncodeToString
	signing := enc([]byte(`{"alg":"HS256","typ":"JWT","kid":"key-1"}`)) + "." +
		enc([]byte(`{"iss":"`+issuer+`","aud":"`+audience+`","sub":"admin","exp":9999999999}`))
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(signing))
	return signing + "." + enc(mac.Sum(nil))
}
