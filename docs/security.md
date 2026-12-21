# Security

What the template does by default, and what it deliberately leaves to you. Report vulnerabilities per [SECURITY.md](../SECURITY.md) (replace the placeholder contact first).

## Defaults

| Area | Control |
| --- | --- |
| Config | Fails fast on invalid values. In production a dependency connection that leaves the machine must be encrypted (see [dependencies.md](dependencies.md)). Sessions kept only in memory are refused outside development and test. A public meta bind requires `ALLOW_PUBLIC_META_HOST=true` **and** `META_AUTH_TOKEN`. `META_AUTH_TOKEN` must be 16+ characters. Unknown `DEPENDENCIES` stop startup. |
| Management plane | Separate listener, loopback by default, never on the app mux. Only `/healthz` and `/readyz` are open (up/down only); `/metrics`, `/version`, `/status` need the bearer token when one is set (compared in constant time). `META_VERSION_MODE`: `redacted` (default), `full`, `off`. |
| HTTP headers | CSP (`default-src 'self'`, no inline script/style), Referrer-Policy, Permissions-Policy, COOP, CORP, `nosniff`, `X-Frame-Options: DENY`, HSTS in production. Present on every response including 404, 500 and timeouts. COEP is intentionally absent. |
| Limits | Request body (`MAX_REQUEST_BODY_BYTES`, 1 MiB), route timeout (`REQUEST_TIMEOUT`, 5s), 64 KiB request headers, server read/write/idle timeouts. The standard library's own server errors go to the structured log. |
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

## Sessions and authentication

**Where this lives.** In priority order:

1. **At the edge, not in the app.** The best session is one you do not run. For internal and staff-facing services, put authentication in front (Google IAP, an OIDC proxy such as oauth2-proxy, or your mesh): the app verifies the signed identity token the proxy forwards (for IAP, the `x-goog-iap-jwt-assertion` JWT) and trusts nothing else. No passwords, no login page, no session store. Verify the signature and audience in a small middleware; do not trust an unsigned `X-User` header.
2. **A server-side session, when the app needs its own browser session** (CSRF, per-user UI state, customer-facing logins). This is what `internal/auth` implements, off by default (`SESSIONS_ENABLED=true` turns it on).

Until two or three services share the same session code, keep it per service in `internal/auth`; then extract it into a shared Go module in your platform repo. Extracting earlier freezes the design before you know what services actually need.

**How the sessions work.**

- The cookie holds a random 256-bit token and nothing else. The store holds only its SHA-256 hash, so a leaked database or backup cannot be replayed as cookies. There is **no signing secret** to rotate.
- Logout deletes the server-side record: a copied cookie is dead immediately. `RevokeUser` ends every session of a user on every replica ("sign out everywhere": after a password reset, when deactivating an account).
- `Authenticate` (call it only after your identity provider has verified the user) issues a new session ID and CSRF token, so an ID planted before login is useless afterwards.
- Two clocks: an idle timeout (`SESSION_IDLE_TIMEOUT`, 30m, moved forward at most once a minute to keep writes down) and an absolute one (`SESSION_ABSOLUTE_TIMEOUT`, 12h, never extended).
- Cookies are `HttpOnly`, `SameSite=Lax`, and `Secure` with the `__Host-` prefix outside development.
- The session routes fail closed: if the store is down they answer 503, never "anonymous". Apply `Middleware()` per route (the router does) so pages and probes keep working during a store outage.
- Change the session (`Authenticate`, `Destroy`, `CSRF`) **before** writing the response body: the cookie is sent with the headers. If the save fails the client gets a 500, not a response that silently lost a login.
- `RequireCSRF` checks `X-CSRF-Token` or the `csrf_token` form field on unsafe methods. `RequireAuthenticated` and `RequireRole` answer in the API's JSON error envelope on `/api/` paths.

**Stores.** `SESSION_STORE` picks one, and it must also be listed in `DEPENDENCIES` (so its readiness and metrics come for free):

| Store | Where | Notes |
| --- | --- | --- |
<!-- >>> postgres -->
| `postgres` | in the template (`internal/auth/pgstore`, migration `002_create_sessions.sql`) | Expired rows are deleted by a background worker (`SESSION_CLEANUP_INTERVAL`). The cleanup scans the table; that is fine into the hundreds of thousands of rows, so index the expiry columns if you grow far beyond that. |
<!-- <<< postgres -->
| `redis` | generated by `make clone` when redis is a dependency (`internal/auth/redisstore`) | Redis expires keys itself, so the cleanup worker is a no-op. |
| `memory` | in the template | Development and tests only, refused elsewhere (it is per pod and lost on restart). |

A new store implements `auth.Store`, must pass the shared contract suite in `internal/auth/storetest`, and is registered in `cmd/web/sessions.go`.

**What is wired as a reference.** With `SESSIONS_ENABLED=true`: `GET /api/reference/session` (starts a session, returns its CSRF token), `GET /api/reference/me` (signed-in users only) and `POST /api/reference/logout` (CSRF-protected). There is deliberately **no login route**: signing in depends on your identity provider. After you have verified the user, call `Manager.Authenticate`. The router tests do this with a test-only handler, and the conformance tests drive the real binary against Postgres.

**Passwords.** The template has no password code. Delegate login to your identity provider (OIDC); storing passwords makes you responsible for hashing, throttling, breach response and recovery. If you truly need them, add Argon2id (`golang.org/x/crypto/argon2`) with a login throttle, and test the whole login flow. The earlier helpers were removed because a template cannot demonstrate that flow end to end; they are in git history.

**Rate limiting.** `RATE_LIMIT_REQUESTS` (0 = off) and `RATE_LIMIT_WINDOW` apply a per-client-IP limit to the API routes (not pages or assets). It is counted **per pod**: with N replicas a client gets N times the limit, and memory grows with the number of distinct clients inside one window. It is a backstop against one noisy client; put the real limit at the ingress or API gateway, or behind a shared store. Account lifecycle, MFA, recovery and authorization policy are yours.

## Threat model (short)

Assets: user traffic, credentials and tokens, logs/metrics/traces, database contents, the build and its dependencies. Boundaries: internet to app listener; cluster-internal to meta listener; service to its dependencies; secrets source to runtime; repo to CI to image. The main risks the defaults address: injection and oversized or malformed input, header spoofing, information leakage through management endpoints and logs, unsafe production configuration, and vulnerable dependencies. Not addressed here: authentication and authorization for your domain, tenant isolation, rate limiting across replicas, and runtime threat detection (egress control is available but off by default: see [kubernetes.md](kubernetes.md)). Add a service-specific threat model before production.

## Accepted gaps in the template

- No identity-provider integration.
- Release signing and provenance exist (`.github/workflows/release.yml`) but nothing enforces them at deploy time: add signature verification to your admission policy or deploy pipeline. CI scans the image for fixable HIGH/CRITICAL CVEs and the git history for secrets.
- Egress NetworkPolicy exists but is off by default, because it needs a list of what your service talks to.
- `/healthz` and `/readyz` are unauthenticated by design.
