# Conventions

How this codebase is organised, and the rules every service built from it follows. Short on purpose: if a rule is not here, copy what the nearest existing code does.

## Layout

```
<!-- >>> postgres -->
cmd/migrate/        applies the embedded migrations to an existing database (ships in the image)
<!-- <<< postgres -->
cmd/web/
  main.go            composition root: config -> logger -> dependencies -> routers -> servers
  dependencies.go    THE place external dependencies are registered (see dependencies.md)
  server.go          listeners, workers, graceful shutdown, drain
  router/            AppMux and MetaMux: routes + middleware chain
  handlers/<feature> one package per feature; small, explicit constructors
  middleware/        net/http middleware (headers, limits, logging, metrics, tracing, recovery)
internal/
  config/            environment -> typed, validated, plain data (no I/O, no resources)
  envx/              typed env-var helpers shared by config and deps/*
  deps/              Dependency interface, Registry (readiness + metrics), one package per dependency
  worker/            supervised background workers (queue consumers, schedulers) that run beside the servers
<!-- >>> postgres -->
  models/            data access over a small Queryer interface; error classification
<!-- <<< postgres -->
  api/               JSON decoding, validation, error envelope, rate limiter
  auth/              bearer-token (JWT) verification for Okta/Auth0 (opt-in: OIDC_ISSUER); authtest/ is a fake provider for tests
  observability/     logger setup, trace propagation, security/audit events
  ui/                templ components (layouts, pages) and embedded static assets
<!-- >>> postgres -->
  db/                embedded goose migrations (internal/db/migrations) and dev seed data
<!-- <<< postgres -->
charts/<service>/    Helm chart
<!-- >>> postgres -->
terraform/           modules/ (reusable) and stacks/<env>/main.tf (one instance each): this service's database, IAM identities and grants; the platform's Terraform lives elsewhere
<!-- <<< postgres -->
<!-- >>> infra -->
tools/docker/        docker compose for the dependencies, local development and CI only
<!-- <<< infra -->
<!-- >>> template-only -->
tools/clone/         `make clone`: generates a new service from this template
<!-- <<< template-only -->
```

## Two servers

- **App server** (`PORT`, default 8080): your service. Public.
- **Meta server** (`META_HOST:META_PORT`, default 127.0.0.1:8081): `/healthz`, `/readyz` (ready once dependencies have passed at startup), `/metrics`, `/version`, optional `/status` page. Never exposed publicly. `/healthz` and `/readyz` are open (they only say up or down) so probes need no credentials; everything else requires `META_AUTH_TOKEN` when one is set.

A service runs with just these two servers and nothing else. External systems are opt-in (`DEPENDENCIES`).

## Dependency injection: the composition root

We do not use a god object. The classic "one `application` struct holding everything" works in a small single-package app, but across many services and many developers it turns every handler into something that can reach the database, the logger, the config and everything else, and makes tests build the whole world.

Instead:

