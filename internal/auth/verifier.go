// Package auth verifies the signed identity tokens (JWTs) that an identity
// provider such as Okta or Auth0 issues, whether callers present them directly
// or an auth proxy in front of the service forwards them.
//
// This is the whole of the service's authentication: it never logs a user in,
// issues a token, or keeps a session. Those belong at the edge (an auth proxy
// and the service mesh), where one place serves every service and can revoke
// access; see the README ("Security"). The service only refuses requests whose token is
// not genuine, not current, or not meant for it.
package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

var (
	// ErrInvalidToken means the token is missing, malformed, expired, signed by
	// the wrong key, or issued for another audience or issuer.
	ErrInvalidToken = errors.New("invalid token")
	// ErrUnavailable means the identity provider could not be reached, so no
	// token can be judged. Callers should answer 503, never let the request in.
	ErrUnavailable = errors.New("identity provider unavailable")
)

// algorithms are the signature algorithms accepted. Tokens signed with a shared
// secret (HS256) or with none are always refused: anyone who can verify such a
// token could also forge one.
var algorithms = []string{oidc.RS256, oidc.ES256}

const (
	discoveryTimeout = 5 * time.Second
	defaultRetry     = 10 * time.Second
)

type Config struct {
	// Issuer is the provider's issuer URL (OIDC_ISSUER). Audience is the value
	// tokens must carry in aud (OIDC_AUDIENCE).
	Issuer   string
	Audience string
	Logger   *slog.Logger
	// HTTPClient fetches the provider's discovery document and signing keys. It
	// defaults to a client with a short timeout.
	HTTPClient *http.Client
	// RetryInterval is the least time between attempts to reach a provider that
	// is down, so an outage does not turn every request into a slow one.
	RetryInterval time.Duration
}

// Verifier checks tokens against one provider. It does not contact the provider
// until the first token arrives, so the service starts (and stays ready) even
// while the provider is down; requests that need it fail closed until it is back.
type Verifier struct {
	issuer, audience string
	logger           *slog.Logger
	client           *http.Client
	retry            time.Duration

	mu        sync.Mutex
	verifier  *oidc.IDTokenVerifier
	lastError error
	lastTry   time.Time
}

func NewVerifier(cfg Config) (*Verifier, error) {
	if cfg.Issuer == "" || cfg.Audience == "" {
		return nil, errors.New("auth: issuer and audience are both required")
	}
	v := &Verifier{
		issuer:   cfg.Issuer,
		audience: cfg.Audience,
		logger:   cfg.Logger,
		client:   cfg.HTTPClient,
		retry:    cfg.RetryInterval,
	}
	if v.logger == nil {
		v.logger = slog.Default()
	}
	if v.client == nil {
		v.client = &http.Client{Timeout: discoveryTimeout}
	}
	if v.retry <= 0 {
		v.retry = defaultRetry
	}
	return v, nil
}

// Verify returns the token's claims if it is genuine, current, and meant for
// this service. The error wraps ErrInvalidToken or ErrUnavailable.
func (v *Verifier) Verify(ctx context.Context, raw string) (*Claims, error) {
	idv, err := v.provider(ctx)
	if err != nil {
		return nil, err
	}
	token, err := idv.Verify(oidc.ClientContext(ctx, v.client), raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	return claimsFrom(token)
}

// provider finds the provider on first use and remembers it. The signing keys
// are then cached and refreshed by the library when a token names an unknown key
// (that is how key rotation is picked up).
func (v *Verifier) provider(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.verifier != nil {
		return v.verifier, nil
	}
	if v.lastError != nil && time.Since(v.lastTry) < v.retry {
		return nil, v.lastError
	}

	// One caller going away must not fail discovery for everyone waiting on it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discoveryTimeout)
	defer cancel()
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, v.client), v.issuer)
	v.lastTry = time.Now()
	if err != nil {
		v.lastError = fmt.Errorf("%w: %w", ErrUnavailable, err)
		v.logger.ErrorContext(ctx, "cannot reach the identity provider", "issuer", v.issuer, "error", err)
		return nil, v.lastError
	}
	v.verifier = provider.Verifier(&oidc.Config{ClientID: v.audience, SupportedSigningAlgs: algorithms})
	v.lastError = nil
	return v.verifier, nil
}
