# Production Handbook

This document is a teaching aid for developers who need to understand what
"production-ready" means beyond "the app starts and serves traffic."

It describes the features added in this repository, why they matter, and what
the implementation process usually looks like whether you are:

- building a new service from scratch
- creating a production-grade Python application instead of using this Go
  template directly
- bringing an already-running service up to production expectations

Use this handbook as the narrative companion to
[`road-to-prod.md`](../road-to-prod.md), the more concise benchmark in
[`reference-standard.md`](reference-standard.md), and the control-oriented
supporting docs under [`docs/`](./).

## How to Read This

Each section covers four questions:

1. What was added in this repository?
2. Why does it matter for production?
3. What does the implementation process usually involve?
4. How does a team retrofit an existing service that already runs in
   production-like environments?

The specific libraries and commands will differ by language. The underlying
engineering goals do not.

Each major section also includes `Source References` so readers can move from
the explanation to the implementation and supporting operational docs.

## 1. Baseline Hygiene

### What We Added

- a root `README.md` that explains purpose, local setup, and production
  assumptions
- a real `Dockerfile` and `.dockerignore`
- a single `make verify` quality gate
- explicit generation, test, lint, vulnerability, and security scan targets
- migration-driven schema management
- development seed data separated from schema creation
- removal of carried-over starter code and unfinished production comments

### Why It Matters

Baseline hygiene is what separates a private prototype from a maintainable
service. If a repository cannot be built, tested, and explained consistently,
everything built on top of it becomes harder to trust.

Production work usually fails in mundane ways before it fails in exotic ones:

- developers run different commands and get different results
- generated code drifts from source templates
- schema changes happen manually and are later forgotten
- old scaffold code remains present and confuses future contributors
- no one can answer "what is the supported path to build and validate this
  service?"

This phase matters because it establishes a repeatable starting point. Without
that, later controls such as security scanning or compliance evidence become
fragile or performative.

### What the Process Entails

For a new app:

- choose a single documented way to set up, build, test, and verify the app
- define one top-level verification command
- separate generated artifacts from source of truth
- define migrations as the only schema authority
- keep local convenience data separate from production schema logic

For a Python app, the equivalents might be:

- `make verify` or `tox` or `nox` as the main gate
- `ruff`, `mypy`, `pytest`, dependency auditing, and secret scanning
- Alembic migrations as schema authority
- container build stages for dependency install, tests, and runtime image

### How to Retrofit an Existing Service

Start by reducing ambiguity, not by redesigning architecture.

1. Inventory how people currently build, test, deploy, migrate, and seed data.
2. Collapse those paths into one documented workflow.
3. Stop ad hoc schema changes and move to migration ownership.
4. Remove dead starter code and stale operational comments.
5. Make the repository pass one repeatable verification command before adding
   more controls.

### Source References