1. **`config.Config` is plain data.** It parses and validates the environment. It never opens a connection or holds a resource. Settings that belong to one dependency (for example `DATABASE_URL`) are read by that dependency's package, not by `config`.
2. **`cmd/web/main.go` is the only place resources are created.** It builds the logger, the dependency registry and the readiness flag, and passes them down.
3. **`router.Deps` is the wiring bundle** passed to `AppMux` and `MetaMux`. It stays inside the router package.
4. **Each handler package takes only what it uses**, through a constructor with explicit fields, depending on small interfaces it defines itself (see `systems.Options` and `systems.Checker`). Handlers never receive `Config` or `router.Deps`.
5. **No package-level mutable state.** No globals for readiness, pools or loggers. (The one exception is the Prometheus default registry, which is the library's convention.)

Adding a handler that needs a dependency takes it from the registry in `main.go` and passes it down:

<!-- >>> postgres -->
```go
if pg, ok := deps.As[*postgres.Postgres](registry, postgres.Name); ok {
    models, _ := models.NewModels(pg.Pool())
    d.Widgets = widgets.New(widgets.Options{Models: models, Logger: logger})
}
```
<!-- <<< postgres -->

## Middleware order

`chain(h, a, b, c)` makes `a` the outermost. The app chain, outermost first:

| Middleware | Why it sits there |
| --- | --- |
| `ResolveRoute` | Must be outermost: the mux only sets `r.Pattern` on the request it dispatches, and middleware below this that clones the request hides it from metrics/logs. |
| `TraceRequests`, `ObserveHTTP` | See every request including panics and timeouts. |
| `RequestID` | Everything below can log the ID. |
| `LogRequest` | Wraps recovery, so a panicking request still gets a log line with status 500. |
| `CommonHeaders` | Outside recovery and timeout, so 500s and timeouts carry security headers. |
| `RecoverPanic` | Outside the timeout so it catches handler panics that `TimeoutHandler` re-raises. |
| `RouteTimeout` (`REQUEST_TIMEOUT`, 5s), `LimitRequestBody` (`MAX_REQUEST_BODY_BYTES`, 1 MiB) | Closest to the handler. |

`RouteTimeout` wraps `http.TimeoutHandler`, which cannot stream, flush or hijack. A service that needs SSE, websockets or long-running requests sets `REQUEST_TIMEOUT=0s` (and raises `WRITE_TIMEOUT` if responses take long to write); the timeout is then off for the whole app server, so enforce deadlines in those handlers yourself. `REQUEST_TIMEOUT` must stay below `WRITE_TIMEOUT`, or the 503 could not be written.

## Background workers

A service that consumes a queue, runs a schedule or reconciles state implements `worker.Worker` (or wraps a function with `worker.Func`) and adds it to the `workers` slice in `cmd/web/main.go`. The service then:

- starts it with the servers and gives it a context that is cancelled when shutdown begins (immediately: a consumer has no load balancer to drain), then waits for it to return within `SHUTDOWN_TIMEOUT`;
- treats a worker that returns an error, panics, or returns before shutdown as fatal and exits non-zero, so Kubernetes restarts the pod instead of leaving one that looks ready but has stopped consuming.

```go
workers = append(workers, worker.Func("orders-consumer", func(ctx context.Context) error {
    return consumer.Run(ctx) // returns when ctx is cancelled
}))
```

The dependency a worker needs (a broker connection, a pool) comes from the registry like a handler's does. A worker-only service sets `UI_ENABLED=false` and leaves the API routes empty; the management server and its probes work unchanged.

## Metrics, logs, traces

See [observability.md](observability.md): what the logs look like, every metric with example queries, and how to turn tracing on and off.

## UI (templ + htmx)

Pages are templ components in `internal/ui`, compiled into the binary together with `internal/ui/static` (`go:embed`), so the image needs no asset files and works with a read-only filesystem. htmx is vendored at `internal/ui/static/js/htmx.min.js` (v2.0.11, sha256 `d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`). The CSP is `script-src 'self'; style-src 'self'`, so there is no inline script or style: put CSS in `static/css/app.css`. htmx is configured with `allowEval: false` and no injected indicator styles.

Fragment endpoints return a templ component without the layout (see `pages.Handlers.Greeting`).

Toggles:

- `UI_ENABLED=false` removes the pages and `/static` from the app server (API-only services). To remove the code, delete `cmd/web/handlers/pages`, the `if cfg.UIEnabled` block in `router.go`, and `internal/ui/pages/home.templ`.
- `META_UI=true` mounts the `/status` page on the meta server (default on in development and test, off elsewhere).

After editing a `.templ` file run `make generate`. Generated `*_templ.go` files are committed and CI fails if they drift.

## API handlers

- Mount JSON routes with `RequireJSONContentType`; decode with `api.DecodeJSON` (rejects unknown fields, extra documents, empty and oversized bodies); validate with `api.FieldErrors`; respond with the standard envelope `{"error":{"code","message","fields"}}`. `/api/*` misses return the same envelope.
- CORS is off. Enable it only for a named frontend origin, with an explicit allowlist.
- `X-Forwarded-For` is trusted only from `TRUSTED_PROXY_CIDRS`, read right to left.

## Tests

- Unit tests next to the code. Handlers are tested with `httptest` and fakes for their small interfaces.
<!-- >>> postgres -->
- `make test-integration`: model tests against real Postgres. `make conformance-postgres` adds the postgres dependency check.
<!-- <<< postgres -->
- `make conformance`: black-box tests of the built binary (security headers, API contract, config rejection, graceful shutdown).
- `make test` runs everything with the race detector and shuffled order; `make cover` adds a coverage floor over hand-written code (`COVER_MIN`, default 80%; raise it as coverage grows, do not lower it to land a change). Parsers that read untrusted input have fuzz targets (`go test -fuzz=FuzzParseHash ./internal/auth`; `-fuzz=FuzzDecodeJSON ./internal/api`) whose seed cases run in every normal test run.
- `make verify`: gofmt, templ generate, `make cover`, vet, staticcheck, golangci-lint (including errorlint, noctx, bodyclose, sloglint), govulncheck, gosec. Tool versions are pinned in the Makefile.
- `make kind-test`: installs the image and chart into a local kind cluster. CI runs it too.

<!-- >>> template-only -->
## Starting a new service from this template

```sh
make clone NAME=acme/billing DEPS=postgres,redis,rabbitmq   # DEPS is optional; rmq works for rabbitmq
```

This copies the committed files into `../billing`, renames the service everywhere (module path, chart, image, Terraform `service_name`), keeps or strips each dependency, scaffolds the Redis and RabbitMQ code, builds and tests the result, then creates `acme/billing` on GitHub with the `gh` CLI and pushes it. Add `VISIBILITY=internal|public`, `DIR=path`, or `GITHUB=false` to only generate the directory. The repository name is the service name, so it must be 3-20 lowercase letters, digits and hyphens. With no `DEPS` the service has none (nothing is guessed).

How it decides what to keep: blocks in this repo between `>>> postgres` and `<<< postgres` comments belong to one dependency (`infra` means any dependency, `template-only` means this repo). The generator keeps a block when that feature is selected and deletes it otherwise, so **when you change something Postgres-specific, keep it inside its markers**; `go test ./tools/clone` fails on a malformed marker and `make clone-test` generates and builds sample services. A generated service records its origin in `.template-origin`; there is no automatic way to pull later template changes into it, so compare against that commit when you want them.
<!-- <<< template-only -->

## Before you ship

1. Replace the reference code: `cmd/web/handlers/referenceapi`, its route, and the demo page.
<!-- >>> postgres -->
2. Replace `internal/models` and `internal/db/migrations` with your schema.
<!-- <<< postgres -->
3. Decide the UI: keep htmx/templ, or set `UI_ENABLED=false` and delete the pages package.
4. Replace the placeholder contact in `SECURITY.md`, add `.github/CODEOWNERS`, and add your own `LICENSE` or proprietary notice (keep `NOTICE`, which credits the template).
5. Turn on branch protection for `main`: require the CI checks and code-owner review.
6. Run `make verify conformance chart-lint kind-test`.
7. Cut the first release with `git tag v0.1.0 && git push origin v0.1.0` and confirm the image publishes.
