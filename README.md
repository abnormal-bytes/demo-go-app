# Demo Go App

Demo Go App is a Go service template for browser-backed and API-backed
services that need secure defaults before they grow into production systems.
The current application is intentionally small, but the repository shape is
meant to support repeatable local development, container builds, database
migrations, management endpoints, and future security evidence.

## Local Setup

Prerequisites:

- Go 1.26.2
- Docker with Docker Compose
- `templ` for template generation

Install `templ` if it is not already available:

```sh
go install github.com/a-h/templ/cmd/templ@v0.3.1001
```

Start the local Postgres database and run the app:

```sh
make run
```

The app listens on `http://localhost:8080` by default. Management endpoints are
served separately on `http://localhost:8081` by default:

- `/healthz`
- `/readyz`
- `/version`
- `/metrics`

`/version` returns only the semantic version by default. Configure
`META_VERSION_MODE=full` to expose build metadata or `META_VERSION_MODE=off` to
disable the endpoint. If `META_AUTH_TOKEN` is set, `/readyz`, `/version`, and
`/metrics` require `Authorization: Bearer <token>`.

Useful local commands:

```sh
make build
make test
make test-integration
make lint
make vulncheck
make security-scan
make verify
make clean
make compose-up
make compose-down
make compose-reset-db
make db-seed-dev
make migrate-up
make migrate-down
make migrate-status
```

`make build` writes the application binary to `bin/web`.

## Configuration

The service parses environment variables into typed configuration and validates
unsafe production settings at startup:

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_ENV` | `development` | Runtime environment: `development`, `test`, `staging`, or `production`. |
| `APP_DEBUG` | `false` | Enables request-debug logging details. Sensitive values are only unredacted in `development` and `test`. |
| `PORT` | `8080` | Public application HTTP port. |
| `TRUSTED_PROXY_CIDRS` | unset | Optional comma-separated CIDRs allowed to supply trusted `X-Forwarded-For` client IPs. |
| `META_HOST` | `127.0.0.1` | Management-plane bind host. |
| `META_PORT` | `8081` | Management-plane HTTP port. |
| `ALLOW_PUBLIC_META_HOST` | `false` | Required before binding management endpoints to a public host. |
| `META_AUTH_TOKEN` | unset | Optional bearer token required for `/readyz`, `/version`, and `/metrics` when network isolation is unavailable. |
| `META_VERSION_MODE` | `redacted` | Management `/version` behavior: `redacted`, `full`, or `off`. |
| `DATABASE_URL` | Local Docker Postgres URL | Postgres connection string. |
| `SESSION_SECRET` | `dev-secret` in development | Session signing secret. |
| `DB_MAX_CONNS` | `10` | Maximum Postgres pool connections. |
| `DB_MIN_CONNS` | `0` | Minimum Postgres pool connections. |
| `DB_MAX_CONN_LIFETIME` | `1h` | Maximum lifetime for pooled connections. |
| `DB_MAX_CONN_IDLE_TIME` | `30m` | Maximum idle time for pooled connections. |
| `DB_HEALTH_CHECK_PERIOD` | `1m` | Postgres pool health-check interval. |

Outside development, `SESSION_SECRET` is required, must not use the development
default, and must meet the minimum length and character-variety checks.
Production database URLs must use `sslmode=verify-full`.

Local automation sets `GOCACHE=/tmp/go-build` by default so builds and tests
work in restricted environments.

## Docker

Build the container image:

```sh
make docker-build
```

Run the image:

```sh
make docker-run
```

The runtime image expects a reachable Postgres database through `DATABASE_URL`.
For non-development environments, provide a strong `SESSION_SECRET`.

The Dockerfile is split into named stages:

- `base` for shared OS and Go environment setup.
- `deps` for module download and tool installation.
- `generated` for generated source validation.
- `test` for the Go test suite.
- `verify` for the same local quality gate exposed by `make verify`.
- `build-artifact` for the compiled service binary.
- `runtime` for the minimal non-root production image.
- `debug` for optional diagnostic tooling.

The production Dockerfile also pins base-image digests and uses reproducible
build-oriented Go flags such as `-trimpath`, `-buildvcs=false`, and an empty
linker build ID.

## Default Database

The base schema includes a `schema_versions` table seeded with version `1`.
New services cloned from this template can use `Config.Models.SchemaVersions`
to insert, read, update, or check the current schema version through
`SchemaVersions.Check(ctx)` without carrying an application-specific starter
resource.

Schema definition belongs in `internal/db/migrations`. The local Docker
database applies those migrations on first initialization and then applies
`internal/db/seed/dev.sql` as explicit development seed data.

## HTTP Security

Application routes use a strict default `Content-Security-Policy`, common
browser isolation headers, request body limits, route-level timeouts, and panic
recovery. Production responses also include `Strict-Transport-Security`.

API routes under `/api/` return JSON error envelopes for missing endpoints.
`Cross-Origin-Embedder-Policy` is intentionally not set because the service does
not currently require cross-origin isolation.

## Operations and Governance Docs

- [Operations](docs/operations.md)
- [Production Handbook](docs/production-handbook.md)
- [Deployment Examples](docs/deployment-examples.md)
- [Logging](docs/logging.md)
- [Auth and Browser Session Reference](docs/auth.md)
- [API and Input Safety](docs/api.md)
- [Database Operations](docs/database.md)
- [Control Evidence Matrix](docs/control-evidence.md)
- [Security](docs/security.md)
- [Threat Model](docs/threat-model.md)
- [Secrets](docs/secrets.md)
- [Compliance Map](docs/compliance-map.md)
- [Release Expectations](docs/release.md)
- [Service Bootstrap Checklist](docs/service-bootstrap.md)
- [Template Extraction](docs/template-extraction.md)
- [Reference Standard](docs/reference-standard.md)
- [Runbook Templates](docs/runbooks.md)
- [Service Adoption Checklist](docs/adoption-checklist.md)
- [Architecture Decisions](docs/adr/0001-reference-template-defaults.md)

## Production Assumptions

This repository is being hardened into a reusable production service template.
Production deployments should assume:

- Application and management traffic are exposed on separate listeners.
- Management endpoints are protected by network controls unless explicit auth is
  added.
- Secrets are supplied by the deployment environment, not committed files.
- Database schema changes are managed through migrations.
- Containers run as non-root users.
- Insecure development defaults are rejected before production use.

Several of these controls are still tracked in `road-to-prod.md`.

## Security Philosophy

The template should make secure behavior the default and unsafe production
configuration obvious. Local development can remain ergonomic, but production
settings should fail fast when secrets, TLS, database connectivity, or exposure
rules are incomplete.

Operational evidence should be easy to produce through Make targets, tests,
container metadata, dependency scanning, structured logs, metrics, and clear
documentation.
