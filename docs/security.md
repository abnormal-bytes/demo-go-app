# Security

What the template does by default, and what it deliberately leaves to you. Report vulnerabilities per [SECURITY.md](../SECURITY.md) (replace the placeholder contact first).

## Defaults

| Area | Control |
| --- | --- |
| Config | Fails fast on invalid values. In production a dependency connection that leaves the machine must be encrypted (see [dependencies.md](dependencies.md)). `OIDC_ISSUER` needs `OIDC_AUDIENCE` and must be https outside development. A public meta bind requires `ALLOW_PUBLIC_META_HOST=true` **and** `META_AUTH_TOKEN`. `META_AUTH_TOKEN` must be 16+ characters. Unknown `DEPENDENCIES` stop startup. |
| Management plane | Separate listener, loopback by default, never on the app mux. Only `/healthz` and `/readyz` are open (up/down only); `/metrics`, `/version`, `/status` need the bearer token when one is set (compared in constant time). `META_VERSION_MODE`: `redacted` (default), `full`, `off`. |
| HTTP headers | CSP (`default-src 'self'`, no inline script/style), Referrer-Policy, Permissions-Policy, COOP, CORP, `nosniff`, `X-Frame-Options: DENY`, HSTS in production. Present on every response including 404, 500 and timeouts. COEP is intentionally absent. |
| Limits | Request body (`MAX_REQUEST_BODY_BYTES`, 1 MiB), route timeout (`REQUEST_TIMEOUT`, 5s), 64 KiB request headers, server read/write/idle timeouts. The standard library's own server errors go to the structured log. |
| Authentication | Off by default. With `OIDC_ISSUER` set, routes you choose accept only a bearer token that a real identity provider (Okta, Auth0) signed, that has not expired, and that was issued for this service. The service never logs users in or keeps sessions. See [Authentication](#authentication-and-sessions). |
| Cross-site writes | Browsers' cross-site POST, PUT, PATCH and DELETE requests are refused (CSRF) with no token or session needed; `CSRF_TRUSTED_ORIGINS` lists exceptions. |
| Request handling | Strict JSON (content type, unknown fields, one document, size). Upstream `X-Request-Id` accepted only if 64 chars or fewer of `[A-Za-z0-9._-]`. `X-Forwarded-For` honoured only from `TRUSTED_PROXY_CIDRS`, read right to left. CORS off. |
| Static files | Embedded in the binary, no directory listings, 1 hour cache with a content-hash `ETag` so browsers revalidate (not `immutable`; filenames are not content-hashed). |
| Container | Digest-pinned bases, static binary, numeric non-root UID 10001, no shell tooling beyond busybox (debug image adds curl/dig). |
| Supply chain | Tool versions pinned in the Makefile and GitHub Actions pinned by commit SHA; `govulncheck`, `gosec`, `staticcheck`, `golangci-lint` in `make verify` and CI; Dependabot for Go modules, Actions, Docker and Terraform. Release images carry an SBOM, build provenance and a keyless cosign signature (see [kubernetes.md](kubernetes.md#releases)). |

## Logging

- Request logs: method, route pattern, status, bytes, latency, request ID, remote address. Never the query string.
- `APP_DEBUG=true` adds headers and query params, **redacted** (authorization, cookies, tokens, passwords, keys) unless `APP_ENV` is `development` or `test`.
- Use `observability.SecurityEvent` for notable activity (auth failures, rate-limit decisions) and `observability.AuditEvent` for privileged actions (actor, target, trace ID). Treat anything that identifies a secret or personal data as sensitive and keep it out of logs.
- Retention is a platform decision; the service only writes to stdout.

## Secrets

Prefer not to have them: use identity (Workload Identity, IAM database authentication, federation) over stored credentials. Where a secret is unavoidable, never commit it, bake it into an image, put them in URLs, or log them. Source them from the runtime: Kubernetes Secrets (or an external secrets operator), CI secret store, or a local shell outside git. Document the owner and rotation path of every secret your service adds. Prefer short-lived credentials; rotate immediately after suspected exposure.

## Authentication and sessions

**The service does not log users in and does not keep sessions.** Those jobs belong at the edge, in front of the service, for three reasons. One place handles login for every service, so there is one thing to review, patch and revoke through. A service that holds no sessions has no session store, no cookie handling and no password code to approve. And revoking a user means disabling them at the identity provider, not hunting for sessions across services.

What the service does is *verify*: a route you mark as authenticated accepts only a request carrying `Authorization: Bearer <JWT>` whose token was signed by your identity provider, has not expired, and names this service as its audience. Everything else gets 401.

### Staff (Okta): authenticate at the edge

- An auth proxy such as **oauth2-proxy** (or your platform's equivalent) runs the Okta login and holds the browser session. Under Istio/ASM it is wired in as an external authorizer (`meshConfig.extensionProviders` plus an `AuthorizationPolicy` with action `CUSTOM`), so every request is checked before it reaches the service. Okta tokens can be large; oauth2-proxy's Redis session store avoids oversized cookies and lets you revoke sessions.
- The mesh enforces who may reach what with `RequestAuthentication` and `AuthorizationPolicy`.
- The service verifies the forwarded token itself as a second line of defence, so it stays safe if a mesh policy is wrong or bypassed. Check which token your proxy forwards (an access token or the ID token) and set `OIDC_AUDIENCE` to its `aud`.
- Revoking a person means disabling them in Okta and keeping token lifetimes short.

### Customers (Auth0)

- **API clients** that hold an Auth0 access token work the same way: set `OIDC_ISSUER` to your tenant (`https://<tenant>.auth0.com/`) and `OIDC_AUDIENCE` to the API identifier. Auth0 issues JWT access tokens only when a request names an API audience, and the signing algorithm must be RS256 (tokens signed with a shared secret, HS256, are refused).
- **Browser logins for a customer-facing product** are a decision for that product. If every page is private, an auth proxy in front works as for staff. If it needs public pages, signup or per-user state, the product runs the OIDC login itself and therefore needs sessions: take that to security as its own design review. The template does not carry that code, because unused authentication code still has to be reviewed. A worked reference (opaque cookie, token hashed at rest, idle and absolute timeouts, Postgres and Redis stores, with tests) is on the `sessions-reference` branch of this repository. The usual third-party library is `alexedwards/scs`; its Postgres store keeps the raw session token in the table (so wrap it to store a hash), and it cannot end all of one user's sessions without scanning every session. Check both against the current release before relying on them.

### How verification works

| Behaviour | Detail |
| --- | --- |
| Library | `coreos/go-oidc` finds the provider's signing keys through its discovery document and refetches them when a token names a key it has not seen (key rotation). |
| Checked | Signature, issuer, audience, expiry, and a non-empty subject. Only RS256 and ES256 are accepted; unsigned tokens and tokens signed with a shared secret are refused. |
| Failure | 401 with a `WWW-Authenticate: Bearer` challenge for a missing or bad token. 503 while the provider cannot be reached: the request is never let through. The reason for each refusal is logged as a security event (never the token). |
| Startup | The service does not contact the provider until the first token arrives, so it starts and stays ready while the provider is down. Pages and probes are unaffected. Retries are spaced 10 seconds apart. |
| Responses | Authenticated responses carry `Cache-Control: no-store` and `Vary: Authorization`. |
| Authorization | Yours. `auth.ClaimsFromContext` gives the subject and scopes (read from `scope`, `scp` and `permissions`, so Okta and Auth0 both work), and `identity.RequireScope` guards a route. |
| Token types | The library is built for ID tokens and also accepts JWT access tokens. It does not check the token's `typ`, so keep your API audience distinct from any login client ID, or an ID token could be accepted as an access token. |
| If the provider's key fetch fails later | Keys already cached keep working. A token signed by a key not yet fetched is refused (401) until the fetch succeeds. |

The service needs HTTPS egress to the issuer. If you turn on `networkPolicy.egress`, allow it (see the example values file).

### Cross-site requests (CSRF)

When an auth proxy keeps the user logged in with a cookie, any web page the user visits can make their browser send a request to your service along with that cookie. The service refuses these. It uses the standard library's `http.CrossOriginProtection`, which reads the `Sec-Fetch-Site` and `Origin` headers browsers add, so there is no token to manage. It applies to POST, PUT, PATCH and DELETE on the app port; GET, HEAD and OPTIONS are never blocked, so **a GET must never change state**. Requests without browser headers (curl, other services) pass because they are not this attack. A separate front-end on another origin that must call the API goes in `CSRF_TRUSTED_ORIGINS`.

### Passwords

The template has no password code. Delegate login to your identity provider: storing passwords makes the service responsible for hashing, throttling, breach response and recovery.

### Rate limiting

`RATE_LIMIT_REQUESTS` (0 = off) and `RATE_LIMIT_WINDOW` apply a per-client-IP limit to the API routes (not pages or assets). It is counted **per pod**: with N replicas a client gets N times the limit, and memory grows with the number of distinct clients inside one window. It is a backstop against one noisy client; put the real limit at the ingress or API gateway, or behind a shared store.

## Threat model (short)

Assets: user traffic, credentials and tokens, logs/metrics/traces, database contents, the build and its dependencies. Boundaries: internet to app listener; cluster-internal to meta listener; service to its dependencies; secrets source to runtime; repo to CI to image. The main risks the defaults address: injection and oversized or malformed input, header spoofing, information leakage through management endpoints and logs, unsafe production configuration, and vulnerable dependencies. Not addressed here: authentication and authorization for your domain, tenant isolation, rate limiting across replicas, and runtime threat detection (egress control is available but off by default: see [kubernetes.md](kubernetes.md)). Add a service-specific threat model before production.

## Accepted gaps in the template

- Logging in and holding sessions are out of scope by design (see [Authentication](#authentication-and-sessions)); the service only verifies tokens.
- Release signing and provenance exist (`.github/workflows/release.yml`) but nothing enforces them at deploy time: add signature verification to your admission policy or deploy pipeline. CI scans the image for fixable HIGH/CRITICAL CVEs and the git history for secrets.
- Egress NetworkPolicy exists but is off by default, because it needs a list of what your service talks to.
- `/healthz` and `/readyz` are unauthenticated by design.
