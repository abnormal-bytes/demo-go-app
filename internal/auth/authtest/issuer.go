// Package authtest is a fake identity provider for tests: it serves the
// discovery document and signing keys a real one (Okta, Auth0) would, and signs
// tokens, so tests exercise the genuine verification path end to end. It is not
// for use outside tests.
package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
)

type Issuer struct {
	// URL is the issuer URL to configure (OIDC_ISSUER).
	URL string

	server *httptest.Server
	oidc   *oidctest.Server

	mu      sync.Mutex
	key     *rsa.PrivateKey
	keyID   string
	rotated int
	down    bool
	hits    int
}

// NewIssuer starts a fake provider and stops it when the test ends.
func NewIssuer(t testing.TB) *Issuer {
	t.Helper()
	i := &Issuer{oidc: &oidctest.Server{}}
	i.install(1)
	i.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.hits++
		if i.down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		i.oidc.ServeHTTP(w, r)
	}))
	t.Cleanup(i.server.Close)
	i.URL = i.server.URL
	i.oidc.SetIssuer(i.URL)
	return i
}

// install makes generation n the only key the provider publishes.
func (i *Issuer) install(n int) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	i.key, i.keyID = key, "key-"+strconv.Itoa(n)
	i.oidc.PublicKeys = []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: i.keyID, Algorithm: oidc.RS256}}
}

// Rotate replaces the signing key. Tokens signed before it stop verifying once a
// verifier refetches the keys, as when a provider retires a key.
func (i *Issuer) Rotate() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.rotated++
	i.install(i.rotated + 1)
}

// SetDown makes every request to the provider fail with 503, or work again.
func (i *Issuer) SetDown(down bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.down = down
}

// Requests is how many requests the provider has served (including failures).
func (i *Issuer) Requests() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.hits
}

// Token signs a token for audience and subject, valid for an hour. Entries in
// extra are added to the claims and replace defaults of the same name, so a
// test can set "exp", "iss", "scope" and so on.
func (i *Issuer) Token(audience, subject string, extra map[string]any) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	now := time.Now()
	claims := map[string]any{
		"iss": i.URL,
		"aud": audience,
		"sub": subject,
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
	}
	for k, v := range extra {
		claims[k] = v
	}
	raw, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	return oidctest.SignIDToken(i.key, i.keyID, oidc.RS256, string(raw))
}
