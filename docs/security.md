# Security

What the template does by default, and what it deliberately leaves to you. Report vulnerabilities per [SECURITY.md](../SECURITY.md) (replace the placeholder contact first).

## Defaults

| Area | Control |
| --- | --- |
| Config | Fails fast on invalid values. In production a dependency connection that leaves the machine must be encrypted (see [dependencies.md](dependencies.md)). `SESSION_SECRET` is only needed by services that use sessions; if set outside development it must be 32+ characters with variety. A public meta bind requires `ALLOW_PUBLIC_META_HOST=true` **and** `META_AUTH_TOKEN`. `META_AUTH_TOKEN` must be 16+ characters. Unknown `DEPENDENCIES` stop startup. |
| Management plane | Separate listener, loopback by default, never on the app mux. Only `/healthz` and `/readyz` are open (up/down only); `/metrics`, `/version`, `/status` need the bearer token when one is set (compared in constant time). `META_VERSION_MODE`: `redacted` (default), `full`, `off`. |
| HTTP headers | CSP (`default-src 'self'`, no inline script/style), Referrer-Policy, Permissions-Policy, COOP, CORP, `nosniff`, `X-Frame-Options: DENY`, HSTS in production. Present on every response including 404, 500 and timeouts. COEP is intentionally absent. |
| Limits | 1 MiB request body, 5s route timeout, server read/write/idle timeouts. |
| Request handling | Strict JSON (content type, unknown fields, one document, size). Upstream `X-Request-Id` accepted only if 64 chars or fewer of `[A-Za-z0-9._-]`. `X-Forwarded-For` honoured only from `TRUSTED_PROXY_CIDRS`, read right to left. CORS off. |
| Static files | Embedded in the binary, no directory listings, 1 hour cache (not `immutable`; filenames are not content-hashed). |
| Container | Digest-pinned bases, static binary, numeric non-root UID 10001, no shell tooling beyond busybox (debug image adds curl/dig). |
| Supply chain | Tool versions pinned in the Makefile; `govulncheck`, `gosec`, `staticcheck`, `golangci-lint` in `make verify` and CI; Dependabot for Go modules, Actions and Docker. |

## Logging

- Request logs: method, route pattern, status, bytes, latency, request ID, remote address. Never the query string.
- `APP_DEBUG=true` adds headers and query params, **redacted** (authorization, cookies, tokens, passwords, keys) unless `APP_ENV` is `development` or `test`.
- Use `observability.SecurityEvent` for notable activity (auth failures, rate-limit decisions) and `observability.AuditEvent` for privileged actions (actor, target, trace ID). Treat anything that identifies a secret or personal data as sensitive and keep it out of logs.
- Retention is a platform decision; the service only writes to stdout.

## Secrets

Prefer not to have them: use identity (Workload Identity, IAM database authentication, federation) over stored credentials. Where a secret is unavoidable, never commit it, bake it into an image, put them in URLs, or log them. Source them from the runtime: Kubernetes Secrets (or an external secrets operator), CI secret store, or a local shell outside git. Document the owner and rotation path of every secret your service adds. Prefer short-lived credentials; rotate immediately after suspected exposure.

## Sessions and authentication

**Where this lives.** In priority order:

1. **At the edge, not in the app.** The best session is one you do not run. For internal and staff-facing services, put authentication in front (Google IAP, an OIDC proxy such as oauth2-proxy, or your mesh): the app verifies the signed identity token the proxy forwards (for IAP, the `x-goog-iap-jwt-assertion` JWT) and trusts nothing else. No passwords, no login page, no session store, nothing to rotate. Verify the signature and audience in a small middleware; do not trust an unsigned `X-User` header.
2. **A server-side session in your own database, when the app needs its own browser session** (CSRF, per-user UI state, customer-facing logins). Use an opaque random session ID in the cookie and a row in a `sessions` table (in Postgres, say), so a session can be revoked and there is **no signing secret** to rotate. This is the target design. It is not implemented yet: add it behind a small `Store` interface in `internal/auth`.
3. **The stateless signed cookie in `internal/auth` today.** Fine to start with for low-risk use, but it has the weaknesses below, including a long-lived `SESSION_SECRET`.

Until two or three services share the same session code, keep it per service in `internal/auth`; then extract it into a shared Go module in your platform repo (a library versioned once, not 60 diverging copies). Extracting earlier freezes the design before you know what services actually need.

**`internal/auth` as it stands** is a reference implementation for cookie-backed browser sessions. It is **not wired into the router**; an API-only or token-authenticated service should ignore it. If you use it:

- `NewSessionManager` refuses an empty secret. Cookies are `HttpOnly`, `SameSite=Lax`, `Secure` outside development, signed (HMAC-SHA256) or optionally AES-GCM encrypted.
- Sessions are **stateless**: logout clears the cookie but a stolen cookie stays valid until it expires (12h). Revocation needs a server-side store.
- `SESSION_SECRET` is a static key: it is the one long-lived secret this design adds. There is a single key, so rotating it signs everyone out (they get a fresh anonymous session, not an error). Another reason to prefer option 1 or 2.
- Change the session (`Authenticate`, `Rotate`, `Destroy`) **before** writing the response body: the cookie is sent with the headers.
- `RequireCSRF` checks `X-CSRF-Token` or the `csrf_token` form field on unsafe methods. Argon2id password helpers exist (`auth.HashPassword`), but prefer delegating login to your identity provider over storing passwords at all.
- `auth.AttemptLimiter` and `api.RateLimiter` are in-memory and per-pod: fine for a single replica or as a first line, not a distributed rate limit.
- Account lifecycle, MFA, recovery and authorization policy are yours.

## Threat model (short)

Assets: user traffic, credentials and tokens, logs/metrics/traces, database contents, the build and its dependencies. Boundaries: internet to app listener; cluster-internal to meta listener; service to its dependencies; secrets source to runtime; repo to CI to image. The main risks the defaults address: injection and oversized or malformed input, header spoofing, information leakage through management endpoints and logs, unsafe production configuration, and vulnerable dependencies. Not addressed here: authentication and authorization for your domain, tenant isolation, rate limiting across replicas, egress control, and runtime threat detection. Add a service-specific threat model before production.

## Accepted gaps in the template

- No identity-provider integration.
- No image publishing, signing, SBOM or provenance: add them where your registry lives. CI does scan the image for fixable HIGH/CRITICAL CVEs and the git history for secrets.
- No egress NetworkPolicy.
- `/healthz` and `/readyz` are unauthenticated by design.
