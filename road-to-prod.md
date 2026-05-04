# Road to Production

This roadmap turns `demo-go-app` into a reusable, security-first Go service
template before the architecture expands into multiple public-facing services,
frontends, and infrastructure repositories.

The goal is not just to "make this app work." The goal is to make the default
service shape defensible under scrutiny from security teams and compatible with
future SOC 2, ISO 27001, and FedRAMP-style evidence expectations.

## Target Standard

A production-ready service template should make secure behavior the default,
insecure production configuration fail fast, and operational evidence easy to
produce.

The template should demonstrate:

- Clear application and management-plane separation.
- Environment-aware secure configuration.
- Tested security middleware.
- Auth/session/CSRF patterns for browser-backed apps.
- Safe API patterns for backend services.
- Structured logging, metrics, traces, and audit events.
- Database migration discipline.
- Dependency, container, and build supply-chain controls.
- CI checks that continuously prove the baseline still holds.
- Documentation that explains the threat model and control intent.

## Phase 1: Baseline Hygiene

These items make the current repo reliable enough to build on.

- [x] Initialize the project as a Git repository.
- [x] Add a root `README.md` that explains the template purpose, local setup,
      production assumptions, and security philosophy.
- [x] Add a `Dockerfile` and `.dockerignore`.
- [x] Remove committed build artifacts such as the root `web` binary.
- [x] Expand `make test` to run `go test ./...` instead of a partial package
      list.
- [x] Keep `GOCACHE=/tmp/go-build` or another writable cache path in local
      automation where needed.
- [x] Add `make verify` as the single local quality gate.
- [x] Add `make lint`, `make vulncheck`, `make security-scan`, and
      `make generate`.
- [x] Remove the carried-over `ProjectModel` resource.
- [x] Remove unfinished comments from production paths.
- [x] Make database migrations the single source of schema truth.
- [x] Stop duplicating schema setup between migrations and Docker init SQL.
- [x] Add a development seed path that is explicit and separate from schema
      creation.
- [x] Define a production-grade Dockerfile strategy with named stages for
      dependency/base setup, generated source validation, unit tests, security
      verification, build artifacts, minimal non-root runtime, and optional
      debug/diagnostic images.

## Phase 2: Production Configuration Contract

The app should reject unsafe production settings at startup.

- [x] Replace loose environment loading with typed config parsing and validation.
- [x] Define explicit environments: `development`, `test`, `staging`,
      `production`.
- [x] Require `APP_ENV` outside local development.
- [x] Require `SESSION_SECRET` outside local development.
- [x] Enforce minimum secret length and entropy expectations.
- [x] Reject default development secrets outside development.
- [x] Reject production `DATABASE_URL` values with `sslmode=disable`.
- [x] Require TLS verification for production database connections.
- [x] Add configurable database pool limits.
- [x] Add startup validation for `PORT`, `META_HOST`, and `META_PORT`.
- [x] Default `META_HOST` to `127.0.0.1`, not `0.0.0.0`.
- [x] Require explicit opt-in before binding the meta server publicly.
- [x] Add tests proving insecure production configs fail.
- [x] Add tests proving development defaults stay ergonomic.

## Phase 3: HTTP Security Baseline

The template should include safe defaults for browser and API exposure.

- [x] Fix the CSP typo: `style-arc` should be `style-src`.
- [x] Define a strict default `Content-Security-Policy`.
- [x] Add environment-specific CSP behavior for development tooling if needed.
- [x] Add `Strict-Transport-Security` in production.
- [x] Add `Permissions-Policy`.
- [x] Add `Cross-Origin-Opener-Policy`.
- [x] Add `Cross-Origin-Resource-Policy`.
- [x] Do not add `Cross-Origin-Embedder-Policy` unless the app needs cross-origin
      isolation.
- [x] Keep `X-Content-Type-Options: nosniff`.
- [x] Keep `X-Frame-Options: DENY` or replace with CSP `frame-ancestors`.
- [x] Remove the explicit `Server: Go` response header.
- [x] Add request body size limits.
- [x] Add route-level timeout middleware.
- [x] Add panic recovery that avoids writing duplicate headers after partial
      responses.
- [x] Add consistent error responses for API routes.
- [x] Add tests for all security headers.
- [x] Add tests for panic recovery behavior.
- [x] Add tests for request size and timeout behavior.

## Phase 4: Low-Ambiguity Cleanup Sweep

Use this phase to clear mechanical work that does not require product or
deployment-policy input before tackling the harder decisions.

- [x] Renumber later roadmap phases to preserve a dedicated cleanup phase.
- [x] Land low-risk tests proving route boundaries and management-plane defaults.
- [x] Move straightforward operational, release, and security guidance into
      dedicated docs.
- [x] Mark already-implemented toolchain and container baseline items.

## Phase 5: Management Plane Hardening

