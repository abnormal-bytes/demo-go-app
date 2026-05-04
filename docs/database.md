# Database Operations

## Backup and Restore

Backups should be automated outside the application process.

Baseline expectations:

- Take regular full backups and verify restore procedures on a schedule.
- Store backups encrypted at rest.
- Restrict backup access to operational roles that do not hold application
  runtime credentials.

## Data Retention and Deletion

The template does not impose a product-specific retention schedule, but every
service derived from it should define:

- what data classes are stored
- how long each class is retained
- how deletion requests are handled
- what legal or compliance exceptions override deletion

## Database Roles

Use separate identities for runtime traffic and schema changes:

- Runtime role: least privilege needed for normal application queries
- Migration role: schema change authority, not used by the app during normal
  request handling

Do not use the migration role as the steady-state application credential.

## Migration Workflow

The template uses migration files in `internal/db/migrations` as the single
schema authority.

Available local commands:

- `make migrate-up`
- `make migrate-down`
- `make migrate-status`
- `make test-integration`

`make test-integration` runs the database integration suite against the local
Docker Postgres instance.

## Query Safety

Database operations in the model layer use bounded context timeouts to avoid
hanging indefinitely on a slow or unavailable database.

Services derived from this template should keep request-scoped queries bounded
and classify database failures before translating them into API or UI errors.

## Error Classification

The model layer exposes database error classification helpers so callers can
distinguish not-found, conflict, invalid-input, constraint, and retryable
database failures.

Use these helpers before deciding whether to return `404`, `409`, `400`, or a
generic `503`.

## Sensitive Data Conventions

Every service should classify stored data before adding tables or columns.

Minimum rules:

- Do not store secrets, bearer tokens, session material, API keys, or password
  reset artifacts in plaintext.
- Hash passwords with a modern password hashing function.
- Encrypt sensitive values at rest when they must be recoverable by the
  application.
- Avoid storing raw third-party credentials when opaque references or secret
  manager identifiers are sufficient.
- Mark tables and columns containing PII or regulated data in service-specific
  documentation before production launch.
