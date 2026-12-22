<!-- >>> template-only -->
# demo-go-app

A starting point for Go HTTP services that run on Kubernetes. Create a service from it, replace the reference handler, and the operational parts are already done: typed config that fails fast, an app server plus a private management server, readiness that holds a pod back until its dependencies are reachable, structured logs, metrics and tracing, a hardened container, a Helm chart, and CI.

## Start a new service

```sh
make clone NAME=acme/billing DEPS=postgres,redis,rabbitmq
```

This copies the committed files into `../billing`, renames the service everywhere (module path, chart, image, Terraform `service_name`), keeps or strips each dependency, scaffolds the Redis and RabbitMQ code, builds and tests the result, then creates `acme/billing` on GitHub with the `gh` CLI and pushes it. `DEPS` is optional (`rmq` works for rabbitmq); with none the service has no dependencies, nothing is guessed. Add `VISIBILITY=internal|public`, `DIR=path`, or `GITHUB=false` to only generate the directory. The repository name is the service name: 3-20 lowercase letters, digits and hyphens.

The generated service is yours. It gets this README (without this section), a placeholder `SECURITY.md`, and a `NOTICE` crediting the template. It does not get this repository's `LICENSE`, `CODEOWNERS` or `CONTRIBUTING.md`: add your own.

**How it decides what to keep.** Blocks between `>>> postgres` and `<<< postgres` comments belong to one dependency (`infra` means any dependency, `template-only` means this repository). The generator keeps a block when that feature is selected and deletes it otherwise, so **when you change something Postgres-specific, keep it inside its markers**. `go test ./tools/clone` fails on a malformed marker, and `make clone-test` generates and builds sample services. A generated service records where it came from in `.template-origin`; there is no automatic way to pull later template changes into it, so compare against that commit when you want them.

## Try the template itself

```sh
make run                          # app on :8080, management on 127.0.0.1:8081, nothing else needed
make run DEPENDENCIES=postgres    # also starts a dev Postgres, migrates it, and requires it for readiness
```

