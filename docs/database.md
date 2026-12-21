# Database

Only relevant when `DEPENDENCIES` includes `postgres` (see [dependencies.md](dependencies.md)).

**The database is not part of this template.** In production it already exists (Cloud SQL, RDS, an operator-managed cluster), created by your infrastructure code along with its roles. The service takes a connection string and runs a schema on top of it. The Postgres in `tools/docker/compose.yaml` exists only for local development and CI.

## What the service needs

Two identities, one for migrations (`MIGRATE_DATABASE_URL`, may change the schema, used only by the migration Job) and one for runtime (`DATABASE_URL`, data access only), plus grants between them. [provisioning.md](provisioning.md) is the contract and covers who creates what, the Terraform in `terraform/`, and how it differs for Cloud SQL, RDS, self-hosted Postgres, and non-Postgres databases. The default is IAM authentication, so the URLs contain no password and there is nothing to rotate.

## Connection policy

In `APP_ENV=production` a connection must be `sslmode=verify-full`, `sslmode=verify-ca`, or loopback / unix socket to a sidecar that encrypts the hop (the Cloud SQL Auth Proxy). `verify-ca` is accepted because managed databases generally present server certificates that do not name the instance IP, so `verify-full` fails there. Other environments are not restricted. Both the service and `migrate` apply the same rule.

A passwordless URL for the Auth Proxy with IAM authentication looks like:

```
postgres://billings-app%40my-project.iam@127.0.0.1:5432/billings?sslmode=disable
```

**Connection budget.** Total connections = pods x `DB_MAX_CONNS` (default 10), plus the migration Job and operators, must stay under the instance's `max_connections`. With HPA, size by the maximum replica count, or put a pooler (PgBouncer, a managed pool) in front.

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
  env: {MIGRATE_DATABASE_URL: "postgres://my-app-migrator%40proj.iam@127.0.0.1:5432/mydb?sslmode=disable"}  # no password with IAM auth
  # (with a static password instead, use secretEnv from a Secret)
  # With the Auth Proxy, run it as a native sidecar (Kubernetes 1.29+) so the Job can finish:
  initContainers: [...]   # see charts/demo-go-app/ci/cloudsql-iam-values.yaml
  serviceAccountName: my-app-migrator   # an existing Workload Identity service account
```

The Job runs before the new pods start, and a failed migration fails the release instead of rolling out code that expects a schema that is not there. Write migrations to be **backward compatible with the previous release** (add columns and tables first, remove them one release later), because old pods keep serving until the new ones are ready. A test (`internal/db/migrations_test.go`) enforces this: an `Up` section that drops, renames, truncates, retypes a column or adds `SET NOT NULL` fails it. When a release really is the one that removes something, and no running version still uses it, put `-- migration:contract` in the file to say so on purpose.

**Locally:**

```sh
make migrate-up | migrate-down | migrate-status   # against the dev Postgres from compose
make db-seed-dev                                  # local convenience data only (internal/db/seed/dev.sql)
make test-integration                             # model and migrate tests against the dev Postgres
```

## Models

`internal/models` wraps `pgx` behind a one-method `Queryer` interface so the same models run on a pool or a transaction:

- `WithTransaction(ctx, pool, func(Models) error)` runs a callback with transaction-backed models; return an error to roll back (the rollback is issued even if the caller's context was cancelled).
- Every operation has a 3s timeout (`withDBTimeout`) unless the caller's context is already tighter.
- `ClassifyError` maps driver errors to kinds (`not found`, `conflict`, `invalid input`, `constraint`, `retryable/unavailable`, `unauthorized`, `unknown`). Use `ErrorKindOf(err)` to choose 404, 409, 400 or 503 instead of leaking driver errors.

`Counters` is a reference model, served by `/api/reference/counters/{name}` (`cmd/web/handlers/counters`): the handler defines the small interface it needs, validates the name, and maps model error kinds to HTTP statuses. Counters are created by migrations or seed data, never by requests, so a client cannot fill the table. Replace it with your own feature and keep the shape.

The `sessions` table (migration `002`) holds server-side sessions when `SESSION_STORE=postgres`; it stores only a hash of the session token.

## Data handling

Classify data before adding a table. Never store secrets, tokens, or session material in plaintext; do not store passwords (delegate login to an identity provider); encrypt recoverable sensitive values; document PII columns in your service's README. Define retention and deletion for each data class before launch. Backups are an infrastructure concern (automated, encrypted, restore-tested, not reachable by the runtime role).