Operational endpoints should be useful without becoming public attack surface.

- [x] Keep `/healthz` minimal and safe for unauthenticated access.
- [x] Keep `/readyz` focused on dependency readiness.
- [x] Decide whether `/version` should be private, public, or redacted.
- [x] Keep `/metrics` off the public internet by default.
- [x] Add a deployment note requiring network controls around the meta server.
- [x] Consider optional auth for management endpoints when network isolation is
      unavailable.
- [x] Add tests proving management routes are only mounted on the meta mux.
- [x] Add tests proving app routes are not mounted on the meta mux.
- [x] Document the expected Kubernetes, VM, or container-network exposure model.

## Phase 6: Logging, Metrics, Tracing, and Auditability

Observability should help incident response without leaking sensitive data.

- [x] Add request IDs.
- [x] Accept and propagate trusted upstream request IDs.
- [x] Log method, path pattern, status, latency, request ID, and remote address.
- [x] Avoid logging raw query strings by default.
- [x] Add explicit redaction helpers for headers, query parameters, and payload
      fields.
- [x] Add response status and byte-count capture middleware.
- [x] Add Prometheus metrics for request count, duration, in-flight requests,
      and panic count.
- [x] Add OpenTelemetry tracing hooks.
- [x] Add structured application events for security-relevant actions.
- [x] Add a separate audit-event pattern for privileged or sensitive actions.
- [x] Define log retention and data classification guidance in documentation.
- [x] Add tests for log redaction.

## Phase 7: Auth, Sessions, and Browser Safety

Even if not every service uses browser sessions, the template should include a
correct reference implementation.

- [x] Add secure cookie helpers.
- [x] Set cookies with `HttpOnly`, `Secure`, and appropriate `SameSite`.
- [x] Ensure `Secure` cookies are required outside development.
- [x] Add signed and optionally encrypted session storage.
- [x] Add session rotation on privilege changes.
- [x] Add logout/session invalidation behavior.
- [x] Add CSRF protection for unsafe browser-backed methods.
- [x] Add login throttling or account-level rate limiting if password auth is
      implemented.
- [x] Use a modern password hashing function if local passwords are supported.
- [x] Add role or permission checks as middleware/helpers.
- [x] Add tests for cookie flags, CSRF enforcement, and authorization failures.
- [x] Document how API-only services can omit browser-session components.

## Phase 8: API and Input Safety

The backend template should be ready for public APIs.

- [x] Define request decoding helpers with body limits.
- [x] Reject unknown JSON fields where appropriate.
- [x] Validate input at service boundaries.
- [x] Normalize validation errors.
- [x] Add content-type enforcement for JSON endpoints.
- [x] Add safe file upload patterns if uploads are in scope.
- [x] Add rate limiting primitives.
- [x] Add IP/proxy trust configuration.
- [x] Add CORS only when a concrete frontend origin requires it.
- [x] Default CORS to disabled.
- [x] Add tests for invalid input, oversized bodies, and content-type handling.

## Phase 9: Database and Data Protection

The data layer should be correct, testable, and ready for future compliance
work.

- [x] Adopt a migration tool workflow as a first-class Make target.
- [x] Add migration up/down commands.
- [x] Add a migration status command.
- [x] Add integration tests against Postgres.
- [x] Add transaction helpers.
- [x] Add context timeouts around database operations.
- [x] Add database error classification helpers.
- [x] Define PII and sensitive-data handling conventions.
- [x] Avoid storing secrets, tokens, or sensitive payloads in plaintext.
- [x] Document backup and restore expectations.
- [x] Document data retention and deletion expectations.
- [x] Add least-privilege database role guidance for runtime vs migration users.

## Phase 10: Supply Chain and Build Security

The build should produce artifacts that can be scanned, traced, and trusted.

- [x] Pin the Go toolchain version intentionally.
- [x] Add `govulncheck`.
- [x] Add `gosec`.
- [x] Add `staticcheck`.
- [x] Add `golangci-lint` if it adds value beyond focused tools.
- [x] Add dependency license scanning.
- [x] Add secret scanning.
- [x] Add SBOM generation.
- [x] Add container image vulnerability scanning.
- [x] Build containers as non-root.
- [x] Use a minimal runtime image.
- [x] Pin base images by digest for production builds.
- [x] Add image labels for source, version, revision, and build time.
- [x] Add reproducible build flags where practical.
- [x] Add artifact signing and provenance once CI is in place.

## Phase 11: CI/CD Evidence

The template should make quality gates visible and repeatable.

- [x] Add CI for formatting, generation checks, tests, vetting, linting, and
      vulnerability checks.
- [x] Add CI for container build and scan.
- [x] Add CI for SBOM generation.
- [x] Add CI for migration validation.
- [x] Add branch protection expectations.
- [x] Add required-review expectations.
- [x] Add dependency update automation.
- [x] Add release tagging guidance.
- [x] Add changelog guidance.
- [x] Add a lightweight control-evidence matrix mapping checks to security
      objectives.