- build, test, verification, migration, and evidence targets:
  [`Makefile:1-166`](../Makefile#L1-L166)
- multi-stage build and runtime layout: [`Dockerfile:1-66`](../Dockerfile#L1-L66)
- generated-source drift check: [`tools/check-generated-drift.sh`](../tools/check-generated-drift.sh)
- project overview and operator entry points: [`README.md:1-174`](../README.md#L1-L174)

## 1A. Makefile and Developer Operations

### What We Added

- a repo-level `Makefile` that exposes common developer, CI, database, Docker,
  and evidence tasks through stable commands
- a single top-level `make verify` target as the local quality gate
- explicit targets for generation, tests, integration tests, conformance,
  migrations, seed data, container builds, and evidence capture

### Why It Matters

A production-oriented repository should not force every developer to memorize a
different sequence of low-level commands. A Makefile, or an equivalent task
runner, turns repeatable operational work into named interfaces.

This matters because it:

- reduces command drift between developers and CI
- makes the supported workflow visible to new contributors
- lowers the chance that important checks are skipped
- provides a stable teaching surface for "how this repo is operated"
- keeps build, test, migration, and evidence tasks discoverable in one place

For teaching purposes, the Makefile is valuable because it shows the routine
functions teams repeatedly perform on a production-grade service:

- format and generate source code
- build and run the service locally
- run unit, integration, and conformance tests
- validate migrations and seed development data
- run verification, linting, vulnerability, and security checks
- build runtime and verification containers
- gather audit-style evidence artifacts

### What the Process Entails

In a mature repo, the Makefile usually becomes the thin orchestration layer
over lower-level tools. It should not contain hidden business logic. Instead,
it should make routine tasks obvious and repeatable.

Common target categories in this repository are:

- developer workflow:
  `make build`, `make run`, `make test`, `make clean`
- code generation and drift prevention:
  `make generate`, `make fmt-check`
- quality and security:
  `make lint`, `make staticcheck`, `make vulncheck`,
  `make security-scan`, `make verify`
- database lifecycle:
  `make compose-up`, `make db-seed-dev`, `make migrate-up`,
  `make migrate-down`, `make migrate-status`
- production-shape verification:
  `make conformance`, `make evidence`
- container lifecycle:
  `make docker-build`, `make docker-build-verify`, `make docker-run`

That same pattern translates cleanly to Python. The underlying commands may be
`pytest`, `ruff`, `mypy`, `alembic`, `docker build`, and SBOM tooling, but the
goal is the same: provide one predictable interface for the work people must
perform repeatedly.

### How to Retrofit an Existing Service

If a running service has no coherent task runner:

1. list the commands developers and operators already use most often
2. group them into a small set of stable named targets
3. create one top-level verification target that CI can also run
4. expose schema, test, build, and release-prep workflows explicitly
5. document which targets are for development convenience versus release or
   evidence work

The objective is not "use Make specifically." The objective is to give the
repository an opinionated operational interface that new developers can trust.

### Source References

- full task surface and help text: [`Makefile:1-59`](../Makefile#L1-L59)
- build, run, test, and conformance targets:
  [`Makefile:72-95`](../Makefile#L72-L95)
- lint, scan, and verify targets:
  [`Makefile:96-116`](../Makefile#L96-L116)
- database and migration targets:
  [`Makefile:121-143`](../Makefile#L121-L143)
- Docker build and publish targets:
  [`Makefile:145-166`](../Makefile#L145-L166)
- evidence bundle implementation: [`tools/evidence.sh:1-54`](../tools/evidence.sh#L1-L54)

## 2. Production Configuration Contract

### What We Added

- typed configuration parsing
- explicit runtime environments: `development`, `test`, `staging`,
  `production`
- required `APP_ENV` and `SESSION_SECRET` outside development
- rejection of weak secrets and development defaults outside development
- rejection of production database URLs that disable TLS verification
- explicit database pool settings
- startup validation for app and management-plane bind settings
- safe default management bind host of `127.0.0.1`

### Why It Matters

Many outages and security issues are configuration failures, not code bugs.
Production-grade services should not quietly accept unsafe settings.

A production configuration contract matters because it:

- makes dangerous states impossible or at least loud
- prevents "it worked on my laptop" defaults from reaching production
- turns security expectations into executable startup checks
- reduces operator guesswork during deploys

The repo should reject invalid production conditions before serving requests.
That is safer than relying on documentation alone.

### What the Process Entails

The normal process is:

1. Define configuration as a typed model rather than ad hoc environment reads.
2. Decide which settings are required by environment.
3. Validate secrets, network bindings, URLs, and pool sizes during startup.
4. Fail fast when a production setting is missing or insecure.
5. Add tests that prove both failure and success paths.

For Python, that often means Pydantic settings models, dataclasses plus custom
validation, or framework-native config objects.

### How to Retrofit an Existing Service

Do not rewrite every config consumer first. Add a typed config layer in front
of existing code and migrate callers toward it. Focus on high-impact checks:

- environment naming
- secret presence and strength
- TLS requirements for database and upstream connections
- public bind safety for internal endpoints
- timeout and pool sizing sanity

### Source References

- typed env parsing, defaults, pool config, and startup validation:
  [`internal/config/config.go:34-223`](../internal/config/config.go#L34-L223)
- production-only secret and TLS validation:
  [`internal/config/config.go:226-392`](../internal/config/config.go#L226-L392)
- config tests for insecure production rejection:
  [`internal/config/config_test.go`](../internal/config/config_test.go)
- black-box config contract checks:
  [`internal/conformance/conformance_test.go:169-199`](../internal/conformance/conformance_test.go#L169-L199)

## 3. HTTP Security Baseline

### What We Added

- strict `Content-Security-Policy`
- production `Strict-Transport-Security`
- browser isolation and anti-abuse headers
- request body size limits
- route-level timeouts
- panic recovery
- consistent API error responses
- tests for headers, timeouts, body limits, and recovery behavior

### Why It Matters

The default behavior of many web stacks is permissive. Production services need
to defend against common classes of abuse without asking every handler author to
remember every header and edge case.

These controls matter because they reduce:

- cross-site scripting impact
- clickjacking and unsafe framing
- request smuggling through unbounded body handling
- resource exhaustion from slow or oversized requests
- accidental disclosure or malformed responses during panics

This is one of the clearest examples of production readiness being a repository
property rather than just a feature property. Every route should inherit safe
defaults unless there is a reason to opt out.

### What the Process Entails

The implementation pattern is usually:

1. define secure middleware centrally
2. apply it at router boundaries rather than individual handlers
3. set conservative defaults
4. document the few cases where exceptions are acceptable
5. test externally visible behavior

In Python, this maps well to middleware in FastAPI, Starlette, Django, Flask,
or ASGI/WSGI adapters, with tests asserting actual response headers and timeout
behavior.

### How to Retrofit an Existing Service

Add cross-cutting middleware before changing individual endpoints. Start with:

- response security headers
- body size limits
- request timeouts
- centralized exception handling
- uniform JSON error shapes for APIs

Then test high-risk routes and any behavior that streams or upgrades
connections, because those often need explicit exceptions.

### Source References

- middleware chain applying headers, limits, timeouts, panic recovery, and tracing:
  [`cmd/web/router/router.go:19-52`](../cmd/web/router/router.go#L19-L52)
- browser security headers: [`cmd/web/middleware/common-headers.go:9-30`](../cmd/web/middleware/common-headers.go#L9-L30)
- request size limits: [`cmd/web/middleware/body-limit.go:1-12`](../cmd/web/middleware/body-limit.go#L1-L12)
- route timeouts: [`cmd/web/middleware/timeout.go:1-12`](../cmd/web/middleware/timeout.go#L1-L12)
- panic recovery behavior: [`cmd/web/middleware/recover-panic.go:8-29`](../cmd/web/middleware/recover-panic.go#L8-L29)
- API fallback and JSON error shaping:
  [`cmd/web/middleware/api-errors.go:1-7`](../cmd/web/middleware/api-errors.go#L1-L7),
  [`cmd/web/middleware/api-json.go:10-40`](../cmd/web/middleware/api-json.go#L10-L40)

## 4. Management Plane Hardening

### What We Added

- separate application and management listeners
- minimal unauthenticated `/healthz`
- dependency-aware `/readyz`
- redacted or disabled `/version`
- `/metrics` kept off the public internet by default
- optional bearer auth for management endpoints
- tests proving management routes are only mounted on the meta server
- deployment guidance for network isolation

### Why It Matters

Operational endpoints are useful to defenders and operators, but also useful to
attackers. Putting them on the public app surface without guardrails leaks
internal behavior, version details, or dependency health.

Management-plane separation matters because it:

- narrows what anonymous users can discover
- supports cleaner firewall and ingress rules
- reduces accidental exposure of Prometheus metrics or readiness internals
- makes it easier to reason about which endpoints are for machines versus users

### What the Process Entails

The process usually includes:

1. identifying which endpoints are operational rather than user-facing
2. deciding which of those may be public, private, redacted, or authenticated
3. separating bind addresses, ports, or ingress paths
4. documenting the expected network exposure model
5. testing route placement so future refactors do not collapse the separation

### How to Retrofit an Existing Service

If the service already exposes health and metrics on the public listener, avoid
a disruptive rewrite first. Instead:

1. classify each operational endpoint
2. add auth or network restrictions immediately
3. move endpoints to a separate listener or internal ingress path
4. update load balancers, Kubernetes Services, or firewall rules
5. add tests so they do not drift back

### Source References

- separate app and meta listeners:
  [`cmd/web/router/router.go:19-72`](../cmd/web/router/router.go#L19-L72)
- optional bearer auth for management endpoints:
  [`cmd/web/middleware/meta-auth.go:9-28`](../cmd/web/middleware/meta-auth.go#L9-L28)
- management endpoint implementation:
  [`cmd/web/handlers/systems/systems.go`](../cmd/web/handlers/systems/systems.go)
- operational exposure guidance: [`docs/operations.md:3-74`](operations.md#L3-L74)
- route-boundary and management behavior conformance:
  [`internal/conformance/conformance_test.go:128-167`](../internal/conformance/conformance_test.go#L128-L167)

## 5. Logging, Metrics, Tracing, and Auditability

### What We Added

- request IDs with trusted upstream propagation
- structured request logging
- redaction helpers for headers, query values, and payload fields
- response status and byte tracking
- Prometheus metrics
- OpenTelemetry tracing hooks
- structured application events
- separate audit-event patterns for privileged or sensitive actions
- tests for log redaction

### Why It Matters

A service without observability is difficult to operate. A service with unsafe
observability is dangerous to operate. Production-grade telemetry must help
incident response without turning logs into a second data leak.

This area matters because it supports:

- debugging request failures
- correlating user reports to system behavior
- measuring latency and saturation
- investigating suspicious or privileged actions
- meeting future audit or incident response needs

It also forces a maturity step many teams skip: deciding what must never be
logged.

### What the Process Entails

The usual process is:

1. define a structured logging schema
2. add request IDs and consistent request lifecycle logs
3. classify sensitive fields and redact them centrally
4. add metrics for traffic, latency, concurrency, and failure
5. add tracing if the service will participate in distributed systems
6. define which business or security actions merit audit events

Python equivalents often include `structlog`, standard-library logging with
JSON formatting, Prometheus instrumentation, and OpenTelemetry middleware.

### How to Retrofit an Existing Service

Do not start by adding more log lines. Start by constraining and structuring
the ones you already have.

- introduce request IDs
- replace free-form access logs with structured fields
- remove raw secrets, tokens, and query strings from default logs
- add metrics around the most important request paths first
- define audit events for admin actions, data exports, auth changes, and other
  sensitive workflows

### Source References

- request IDs and upstream propagation:
  [`cmd/web/middleware/request-id.go:10-33`](../cmd/web/middleware/request-id.go#L10-L33)
- structured request logging and path-pattern logging:
  [`cmd/web/middleware/log-request.go:34-78`](../cmd/web/middleware/log-request.go#L34-L78)
- header, query, and field redaction:
  [`cmd/web/middleware/redaction.go:10-100`](../cmd/web/middleware/redaction.go#L10-L100)
- Prometheus HTTP metrics:
  [`cmd/web/middleware/metrics.go:11-88`](../cmd/web/middleware/metrics.go#L11-L88)
- OpenTelemetry request tracing:
  [`cmd/web/middleware/tracing.go:1-13`](../cmd/web/middleware/tracing.go#L1-L13)
- structured app and audit events:
  [`internal/observability/events.go`](../internal/observability/events.go)
- logging guidance: [`docs/logging.md`](logging.md)

## 6. Auth, Sessions, and Browser Safety

### What We Added

- secure cookie helpers
- `HttpOnly`, `Secure`, and appropriate `SameSite` cookie settings
- mandatory secure cookie behavior outside development
- signed and optionally encrypted session storage
- session rotation on privilege change
- logout and invalidation behavior
- CSRF protection for unsafe browser-backed methods
- password hashing and login throttling support
- authorization middleware and tests

### Why It Matters

Authentication bugs are often subtle and expensive. Browser-backed apps have
extra exposure around cookies, session fixation, CSRF, and privilege changes.

These controls matter because they help prevent:

- token theft through loose cookie settings
- session fixation after login or role elevation
- forged browser requests
- weak password storage
- brute-force login abuse
- authorization logic scattered across handlers

Even teams building API-only services benefit from having a correct reference,
because many organizations eventually add an admin panel, operator console, or
SSO-backed browser workflow.

### What the Process Entails

The core process is:

1. choose the auth model
2. centralize cookie and session behavior
3. rotate sessions when identity or privilege meaningfully changes
4. protect unsafe browser actions with CSRF controls
5. centralize authorization checks
6. add tests for failure modes, not just happy paths

For Python, this may map to Django sessions and CSRF middleware, Flask session
extensions, FastAPI auth dependencies, and `argon2-cffi` or `bcrypt` for
password hashing.

### How to Retrofit an Existing Service

Treat auth hardening as risk reduction, not a single migration.

1. audit current cookie flags and session storage.
2. rotate session identifiers on login and privilege changes.
3. add CSRF protections anywhere browsers send ambient credentials.
4. centralize permission checks.
5. replace weak password hashing or missing throttling.

If the service is API-only, write down why browser-session controls are omitted
so future teams do not assume they were forgotten.

### Source References

- session cookie settings, rotation, invalidation, auth, role checks, and CSRF:
  [`internal/auth/session.go:22-317`](../internal/auth/session.go#L22-L317)
- password hashing with Argon2id:
  [`internal/auth/password.go:14-66`](../internal/auth/password.go#L14-L66)
- login throttling primitive:
  [`internal/auth/throttle.go:8-42`](../internal/auth/throttle.go#L8-L42)
- auth/session tests: [`internal/auth/session_test.go`](../internal/auth/session_test.go)
- browser-session and API-only guidance: [`docs/auth.md`](auth.md)

## 7. API and Input Safety

### What We Added

- request decoding helpers with body limits
- unknown JSON field rejection where appropriate
- service-boundary validation
- normalized validation errors
- JSON content-type enforcement
- file upload safety guidance
- rate-limiting primitives
- proxy trust configuration
- default-disabled CORS
- tests for invalid input, oversized payloads, and content-type handling

### Why It Matters

APIs fail in production when they accept too much, trust too much, or explain
too little. Input safety is about turning API boundaries into explicit control
points.

These features matter because they:

- prevent accidental acceptance of malformed or unexpected input
- reduce deserialization ambiguity
- make client failures diagnosable
- limit abuse from oversized requests and hot endpoints
- stop permissive CORS or proxy assumptions from becoming invisible risk

### What the Process Entails

The implementation pattern is:

1. centralize request decoding
2. validate at the service boundary
3. define a stable error envelope clients can rely on
4. require correct content types
5. enable CORS only for known origins and real use cases
6. define rate-limiting and proxy trust rules explicitly

In Python, Pydantic models, Marshmallow schemas, or Django REST Framework
serializers commonly fill this role.

### How to Retrofit an Existing Service

Begin at the edges:

- normalize request decoding
- reject unknown or malformed fields on critical endpoints
- make validation errors predictable
- remove wildcard CORS unless a real frontend requires it
- document trusted reverse proxies instead of trusting all headers implicitly

### Source References

- strict JSON content-type and decoding:
  [`internal/api/json.go:13-64`](../internal/api/json.go#L13-L64)
- normalized API error envelope:
  [`internal/api/errors.go:11-99`](../internal/api/errors.go#L11-L99)
- simple validation helpers:
  [`internal/api/validate.go:1-16`](../internal/api/validate.go#L1-L16)
- in-memory rate-limiting primitive:
  [`internal/api/ratelimit.go:8-40`](../internal/api/ratelimit.go#L8-L40)
- router usage of JSON enforcement:
  [`cmd/web/router/router.go:25-30`](../cmd/web/router/router.go#L25-L30)
- API safety guidance: [`docs/api.md`](api.md)

## 8. Database and Data Protection

### What We Added

- first-class migration workflow
- migration up, down, and status targets
- integration tests against Postgres
- transaction helpers
- bounded database operations with context timeouts
- database error classification
- PII and sensitive-data handling conventions
- guidance against plaintext secrets and sensitive payload storage
- backup, restore, retention, and least-privilege role guidance

### Why It Matters

Production incidents often come from data handling discipline more than query
syntax. Teams need confidence that schema changes are controlled, failure modes
are classified, and sensitive data is handled intentionally.

This area matters because it:

- preserves repeatable schema history
- supports safer rollouts and rollbacks
- prevents indefinitely hanging database operations
- gives applications a stable way to interpret database failures
- limits the blast radius of credential or application compromise

### What the Process Entails

Typical steps:

1. choose migrations as the single schema mechanism
2. require schema changes through versioned migration files
3. test against a real database, not only mocks
4. bound query execution with timeouts
5. classify errors such as unique violations or connectivity failures
6. document data handling and least-privilege expectations

For Python, common tooling includes Alembic, SQLAlchemy transaction patterns,
database-specific exception classification, and integration tests using Docker
or ephemeral test databases.

### How to Retrofit an Existing Service

If a service already has a live database:

1. freeze the current schema state
2. create a baseline migration
3. stop manual schema edits outside migration review
4. add integration tests around the most important persistence paths
5. document which fields are sensitive and how they must be stored, retained,
   and deleted

### Source References

- migration commands and seed entry point:
  [`Makefile:121-143`](../Makefile#L121-L143)
- schema migrations:
  [`internal/db/migrations/001_create_schema_versions.sql:1-12`](../internal/db/migrations/001_create_schema_versions.sql#L1-L12),
  [`internal/db/migrations/002_create_counters.sql:1-10`](../internal/db/migrations/002_create_counters.sql#L1-L10)
- explicit development seed data: [`internal/db/seed/dev.sql:1-7`](../internal/db/seed/dev.sql#L1-L7)
- Docker init path that applies migrations and then seed data:
  [`tools/docker/postgres/initdb/001-apply-migrations.sh:4-45`](../tools/docker/postgres/initdb/001-apply-migrations.sh#L4-L45)
- DB timeout helper: [`internal/models/dbctx.go:8-17`](../internal/models/dbctx.go#L8-L17)
- transaction helper and DB error classification:
  [`internal/models/models.go:14-46`](../internal/models/models.go#L14-L46),
  [`internal/models/dberrors.go:11-68`](../internal/models/dberrors.go#L11-L68)
- database operations guidance: [`docs/database.md`](database.md)

## 9. Supply Chain and Build Security

### What We Added

- intentionally pinned Go toolchain version
- `govulncheck`, `gosec`, `staticcheck`, and `golangci-lint`
- dependency license scanning
- secret scanning
- SBOM generation path
- container image vulnerability scanning
- non-root minimal runtime image
- pinned base images by digest
- reproducible build-oriented flags
- artifact signing and provenance guidance

### Why It Matters

Production trust now includes the build pipeline, not just the application
source. Teams need to know what they built, where it came from, and whether the
dependencies or container base introduced known risk.

These controls matter because they:

- reduce accidental dependency drift
- catch vulnerable or risky code paths early
- make builds more repeatable
- support later audit, forensics, and supplier review
- narrow runtime attack surface

### What the Process Entails

The process usually includes:

1. pinning language and base image versions intentionally
2. adding static analysis and vulnerability checks
3. scanning for secrets before release
4. generating SBOMs and scan artifacts in CI
5. building lean runtime images
6. adding signing and provenance when delivery infrastructure is mature enough

Python teams should apply the same thinking to `pip` or `poetry` locks,
`pip-audit`, `bandit`, base-image pinning, and artifact metadata.

### How to Retrofit an Existing Service

Start by measuring current exposure:

- inventory dependency management
- pin the interpreter and base image strategy
- add vulnerability and secret scanning to CI
- reduce runtime image contents
- decide which build metadata and artifact attestations are required before
  broader release

### Source References

- pinned toolchain and local scanners:
  [`Makefile:8-19`](../Makefile#L8-L19),
  [`Makefile:96-116`](../Makefile#L96-L116)
- pinned base images, reproducible build flags, labels, and non-root runtime:
  [`Dockerfile:1-66`](../Dockerfile#L1-L66)
- CI container build, Trivy scan, and SBOM generation:
  [`.github/workflows/delivery.yml:82-145`](../.github/workflows/delivery.yml#L82-L145)
- local evidence notes for supply-chain artifacts:
  [`tools/evidence.sh:47-54`](../tools/evidence.sh#L47-L54)

## 10. CI/CD Evidence

### What We Added

- CI for formatting, generation checks, tests, vetting, linting, and
  vulnerability checks
- CI for container build and scan
- CI for SBOM generation
- CI for migration validation
- branch protection and required-review guidance
- dependency update automation
- release and changelog guidance
- control-evidence mapping
- `make evidence` for collecting reviewable verification artifacts

### Why It Matters

A production repo should prove its claims continuously. Local commands help,
but production confidence usually depends on a repeatable, reviewable CI path.

This matters because CI:

- catches drift before merge
- makes verification visible to reviewers
- turns security controls into normal engineering workflow
- creates historical evidence that checks were run
- reduces dependence on tribal knowledge

### What the Process Entails

The process is:

1. make local verification reproducible in CI
2. require those checks before merge
3. preserve useful artifacts such as scan reports and SBOMs
4. define release expectations and review standards
5. map technical checks to broader security objectives

### How to Retrofit an Existing Service

Move incrementally:

1. mirror the current local verification command in CI
2. fail builds on drift, test failure, or insecure findings
3. add evidence artifacts once the checks are stable
4. enforce branch protection only after the team can pass the gates reliably

### Source References

- local quality gate and evidence target:
  [`Makefile:113-116`](../Makefile#L113-L116)
- CI verify and migration validation jobs:
  [`.github/workflows/delivery.yml:17-80`](../.github/workflows/delivery.yml#L17-L80)
- evidence bundle generation:
  [`tools/evidence.sh:1-54`](../tools/evidence.sh#L1-L54)
- control-to-check mapping: [`docs/control-evidence.md`](control-evidence.md)
- release expectations: [`docs/release.md`](release.md)

## 11. Container and Runtime Hardening

### What We Added

- multi-stage Docker build
- non-root runtime
- read-only root filesystem guidance
- Linux capability drop guidance
- healthcheck behavior
- app port exposure by default and internal meta port posture
- resource request and limit guidance
- graceful shutdown documentation
- deployment examples for hardened runtime assumptions

### Why It Matters

The runtime environment is part of the application boundary. If a service runs
with unnecessary privilege, broad filesystem write access, or weak shutdown
behavior, an otherwise well-written app can still be operationally fragile or
easier to exploit.

These controls matter because they:

- reduce post-compromise freedom
- improve deploy and restart behavior
- support safer orchestration
- keep operational intent visible in deployment manifests

### What the Process Entails

The implementation process usually includes:

1. separating build and runtime stages
2. dropping root privileges
3. minimizing runtime dependencies
4. defining healthchecks and resource expectations
5. documenting how the process handles termination and shutdown

Python services should follow the same pattern, especially if packaged into
containers with Gunicorn, Uvicorn, Daphne, or other app servers.

### How to Retrofit an Existing Service

Start with least privilege and runtime clarity:

- rebuild the image as multi-stage
- switch to a non-root user
- test read-only filesystem assumptions
- add explicit liveness and readiness behavior
- verify graceful shutdown under deploy and restart conditions

### Source References

- container hardening implementation: [`Dockerfile:35-66`](../Dockerfile#L35-L66)
- management-plane and runtime guidance: [`docs/operations.md:44-74`](operations.md#L44-L74)
- deployment examples with runtime controls: [`docs/deployment-examples.md`](deployment-examples.md)
- graceful shutdown conformance:
  [`internal/conformance/conformance_test.go:201-214`](../internal/conformance/conformance_test.go#L201-L214)

## 12. Threat Model and Compliance-Ready Documentation

### What We Added

- a threat model
- security guide
- operations guide
- secrets guide
- logging guide
- compliance map
- vulnerability reporting policy
- runbook and ADR support material

### Why It Matters

Documentation is not a substitute for controls, but it is how controls become
reviewable, teachable, and durable. A team that cannot explain its trust
boundaries and operational assumptions usually does not fully control them.

This matters for production because it:

- helps new engineers understand intent
- reduces unsafe guesswork during incidents
- supports security review and audits
- records why defaults were chosen
- makes deviations visible instead of silent

### What the Process Entails

The process usually means writing down:

- assets and trust boundaries
- expected deployment posture
- secret sourcing and rotation
- logging and redaction expectations
- accepted risks and explicit non-goals
- incident, rollback, and degraded-mode procedures

### How to Retrofit an Existing Service

Write documentation from current reality first, not aspirational future state.
An imperfect accurate document is more useful than a polished fiction.

1. map assets, actors, boundaries, and dependencies
2. record the actual deployment path
3. write down known sensitive data flows
4. capture current incident and rollback practice
5. update docs as controls improve

### Source References

- threat model, boundaries, abuse cases, and accepted risks:
  [`docs/threat-model.md:1-73`](threat-model.md#L1-L73)
- supported security baseline and reporting:
  [`docs/security.md:1-24`](security.md#L1-L24)
- operational deployment and management guidance:
  [`docs/operations.md:1-74`](operations.md#L1-L74)
- secret sourcing and rotation guidance: [`docs/secrets.md`](secrets.md)
- incident, rollback, and degraded-mode templates: [`docs/runbooks.md`](runbooks.md)
- ADRs for key defaults: [`docs/adr/0001-reference-template-defaults.md`](adr/0001-reference-template-defaults.md)

## 13. Reference Standard and Conformance Evidence

### What We Added

- a production-readiness scorecard
- a language-agnostic feature parity matrix
- black-box conformance tests
- coverage expectations
- starter SLO, SLI, alerting, and dashboard guidance
- benchmark expectations
- incident, rollback, and degraded-mode runbook templates
- architecture decision records
- service adoption checklist

### Why It Matters

Most organizations eventually need consistency across multiple services and
languages. A single implementation is not enough. Teams need a reference
standard that can outlive one framework or repository.

This phase matters because it:

- turns a template into an organizational baseline
- makes deviations explicit and reviewable
- helps non-Go or non-template services adopt the same expectations
- supports future platform or compliance work without starting over

### What the Process Entails

The process is:

1. define mandatory, recommended, and service-specific controls
2. describe them in language-neutral terms
3. build black-box tests around externally visible behavior
4. define baseline reliability expectations
5. require teams to justify deviations

For Python services, this is often the bridge between "we use FastAPI" and "we
can prove this FastAPI service behaves like every other production service we
operate."

### How to Retrofit an Existing Service

Do not force an old service to look identical internally. Instead:

- measure it against the reference standard
- identify gaps in observable behavior and evidence
- close the highest-risk gaps first
- record accepted deviations when immediate remediation is not practical

### Source References

- language-agnostic reference baseline:
  [`docs/reference-standard.md:1-95`](reference-standard.md#L1-L95)
- black-box conformance tests for HTTP contract, config rejection, and shutdown:
  [`internal/conformance/conformance_test.go:29-214`](../internal/conformance/conformance_test.go#L29-L214)
- service adoption checklist: [`docs/adoption-checklist.md`](adoption-checklist.md)
- service bootstrap guidance: [`docs/service-bootstrap.md`](service-bootstrap.md)

## A Practical Adoption Sequence

Teams often ask which controls come first. A useful order is:

1. baseline hygiene
2. typed config and production rejection
3. HTTP security defaults
4. management-plane separation
5. logging, metrics, and redaction
6. API and auth hardening
7. database discipline
8. CI evidence and supply-chain controls
9. runtime hardening
10. threat model, runbooks, and reference-standard work

This sequence intentionally front-loads controls that prevent unsafe defaults
from spreading.

## Common Teaching Points for New Developers

- Production readiness is mostly about reducing ambiguity.
- Secure defaults are better than documentation that asks people to remember
  everything.
- The repo should reject unsafe production configuration automatically.
- Operational endpoints are part of the attack surface.
- Logging is only helpful when it is both structured and safe.
- Migrations are not optional ceremony; they are part of data integrity.
- CI is where repository claims become continuously testable.
- Documentation is part of the control system when it explains intent,
  boundaries, and response procedures.
- A production-grade Python app should satisfy the same control goals even if
  the libraries differ.

## Applying This Outside This Go Template

If you are teaching or building in another stack, keep the categories and adapt
the tooling:

| Goal | Go Example in This Repo | Python Equivalent |
| --- | --- | --- |
| typed config | `internal/config` | Pydantic settings, dataclasses, env parsing layer |
| verification gate | `make verify` | `make verify`, `tox`, `nox`, or CI workflow |
| migrations | goose migrations | Alembic or framework-native migrations |
| HTTP middleware | router and middleware packages | ASGI/WSGI middleware or framework middleware |
| auth/session safety | `internal/auth` | Django auth/session/CSRF or FastAPI auth dependencies |
| metrics/tracing | Prometheus and OpenTelemetry hooks | `prometheus_client`, OpenTelemetry SDK |
| supply-chain checks | vulncheck, gosec, image scan | `pip-audit`, `bandit`, image scan, SBOM tooling |
| conformance | black-box tests | pytest or integration tests against running service |

The lesson for students is that "production-grade" is not a language feature.
It is a collection of deliberate engineering decisions, tests, and operating
constraints.

## Final Standard

A repository is closer to production-ready when it can answer all of these
questions with evidence instead of intention:

- What prevents unsafe production configuration?
- What secures every request by default?
- What keeps operational endpoints from becoming public attack surface?
- How are secrets, sessions, and sensitive data protected?
- How do we know schema changes are controlled?
- What proves code quality and supply-chain checks ran?
- How do operators observe, debug, and recover the service safely?
- What documentation explains the trust model and deployment assumptions?

If a team can answer those questions clearly, test them, and keep them current
in CI, it is no longer treating production readiness as folklore.