Requires Go 1.27, [`templ`](https://templ.guide) (`go install github.com/a-h/templ/cmd/templ@v0.3.1118`), Docker, Helm, and the [`gh`](https://cli.github.com) CLI for `make clone`.
<!-- <<< template-only -->

## What you get

- **Two servers.** The app server (`PORT`, 8080) is your service. The management server (`META_HOST:META_PORT`, 127.0.0.1:8081) serves `/healthz`, `/readyz`, `/metrics`, `/version` and an optional `/status` page, and is never exposed publicly.
- **Opt-in dependencies.** `DEPENDENCIES=postgres,redis` holds a pod out of rotation until each one is reachable, and exports `dependency_up`.
- **Safe HTTP defaults.** Security headers and a strict CSP, body and time limits, panic recovery, request IDs, strict JSON with a standard error envelope, trusted-proxy client IP, cross-site write protection.
- **Identity at the edge.** The service never logs users in or keeps sessions; it verifies the Okta or Auth0 token a request carries (off by default).
- **Observability.** JSON logs with request and trace IDs, Prometheus metrics by route pattern, OpenTelemetry tracing, starter alert rules.
- **templ + htmx UI, switchable.** Server-rendered pages embedded in the binary; `UI_ENABLED=false` makes an API-only service.
- **Background workers.** Supervised: one that fails takes the pod down for a restart.
- **Kubernetes.** A hardened image and a Helm chart with probes, graceful drain, PDB, NetworkPolicy, HPA, Ingress and ServiceMonitor.
- **Quality gates and releases.** `make verify` and CI (below); a version tag publishes a signed multi-arch image with an SBOM.

## Layout

```
<!-- >>> postgres -->
cmd/migrate/        applies the embedded migrations to an existing database (ships in the image)
<!-- <<< postgres -->
cmd/web/
  main.go            composition root: config -> logger -> dependencies -> routers -> servers
  dependencies.go    THE place external dependencies are registered
  server.go          listeners, workers, graceful shutdown, drain
  router/            AppMux and MetaMux: routes + middleware chain
  handlers/<feature> one package per feature; small, explicit constructors
  middleware/        net/http middleware (headers, limits, logging, metrics, tracing, recovery)
internal/
  config/            environment -> typed, validated, plain data (no I/O, no resources)
  envx/              typed env-var helpers shared by config and deps/*
  deps/              Dependency interface, Registry (readiness + metrics), one package per dependency
  worker/            supervised background workers that run beside the servers
<!-- >>> postgres -->
  models/            data access over a small Queryer interface; error classification
  db/                embedded goose migrations (internal/db/migrations) and dev seed data
<!-- <<< postgres -->
  api/               JSON decoding, validation, error envelope, rate limiter
  auth/              bearer-token (JWT) verification; authtest/ is a fake identity provider for tests
  observability/     logger setup, trace propagation, security/audit events
  ui/                templ components and embedded static assets
charts/<service>/    Helm chart (values.yaml is commented; values.schema.json rejects unknown keys)
<!-- >>> postgres -->
terraform/           modules/ and stacks/<env>/main.tf: this service's database, IAM identities and grants
<!-- <<< postgres -->
<!-- >>> infra -->
tools/docker/        docker compose for the dependencies, local development and CI only
<!-- <<< infra -->
<!-- >>> template-only -->
tools/clone/         `make clone`
<!-- <<< template-only -->
```

## Conventions

If a rule is not here, copy what the nearest existing code does.

**Composition root, no god object.** One struct holding the database, logger and config makes every handler able to reach everything, and tests build the whole world. Instead: `config.Config` is plain data that never opens a connection (settings that belong to one dependency, like `DATABASE_URL`, are read by that dependency's package); `cmd/web/main.go` is the only place resources are created; `router.Deps` is the wiring bundle and stays inside the router package; each handler package takes only what it uses through a constructor, depending on small interfaces it defines itself (see `systems.Options`); no package-level mutable state.

**Middleware order** (`chain(h, a, b, c)` makes `a` outermost). The reasons are in `cmd/web/router/router.go`: route resolution first so metrics and logs see the pattern, then tracing and metrics, request ID, request log, security headers, panic recovery, the route timeout and body limit, and cross-site protection closest to the handler. `REQUEST_TIMEOUT` wraps `http.TimeoutHandler`, which cannot stream, flush or hijack: a service with SSE or websockets sets `REQUEST_TIMEOUT=0s` and enforces deadlines itself.

**Dependencies and readiness.** Declaring `DEPENDENCIES=redis` builds that dependency at startup (an unknown name or bad setting stops the service), gates `/readyz`, exports `dependency_up`, shows on `/status`, and closes it after the servers drain. Every declared dependency is required: only list what the service cannot start without. The list is explicit on purpose: "enabled if the URL is set" fails open, because a misspelled secret turns the check off and the pod reports ready without its database.
- *At startup* a pod is not ready until its dependencies have passed once, so a wrong URL or missing grant stalls the rollout while old pods keep serving.
- *Afterwards* the pod stays in rotation (`READINESS_MODE=startup`, the default). If a shared database goes down and every pod failed readiness, the whole service would vanish, including routes that never touch the database. Alert on `dependency_up == 0` instead, and have requests that need the dependency return their own 503.
- `READINESS_MODE=continuous` re-checks on every probe; use it only for dependencies local to the pod, such as an Auth Proxy sidecar, where removing the pod helps.
- *Adding one:* Redis and RabbitMQ are scaffolded when a service is created from the template (`DEPS=redis,rabbitmq`). For anything else: write a `deps.Factory` in `internal/deps/<name>/` (the package doc in `internal/deps/doc.go` has a complete example), register it in `cmd/web/dependencies.go`, then set `DEPENDENCIES` and its own env vars (in the chart: `config.dependencies` and `secretEnv`). Add a factory test.

**Background workers.** Implement `worker.Worker` (or wrap a function with `worker.Func`) and append it to `workers` in `cmd/web/main.go`. The service starts it with the servers, cancels its context when shutdown begins, waits for it within `SHUTDOWN_TIMEOUT`, and treats a worker that errors, panics or returns early as fatal, so Kubernetes restarts the pod instead of leaving one that looks ready but has stopped consuming. A worker-only service sets `UI_ENABLED=false`.

**HTTP handlers.** Mount JSON routes with `RequireJSONContentType`; decode with `api.DecodeJSON` (rejects unknown fields, extra documents, empty and oversized bodies); validate with `api.FieldErrors`; respond with the error envelope `{"error":{"code","message","fields"}}`, which `/api/*` misses use too. CORS is off: enable it only for a named front-end origin. `X-Forwarded-For` is trusted only from `TRUSTED_PROXY_CIDRS`. A GET must never change state (see Security).

**UI.** templ components in `internal/ui`, compiled into the binary with `internal/ui/static`, so the image needs no asset files. The CSP forbids inline script and style: put CSS in `static/css/app.css`. After editing a `.templ` file run `make generate`; generated `*_templ.go` files are committed and CI fails if they drift. To remove the UI: `UI_ENABLED=false`, or delete `cmd/web/handlers/pages`, the `cfg.UIEnabled` block in `router.go`, and `internal/ui/pages`.

**Tests.** Unit tests sit next to the code; handlers use `httptest` and fakes. `make conformance` runs black-box tests against the built binary (headers, API contract, config rejection, shutdown, the identity provider and rate limit). `make cover` enforces a coverage floor (`COVER_MIN`, 80): raise it as coverage grows, never lower it to land a change. Parsers of untrusted input have fuzz targets (`go test -fuzz=FuzzDecodeJSON ./internal/api`).
<!-- >>> postgres -->
`make test-integration` runs the model, migration and counter tests against real Postgres.
<!-- <<< postgres -->

## Configuration

Everything comes from environment variables, and invalid values stop startup.

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_ENV` | `development` | `development`, `test`, `staging` or `production`. Production tightens validation. |
| `SERVICE_NAME` | `demo-go-app` | Name used in logs and trace names. |
| `PORT` | `8080` | App server port. |
| `UI_ENABLED` | `true` | Serve the templ/htmx pages and `/static` on the app server. |
| `DEPENDENCIES` | none | Comma-separated external systems the service requires (`postgres`, ...). |
| `READINESS_MODE` | `startup` | `startup`: dependencies gate a pod's first readiness only. `continuous`: every probe re-checks them. |
| `META_HOST` / `META_PORT` | `127.0.0.1` / `8081` | Management server bind address (an IP). |
| `ALLOW_PUBLIC_META_HOST` | `false` | Required to bind the management server to a public address. |
| `META_AUTH_TOKEN` | unset | Bearer token (16+ chars) for `/metrics`, `/version`, `/status`. **Required** for a public bind. |
| `META_VERSION_MODE` | `redacted` | `/version` output: `redacted`, `full`, `off`. |
| `META_UI` | on in development/test | Mount the `/status` page. |
| `TRUSTED_PROXY_CIDRS` | unset | Proxies allowed to set `X-Forwarded-For`. |
| `LOG_FORMAT` / `LOG_LEVEL` | `text` in development, else `json` / `info` | Logging. |
| `OTEL_TRACES_EXPORTER` | `none` | Tracing: `none`, `console`, `otlp`. Sampling and the collector use the standard `OTEL_*` variables. |
| `APP_DEBUG` | `false` | Extra request detail; sensitive values redacted outside development/test. |
| `SHUTDOWN_DRAIN_DELAY` | `0s` | Time to stay up but unready on SIGTERM so load balancers drain (chart: 5s). |
| `SHUTDOWN_TIMEOUT` | `10s` | Time allowed to finish in-flight requests and for workers to stop. |
| `REQUEST_TIMEOUT` | `5s` | Handler time limit (503 after it). `0s` disables it. Must be shorter than `WRITE_TIMEOUT`. |
| `WRITE_TIMEOUT` | `10s` | Response write deadline. |
| `MAX_REQUEST_BODY_BYTES` | `1048576` | Request body cap (413 beyond it). |
| `OIDC_ISSUER` / `OIDC_AUDIENCE` | unset | Verify bearer tokens from this OIDC provider (Okta, Auth0). Set both; the issuer must be https outside development. |
| `CSRF_TRUSTED_ORIGINS` | unset | Comma-separated origins allowed to make cross-site POST/PUT/PATCH/DELETE requests. |
| `RATE_LIMIT_REQUESTS` / `RATE_LIMIT_WINDOW` | `0` (off) / `1m` | Per-client-IP limit on `/api/` routes, counted per pod. |

<!-- >>> postgres -->
The postgres dependency adds `DATABASE_URL` (required; in production `sslmode=verify-full` or `verify-ca`, or loopback/unix socket to a proxy), pool settings `DB_MAX_CONNS` (10), `DB_MIN_CONNS` (0), `DB_MAX_CONN_LIFETIME` (1h), `DB_MAX_CONN_IDLE_TIME` (30m) and `DB_HEALTH_CHECK_PERIOD` (1m), and `MIGRATE_DATABASE_URL` (used only by `migrate` and the migration Job; falls back to `DATABASE_URL`).
<!-- <<< postgres -->

## Observability

- **Logs.** `slog`, one JSON object per line outside development (`LOG_FORMAT=text` for humans). One line per completed request with `method`, `path`, `pattern` (the matched route), `status`, `bytes`, `latency_ms`, `request_id` and, when tracing is on, `trace_id`/`span_id`. The query string is never logged. `request_id` comes from a short, safe `X-Request-Id` or is generated, and is returned in the response. Probes and scrapes are not logged. In handlers take a `*slog.Logger` in the constructor and use `InfoContext(ctx, ...)`.
- **Metrics** at the management server's `/metrics`: `http_requests_total`, `http_request_duration_seconds` and `http_response_size_bytes` (labelled by method, route pattern and status; unmatched requests are `unmatched`, so cardinality stays bounded), `http_requests_in_flight`, `http_panics_total` (should be 0), `dependency_up` and `dependency_check_duration_seconds`, `app_ready`, `app_build_info{version,commit,go_version}`, plus Go runtime and process stats. Management traffic is deliberately not counted. Add your own with `prometheus.NewCounterVec` in the package that owns the behaviour, registered in `main.go`; keep label values bounded (never user IDs or raw paths).
- **Tracing** is off until `OTEL_TRACES_EXPORTER` is `console` (spans on stderr: `make run TRACES=console`) or `otlp` (with `OTEL_EXPORTER_OTLP_ENDPOINT`; chart: `config.tracing`). `OTEL_TRACES_SAMPLER_ARG` sets the fraction of new traces recorded; a request carrying a sampling decision keeps it. You get one server span per request named after the route, W3C `traceparent` is honoured, and `trace_id` is on the log line. Add spans with `otel.Tracer("x").Start(ctx, "name")`, and propagate downstream with `otelhttp.NewTransport`.
- **Alerts.** `metrics.prometheusRule.enabled` ships rules for 5xx ratio, p99 latency, panics, a dependency down for 5 minutes, and no pod ready. Thresholds are generic starting points; dashboards and SLOs are service-specific.

## Security

**Defaults.** Config fails fast; in production a dependency connection that leaves the machine must be encrypted. The management server is separate, loopback by default, never on the app mux; only `/healthz` and `/readyz` are open (up or down only), and the rest need `META_AUTH_TOKEN` when set (compared in constant time). Responses carry a strict CSP, `nosniff`, `X-Frame-Options: DENY`, Referrer-Policy, Permissions-Policy, COOP/CORP and, in production, HSTS, including on 404, 500 and timeouts. Limits: 1 MiB bodies, a 5s route timeout, 64 KiB headers, server read/write/idle timeouts. The base image is pinned by digest and the container runs as a numeric non-root user. Use `observability.SecurityEvent` for notable activity (auth failures, blocked requests) and `AuditEvent` for privileged actions; keep secrets and personal data out of logs. Prefer identity (Workload Identity, IAM database authentication) over stored credentials; where a secret is unavoidable, never commit it or put it in a URL, and document who owns its rotation.

**Authentication happens at the edge, not in the service.** The service does not log users in and keeps no sessions. One auth proxy and mesh handle login for every service, so there is one thing to review, patch and revoke through, and a service with no session store has no cookie or password code to approve. What the service does is *verify*: with `OIDC_ISSUER` set, routes you mount behind `auth.Verifier.Middleware()` accept only `Authorization: Bearer <JWT>` whose token was signed by your identity provider, has not expired, and names this service as its audience. Everything else gets 401 (`/api/reference/me` is the example route).
- *Staff (Okta).* An auth proxy such as oauth2-proxy runs the Okta login and holds the browser session; under Istio/ASM it is an external authorizer (`meshConfig.extensionProviders` plus an `AuthorizationPolicy` with action `CUSTOM`), and the mesh enforces who may reach what with `RequestAuthentication` and `AuthorizationPolicy`. The service verifies the forwarded token itself as a second line of defence: check which token your proxy forwards and set `OIDC_AUDIENCE` to its `aud`. Revoke a person by disabling them in Okta and keeping token lifetimes short.
- *Customers (Auth0).* API clients with an Auth0 access token work the same way (`OIDC_ISSUER=https://<tenant>.auth0.com/`, `OIDC_AUDIENCE` = the API identifier; Auth0 issues JWT access tokens only when a request names an API audience). A customer-facing product that needs its own login (public pages, signup, per-user state) needs sessions: take that to security as its own design review. A reference session implementation (opaque cookie, token hashed at rest, idle and absolute timeouts, Postgres and Redis stores) is on the template repository's `sessions-reference` branch (see `.template-origin`); the usual library is `alexedwards/scs`, whose Postgres store keeps the raw token and cannot end all of one user's sessions without scanning every session (check against the current release).
- *What the verifier does.* `coreos/go-oidc` finds the signing keys through the provider's discovery document and refetches them when a token names an unknown key (rotation). It checks signature, issuer, audience, expiry and a non-empty subject; only RS256 and ES256 are accepted (unsigned and shared-secret tokens are refused). A bad token is 401; while the provider is unreachable it is 503, never "let through". The service does not contact the provider until the first token arrives, so it starts and stays ready while the provider is down, and pages and probes are unaffected. Keys already cached keep working if a later fetch fails. Refusals are logged as security events, never the token. Responses carry `Cache-Control: no-store` and `Vary: Authorization`. Claims (`auth.ClaimsFromContext`) include scopes read from `scope`, `scp` and `permissions`, so Okta and Auth0 both work; `identity.RequireScope` guards a route. The library is built for ID tokens and does not check a token's `typ`, so keep your API audience distinct from any login client ID. The service needs HTTPS egress to the issuer.
- *Passwords.* There is no password code; delegate to the identity provider.

**Cross-site requests (CSRF).** When a proxy keeps the user logged in with a cookie, any page the user visits can make their browser send a request to your service with that cookie. The service refuses POST, PUT, PATCH and DELETE that a browser says come from another site, using `http.CrossOriginProtection` (the `Sec-Fetch-Site` and `Origin` headers), so there is no token to manage. A separate front-end on another origin goes in `CSRF_TRUSTED_ORIGINS`. Requests without browser headers (curl, other services) pass, and **a GET must never change state**.

**Rate limiting.** `RATE_LIMIT_REQUESTS` applies a per-client-IP limit to the API routes only. It is counted per pod, so a client gets N times the limit across N replicas, and memory grows with the number of distinct clients in a window. It is a backstop against one noisy client: put the real limit at the ingress or gateway.

**Not covered here.** Authorization policy for your domain, tenant isolation, a distributed rate limit, runtime threat detection, and a service-specific threat model: write one before production. `/healthz` and `/readyz` are unauthenticated by design.

## Kubernetes and releases

`charts/<service>` renders a Deployment, Service, ServiceAccount, and optionally Ingress, HPA, PodDisruptionBudget, NetworkPolicy, ServiceMonitor and PrometheusRule; `values.yaml` is commented and `values.schema.json` rejects wrong types and unknown keys (a typo like `confg:` fails instead of being ignored). CI lints and renders the chart with every optional template on (`charts/*/ci/`), validates it against the Kubernetes schemas, and installs it into kind; HPA, ServiceMonitor, PrometheusRule and Ingress are rendered but have not been run in a cluster. The chart:
- runs as a numeric non-root user with a read-only root filesystem, no capabilities, RuntimeDefault seccomp and no service-account token, and passes the `restricted` Pod Security level (sidecars inherit it);
- sets `META_HOST` to the pod IP so kubelet can reach the management port, which is therefore not on the Service (`kubectl port-forward` cannot reach it; the install notes print a `kubectl debug` recipe);
- probes `/healthz` for startup and liveness and `/readyz` for readiness; runs 2 replicas with `maxUnavailable: 0`, a PDB and soft spreading across nodes and zones; derives `GOMEMLIMIT` as 90% of the memory limit;
- takes credentials from Secrets (`secretEnv`), never from values; `metaAuth.existingSecret` protects `/metrics`, `/version` and `/status`;
- allows the app port from `appIngressFrom` and the management port only from `metaIngressFrom`. Egress is open unless you turn on `networkPolicy.egress` (deny-by-default with DNS allowed; list Cloud SQL, the metadata server, the identity provider, a trace collector and the mesh control plane in `rules`; worked examples in `charts/*/ci/egress-values.yaml`; try it in a test environment first, since a missing rule shows up as a timeout);
- behind an ingress controller, set `config.trustedProxyCIDRs` to its pod CIDR so client IPs are read correctly. Pass `--set image.tag=<release>` or better `image.digest=sha256:...`, which wins over the tag.

**Graceful shutdown.** On SIGTERM the service flips `/readyz` to 503, stops workers and waits `SHUTDOWN_DRAIN_DELAY` so the endpoint leaves load balancers while it still serves, drains in-flight requests and waits for workers within `SHUTDOWN_TIMEOUT`, then closes dependencies and flushes spans (at most 3s). A second signal exits immediately. `terminationGracePeriodSeconds` (30s) must exceed drain + timeout + 3s.

**Releases.** The version is never edited in source: builds take it from `git describe` and stamp it into the binary, `/version`, `app_build_info` and the image label. `git tag v1.2.3 && git push origin v1.2.3` runs the full CI workflow and, only if it passes, `.github/workflows/release.yml` builds `linux/amd64` and `linux/arm64`, pushes `ghcr.io/<owner>/<repo>:1.2.3` with an SBOM and provenance, and signs the digest with cosign using the workflow's OIDC identity (no keys). Verify with `cosign verify <image> --certificate-identity-regexp 'https://github.com/<owner>/<repo>/.github/workflows/release.yml@.*' --certificate-oidc-issuer https://token.actions.githubusercontent.com`. To publish elsewhere than GHCR change the `login-action` registry and `IMAGE`. The workflow has not been run against a real repository yet.

<!-- >>> postgres -->
## Database

**The database is not part of this template.** In production it already exists (Cloud SQL or similar), with its roles created by infrastructure code; the service takes a connection string and runs a schema on top. The compose Postgres is for local development and CI only (throwaway credentials, one superuser).

- **Two identities:** `<service>-migrator` (owns the schema; used only by the migration Job via `MIGRATE_DATABASE_URL`) and `<service>-app` (runtime, data access only, via `DATABASE_URL`). One identity for both is fine to start: leave `MIGRATE_DATABASE_URL` unset. With IAM authentication the URLs hold no password and there is nothing to rotate.
- **Provisioning** lives in `terraform/` (`modules/app-provisioning`, one `stacks/<env>/main.tf` per environment). Its header comment is the contract: who owns what, the grants, the safeguards, the SQL to run by hand, and what has and has not been tested. It has **never been applied to a real GCP project**.
- **Connection policy.** In production a connection must be `sslmode=verify-full` or `verify-ca`, or loopback/unix socket to a sidecar that encrypts the hop (the Cloud SQL Auth Proxy). Both the service and `migrate` apply the same rule. A passwordless Auth Proxy URL looks like `postgres://billings-app%40my-project.iam@127.0.0.1:5432/billings?sslmode=disable`. Pods x `DB_MAX_CONNS`, plus the migration Job, must stay under the instance's `max_connections`: size by the HPA maximum, or put a pooler in front.
- **Migrations.** `internal/db/migrations/*.sql` is the single source of schema truth, embedded in the `migrate` binary that ships in the image, so the image that runs the code migrates the database it expects. Never edit an applied migration; add one. `migrate up|down|status|version` (locally `make migrate-up`); it takes an advisory lock, so concurrent runs apply each migration once. In Kubernetes set `migrations.enabled: true`: a pre-install/pre-upgrade Job runs first, and a failed migration fails the release instead of rolling out code that expects a schema that is not there. Write migrations to be backward compatible with the previous release (add first, remove one release later), because old pods keep serving during a rollout. `internal/db/migrations_test.go` enforces it: an `Up` that drops, renames, truncates, retypes or adds `SET NOT NULL` fails, unless the file carries `-- migration:contract` to say a release really is the one that removes it.
- **Models.** `internal/models` wraps `pgx` behind a one-method `Queryer` so the same code runs on a pool or a transaction (`WithTransaction`; a rollback is issued even if the caller's context was cancelled). Every operation has a 3s timeout, and `ClassifyError` maps driver errors to kinds (not found, conflict, invalid input, retryable, ...): use `ErrorKindOf(err)` to choose 404, 409, 400 or 503 and never leak driver errors. `Counters` is a reference model served by `/api/reference/counters/{name}`; counters come from migrations or seed data, never from requests, so a client cannot fill the table. Replace it with your own.
- **Other hosts.** RDS has no Auth Proxy equivalent, so IAM there means minting a token per connection in the app (not implemented); until then use a password from Secrets Manager. Self-hosted Postgres uses certificates (`sslmode=verify-full&sslrootcert=...`, client certs from cert-manager). Only `internal/deps/postgres`, `internal/models`, `internal/db` and `cmd/migrate` are Postgres-specific.
- **Data handling.** Classify data before adding a table. Never store secrets or tokens in plaintext, and do not store passwords. Encrypt recoverable sensitive values and document PII columns. Define retention and deletion before launch. Backups are an infrastructure concern.
<!-- <<< postgres -->

## Commands

```sh
make help                # everything
make run                 # run locally (TRACES=console to see spans)
make test                # unit tests (race detector, shuffled order)
make cover               # tests plus the coverage floor (COVER_MIN, default 80%)
make conformance         # black-box tests of the built binary
make verify              # the full quality gate: format, generate, cover, vet, staticcheck,
                         #   golangci-lint, govulncheck, gosec (tool versions pinned in the Makefile)
make chart-lint          # lint and render the Helm chart
make chart-validate      # check the rendered manifests against Kubernetes schemas
make kind-test           # build, load into kind, install the chart, smoke test
make docker-build        # runtime image
make secret-scan         # gitleaks over the git history
make image-scan          # trivy: fixable HIGH/CRITICAL CVEs in the image
```

<!-- >>> postgres -->
```sh
make test-integration    # model and migration tests against dev Postgres
make migrate-up          # apply the embedded migrations to the dev DB (also migrate-down, migrate-status)
make terraform-check     # format-check and validate every Terraform stack
```
<!-- <<< postgres -->

<!-- >>> template-only -->
```sh
make clone-test          # generate sample services from this template and build them
```
<!-- <<< template-only -->

CI (`.github/workflows/ci.yml`) runs all of it, with actions pinned by commit SHA.

## Before production

1. Replace the reference code: `cmd/web/handlers/referenceapi`, `identity` and its routes, and the demo page. Decide the UI: keep htmx/templ, or `UI_ENABLED=false`.
<!-- >>> postgres -->
2. Replace `cmd/web/handlers/counters`, `internal/models` and `internal/db/migrations` with your own schema.
<!-- <<< postgres -->
3. Replace the placeholder contact and timelines in `SECURITY.md`, add `.github/CODEOWNERS`, and add your own `LICENSE` or proprietary notice (keep `NOTICE`).
4. Turn on branch protection for `main`: require the CI checks and code-owner review.
5. Run `make verify conformance chart-lint kind-test`, then cut a release (`git tag v0.1.0 && git push origin v0.1.0`) and confirm the image publishes. Verify the signature in your deploy pipeline or admission controller; nothing enforces it for you.
6. Put an auth proxy and mesh policies in front of the service, and try the verifier against your real Okta or Auth0 tenant; neither has been exercised against a real provider.
<!-- >>> postgres -->
7. Provision the database access: set the values in `terraform/stacks/<env>/main.tf`, then `terraform apply`. Define RTO/RPO and a restore-test runbook with the database owner.
<!-- <<< postgres -->
8. Turn on `networkPolicy.egress` once the outbound destinations are known; define SLOs and tune the alert thresholds; decide data classification and retention, and who owns incidents.

This template can supply technical evidence for a SOC 2 or ISO 27001 program (fail-fast config, signed releases with SBOM, vulnerability and secret scanning, change control in CI, hardened runtime), but policies, people, vendors, risk registers and audits belong to your organisation.
<!-- >>> template-only -->

## Using this template

Changes to this repository are described in [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems as in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). You may use, modify and distribute this template, including in closed-source and commercial software, provided you keep the copyright notice and licence text with the parts you use. In a generated service that is the `NOTICE` file, which `make clone` writes for you.
<!-- <<< template-only -->