## Phase 12: Container and Runtime Hardening

The service should run with least privilege by default.

- [x] Add a multi-stage Docker build.
- [x] Run as a non-root user.
- [x] Set a read-only root filesystem where practical.
- [x] Drop Linux capabilities in deployment examples.
- [x] Define healthcheck behavior.
- [x] Expose only the app port by default.
- [x] Keep the meta port internal by default.
- [x] Add resource request and limit guidance.
- [x] Add graceful shutdown documentation.
- [x] Add Kubernetes and non-Kubernetes deployment examples later, after the
      application template is stable.

## Phase 13: Threat Model and Compliance-Ready Documentation

This is what turns engineering decisions into reviewable evidence.

- [x] Add `docs/threat-model.md`.
- [x] Document assets, actors, trust boundaries, and data flows.
- [x] Document common abuse cases.
- [x] Document accepted risks and explicit non-goals.
- [x] Add `docs/security.md` with supported security features.
- [x] Add `docs/operations.md` for deployment and incident response.
- [x] Add `docs/secrets.md` for secret sourcing and rotation.
- [x] Add `docs/logging.md` for safe logging and audit events.
- [x] Add `docs/compliance-map.md` for SOC 2, ISO 27001, and FedRAMP-adjacent
      control mapping.
- [x] Add a security contact and vulnerability reporting policy.

## Phase 14: Template Extraction for Multiple Services

Do this after the single-service template has a credible baseline.

- [x] Identify which code belongs in each future service.
- [x] Identify shared libraries worth extracting.
- [x] Avoid premature shared packages until two services prove the same need.
- [x] Define service-template conventions for config, logging, HTTP, database,
      auth, and telemetry.
- [x] Decide whether future services should copy this template or import shared
      internal modules.
- [x] Create a standard service bootstrap checklist.
- [x] Create Terraform only after runtime assumptions are documented.
- [x] Define environment naming, secret paths, network boundaries, and service
      identities before provisioning infrastructure.

## Phase 15: Reference Standard and Conformance Evidence

This phase turns the repository into a benchmark that non-Go services can be
measured against without relying on tribal knowledge.

- [x] Define a production-readiness scorecard with mandatory, recommended, and
      service-specific controls.
- [x] Add a language-agnostic feature parity matrix covering config, HTTP
      security, management endpoints, logging, telemetry, auth/session, API
      safety, database, supply chain, runtime hardening, and documentation.
- [x] Add black-box conformance tests that any service implementation can run
      against a local instance.
- [x] Cover startup, unsafe config rejection, security headers, request limits,
      API error envelopes, health/readiness/version/metrics behavior, and
      graceful shutdown in the conformance tests.
- [x] Add a `make evidence` or equivalent target that captures verification
      output, scan results, SBOM/provenance references, test coverage, and
      generated-code drift checks into a reviewable artifact.
- [x] Define minimum test coverage expectations and the packages or behaviors
      that must have direct tests.
- [x] Define starter SLOs, SLIs, alert thresholds, and dashboard expectations
      for services copied from this template.
- [x] Add load, concurrency, and timeout benchmark expectations so teams know
      when a service has moved beyond the template's safe default assumptions.
- [x] Add incident, rollback, and degraded-mode runbook templates.
- [x] Add architecture decision records for major defaults and accepted risks.
- [x] Add a service adoption checklist that requires teams to justify any
      deviation from the reference standard.

## Suggested Execution Order

Start with the work that prevents insecure defaults from spreading into future
services:

1. Baseline hygiene.
2. Production config contract.
3. HTTP security baseline.
4. Low-ambiguity cleanup sweep.
5. Management-plane hardening.
6. Tests and CI evidence for the above.
7. Observability and redaction.
8. Auth/session/API patterns.
9. Container and supply-chain hardening.
10. Threat model and compliance documentation.
11. Reference standard, reliability, and conformance evidence.
12. Multi-service extraction and Terraform.

## Definition of Done for This Template

This repo is ready to use as the source template for additional services when:

- `make verify` passes locally from a clean checkout.
- CI runs the same checks as `make verify`.
- Production mode rejects insecure defaults.
- Security headers are tested.
- Management endpoints are private by default.
- Database migrations are the only schema authority.
- Logs avoid known sensitive fields by default.
- The container runs as non-root.
- Dependency, vulnerability, secret, and container scans exist.
- A threat model and security guide exist.
- The README explains how to start a new service from the template.
- A language-agnostic conformance matrix defines feature parity for non-Go
  services.
- Black-box conformance checks prove copied services expose the required
  operational and security behavior.
- SLO, alerting, incident-response, and rollback expectations are documented.
- A reviewable evidence bundle can be generated for audits and service
  readiness reviews.
