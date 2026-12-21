# demo-go-app

A starting point for Go HTTP services that run on Kubernetes. Create a service from it, replace the reference handler, and the operational parts are already done: typed config that fails fast, an app server plus a private management server, readiness that holds a pod back until its dependencies are reachable, structured logs, metrics and tracing, a hardened container, a Helm chart, and CI.

## Start a new service

```sh
make clone NAME=acme/billing DEPS=postgres,redis,rabbitmq
```

This generates `../billing` with the service renamed everywhere, only the dependencies you named (and the code, compose services and chart settings for them), builds and tests it, then creates `acme/billing` on GitHub with the `gh` CLI and pushes it. `DEPS` is optional (`rmq` works for rabbitmq); with none, the service has no dependencies. Add `GITHUB=false` to only generate the directory. Details: [docs/conventions.md](docs/conventions.md#starting-a-new-service-from-this-template).

## Try the template itself

```sh
make run                          # app on :8080, management on 127.0.0.1:8081, nothing else needed
make run DEPENDENCIES=postgres    # also starts a dev Postgres, migrates it, and requires it for readiness
```

Prerequisites: Go 1.27, [`templ`](https://templ.guide) (`go install github.com/a-h/templ/cmd/templ@v0.3.1118`), Docker (for dependencies and image builds), Helm (for the chart), and the [`gh`](https://cli.github.com) CLI for `make clone`.

## What you get

- **Two servers.** The app server (`PORT`, 8080) is your service. The management server (`META_HOST:META_PORT`, 127.0.0.1:8081) serves `/healthz`, `/readyz`, `/metrics`, `/version` and an optional `/status` page, and is never exposed publicly.
- **Opt-in dependencies.** `DEPENDENCIES=postgres,redis` holds a pod out of rotation until each one is reachable, then exports `dependency_up` and shows outages on the status page without pulling pods out of rotation. Adding a new kind is three steps in one obvious place: [docs/dependencies.md](docs/dependencies.md).
- **templ + htmx UI, switchable.** Server-rendered pages with htmx fragments, embedded in the binary. `UI_ENABLED=false` makes it an API-only service.
- **Safe HTTP defaults.** Security headers and a strict CSP, configurable body and time limits, panic recovery, request IDs, strict JSON handling with a standard error envelope, trusted-proxy client IP.
- **Background workers.** Queue consumers and schedulers run as supervised `worker.Worker`s next to the HTTP servers: they stop with the service, and one that fails takes the pod down for a restart ([docs/conventions.md](docs/conventions.md#background-workers)).
- **Observability.** JSON `slog` logs with request and trace IDs, Prometheus metrics by route pattern (requests, latency, sizes, panics, readiness, build info, dependency health), and OpenTelemetry tracing you switch on with `OTEL_TRACES_EXPORTER`: [docs/observability.md](docs/observability.md).
- **Kubernetes.** A hardened image (numeric non-root UID, read-only filesystem friendly) and a Helm chart with probes, graceful drain, PDB, NetworkPolicy, HPA, Ingress and ServiceMonitor: [docs/kubernetes.md](docs/kubernetes.md).
- **Quality gates.** `make verify` (format, generate, race-detector tests in shuffled order with an 80% coverage floor, vet, staticcheck, golangci-lint, govulncheck, gosec with pinned versions), fuzz targets for the parsers that read untrusted input, black-box conformance tests, and GitHub Actions CI (actions pinned by commit SHA) that also validates the chart against Kubernetes schemas, installs it into kind, scans the image and the git history, and checks that sample services generated from this template build.
- **Releases.** Pushing a `vX.Y.Z` tag runs CI, then publishes a multi-arch image to GHCR with an SBOM, build provenance and a keyless cosign signature, with the version stamped into the binary ([docs/kubernetes.md](docs/kubernetes.md#releases)).
- **Identity at the edge.** The service never logs users in or keeps sessions: an auth proxy and the mesh do that. It verifies the Okta or Auth0 token a request carries (`OIDC_ISSUER`, off by default), refuses cross-site writes (CSRF) without a token or session, and can rate limit API clients (`RATE_LIMIT_REQUESTS`): [docs/security.md](docs/security.md#authentication-and-sessions).

## Configuration

Everything comes from environment variables, and invalid values stop startup.

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_ENV` | `development` | `development`, `test`, `staging` or `production`. Production tightens validation. |
| `SERVICE_NAME` | `demo-go-app` | Name used in logs and trace names. |
| `PORT` | `8080` | App server port. |
| `UI_ENABLED` | `true` | Serve the templ/htmx pages and `/static` on the app server. |
| `DEPENDENCIES` | none | Comma-separated external systems the service needs (`postgres`, ...). |
| `READINESS_MODE` | `startup` | `startup`: dependencies gate a pod's first readiness only. `continuous`: every probe re-checks them ([docs/dependencies.md](docs/dependencies.md)). |
| `META_HOST` / `META_PORT` | `127.0.0.1` / `8081` | Management server bind address (an IP). |
| `ALLOW_PUBLIC_META_HOST` | `false` | Required to bind the management server to a public address. |
| `META_AUTH_TOKEN` | unset | Bearer token (16+ chars) for `/metrics`, `/version`, `/status`. **Required** for a public bind. |
| `META_VERSION_MODE` | `redacted` | `/version` output: `redacted`, `full`, `off`. |
| `META_UI` | on in development/test | Mount the `/status` page. |
| `TRUSTED_PROXY_CIDRS` | unset | Proxies allowed to set `X-Forwarded-For`. |
| `LOG_FORMAT` / `LOG_LEVEL` | `text` in development, else `json` / `info` | Logging. |
| `OTEL_TRACES_EXPORTER` | `none` | Tracing: `none`, `console`, `otlp`. Sampling and the collector use the standard `OTEL_*` variables. |
| `APP_DEBUG` | `false` | Extra request detail; sensitive values redacted outside development/test. |
| `SHUTDOWN_DRAIN_DELAY` | `0s` | Time to stay up but unready on SIGTERM so load balancers drain (chart sets 5s). |
| `SHUTDOWN_TIMEOUT` | `10s` | Time allowed to finish in-flight requests and for workers to stop. |
| `REQUEST_TIMEOUT` | `5s` | App-server handler time limit (503 after it). `0s` disables it for streaming or long-running endpoints. Must be shorter than `WRITE_TIMEOUT`. |
| `WRITE_TIMEOUT` | `10s` | App-server response write deadline. |
| `MAX_REQUEST_BODY_BYTES` | `1048576` | App-server request body cap (413 beyond it). |
| `OIDC_ISSUER` / `OIDC_AUDIENCE` | unset | Verify bearer tokens from this OIDC provider (Okta, Auth0) for the authenticated routes. Set both; the issuer must be https outside development. |
| `CSRF_TRUSTED_ORIGINS` | unset | Comma-separated origins allowed to make cross-site POST/PUT/PATCH/DELETE requests (every other cross-site write is refused). |
| `RATE_LIMIT_REQUESTS` / `RATE_LIMIT_WINDOW` | `0` (off) / `1m` | Per-client-IP limit on `/api/` routes, counted per pod. Put the real limit at the ingress. |

`DATABASE_URL` and `DB_*` pool settings belong to the postgres dependency, and `MIGRATE_DATABASE_URL` to the `migrate` command; see [docs/dependencies.md](docs/dependencies.md) and [docs/database.md](docs/database.md). In production the database is one you already have (for example Cloud SQL); the compose Postgres is for local development.

## Commands

```sh
make help                # everything
make run                 # run locally (TRACES=console to see spans)
make test                # unit tests (race detector, shuffled order)
make cover               # tests plus the coverage floor (COVER_MIN, default 80%)
make test-integration    # model tests against dev Postgres
make conformance         # black-box tests of the built binary (no database needed)
make verify              # the full quality gate
make kind-test           # build, load into kind, install the chart, smoke test
make secret-scan         # gitleaks over the git history
make image-scan          # trivy: fixable HIGH/CRITICAL CVEs in the image
make clone-test          # generate sample services from this template and build them
make migrate-up          # apply the embedded migrations to the dev DB (docs/database.md)
make docker-build        # runtime image
make chart-lint          # lint and render the Helm chart
make chart-validate      # check the rendered manifests against Kubernetes schemas
```

## Documentation

- [Conventions](docs/conventions.md): layout, dependency injection, middleware order, UI, tests, and the checklist for starting a new service
- [Dependencies](docs/dependencies.md): declaring and adding postgres, redis, rabbitmq, ...
- [Observability](docs/observability.md): logs, metrics and their queries, tracing on/off
- [Kubernetes](docs/kubernetes.md): the Helm chart, probes, shutdown
- [Security](docs/security.md): defaults, secrets, authentication at the edge, threat model
- [Compliance](docs/compliance.md): what the template covers for SOC 2 / ISO 27001, and open gaps
- [Provisioning](docs/provisioning.md): what a service needs from infrastructure, with IAM-only (no passwords) Cloud SQL via `terraform/`, plus RDS, self-hosted and non-Postgres options
- [Database](docs/database.md): connecting to Cloud SQL, roles, migrations, models

## Using this template

`make clone` generates a new service from this repository (see [docs/conventions.md](docs/conventions.md)). The generated service is yours: it gets its own README, a placeholder `SECURITY.md`, and no `LICENSE`, `CODEOWNERS` or `CONTRIBUTING.md` of this repository, so add your own. It also gets a `NOTICE` file crediting this template; keep it.

Changes to this repository are described in [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems as in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). You may use, modify and distribute this template, including in closed-source and commercial software, provided you keep the copyright notice and licence text with the parts you use. In a generated service that is the `NOTICE` file, which `make clone` writes for you.
