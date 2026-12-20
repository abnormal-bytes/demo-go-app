# Conventions

How this codebase is organised, and the rules every service built from it follows. Short on purpose: if a rule is not here, copy what the nearest existing code does.

## Layout

```
cmd/web/
  main.go            composition root: config -> logger -> dependencies -> routers -> servers
  dependencies.go    THE place external dependencies are registered (see dependencies.md)
  server.go          listeners, graceful shutdown, drain
  router/            AppMux and MetaMux: routes + middleware chain
  handlers/<feature> one package per feature; small, explicit constructors
  middleware/        net/http middleware (headers, limits, logging, metrics, tracing, recovery)
internal/
  config/            environment -> typed, validated, plain data (no I/O, no resources)
  envx/              typed env-var helpers shared by config and deps/*
  deps/              Dependency interface, Registry (readiness + metrics), deps/postgres
  models/            data access over a small Queryer interface; error classification
  api/               JSON decoding, validation, error envelope, rate limiter
  auth/              password hashing, sessions, CSRF (opt-in; not wired by default)
  observability/     logger setup, trace propagation, security/audit events
  ui/                templ components (layouts, pages) and embedded static assets
  db/                goose migrations and dev seed data
charts/<service>/    Helm chart
```

## Two servers

- **App server** (`PORT`, default 8080): your service. Public.
- **Meta server** (`META_HOST:META_PORT`, default 127.0.0.1:8081): `/healthz`, `/readyz`, `/metrics`, `/version`, optional `/status` page. Never exposed publicly. `/healthz` and `/readyz` are open (they only say up or down) so probes need no credentials; everything else requires `META_AUTH_TOKEN` when one is set.

A service runs with just these two servers and nothing else. External systems are opt-in (`DEPENDENCIES`).

## Dependency injection: the composition root

We do not use a god object. The classic "one `application` struct holding everything" works in a small single-package app, but across many services and many developers it turns every handler into something that can reach the database, the logger, the config and everything else, and makes tests build the whole world.

Instead:

1. **`config.Config` is plain data.** It parses and validates the environment. It never opens a connection or holds a resource. Settings that belong to one dependency (for example `DATABASE_URL`) are read by that dependency's package, not by `config`.
2. **`cmd/web/main.go` is the only place resources are created.** It builds the logger, the dependency registry and the readiness flag, and passes them down.
3. **`router.Deps` is the wiring bundle** passed to `AppMux` and `MetaMux`. It stays inside the router package.
4. **Each handler package takes only what it uses**, through a constructor with explicit fields, depending on small interfaces it defines itself (see `systems.Options` and `systems.Checker`). Handlers never receive `Config` or `router.Deps`.
5. **No package-level mutable state.** No globals for readiness, pools or loggers. (The one exception is the Prometheus default registry, which is the library's convention.)

Adding a handler that needs a database:

```go
// main.go
if pg, ok := deps.As[*postgres.Postgres](registry, postgres.Name); ok {
    models, _ := models.NewModels(pg.Pool())
    d.Widgets = widgets.New(widgets.Options{Models: models, Logger: logger})
}
```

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
| `RouteTimeout` (5s), `LimitRequestBody` (1 MiB) | Closest to the handler. |

`RouteTimeout` wraps `http.TimeoutHandler`, which cannot stream, flush or hijack. A service that needs SSE, websockets or large uploads must mount those routes outside it.

## Metrics, logs, traces

- Metrics: `http_requests_total`, `http_request_duration_seconds`, `http_requests_in_flight`, `http_panics_total` (labels: method, route pattern, status) and `dependency_up{dependency}`. No service prefix; the scrape job identifies the service.
- Logs: structured `slog` to stdout. JSON outside development, text in development (`LOG_FORMAT`, `LOG_LEVEL`). Every line carries `service` (`SERVICE_NAME`). Request logs record the route pattern, never the query string.
- Traces: W3C `traceparent` is propagated. No exporter is configured; add one in `internal/observability/setup.go` when the platform has a collector.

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
- `make test-integration`: model tests against real Postgres.
- `make conformance`: black-box tests of the built binary (security headers, API contract, config rejection, graceful shutdown, readiness with an unreachable dependency). Needs no database. `make conformance-postgres` adds the postgres dependency check.
- `make verify`: gofmt, templ generate, tests, vet, staticcheck, golangci-lint, govulncheck, gosec. Tool versions are pinned in the Makefile.

## Starting a new service from this template

1. Copy the repo; replace `demo-go-app` everywhere (module path in `go.mod`, imports, `Makefile` `APP_NAME`/`VERSION_PKG`, `Dockerfile` ldflags and labels, `charts/demo-go-app` directory and `Chart.yaml`, `tools/docker/compose.yaml`, default `SERVICE_NAME` in `internal/config`). A single `grep -rl demo-go-app .` finds them all.
2. Delete `cmd/web/handlers/referenceapi` and the reference route; add your handlers.
3. Decide `DEPENDENCIES` and, if any, follow [dependencies.md](dependencies.md).
4. Decide UI: keep htmx/templ, or `UI_ENABLED=false` and delete the pages package.
5. Replace `SECURITY.md`'s placeholder contact.
6. Run `make verify conformance chart-lint`.
