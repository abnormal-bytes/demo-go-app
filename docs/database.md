# Database

Only relevant when `DEPENDENCIES` includes `postgres` (see [dependencies.md](dependencies.md)).

## Migrations

`internal/db/migrations` is the single source of schema truth, applied with [goose](https://github.com/pressly/goose) (pinned in the Makefile). Never edit an applied migration; add a new one.

```sh
make migrate-up | migrate-down | migrate-status
make db-seed-dev        # local convenience data only (internal/db/seed/dev.sql)
make test-integration   # model tests against the dev Postgres
```

Run migrations as a separate step in your pipeline (a Kubernetes Job or pre-deploy step), not from the app process. Use a **migration role** that can change schema and a **runtime role** limited to what the app queries; the app only ever gets the runtime credential.

## Models

`internal/models` wraps `pgx` behind a one-method `Queryer` interface so the same models run on a pool or a transaction:

- `WithTransaction(ctx, pool, func(Models) error)` runs a callback with transaction-backed models; return an error to roll back.
- Every operation has a 3s timeout (`withDBTimeout`) unless the caller's context is already tighter.
- `ClassifyError` maps driver errors to kinds (`not found`, `conflict`, `invalid input`, `constraint`, `retryable/unavailable`, `unauthorized`, `unknown`). Use `ErrorKindOf(err)` to choose 404, 409, 400 or 503 instead of leaking driver errors.

`Counters` is a reference model. Replace it with your own.

## Data handling

Classify data before adding a table. Never store secrets, tokens, or session material in plaintext; hash passwords (`auth.HashPassword`); encrypt recoverable sensitive values; keep PII columns documented in your service's README. Define retention and deletion for each data class before launch. Backups are an infrastructure concern: automated, encrypted, restore-tested, and not accessible to the runtime role.
