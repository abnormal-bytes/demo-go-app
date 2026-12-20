# Database

Only relevant when `DEPENDENCIES` includes `postgres` (see [dependencies.md](dependencies.md)).

**The database is not part of this template.** In production it already exists (Cloud SQL, RDS, an operator-managed cluster), created by your infrastructure code along with its roles. The service takes a connection string and runs a schema on top of it. The Postgres in `tools/docker/compose.yaml` exists only for local development and CI.

## What the service needs

| | Runtime (the app) | Migrations (`cmd/migrate`) |
| --- | --- | --- |
| Variable | `DATABASE_URL` | `MIGRATE_DATABASE_URL`, falling back to `DATABASE_URL` |
| Role | least privilege: SELECT/INSERT/UPDATE/DELETE on its tables | may change the schema; never given to the app |
| Source | a Kubernetes Secret (for example synced from Secret Manager) | a separate Secret, mounted only into the migration Job |

Create the database and both roles outside this repo (Terraform, the console), and grant the runtime role access to what the migrations create (use `ALTER DEFAULT PRIVILEGES` for the migration role, or grant in a migration).

## Connecting to Cloud SQL

Three common patterns; all work with this template.

**1. Cloud SQL Auth Proxy sidecar (the usual choice).** The proxy authenticates with Workload Identity, encrypts the connection, and listens on loopback:

```
DATABASE_URL=postgres://app:<password>@127.0.0.1:5432/mydb?sslmode=disable
```

`sslmode=disable` is fine here and is **allowed in production** because the host is loopback (or a unix socket): the hop to Cloud SQL is encrypted by the proxy and the local hop never leaves the pod. Run the proxy with the chart's `sidecars` value (see `charts/demo-go-app/ci/with-postgres-values.yaml` for a complete example).

**2. Private IP, direct.** Use `sslmode=verify-ca` with the instance's server CA mounted from a Secret (`extraVolumes` / `extraVolumeMounts`):

```
DATABASE_URL=postgres://app:<password>@10.1.2.3:5432/mydb?sslmode=verify-ca&sslrootcert=/etc/db/server-ca.pem
```

Cloud SQL's server certificates generally do not name the instance IP, which is why `verify-full` fails there and `verify-ca` is accepted.

**3. Cloud SQL Go connector in-process** (also enables IAM database authentication). Not included; implement it as a variation of `internal/deps/postgres` (a different `pgxpool` dial function) and register it under its own name.

In `APP_ENV=production` the connection must be `verify-full`, `verify-ca`, or loopback/unix socket; anything else stops startup. Other environments are not restricted.

**Connection budget.** Total connections = pods x `DB_MAX_CONNS` (default 10). Keep that, plus the migration Job and your operators, under the instance's `max_connections`. With HPA, size by the maximum replica count, or put a pooler (PgBouncer, a managed pool) in front.

## Migrations

`internal/db/migrations/*.sql` is the single source of schema truth, written for [goose](https://github.com/pressly/goose). The files are **embedded in the `migrate` binary** that ships in the service image next to `web`, so the image that runs the code is the image that migrates the database it expects. Never edit an applied migration; add a new one.

```sh
migrate up         # apply pending migrations
migrate down       # roll back the most recent one
migrate status     # list migrations and whether they are applied
migrate version    # current schema version
```

It tracks state in the `goose_db_version` table, creates nothing else outside your migrations, takes a Postgres advisory lock (four concurrent runs apply each migration once), and applies the same connection policy as the service.

**In Kubernetes** enable the pre-install/pre-upgrade Job in the chart:

```yaml
migrations:
  enabled: true
  secretEnv:
    - {name: MIGRATE_DATABASE_URL, secretName: my-app-db-migrator, key: url}
  # With the Auth Proxy, run it as a native sidecar (Kubernetes 1.29+) so the Job can finish:
  initContainers: [...]   # see charts/demo-go-app/ci/with-postgres-values.yaml
  serviceAccountName: my-app-migrator   # an existing Workload Identity service account
```

The Job runs before the new pods start, and a failed migration fails the release instead of rolling out code that expects a schema that is not there. Write migrations to be **backward compatible with the previous release** (add columns and tables first, remove them one release later), because old pods keep serving until the new ones are ready.

**Locally:**

```sh
make migrate-up | migrate-down | migrate-status   # against the dev Postgres from compose
make db-seed-dev                                  # local convenience data only (internal/db/seed/dev.sql)
make test-integration                             # model and migrate tests against the dev Postgres
```

## Models

`internal/models` wraps `pgx` behind a one-method `Queryer` interface so the same models run on a pool or a transaction:

- `WithTransaction(ctx, pool, func(Models) error)` runs a callback with transaction-backed models; return an error to roll back.
- Every operation has a 3s timeout (`withDBTimeout`) unless the caller's context is already tighter.
- `ClassifyError` maps driver errors to kinds (`not found`, `conflict`, `invalid input`, `constraint`, `retryable/unavailable`, `unauthorized`, `unknown`). Use `ErrorKindOf(err)` to choose 404, 409, 400 or 503 instead of leaking driver errors.

`Counters` is a reference model. Replace it with your own.

## Data handling

Classify data before adding a table. Never store secrets, tokens, or session material in plaintext; hash passwords (`auth.HashPassword`); encrypt recoverable sensitive values; document PII columns in your service's README. Define retention and deletion for each data class before launch. Backups are an infrastructure concern (automated, encrypted, restore-tested, not reachable by the runtime role).
